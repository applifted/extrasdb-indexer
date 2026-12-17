package store

import (
	"context"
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
