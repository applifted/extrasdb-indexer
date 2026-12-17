package catalogue

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

func TestImportShowsAndBootstrapOffline(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "cat.db"), 5000)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	sf, err := LoadShowsFile(filepath.Join("..", "..", "shows.example.yaml"))
	if err != nil {
		t.Fatalf("LoadShowsFile failed: %v", err)
	}
	if len(sf.Shows) != 10 {
		t.Fatalf("expected 10 initial shows, got %d", len(sf.Shows))
	}

	// Enforce explicit --limit guard cleanly (never auto-expand beyond configured limit).
	importedLimited, err := ImportShows(ctx, st, sf, 3)
	if err != nil || importedLimited != 3 {
		t.Fatalf("expected 3 imported shows, got %d err=%v", importedLimited, err)
	}
	importedAll, err := ImportShows(ctx, st, sf, 10)
	if err != nil || importedAll != 10 {
		t.Fatalf("expected 10 imported shows, got %d err=%v", importedAll, err)
	}

	resolver, err := LoadFixtureMetadataResolver(filepath.Join("..", "..", "testdata", "pilot", "catalogue_metadata.json"))
	if err != nil {
		t.Fatalf("LoadFixtureMetadataResolver failed: %v", err)
	}

	worksUpdated, epCount, err := Bootstrap(ctx, st, resolver, 10, 7*24*time.Hour)
	if err != nil {
		t.Fatalf("Bootstrap failed: %v", err)
	}
	if worksUpdated != 10 || epCount < 40 {
		t.Fatalf("unexpected bootstrap counts: works=%d episodes=%d", worksUpdated, epCount)
	}

	dark, err := st.GetCatalogueItemByExternalID(ctx, "tmdb", domain.MediaKindTV, "70523")
	if err != nil || dark == nil {
		t.Fatalf("expected Dark (70523), got %+v err=%v", dark, err)
	}
	if dark.OriginalLanguage != "de" || !dark.RequireDisambiguation {
		t.Fatalf("expected disambiguated German Dark item, got %+v", dark)
	}
	darkEps, err := st.ListEpisodesForWork(ctx, dark.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundGeheimnisse := false
	for _, ep := range darkEps {
		if !ep.IsSeasonRecord && ep.SeasonNumber == 1 && ep.EpisodeNumber == 1 && ep.OriginalTitle == "Geheimnisse" {
			foundGeheimnisse = true
		}
	}
	if !foundGeheimnisse {
		t.Fatal("expected Dark S01E01 original German title Geheimnisse")
	}

	outYAML := filepath.Join(t.TempDir(), "nested", "shows.out.yaml")
	if err := SaveShowsFile(outYAML, sf); err != nil {
		t.Fatalf("SaveShowsFile failed: %v", err)
	}
	reloaded, err := LoadShowsFile(outYAML)
	if err != nil || len(reloaded.Shows) != 10 {
		t.Fatalf("reload SaveShowsFile failed: %+v err=%v", reloaded, err)
	}
}

type staticMetadataResolver struct {
	works map[string]*WorkMetadata
}

func (r *staticMetadataResolver) ResolveWorkMetadata(_ context.Context, item domain.CatalogueItem) (*WorkMetadata, error) {
	if w, ok := r.works[item.ExternalID]; ok {
		cp := *w
		return &cp, nil
	}
	return nil, nil
}

