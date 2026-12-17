package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/config"
	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/logging"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

func setupTestService(t *testing.T, baseURL string) (*Service, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "indexer.db")
	st, err := store.Open(context.Background(), dbPath, 5000)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	showsFile := filepath.Join(dir, "shows.yaml")
	if err := os.WriteFile(showsFile, []byte("shows:\n  - title: Severance\n    tmdb_id: \"95396\"\n    release_year: 2022\n"), 0o640); err != nil {
		t.Fatal(err)
	}

	t.Setenv("EXTRASDB_TEST_TOKEN", "secret-token-value")

	cfg := config.Default()
	cfg.Database.Path = dbPath
	cfg.Catalogue.ShowsFile = showsFile
	cfg.ExtrasDB.BaseURL = baseURL
	cfg.ExtrasDB.TokenEnv = "EXTRASDB_TEST_TOKEN"
	cfg.ExtrasDB.RequestsPerSecond = 100
	cfg.ExtrasDB.Burst = 20
	cfg.ExtrasDB.MaxRetries = 0
	cfg.Pipeline.BatchSize = 50

	var logBuf bytes.Buffer
	logger := logging.New("debug", "json", &logBuf)
	svc, err := NewService(cfg, st, logger)
	if err != nil {
		t.Fatal(err)
	}

	// Seed Severance + episode 2x04 cleanly in store.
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
	if err := st.UpsertCatalogueItem(context.Background(), &item); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertEpisodesBatch(context.Background(), []domain.EpisodeRecord{{
		CatalogueItemID: item.ID,
		SeasonNumber:    2,
		EpisodeNumber:   4,
		Title:           "Woe's Hollow",
		AirDate:         "2025-02-07",
		Ordering:        "aired",
	}}); err != nil {
		t.Fatal(err)
	}

	return svc, st
}

func seedResource(t *testing.T, st *store.Store, extID, canonicalURL, title, creator string) {
	t.Helper()
	res := domain.DiscoveredResource{
		Provider:        "jsonl",
		SourceKind:      "creator_feed",
		SourceRef:       creator,
		ProviderItemID:  extID,
		CanonicalURL:    canonicalURL,
		Title:           title,
		ChannelTitle:    creator,
		Language:        "en",
		PermissionBasis: "independent_link",
	}
	if _, err := st.UpsertDiscoveredResource(context.Background(), &res); err != nil {
		t.Fatal(err)
	}
}

