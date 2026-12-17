package extrasdb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/httpx"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

const (
	MaxPayloadBytes     = 32 * 1024
	MaxWorkPayloadBytes = 512 * 1024
)

// APIError represents a structured HTTP error envelope returned by ExtrasDB.
type APIError struct {
	HTTPStatus int
	Code       string
	Message    string
	RequestID  string
	RetryAfter time.Duration
	Permanent  bool
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("extrasdb HTTP %d (%s): %s [req=%s]", e.HTTPStatus, e.Code, e.Message, e.RequestID)
	}
	return fmt.Sprintf("extrasdb HTTP %d: %s [req=%s]", e.HTTPStatus, e.Message, e.RequestID)
}

// Client communicates exclusively with ExtrasDB's versioned internal HTTP API.
// It never accesses Cloudflare D1 directly and requires only producer scopes
// (works:write, candidates:write, candidates:read).
type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
	limiter    *httpx.RateLimiter
	retry      httpx.RetryPolicy
}

// NewClient constructs an authenticated ExtrasDB HTTP client.
func NewClient(opts struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
	RPS        float64
	Burst      int
	MaxRetries int
	Timeout    time.Duration
}) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(opts.BaseURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid ExtrasDB base URL %q", opts.BaseURL)
	}
	if u.User != nil {
		return nil, errors.New("ExtrasDB base URL must not contain embedded credentials")
	}
	host := strings.ToLower(u.Hostname())
	isLocal := host == "127.0.0.1" || host == "localhost" || host == "::1" || strings.HasSuffix(host, ".localhost")
	if !isLocal && u.Scheme != "https" {
		return nil, fmt.Errorf("ExtrasDB base URL must use https for non-local hosts: %q", opts.BaseURL)
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	hc := opts.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: timeout}
	}
	rp := httpx.DefaultRetryPolicy()
	if opts.MaxRetries >= 0 {
		rp.MaxRetries = opts.MaxRetries
	}
	return &Client{
		baseURL:    u.Scheme + "://" + u.Host,
		token:      strings.TrimSpace(opts.Token),
		httpClient: hc,
		limiter:    httpx.NewRateLimiter(opts.RPS, opts.Burst),
		retry:      rp,
	}, nil
}

// BaseURL returns the normalized ExtrasDB origin.
func (c *Client) BaseURL() string {
	return c.baseURL
}

// WorkSeasonInput describes one season entry on POST /internal/v1/works.
type WorkSeasonInput struct {
	SeasonNumber int     `json:"season_number"`
	Name         *string `json:"name,omitempty"`
	Overview     *string `json:"overview,omitempty"`
	PosterPath   *string `json:"poster_path,omitempty"`
	AirDate      *string `json:"air_date,omitempty"`
	EpisodeCount *int    `json:"episode_count,omitempty"`
}

// WorkEpisodeInput describes one episode entry on POST /internal/v1/works.
type WorkEpisodeInput struct {
	SeasonNumber   int     `json:"season_number"`
	EpisodeNumber  int     `json:"episode_number"`
	Name           *string `json:"name,omitempty"`
	Overview       *string `json:"overview,omitempty"`
	StillPath      *string `json:"still_path,omitempty"`
	AirDate        *string `json:"air_date,omitempty"`
	RuntimeMinutes *int    `json:"runtime_minutes,omitempty"`
}

// WorkPayload describes POST /internal/v1/works input (v1 + v3 artwork/seasons/episodes).
type WorkPayload struct {
	SchemaVersion    int                `json:"schema_version"`
	Provider         string             `json:"provider"`
	Kind             string             `json:"kind"`
	ID               string             `json:"id"`
	DisplayName      string             `json:"display_name"`
	ReleaseYear      *int               `json:"release_year,omitempty"`
	Overview         *string            `json:"overview,omitempty"`
	PosterPath       *string            `json:"poster_path,omitempty"`
	BackdropPath     *string            `json:"backdrop_path,omitempty"`
	VoteAverage      *float64           `json:"vote_average,omitempty"`
	Popularity       *float64           `json:"popularity,omitempty"`
	OriginalLanguage *string            `json:"original_language,omitempty"`
	Status           *string            `json:"status,omitempty"`
	Seasons          []WorkSeasonInput  `json:"seasons,omitempty"`
	Episodes         []WorkEpisodeInput `json:"episodes,omitempty"`
}

