package match

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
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

var (
	// ErrAIBudgetExceeded is returned when per-run or per-day AI spending limits are reached.
	ErrAIBudgetExceeded = errors.New("ai disambiguation budget exceeded")
	// ErrInventedCandidateID is returned when an AI response selects an ID outside the candidate list.
	ErrInventedCandidateID = errors.New("ai response invented candidate_id not in allowed list")
)

// AIDisambigRequest passes an ambiguous or borderline resource plus candidate choices to AI.
type AIDisambigRequest struct {
	Resource   domain.DiscoveredResource
	Result     Result
	Candidates []domain.CandidateScoreSummary
}

// AIDisambigResult captures validated structured AI disambiguation advice.
type AIDisambigResult struct {
	Provider                string  `json:"provider"`
	Model                   string  `json:"model"`
	Verdict                 string  `json:"verdict"` // "select" | "reject_all" | "uncertain"
	SelectedCatalogueItemID *int64  `json:"selected_candidate_id,omitempty"`
	RejectAll               bool    `json:"reject_all"`
	Confidence              float64 `json:"confidence"`
	Reasoning               string  `json:"reasoning"`
	TokensUsed              int     `json:"tokens_used,omitempty"`
}

// AIDisambiguator defines optional post-deterministic disambiguation for ambiguous/borderline cases.
type AIDisambiguator interface {
	Disambiguate(ctx context.Context, req AIDisambigRequest) (*AIDisambigResult, error)
}

// AIBudgetStore tracks persistent daily AI usage (implemented by store.Store).
type AIBudgetStore interface {
	GetTodayAPIUsage(ctx context.Context, provider, bucket string) (requests int, units int, err error)
	RecordAPIUsage(ctx context.Context, provider, bucket string, requestsDelta, unitsDelta int) error
}

// NoopDisambiguator performs no network calls and returns (nil, nil).
type NoopDisambiguator struct{}

// Disambiguate returns (nil, nil) cleanly offline.
func (NoopDisambiguator) Disambiguate(_ context.Context, _ AIDisambigRequest) (*AIDisambigResult, error) {
	return nil, nil
}

// AIBudgetConfig configures per-run and per-day AI spending guardrails.
type AIBudgetConfig struct {
	MaxCallsPerRun          int
	MaxTokensPerRun         int
	MaxDailyBudgetUSD       float64
	EstimatedCostPerCallUSD float64
	Store                   AIBudgetStore
}

