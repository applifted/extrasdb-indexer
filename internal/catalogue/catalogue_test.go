package catalogue

import (
	"context"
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
