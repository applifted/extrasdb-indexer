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

const MaxPayloadBytes = 32 * 1024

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

// WorkPayload describes POST /internal/v1/works input.
type WorkPayload struct {
	SchemaVersion int    `json:"schema_version"`
	Provider      string `json:"provider"`
	Kind          string `json:"kind"`
	ID            string `json:"id"`
	DisplayName   string `json:"display_name"`
	ReleaseYear   *int   `json:"release_year,omitempty"`
}

// WorkResponse describes GET/POST /internal/v1/works responses.
type WorkResponse struct {
	Created bool `json:"created"`
	Work    struct {
		ID          string `json:"id"`
		MediaKind   string `json:"media_kind"`
		DisplayName string `json:"display_name"`
		ReleaseYear *int   `json:"release_year"`
	} `json:"work"`
	ExternalID struct {
		Provider string `json:"provider"`
		Kind     string `json:"kind"`
		ID       string `json:"id"`
	} `json:"external_id"`
	RequestID string `json:"request_id"`
}

// CandidatePayload mirrors ExtrasDB CandidateSubmissionSchema (v1 + additive v2 metadata fields).
type CandidatePayload struct {
	SchemaVersion int                      `json:"schema_version"`
	Source        CandidateSourcePayload   `json:"source"`
	Resource      CandidateResourcePayload `json:"resource"`
	Target        CandidateTargetPayload   `json:"target"`
	Category      domain.ExtrasDBCategory  `json:"category"`
	Subcategory   domain.Subcategory       `json:"subcategory,omitempty"`
	Confidence    *float64                 `json:"confidence,omitempty"`
	Signals       []string                 `json:"signals,omitempty"`
	Spoilers      domain.SpoilerSpec       `json:"spoilers"`
	Evidence      string                   `json:"evidence"`
}

type CandidateSourcePayload struct {
	Kind            string `json:"kind"`
	Reference       string `json:"reference"`
	PermissionBasis string `json:"permission_basis,omitempty"`
}

type CandidateResourcePayload struct {
	Kind     string  `json:"kind"`
	URL      string  `json:"url"`
	Language string  `json:"language"`
	Creator  *string `json:"creator,omitempty"`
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
	ID          string `json:"id"`
	ReviewState string `json:"review_state"`
	Version     int    `json:"version"`
	Category    string `json:"category"`
	Subcategory string `json:"subcategory"`
	Target      struct {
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

// RegisterWork idempotently calls POST /internal/v1/works (`works:write`).
func (c *Client) RegisterWork(ctx context.Context, item domain.CatalogueItem) (*WorkResponse, error) {
	payload := WorkPayload{
		SchemaVersion: 1,
		Provider:      "tmdb",
		Kind:          string(item.Kind),
		ID:            item.ExternalID,
		DisplayName:   item.DisplayName,
		ReleaseYear:   item.ReleaseYear,
	}
	var out WorkResponse
	_, err := c.doJSON(ctx, http.MethodPost, "/internal/v1/works", nil, payload, &out)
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

// HealthCheck probes /healthz cleanly without credentials.
func (c *Client) HealthCheck(ctx context.Context) error {
	var out map[string]any
	_, err := c.doJSON(ctx, http.MethodGet, "/healthz", nil, nil, &out)
	return err
}

func (c *Client) doJSON(ctx context.Context, method, path string, extraHeaders map[string]string, body any, out any) (*http.Response, error) {
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return nil, err
		}
		if len(bodyBytes) > MaxPayloadBytes {
			return nil, fmt.Errorf("candidate payload size %d exceeds ExtrasDB 32 KiB limit", len(bodyBytes))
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

// BuildCandidatePayload builds a validated v2 CandidatePayload from a local CandidateView + evidence signals.
func BuildCandidatePayload(cv store.CandidateView, signals []domain.MatchSignal, producerLabel string) CandidatePayload {
	c := cv.Candidate
	var targetPayload CandidateTargetPayload
	targetPayload = CandidateTargetPayload{
		Provider: "tmdb",
		Kind:     string(cv.WorkKind),
		ID:       cv.WorkExternalID,
		Season:   c.Target.Season,
		Episode:  c.Target.Episode,
		Order:    "aired",
	}

	var creatorPtr *string
	if strings.TrimSpace(cv.ResourceCreator) != "" {
		v := truncateRunes(strings.TrimSpace(cv.ResourceCreator), 160)
		creatorPtr = &v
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

	return CandidatePayload{
		SchemaVersion: 1,
		Source: CandidateSourcePayload{
			Kind:            sourceKind,
			Reference:       sourceRef,
			PermissionBasis: perm,
		},
		Resource: CandidateResourcePayload{
			Kind:     "video",
			URL:      cv.ResourceURL,
			Language: lang,
			Creator:  creatorPtr,
		},
		Target:      targetPayload,
		Category:    c.Category,
		Subcategory: c.Subcategory,
		Confidence:  &conf,
		Signals:     signalTexts,
		Spoilers:    c.Spoilers,
		Evidence:    evidenceSummary,
	}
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