// WorkResponse describes GET/POST /internal/v1/works responses.
type WorkResponse struct {
	Created bool `json:"created"`
	Work    struct {
		ID               string   `json:"id"`
		MediaKind        string   `json:"media_kind"`
		DisplayName      string   `json:"display_name"`
		ReleaseYear      *int     `json:"release_year"`
		Overview         *string  `json:"overview,omitempty"`
		PosterPath       *string  `json:"poster_path,omitempty"`
		BackdropPath     *string  `json:"backdrop_path,omitempty"`
		VoteAverage      *float64 `json:"vote_average,omitempty"`
		Popularity       *float64 `json:"popularity,omitempty"`
		OriginalLanguage *string  `json:"original_language,omitempty"`
		Status           *string  `json:"status,omitempty"`
	} `json:"work"`
	ExternalID struct {
		Provider string `json:"provider"`
		Kind     string `json:"kind"`
		ID       string `json:"id"`
	} `json:"external_id"`
	SeasonsUpserted  int    `json:"seasons_upserted,omitempty"`
	EpisodesUpserted int    `json:"episodes_upserted,omitempty"`
	RequestID        string `json:"request_id"`
}

// CandidatePayload mirrors ExtrasDB CandidateSubmissionSchema (v1 + additive v3 metadata fields).
type CandidatePayload struct {
	SchemaVersion            int                      `json:"schema_version"`
	Source                   CandidateSourcePayload   `json:"source"`
	Resource                 CandidateResourcePayload `json:"resource"`
	Target                   CandidateTargetPayload   `json:"target"`
	Category                 domain.ExtrasDBCategory  `json:"category"`
	Subcategory              domain.Subcategory       `json:"subcategory,omitempty"`
	Confidence               *float64                 `json:"confidence,omitempty"`
	Signals                  []string                 `json:"signals,omitempty"`
	MatchSignals             any                      `json:"match_signals,omitempty"`
	MatchVersion             int                      `json:"match_version,omitempty"`
	MatchOutcome             string                   `json:"match_outcome,omitempty"`
	MediaConfidence          *float64                 `json:"media_confidence,omitempty"`
	CoordinateConfidence     *float64                 `json:"coordinate_confidence,omitempty"`
	ClassificationConfidence *float64                 `json:"classification_confidence,omitempty"`
	SpoilerConfidence        *float64                 `json:"spoiler_confidence,omitempty"`
	Spoilers                 domain.SpoilerSpec       `json:"spoilers"`
	Evidence                 string                   `json:"evidence"`
}

type CandidateSourcePayload struct {
	Kind            string `json:"kind"`
	Reference       string `json:"reference"`
	PermissionBasis string `json:"permission_basis,omitempty"`
}

type CandidateResourcePayload struct {
	Kind            string  `json:"kind"`
	URL             string  `json:"url"`
	Language        string  `json:"language"`
	Creator         *string `json:"creator,omitempty"`
	Title           *string `json:"title,omitempty"`
	ThumbnailURL    *string `json:"thumbnail_url,omitempty"`
	DurationSeconds *int    `json:"duration_seconds,omitempty"`
	CreatorName     *string `json:"creator_name,omitempty"`
	CreatorID       *string `json:"creator_id,omitempty"`
	PublishedAt     *string `json:"published_at,omitempty"`
}

type CandidateTargetPayload struct {
	Provider string `json:"provider"`
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Season   *int   `json:"season,omitempty"`
	Episode  *int   `json:"episode,omitempty"`
	Order    string `json:"order"`
}

// ValidateCandidateResult holds server-side zero-write dry-run output.
type ValidateCandidateResult struct {
	Valid            bool   `json:"valid"`
	WouldOutcome     string `json:"would_outcome"`
	CanonicalURL     string `json:"canonical_url"`
	WorkRegistered   bool   `json:"work_registered"`
	ResourceDisabled bool   `json:"resource_disabled"`
	ExistingMapping  *struct {
		ID          string `json:"id"`
		ReviewState string `json:"review_state"`
		Version     int    `json:"version"`
		Category    string `json:"category"`
		Subcategory string `json:"subcategory"`
		TargetID    string `json:"target_id"`
		ResourceID  string `json:"resource_id"`
	} `json:"existing_mapping"`
	RequestID string `json:"request_id"`
}

