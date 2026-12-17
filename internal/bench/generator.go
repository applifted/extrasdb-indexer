package bench

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/domain"
	"github.com/applifted/extrasdb-indexer/internal/store"
)

// SeedParams configures deterministic large-scale synthetic catalogue + candidate generation.
type SeedParams struct {
	Shows      int
	Episodes   int
	Candidates int
	Seed       uint64
}

// DefaultScaleParams returns the Milestone 9 scalability benchmark sizes (500 / 25,000 / 100,000).
func DefaultScaleParams() SeedParams {
	return SeedParams{
		Shows:      500,
		Episodes:   25000,
		Candidates: 100000,
		Seed:       20261217,
	}
}

// PopulateSyntheticScale populates `st` with synthetic shows, episodes, and video leads in bounded transactions.
func PopulateSyntheticScale(ctx context.Context, st *store.Store, p SeedParams) error {
	if p.Shows <= 0 {
		p.Shows = 500
	}
	if p.Episodes <= 0 {
		p.Episodes = 25000
	}
	if p.Candidates <= 0 {
		p.Candidates = 100000
	}
	rng := rand.New(rand.NewPCG(p.Seed, p.Seed^0x9e3779b97f4a7c15))

	adjectives := []string{"Crimson", "Silent", "Glass", "Northern", "Broken", "Sunken", "Velvet", "Hollow", "Hidden", "Obsidian", "Silver", "Amber", "Fading", "Lunar", "Coastal"}
	nouns := []string{"Meridian", "Horizon", "Signal", "Citadel", "Archive", "Frontier", "Chronicle", "Paradox", "Dominion", "Harbor", "Station", "Labyrinth", "Protocol", "Outpost", "Legacy"}
	creators := []string{"Think Story", "Heavy Spoilers", "ScreenCrush", "New Rockstars", "Man of Recaps", "Recap & Chill", "Alt Shift X"}
	catTags := []string{"Breakdown", "Season Recap", "Ending Explained", "Easter Eggs", "Video Essay", "Bloopers"}

	// Create unique multi-word show names so synthetic catalogue doesn't cause bogus collisions across 500 shows.
	works := make([]domain.CatalogueItem, 0, p.Shows)
	epsPerShow := p.Episodes / p.Shows
	if epsPerShow < 1 {
		epsPerShow = 1
	}

	for i := 0; i < p.Shows; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		adj := adjectives[i%len(adjectives)]
		noun := nouns[(i/len(adjectives))%len(nouns)]
		title := fmt.Sprintf("%s %s %03d", adj, noun, i+1)
		yr := 2005 + (i % 21)
		item := domain.CatalogueItem{
			Provider:         "tmdb",
			Kind:             domain.MediaKindTV,
			ExternalID:       fmt.Sprintf("%d", 800000+i),
			Title:            title,
			DisplayName:      title,
			ReleaseYear:      &yr,
			OriginCountry:    "US",
			OriginalLanguage: "en",
			Enabled:          true,
			MetadataSource:   "synthetic_bench",
		}
		if err := st.UpsertCatalogueItem(ctx, &item); err != nil {
			return err
		}
		works = append(works, item)

		// Split episodes across seasons of 10 episodes each.
		epRecords := make([]domain.EpisodeRecord, 0, epsPerShow+6)
		seasons := (epsPerShow + 9) / 10
		epIdx := 0
		for s := 1; s <= seasons && epIdx < epsPerShow; s++ {
			countInSeason := 10
			if epIdx+countInSeason > epsPerShow {
				countInSeason = epsPerShow - epIdx
			}
			epRecords = append(epRecords, domain.EpisodeRecord{
				CatalogueItemID: item.ID,
				SeasonNumber:    s,
				IsSeasonRecord:  true,
				Title:           fmt.Sprintf("Season %d", s),
				EpisodeCount:    countInSeason,
				IsComplete:      true,
				Ordering:        "aired",
			})
			for e := 1; e <= countInSeason; e++ {
				epIdx++
				airDate := time.Date(yr+s-1, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, (e-1)*7).Format("2006-01-02")
				epRecords = append(epRecords, domain.EpisodeRecord{
					CatalogueItemID: item.ID,
					SeasonNumber:    s,
					EpisodeNumber:   e,
					IsSeasonRecord:  false,
					Title:           fmt.Sprintf("Chapter %d-%d of %s", s, e, title),
					AirDate:         airDate,
					Ordering:        "aired",
				})
			}
		}
		if err := st.UpsertEpisodesBatch(ctx, epRecords); err != nil {
			return err
		}
	}

	// Stream synthetic candidate resources in batches of 1,000 so RAM stays tiny even during generation!
	const batchSize = 1000
	base62 := "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_-"
	buf := make([]domain.DiscoveredResource, 0, batchSize)

	for i := 0; i < p.Candidates; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		w := works[i%len(works)]
		creator := creators[rng.IntN(len(creators))]
		tag := catTags[rng.IntN(len(catTags))]
		season := 1 + rng.IntN(5)
		ep := 1 + rng.IntN(10)

		var vid [11]byte
		v := uint64(i) + 1000000
		for k := 10; k >= 0; k-- {
			vid[k] = base62[v%64]
			v /= 64
		}
		vidStr := string(vid[:])

		var title string
		if i%12 == 0 {
			// ~8% deliberate negative/unmatched distractor cases
			title = fmt.Sprintf("Fallout 4 Gameplay Part %d Reaction Video", i)
		} else {
			title = fmt.Sprintf("%s S%02dE%02d %s Explained", w.Title, season, ep, tag)
		}

		yr := 2024
		if w.ReleaseYear != nil {
			yr = *w.ReleaseYear
		}
		pubDate := time.Date(yr+season-1, 6, 1, 12, 0, 0, 0, time.UTC).Format(time.RFC3339)

		buf = append(buf, domain.DiscoveredResource{
			Provider:         "youtube",
			ProviderItemID:   vidStr,
			CanonicalURL:     "https://www.youtube.com/watch?v=" + vidStr,
			SourceKind:       "feed",
			SourceRef:        fmt.Sprintf("bench-feed:%d", i),
			PermissionBasis:  "synthetic scalability benchmark fixture",
			ChannelTitle:     creator,
			ChannelVerified:  true,
			Title:            title,
			Language:         "en",
			PublishedAt:      pubDate,
			ProcessingStatus: "new",
		})
		if len(buf) == batchSize {
			if err := st.UpsertDiscoveredResourcesBatch(ctx, buf); err != nil {
				return err
			}
			buf = buf[:0]
		}
	}
	if len(buf) > 0 {
		if err := st.UpsertDiscoveredResourcesBatch(ctx, buf); err != nil {
			return err
		}
	}
	return nil
}
