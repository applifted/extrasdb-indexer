package provider

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/httpx"
	"github.com/applifted/extrasdb-indexer/internal/logging"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

var (
	ErrYouTubeLiveDisabled = errors.New("live YouTube discovery is disabled (set providers.youtube.live_enabled=true and YOUTUBE_API_KEY after policy compliance verification)")
	ErrYouTubeSearchOff    = errors.New("live YouTube targeted search is disabled (set providers.youtube.targeted_search_enabled=true)")
	ErrQuotaExceeded       = errors.New("configured YouTube daily quota or search bucket limit exceeded")
)

// CreatorSource defines a creator channel monitored in Strategy A (creator-first discovery).
type CreatorSource struct {
	Key             string `yaml:"key"`
	DisplayName     string `yaml:"display_name"`
	Handle          string `yaml:"handle"`
	ChannelID       string `yaml:"channel_id"` // Canonical UC... ID once verified via channels.list
	ChannelVerified bool   `yaml:"channel_verified"`
	UploadsPlaylist string `yaml:"uploads_playlist"`
	OfficialNetwork bool   `yaml:"official_network"`
}

// DefaultCreatorSeeds returns the 11 initial creators named in the specification.
// Note: canonical UC... channel IDs start blank/unverified until resolved against live YouTube channels.list
// or explicitly configured by the operator.
func DefaultCreatorSeeds() []CreatorSource {
	return []CreatorSource{
		{Key: "ThinkStory", DisplayName: "Think Story", Handle: "@ThinkStory"},
		{Key: "HeavySpoilers", DisplayName: "Heavy Spoilers", Handle: "@HeavySpoilers"},
		{Key: "ScreenCrush", DisplayName: "ScreenCrush", Handle: "@ScreenCrush"},
		{Key: "NewRockstars", DisplayName: "New Rockstars", Handle: "@NewRockstars"},
		{Key: "ManOfRecaps", DisplayName: "Man of Recaps", Handle: "@ManOfRecaps"},
		{Key: "RecapAndChill", DisplayName: "Recap & Chill", Handle: "@RecapAndChill"},
		{Key: "AltShiftX", DisplayName: "Alt Shift X", Handle: "@AltShiftX"},
		{Key: "HBO", DisplayName: "HBO", Handle: "@HBO", OfficialNetwork: true},
		{Key: "Netflix", DisplayName: "Netflix", Handle: "@Netflix", OfficialNetwork: true},
		{Key: "AppleTV", DisplayName: "Apple TV", Handle: "@AppleTV", OfficialNetwork: true},
		{Key: "PrimeVideo", DisplayName: "Prime Video", Handle: "@PrimeVideo", OfficialNetwork: true},
	}
}

// YouTubeClient implements quota-aware YouTube Data API v3 creator discovery, targeted search,
// and official WebSub Atom XML feed parsing.
type YouTubeClient struct {
	baseURL               string
	apiKey                string
	liveEnabled           bool
	targetedSearchEnabled bool
	dailyQuotaLimit       int
	dailySearchLimit      int
	nonAuthorizedTTL      time.Duration
	httpClient            *http.Client
	limiter               *httpx.RateLimiter
	retry                 httpx.RetryPolicy
	store                 *store.Store
}

