package classify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/domain"
)

const (
	defaultGeminiEndpoint     = "https://generativelanguage.googleapis.com/v1beta"
	defaultGeminiModel        = "gemini-2.5-flash"
	defaultOpenRouterEndpoint = "https://openrouter.ai/api/v1/chat/completions"
	defaultOpenRouterModel    = "google/gemini-2.5-flash"
	defaultAITimeout          = 20 * time.Second
	maxAIResponseBytes        = 1 << 20
)

// AIHint captures optional AI-assisted disambiguation advice for manual-review or
// ambiguous candidates. Deterministic rules and human reviewers remain authoritative.
type AIHint struct {
	Provider           string              `json:"provider"`
	Model              string              `json:"model"`
	Subcategory        domain.Subcategory  `json:"subcategory,omitempty"`
	Spoilers           *domain.SpoilerSpec `json:"spoilers,omitempty"`
	CategoryConfidence float64             `json:"category_confidence,omitempty"`
	SpoilerConfidence  float64             `json:"spoiler_confidence,omitempty"`
	Reasoning          string              `json:"reasoning,omitempty"`
}

// AIClassifier defines the optional post-deterministic classification interface.
type AIClassifier interface {
	Classify(ctx context.Context, res domain.DiscoveredResource, target domain.TargetSpec) (*AIHint, error)
}

// NoopClassifier is the offline-safe default AIClassifier that makes no network calls.
type NoopClassifier struct{}

// Classify performs no network calls and returns (nil, nil) so deterministic outputs stand unchanged.
func (NoopClassifier) Classify(_ context.Context, _ domain.DiscoveredResource, _ domain.TargetSpec) (*AIHint, error) {
	return nil, nil
}

// ErrAIBudgetExceeded is returned when per-run or per-day AI classification limits are reached.
var ErrAIBudgetExceeded = errors.New("ai classification budget exceeded")

// AIBudgetStore tracks persistent daily AI usage (implemented by store.Store).
type AIBudgetStore interface {
	GetTodayAPIUsage(ctx context.Context, provider, bucket string) (requests int, units int, err error)
	RecordAPIUsage(ctx context.Context, provider, bucket string, requestsDelta, unitsDelta int) error
}

// AIBudgetConfig configures per-run and per-day AI classification guardrails.
type AIBudgetConfig struct {
	MaxCallsPerRun          int
	MaxTokensPerRun         int
	MaxDailyBudgetUSD       float64
	EstimatedCostPerCallUSD float64
	Store                   AIBudgetStore
}

// HTTPClassifier implements AIClassifier over Gemini or OpenRouter HTTP APIs when explicitly enabled.
// It makes no network calls until Classify is called.
type HTTPClassifier struct {
	Provider string
	Model    string
	Endpoint string
	Client   *http.Client
	Budget   AIBudgetConfig
	apiKey   string

	mu             sync.Mutex
	runCalls       int
	pendingCalls   int
	runTokens      int
	reservedTokens int
}

// NewClassifier constructs an AIClassifier from configuration values without explicit budget store.
// Prefer NewClassifierWithBudget for production pipelines.
func NewClassifier(provider, model, apiKey string) AIClassifier {
	return NewClassifierWithBudget(provider, model, apiKey, AIBudgetConfig{})
}

// NewClassifierWithBudget constructs a budget-enforcing AIClassifier from configuration values.
// It returns NoopClassifier when provider is disabled, unsupported, or missing an API key.
func NewClassifierWithBudget(provider, model, apiKey string, budget AIBudgetConfig) AIClassifier {
	p := strings.ToLower(strings.TrimSpace(provider))
	key := strings.TrimSpace(apiKey)
	m := strings.TrimSpace(model)

	if key == "" {
		return NoopClassifier{}
	}

	switch p {
	case "", "none", "off", "disabled":
		return NoopClassifier{}
	case "gemini":
		if m == "" {
			m = defaultGeminiModel
		}
		return &HTTPClassifier{
			Provider: "gemini",
			Model:    m,
			Endpoint: defaultGeminiEndpoint,
			Client:   &http.Client{Timeout: defaultAITimeout},
			Budget:   budget,
			apiKey:   key,
		}
	case "openrouter":
		if m == "" {
			m = defaultOpenRouterModel
		}
		return &HTTPClassifier{
			Provider: "openrouter",
			Model:    m,
			Endpoint: defaultOpenRouterEndpoint,
			Client:   &http.Client{Timeout: defaultAITimeout},
			Budget:   budget,
			apiKey:   key,
		}
	default:
		return NoopClassifier{}
	}
}

