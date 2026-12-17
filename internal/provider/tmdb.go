package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/catalogue"
	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/httpx"
	"github.com/applifted/extrasdb-indexer/internal/logging"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

// ErrTMDBDisabled indicates TMDB live calls are disabled or lack credentials.
var ErrTMDBDisabled = errors.New("live TMDB provider is disabled or missing TMDB_API_KEY")

// TMDBClient implements live TMDB v3 metadata + video discovery + catalogue generation,
// plus offline fixture video extraction from catalogue_metadata.json.
type TMDBClient struct {
	baseURL    string
	apiKey     string
	enabled    bool
	cacheTTL   time.Duration
	httpClient *http.Client
	limiter    *httpx.RateLimiter
	retry      httpx.RetryPolicy
	store      *store.Store
}

// NewTMDBClient constructs a TMDB v3 client. When enabled=false or apiKey="", live HTTP calls refuse cleanly.
func NewTMDBClient(opts struct {
	BaseURL    string
	APIKey     string
	Enabled    bool
	CacheTTL   time.Duration
	RPS        float64
	Burst      int
	HTTPClient *http.Client
	Store      *store.Store
}) *TMDBClient {
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if base == "" {
		base = "https://api.themoviedb.org/3"
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	ttl := opts.CacheTTL
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	return &TMDBClient{
		baseURL:    base,
		apiKey:     strings.TrimSpace(opts.APIKey),
		enabled:    opts.Enabled,
		cacheTTL:   ttl,
		httpClient: client,
		limiter:    httpx.NewRateLimiter(opts.RPS, opts.Burst),
		retry:      httpx.DefaultRetryPolicy(),
		store:      opts.Store,
	}
}

func (c *TMDBClient) isLiveReady() bool {
	return c.enabled && c.apiKey != ""
}

func (c *TMDBClient) getJSON(ctx context.Context, pathAndQuery, bucket string, out any) error {
	if !c.isLiveReady() {
		return ErrTMDBDisabled
	}

	u, err := url.Parse(c.baseURL + pathAndQuery)
	if err != nil {
		return errors.New(logging.RedactString(err.Error()))
	}
	q := u.Query()
	// Use TMDB v3 api_key parameter only when bearer token isn't supplied; avoid logging full URL.
	useBearer := strings.Count(c.apiKey, ".") == 2
	if !useBearer {
		q.Set("api_key", c.apiKey)
		u.RawQuery = q.Encode()
	}

	targetURL := u.String()
	resp, body, err := httpx.DoWithRetry(ctx, c.httpClient, c.limiter, c.retry, 8*1024*1024, func(ctx context.Context) (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		if useBearer {
			req.Header.Set("Authorization", "Bearer "+c.apiKey)
		}
		return req, nil
	})
	if c.store != nil {
		_ = c.store.RecordAPIUsage(ctx, "tmdb", bucket, 1, 1)
	}
	if err != nil {
		return errors.New(logging.RedactString(err.Error()))
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("tmdb HTTP %d on %s", resp.StatusCode, u.Path)
	}
	return json.Unmarshal(body, out)
}

type tmdbTVDetailResp struct {
	ID               int      `json:"id"`
	Name             string   `json:"name"`
	OriginalName     string   `json:"original_name"`
	OriginalLanguage string   `json:"original_language"`
	OriginCountry    []string `json:"origin_country"`
	FirstAirDate     string   `json:"first_air_date"`
	ExternalIDs      *struct {
		IMDbID string `json:"imdb_id"`
		TVDBID int    `json:"tvdb_id"`
	} `json:"external_ids"`
	AlternativeTitles *struct {
		Results []struct {
			Title string `json:"title"`
		} `json:"results"`
	} `json:"alternative_titles"`
	Seasons []struct {
		SeasonNumber int    `json:"season_number"`
		EpisodeCount int    `json:"episode_count"`
		AirDate      string `json:"air_date"`
	} `json:"seasons"`
	Videos *tmdbVideosResp `json:"videos"`
}

type tmdbSeasonDetailResp struct {
	SeasonNumber int `json:"season_number"`
	Episodes     []struct {
		EpisodeNumber int    `json:"episode_number"`
		Name          string `json:"name"`
		AirDate       string `json:"air_date"`
	} `json:"episodes"`
	Videos *tmdbVideosResp `json:"videos"`
}

type tmdbMovieDetailResp struct {
	ID               int    `json:"id"`
	Title            string `json:"title"`
	OriginalTitle    string `json:"original_title"`
	OriginalLanguage string `json:"original_language"`
	ReleaseDate      string `json:"release_date"`
	ExternalIDs      *struct {
		IMDbID string `json:"imdb_id"`
	} `json:"external_ids"`
	AlternativeTitles *struct {
		Titles []struct {
			Title string `json:"title"`
		} `json:"titles"`
	} `json:"alternative_titles"`
	Videos *tmdbVideosResp `json:"videos"`
}

type tmdbVideosResp struct {
	Results []struct {
		Key         string `json:"key"`
		Name        string `json:"name"`
		Site        string `json:"site"`
		Type        string `json:"type"`
		ISO639_1    string `json:"iso_639_1"`
		Official    bool   `json:"official"`
		PublishedAt string `json:"published_at"`
	} `json:"results"`
}

// ResolveWorkMetadata satisfies catalogue.MetadataResolver using live TMDB v3 API.
func (c *TMDBClient) ResolveWorkMetadata(ctx context.Context, item domain.CatalogueItem) (*catalogue.WorkMetadata, error) {
	if !c.isLiveReady() {
		return nil, ErrTMDBDisabled
	}

	if item.Kind == domain.MediaKindMovie {
		var mv tmdbMovieDetailResp
		if err := c.getJSON(ctx, fmt.Sprintf("/movie/%s?append_to_response=external_ids,alternative_titles,videos", item.ExternalID), "metadata", &mv); err != nil {
			return nil, err
		}
		meta := &catalogue.WorkMetadata{
			Provider:         "tmdb",
			Kind:             domain.MediaKindMovie,
			ExternalID:       item.ExternalID,
			Title:            mv.Title,
			OriginalTitle:    mv.OriginalTitle,
			ReleaseYear:      parseYearPrefix(mv.ReleaseDate),
			OriginalLanguage: mv.OriginalLanguage,
			ExternalIDs:      map[string]string{},
			Source:           "tmdb_api",
		}
		if mv.ExternalIDs != nil && mv.ExternalIDs.IMDbID != "" {
			meta.ExternalIDs["imdb_id"] = mv.ExternalIDs.IMDbID
		}
		if mv.AlternativeTitles != nil {
			for _, t := range mv.AlternativeTitles.Titles {
				meta.AlternativeTitles = append(meta.AlternativeTitles, t.Title)
			}
		}
		if mv.Videos != nil {
			meta.Videos = append(meta.Videos, convertTMDBVideos(mv.Videos, "movie", nil, nil)...)
		}
		return meta, nil
	}

	var tv tmdbTVDetailResp
	if err := c.getJSON(ctx, fmt.Sprintf("/tv/%s?append_to_response=external_ids,alternative_titles,videos", item.ExternalID), "metadata", &tv); err != nil {
		return nil, err
	}

	meta := &catalogue.WorkMetadata{
		Provider:         "tmdb",
		Kind:             domain.MediaKindTV,
		ExternalID:       item.ExternalID,
		Title:            tv.Name,
		OriginalTitle:    tv.OriginalName,
		ReleaseYear:      parseYearPrefix(tv.FirstAirDate),
		OriginalLanguage: tv.OriginalLanguage,
		ExternalIDs:      map[string]string{},
		Source:           "tmdb_api",
	}
	if len(tv.OriginCountry) > 0 {
		meta.OriginCountry = tv.OriginCountry[0]
	}
	if tv.ExternalIDs != nil {
		if tv.ExternalIDs.IMDbID != "" {
			meta.ExternalIDs["imdb_id"] = tv.ExternalIDs.IMDbID
		}
		if tv.ExternalIDs.TVDBID > 0 {
			meta.ExternalIDs["tvdb_id"] = strconv.Itoa(tv.ExternalIDs.TVDBID)
		}
	}
	if tv.AlternativeTitles != nil {
		for _, t := range tv.AlternativeTitles.Results {
			meta.AlternativeTitles = append(meta.AlternativeTitles, t.Title)
		}
	}
	if tv.Videos != nil {
		meta.Videos = append(meta.Videos, convertTMDBVideos(tv.Videos, "series", nil, nil)...)
	}

	for _, sec := range tv.Seasons {
		var sd tmdbSeasonDetailResp
		if err := c.getJSON(ctx, fmt.Sprintf("/tv/%s/season/%d?append_to_response=videos", item.ExternalID, sec.SeasonNumber), "metadata", &sd); err != nil {
			return nil, err
		}
		complete := len(sd.Episodes) > 0 && sec.EpisodeCount > 0 && len(sd.Episodes) >= sec.EpisodeCount
		meta.Seasons = append(meta.Seasons, catalogue.SeasonSummary{
			SeasonNumber: sec.SeasonNumber,
			EpisodeCount: sec.EpisodeCount,
			IsComplete:   complete,
		})
		sNum := sec.SeasonNumber
		if sd.Videos != nil {
			meta.Videos = append(meta.Videos, convertTMDBVideos(sd.Videos, "season", &sNum, nil)...)
		}
		for _, ep := range sd.Episodes {
			meta.Episodes = append(meta.Episodes, catalogue.EpisodeMeta{
				SeasonNumber:  sec.SeasonNumber,
				EpisodeNumber: ep.EpisodeNumber,
				Title:         ep.Name,
				AirDate:       ep.AirDate,
			})
		}
	}
	return meta, nil
}

// TMDBDiscoverOptions filters which TMDB video associations are ingested.
type TMDBDiscoverOptions struct {
	OfficialOnly    bool
	SkipPromos      bool
	IncludeEpisodes bool
}

// DiscoverVideosLive fetches series, season, episode, or movie videos from live TMDB API and saves them cleanly.
func (c *TMDBClient) DiscoverVideosLive(ctx context.Context, st *store.Store, items []domain.CatalogueItem) (int, error) {
	return c.DiscoverVideosLiveWithOptions(ctx, st, items, TMDBDiscoverOptions{IncludeEpisodes: true})
}

// DiscoverVideosLiveWithOptions fetches TMDB videos with filtering (e.g. official studio clips, skipping trailers/teasers).
func (c *TMDBClient) DiscoverVideosLiveWithOptions(ctx context.Context, st *store.Store, items []domain.CatalogueItem, opts TMDBDiscoverOptions) (int, error) {
	if !c.isLiveReady() {
		return 0, ErrTMDBDisabled
	}
	if st == nil {
		return 0, errors.New("store required")
	}

	inserted := 0
	for _, item := range items {
		meta, err := c.ResolveWorkMetadata(ctx, item)
		if err != nil {
			return inserted, err
		}
		n, err := c.ingestVideoList(ctx, st, item, meta.Videos, opts)
		inserted += n
		if err != nil {
			return inserted, err
		}

		if opts.IncludeEpisodes && item.Kind == domain.MediaKindTV {
			eps, err := st.ListEpisodesForWork(ctx, item.ID)
			if err != nil {
				return inserted, err
			}
			for _, ep := range eps {
				if ep.IsSeasonRecord || ep.EpisodeNumber < 1 {
					continue
				}
				var ev tmdbVideosResp
				if err := c.getJSON(ctx, fmt.Sprintf("/tv/%s/season/%d/episode/%d/videos", item.ExternalID, ep.SeasonNumber, ep.EpisodeNumber), "videos", &ev); err != nil {
					return inserted, err
				}
				sNum, eNum := ep.SeasonNumber, ep.EpisodeNumber
				n, err := c.ingestVideoList(ctx, st, item, convertTMDBVideos(&ev, "episode", &sNum, &eNum), opts)
				inserted += n
				if err != nil {
					return inserted, err
				}
			}
		}
	}
	return inserted, nil
}

// DiscoverVideosFromFixture extracts TMDB official video references from offline catalogue_metadata.json.
func (c *TMDBClient) DiscoverVideosFromFixture(ctx context.Context, st *store.Store, resolver *catalogue.FixtureMetadataResolver, items []domain.CatalogueItem) (int, error) {
	if st == nil || resolver == nil {
		return 0, errors.New("store and fixture resolver required")
	}
	inserted := 0
	for _, item := range items {
		meta, err := resolver.ResolveWorkMetadata(ctx, item)
		if err != nil || meta == nil {
			continue
		}
		n, err := c.ingestVideoList(ctx, st, item, meta.Videos, TMDBDiscoverOptions{IncludeEpisodes: true})
		inserted += n
		if err != nil {
			return inserted, err
		}
	}
	return inserted, nil
}

func (c *TMDBClient) ingestVideoList(ctx context.Context, st *store.Store, item domain.CatalogueItem, videos []catalogue.VideoMeta, opts TMDBDiscoverOptions) (int, error) {
	now := time.Now().UTC()
	nowISO := now.Format(time.RFC3339Nano)
	expISO := now.Add(c.cacheTTL).Format(time.RFC3339Nano)

	src := domain.SourceConfig{
		SourceKey:       "tmdb:videos:" + item.ExternalID,
		Provider:        "tmdb",
		Kind:            "api",
		DisplayName:     "TMDB Videos (" + item.DisplayName + ")",
		Provenance:      "tmdb videos association",
		Enabled:         true,
		ChannelVerified: true,
	}
	_ = st.UpsertSource(ctx, &src)

	createdCount := 0
	for _, v := range videos {
		if !strings.EqualFold(v.Site, "YouTube") {
			continue
		}
		if opts.OfficialOnly && !v.Official {
			continue
		}
		if opts.SkipPromos && isPromoTMDBType(v.Type, v.Name) {
			continue
		}
		rawURL := "https://www.youtube.com/watch?v=" + strings.TrimSpace(v.Key)
		canon, err := CanonicalizeYouTubeURL(rawURL)
		if err != nil {
			continue
		}
		title := strings.TrimSpace(v.Name)
		if title == "" {
			title = fmt.Sprintf("%s %s", item.Title, v.Type)
		} else if item.Title != "" && !strings.Contains(strings.ToLower(title), strings.ToLower(item.Title)) {
			title = fmt.Sprintf("%s — %s", item.Title, title)
		}
		if v.Scope == "episode" && v.Season != nil && v.Episode != nil && !strings.Contains(strings.ToLower(title), "episode") && !strings.Contains(strings.ToLower(title), fmt.Sprintf("s%02de%02d", *v.Season, *v.Episode)) {
			title = fmt.Sprintf("%s S%02dE%02d %s (%s)", item.Title, *v.Season, *v.Episode, title, v.Type)
		} else if v.Scope == "season" && v.Season != nil && !strings.Contains(strings.ToLower(title), "season") {
			title = fmt.Sprintf("%s Season %d %s (%s)", item.Title, *v.Season, title, v.Type)
		}
		if v.Type != "" && !strings.Contains(strings.ToLower(title), strings.ToLower(v.Type)) {
			title = fmt.Sprintf("%s [%s]", title, v.Type)
		}
		lang := strings.ToLower(strings.TrimSpace(v.Language))
		if lang == "" {
			lang = "en"
		}
		permBasis := "tmdb video link association metadata"
		var chTitle string
		if v.Official {
			permBasis = "tmdb official studio video reference"
			chTitle = "Official Studio"
		}
		seedID := item.ID
		res := domain.DiscoveredResource{
			Provider:            canon.Provider,
			ProviderItemID:      canon.ProviderItemID,
			CanonicalURL:        canon.CanonicalURL,
			SourceID:            &src.ID,
			SourceKind:          "api",
			SourceRef:           fmt.Sprintf("tmdb:%s:%s:video:%s", item.Kind, item.ExternalID, v.Key),
			PermissionBasis:     permBasis,
			SeedCatalogueItemID: &seedID,
			ChannelTitle:        chTitle,
			ChannelVerified:     v.Official,
			Title:               title,
			DescriptionExcerpt:  fmt.Sprintf("TMDB %s %s video", v.Scope, v.Type),
			Language:            lang,
			PublishedAt:         v.PublishedAt,
			MetadataFetchedAt:   nowISO,
			MetadataExpiresAt:   expISO,
			ProcessingStatus:    "new",
		}
		created, err := st.UpsertDiscoveredResource(ctx, &res)
		if err != nil {
			return createdCount, err
		}
		if created {
			createdCount++
		}
	}
	return createdCount, nil
}

// GenerateCatalogue implements catalogue.CatalogueGenerator for future opt-in expansion beyond the initial 10 shows.
func (c *TMDBClient) GenerateCatalogue(ctx context.Context, opts catalogue.GenerateOptions) ([]catalogue.ShowDefinition, error) {
	if !c.isLiveReady() {
		return nil, ErrTMDBDisabled
	}
	if opts.Limit <= 0 {
		opts.Limit = 10
	}
	kind := opts.Kind
	if kind == "" {
		kind = domain.MediaKindTV
	}

	if opts.Strategy == catalogue.StrategyExplicitIDs {
		out := make([]catalogue.ShowDefinition, 0, len(opts.ExplicitIDs))
		for _, id := range opts.ExplicitIDs {
			if len(out) >= opts.Limit {
				break
			}
			meta, err := c.ResolveWorkMetadata(ctx, domain.CatalogueItem{Provider: "tmdb", Kind: kind, ExternalID: id})
			if err != nil {
				return nil, err
			}
			out = append(out, catalogue.ShowDefinition{
				Provider:         "tmdb",
				Kind:             string(kind),
				TMDBID:           id,
				Title:            meta.Title,
				OriginalTitle:    meta.OriginalTitle,
				ReleaseYear:      meta.ReleaseYear,
				OriginalLanguage: meta.OriginalLanguage,
				OriginCountry:    meta.OriginCountry,
				Aliases:          meta.AlternativeTitles,
			})
		}
		return out, nil
	}

	var path string
	switch opts.Strategy {
	case catalogue.StrategyPopularity:
		minVotes := opts.MinVotes
		if minVotes <= 0 {
			minVotes = 200
		}
		path = fmt.Sprintf("/discover/%s?sort_by=popularity.desc&vote_count.gte=%d&page=1", kind, minVotes)
		if opts.MinReleaseYear > 0 {
			if kind == domain.MediaKindMovie {
				path += fmt.Sprintf("&primary_release_date.gte=%d-01-01", opts.MinReleaseYear)
			} else {
				path += fmt.Sprintf("&first_air_date.gte=%d-01-01", opts.MinReleaseYear)
			}
		}
	case catalogue.StrategyTopRated:
		minVotes := opts.MinVotes
		if minVotes <= 0 {
			minVotes = 500
		}
		path = fmt.Sprintf("/discover/%s?sort_by=vote_average.desc&vote_count.gte=%d&page=1", kind, minVotes)
	case catalogue.StrategyMostVoted:
		path = fmt.Sprintf("/discover/%s?sort_by=vote_count.desc&page=1", kind)
	case catalogue.StrategyTrending:
		path = fmt.Sprintf("/trending/%s/week?page=1", kind)
	default:
		return nil, fmt.Errorf("unsupported generation strategy %q", opts.Strategy)
	}

	var resp struct {
		Results []struct {
			ID            int    `json:"id"`
			Name          string `json:"name"`
			Title         string `json:"title"`
			OriginalName  string `json:"original_name"`
			OriginalTitle string `json:"original_title"`
			OriginalLang  string `json:"original_language"`
			FirstAirDate  string `json:"first_air_date"`
			ReleaseDate   string `json:"release_date"`
		} `json:"results"`
	}
	if err := c.getJSON(ctx, path, "generate", &resp); err != nil {
		return nil, err
	}

	out := make([]catalogue.ShowDefinition, 0, opts.Limit)
	for _, r := range resp.Results {
		if len(out) >= opts.Limit {
			break
		}
		t := r.Name
		if t == "" {
			t = r.Title
		}
		ot := r.OriginalName
		if ot == "" {
			ot = r.OriginalTitle
		}
		yr := parseYearPrefix(r.FirstAirDate)
		if yr == nil {
			yr = parseYearPrefix(r.ReleaseDate)
		}
		out = append(out, catalogue.ShowDefinition{
			Provider:         "tmdb",
			Kind:             string(kind),
			TMDBID:           strconv.Itoa(r.ID),
			Title:            t,
			OriginalTitle:    ot,
			ReleaseYear:      yr,
			OriginalLanguage: r.OriginalLang,
		})
	}
	return out, nil
}

func convertTMDBVideos(v *tmdbVideosResp, scope string, season, episode *int) []catalogue.VideoMeta {
	if v == nil {
		return nil
	}
	var out []catalogue.VideoMeta
	for _, r := range v.Results {
		out = append(out, catalogue.VideoMeta{
			Key:         r.Key,
			Name:        r.Name,
			Site:        r.Site,
			Type:        r.Type,
			Language:    r.ISO639_1,
			Official:    r.Official,
			Scope:       scope,
			Season:      season,
			Episode:     episode,
			PublishedAt: r.PublishedAt,
		})
	}
	return out
}

func isPromoTMDBType(t, name string) bool {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "trailer", "teaser", "opening credits":
		return true
	case "clip":
		low := strings.ToLower(name)
		for _, keep := range []string{"deleted", "extended", "behind", "featurette", "blooper", "gag", "recap", "making", "inside", "interview"} {
			if strings.Contains(low, keep) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func parseYearPrefix(dateStr string) *int {
	if len(dateStr) < 4 {
		return nil
	}
	y, err := strconv.Atoi(dateStr[:4])
	if err != nil || y < 1888 || y > 2100 {
		return nil
	}
	return &y
}
