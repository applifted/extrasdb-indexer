package match

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/applifted/extrasdb-indexer/internal/domain"
)

type memBudgetStore struct {
	mu       sync.Mutex
	requests int
	units    int
}

func (m *memBudgetStore) GetTodayAPIUsage(_ context.Context, _, _ string) (int, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.requests, m.units, nil
}

func (m *memBudgetStore) RecordAPIUsage(_ context.Context, _, _ string, requestsDelta, unitsDelta int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests += requestsDelta
	m.units += unitsDelta
	return nil
}

func TestAIDisambiguatorGatingValidationAndBudgets(t *testing.T) {
	ctx := context.Background()

	// 1. Strictly disabled by default or with empty API key / "none" provider.
	for _, opts := range []DisambiguatorOptions{
		{Enabled: false, Provider: "gemini", APIKey: "secret-key"},
		{Enabled: true, Provider: "none", APIKey: "secret-key"},
		{Enabled: true, Provider: "gemini", APIKey: ""},
	} {
		d := NewDisambiguator(opts)
		if _, ok := d.(NoopDisambiguator); !ok {
			t.Fatalf("expected NoopDisambiguator for %+v, got %T", opts, d)
		}
		res, err := d.Disambiguate(ctx, AIDisambigRequest{
			Resource: domain.DiscoveredResource{Title: "Ambiguous Clip"},
		})
		if err != nil || res != nil {
			t.Fatalf("expected (nil, nil), got (%+v, %v)", res, err)
		}
	}

	// 2. ShouldInvokeAI invokes ONLY on ambiguous or borderline cases, NEVER confident matches or clear none.
	if ShouldInvokeAI(Result{
		Outcome:             domain.MatchOutcomeSingle,
		CompositeConfidence: 0.98,
		CompetingCandidates: []domain.CandidateScoreSummary{{CatalogueItemID: 1, RequireDisambig: true}},
	}, 0.75, 0.95) {
		t.Fatal("ShouldInvokeAI must NEVER fire on high-confidence matches >= highThreshold")
	}
	if ShouldInvokeAI(Result{
		Outcome:             domain.MatchOutcomeNone,
		CompetingCandidates: []domain.CandidateScoreSummary{{CatalogueItemID: 1}},
	}, 0.75, 0.95) {
		t.Fatal("ShouldInvokeAI must NEVER fire on clear 'none' outcomes")
	}
	if !ShouldInvokeAI(Result{
		Outcome:             domain.MatchOutcomeAmbiguous,
		CompetingCandidates: []domain.CandidateScoreSummary{{CatalogueItemID: 10}, {CatalogueItemID: 20}},
	}, 0.75, 0.95) {
		t.Fatal("ShouldInvokeAI must fire on Outcome == ambiguous with candidates")
	}
	if !ShouldInvokeAI(Result{
		Outcome:             domain.MatchOutcomeSingle,
		CompositeConfidence: 0.82,
		ScoreDifference:     0.05,
		CompetingCandidates: []domain.CandidateScoreSummary{{CatalogueItemID: 10}, {CatalogueItemID: 20}},
	}, 0.75, 0.95) {
		t.Fatal("ShouldInvokeAI must fire on borderline narrow-margin single match")
	}

	// 3. Mock OpenRouter server testing valid selection, reject_all, invented ID rejection, and call budget.
	var callNum atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-openrouter-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		n := callNum.Add(1)
		var content string
		switch n {
		case 1:
			content = `{"verdict":"select","selected_candidate_id":112,"reject_all":false,"confidence":0.91,"reasoning":"nuclear vault setting"}`
		case 2:
			content = `{"verdict":"select","selected_candidate_id":999999,"reject_all":false,"confidence":0.95,"reasoning":"hallucinated ID"}`
		case 3:
			content = `{"verdict":"reject_all","selected_candidate_id":null,"reject_all":true,"confidence":0.88,"reasoning":"neither candidate fits"}`
		default:
			content = `{"verdict":"uncertain","reject_all":false,"confidence":0.40,"reasoning":"unclear"}`
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{
				map[string]any{
					"message": map[string]any{"content": content},
				},
			},
			"usage": map[string]any{"total_tokens": 120},
		})
	}))
	defer srv.Close()

	bStore := &memBudgetStore{}
	d := NewDisambiguator(DisambiguatorOptions{
		Enabled:  true,
		Provider: "openrouter",
		Model:    "google/gemini-2.5-flash",
		APIKey:   "test-openrouter-secret",
		Budget: AIBudgetConfig{
			MaxCallsPerRun:          3,
			MaxTokensPerRun:         1000,
			MaxDailyBudgetUSD:       1.0,
			EstimatedCostPerCallUSD: 0.01,
			Store:                   bStore,
		},
	}).(*HTTPDisambiguator)
	d.Endpoint = srv.URL

	req := AIDisambigRequest{
		Resource: domain.DiscoveredResource{Title: "From the Vault: Wasteland"},
		Result: Result{
			Outcome: domain.MatchOutcomeAmbiguous,
		},
		Candidates: []domain.CandidateScoreSummary{
			{CatalogueItemID: 101, Title: "From", Score: 0.65},
			{CatalogueItemID: 112, Title: "Fallout", Score: 0.68},
		},
	}

	// Call 1: valid shortlisted selection
	out1, err := d.Disambiguate(ctx, req)
	if err != nil || out1 == nil || out1.Verdict != "select" || out1.SelectedCatalogueItemID == nil || *out1.SelectedCatalogueItemID != 112 {
		t.Fatalf("expected valid candidate 112 selection, got out=%+v err=%v", out1, err)
	}

	// Call 2: invented ID must be strictly rejected
	_, err2 := d.Disambiguate(ctx, req)
	if !errors.Is(err2, ErrInventedCandidateID) {
		t.Fatalf("expected ErrInventedCandidateID on hallucinated ID, got %v", err2)
	}

	// Call 3: explicit reject_all
	out3, err3 := d.Disambiguate(ctx, req)
	if err3 != nil || out3 == nil || out3.Verdict != "reject_all" || !out3.RejectAll || out3.SelectedCatalogueItemID != nil {
		t.Fatalf("expected reject_all result, got out=%+v err=%v", out3, err3)
	}

	// Call 4: MaxCallsPerRun = 3 exceeded BEFORE hitting HTTP server
	beforeCalls := callNum.Load()
	_, err4 := d.Disambiguate(ctx, req)
	if !errors.Is(err4, ErrAIBudgetExceeded) {
		t.Fatalf("expected ErrAIBudgetExceeded on 4th call, got %v", err4)
	}
	if callNum.Load() != beforeCalls {
		t.Fatalf("budget exceeded should block HTTP call; server hits increased from %d to %d", beforeCalls, callNum.Load())
	}

	// Ensure HTTP error response never leaks API key
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad key", http.StatusUnauthorized)
	}))
	defer errSrv.Close()
	dErr := NewDisambiguator(DisambiguatorOptions{
		Enabled:  true,
		Provider: "gemini",
		APIKey:   "super-secret-gemini-tok",
	}).(*HTTPDisambiguator)
	dErr.Endpoint = errSrv.URL
	_, gErr := dErr.Disambiguate(ctx, req)
	if gErr == nil || strings.Contains(gErr.Error(), "super-secret-gemini-tok") {
		t.Fatalf("unexpected error / leaked secret: %v", gErr)
	}
}