// Classify sends a bounded prompt to the configured AI provider and validates the structured JSON hint.
func (c *HTTPClassifier) Classify(ctx context.Context, res domain.DiscoveredResource, target domain.TargetSpec) (*AIHint, error) {
	if c == nil || strings.TrimSpace(c.apiKey) == "" {
		return nil, nil
	}
	const estTokens = 400
	if err := c.reserveBudget(ctx, estTokens); err != nil {
		return nil, err
	}
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: defaultAITimeout}
	}

	prompt := buildAIPrompt(res, target)

	var (
		rawText string
		err     error
	)
	switch strings.ToLower(strings.TrimSpace(c.Provider)) {
	case "gemini":
		rawText, err = c.callGemini(ctx, client, prompt)
	case "openrouter":
		rawText, err = c.callOpenRouter(ctx, client, prompt)
	default:
		c.releaseReservation(estTokens)
		return nil, fmt.Errorf("unsupported AI provider %q", c.Provider)
	}
	if err != nil {
		c.releaseReservation(estTokens)
		return nil, err
	}

	c.recordUsage(ctx, estTokens, estTokens)
	return parseAIHintJSON(c.Provider, c.Model, rawText)
}

func (c *HTTPClassifier) reserveBudget(ctx context.Context, estTokens int) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.Budget.MaxCallsPerRun > 0 && c.runCalls+c.pendingCalls >= c.Budget.MaxCallsPerRun {
		return fmt.Errorf("%w: max_calls_per_run (%d) reached", ErrAIBudgetExceeded, c.Budget.MaxCallsPerRun)
	}
	if c.Budget.MaxTokensPerRun > 0 && c.runTokens+c.reservedTokens+estTokens > c.Budget.MaxTokensPerRun && c.runTokens+c.reservedTokens > 0 {
		return fmt.Errorf("%w: max_tokens_per_run (%d) reached", ErrAIBudgetExceeded, c.Budget.MaxTokensPerRun)
	}
	if c.Budget.Store != nil && c.Budget.MaxDailyBudgetUSD > 0 {
		estCost := c.Budget.EstimatedCostPerCallUSD
		if estCost <= 0 {
			estCost = 0.002
		}
		todayCalls, _, err := c.Budget.Store.GetTodayAPIUsage(ctx, "ai", strings.ToLower(c.Provider))
		if err != nil {
			return fmt.Errorf("%w: check daily budget: %w", ErrAIBudgetExceeded, err)
		}
		projected := float64(todayCalls+c.pendingCalls+1) * estCost
		if projected > c.Budget.MaxDailyBudgetUSD+1e-9 {
			return fmt.Errorf("%w: daily budget $%.4f would be exceeded", ErrAIBudgetExceeded, c.Budget.MaxDailyBudgetUSD)
		}
	}
	c.pendingCalls++
	c.reservedTokens += estTokens
	return nil
}

func (c *HTTPClassifier) releaseReservation(estTokens int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pendingCalls > 0 {
		c.pendingCalls--
	}
	if c.reservedTokens >= estTokens {
		c.reservedTokens -= estTokens
	} else {
		c.reservedTokens = 0
	}
}

func (c *HTTPClassifier) recordUsage(ctx context.Context, estTokens, tokens int) {
	if tokens <= 0 {
		tokens = estTokens
	}
	c.mu.Lock()
	if c.pendingCalls > 0 {
		c.pendingCalls--
	}
	if c.reservedTokens >= estTokens {
		c.reservedTokens -= estTokens
	} else {
		c.reservedTokens = 0
	}
	c.runCalls++
	c.runTokens += tokens
	c.mu.Unlock()

	if c.Budget.Store != nil {
		_ = c.Budget.Store.RecordAPIUsage(ctx, "ai", strings.ToLower(c.Provider), 1, tokens)
	}
}