// SubmitCandidateResult holds POST /internal/v1/candidates output.
type SubmitCandidateResult struct {
	HTTPStatus int
	Replayed   bool
	Outcome    string `json:"outcome"`
	Mapping    struct {
		ID           string `json:"id"`
		ReviewState  string `json:"review_state"`
		Version      int    `json:"version"`
		Category     string `json:"category"`
		Subcategory  string `json:"subcategory"`
		TargetID     string `json:"target_id"`
		ResourceID   string `json:"resource_id"`
		CanonicalURL string `json:"canonical_url"`
	} `json:"mapping"`
	RequestID string `json:"request_id"`
}

// RemoteCandidateItem matches GET /internal/v1/candidates items.
type RemoteCandidateItem struct {
	ID              string  `json:"id"`
	ReviewState     string  `json:"review_state"`
	Version         int     `json:"version"`
	HumanCorrected  bool    `json:"human_corrected"`
	CorrectedFromID *string `json:"corrected_from_id"`
	SupersededByID  *string `json:"superseded_by_id"`
	Category        string  `json:"category"`
	Subcategory     string  `json:"subcategory"`
	Target          struct {
		ID       string `json:"id"`
		Scope    string `json:"scope"`
		Season   *int   `json:"season"`
		Episode  *int   `json:"episode"`
		Ordering string `json:"ordering"`
	} `json:"target"`
	Resource struct {
		ID           string `json:"id"`
		Provider     string `json:"provider"`
		CanonicalURL string `json:"canonical_url"`
		Availability string `json:"availability"`
	} `json:"resource"`
	CreatedAt  string  `json:"created_at"`
	UpdatedAt  string  `json:"updated_at"`
	ReviewedAt *string `json:"reviewed_at"`
}

// RemoteCandidateListResponse holds paginated GET /internal/v1/candidates results.
type RemoteCandidateListResponse struct {
	Work       *WorkResponse         `json:"-"`
	Items      []RemoteCandidateItem `json:"items"`
	NextCursor *string               `json:"next_cursor"`
	RequestID  string                `json:"request_id"`
}

// ModerationMappingsQuery configures GET /internal/v1/moderation/mappings.
type ModerationMappingsQuery struct {
	Status        string
	Kind          string
	WorkID        string
	Category      string
	Query         string
	MinConfidence *float64
	MaxConfidence *float64
	Sort          string
	Limit         int
	Offset        int
}

// ModerationMappingItem matches items returned by GET /internal/v1/moderation/mappings.
type ModerationMappingItem struct {
	ID                       string             `json:"id"`
	Version                  int                `json:"version"`
	ReviewState              string             `json:"review_state"`
	StatusBucket             string             `json:"status_bucket"`
	Category                 string             `json:"category"`
	Subcategory              *string            `json:"subcategory"`
	Spoilers                 domain.SpoilerSpec `json:"spoilers"`
	Evidence                 string             `json:"evidence"`
	MatchConfidence          *float64           `json:"match_confidence"`
	MediaConfidence          *float64           `json:"media_confidence"`
	CoordinateConfidence     *float64           `json:"coordinate_confidence"`
	ClassificationConfidence *float64           `json:"classification_confidence"`
	SpoilerConfidence        *float64           `json:"spoiler_confidence"`
	MatchVersion             *int               `json:"match_version"`
	MatchOutcome             *string            `json:"match_outcome"`
	HumanCorrected           bool               `json:"human_corrected"`
	CorrectedFromID          *string            `json:"corrected_from_id"`
	SupersededByID           *string            `json:"superseded_by_id"`
	ReviewedBy               *string            `json:"reviewed_by"`
	ReviewedAt               *string            `json:"reviewed_at"`
	CreatedAt                string             `json:"created_at"`
	UpdatedAt                string             `json:"updated_at"`
	Work                     struct {
		ID          string  `json:"id"`
		Provider    string  `json:"provider"`
		Kind        string  `json:"kind"`
		TMDBID      string  `json:"tmdb_id"`
		DisplayName string  `json:"display_name"`
		ReleaseYear *int    `json:"release_year"`
		PosterPath  *string `json:"poster_path"`
	} `json:"work"`
	Target struct {
		ID       string `json:"id"`
		Scope    string `json:"scope"`
		Season   *int   `json:"season"`
		Episode  *int   `json:"episode"`
		Ordering string `json:"ordering"`
	} `json:"target"`
	Resource struct {
		ID                 string  `json:"id"`
		Kind               string  `json:"kind"`
		Provider           string  `json:"provider"`
		CanonicalURL       string  `json:"canonical_url"`
		Title              *string `json:"title"`
		ThumbnailURL       *string `json:"thumbnail_url"`
		DurationSeconds    *int    `json:"duration_seconds"`
		Creator            *string `json:"creator"`
		CreatorName        *string `json:"creator_name"`
		CreatorID          *string `json:"creator_id"`
		PublishedAt        *string `json:"published_at"`
		Language           string  `json:"language"`
		ProvenanceKind     string  `json:"provenance_kind"`
		ProvenanceRef      string  `json:"provenance_ref"`
		Availability       string  `json:"availability"`
		PublicLinkEligible bool    `json:"public_link_eligible"`
		ExportEligible     bool    `json:"export_eligible"`
	} `json:"resource"`
}