type failingBudgetStore struct{}

func (failingBudgetStore) GetTodayAPIUsage(_ context.Context, _, _ string) (int, int, error) {
	return 0, 0, errors.New("sqlite disk busy")
}

func (failingBudgetStore) RecordAPIUsage(_ context.Context, _, _ string, _, _ int) error {
	return nil
}

func TestShouldInvokeAIAndFailClosedConcurrency(t *testing.T) {
	// 1. ShouldInvokeAI gates single-candidate ambiguous when RequireDisambig==false,
	// triggers when >=2 candidates or RequireDisambig==true, and stays off for high confidence or none.
	if ShouldInvokeAI(Result{
		Outcome:             domain.MatchOutcomeAmbiguous,
		CompetingCandidates: []domain.CandidateScoreSummary{{CatalogueItemID: 1, RequireDisambig: false}},
	}, 0.75, 0.95) {
		t.Fatal("expected ShouldInvokeAI false for single non-disambig candidate")
	}
	if !ShouldInvokeAI(Result{
		Outcome:             domain.MatchOutcomeAmbiguous,
		CompetingCandidates: []domain.CandidateScoreSummary{{CatalogueItemID: 1, RequireDisambig: true}},
	}, 0.75, 0.95) {
		t.Fatal("expected ShouldInvokeAI true for single candidate with RequireDisambig=true")
	}
	if !ShouldInvokeAI(Result{
		Outcome: domain.MatchOutcomeAmbiguous,
		CompetingCandidates: []domain.CandidateScoreSummary{
			{CatalogueItemID: 1}, {CatalogueItemID: 2},
		},
	}, 0.75, 0.95) {
		t.Fatal("expected ShouldInvokeAI true for multi-candidate ambiguous result")
	}
	if ShouldInvokeAI(Result{
		Outcome:             domain.MatchOutcomeSingle,
		CompositeConfidence: 0.96,
		CompetingCandidates: []domain.CandidateScoreSummary{{CatalogueItemID: 1, RequireDisambig: true}},
	}, 0.75, 0.95) {
		t.Fatal("expected ShouldInvokeAI false when CompositeConfidence >= highThreshold")
	}
	if ShouldInvokeAI(Result{
		Outcome:             domain.MatchOutcomeNone,
		CompetingCandidates: []domain.CandidateScoreSummary{{CatalogueItemID: 1}, {CatalogueItemID: 2}},
	}, 0.75, 0.95) {
		t.Fatal("expected ShouldInvokeAI false for MatchOutcomeNone")
	}

	req := AIDisambigRequest{
		Resource: domain.DiscoveredResource{Title: "Silo vs Fallout Breakdown"},
		Candidates: []domain.CandidateScoreSummary{
			{CatalogueItemID: 1, Title: "Silo", Score: 0.80},
			{CatalogueItemID: 2, Title: "Fallout", Score: 0.79},
		},
	}

	// 2. reserveBudget must fail closed when daily store lookup returns an error.
	dFailClosed := NewDisambiguator(DisambiguatorOptions{
		Enabled:  true,
		Provider: "gemini",
		APIKey:   "tok-failclosed",
		Budget: AIBudgetConfig{
			MaxDailyBudgetUSD:       1.0,
			EstimatedCostPerCallUSD: 0.01,
			Store:                   failingBudgetStore{},
		},
	})
	if _, err := dFailClosed.Disambiguate(context.Background(), req); !errors.Is(err, ErrAIBudgetExceeded) {
		t.Fatalf("expected ErrAIBudgetExceeded on failing budget store, got %v", err)
	}

	// 3. Concurrent reservations must enforce MaxCallsPerRun: 1 safely under -race.
	var apiHits atomic.Int32
	gate := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiHits.Add(1)
		<-gate
		out := map[string]any{
			"verdict":               "select",
			"selected_candidate_id": 1,
			"reject_all":            false,
			"confidence":            0.90,
			"reasoning":             "matched Silo",
		}
		b, _ := json.Marshal(out)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{
				{"content": map[string]any{"parts": []map[string]string{{"text": string(b)}}}},
			},
		})
	}))
	defer srv.Close()

	dConc := NewDisambiguator(DisambiguatorOptions{
		Enabled:  true,
		Provider: "gemini",
		APIKey:   "tok-conc",
		Budget:   AIBudgetConfig{MaxCallsPerRun: 1},
	}).(*HTTPDisambiguator)
	dConc.Endpoint = srv.URL

	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := dConc.Disambiguate(context.Background(), req)
			errs <- err
		}()
	}
	// Release the single allowed server request shortly after goroutines race into reserveBudget.
	for apiHits.Load() == 0 {
	}
	close(gate)
	wg.Wait()
	close(errs)

	var okCount, budgetErrCount int
	for err := range errs {
		if err == nil {
			okCount++
		} else if errors.Is(err, ErrAIBudgetExceeded) {
			budgetErrCount++
		} else {
			t.Fatalf("unexpected concurrent error: %v", err)
		}
	}
	if okCount != 1 || budgetErrCount != 1 || apiHits.Load() != 1 {
		t.Fatalf("expected 1 success, 1 ErrAIBudgetExceeded, 1 API hit; got ok=%d budgetErr=%d hits=%d",
			okCount, budgetErrCount, apiHits.Load())
	}
}