func (c *HTTPClassifier) callGemini(ctx context.Context, client *http.Client, prompt string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(c.Endpoint), "/")
	if base == "" {
		base = defaultGeminiEndpoint
	}
	endpoint := fmt.Sprintf("%s/models/%s:generateContent", base, url.PathEscape(c.Model))

	payload := map[string]any{
		"contents": []map[string]any{
			{
				"parts": []map[string]string{
					{"text": prompt},
				},
			},
		},
		"generationConfig": map[string]any{
			"temperature":      0,
			"responseMimeType": "application/json",
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal gemini request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build gemini request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", c.apiKey)

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("gemini request failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxAIResponseBytes))
	if err != nil {
		return "", fmt.Errorf("read gemini response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("gemini returned status %d", resp.StatusCode)
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("decode gemini response: %w", err)
	}
	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return "", errors.New("gemini response contained no candidate text")
	}
	return parsed.Candidates[0].Content.Parts[0].Text, nil
}

func (c *HTTPClassifier) callOpenRouter(ctx context.Context, client *http.Client, prompt string) (string, error) {
	endpoint := strings.TrimSpace(c.Endpoint)
	if endpoint == "" {
		endpoint = defaultOpenRouterEndpoint
	}

	payload := map[string]any{
		"model":       c.Model,
		"temperature": 0,
		"messages": []map[string]string{
			{
				"role":    "system",
				"content": "Classify supplementary video metadata for ExtrasDB and return strict JSON only.",
			},
			{
				"role":    "user",
				"content": prompt,
			},
		},
		"response_format": map[string]string{
			"type": "json_object",
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal openrouter request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build openrouter request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("openrouter request failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxAIResponseBytes))
	if err != nil {
		return "", fmt.Errorf("read openrouter response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("openrouter returned status %d", resp.StatusCode)
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("decode openrouter response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("openrouter response contained no choices")
	}
	return parsed.Choices[0].Message.Content, nil
}

func buildAIPrompt(res domain.DiscoveredResource, target domain.TargetSpec) string {
	targetDesc := string(target.Scope)
	if target.Season != nil {
		targetDesc += fmt.Sprintf(" season=%d", *target.Season)
	}
	if target.Episode != nil {
		targetDesc += fmt.Sprintf(" episode=%d", *target.Episode)
	}
	return fmt.Sprintf(
		"Return JSON with fields: subcategory, spoiler_status, spoiler_season, spoiler_episode, category_confidence, spoiler_confidence, reasoning.\n"+
			"Title: %s\nDescription: %s\nChannel: %s\nCandidateTarget: %s\n",
		res.Title,
		res.DescriptionExcerpt,
		res.ChannelTitle,
		targetDesc,
	)
}

func parseAIHintJSON(provider, model, raw string) (*AIHint, error) {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimPrefix(cleaned, "```json")
	cleaned = strings.TrimPrefix(cleaned, "```")
	cleaned = strings.TrimSuffix(cleaned, "```")
	cleaned = strings.TrimSpace(cleaned)

	var wire struct {
		Subcategory        string  `json:"subcategory"`
		SpoilerStatus      string  `json:"spoiler_status"`
		SpoilerSeason      *int    `json:"spoiler_season"`
		SpoilerEpisode     *int    `json:"spoiler_episode"`
		CategoryConfidence float64 `json:"category_confidence"`
		SpoilerConfidence  float64 `json:"spoiler_confidence"`
		Reasoning          string  `json:"reasoning"`
	}
	if err := json.Unmarshal([]byte(cleaned), &wire); err != nil {
		return nil, fmt.Errorf("decode AI hint json: %w", err)
	}

	hint := &AIHint{
		Provider:           provider,
		Model:              model,
		CategoryConfidence: clampUnit(wire.CategoryConfidence),
		SpoilerConfidence:  clampUnit(wire.SpoilerConfidence),
		Reasoning:          strings.TrimSpace(wire.Reasoning),
	}

	if sub := domain.Subcategory(strings.TrimSpace(wire.Subcategory)); isValidSubcategory(sub) {
		hint.Subcategory = sub
	}

	if st := domain.SpoilerStatus(strings.TrimSpace(wire.SpoilerStatus)); isValidSpoilerStatus(st) {
		spec := &domain.SpoilerSpec{Status: st}
		if wire.SpoilerSeason != nil && *wire.SpoilerSeason >= 0 {
			spec.Season = domain.IntPtr(*wire.SpoilerSeason)
		}
		if wire.SpoilerEpisode != nil && *wire.SpoilerEpisode >= 1 {
			spec.Episode = domain.IntPtr(*wire.SpoilerEpisode)
		}
		hint.Spoilers = spec
	}

	return hint, nil
}

func isValidSubcategory(sub domain.Subcategory) bool {
	for _, v := range domain.ValidSubcategories {
		if sub == v {
			return true
		}
	}
	return false
}

func isValidSpoilerStatus(st domain.SpoilerStatus) bool {
	switch st {
	case domain.SpoilerUnknown,
		domain.SpoilerThroughMovie,
		domain.SpoilerThroughSeason,
		domain.SpoilerThroughEpisode:
		return true
	default:
		return false
	}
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