// ModerationMappingsResponse holds paginated GET /internal/v1/moderation/mappings results.
type ModerationMappingsResponse struct {
	Items          []ModerationMappingItem `json:"items"`
	Total          int                     `json:"total"`
	Limit          int                     `json:"limit"`
	Offset         int                     `json:"offset"`
	NextOffset     *int                    `json:"next_offset"`
	CountsByStatus map[string]int          `json:"counts_by_status"`
	RequestID      string                  `json:"request_id"`
}

// ResolveWork queries GET /internal/v1/works/tmdb/:kind/:id (`candidates:read`).
func (c *Client) ResolveWork(ctx context.Context, kind, tmdbID string) (*WorkResponse, error) {
	path := fmt.Sprintf("/internal/v1/works/tmdb/%s/%s", url.PathEscape(kind), url.PathEscape(tmdbID))
	var out WorkResponse
	_, err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// BuildWorkPayload constructs a strict WorkRegistrationSchema payload including optional
// artwork, metrics, seasons, and episodes.
func BuildWorkPayload(item domain.CatalogueItem, episodes []domain.EpisodeRecord) WorkPayload {
	display := strings.TrimSpace(item.DisplayName)
	if display == "" {
		display = strings.TrimSpace(item.Title)
	}
	display = truncateRunes(display, 200)

	p := WorkPayload{
		SchemaVersion:    1,
		Provider:         "tmdb",
		Kind:             string(item.Kind),
		ID:               item.ExternalID,
		DisplayName:      display,
		ReleaseYear:      item.ReleaseYear,
		Overview:         optTrimmedStr(item.Overview, 4000),
		PosterPath:       optArtworkPath(item.PosterPath),
		BackdropPath:     optArtworkPath(item.BackdropPath),
		OriginalLanguage: optTrimmedStr(item.OriginalLanguage, 16),
		Status:           optTrimmedStr(item.Status, 64),
	}
	if item.VoteAverage > 0 && item.VoteAverage <= 10 {
		v := item.VoteAverage
		p.VoteAverage = &v
	}
	if item.Popularity > 0 && item.Popularity <= 1_000_000 {
		v := item.Popularity
		p.Popularity = &v
	}

	for _, ep := range episodes {
		if ep.IsSeasonRecord {
			if len(p.Seasons) >= 100 || ep.SeasonNumber < 0 || ep.SeasonNumber > 9999 {
				continue
			}
			var epCountPtr *int
			if ep.EpisodeCount >= 0 && ep.EpisodeCount <= 99999 {
				cnt := ep.EpisodeCount
				epCountPtr = &cnt
			}
			p.Seasons = append(p.Seasons, WorkSeasonInput{
				SeasonNumber: ep.SeasonNumber,
				Name:         optTrimmedStr(ep.Title, 300),
				Overview:     optTrimmedStr(ep.Overview, 4000),
				PosterPath:   optArtworkPath(ep.PosterPath),
				AirDate:      optTrimmedStr(ep.AirDate, 32),
				EpisodeCount: epCountPtr,
			})
			continue
		}
		if len(p.Episodes) >= 2000 || ep.SeasonNumber < 0 || ep.SeasonNumber > 9999 || ep.EpisodeNumber < 1 || ep.EpisodeNumber > 99999 {
			continue
		}
		var rtPtr *int
		if ep.Runtime != nil && *ep.Runtime >= 0 && *ep.Runtime <= 10000 {
			rt := *ep.Runtime
			rtPtr = &rt
		}
		p.Episodes = append(p.Episodes, WorkEpisodeInput{
			SeasonNumber:   ep.SeasonNumber,
			EpisodeNumber:  ep.EpisodeNumber,
			Name:           optTrimmedStr(ep.Title, 300),
			Overview:       optTrimmedStr(ep.Overview, 4000),
			StillPath:      optArtworkPath(ep.StillPath),
			AirDate:        optTrimmedStr(ep.AirDate, 32),
			RuntimeMinutes: rtPtr,
		})
	}
	return p
}

// RegisterWork idempotently calls POST /internal/v1/works (`works:write`).
func (c *Client) RegisterWork(ctx context.Context, item domain.CatalogueItem) (*WorkResponse, error) {
	return c.RegisterWorkWithEpisodes(ctx, item, nil)
}

// RegisterWorkWithEpisodes idempotently registers or refreshes a work along with artwork,
// overview, seasons, and episodes on POST /internal/v1/works (`works:write`).
func (c *Client) RegisterWorkWithEpisodes(ctx context.Context, item domain.CatalogueItem, episodes []domain.EpisodeRecord) (*WorkResponse, error) {
	payload := BuildWorkPayload(item, episodes)
	var out WorkResponse
	_, err := c.doJSONWithLimit(ctx, http.MethodPost, "/internal/v1/works", nil, payload, &out, MaxWorkPayloadBytes)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ValidateCandidate executes read-only dry-run validation via POST /internal/v1/candidates/validate.
func (c *Client) ValidateCandidate(ctx context.Context, payload CandidatePayload) (*ValidateCandidateResult, error) {
	var out ValidateCandidateResult
	_, err := c.doJSON(ctx, http.MethodPost, "/internal/v1/candidates/validate", nil, payload, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// SubmitCandidate posts a candidate idempotently to POST /internal/v1/candidates.
func (c *Client) SubmitCandidate(ctx context.Context, idempotencyKey string, payload CandidatePayload) (*SubmitCandidateResult, error) {
	headers := map[string]string{"Idempotency-Key": idempotencyKey}
	var out SubmitCandidateResult
	resp, err := c.doJSON(ctx, http.MethodPost, "/internal/v1/candidates", headers, payload, &out)
	if err != nil {
		return nil, err
	}
	out.HTTPStatus = resp.StatusCode
	out.Replayed = strings.EqualFold(resp.Header.Get("Idempotency-Replayed"), "true")
	return &out, nil
}

// ListExistingCandidates queries GET /internal/v1/candidates for existing mappings & review state.
func (c *Client) ListExistingCandidates(ctx context.Context, kind, tmdbID, optionalURL string, limit int, cursor string) (*RemoteCandidateListResponse, error) {
	q := url.Values{}
	q.Set("provider", "tmdb")
	q.Set("kind", kind)
	q.Set("id", tmdbID)
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if optionalURL != "" {
		q.Set("url", optionalURL)
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	var out RemoteCandidateListResponse
	_, err := c.doJSON(ctx, http.MethodGet, "/internal/v1/candidates?"+q.Encode(), nil, nil, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// GetCandidateStatus queries GET /internal/v1/candidates/:id.
func (c *Client) GetCandidateStatus(ctx context.Context, mappingID string) (*RemoteCandidateItem, error) {
	var wrapper struct {
		Mapping   RemoteCandidateItem `json:"mapping"`
		RequestID string              `json:"request_id"`
	}
	_, err := c.doJSON(ctx, http.MethodGet, "/internal/v1/candidates/"+url.PathEscape(mappingID), nil, nil, &wrapper)
	if err != nil {
		return nil, err
	}
	return &wrapper.Mapping, nil
}

// ListModerationMappings queries GET /internal/v1/moderation/mappings (`mappings:review`).
func (c *Client) ListModerationMappings(ctx context.Context, query ModerationMappingsQuery) (*ModerationMappingsResponse, error) {
	q := url.Values{}
	if strings.TrimSpace(query.Status) != "" {
		q.Set("status", strings.TrimSpace(query.Status))
	}
	if strings.TrimSpace(query.Kind) != "" {
		q.Set("kind", strings.TrimSpace(query.Kind))
	}
	if strings.TrimSpace(query.WorkID) != "" {
		q.Set("work_id", strings.TrimSpace(query.WorkID))
	}
	if strings.TrimSpace(query.Category) != "" {
		q.Set("category", strings.TrimSpace(query.Category))
	}
	if strings.TrimSpace(query.Query) != "" {
		q.Set("q", strings.TrimSpace(query.Query))
	}
	if query.MinConfidence != nil {
		q.Set("min_confidence", strconv.FormatFloat(*query.MinConfidence, 'f', -1, 64))
	}
	if query.MaxConfidence != nil {
		q.Set("max_confidence", strconv.FormatFloat(*query.MaxConfidence, 'f', -1, 64))
	}
	if strings.TrimSpace(query.Sort) != "" {
		q.Set("sort", strings.TrimSpace(query.Sort))
	}
	if query.Limit > 0 {
		q.Set("limit", strconv.Itoa(query.Limit))
	}
	if query.Offset > 0 {
		q.Set("offset", strconv.Itoa(query.Offset))
	}
	path := "/internal/v1/moderation/mappings"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out ModerationMappingsResponse
	_, err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// HealthCheck probes /healthz cleanly without credentials.
func (c *Client) HealthCheck(ctx context.Context) error {
	var out map[string]any
	_, err := c.doJSON(ctx, http.MethodGet, "/healthz", nil, nil, &out)
	return err
}

func (c *Client) doJSON(ctx context.Context, method, path string, extraHeaders map[string]string, body any, out any) (*http.Response, error) {
	return c.doJSONWithLimit(ctx, method, path, extraHeaders, body, out, MaxPayloadBytes)
}

func (c *Client) doJSONWithLimit(ctx context.Context, method, path string, extraHeaders map[string]string, body any, out any, maxBodyBytes int) (*http.Response, error) {
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return nil, err
		}
		if maxBodyBytes > 0 && len(bodyBytes) > maxBodyBytes {
			return nil, fmt.Errorf("payload size %d exceeds ExtrasDB %d-byte limit", len(bodyBytes), maxBodyBytes)
		}
	}

	targetURL := c.baseURL + path
	resp, rawResp, err := httpx.DoWithRetry(ctx, c.httpClient, c.limiter, c.retry, 2*1024*1024, func(ctx context.Context) (*http.Request, error) {
		var bodyReader *bytes.Reader
		if bodyBytes != nil {
			bodyReader = bytes.NewReader(bodyBytes)
		} else {
			bodyReader = bytes.NewReader(nil)
		}
		req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		return req, nil
	})
	if err != nil {
		return nil, err
	}

	if resp.StatusCode >= 400 {
		var errEnv struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
			RequestID string `json:"request_id"`
		}
		_ = json.Unmarshal(rawResp, &errEnv)
		ra, _ := httpx.ParseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		perm := resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests
		return resp, &APIError{
			HTTPStatus: resp.StatusCode,
			Code:       errEnv.Error.Code,
			Message:    errEnv.Error.Message,
			RequestID:  errEnv.RequestID,
			RetryAfter: ra,
			Permanent:  perm,
		}
	}

	if out != nil && len(rawResp) > 0 {
		if err := json.Unmarshal(rawResp, out); err != nil {
			return resp, fmt.Errorf("decode ExtrasDB JSON response on %s: %w", path, err)
		}
	}
	return resp, nil
}

// ComputeIdempotencyKey deterministically hashes candidate identity + normalized payload
// so repeated runs across crashes or restarts produce identical keys without duplicate writes.
func ComputeIdempotencyKey(prefix string, payload CandidatePayload) (key string, payloadHash string, err error) {
	canonical, err := json.Marshal(payload)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(canonical)
	payloadHash = hex.EncodeToString(sum[:])
	if strings.TrimSpace(prefix) == "" {
		prefix = "idx"
	}
	// Idempotency-Key limit on ExtrasDB is 1..128 [A-Za-z0-9_.:-].
	return fmt.Sprintf("%s-%s", prefix, payloadHash[:24]), payloadHash, nil
}

// BuildCandidatePayload builds a validated v1/v3 CandidatePayload from a local CandidateView + evidence signals.
func BuildCandidatePayload(cv store.CandidateView, signals []domain.MatchSignal, producerLabel string) CandidatePayload {
	c := cv.Candidate
	targetPayload := CandidateTargetPayload{
		Provider: "tmdb",
		Kind:     string(cv.WorkKind),
		ID:       cv.WorkExternalID,
		Season:   c.Target.Season,
		Episode:  c.Target.Episode,
		Order:    "aired",
	}

	isV2 := c.MatchVersion >= 2 || c.MatchTrace != nil

	var creatorPtr *string
	var creatorNamePtr *string
	if trimmedCreator := strings.TrimSpace(cv.ResourceCreator); trimmedCreator != "" {
		v := truncateRunes(trimmedCreator, 160)
		creatorPtr = &v
		if isV2 || cv.ResourceTitle != "" || cv.ResourceCreatorID != "" {
			v2 := v
			creatorNamePtr = &v2
		}
	}

	var durationPtr *int
	if cv.ResourceDurationSeconds != nil && *cv.ResourceDurationSeconds >= 0 && *cv.ResourceDurationSeconds <= 864000 {
		d := *cv.ResourceDurationSeconds
		durationPtr = &d
	}

	var pubPtr *string
	if trimmedPub := strings.TrimSpace(cv.ResourcePublishedAt); len([]rune(trimmedPub)) >= 4 {
		v := truncateRunes(trimmedPub, 64)
		pubPtr = &v
	}

	sourceKind := normalizeSourceKind(cv.SourceKind)
	sourceRef := truncateRunes(strings.TrimSpace(cv.SourceRef), 200)
	if sourceRef == "" {
		sourceRef = fmt.Sprintf("indexer:%d", c.ResourceID)
	}
	perm := truncateRunes(strings.TrimSpace(cv.PermissionBasis), 300)
	if perm == "" {
		perm = "indexed outbound reference link"
	}

	var signalTexts []string
	for _, s := range signals {
		t := truncateRunes(strings.TrimSpace(s.Text), 155)
		if t != "" {
			signalTexts = append(signalTexts, t)
		}
		if len(signalTexts) >= 25 {
			break
		}
	}
	conf := c.CompositeConfidence
	evidenceSummary := truncateRunes(fmt.Sprintf(
		"%s deterministic match (media=%.2f, target=%.2f, category=%.2f, spoiler=%.2f): %s",
		producerLabel, c.MediaConfidence, c.TargetConfidence, c.CategoryConfidence, c.SpoilerConfidence,
		strings.Join(compactStrings(signalTexts, 4), "; "),
	), 950)

	lang := normalizeBCP47(cv.ResourceLang)

	payload := CandidatePayload{
		SchemaVersion: 1,
		Source: CandidateSourcePayload{
			Kind:            sourceKind,
			Reference:       sourceRef,
			PermissionBasis: perm,
		},
		Resource: CandidateResourcePayload{
			Kind:            "video",
			URL:             cv.ResourceURL,
			Language:        lang,
			Creator:         creatorPtr,
			Title:           optTrimmedStr(cv.ResourceTitle, 300),
			ThumbnailURL:    optHttpsURL(cv.ResourceThumbnailURL),
			DurationSeconds: durationPtr,
			CreatorName:     creatorNamePtr,
			CreatorID:       optTrimmedStr(cv.ResourceCreatorID, 160),
			PublishedAt:     pubPtr,
		},
		Target:      targetPayload,
		Category:    c.Category,
		Subcategory: c.Subcategory,
		Confidence:  &conf,
		Signals:     signalTexts,
		Spoilers:    c.Spoilers,
		Evidence:    evidenceSummary,
	}

	if isV2 || c.MediaConfidence > 0 {
		if c.MatchVersion >= 1 {
			payload.MatchVersion = c.MatchVersion
		}
		if c.MatchOutcome != "" {
			payload.MatchOutcome = truncateRunes(string(c.MatchOutcome), 64)
		}
		mc := clampUnit(c.MediaConfidence)
		cc := clampUnit(c.TargetConfidence)
		clc := clampUnit(c.CategoryConfidence)
		sc := clampUnit(c.SpoilerConfidence)
		payload.MediaConfidence = &mc
		payload.CoordinateConfidence = &cc
		payload.ClassificationConfidence = &clc
		payload.SpoilerConfidence = &sc
	}
	if isV2 {
		payload.MatchSignals = buildStructuredMatchSignals(c, signalTexts)
	}
	return payload
}

func buildStructuredMatchSignals(c domain.CandidateAssociation, signalTexts []string) map[string]any {
	out := map[string]any{
		"match_version": c.MatchVersion,
	}
	if c.MatchOutcome != "" {
		out["outcome"] = string(c.MatchOutcome)
	}
	if c.MatchTrace != nil {
		tr := c.MatchTrace
		if tr.DecisionReason != "" {
			out["decision_reason"] = truncateRunes(tr.DecisionReason, 300)
		}
		out["score_difference"] = tr.ScoreDifference
		if len(tr.PositiveEvidence) > 0 {
			out["positive_evidence"] = compactSignalList(tr.PositiveEvidence, 8)
		}
		if len(tr.NegativeEvidence) > 0 {
			out["negative_evidence"] = compactSignalList(tr.NegativeEvidence, 6)
		}
		if len(tr.AmbiguityPenalties) > 0 {
			out["ambiguity_penalties"] = compactSignalList(tr.AmbiguityPenalties, 6)
		}
		if len(tr.CompetingCandidates) > 0 {
			out["competing_candidates"] = compactCompetingCandidates(tr.CompetingCandidates, 4)
		}
		if tr.AIUsed {
			out["ai_used"] = true
			if tr.AIProvider != "" {
				out["ai_provider"] = tr.AIProvider
			}
			if tr.AIDecision != "" {
				out["ai_decision"] = tr.AIDecision
			}
		}
	} else if len(signalTexts) > 0 {
		out["signals"] = signalTexts
	}
	return out
}

func compactSignalList(in []domain.MatchSignal, max int) []domain.MatchSignal {
	if len(in) > max {
		in = in[:max]
	}
	out := make([]domain.MatchSignal, len(in))
	for i, s := range in {
		out[i] = domain.MatchSignal{
			Stage:  truncateRunes(s.Stage, 32),
			Text:   truncateRunes(s.Text, 160),
			Weight: s.Weight,
		}
	}
	return out
}

func compactCompetingCandidates(in []domain.CandidateScoreSummary, max int) []domain.CandidateScoreSummary {
	if len(in) > max {
		in = in[:max]
	}
	out := make([]domain.CandidateScoreSummary, len(in))
	for i, c := range in {
		out[i] = domain.CandidateScoreSummary{
			CatalogueItemID: c.CatalogueItemID,
			ExternalID:      c.ExternalID,
			Title:           truncateRunes(c.Title, 120),
			Score:           c.Score,
			RequireDisambig: c.RequireDisambig,
			MatchedVariant:  truncateRunes(c.MatchedVariant, 80),
			DecisionNote:    truncateRunes(c.DecisionNote, 120),
		}
	}
	return out
}

func optTrimmedStr(raw string, maxRunes int) *string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	v := truncateRunes(trimmed, maxRunes)
	return &v
}

func optArtworkPath(raw string) *string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	if !strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "https://") {
		return nil
	}
	v := truncateRunes(trimmed, 500)
	return &v
}

func optHttpsURL(raw string) *string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < 8 || len(trimmed) > 2048 || !strings.HasPrefix(trimmed, "https://") {
		return nil
	}
	return &trimmed
}

func clampUnit(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func compactStrings(items []string, max int) []string {
	if len(items) == 0 {
		return []string{"verified heuristic match"}
	}
	sorted := make([]string, len(items))
	copy(sorted, items)
	sort.Strings(sorted)
	if len(sorted) > max {
		return sorted[:max]
	}
	return sorted
}

var bcp47Regex = regexp.MustCompile(`^[a-z]{2,3}(-[a-z0-9]{2,8})*$`)

func normalizeBCP47(raw string) string {
	cleaned := strings.ToLower(strings.TrimSpace(raw))
	cleaned = strings.ReplaceAll(cleaned, "_", "-")
	if bcp47Regex.MatchString(cleaned) {
		return cleaned
	}
	if parts := strings.SplitN(cleaned, "-", 2); len(parts) > 0 && bcp47Regex.MatchString(parts[0]) {
		return parts[0]
	}
	return "en"
}

func normalizeSourceKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "curator", "manual":
		return "curator"
	case "api":
		return "api"
	case "fixture":
		return "fixture"
	default:
		return "feed"
	}
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || len(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}
