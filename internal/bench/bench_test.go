package bench

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/config"
	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/logging"
	"github.com/applifted/extrasdb-indexer/internal/pipeline"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

func TestSyntheticScaleStreamingSmoke(t *testing.T) {
	params := SeedParams{
		Shows:      50,
		Episodes:   2500,
		Candidates: 3000,
		Seed:       42,
	}
	rep, err := RunScaleBenchmark(context.Background(), "", params, 250)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Processed != params.Candidates {
		t.Fatalf("expected %d processed, got %d", params.Candidates, rep.Processed)
	}
	if rep.Matched == 0 || rep.Unmatched == 0 {
		t.Fatalf("expected both positive matches and negative rejections, got %+v", rep)
	}
	t.Logf("scale smoke (%d/%d/%d): seed=%dms match=%dms tps=%.1f heap=%.2f MiB rss=%.2f MiB",
		rep.Shows, rep.Episodes, rep.Candidates, rep.SeedMS, rep.MatchMS, rep.ThroughputPerSec, rep.HeapAllocMB, rep.ProcessRSSMB)
}

func TestInterruptAndResumeZeroDuplicates(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "resume.db")
	st, err := store.Open(ctx, dbPath, 5000)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	const total = 2000
	if err := PopulateSyntheticScale(ctx, st, SeedParams{
		Shows:      30,
		Episodes:   600,
		Candidates: total,
		Seed:       99,
	}); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.Database.Path = dbPath
	cfg.ExtrasDB.BaseURL = ""
	cfg.Pipeline.BatchSize = 25
	svc, err := pipeline.NewService(cfg, st, logging.New("warn", "text", io.Discard))
	if err != nil {
		t.Fatal(err)
	}

	runCtx, cancel := context.WithCancel(ctx)
	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		for {
			select {
			case <-runCtx.Done():
				return
			default:
			}
			var processed int
			_ = st.DB().QueryRow(`SELECT COUNT(1) FROM discovered_resources WHERE processing_status != 'new'`).Scan(&processed)
			if processed >= 200 {
				cancel()
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()

	stats1, err1 := svc.RunMatchAndClassify(runCtx, false)
	<-doneCh
	if err1 == nil {
		// It's possible a fast machine finished before poll loop ticked; verify total invariants anyway.
		t.Logf("completed before interrupt (%d/%d)", stats1.Processed, total)
	}

	stats2, err2 := svc.RunMatchAndClassify(ctx, false)
	if err2 != nil {
		t.Fatalf("resume failed: %v", err2)
	}
	if stats1.Processed+stats2.Processed != total {
		t.Fatalf("expected sum of interrupted + resumed processed == %d, got %d + %d", total, stats1.Processed, stats2.Processed)
	}

	// Verify 0 duplicate candidate associations exist in SQLite cleanly.
	var dupGroups int
	if err := st.DB().QueryRow(`
		SELECT COUNT(1) FROM (
			SELECT resource_id, catalogue_item_id, target_key, COUNT(1) AS c
			FROM candidate_associations
			GROUP BY resource_id, catalogue_item_id, target_key
			HAVING c > 1
		)`).Scan(&dupGroups); err != nil {
		t.Fatal(err)
	}
	if dupGroups != 0 {
		t.Fatalf("found %d duplicate candidate groups after interrupt/resume", dupGroups)
	}
}

func TestResilienceChaosHTTPAndInvalidJSON(t *testing.T) {
	var postCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/internal/v1/works":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"created":true,"work":{"id":"w1","media_kind":"tv","display_name":"Severance"},"request_id":"rw"}`))
		case "/internal/v1/candidates":
			n := postCount.Add(1)
			switch n {
			case 1:
				// 429 rate limited with Retry-After -> handled automatically by client retry loop
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"code":"RATE_LIMITED","message":"slow down"}}`))
			case 2:
				// Malformed JSON on 201 -> treated gracefully as error without panic
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"outcome": broken-json`))
			case 3, 4:
				// Transient 503 exhausting in-flight retries -> scheduled for retry-failed
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":{"code":"SERVICE_UNAVAILABLE","message":"down"}}`))
			default:
				// Duplicate idempotency key simulation vs created
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"outcome": "existing",
					"mapping": map[string]any{
						"id":           "map_chaos",
						"review_state": "pending",
						"version":      1,
						"category":     "breakdown",
					},
					"request_id": "r_ok",
				})
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "chaos.db")
	st, err := store.Open(ctx, dbPath, 5000)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	y2022 := 2022
	item := domain.CatalogueItem{
		Provider:         "tmdb",
		ExternalID:       "95396",
		Kind:             domain.MediaKindTV,
		Title:            "Severance",
		DisplayName:      "Severance",
		ReleaseYear:      &y2022,
		OriginalLanguage: "en",
		Enabled:          true,
	}
	if err := st.UpsertCatalogueItem(ctx, &item); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertEpisodesBatch(ctx, []domain.EpisodeRecord{{
		CatalogueItemID: item.ID,
		SeasonNumber:    2,
		EpisodeNumber:   4,
		Title:           "Woe's Hollow",
		AirDate:         "2025-02-07",
		Ordering:        "aired",
	}}); err != nil {
		t.Fatal(err)
	}

	res := domain.DiscoveredResource{
		Provider:        "jsonl",
		ProviderItemID:  "chaos00001",
		CanonicalURL:    "https://www.youtube.com/watch?v=chaos00001",
		SourceKind:      "feed",
		SourceRef:       "chaos-test",
		PermissionBasis: "independent_link",
		ChannelTitle:    "Think Story",
		Title:           "Severance S02E04 Breakdown (Woe's Hollow)",
		Language:        "en",
	}
	if _, err := st.UpsertDiscoveredResource(ctx, &res); err != nil {
		t.Fatal(err)
	}

	t.Setenv("EXTRASDB_CHAOS_TOK", "chaos-tok")
	cfg := config.Default()
	cfg.Database.Path = dbPath
	cfg.ExtrasDB.BaseURL = srv.URL
	cfg.ExtrasDB.TokenEnv = "EXTRASDB_CHAOS_TOK"
	cfg.ExtrasDB.RequestsPerSecond = 200
	cfg.ExtrasDB.Burst = 50
	cfg.ExtrasDB.MaxRetries = 1

	svc, err := pipeline.NewService(cfg, st, logging.New("warn", "text", io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunMatchAndClassify(ctx, false); err != nil {
		t.Fatal(err)
	}

	// First submit: attempt 1 = 429 (retried), attempt 2 = malformed JSON -> recorded as retryable failure!
	sub1, err := svc.RunSubmit(ctx, pipeline.SubmitOptions{Execute: true})
	if err != nil {
		t.Fatal(err)
	}
	if sub1.RetryableScheduled != 1 {
		t.Fatalf("expected malformed JSON after 429 retry to schedule 1 retryable failure, got %+v", sub1)
	}

	// Retry 1: hits 503 -> rescheduled cleanly!
	_, _ = st.DB().Exec(`UPDATE failed_operations SET next_retry_at = '2020-01-01T00:00:00Z'`)
	r1, err := svc.RunRetryFailed(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if r1.Rescheduled != 1 {
		t.Fatalf("expected 503 to reschedule cleanly, got %+v", r1)
	}

	// Retry 2: succeeds with duplicate "existing" outcome -> clears failed_operations!
	_, _ = st.DB().Exec(`UPDATE failed_operations SET next_retry_at = '2020-01-01T00:00:00Z'`)
	r2, err := svc.RunRetryFailed(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if r2.Succeeded != 1 {
		t.Fatalf("expected final retry recovery, got %+v", r2)
	}
}