// HTTPDisambiguator implements AIDisambiguator over Gemini or OpenRouter with strict schema
// validation, allowed candidate_id enforcement, and per-run/per-day spending limits.
type HTTPDisambiguator struct {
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

// DisambiguatorOptions configures NewDisambiguator.
type DisambiguatorOptions struct {
	Enabled  bool
	Provider string
	Model    string
	APIKey   string
	Budget   AIBudgetConfig
}

// NewDisambiguator constructs an AIDisambiguator. It returns NoopDisambiguator whenever
// enabled is false, provider is disabled, or apiKey is empty.
func NewDisambiguator(opts DisambiguatorOptions) AIDisambiguator {
	if !opts.Enabled {
		return NoopDisambiguator{}
	}
	p := strings.ToLower(strings.TrimSpace(opts.Provider))
	key := strings.TrimSpace(opts.APIKey)
	m := strings.TrimSpace(opts.Model)
	if key == "" {
		return NoopDisambiguator{}
	}
	switch p {
	case "", "none", "off", "disabled":
		return NoopDisambiguator{}
	case "gemini":
		if m == "" {
			m = defaultGeminiModel
		}
		return &HTTPDisambiguator{
			Provider: "gemini",
			Model:    m,
			Endpoint: defaultGeminiEndpoint,
			Client:   &http.Client{Timeout: defaultAITimeout},
			Budget:   opts.Budget,
			apiKey:   key,
		}
	case "openrouter":
		if m == "" {
			m = defaultOpenRouterModel
		}
		return &HTTPDisambiguator{
			Provider: "openrouter",
			Model:    m,
			Endpoint: defaultOpenRouterEndpoint,
			Client:   &http.Client{Timeout: defaultAITimeout},
			Budget:   opts.Budget,
			apiKey:   key,
		}
	default:
		return NoopDisambiguator{}
	}
}

// ShouldInvokeAI returns true ONLY when a deterministic match result is ambiguous or borderline
// within [lowThreshold, highThreshold) with narrow candidate separation.
// It NEVER returns true for confident single matches or clear "none" rejections.
func ShouldInvokeAI(res Result, lowThreshold, highThreshold float64) bool {
	if len(res.CompetingCandidates) == 0 {
		return false
	}
	switch res.Outcome {
	case domain.MatchOutcomeAmbiguous:
		return len(res.CompetingCandidates) >= 2 || res.CompetingCandidates[0].RequireDisambig
	case domain.MatchOutcomeSingle:
		if res.CompositeConfidence >= highThreshold {
			return false
		}
		if res.CompositeConfidence >= lowThreshold && res.CompositeConfidence < highThreshold {
			// Invoke only for borderline confidence with narrow margin or explicit disambiguation need.
			if len(res.CompetingCandidates) >= 2 && res.ScoreDifference < 0.12 {
				return true
			}
			if res.CompetingCandidates[0].RequireDisambig {
				return true
			}
		}
		return false
	case domain.MatchOutcomeMulti, domain.MatchOutcomeNone:
		return false
	default:
		return false
	}
}

// Disambiguate invokes the configured AI provider within budget limits and strictly validates
// that any selected candidate ID belongs to req.Candidates.
func (d *HTTPDisambiguator) Disambiguate(ctx context.Context, req AIDisambigRequest) (*AIDisambigResult, error) {
	if d == nil || strings.TrimSpace(d.apiKey) == "" || len(req.Candidates) == 0 {
		return nil, nil
	}

	const reservedPerCallTokens = 400
	if err := d.reserveBudget(ctx, reservedPerCallTokens); err != nil {
		return nil, err
	}

	allowedIDs := make([]int64, 0, len(req.Candidates))
	seen := make(map[int64]bool, len(req.Candidates))
	for _, c := range req.Candidates {
		if c.CatalogueItemID > 0 && !seen[c.CatalogueItemID] {
			seen[c.CatalogueItemID] = true
			allowedIDs = append(allowedIDs, c.CatalogueItemID)
		}
	}
	if len(allowedIDs) == 0 {
		d.releaseReservation(reservedPerCallTokens)
		return nil, nil
	}

	client := d.Client
	if client == nil {
		client = &http.Client{Timeout: defaultAITimeout}
	}
	prompt := buildDisambigPrompt(req, allowedIDs)

	var (
		rawText    string
		tokensUsed int
		err        error
	)
	switch strings.ToLower(strings.TrimSpace(d.Provider)) {
	case "gemini":
		rawText, tokensUsed, err = d.callGemini(ctx, client, prompt)
	case "openrouter":
		rawText, tokensUsed, err = d.callOpenRouter(ctx, client, prompt)
	default:
		d.releaseReservation(reservedPerCallTokens)
		return nil, fmt.Errorf("unsupported AI provider %q", d.Provider)
	}
	if err != nil {
		d.releaseReservation(reservedPerCallTokens)
		return nil, err
	}

	d.recordUsage(ctx, reservedPerCallTokens, tokensUsed)

	parsed, err := ParseAndValidateAIDisambigJSON(d.Provider, d.Model, rawText, allowedIDs)
	if err != nil {
		return nil, err
	}
	parsed.TokensUsed = tokensUsed
	return parsed, nil
}

func (d *HTTPDisambiguator) reserveBudget(ctx context.Context, estTokens int) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.Budget.MaxCallsPerRun > 0 && d.runCalls+d.pendingCalls >= d.Budget.MaxCallsPerRun {
		return fmt.Errorf("%w: max_calls_per_run (%d) reached", ErrAIBudgetExceeded, d.Budget.MaxCallsPerRun)
	}
	if d.Budget.MaxTokensPerRun > 0 && d.runTokens+d.reservedTokens+estTokens > d.Budget.MaxTokensPerRun && d.runTokens+d.reservedTokens > 0 {
		return fmt.Errorf("%w: max_tokens_per_run (%d) reached", ErrAIBudgetExceeded, d.Budget.MaxTokensPerRun)
	}
	if d.Budget.Store != nil && d.Budget.MaxDailyBudgetUSD > 0 {
		estCost := d.Budget.EstimatedCostPerCallUSD
		if estCost <= 0 {
			estCost = 0.002
		}
		todayCalls, _, err := d.Budget.Store.GetTodayAPIUsage(ctx, "ai", strings.ToLower(d.Provider))
		if err != nil {
			// Fail closed so storage errors cannot bypass configured spending caps.
			return fmt.Errorf("%w: check daily budget: %w", ErrAIBudgetExceeded, err)
		}
		projected := float64(todayCalls+d.pendingCalls+1) * estCost
		if projected > d.Budget.MaxDailyBudgetUSD+1e-9 {
			return fmt.Errorf("%w: daily budget $%.4f would be exceeded", ErrAIBudgetExceeded, d.Budget.MaxDailyBudgetUSD)
		}
	}
	d.pendingCalls++
	d.reservedTokens += estTokens
	return nil
}

