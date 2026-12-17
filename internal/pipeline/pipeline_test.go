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

	"github.com/applifted/extrasdb-indexer/internal/classify"
	"github.com/applifted/extrasdb-indexer/internal/config"
	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/logging"
	"github.com/applifted/extrasdb-indexer/internal/match"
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

func TestPipelineV2ReindexHumanLockAIAndModerationSync(t *testing.T) {
	var modHandlerHit bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/internal/v1/moderation/mappings":
			modHandlerHit = true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{
					"id":                "map_hum_2",
					"review_state":      "approved",
					"version":           2,
					"human_corrected":   true,
					"corrected_from_id": "map_hum_1",
					"resource":          map[string]any{"id": "res_h", "availability": "available"},
				}},
				"next_offset": nil,
				"request_id":  "req_mod",
			})
		case "/internal/v1/candidates":
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "next_cursor": nil, "request_id": "req_c"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	svc, st := setupTestService(t, srv.URL)
	ctx := context.Background()

	// Seed "From" and "Fallout" alongside Severance.
	y2022 := 2022
	fromItem := domain.CatalogueItem{
		Provider: "tmdb", ExternalID: "124364", Kind: domain.MediaKindTV,
		Title: "From", DisplayName: "From", ReleaseYear: &y2022,
		OriginalLanguage: "en", RequireDisambiguation: true, Enabled: true,
	}
	if err := st.UpsertCatalogueItem(ctx, &fromItem); err != nil {
		t.Fatal(err)
	}
	y2024 := 2024
	falloutItem := domain.CatalogueItem{
		Provider: "tmdb", ExternalID: "106379", Kind: domain.MediaKindTV,
		Title: "Fallout", DisplayName: "Fallout", ReleaseYear: &y2024,
		OriginalLanguage: "en", RequireDisambiguation: true, Enabled: true,
	}
	if err := st.UpsertCatalogueItem(ctx, &falloutItem); err != nil {
		t.Fatal(err)
	}

	// 1. Seed three resources:
	// - r1: v1 polluted false match to "From" for "From the Vault" (unlocked) -> should clear to unmatched under v2!
	// - r2: "Fallout — From Vaults to Wasteland Making Season One [Behind the Scenes]" matched under v1 to "From" -> Reindex fixes to Fallout S1!
	// - r3: human-corrected mapping "map_hum_2" locked by RunSync -> Reindex must NEVER touch it!
	seedResource(t, st, "vidPollute01", "https://www.youtube.com/watch?v=vidPollute01", "From the Vault", "RandomChan")
	seedResource(t, st, "vidFallout02", "https://www.youtube.com/watch?v=vidFallout02", "Fallout — From Vaults to Wasteland Making Season One [Behind the Scenes]", "Prime Video")
	seedResource(t, st, "vidLocked003", "https://www.youtube.com/watch?v=vidLocked003", "Severance Behind the Scenes Clip", "Apple TV")

	resList, err := st.ListResourcesAfterID(ctx, 0, 20, true)
	if err != nil {
		t.Fatal(err)
	}
	byExt := map[string]domain.DiscoveredResource{}
	for _, r := range resList {
		byExt[r.ProviderItemID] = r
	}

	s1 := 1
	seedV1 := func(resID, workID int64, remoteID, subState string) {
		_, err := st.SaveMatchedBatch(ctx, []store.MatchedBatchItem{{
			ResourceID:   resID,
			Status:       "matched",
			MatchVersion: 1,
			Candidate: &domain.CandidateAssociation{
				ResourceID:          resID,
				CatalogueItemID:     workID,
				Target:              domain.TargetSpec{Scope: domain.TargetScopeSeason, Season: &s1, Ordering: "aired"},
				Category:            domain.ExtrasCategoryBreakdown,
				Subcategory:         domain.SubcategoryBehindTheScenes,
				Spoilers:            domain.SpoilerSpec{Status: domain.SpoilerThroughSeason, Season: &s1},
				MediaConfidence:     0.85,
				TargetConfidence:    0.85,
				CategoryConfidence:  0.90,
				SpoilerConfidence:   0.85,
				CompositeConfidence: 0.86,
				DecisionBucket:      domain.DecisionManualReview,
				SubmissionState:     subState,
				MatchVersion:        1,
			},
		}})
		if err != nil {
			t.Fatal(err)
		}
		if remoteID != "" {
			if _, err := st.DB().Exec(`UPDATE candidate_associations SET remote_mapping_id = ? WHERE resource_id = ?`, remoteID, resID); err != nil {
				t.Fatal(err)
			}
		}
	}

	seedV1(byExt["vidPollute01"].ID, fromItem.ID, "", "pending_local")
	seedV1(byExt["vidFallout02"].ID, fromItem.ID, "", "submitted")
	seedV1(byExt["vidLocked003"].ID, fromItem.ID, "map_hum_2", "submitted")

	// RunSync pulls /internal/v1/moderation/mappings and locks map_hum_2 with human_corrected=1.
	syncStats, err := svc.RunSync(ctx)
	if err != nil {
		t.Fatalf("RunSync failed: %v", err)
	}
	if !modHandlerHit || syncStats.HumanLocked != 1 {
		t.Fatalf("expected moderation sync human lock == 1 (hit=%v), got %+v", modHandlerHit, syncStats)
	}

	// Reindex DryRun first: reports 2 changed, 1 locked skipped, leaves DB untouched!
	dryStats, err := svc.Reindex(ctx, ReindexOptions{DryRun: true})
	if err != nil {
		t.Fatalf("Reindex DryRun failed: %v", err)
	}
	if !dryStats.DryRun || dryStats.Evaluated != 2 || dryStats.Changed != 2 || dryStats.ClearedFalseMatch != 1 || dryStats.SkippedLocked != 1 {
		t.Fatalf("unexpected Reindex dry-run stats: %+v", dryStats)
	}
	candsBefore, _ := st.ListCandidatesForResource(ctx, byExt["vidPollute01"].ID)
	if len(candsBefore) != 1 || candsBefore[0].Candidate.CatalogueItemID != fromItem.ID {
		t.Fatalf("DryRun mutated DB unexpectedly: %+v", candsBefore)
	}

	// Reindex --apply: deletes unsubmitted 'From the Vault', switches Fallout video from From -> Fallout S1 with match_version=2 & MatchTrace, preserves locked row!
	applyStats, err := svc.Reindex(ctx, ReindexOptions{DryRun: false})
	if err != nil {
		t.Fatalf("Reindex apply failed: %v", err)
	}
	if applyStats.DryRun || applyStats.Evaluated != 2 || applyStats.Changed != 2 || applyStats.ClearedFalseMatch != 1 || applyStats.SkippedLocked != 1 {
		t.Fatalf("unexpected Reindex apply stats: %+v", applyStats)
	}

	candsPollute, _ := st.ListCandidatesForResource(ctx, byExt["vidPollute01"].ID)
	if len(candsPollute) != 0 {
		t.Fatalf("expected unsubmitted polluted 'From the Vault' candidate deleted cleanly, still got %+v", candsPollute)
	}
	candsFallout, _ := st.ListCandidatesForResource(ctx, byExt["vidFallout02"].ID)
	if len(candsFallout) < 1 {
		t.Fatalf("expected Fallout S1 v2 candidate created, got none")
	}
	foundFalloutV2 := false
	for _, cv := range candsFallout {
		if cv.Candidate.CatalogueItemID == falloutItem.ID && cv.Candidate.MatchVersion == domain.MatchVersion && cv.Candidate.MatchTrace != nil {
			foundFalloutV2 = true
		}
	}
	if !foundFalloutV2 {
		t.Fatalf("expected Fallout S1 v2 candidate with MatchTrace, got %+v", candsFallout)
	}
	candsLocked, _ := st.ListCandidatesForResource(ctx, byExt["vidLocked003"].ID)
	if len(candsLocked) != 1 || candsLocked[0].Candidate.CatalogueItemID != fromItem.ID || !candsLocked[0].Candidate.HumanCorrected {
		t.Fatalf("expected human_corrected locked candidate untouched, got %+v", candsLocked)
	}

	// Idempotency check: immediate second Reindex reports Changed == 0!
	dryAgain, err := svc.Reindex(ctx, ReindexOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if dryAgain.Changed != 0 {
		t.Fatalf("expected idempotent second Reindex with Changed=0, got %+v", dryAgain)
	}

	// Reindex --apply with OnlyVersion=1 now sees 0 unlocked v1 items (vidLocked003 is locked!).
	v1 := 1
	v1OnlyStats, err := svc.Reindex(ctx, ReindexOptions{DryRun: false, OnlyVersion: &v1})
	if err != nil {
		t.Fatal(err)
	}
	if v1OnlyStats.Evaluated != 0 || v1OnlyStats.SkippedLocked != 1 {
		t.Fatalf("expected 0 evaluated and 1 locked skipped for only_version=1, got %+v", v1OnlyStats)
	}
}