func TestAutoDisambiguationAndYAMLOverrides(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	yamlPath := filepath.Join(tmp, "shows.yaml")
	yamlContent := `schema_version: 1
catalogue_name: disambig-test
auto_expand: false
shows:
  - provider: tmdb
    kind: tv
    tmdb_id: "124364"
    title: "FROM"
    release_year: 2022
  - provider: tmdb
    kind: tv
    tmdb_id: "1408"
    title: "House"
    release_year: 2004
  - provider: tmdb
    kind: tv
    tmdb_id: "94997"
    title: "House of the Dragon"
    release_year: 2022
  - provider: tmdb
    kind: tv
    tmdb_id: "78191"
    title: "You"
    release_year: 2018
    require_disambiguation: false
  - provider: tmdb
    kind: tv
    tmdb_id: "95396"
    title: "Severance"
    release_year: 2022
`
	if err := os.WriteFile(yamlPath, []byte(yamlContent), 0o600); err != nil {
		t.Fatal(err)
	}
	sf, err := LoadShowsFile(yamlPath)
	if err != nil {
		t.Fatalf("LoadShowsFile failed: %v", err)
	}

	st, err := store.Open(ctx, filepath.Join(tmp, "cat.db"), 5000)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	n, err := ImportShows(ctx, st, sf, 0)
	if err != nil || n != 5 {
		t.Fatalf("ImportShows n=%d err=%v", n, err)
	}

	fromItem, err := st.GetCatalogueItemByExternalID(ctx, "tmdb", domain.MediaKindTV, "124364")
	if err != nil || fromItem == nil || !fromItem.RequireDisambiguation || fromItem.RequireDisambiguationOverride != nil {
		t.Fatalf("expected FROM auto require_disambiguation=true without override, got %+v err=%v", fromItem, err)
	}

	houseItem, err := st.GetCatalogueItemByExternalID(ctx, "tmdb", domain.MediaKindTV, "1408")
	if err != nil || houseItem == nil || !houseItem.RequireDisambiguation {
		t.Fatalf("expected House auto require_disambiguation=true due to common word + competing House of the Dragon, got %+v err=%v", houseItem, err)
	}

	youItem, err := st.GetCatalogueItemByExternalID(ctx, "tmdb", domain.MediaKindTV, "78191")
	if err != nil || youItem == nil || youItem.RequireDisambiguation || youItem.RequireDisambiguationOverride == nil || *youItem.RequireDisambiguationOverride {
		t.Fatalf("expected explicit YAML override require_disambiguation=false on You to stick, got %+v err=%v", youItem, err)
	}

	hotdItem, err := st.GetCatalogueItemByExternalID(ctx, "tmdb", domain.MediaKindTV, "94997")
	if err != nil || hotdItem == nil || hotdItem.RequireDisambiguation {
		t.Fatalf("expected House of the Dragon NOT flagged require_disambiguation, got %+v err=%v", hotdItem, err)
	}

	runtime45 := 45
	resolver := &staticMetadataResolver{
		works: map[string]*WorkMetadata{
			"124364": {
				Provider:        "tmdb",
				Kind:            domain.MediaKindTV,
				ExternalID:      "124364",
				Title:           "FROM",
				PosterPath:      "/from-poster.jpg",
				BackdropPath:    "/from-backdrop.jpg",
				Overview:        "Unravel the mystery of a city in middle U.S.A. that imprisons everyone who enters.",
				VoteAverage:     8.1,
				Popularity:      120.5,
				Status:          "Returning Series",
				ContextKeywords: []string{"Boyd Stevens", "MGM+", "Jack Bender"},
				Seasons: []SeasonSummary{
					{SeasonNumber: 3, EpisodeCount: 10, Name: "Season 3", Overview: "S3 overview", PosterPath: "/s3.jpg", AirDate: "2024-09-22"},
				},
				Episodes: []EpisodeMeta{
					{SeasonNumber: 3, EpisodeNumber: 5, Title: "The Light of Day", Overview: "Boyd faces a choice.", StillPath: "/s3e5.jpg", Runtime: &runtime45, AirDate: "2024-10-20"},
				},
			},
			"78191": {
				Provider:   "tmdb",
				Kind:       domain.MediaKindTV,
				ExternalID: "78191",
				Title:      "You",
				Overview:   "Joe Goldberg stalks New York.",
			},
		},
	}

	worksUpdated, epCount, err := Bootstrap(ctx, st, resolver, 10, 24*time.Hour)
	if err != nil || worksUpdated != 2 || epCount != 2 {
		t.Fatalf("Bootstrap worksUpdated=%d epCount=%d err=%v", worksUpdated, epCount, err)
	}

	fromAfter, err := st.GetCatalogueItemByExternalID(ctx, "tmdb", domain.MediaKindTV, "124364")
	if err != nil || fromAfter.PosterPath != "/from-poster.jpg" || fromAfter.Status != "Returning Series" || len(fromAfter.ContextKeywords) != 3 {
		t.Fatalf("expected artwork & context metadata saved on FROM, got %+v err=%v", fromAfter, err)
	}
	fromEps, err := st.ListEpisodesForWork(ctx, fromAfter.ID)
	if err != nil || len(fromEps) != 2 {
		t.Fatalf("expected season + episode saved, got %+v err=%v", fromEps, err)
	}
	if fromEps[0].PosterPath != "/s3.jpg" || fromEps[1].StillPath != "/s3e5.jpg" || fromEps[1].Runtime == nil || *fromEps[1].Runtime != 45 {
		t.Fatalf("expected season poster and episode still/runtime preserved, got %+v", fromEps)
	}

	youAfter, err := st.GetCatalogueItemByExternalID(ctx, "tmdb", domain.MediaKindTV, "78191")
	if err != nil || youAfter.RequireDisambiguation {
		t.Fatalf("expected Bootstrap to preserve explicit YAML require_disambiguation=false on You, got %+v err=%v", youAfter, err)
	}
}