func TestDoctorMatchSubmitSyncAndRetry(t *testing.T) {
	var mu sync.Mutex
	registered := map[string]bool{}
	submittedKeys := map[string]string{}
	reviewState := "pending"
	version := 1
	failOnceWith503 := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/internal/v1/works":
			var body struct {
				Kind string `json:"kind"`
				ID   string `json:"id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			registered[body.Kind+":"+body.ID] = true
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"created":true,"work":{"id":"work_95396","media_kind":"tv","display_name":"Severance"},"request_id":"req_w"}`))
		case "/internal/v1/candidates/validate":
			var body struct {
				Target struct {
					Kind string `json:"kind"`
					ID   string `json:"id"`
				} `json:"target"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			ok := registered[body.Target.Kind+":"+body.Target.ID]
			mu.Unlock()
			outcome := "unmatched_work"
			if ok {
				outcome = "create"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"valid":             true,
				"would_outcome":     outcome,
				"canonical_url":     "https://www.youtube.com/watch?v=sev204abcde",
				"work_registered":   ok,
				"resource_disabled": false,
				"request_id":        "req_val",
			})
		case "/internal/v1/candidates":
			mu.Lock()
			defer mu.Unlock()
			if r.Method == http.MethodGet {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"items": []map[string]any{{
						"id":           "map_1",
						"review_state": reviewState,
						"version":      version,
						"category":     "breakdown",
						"resource": map[string]any{
							"id":           "res_1",
							"availability": "available",
						},
					}},
					"next_cursor": nil,
					"request_id":  "req_list",
				})
				return
			}
			if failOnceWith503 {
				failOnceWith503 = false
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":{"code":"UPSTREAM_UNAVAILABLE","message":"busy"}}`))
				return
			}
			var body struct {
				Target struct {
					Kind string `json:"kind"`
					ID   string `json:"id"`
				} `json:"target"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if !registered[body.Target.Kind+":"+body.Target.ID] {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"error":{"code":"UNMATCHED_WORK","message":"work missing"}}`))
				return
			}
			idemKey := r.Header.Get("Idempotency-Key")
			outcome := "created"
			status := http.StatusCreated
			if _, seen := submittedKeys[idemKey]; seen {
				outcome = "existing"
				status = http.StatusOK
			}
			submittedKeys[idemKey] = "map_1"
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"outcome": outcome,
				"mapping": map[string]any{
					"id":           "map_1",
					"review_state": reviewState,
					"version":      version,
					"category":     "breakdown",
				},
				"request_id": "req_sub",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	svc, st := setupTestService(t, srv.URL)
	ctx := context.Background()

	// 1. Doctor check must report configured without leaking raw secret.
	doc, err := svc.Doctor(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !doc.ExtrasDBReachable || doc.ProducerTokenState != "configured" {
		t.Fatalf("unexpected doctor report: %+v", doc)
	}

	// 2. Seed resource and match+classify cleanly.
	seedResource(t, st, "sev204abcde", "https://www.youtube.com/watch?v=sev204abcde",
		"Severance Season 2 Episode 4 Breakdown (Woe's Hollow)", "Think Story")
	mStats, err := svc.RunMatchAndClassify(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if mStats.Processed != 1 || mStats.Matched != 1 || mStats.HighConfidence != 1 {
		t.Fatalf("unexpected match stats: %+v", mStats)
	}

	// 3. Dry-run default (Execute=false).
	dryStats, err := svc.RunSubmit(ctx, SubmitOptions{Execute: false})
	if err != nil {
		t.Fatal(err)
	}
	if !dryStats.DryRun || dryStats.DryRunValid != 1 || dryStats.Submitted != 0 {
		t.Fatalf("unexpected dry-run stats: %+v", dryStats)
	}

	// 4. Execute live with auto-RegisterWork on UNMATCHED_WORK.
	liveStats, err := svc.RunSubmit(ctx, SubmitOptions{Execute: true})
	if err != nil {
		t.Fatal(err)
	}
	if liveStats.Submitted != 1 {
		t.Fatalf("expected 1 submitted candidate, got %+v", liveStats)
	}

	// 5. Sync human rejection from ExtrasDB -> human_override_locked=1.
	mu.Lock()
	reviewState = "rejected"
	version = 2
	mu.Unlock()

	syncStats, err := svc.RunSync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if syncStats.HumanLocked != 1 {
		t.Fatalf("expected 1 human-locked candidate after sync, got %+v", syncStats)
	}

	// 6. Reprocessing matcher must NEVER overwrite human-locked rejection!
	mReprocess, err := svc.RunMatchAndClassify(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if mReprocess.LockedSkipped != 1 {
		t.Fatalf("expected LockedSkipped=1 on reprocess, got %+v", mReprocess)
	}

	// 7. Seed a second resource, fail with 503 once, then recover via retry-failed!
	seedResource(t, st, "sev204retry", "https://www.youtube.com/watch?v=sev204retry",
		"Severance S02E04 Easter Eggs Breakdown", "New Rockstars")
	if _, err := svc.RunMatchAndClassify(ctx, false); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	failOnceWith503 = true
	mu.Unlock()
	failStats, err := svc.RunSubmit(ctx, SubmitOptions{Execute: true})
	if err != nil {
		t.Fatal(err)
	}
	if failStats.RetryableScheduled != 1 {
		t.Fatalf("expected 1 retryable failure scheduled, got %+v", failStats)
	}
	// Make failure immediately eligible cleanly.
	_, _ = st.DB().Exec(`UPDATE failed_operations SET next_retry_at = '2020-01-01T00:00:00Z'`)
	retStats, err := svc.RunRetryFailed(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if retStats.Attempted != 1 || retStats.Succeeded != 1 {
		t.Fatalf("expected retry success, got %+v", retStats)
	}
}

func TestRemoteGuardrailAndServeWebhooks(t *testing.T) {
	svc, st := setupTestService(t, "https://staging.extrasdb.example")
	svc.Cfg.ExtrasDB.DryRunDefaultRemote = true

	if _, err := svc.RunSubmit(context.Background(), SubmitOptions{Execute: true, ConfirmRemote: false}); err == nil || !strings.Contains(err.Error(), "--confirm-remote") {
		t.Fatalf("expected remote guardrail refusal without --confirm-remote, got %v", err)
	}
	if _, err := svc.RunRetryFailed(context.Background(), false); err == nil || !strings.Contains(err.Error(), "--confirm-remote") {
		t.Fatalf("expected retry-failed remote guardrail refusal, got %v", err)
	}

	// Test RunServe healthz, WebSub GET challenge & POST Atom feed + clean shutdown.
	svcLocal, stLocal := setupTestService(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Pick an unused high port safely by closing a temporary listener, or test Serve directly.
	errCh := make(chan error, 1)
	addr := "127.0.0.1:18793"
	go func() {
		errCh <- svcLocal.RunServe(ctx, ServeOptions{
			Interval:   10 * time.Minute,
			ListenAddr: addr,
			DryRunOnly: true,
		})
	}()

	// Wait briefly until /healthz responds.
	var ok bool
	client := &http.Client{Timeout: time.Second}
	for range 30 {
		resp, err := client.Get(fmt.Sprintf("http://%s/healthz", addr))
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ok = true
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !ok {
		t.Fatal("/healthz did not become ready")
	}

	// GET WebSub verification challenge
	cResp, err := client.Get(fmt.Sprintf("http://%s/webhooks/youtube?hub.challenge=hello-challenge", addr))
	if err != nil {
		t.Fatal(err)
	}
	cb, _ := io.ReadAll(cResp.Body)
	_ = cResp.Body.Close()
	if string(cb) != "hello-challenge" {
		t.Fatalf("unexpected challenge echo %q", string(cb))
	}

	// POST WebSub Atom notification
	atom := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns:yt="http://www.youtube.com/xml/schemas/2015" xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <yt:videoId>websub12345</yt:videoId>
    <yt:channelId>UC_CHANNEL_123</yt:channelId>
    <title>Severance S02E04 Breakdown</title>
    <link rel="alternate" href="https://www.youtube.com/watch?v=websub12345"/>
    <author><name>Think Story</name></author>
    <published>2025-02-08T00:00:00Z</published>
  </entry>
</feed>`
	pResp, err := client.Post(fmt.Sprintf("http://%s/webhooks/youtube", addr), "application/atom+xml", strings.NewReader(atom))
	if err != nil {
		t.Fatal(err)
	}
	_ = pResp.Body.Close()
	if pResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 from WebSub POST, got %d", pResp.StatusCode)
	}

	sum, err := stLocal.GetStatusSummary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sum.DiscoveredResources != 1 {
		t.Fatalf("expected 1 resource from WebSub webhook, got %d", sum.DiscoveredResources)
	}
	_ = st

	cancel()
	if err := <-errCh; err != nil {
		t.Fatalf("RunServe exit error: %v", err)
	}
}