func NewYouTubeClient(opts struct {
	BaseURL               string
	APIKey                string
	LiveEnabled           bool
	TargetedSearchEnabled bool
	DailyQuotaLimit       int
	DailySearchLimit      int
	NonAuthorizedTTL      time.Duration
	RPS                   float64
	Burst                 int
	HTTPClient            *http.Client
	Store                 *store.Store
}) *YouTubeClient {
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if base == "" {
		base = "https://www.googleapis.com/youtube/v3"
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	ttl := opts.NonAuthorizedTTL
	if ttl <= 0 || ttl > 720*time.Hour {
		ttl = 720 * time.Hour
	}
	if opts.DailyQuotaLimit <= 0 {
		opts.DailyQuotaLimit = 10000
	}
	if opts.DailySearchLimit <= 0 {
		opts.DailySearchLimit = 50
	}
	return &YouTubeClient{
		baseURL:               base,
		apiKey:                strings.TrimSpace(opts.APIKey),
		liveEnabled:           opts.LiveEnabled,
		targetedSearchEnabled: opts.TargetedSearchEnabled,
		dailyQuotaLimit:       opts.DailyQuotaLimit,
		dailySearchLimit:      opts.DailySearchLimit,
		nonAuthorizedTTL:      ttl,
		httpClient:            client,
		limiter:               httpx.NewRateLimiter(opts.RPS, opts.Burst),
		retry:                 httpx.DefaultRetryPolicy(),
		store:                 opts.Store,
	}
}

func (y *YouTubeClient) checkQuota(ctx context.Context, bucket string, cost int) error {
	if y.store == nil {
		return nil
	}
	reqGen, unitGen, _ := y.store.GetTodayAPIUsage(ctx, "youtube", "general")
	reqSearch, unitSearch, _ := y.store.GetTodayAPIUsage(ctx, "youtube", "search")
	_ = reqGen
	if unitGen+unitSearch+cost > y.dailyQuotaLimit {
		return ErrQuotaExceeded
	}
	if bucket == "search" && reqSearch+1 > y.dailySearchLimit {
		return ErrQuotaExceeded
	}
	return nil
}

func (y *YouTubeClient) getJSON(ctx context.Context, pathAndQuery, bucket string, quotaCost int, out any) error {
	if !y.liveEnabled || y.apiKey == "" {
		return ErrYouTubeLiveDisabled
	}
	if err := y.checkQuota(ctx, bucket, quotaCost); err != nil {
		return err
	}

	u, err := url.Parse(y.baseURL + pathAndQuery)
	if err != nil {
		return errors.New(logging.RedactString(err.Error()))
	}
	q := u.Query()
	q.Set("key", y.apiKey)
	u.RawQuery = q.Encode()
	targetURL := u.String()

	resp, body, err := httpx.DoWithRetry(ctx, y.httpClient, y.limiter, y.retry, 8*1024*1024, func(ctx context.Context) (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		return req, nil
	})
	if y.store != nil {
		_ = y.store.RecordAPIUsage(ctx, "youtube", bucket, 1, quotaCost)
	}
	if err != nil {
		return errors.New(logging.RedactString(err.Error()))
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("youtube HTTP %d on %s", resp.StatusCode, u.Path)
	}
	return json.Unmarshal(body, out)
}

type ytChannelsResp struct {
	Items []struct {
		ID      string `json:"id"`
		Snippet struct {
			Title     string `json:"title"`
			CustomURL string `json:"customUrl"`
		} `json:"snippet"`
		ContentDetails struct {
			RelatedPlaylists struct {
				Uploads string `json:"uploads"`
			} `json:"relatedPlaylists"`
		} `json:"contentDetails"`
	} `json:"items"`
}

// ResolveChannel verifies a channel identity via YouTube channels.list (never trusting display name alone).
func (y *YouTubeClient) ResolveChannel(ctx context.Context, src CreatorSource) (CreatorSource, error) {
	if !y.liveEnabled || y.apiKey == "" {
		return src, ErrYouTubeLiveDisabled
	}

	var path string
	if src.ChannelID != "" {
		path = "/channels?part=snippet,contentDetails&id=" + url.QueryEscape(src.ChannelID)
	} else if src.Handle != "" {
		handle := strings.TrimPrefix(strings.TrimSpace(src.Handle), "@")
		path = "/channels?part=snippet,contentDetails&forHandle=" + url.QueryEscape(handle)
	} else {
		return src, fmt.Errorf("creator %q lacks canonical channel_id or @handle; refusing ambiguous display-name lookup", src.DisplayName)
	}

	var resp ytChannelsResp
	if err := y.getJSON(ctx, path, "general", 1, &resp); err != nil {
		return src, err
	}
	if len(resp.Items) != 1 {
		return src, fmt.Errorf("channel resolution for %q returned %d items (expected 1 canonical channel)", src.DisplayName, len(resp.Items))
	}

	ch := resp.Items[0]
	src.ChannelID = ch.ID
	if ch.Snippet.Title != "" {
		src.DisplayName = ch.Snippet.Title
	}
	src.UploadsPlaylist = ch.ContentDetails.RelatedPlaylists.Uploads
	src.ChannelVerified = strings.HasPrefix(ch.ID, "UC") && src.UploadsPlaylist != ""
	if !src.ChannelVerified {
		return src, fmt.Errorf("resolved channel %q failed UC ID + uploads playlist verification", ch.ID)
	}
	return src, nil
}

type ytPlaylistItemsResp struct {
	NextPageToken string `json:"nextPageToken"`
	Items         []struct {
		Snippet struct {
			PublishedAt string `json:"publishedAt"`
			ChannelID   string `json:"channelId"`
			ChannelName string `json:"channelTitle"`
			Title       string `json:"title"`
			Description string `json:"description"`
			ResourceID  struct {
				VideoID string `json:"videoId"`
			} `json:"resourceId"`
		} `json:"snippet"`
	} `json:"items"`
}

type ytVideosResp struct {
	Items []struct {
		ID      string `json:"id"`
		Snippet struct {
			PublishedAt      string `json:"publishedAt"`
			ChannelID        string `json:"channelId"`
			ChannelTitle     string `json:"channelTitle"`
			Title            string `json:"title"`
			Description      string `json:"description"`
			DefaultAudioLang string `json:"defaultAudioLanguage"`
			DefaultLanguage  string `json:"defaultLanguage"`
			Thumbnails       struct {
				High struct {
					URL string `json:"url"`
				} `json:"high"`
				Medium struct {
					URL string `json:"url"`
				} `json:"medium"`
				Default struct {
					URL string `json:"url"`
				} `json:"default"`
			} `json:"thumbnails"`
		} `json:"snippet"`
		ContentDetails struct {
			Duration string `json:"duration"`
		} `json:"contentDetails"`
	} `json:"items"`
}

// DiscoverCreatorUploads fetches recent uploads from verified channels using playlistItems.list + batched videos.list.
func (y *YouTubeClient) DiscoverCreatorUploads(ctx context.Context, creator CreatorSource, maxPages int) (int, error) {
	if !y.liveEnabled || y.apiKey == "" {
		return 0, ErrYouTubeLiveDisabled
	}
	if y.store == nil {
		return 0, errors.New("store required")
	}
	if maxPages <= 0 {
		maxPages = 2
	}

	resolved := creator
	if !resolved.ChannelVerified || resolved.ChannelID == "" || resolved.UploadsPlaylist == "" {
		var err error
		resolved, err = y.ResolveChannel(ctx, resolved)
		if err != nil {
			return 0, err
		}
	}

	sourceRec := domain.SourceConfig{
		SourceKey:       "youtube:channel:" + resolved.ChannelID,
		Provider:        "youtube",
		Kind:            "creator_channel",
		ChannelID:       resolved.ChannelID,
		ChannelVerified: resolved.ChannelVerified,
		DisplayName:     resolved.DisplayName,
		FeedURL:         "https://www.youtube.com/xml/feeds/videos.xml?channel_id=" + resolved.ChannelID,
		Provenance:      "youtube verified channel uploads",
		Enabled:         true,
	}
	if err := y.store.UpsertSource(ctx, &sourceRec); err != nil {
		return 0, err
	}

	cp, _ := y.store.GetCheckpoint(ctx, "youtube", sourceRec.SourceKey, "uploads")
	lastPub := ""
	if cp != nil {
		lastPub = cp.LastPublishedAt
	}

	var videoIDs []string
	newestPub := lastPub
	pageToken := ""

	for page := 0; page < maxPages; page++ {
		path := "/playlistItems?part=snippet&maxResults=50&playlistId=" + url.QueryEscape(resolved.UploadsPlaylist)
		if pageToken != "" {
			path += "&pageToken=" + url.QueryEscape(pageToken)
		}
		var pl ytPlaylistItemsResp
		if err := y.getJSON(ctx, path, "general", 1, &pl); err != nil {
			return 0, err
		}
		stopEarly := false
		for _, item := range pl.Items {
			vid := strings.TrimSpace(item.Snippet.ResourceID.VideoID)
			if vid == "" {
				continue
			}
			if lastPub != "" && item.Snippet.PublishedAt != "" && item.Snippet.PublishedAt <= lastPub {
				stopEarly = true
				continue
			}
			videoIDs = append(videoIDs, vid)
			if item.Snippet.PublishedAt > newestPub {
				newestPub = item.Snippet.PublishedAt
			}
		}
		if stopEarly || pl.NextPageToken == "" {
			break
		}
		pageToken = pl.NextPageToken
	}

	inserted, err := y.fetchAndStoreVideos(ctx, videoIDs, &sourceRec.ID, "api", "youtube:"+resolved.ChannelID, "youtube verified channel uploads", nil)
	if err != nil {
		return inserted, err
	}
	_ = y.store.SaveCheckpoint(ctx, store.DiscoveryCheckpoint{
		Provider:        "youtube",
		SourceKey:       sourceRec.SourceKey,
		ScopeKey:        "uploads",
		LastPublishedAt: newestPub,
	})
	return inserted, nil
}

// DiscoverTargetedSearch performs show-specific YouTube searches only when targetedSearchEnabled is true.
func (y *YouTubeClient) DiscoverTargetedSearch(ctx context.Context, show domain.CatalogueItem, queries []string, maxResults int) (int, error) {
	if !y.liveEnabled || y.apiKey == "" {
		return 0, ErrYouTubeLiveDisabled
	}
	if !y.targetedSearchEnabled {
		return 0, ErrYouTubeSearchOff
	}
	if y.store == nil {
		return 0, errors.New("store required")
	}
	if maxResults <= 0 || maxResults > 25 {
		maxResults = 10
	}

	totalInserted := 0
	for _, queryText := range queries {
		path := fmt.Sprintf("/search?part=snippet&type=video&maxResults=%d&q=%s", maxResults, url.QueryEscape(queryText))
		var sr struct {
			Items []struct {
				ID struct {
					VideoID string `json:"videoId"`
				} `json:"id"`
			} `json:"items"`
		}
		if err := y.getJSON(ctx, path, "search", 100, &sr); err != nil {
			return totalInserted, err
		}
		var vids []string
		for _, it := range sr.Items {
			if it.ID.VideoID != "" {
				vids = append(vids, it.ID.VideoID)
			}
		}
		seedID := show.ID
		n, err := y.fetchAndStoreVideos(ctx, vids, nil, "api", "youtube:search:"+show.ExternalID, "youtube targeted show search", &seedID)
		totalInserted += n
		if err != nil {
			return totalInserted, err
		}
	}
	return totalInserted, nil
}

func (y *YouTubeClient) fetchAndStoreVideos(ctx context.Context, videoIDs []string, sourceID *int64, sourceKind, sourceRef, permissionBasis string, seedItemID *int64) (int, error) {
	if len(videoIDs) == 0 {
		return 0, nil
	}
	now := time.Now().UTC()
	nowISO := now.Format(time.RFC3339Nano)
	expISO := now.Add(y.nonAuthorizedTTL).Format(time.RFC3339Nano)

	createdTotal := 0
	for start := 0; start < len(videoIDs); start += 50 {
		end := start + 50
		if end > len(videoIDs) {
			end = len(videoIDs)
		}
		path := "/videos?part=snippet,contentDetails&id=" + url.QueryEscape(strings.Join(videoIDs[start:end], ","))
		var vr ytVideosResp
		if err := y.getJSON(ctx, path, "general", 1, &vr); err != nil {
			return createdTotal, err
		}

		for _, item := range vr.Items {
			canon, err := CanonicalizeYouTubeURL("https://www.youtube.com/watch?v=" + item.ID)
			if err != nil {
				continue
			}
			lang := strings.ToLower(strings.TrimSpace(item.Snippet.DefaultAudioLang))
			if lang == "" {
				lang = strings.ToLower(strings.TrimSpace(item.Snippet.DefaultLanguage))
			}
			if lang == "" {
				lang = "en"
			}
			var durPtr *int
			if secs, ok := ParseISO8601Duration(item.ContentDetails.Duration); ok {
				durPtr = &secs
			}
			isShort := durPtr != nil && *durPtr > 0 && *durPtr <= 62

			excerpt := item.Snippet.Description
			if len(excerpt) > 400 {
				excerpt = excerpt[:400]
			}
			thumbURL := firstHTTPS(
				item.Snippet.Thumbnails.High.URL,
				item.Snippet.Thumbnails.Medium.URL,
				item.Snippet.Thumbnails.Default.URL,
			)
			res := domain.DiscoveredResource{
				Provider:            canon.Provider,
				ProviderItemID:      canon.ProviderItemID,
				CanonicalURL:        canon.CanonicalURL,
				SourceID:            sourceID,
				SourceKind:          sourceKind,
				SourceRef:           sourceRef,
				PermissionBasis:     permissionBasis,
				SeedCatalogueItemID: seedItemID,
				ChannelID:           item.Snippet.ChannelID,
				ChannelTitle:        item.Snippet.ChannelTitle,
				ChannelVerified:     strings.HasPrefix(item.Snippet.ChannelID, "UC"),
				Title:               item.Snippet.Title,
				DescriptionExcerpt:  excerpt,
				Language:            lang,
				PublishedAt:         item.Snippet.PublishedAt,
				DurationSeconds:     durPtr,
				ThumbnailURL:        thumbURL,
				IsShort:             isShort,
				RawMetadataJSON:     "{}",
				MetadataFetchedAt:   nowISO,
				MetadataExpiresAt:   expISO,
				ProcessingStatus:    "new",
			}
			created, err := y.store.UpsertDiscoveredResource(ctx, &res)
			if err != nil {
				return createdTotal, err
			}
			if created {
				createdTotal++
			}
		}
	}
	return createdTotal, nil
}

type websubAtomFeed struct {
	Entries []struct {
		VideoID   string `xml:"http://www.youtube.com/xml/schemas/2015 videoId"`
		ChannelID string `xml:"http://www.youtube.com/xml/schemas/2015 channelId"`
		Title     string `xml:"title"`
		Published string `xml:"published"`
		Author    struct {
			Name string `xml:"name"`
		} `xml:"author"`
		Link struct {
			Href string `xml:"href,attr"`
		} `xml:"link"`
	} `xml:"entry"`
}

// ParseWebSubAtomFeed parses YouTube's official Atom XML webhook notifications cleanly.
func ParseWebSubAtomFeed(body []byte, nonAuthTTL time.Duration) ([]domain.DiscoveredResource, error) {
	if nonAuthTTL <= 0 || nonAuthTTL > 720*time.Hour {
		nonAuthTTL = 720 * time.Hour
	}
	var feed websubAtomFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, fmt.Errorf("parse YouTube WebSub XML: %w", err)
	}

	now := time.Now().UTC()
	nowISO := now.Format(time.RFC3339Nano)
	expISO := now.Add(nonAuthTTL).Format(time.RFC3339Nano)

	var out []domain.DiscoveredResource
	for _, e := range feed.Entries {
		rawURL := strings.TrimSpace(e.Link.Href)
		if rawURL == "" && e.VideoID != "" {
			rawURL = "https://www.youtube.com/watch?v=" + e.VideoID
		}
		canon, err := CanonicalizeYouTubeURL(rawURL)
		if err != nil {
			continue
		}
		out = append(out, domain.DiscoveredResource{
			Provider:           canon.Provider,
			ProviderItemID:     canon.ProviderItemID,
			CanonicalURL:       canon.CanonicalURL,
			SourceKind:         "feed",
			SourceRef:          "yt-websub:" + e.ChannelID,
			PermissionBasis:    "youtube websub notification lead",
			ChannelID:          strings.TrimSpace(e.ChannelID),
			ChannelTitle:       strings.TrimSpace(e.Author.Name),
			ChannelVerified:    strings.HasPrefix(strings.TrimSpace(e.ChannelID), "UC"),
			Title:              strings.TrimSpace(e.Title),
			Language:           "en",
			PublishedAt:        strings.TrimSpace(e.Published),
			MetadataFetchedAt:  nowISO,
			MetadataExpiresAt:  expISO,
			ProcessingStatus:   "new",
			RawMetadataJSON:    "{}",
			DescriptionExcerpt: "",
		})
	}
	return out, nil
}

var isoDurRe = regexp.MustCompile(`^PT(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?$`)

// ParseISO8601Duration converts YouTube PT#H#M#S strings to seconds.
func ParseISO8601Duration(raw string) (int, bool) {
	m := isoDurRe.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return 0, false
	}
	total := 0
	if m[1] != "" {
		h, _ := strconv.Atoi(m[1])
		total += h * 3600
	}
	if m[2] != "" {
		min, _ := strconv.Atoi(m[2])
		total += min * 60
	}
	if m[3] != "" {
		s, _ := strconv.Atoi(m[3])
		total += s
	}
	return total, true
}

func firstHTTPS(urls ...string) string {
	for _, u := range urls {
		trimmed := strings.TrimSpace(u)
		if strings.HasPrefix(trimmed, "https://") {
			return trimmed
		}
	}
	return ""
}