func (d *HTTPDisambiguator) releaseReservation(estTokens int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pendingCalls > 0 {
		d.pendingCalls--
	}
	if d.reservedTokens >= estTokens {
		d.reservedTokens -= estTokens
	} else {
		d.reservedTokens = 0
	}
}

func (d *HTTPDisambiguator) recordUsage(ctx context.Context, estTokens, tokens int) {
	if tokens <= 0 {
		tokens = estTokens
	}
	d.mu.Lock()
	if d.pendingCalls > 0 {
		d.pendingCalls--
	}
	if d.reservedTokens >= estTokens {
		d.reservedTokens -= estTokens
	} else {
		d.reservedTokens = 0
	}
	d.runCalls++
	d.runTokens += tokens
	d.mu.Unlock()

	if d.Budget.Store != nil {
		_ = d.Budget.Store.RecordAPIUsage(ctx, "ai", strings.ToLower(d.Provider), 1, tokens)
	}
}

func (d *HTTPDisambiguator) callGemini(ctx context.Context, client *http.Client, prompt string) (string, int, error) {
	base := strings.TrimRight(strings.TrimSpace(d.Endpoint), "/")
	if base == "" {
		base = defaultGeminiEndpoint
	}
	endpoint := fmt.Sprintf("%s/models/%s:generateContent", base, url.PathEscape(d.Model))

	payload := map[string]any{
		"contents": []map[string]any{
			{
				"parts": []map[string]string{{"text": prompt}},
			},
		},
		"generationConfig": map[string]any{
			"temperature":      0,
			"responseMimeType": "application/json",
			"responseSchema": map[string]any{
				"type": "OBJECT",
				"required": []string{
					"verdict", "reject_all", "confidence", "reasoning",
				},
				"properties": map[string]any{
					"verdict": map[string]any{
						"type": "STRING",
						"enum": []string{"select", "reject_all", "uncertain"},
					},
					"selected_candidate_id": map[string]any{
						"type":     "INTEGER",
						"nullable": true,
					},
					"reject_all": map[string]any{"type": "BOOLEAN"},
					"confidence": map[string]any{"type": "NUMBER"},
					"reasoning":  map[string]any{"type": "STRING"},
				},
			},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", 0, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", d.apiKey)

	resp, err := client.Do(req)
	if err != nil {
		return "", 0, fmt.Errorf("gemini disambiguation request failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxAIResponseBytes))
	if err != nil {
		return "", 0, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", 0, fmt.Errorf("gemini returned status %d", resp.StatusCode)
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		UsageMetadata struct {
			TotalTokenCount int `json:"totalTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", 0, fmt.Errorf("decode gemini response: %w", err)
	}
	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return "", parsed.UsageMetadata.TotalTokenCount, errors.New("gemini response contained no candidate text")
	}
	return parsed.Candidates[0].Content.Parts[0].Text, parsed.UsageMetadata.TotalTokenCount, nil
}

func (d *HTTPDisambiguator) callOpenRouter(ctx context.Context, client *http.Client, prompt string) (string, int, error) {
	endpoint := strings.TrimSpace(d.Endpoint)
	if endpoint == "" {
		endpoint = defaultOpenRouterEndpoint
	}

	payload := map[string]any{
		"model":       d.Model,
		"temperature": 0,
		"messages": []map[string]string{
			{
				"role":    "system",
				"content": "Disambiguate media candidates strictly using provided candidate_ids and return JSON only.",
			},
			{
				"role":    "user",
				"content": prompt,
			},
		},
		"response_format": map[string]string{"type": "json_object"},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", 0, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+d.apiKey)

	resp, err := client.Do(req)
	if err != nil {
		return "", 0, fmt.Errorf("openrouter disambiguation request failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxAIResponseBytes))
	if err != nil {
		return "", 0, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", 0, fmt.Errorf("openrouter returned status %d", resp.StatusCode)
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			TotalTokens int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", 0, fmt.Errorf("decode openrouter response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", parsed.Usage.TotalTokens, errors.New("openrouter response contained no choices")
	}
	return parsed.Choices[0].Message.Content, parsed.Usage.TotalTokens, nil
}

func buildDisambigPrompt(req AIDisambigRequest, allowedIDs []int64) string {
	sortedIDs := append([]int64(nil), allowedIDs...)
	sort.Slice(sortedIDs, func(i, j int) bool { return sortedIDs[i] < sortedIDs[j] })

	idStrs := make([]string, len(sortedIDs))
	for i, id := range sortedIDs {
		idStrs[i] = strconv.FormatInt(id, 10)
	}

	var cands strings.Builder
	for _, c := range req.Candidates {
		fmt.Fprintf(&cands, "- candidate_id=%d title=%q score=%.3f require_disambiguation=%v note=%q\n",
			c.CatalogueItemID, c.Title, c.Score, c.RequireDisambig, c.DecisionNote)
	}

	return fmt.Sprintf(
		"Return strict JSON matching schema:\n"+
			`{"verdict":"select|reject_all|uncertain","selected_candidate_id":<int|null>,"reject_all":<bool>,"confidence":<0..1>,"reasoning":"<brief>"}`+"\n"+
			"RULES:\n"+
			"1. You MUST ONLY select a selected_candidate_id from allowed candidate_ids: [%s]. NEVER invent an ID.\n"+
			"2. If none of the candidates match the video, return verdict=\"reject_all\", reject_all=true, selected_candidate_id=null.\n"+
			"3. Never fabricate confidence above 0.94.\n"+
			"Video Title: %s\nDescription: %s\nChannel: %s\nCandidates:\n%s",
		strings.Join(idStrs, ", "),
		req.Resource.Title,
		req.Resource.DescriptionExcerpt,
		req.Resource.ChannelTitle,
		cands.String(),
	)
}

// ParseAndValidateAIDisambigJSON decodes strict AI disambiguation JSON and enforces that any
// selected candidate ID exists in allowedIDs.
func ParseAndValidateAIDisambigJSON(provider, model, raw string, allowedIDs []int64) (*AIDisambigResult, error) {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimPrefix(cleaned, "```json")
	cleaned = strings.TrimPrefix(cleaned, "```")
	cleaned = strings.TrimSuffix(cleaned, "```")
	cleaned = strings.TrimSpace(cleaned)

	var wire struct {
		Verdict             string  `json:"verdict"`
		SelectedCandidateID *int64  `json:"selected_candidate_id"`
		RejectAll           bool    `json:"reject_all"`
		Confidence          float64 `json:"confidence"`
		Reasoning           string  `json:"reasoning"`
	}
	if err := json.Unmarshal([]byte(cleaned), &wire); err != nil {
		return nil, fmt.Errorf("decode AI disambiguation json: %w", err)
	}

	allowed := make(map[int64]bool, len(allowedIDs))
	for _, id := range allowedIDs {
		allowed[id] = true
	}

	verdict := strings.ToLower(strings.TrimSpace(wire.Verdict))
	if verdict == "none" {
		verdict = "reject_all"
	}
	if wire.RejectAll {
		verdict = "reject_all"
	}

	res := &AIDisambigResult{
		Provider:   provider,
		Model:      model,
		Verdict:    verdict,
		RejectAll:  verdict == "reject_all",
		Confidence: clamp01(wire.Confidence),
		Reasoning:  strings.TrimSpace(wire.Reasoning),
	}

	switch verdict {
	case "reject_all":
		res.RejectAll = true
		res.SelectedCatalogueItemID = nil
		return res, nil
	case "uncertain":
		res.SelectedCatalogueItemID = nil
		return res, nil
	case "select":
		if wire.SelectedCandidateID == nil {
			return nil, errors.New("ai verdict \"select\" missing selected_candidate_id")
		}
		if !allowed[*wire.SelectedCandidateID] {
			return nil, fmt.Errorf("%w: %d", ErrInventedCandidateID, *wire.SelectedCandidateID)
		}
		id := *wire.SelectedCandidateID
		res.SelectedCatalogueItemID = &id
		return res, nil
	default:
		return nil, fmt.Errorf("invalid AI disambiguation verdict %q", wire.Verdict)
	}
}