type stubMatchAI struct {
	calls  int
	result *match.AIDisambigResult
	err    error
}

func (m *stubMatchAI) Disambiguate(_ context.Context, req match.AIDisambigRequest) (*match.AIDisambigResult, error) {
	m.calls++
	if m.err != nil {
		return nil, m.err
	}
	return m.result, nil
}

func TestPipelineAIDisambiguationIntegration(t *testing.T) {
	svc, st := setupTestService(t, "")
	ctx := context.Background()

	// Add two identically named/ambiguous works ("The Bear" vs "The Bear Documentary"? Or "Silo" vs "Fallout" collision!).
	y2023 := 2023
	silo := domain.CatalogueItem{
		Provider: "tmdb", ExternalID: "125988", Kind: domain.MediaKindTV,
		Title: "Silo", DisplayName: "Silo", ReleaseYear: &y2023,
		OriginalLanguage: "en", RequireDisambiguation: true, Enabled: true,
	}
	if err := st.UpsertCatalogueItem(ctx, &silo); err != nil {
		t.Fatal(err)
	}
	y2024 := 2024
	fallout := domain.CatalogueItem{
		Provider: "tmdb", ExternalID: "106379", Kind: domain.MediaKindTV,
		Title: "Fallout", DisplayName: "Fallout", ReleaseYear: &y2024,
		OriginalLanguage: "en", RequireDisambiguation: true, Enabled: true,
	}
	if err := st.UpsertCatalogueItem(ctx, &fallout); err != nil {
		t.Fatal(err)
	}

	// 1. Confident match must NEVER invoke MatchAI.
	seedResource(t, st, "aiConfident1", "https://www.youtube.com/watch?v=aiConfident1",
		"Severance Season 2 Episode 4 Breakdown (Woe's Hollow)", "Think Story")
	aiStub := &stubMatchAI{
		result: &match.AIDisambigResult{
			Provider:                "gemini",
			Model:                   "gemini-2.5-flash",
			Verdict:                 "select",
			SelectedCatalogueItemID: &fallout.ID,
			Confidence:              0.91,
			Reasoning:               "Wasteland vault reference",
		},
	}
	svc.MatchAI = aiStub

	st1, err := svc.RunMatchAndClassify(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if st1.AIInvoked != 0 || aiStub.calls != 0 || st1.HighConfidence != 1 {
		t.Fatalf("confident match must not call MatchAI: calls=%d stats=%+v", aiStub.calls, st1)
	}

	// 2. Ambiguous cross-title collision triggers MatchAI -> resolves Fallout S1 cleanly!
	seedResource(t, st, "aiAmbiguous2", "https://www.youtube.com/watch?v=aiAmbiguous2",
		"Fallout | Silo: Vault Season 1 Breakdown", "New Rockstars")
	st2, err := svc.RunMatchAndClassify(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if st2.AIInvoked != 1 || aiStub.calls != 1 || st2.Matched != 1 {
		t.Fatalf("expected 1 AI disambiguation resolution on ambiguous input: calls=%d stats=%+v", aiStub.calls, st2)
	}

	// 3. AI reject_all turns ambiguous candidate cleanly into unmatched without creating DB candidate.
	aiStub.result = &match.AIDisambigResult{
		Provider:  "gemini",
		Model:     "gemini-2.5-flash",
		Verdict:   "reject_all",
		RejectAll: true,
		Reasoning: "generic clip unrelated to either series",
	}
	seedResource(t, st, "aiRejectAll3", "https://www.youtube.com/watch?v=aiRejectAll3",
		"Silo | Fallout: Episode Theories Season 1 Breakdown", "New Rockstars")
	st3, err := svc.RunMatchAndClassify(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if st3.AIInvoked != 1 || st3.Unmatched != 1 || st3.Matched != 0 {
		t.Fatalf("expected AI reject_all to produce unmatched=1 matched=0, got %+v", st3)
	}
}

type stubClassifyAI struct {
	calls int
	hint  *classify.AIHint
	err   error
}

func (s *stubClassifyAI) Classify(_ context.Context, _ domain.DiscoveredResource, _ domain.TargetSpec) (*classify.AIHint, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	return s.hint, nil
}

func TestPipelineAIClassifyGatingAndProducerSyncHumanCorrection(t *testing.T) {
	ctx := context.Background()

	// Part A: AI classification gating + trace + high-confidence cap.
	svcAI, stAI := setupTestService(t, "")
	svcAI.Cfg.AI.Enabled = true
	clsStub := &stubClassifyAI{
		hint: &classify.AIHint{
			Provider:           "gemini",
			Model:              "gemini-2.5-flash",
			Subcategory:        domain.SubcategoryBehindTheScenes,
			CategoryConfidence: 0.91,
			Reasoning:          "feature look at props",
		},
	}
	svcAI.AI = clsStub

	// 1) Strong deterministic breakdown must NOT call AI.
	seedResource(t, stAI, "clsSkip1", "https://www.youtube.com/watch?v=clsSkip1",
		"Severance Season 2 Episode 4 Breakdown", "Think Story")
	stSkip, err := svcAI.RunMatchAndClassify(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if clsStub.calls != 0 || stSkip.AIInvoked != 0 {
		t.Fatalf("expected classify AI skipped on clear deterministic breakdown, calls=%d stats=%+v", clsStub.calls, stSkip)
	}

	// 2) Generic title classified deterministically as SubcategoryOther triggers classify AI,
	// updates Trace.AIUsed / ai_classification evidence, and caps CompositeConfidence < HighConfidence (0.95).
	seedResource(t, stAI, "clsTrig2", "https://www.youtube.com/watch?v=clsTrig2",
		"Severance Season 2 Props Showcase", "Apple TV")
	stTrig, err := svcAI.RunMatchAndClassify(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if clsStub.calls != 1 || stTrig.AIInvoked != 1 || stTrig.Matched != 1 {
		t.Fatalf("expected 1 classify AI invocation on SubcategoryOther, calls=%d stats=%+v", clsStub.calls, stTrig)
	}
	resList, err := stAI.ListResourcesAfterID(ctx, 0, 20, true)
	if err != nil {
		t.Fatal(err)
	}
	var trigResID int64
	for _, r := range resList {
		if r.ProviderItemID == "clsTrig2" {
			trigResID = r.ID
		}
	}
	cands, err := stAI.ListCandidatesForResource(ctx, trigResID)
	if err != nil || len(cands) != 1 {
		t.Fatalf("expected 1 candidate for clsTrig2, err=%v cands=%+v", err, cands)
	}
	gotCand := cands[0].Candidate
	if gotCand.Subcategory != domain.SubcategoryBehindTheScenes {
		t.Fatalf("expected AI-updated subcategory behind_the_scenes, got %q", gotCand.Subcategory)
	}
	if gotCand.CompositeConfidence >= svcAI.Cfg.Thresholds.HighConfidence || gotCand.DecisionBucket != domain.DecisionManualReview {
		t.Fatalf("expected AI-assisted candidate capped below high confidence (%v) in manual_review, got conf=%.4f bucket=%s",
			svcAI.Cfg.Thresholds.HighConfidence, gotCand.CompositeConfidence, gotCand.DecisionBucket)
	}
	if gotCand.MatchTrace == nil || !gotCand.MatchTrace.AIUsed || !strings.Contains(gotCand.MatchTrace.AIDecision, "classify:behind_the_scenes") {
		t.Fatalf("expected MatchTrace AIUsed and classify decision, got %+v", gotCand.MatchTrace)
	}
	ev, _ := stAI.LoadCandidateEvidence(ctx, gotCand.ID)
	var sawAISignal bool
	for _, s := range ev {
		if s.Stage == "ai_classification" {
			sawAISignal = true
		}
	}
	if !sawAISignal {
		t.Fatalf("expected ai_classification evidence signal, got %+v", ev)
	}

	// Part B: Producer-token sync preserves human_corrected from both /internal/v1/candidates and /internal/v1/candidates/:id.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/internal/v1/moderation/mappings":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"code":"FORBIDDEN","message":"producer token"}}`))
		case r.URL.Path == "/internal/v1/candidates" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{
					"id":                "map_list_corr",
					"review_state":      "pending",
					"version":           2,
					"human_corrected":   true,
					"corrected_from_id": "map_old",
					"resource":          map[string]any{"id": "res_l", "availability": "available"},
				}},
				"next_cursor": nil,
				"request_id":  "req_list",
			})
		case r.URL.Path == "/internal/v1/candidates/map_detail_corr" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"mapping": map[string]any{
					"id":               "map_detail_corr",
					"review_state":     "pending",
					"version":          3,
					"human_corrected":  true,
					"superseded_by_id": "map_new",
					"resource":         map[string]any{"id": "res_d", "availability": "available"},
				},
				"request_id": "req_det",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	svcSync, stSync := setupTestService(t, srv.URL)
	seedResource(t, stSync, "syncList1", "https://www.youtube.com/watch?v=syncList1", "Severance Season 1 Breakdown", "Think Story")
	seedResource(t, stSync, "syncDetail2", "https://www.youtube.com/watch?v=syncDetail2", "Severance Season 2 Recap", "Think Story")
	syncResList, err := stSync.ListResourcesAfterID(ctx, 0, 20, true)
	if err != nil {
		t.Fatal(err)
	}
	resByExt := map[string]int64{}
	for _, r := range syncResList {
		resByExt[r.ProviderItemID] = r.ID
	}
	items, _ := stSync.ListCatalogueItems(ctx, true, 0)
	sevID := items[0].ID
	s1 := 1
	insertSubmitted := func(resID int64, remoteID string) {
		_, err := stSync.SaveMatchedBatch(ctx, []store.MatchedBatchItem{{
			ResourceID:   resID,
			Status:       "matched",
			MatchVersion: 1,
			Candidate: &domain.CandidateAssociation{
				ResourceID:          resID,
				CatalogueItemID:     sevID,
				Target:              domain.TargetSpec{Scope: domain.TargetScopeSeason, Season: &s1, Ordering: "aired"},
				Category:            domain.ExtrasCategoryBreakdown,
				Subcategory:         domain.SubcategoryBreakdown,
				Spoilers:            domain.SpoilerSpec{Status: domain.SpoilerThroughSeason, Season: &s1},
				CompositeConfidence: 0.90,
				DecisionBucket:      domain.DecisionManualReview,
				SubmissionState:     "submitted",
				MatchVersion:        1,
			},
		}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stSync.DB().Exec(`UPDATE candidate_associations SET remote_mapping_id = ? WHERE resource_id = ?`, remoteID, resID); err != nil {
			t.Fatal(err)
		}
	}
	insertSubmitted(resByExt["syncList1"], "map_list_corr")
	insertSubmitted(resByExt["syncDetail2"], "map_detail_corr")

	syncStats, err := svcSync.RunSync(ctx)
	if err != nil {
		t.Fatalf("RunSync failed: %v", err)
	}
	if syncStats.HumanLocked != 2 {
		t.Fatalf("expected 2 human_corrected candidates locked across list+detail producer sync, got %+v", syncStats)
	}

	reStats, err := svcSync.Reindex(ctx, ReindexOptions{DryRun: false})
	if err != nil {
		t.Fatal(err)
	}
	if reStats.SkippedLocked != 2 || reStats.Changed != 0 {
		t.Fatalf("expected Reindex to skip both human_corrected candidates cleanly, got %+v", reStats)
	}
	for _, rid := range []int64{resByExt["syncList1"], resByExt["syncDetail2"]} {
		cs, _ := stSync.ListCandidatesForResource(ctx, rid)
		if len(cs) != 1 || !cs[0].Candidate.HumanCorrected || !cs[0].Candidate.HumanOverrideLocked {
			t.Fatalf("expected resource %d locked with HumanCorrected=true, got %+v", rid, cs)
		}
	}
}
