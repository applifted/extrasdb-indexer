package provider

import (
	"context"
	"path/filepath"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/store"
)

// DiscoverPilotFixture loads the committed offline 10-show pilot fixture dataset cleanly.
func DiscoverPilotFixture(ctx context.Context, st *store.Store, fixturePath string) (int, int, error) {
	if fixturePath == "" {
		fixturePath = filepath.Join("testdata", "pilot", "pilot_candidates.jsonl")
	}
	return ImportJSONLFeed(ctx, st, fixturePath, 30*24*time.Hour)
}
