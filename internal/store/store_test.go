package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/domain"
)

func TestStoreMigrationsLocksAndRetention(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(ctx, dbPath, 5000)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	yr := 2022
	work := domain.CatalogueItem{
		Provider:         "tmdb",
		Kind:             domain.MediaKindTV,
		ExternalID:       "95396",
		Title:            "Severance",
		DisplayName:      "Severance",
		ReleaseYear:      &yr,
		OriginalLanguage: "en",
		Enabled:          true,
	}
	if err := st.UpsertCatalogueItem(ctx, &work); err != nil {
		t.Fatalf("UpsertCatalogueItem failed: %v", err)
	}

	expiredTime := time.Now().UTC().Add(-1 * time.Hour).Format(time.RFC3339Nano)
	res := domain.DiscoveredResource{
		Provider:          "youtube",
		ProviderItemID:    "dQw4w9WgXcQ",
		CanonicalURL:      "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		SourceKind:        "api",
		SourceRef:         "yt:UCabc",
		PermissionBasis:   "youtube channel uploads read",
		Title:             "Severance S02E04 Breakdown",
		Language:          "en",
		MetadataExpiresAt: expiredTime,
		ProcessingStatus:  "new",
	}
	created, err := st.UpsertDiscoveredResource(ctx, &res)
	if err != nil || !created {
		t.Fatalf("UpsertDiscoveredResource created=%v err=%v", created, err)
	}

	sNum, eNum := 2, 4
	cand := domain.CandidateAssociation{
		ResourceID:          res.ID,
		CatalogueItemID:     work.ID,
		Target:              domain.TargetSpec{Scope: domain.TargetScopeEpisode, Season: &sNum, Episode: &eNum, Ordering: "aired"},
		Category:            domain.ExtrasCategoryBreakdown,
		Subcategory:         domain.SubcategoryBreakdown,
		Spoilers:            domain.SpoilerSpec{Status: domain.SpoilerThroughEpisode, Season: &sNum, Episode: &eNum},
		MediaConfidence:     0.98,
		TargetConfidence:    0.96,
		CategoryConfidence:  0.95,
		SpoilerConfidence:   0.85,
		CompositeConfidence: 0.96,
		DecisionBucket:      domain.DecisionHighConfidence,
		Evidence:            []domain.MatchSignal{{Stage: "title", Text: "Exact series title", Weight: 0.4}},
	}
	locked, err := st.UpsertCandidateAssociation(ctx, &cand)
	if err != nil || locked {
		t.Fatalf("UpsertCandidateAssociation locked=%v err=%v", locked, err)
	}

	if err := st.RecordSubmission(ctx, struct {
		CandidateID     int64
		IdempotencyKey  string
		PayloadHash     string
		DryRun          bool
		HTTPStatus      int
		Outcome         string
		RemoteMappingID string
		SubmissionState string
		RequestID       string
		ResponseExcerpt string
	}{
		CandidateID:     cand.ID,
		IdempotencyKey:  "idx-test-1",
		PayloadHash:     "abc123",
		DryRun:          false,
		HTTPStatus:      201,
		Outcome:         "created",
		RemoteMappingID: "map_123",
		SubmissionState: "submitted",
		RequestID:       "req_1",
	}); err != nil {
		t.Fatalf("RecordSubmission failed: %v", err)
	}

	// Sync a human rejection from ExtrasDB and verify reprocessing cannot overwrite it.
	rows, err := st.ApplyRemoteSyncState(ctx, "map_123", "rejected", 2, false)
	if err != nil || rows != 1 {
		t.Fatalf("ApplyRemoteSyncState rows=%d err=%v", rows, err)
	}

	cand.CompositeConfidence = 0.99
	cand.DecisionBucket = domain.DecisionHighConfidence
	locked, err = st.UpsertCandidateAssociation(ctx, &cand)
	if err != nil || !locked {
		t.Fatalf("expected human_override_locked=1 to skip overwrite; got locked=%v err=%v", locked, err)
	}

	// Prune expired YouTube metadata and ensure canonical URL & candidate remain intact while raw metadata is redacted.
	redacted, _, err := st.PruneExpiredProviderMetadata(ctx, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil || redacted != 1 {
		t.Fatalf("PruneExpiredProviderMetadata redacted=%d err=%v", redacted, err)
	}

	page, err := st.ListResourcesAfterID(ctx, 0, 10, true)
	if err != nil || len(page) != 1 || !page[0].RawMetadataRedacted {
		t.Fatalf("expected 1 redacted resource, got %+v err=%v", page, err)
	}
	if page[0].CanonicalURL != "https://www.youtube.com/watch?v=dQw4w9WgXcQ" {
		t.Fatalf("canonical URL was altered during metadata redaction: %q", page[0].CanonicalURL)
	}

	sum, err := st.GetStatusSummary(ctx)
	if err != nil {
		t.Fatalf("GetStatusSummary failed: %v", err)
	}
	if sum.HumanLockedCount != 1 || sum.RedactedResources != 1 || sum.CandidatesTotal != 1 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
}

func TestMigrateFromV1PreservesData(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "v1_upgrade.db")

	// Build an authentic v1 database containing catalogue items, episodes, discovered resources,
	// unlocked + human-locked candidates, matching evidence, and API usage counters.
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open v1 failed: %v", err)
	}
	v1SQL, err := migrationsFS.ReadFile("migrations/0001_initial.sql")
	if err != nil {
		t.Fatalf("read 0001_initial.sql: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, string(v1SQL)); err != nil {
		t.Fatalf("apply v1 schema: %v", err)
	}
	now := "2026-04-01T00:00:00Z"
	seedStmts := []string{
		`INSERT INTO schema_migrations (version, name, applied_at) VALUES (1, '0001_initial.sql', '` + now + `');`,
		`INSERT INTO catalogue_items (id, provider, kind, external_id, title, display_name, release_year, require_disambiguation, enabled, created_at, updated_at)
		 VALUES (1, 'tmdb', 'tv', '124364', 'FROM', 'FROM', 2022, 0, 1, '` + now + `', '` + now + `'),
		        (2, 'tmdb', 'tv', '106379', 'Fallout', 'Fallout', 2024, 0, 1, '` + now + `', '` + now + `');`,
		`INSERT INTO seasons_episodes (catalogue_item_id, season_number, episode_number, is_season_record, is_special, title, air_date, ordering, episode_count, is_complete, created_at, updated_at)
		 VALUES (2, 1, 1, 0, 0, 'The End', '2024-04-10', 'aired', 0, 0, '` + now + `', '` + now + `');`,
		`INSERT INTO discovered_resources (id, provider, provider_item_id, canonical_url, source_kind, source_ref, permission_basis, title, language, processing_status, match_version, created_at, updated_at)
		 VALUES (10, 'youtube', 'vidLocked1', 'https://www.youtube.com/watch?v=vidLocked1', 'api', 'yt:UC1', 'public', 'Locked Video', 'en', 'matched', 1, '` + now + `', '` + now + `'),
		        (11, 'youtube', 'vidOpen2', 'https://www.youtube.com/watch?v=vidOpen2', 'api', 'yt:UC1', 'public', 'Fallout — From Vaults to Wasteland', 'en', 'matched', 1, '` + now + `', '` + now + `');`,
		`INSERT INTO candidate_associations (
			id, resource_id, catalogue_item_id, target_scope, target_key, category, subcategory,
			spoiler_status, media_confidence, target_confidence, category_confidence, spoiler_confidence,
			composite_confidence, decision_bucket, submission_state, remote_mapping_id, human_override_locked, lock_reason, match_version, created_at, updated_at
		) VALUES
		 (100, 10, 2, 'series', 'series', 'breakdown', 'breakdown', 'unknown', 0.9, 0.9, 0.9, 0.8, 0.9, 'manual_review', 'submitted', 'map_locked', 1, 'moderator_approved', 1, '` + now + `', '` + now + `'),
		 (101, 11, 1, 'series', 'series', 'breakdown', 'breakdown', 'unknown', 0.95, 0.95, 0.95, 0.8, 0.96, 'high_confidence', 'pending_local', '', 0, '', 1, '` + now + `', '` + now + `');`,
		`INSERT INTO matching_evidence (candidate_id, signal_stage, signal_text, weight, created_at)
		 VALUES (100, 'title', 'Locked evidence', 0.5, '` + now + `'),
		        (101, 'title', 'v1 false match', 0.5, '` + now + `');`,
		`INSERT INTO api_usage (provider, bucket, date_utc, requests_count, units_used, updated_at)
		 VALUES ('tmdb', 'details', '2026-04-01', 12, 12, '` + now + `');`,
	}
	for _, stmt := range seedStmts {
		if _, err := rawDB.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed v1 statement failed (%s): %v", stmt, err)
		}
	}
	_ = rawDB.Close()

	// Opening with store.Open must migrate v1 -> v2 cleanly without altering existing data.
	st, err := Open(ctx, dbPath, 5000)
	if err != nil {
		t.Fatalf("Open(v1 db) failed: %v", err)
	}
	defer st.Close()

	var migCount int
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&migCount); err != nil {
		t.Fatalf("query schema_migrations: %v", err)
	}
	if migCount != 2 {
		t.Fatalf("expected 2 applied migrations, got %d", migCount)
	}

	items, err := st.ListCatalogueItems(ctx, false, 10)
	if err != nil || len(items) != 2 {
		t.Fatalf("expected 2 preserved catalogue items, got len=%d err=%v", len(items), err)
	}
	if items[0].RequireDisambiguationOverride != nil {
		t.Fatalf("expected NULL require_disambiguation_override on migrated v1 row, got %v", items[0].RequireDisambiguationOverride)
	}

	eps, err := st.ListEpisodesForWork(ctx, 2)
	if err != nil || len(eps) != 1 || eps[0].Title != "The End" {
		t.Fatalf("expected preserved episode 'The End', got %+v err=%v", eps, err)
	}

	cands, err := st.ListCandidatesAfterID(ctx, 0, 10, nil)
	if err != nil || len(cands) != 2 {
		t.Fatalf("expected 2 preserved candidates, got len=%d err=%v", len(cands), err)
	}
	if cands[0].Candidate.MatchOutcome != domain.MatchOutcomeSingle || !cands[0].Candidate.HumanOverrideLocked || cands[0].Candidate.HumanCorrected {
		t.Fatalf("unexpected migrated locked candidate fields: %+v", cands[0].Candidate)
	}

	// Reindex helper must find only v1 resources when filtered to onlyVersion=1.
	v1 := 1
	v1Resources, err := st.ListResourcesForReindex(ctx, 0, 10, &v1)
	if err != nil || len(v1Resources) != 2 {
		t.Fatalf("expected 2 v1 resources for reindex, got len=%d err=%v", len(v1Resources), err)
	}

	// Verify SaveMatchedBatch respects human locks (both human_override_locked=1 and human_corrected=1)
	// while replacing stale unlocked v1 candidates on reindex.
	if _, err := st.MarkCandidateHumanCorrected(ctx, "map_locked", "approved", 3, false); err != nil {
		t.Fatalf("MarkCandidateHumanCorrected failed: %v", err)
	}
	lockedIDs, err := st.ListLockedResourceIDs(ctx)
	if err != nil || !lockedIDs[10] || lockedIDs[11] {
		t.Fatalf("unexpected locked resource map: %+v err=%v", lockedIDs, err)
	}

	trace := domain.MatchTrace{
		MatchVersion:     domain.MatchVersion,
		Outcome:          domain.MatchOutcomeSingle,
		DecisionReason:   "reindexed to Fallout",
		PositiveEvidence: []domain.MatchSignal{{Stage: "title", Text: "Fallout exact", Weight: 0.5}},
	}
	traceJSON, _ := json.Marshal(trace)
	newCand := &domain.CandidateAssociation{
		ResourceID:          11,
		CatalogueItemID:     2,
		Target:              domain.TargetSpec{Scope: domain.TargetScopeSeries, Ordering: "aired"},
		Category:            domain.ExtrasCategoryBreakdown,
		Subcategory:         domain.SubcategoryBehindTheScenes,
		Spoilers:            domain.SpoilerSpec{Status: domain.SpoilerThroughSeason},
		MediaConfidence:     0.97,
		TargetConfidence:    0.92,
		CategoryConfidence:  0.90,
		SpoilerConfidence:   0.85,
		CompositeConfidence: 0.94,
		DecisionBucket:      domain.DecisionHighConfidence,
		MatchVersion:        domain.MatchVersion,
		MatchOutcome:        domain.MatchOutcomeSingle,
		MatchTrace:          &trace,
		MatchTraceJSON:      string(traceJSON),
		Evidence:            []domain.MatchSignal{{Stage: "title", Text: "Fallout exact", Weight: 0.5}},
	}
	lockedSkipped, err := st.SaveMatchedBatch(ctx, []MatchedBatchItem{
		{
			ResourceID:   10,
			Status:       "matched",
			MatchVersion: domain.MatchVersion,
			Candidate: &domain.CandidateAssociation{
				ResourceID:          10,
				CatalogueItemID:     1,
				Target:              domain.TargetSpec{Scope: domain.TargetScopeSeries, Ordering: "aired"},
				Category:            domain.ExtrasCategoryBreakdown,
				Subcategory:         domain.SubcategoryBreakdown,
				Spoilers:            domain.SpoilerSpec{Status: domain.SpoilerUnknown},
				MediaConfidence:     0.85,
				TargetConfidence:    0.85,
				CategoryConfidence:  0.85,
				SpoilerConfidence:   0.85,
				CompositeConfidence: 0.85,
				DecisionBucket:      domain.DecisionManualReview,
				MatchVersion:        domain.MatchVersion,
				MatchOutcome:        domain.MatchOutcomeSingle,
			},
		},
		{
			ResourceID:   11,
			Status:       "matched",
			MatchVersion: domain.MatchVersion,
			Candidate:    newCand,
		},
	})
	if err != nil {
		t.Fatalf("SaveMatchedBatch during v2 reindex failed: %v", err)
	}
	if lockedSkipped != 1 {
		t.Fatalf("expected 1 locked resource skipped, got %d", lockedSkipped)
	}

	// Resource 10's locked Fallout candidate must remain untouched!
	r10Cands, err := st.ListCandidatesForResource(ctx, 10)
	if err != nil || len(r10Cands) != 1 || r10Cands[0].Candidate.CatalogueItemID != 2 || !r10Cands[0].Candidate.HumanCorrected {
		t.Fatalf("locked candidate was modified or deleted: %+v err=%v", r10Cands, err)
	}
	// Resource 11's stale v1 FROM candidate must be replaced with the new v2 Fallout candidate + trace.
	r11Cands, err := st.ListCandidatesForResource(ctx, 11)
	if err != nil || len(r11Cands) != 1 || r11Cands[0].Candidate.CatalogueItemID != 2 || r11Cands[0].Candidate.MatchVersion != 2 {
		t.Fatalf("expected v2 replacement for unlocked resource 11, got %+v err=%v", r11Cands, err)
	}
	if r11Cands[0].Candidate.MatchTrace == nil || r11Cands[0].Candidate.MatchTrace.DecisionReason != "reindexed to Fallout" {
		t.Fatalf("expected parsed MatchTrace on v2 candidate, got %+v", r11Cands[0].Candidate.MatchTrace)
	}

	// Re-opening must be idempotent.
	_ = st.Close()
	st2, err := Open(ctx, dbPath, 5000)
	if err != nil {
		t.Fatalf("re-open migrated DB failed: %v", err)
	}
	defer st2.Close()
}

