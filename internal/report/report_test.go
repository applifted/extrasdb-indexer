package report

import (
	"bytes"
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

func TestReportsAndReviewCSVExcludeRestrictedProviderFields(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "rep.db"), 5000)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	work := domain.CatalogueItem{
		Provider: "tmdb", Kind: domain.MediaKindTV, ExternalID: "95396",
		Title: "Severance", DisplayName: "Severance", Enabled: true,
	}
	if err := st.UpsertCatalogueItem(ctx, &work); err != nil {
		t.Fatal(err)
	}
	seed := work.ID
	res := domain.DiscoveredResource{
		Provider: "youtube", ProviderItemID: "xEQP4VVuyrY",
		CanonicalURL: "https://www.youtube.com/watch?v=xEQP4VVuyrY",
		SourceKind:   "api", SourceRef: "yt:1", PermissionBasis: "channel",
		SeedCatalogueItemID: &seed,
		Title:               "Severance Episode 4 Review",
		DescriptionExcerpt:  "RESTRICTED_RAW_DESCRIPTION_SHOULD_NEVER_BE_EXPORTED",
		RawMetadataJSON:     `{"secret_api_blob":"RESTRICTED_PROVIDER_BLOB"}`,
		ChannelTitle:        "Think Story",
	}
	if _, err := st.UpsertDiscoveredResource(ctx, &res); err != nil {
		t.Fatal(err)
	}
	s2, e4 := 2, 4
	cand := domain.CandidateAssociation{
		ResourceID: res.ID, CatalogueItemID: work.ID,
		Target:          domain.TargetSpec{Scope: domain.TargetScopeEpisode, Season: &s2, Episode: &e4, Ordering: "aired"},
		Category:        domain.ExtrasCategoryBreakdown,
		Subcategory:     domain.SubcategoryBreakdown,
		Spoilers:        domain.SpoilerSpec{Status: domain.SpoilerThroughEpisode, Season: &s2, Episode: &e4},
		MediaConfidence: 0.9, TargetConfidence: 0.85, CategoryConfidence: 0.9, SpoilerConfidence: 0.8, CompositeConfidence: 0.87,
		DecisionBucket: domain.DecisionManualReview,
		Evidence:       []domain.MatchSignal{{Stage: "title", Text: "Exact title", Weight: 0.4}},
	}
	if _, err := st.UpsertCandidateAssociation(ctx, &cand); err != nil {
		t.Fatal(err)
	}

	rep, err := GeneratePilotReport(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if rep.TotalWorks != 1 || rep.Shows[0].ManualReview != 1 {
		t.Fatalf("unexpected report: %+v", rep)
	}

	var term bytes.Buffer
	if err := WriteTerminalSummary(&term, rep); err != nil || !strings.Contains(term.String(), "Severance") {
		t.Fatalf("WriteTerminalSummary failed: %s err=%v", term.String(), err)
	}

	dir := t.TempDir()
	mdPath := filepath.Join(dir, "pilot.md")
	jsonPath := filepath.Join(dir, "pilot.json")
	csvPath := filepath.Join(dir, "review.csv")
	if err := WriteMarkdown(mdPath, rep); err != nil {
		t.Fatal(err)
	}
	if err := WriteJSON(jsonPath, rep); err != nil {
		t.Fatal(err)
	}
	rowsWritten, err := WriteReviewCSV(ctx, st, csvPath, true)
	if err != nil || rowsWritten != 1 {
		t.Fatalf("WriteReviewCSV rows=%d err=%v", rowsWritten, err)
	}

	for _, p := range []string{mdPath, jsonPath, csvPath} {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		txt := string(raw)
		if strings.Contains(txt, "RESTRICTED_RAW_DESCRIPTION") || strings.Contains(txt, "RESTRICTED_PROVIDER_BLOB") {
			t.Fatalf("restricted provider field leaked in %s: %s", p, txt)
		}
	}

	f, _ := os.Open(csvPath)
	defer f.Close()
	records, err := csv.NewReader(f).ReadAll()
	if err != nil || len(records) != 2 {
		t.Fatalf("unexpected CSV rows=%d err=%v", len(records), err)
	}
}