func TestMigrateFromLiveStagingCopyIfPresent(t *testing.T) {
	srcPath := filepath.Join("..", "..", "data", "live_staging.db")
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("data/live_staging.db not present")
		}
		t.Fatalf("read %s: %v", srcPath, err)
	}
	copyPath := filepath.Join(t.TempDir(), "live_staging_copy.db")
	if err := os.WriteFile(copyPath, raw, 0o600); err != nil {
		t.Fatalf("write temp db copy: %v", err)
	}

	// Count baseline rows before migration.
	ctx := context.Background()
	preDB, err := sql.Open("sqlite", copyPath)
	if err != nil {
		t.Fatalf("open temp copy: %v", err)
	}
	countRows := func(db *sql.DB, table string) int {
		var n int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		return n
	}
	preCat := countRows(preDB, "catalogue_items")
	preEp := countRows(preDB, "seasons_episodes")
	preRes := countRows(preDB, "discovered_resources")
	preCand := countRows(preDB, "candidate_associations")
	_ = preDB.Close()

	st, err := Open(ctx, copyPath, 5000)
	if err != nil {
		t.Fatalf("Open temp staging copy failed: %v", err)
	}
	defer st.Close()

	if postCat := countRows(st.DB(), "catalogue_items"); postCat != preCat {
		t.Fatalf("catalogue_items count changed: %d -> %d", preCat, postCat)
	}
	if postEp := countRows(st.DB(), "seasons_episodes"); postEp != preEp {
		t.Fatalf("seasons_episodes count changed: %d -> %d", preEp, postEp)
	}
	if postRes := countRows(st.DB(), "discovered_resources"); postRes != preRes {
		t.Fatalf("discovered_resources count changed: %d -> %d", preRes, postRes)
	}
	if postCand := countRows(st.DB(), "candidate_associations"); postCand != preCand {
		t.Fatalf("candidate_associations count changed: %d -> %d", preCand, postCand)
	}
}
