package match

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/domain"
)

func pilotCatalogueWorks() []CatalogueWorkData {
	return []CatalogueWorkData{
		{
			Item: domain.CatalogueItem{
				ID:               1,
				Provider:         "tmdb",
				Kind:             domain.MediaKindTV,
				ExternalID:       "95396",
				Title:            "Severance",
				DisplayName:      "Severance",
				ReleaseYear:      domain.IntPtr(2022),
				OriginCountry:    "US",
				OriginalLanguage: "en",
				Aliases:          []string{"Severance Apple TV"},
				ExcludeTerms:     []string{"Severance 2006", "Danny Dyer"},
				Enabled:          true,
			},
			Episodes: []domain.EpisodeRecord{
				{CatalogueItemID: 1, SeasonNumber: 1, IsSeasonRecord: true, EpisodeCount: 9, IsComplete: true},
				{CatalogueItemID: 1, SeasonNumber: 1, EpisodeNumber: 1, Title: "Good News About Hell", AirDate: "2022-02-18", Ordering: "aired"},
				{CatalogueItemID: 1, SeasonNumber: 1, EpisodeNumber: 4, Title: "The You You Are", AirDate: "2022-03-04", Ordering: "aired"},
				{CatalogueItemID: 1, SeasonNumber: 1, EpisodeNumber: 9, Title: "The We We Are", AirDate: "2022-04-08", Ordering: "aired"},
				{CatalogueItemID: 1, SeasonNumber: 2, IsSeasonRecord: true, EpisodeCount: 10, IsComplete: true},
				{CatalogueItemID: 1, SeasonNumber: 2, EpisodeNumber: 1, Title: "Hello, Ms. Cobel", AirDate: "2025-01-17", Ordering: "aired"},
				{CatalogueItemID: 1, SeasonNumber: 2, EpisodeNumber: 4, Title: "Woe's Hollow", AirDate: "2025-02-07", Ordering: "aired"},
				{CatalogueItemID: 1, SeasonNumber: 2, EpisodeNumber: 10, Title: "Cold Harbor", AirDate: "2025-03-21", Ordering: "aired"},
				{CatalogueItemID: 1, SeasonNumber: 0, EpisodeNumber: 1, IsSpecial: true, Title: "Macrodata Uprising Special", AirDate: "2025-01-10", Ordering: "aired"},
			},
		},
		{
			Item: domain.CatalogueItem{
				ID:               2,
				Provider:         "tmdb",
				Kind:             domain.MediaKindTV,
				ExternalID:       "1396",
				Title:            "Breaking Bad",
				DisplayName:      "Breaking Bad",
				ReleaseYear:      domain.IntPtr(2008),
				OriginCountry:    "US",
				OriginalLanguage: "en",
				Aliases:          []string{"BrBa"},
				ExcludeTerms:     []string{"El Camino", "Metastasis"},
				Enabled:          true,
			},
			Episodes: []domain.EpisodeRecord{
				{CatalogueItemID: 2, SeasonNumber: 1, IsSeasonRecord: true, EpisodeCount: 7, IsComplete: true},
				{CatalogueItemID: 2, SeasonNumber: 1, EpisodeNumber: 1, Title: "Pilot", AirDate: "2008-01-20", Ordering: "aired"},
				{CatalogueItemID: 2, SeasonNumber: 1, EpisodeNumber: 4, Title: "Cancer Man", AirDate: "2008-02-17", Ordering: "aired"},
				{CatalogueItemID: 2, SeasonNumber: 3, EpisodeNumber: 10, Title: "Fly", AirDate: "2010-05-23", Ordering: "aired"},
				{CatalogueItemID: 2, SeasonNumber: 5, IsSeasonRecord: true, EpisodeCount: 16, IsComplete: true},
				{CatalogueItemID: 2, SeasonNumber: 5, EpisodeNumber: 4, Title: "Fifty-One", AirDate: "2012-08-05", Ordering: "aired"},
				{CatalogueItemID: 2, SeasonNumber: 5, EpisodeNumber: 14, Title: "Ozymandias", AirDate: "2013-09-15", Ordering: "aired"},
				{CatalogueItemID: 2, SeasonNumber: 5, EpisodeNumber: 16, Title: "Felina", AirDate: "2013-09-29", Ordering: "aired"},
			},
		},
		{
			Item: domain.CatalogueItem{
				ID:               3,
				Provider:         "tmdb",
				Kind:             domain.MediaKindTV,
				ExternalID:       "60059",
				Title:            "Better Call Saul",
				DisplayName:      "Better Call Saul",
				ReleaseYear:      domain.IntPtr(2015),
				OriginCountry:    "US",
				OriginalLanguage: "en",
				Aliases:          []string{"BCS"},
				Enabled:          true,
			},
			Episodes: []domain.EpisodeRecord{
				{CatalogueItemID: 3, SeasonNumber: 3, EpisodeNumber: 5, Title: "Chicanery", AirDate: "2017-05-08", Ordering: "aired"},
				{CatalogueItemID: 3, SeasonNumber: 5, EpisodeNumber: 8, Title: "Bagman", AirDate: "2020-04-06", Ordering: "aired"},
				{CatalogueItemID: 3, SeasonNumber: 6, IsSeasonRecord: true, EpisodeCount: 13, IsComplete: true},
				{CatalogueItemID: 3, SeasonNumber: 6, EpisodeNumber: 7, Title: "Plan and Execution", AirDate: "2022-05-23", Ordering: "aired"},
				{CatalogueItemID: 3, SeasonNumber: 6, EpisodeNumber: 13, Title: "Saul Gone", AirDate: "2022-08-15", Ordering: "aired"},
			},
		},
		{
			Item: domain.CatalogueItem{
				ID:               4,
				Provider:         "tmdb",
				Kind:             domain.MediaKindTV,
				ExternalID:       "1399",
				Title:            "Game of Thrones",
				DisplayName:      "Game of Thrones",
				ReleaseYear:      domain.IntPtr(2011),
				OriginCountry:    "US",
				OriginalLanguage: "en",
				Aliases:          []string{"GoT", "A Game of Thrones"},
				ExcludeTerms:     []string{"A Knight of the Seven Kingdoms"},
				Enabled:          true,
			},
			Episodes: []domain.EpisodeRecord{
				{CatalogueItemID: 4, SeasonNumber: 1, EpisodeNumber: 1, Title: "Winter Is Coming", AirDate: "2011-04-17", Ordering: "aired"},
				{CatalogueItemID: 4, SeasonNumber: 3, EpisodeNumber: 9, Title: "The Rains of Castamere", AirDate: "2013-06-02", Ordering: "aired"},
				{CatalogueItemID: 4, SeasonNumber: 8, IsSeasonRecord: true, EpisodeCount: 6, IsComplete: true},
				{CatalogueItemID: 4, SeasonNumber: 8, EpisodeNumber: 6, Title: "The Iron Throne", AirDate: "2019-05-19", Ordering: "aired"},
			},
		},
		{
			Item: domain.CatalogueItem{
				ID:               5,
				Provider:         "tmdb",
				Kind:             domain.MediaKindTV,
				ExternalID:       "94997",
				Title:            "House of the Dragon",
				DisplayName:      "House of the Dragon",
				ReleaseYear:      domain.IntPtr(2022),
				OriginCountry:    "US",
				OriginalLanguage: "en",
				Aliases:          []string{"HOTD"},
				Enabled:          true,
			},
			Episodes: []domain.EpisodeRecord{
				{CatalogueItemID: 5, SeasonNumber: 1, IsSeasonRecord: true, EpisodeCount: 10, IsComplete: true},
				{CatalogueItemID: 5, SeasonNumber: 1, EpisodeNumber: 1, Title: "The Heirs of the Dragon", AirDate: "2022-08-21", Ordering: "aired"},
				{CatalogueItemID: 5, SeasonNumber: 1, EpisodeNumber: 8, Title: "The Lord of the Tides", AirDate: "2022-10-09", Ordering: "aired"},
				{CatalogueItemID: 5, SeasonNumber: 2, IsSeasonRecord: true, EpisodeCount: 8, IsComplete: true},
				{CatalogueItemID: 5, SeasonNumber: 2, EpisodeNumber: 4, Title: "The Red Dragon and the Gold", AirDate: "2024-07-07", Ordering: "aired"},
				{CatalogueItemID: 5, SeasonNumber: 2, EpisodeNumber: 8, Title: "The Queen Who Ever Was", AirDate: "2024-08-04", Ordering: "aired"},
			},
		},
		{
			Item: domain.CatalogueItem{
				ID:               6,
				Provider:         "tmdb",
				Kind:             domain.MediaKindTV,
				ExternalID:       "66732",
				Title:            "Stranger Things",
				DisplayName:      "Stranger Things",
				ReleaseYear:      domain.IntPtr(2016),
				OriginCountry:    "US",
				OriginalLanguage: "en",
				ExcludeTerms:     []string{"The First Shadow stage play"},
				Enabled:          true,
			},
			Episodes: []domain.EpisodeRecord{
				{CatalogueItemID: 6, SeasonNumber: 1, EpisodeNumber: 1, Title: "Chapter One: The Vanishing of Will Byers", AirDate: "2016-07-15", Ordering: "aired"},
				{CatalogueItemID: 6, SeasonNumber: 4, EpisodeNumber: 4, Title: "Chapter Four: Dear Billy", AirDate: "2022-05-27", Ordering: "aired"},
				{CatalogueItemID: 6, SeasonNumber: 4, EpisodeNumber: 9, Title: "Chapter Nine: The Piggyback", AirDate: "2022-07-01", Ordering: "aired"},
			},
		},
		{
			Item: domain.CatalogueItem{
				ID:               7,
				Provider:         "tmdb",
				Kind:             domain.MediaKindTV,
				ExternalID:       "100088",
				Title:            "The Last of Us",
				DisplayName:      "The Last of Us",
				ReleaseYear:      domain.IntPtr(2023),
				OriginCountry:    "US",
				OriginalLanguage: "en",
				Aliases:          []string{"TLOU", "The Last of Us HBO"},
				ExcludeTerms:     []string{"Part II Gameplay", "Full Gameplay", "Walkthrough", "Playthrough", "PS5", "Remastered"},
				Enabled:          true,
			},
			Episodes: []domain.EpisodeRecord{
				{CatalogueItemID: 7, SeasonNumber: 1, IsSeasonRecord: true, EpisodeCount: 9, IsComplete: true},
				{CatalogueItemID: 7, SeasonNumber: 1, EpisodeNumber: 1, Title: "When You're Lost in the Darkness", AirDate: "2023-01-15", Ordering: "aired"},
				{CatalogueItemID: 7, SeasonNumber: 1, EpisodeNumber: 3, Title: "Long, Long Time", AirDate: "2023-01-29", Ordering: "aired"},
				{CatalogueItemID: 7, SeasonNumber: 1, EpisodeNumber: 9, Title: "Look for the Light", AirDate: "2023-03-12", Ordering: "aired"},
			},
		},
		{
			Item: domain.CatalogueItem{
				ID:               8,
				Provider:         "tmdb",
				Kind:             domain.MediaKindTV,
				ExternalID:       "106379",
				Title:            "Fallout",
				DisplayName:      "Fallout",
				ReleaseYear:      domain.IntPtr(2024),
				OriginCountry:    "US",
				OriginalLanguage: "en",
				Aliases:          []string{"Fallout TV", "Fallout Prime", "Fallout Amazon"},
				ExcludeTerms:     []string{"Fallout 3", "Fallout 4", "Fallout New Vegas", "Fallout 76", "Mission Impossible Fallout", "Gameplay", "Mod Showcase"},
				Enabled:          true,
			},
			Episodes: []domain.EpisodeRecord{
				{CatalogueItemID: 8, SeasonNumber: 1, IsSeasonRecord: true, EpisodeCount: 8, IsComplete: true},
				{CatalogueItemID: 8, SeasonNumber: 1, EpisodeNumber: 1, Title: "The End", AirDate: "2024-04-10", Ordering: "aired"},
				{CatalogueItemID: 8, SeasonNumber: 1, EpisodeNumber: 4, Title: "The Ghouls", AirDate: "2024-04-10", Ordering: "aired"},
				{CatalogueItemID: 8, SeasonNumber: 1, EpisodeNumber: 8, Title: "The Beginning", AirDate: "2024-04-10", Ordering: "aired"},
			},
		},
		{
			Item: domain.CatalogueItem{
				ID:                    9,
				Provider:              "tmdb",
				Kind:                  domain.MediaKindTV,
				ExternalID:            "2316",
				Title:                 "The Office",
				DisplayName:           "The Office (US)",
				ReleaseYear:           domain.IntPtr(2005),
				OriginCountry:         "US",
				OriginalLanguage:      "en",
				RequireDisambiguation: true,
				Aliases:               []string{"The Office US", "The Office American", "Dunder Mifflin"},
				ExcludeTerms:          []string{"The Office UK", "The Office 2001", "Ricky Gervais", "David Brent", "The Office Australia"},
				Enabled:               true,
			},
			Episodes: []domain.EpisodeRecord{
				{CatalogueItemID: 9, SeasonNumber: 1, EpisodeNumber: 1, Title: "Pilot", AirDate: "2005-03-24", Ordering: "aired"},
				{CatalogueItemID: 9, SeasonNumber: 4, EpisodeNumber: 13, Title: "Dinner Party", AirDate: "2008-04-10", Ordering: "aired"},
				{CatalogueItemID: 9, SeasonNumber: 5, EpisodeNumber: 14, Title: "Stress Relief", AirDate: "2009-02-01", Ordering: "aired"},
				{CatalogueItemID: 9, SeasonNumber: 7, EpisodeNumber: 22, Title: "Goodbye, Michael", AirDate: "2011-04-28", Ordering: "aired"},
			},
		},
		{
			Item: domain.CatalogueItem{
				ID:                    10,
				Provider:              "tmdb",
				Kind:                  domain.MediaKindTV,
				ExternalID:            "70523",
				Title:                 "Dark",
				OriginalTitle:         "Dark",
				DisplayName:           "Dark (2017)",
				ReleaseYear:           domain.IntPtr(2017),
				OriginCountry:         "DE",
				OriginalLanguage:      "de",
				RequireDisambiguation: true,
				Aliases:               []string{"Dark Netflix", "Dark 2017"},
				ExcludeTerms:          []string{"Dark Matter", "The Dark Knight", "Dark Souls", "Dark Shadows", "Dark Winds", "His Dark Materials", "Dark Crystal"},
				Enabled:               true,
			},
			Episodes: []domain.EpisodeRecord{
				{CatalogueItemID: 10, SeasonNumber: 1, IsSeasonRecord: true, EpisodeCount: 10, IsComplete: true},
				{CatalogueItemID: 10, SeasonNumber: 1, EpisodeNumber: 1, Title: "Secrets", OriginalTitle: "Geheimnisse", AirDate: "2017-12-01", Ordering: "aired"},
				{CatalogueItemID: 10, SeasonNumber: 1, EpisodeNumber: 2, Title: "Lies", OriginalTitle: "Lügen", AirDate: "2017-12-01", Ordering: "aired"},
				{CatalogueItemID: 10, SeasonNumber: 1, EpisodeNumber: 3, Title: "Past and Present", OriginalTitle: "Gestern und Heute", AirDate: "2017-12-01", Ordering: "aired"},
				{CatalogueItemID: 10, SeasonNumber: 2, IsSeasonRecord: true, EpisodeCount: 8, IsComplete: true},
				{CatalogueItemID: 10, SeasonNumber: 2, EpisodeNumber: 1, Title: "Beginnings and Endings", OriginalTitle: "Anfänge und Enden", AirDate: "2019-06-21", Ordering: "aired"},
				{CatalogueItemID: 10, SeasonNumber: 2, EpisodeNumber: 4, Title: "The Travelers", OriginalTitle: "Die Reisenden", AirDate: "2019-06-21", Ordering: "aired"},
				{CatalogueItemID: 10, SeasonNumber: 2, EpisodeNumber: 8, Title: "Endings and Beginnings", OriginalTitle: "Enden und Anfänge", AirDate: "2019-06-21", Ordering: "aired"},
				{CatalogueItemID: 10, SeasonNumber: 3, IsSeasonRecord: true, EpisodeCount: 8, IsComplete: true},
				{CatalogueItemID: 10, SeasonNumber: 3, EpisodeNumber: 8, Title: "The Paradise", OriginalTitle: "Das Paradies", AirDate: "2020-06-27", Ordering: "aired"},
			},
		},
	}
}

func TestNormalizeStage1And2(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		collapse bool
		wantNorm string
	}{
		{
			name:     "smart quotes apostrophe collapsed",
			in:       "“Woe’s Hollow” — Explained",
			collapse: true,
			wantNorm: "woes hollow explained",
		},
		{
			name:     "smart quotes apostrophe split",
			in:       "Woe’s Hollow",
			collapse: false,
			wantNorm: "woe s hollow",
		},
		{
			name:     "german umlauts and eszett",
			in:       "Lügen, Anfänge & Weißer Teufel",
			collapse: true,
			wantNorm: "lugen anfange and weisser teufel",
		},
		{
			name:     "french accents and NFD combining acute",
			in:       "Ame\u0301lie & Café",
			collapse: true,
			wantNorm: "amelie and cafe",
		},
		{
			name:     "fullwidth NFKC and math bold",
			in:       "Ｓｅｖｅｒａｎｃｅ — 𝐒𝟎𝟐𝐄𝟎𝟒",
			collapse: true,
			wantNorm: "severance s02e04",
		},
		{
			name:     "ligatures and ampersand",
			in:       "Recap & Chill: The ﬁnale",
			collapse: true,
			wantNorm: "recap and chill the finale",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := NormalizeText(tc.in, tc.collapse)
			if got != tc.wantNorm {
				t.Fatalf("NormalizeText(%q, %v) = %q, want %q", tc.in, tc.collapse, got, tc.wantNorm)
			}
		})
	}
}

func TestEngine_MatchAllTenShowsAndTargets(t *testing.T) {
	engine := NewEngine(pilotCatalogueWorks())

	tests := []struct {
		name             string
		res              domain.DiscoveredResource
		wantMatched      bool
		wantID           int64
		wantScope        domain.TargetScope
		wantSeason       *int
		wantEpisode      *int
		wantExtraCount   int
		wantMinComposite float64
		wantMaxComposite float64
		wantAmbiguous    bool
		wantReasonSubstr string
	}{
		// Stage 4: All Season & Episode variations across 10 shows
		{
			name: "Severance S02E04 uppercase",
			res: domain.DiscoveredResource{
				Title:           "SEVERANCE S02E04 Breakdown & Ending Explained",
				ChannelTitle:    "Think Story",
				ChannelVerified: true,
				PublishedAt:     "2025-02-08T10:00:00Z",
			},
			wantMatched:      true,
			wantID:           1,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(2),
			wantEpisode:      domain.IntPtr(4),
			wantMinComposite: 0.95,
		},
		{
			name: "Severance S2E4 compact",
			res: domain.DiscoveredResource{
				Title:       "Severance S2E4 Recap",
				PublishedAt: "2025-02-08",
			},
			wantMatched:      true,
			wantID:           1,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(2),
			wantEpisode:      domain.IntPtr(4),
			wantMinComposite: 0.95,
		},
		{
			name: "Severance spaced lowercase s02 e04",
			res: domain.DiscoveredResource{
				Title:       "severance s02 e04 ending explained",
				PublishedAt: "2025-02-08",
			},
			wantMatched:      true,
			wantID:           1,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(2),
			wantEpisode:      domain.IntPtr(4),
			wantMinComposite: 0.95,
		},
		{
			name: "Severance 2x04 format",
			res: domain.DiscoveredResource{
				Title:       "Severance 2x04 Deep Dive",
				PublishedAt: "2025-02-08",
			},
			wantMatched:      true,
			wantID:           1,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(2),
			wantEpisode:      domain.IntPtr(4),
			wantMinComposite: 0.95,
		},
		{
			name: "Season 2 Episode 4 explicit",
			res: domain.DiscoveredResource{
				Title:       "Severance Season 2 Episode 4 Breakdown",
				PublishedAt: "2025-02-08",
			},
			wantMatched:      true,
			wantID:           1,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(2),
			wantEpisode:      domain.IntPtr(4),
			wantMinComposite: 0.95,
		},
		{
			name: "Season Two Episode Four English number words",
			res: domain.DiscoveredResource{
				Title:       "Severance Season Two Episode Four Explained",
				PublishedAt: "2025-02-08",
			},
			wantMatched:      true,
			wantID:           1,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(2),
			wantEpisode:      domain.IntPtr(4),
			wantMinComposite: 0.95,
		},
		{
			name: "Number words up to thirty (Season Seven Episode Twenty-Two)",
			res: domain.DiscoveredResource{
				Title:       "The Office US Season Seven Episode Twenty-Two Recap",
				PublishedAt: "2011-05-01",
			},
			wantMatched:      true,
			wantID:           9,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(7),
			wantEpisode:      domain.IntPtr(22),
			wantMinComposite: 0.95,
		},
		{
			name: "S02E04 minus 10 Things You Missed does not become multi-episode",
			res: domain.DiscoveredResource{
				Title:       "Severance S02E04 - 10 Things You Missed",
				PublishedAt: "2025-02-08",
			},
			wantMatched:      true,
			wantID:           1,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(2),
			wantEpisode:      domain.IntPtr(4),
			wantExtraCount:   0,
			wantMinComposite: 0.95,
		},
		{
			name: "Missing season resolved via air-date proximity within 30 days",
			res: domain.DiscoveredResource{
				Title:       "Severance Episode 4 Breakdown",
				PublishedAt: "2025-02-10T18:00:00Z", // 3 days after S02E04 (2025-02-07)
			},
			wantMatched:      true,
			wantID:           1,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(2),
			wantEpisode:      domain.IntPtr(4),
			wantMinComposite: 0.90,
		},
		{
			name: "Missing season single-season fallback has TargetConfidence < 0.90",
			res: domain.DiscoveredResource{
				Title:       "Fallout Ep 4 Breakdown",
				PublishedAt: "2024-08-01", // >30 days after S01E04 (2024-04-10), only 1 season exists
			},
			wantMatched:      true,
			wantID:           8,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(1),
			wantEpisode:      domain.IntPtr(4),
			wantMaxComposite: 0.9499,
		},
		{
			name: "Missing season ambiguous across multiple seasons without publish date",
			res: domain.DiscoveredResource{
				Title: "Breaking Bad Episode 4 Breakdown",
			},
			wantMatched:      false,
			wantAmbiguous:    true,
			wantReasonSubstr: "ambiguous",
		},
		{
			name: "Season 2 Finale resolves to max aired episode",
			res: domain.DiscoveredResource{
				Title:       "Severance Season 2 Finale Breakdown",
				PublishedAt: "2025-03-22",
			},
			wantMatched:      true,
			wantID:           1,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(2),
			wantEpisode:      domain.IntPtr(10),
			wantMinComposite: 0.94,
		},
		{
			name: "House of the Dragon Season 2 Finale via acronym HOTD",
			res: domain.DiscoveredResource{
				Title:           "HOTD Season 2 Finale Breakdown",
				ChannelTitle:    "Alt Shift X",
				ChannelVerified: true,
				PublishedAt:     "2024-08-05",
			},
			wantMatched:      true,
			wantID:           5,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(2),
			wantEpisode:      domain.IntPtr(8),
			wantMinComposite: 0.94,
		},
		{
			name: "Multi-season Season 1 and 2 Recap",
			res: domain.DiscoveredResource{
				Title:        "Dark Netflix Season 1 and 2 Recap",
				ChannelTitle: "Man of Recaps",
			},
			wantMatched:    true,
			wantID:         10,
			wantScope:      domain.TargetScopeSeries,
			wantExtraCount: 2,
		},
		{
			name: "Multi-season S01-S02",
			res: domain.DiscoveredResource{
				Title:        "Dark (2017) S01-S02 Full Recap",
				ChannelTitle: "Recap & Chill",
			},
			wantMatched:    true,
			wantID:         10,
			wantScope:      domain.TargetScopeSeries,
			wantExtraCount: 2,
		},
		{
			name: "Multi-season Seasons 1-3",
			res: domain.DiscoveredResource{
				Title: "Dark Netflix Seasons 1-3 Explained",
			},
			wantMatched:    true,
			wantID:         10,
			wantScope:      domain.TargetScopeSeries,
			wantExtraCount: 3,
		},
		{
			name: "Multi-episode Episodes 1-3",
			res: domain.DiscoveredResource{
				Title:       "Fallout Episodes 1-3 Recap",
				PublishedAt: "2024-04-12",
			},
			wantMatched:    true,
			wantID:         8,
			wantScope:      domain.TargetScopeEpisode,
			wantSeason:     domain.IntPtr(1),
			wantEpisode:    domain.IntPtr(1),
			wantExtraCount: 2,
		},
		{
			name: "Multi-episode S02E04-E05",
			res: domain.DiscoveredResource{
				Title:       "Severance S02E04-E05 Breakdown",
				PublishedAt: "2025-02-15",
			},
			wantMatched:    true,
			wantID:         1,
			wantScope:      domain.TargetScopeEpisode,
			wantSeason:     domain.IntPtr(2),
			wantEpisode:    domain.IntPtr(4),
			wantExtraCount: 1,
		},
		{
			name: "Special S00E01",
			res: domain.DiscoveredResource{
				Title: "Severance S00E01 Macrodata Uprising Breakdown",
			},
			wantMatched: true,
			wantID:      1,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(0),
			wantEpisode: domain.IntPtr(1),
		},
		{
			name: "Special keyword resolves to sole special",
			res: domain.DiscoveredResource{
				Title: "Severance Holiday Special Recap",
			},
			wantMatched: true,
			wantID:      1,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(0),
			wantEpisode: domain.IntPtr(1),
		},
		{
			name: "Special Look does NOT falsely assign Season 0",
			res: domain.DiscoveredResource{
				Title: "Severance Season 2 Special Look Teaser",
			},
			wantMatched: true,
			wantID:      1,
			wantScope:   domain.TargetScopeSeason,
			wantSeason:  domain.IntPtr(2),
		},
		// Stage 3 & Stage 5: Episode titles & acronyms across remaining shows
		{
			name: "Severance Woe's Hollow episode title match",
			res: domain.DiscoveredResource{
				Title:       "Severance Woe’s Hollow Explained",
				PublishedAt: "2025-02-08",
			},
			wantMatched:      true,
			wantID:           1,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(2),
			wantEpisode:      domain.IntPtr(4),
			wantMinComposite: 0.95,
		},
		{
			name: "Severance Woes Hollow without apostrophe",
			res: domain.DiscoveredResource{
				Title:       "Severance Woes Hollow Ending Explained",
				PublishedAt: "2025-02-08",
			},
			wantMatched: true,
			wantID:      1,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(2),
			wantEpisode: domain.IntPtr(4),
		},
		{
			name: "Severance Woe s Hollow split apostrophe",
			res: domain.DiscoveredResource{
				Title:       "Severance Woe s Hollow Breakdown",
				PublishedAt: "2025-02-08",
			},
			wantMatched: true,
			wantID:      1,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(2),
			wantEpisode: domain.IntPtr(4),
		},
		{
			name: "Severance Woe's Holow slight typo fuzzy episode title",
			res: domain.DiscoveredResource{
				Title:       "Severance Woe's Holow Breakdown",
				PublishedAt: "2025-02-08",
			},
			wantMatched: true,
			wantID:      1,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(2),
			wantEpisode: domain.IntPtr(4),
		},
		{
			name: "Dark Geheimnisse German original episode title",
			res: domain.DiscoveredResource{
				Title:       "Dark Geheimnisse",
				PublishedAt: "2017-12-05",
			},
			wantMatched:      true,
			wantID:           10,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(1),
			wantEpisode:      domain.IntPtr(1),
			wantMinComposite: 0.95,
		},
		{
			name: "Dark Secrets English episode title",
			res: domain.DiscoveredResource{
				Title:       "Dark Secrets Explained",
				PublishedAt: "2017-12-05",
			},
			wantMatched:      true,
			wantID:           10,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(1),
			wantEpisode:      domain.IntPtr(1),
			wantMinComposite: 0.95,
		},
		{
			name: "Dark All Secrets & Easter Eggs does NOT falsely lock onto S01E01",
			res: domain.DiscoveredResource{
				Title:        "Dark (2017) All Secrets & Easter Eggs Revealed",
				ChannelTitle: "Netflix",
			},
			wantMatched: true,
			wantID:      10,
			wantScope:   domain.TargetScopeSeries,
		},
		{
			name: "Dark Lugen diacritic folded original title",
			res: domain.DiscoveredResource{
				Title:       "Dark Lugen Breakdown",
				PublishedAt: "2017-12-05",
			},
			wantMatched: true,
			wantID:      10,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(1),
			wantEpisode: domain.IntPtr(2),
		},
		{
			name: "Breaking Bad BrBa Ozymandias",
			res: domain.DiscoveredResource{
				Title:       "BrBa Ozymandias Breakdown",
				PublishedAt: "2013-09-16",
			},
			wantMatched: true,
			wantID:      2,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(5),
			wantEpisode: domain.IntPtr(14),
		},
		{
			name: "Better Call Saul BCS Chicanery",
			res: domain.DiscoveredResource{
				Title:       "BCS Chicanery Ending Explained",
				PublishedAt: "2017-05-09",
			},
			wantMatched: true,
			wantID:      3,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(3),
			wantEpisode: domain.IntPtr(5),
		},
		{
			name: "Game of Thrones GoT S03E09",
			res: domain.DiscoveredResource{
				Title:        "GoT S03E09 The Rains of Castamere Breakdown",
				ChannelTitle: "HBO",
				PublishedAt:  "2013-06-03",
			},
			wantMatched:      true,
			wantID:           4,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(3),
			wantEpisode:      domain.IntPtr(9),
			wantMinComposite: 0.95,
		},
		{
			name: "Lowercase 'got' in Severance video does not collide with Game of Thrones",
			res: domain.DiscoveredResource{
				Title:       "Severance S02E04: Everything You Got Wrong",
				PublishedAt: "2025-02-08",
			},
			wantMatched: true,
			wantID:      1,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(2),
			wantEpisode: domain.IntPtr(4),
		},
		{
			name: "Stranger Things Dear Billy strips Chapter Four prefix",
			res: domain.DiscoveredResource{
				Title:        "Stranger Things Dear Billy Breakdown",
				ChannelTitle: "Netflix",
				PublishedAt:  "2022-05-28",
			},
			wantMatched:      true,
			wantID:           6,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(4),
			wantEpisode:      domain.IntPtr(4),
			wantMinComposite: 0.95,
		},
		{
			name: "The Last of Us TLOU Long Long Time",
			res: domain.DiscoveredResource{
				Title:        "TLOU Long, Long Time Breakdown",
				ChannelTitle: "Heavy Spoilers",
				PublishedAt:  "2023-01-30",
			},
			wantMatched:      true,
			wantID:           7,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(1),
			wantEpisode:      domain.IntPtr(3),
			wantMinComposite: 0.95,
		},
		{
			name: "The Last of Us Season 2 (Part II) with TV cues passes",
			res: domain.DiscoveredResource{
				Title:        "The Last of Us Season 2 (Part II) Episode 1 Breakdown",
				ChannelTitle: "HBO",
			},
			wantMatched: true,
			wantID:      7,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(2),
			wantEpisode: domain.IntPtr(1),
		},
		{
			name: "Fallout Prime Official Channel",
			res: domain.DiscoveredResource{
				Title:           "Fallout Season 1 Recap",
				ChannelTitle:    "Prime Video",
				ChannelVerified: true,
			},
			wantMatched:      true,
			wantID:           8,
			wantScope:        domain.TargetScopeSeason,
			wantSeason:       domain.IntPtr(1),
			wantMinComposite: 0.95,
		},
		{
			name: "The Office US Dunder Mifflin Stress Relief",
			res: domain.DiscoveredResource{
				Title:       "The Office (2005) Dunder Mifflin S05E14 Stress Relief Breakdown",
				PublishedAt: "2009-02-02",
			},
			wantMatched:      true,
			wantID:           9,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(5),
			wantEpisode:      domain.IntPtr(14),
			wantMinComposite: 0.95,
		},
		// Stage 6: Bounded fuzzy title matching
		{
			name: "Bounded fuzzy single-word title typo Severence",
			res: domain.DiscoveredResource{
				Title:       "Severence S02E04 Breakdown",
				PublishedAt: "2025-02-08",
			},
			wantMatched: true,
			wantID:      1,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(2),
			wantEpisode: domain.IntPtr(4),
		},
		{
			name: "Bounded fuzzy multi-word title typo Strager Things",
			res: domain.DiscoveredResource{
				Title: "Strager Things Season 4 Recap",
			},
			wantMatched: true,
			wantID:      6,
			wantScope:   domain.TargetScopeSeason,
			wantSeason:  domain.IntPtr(4),
		},
		{
			name: "Never fuzzy-match short RequireDisambiguation word Mark -> Dark",
			res: domain.DiscoveredResource{
				Title: "Mark Season 1 Breakdown",
			},
			wantMatched: false,
		},
		// Stage 7: Release year & RequireDisambiguation
		{
			name: "Dark bare title without signals rejected",
			res: domain.DiscoveredResource{
				Title: "Dark",
			},
			wantMatched:   false,
			wantAmbiguous: true,
		},
		{
			name: "Dark Ending Explained without show cue has confidence < 0.95",
			res: domain.DiscoveredResource{
				Title: "Dark Ending Explained",
			},
			wantMatched:      true,
			wantID:           10,
			wantScope:        domain.TargetScopeSeries,
			wantMaxComposite: 0.9499,
		},
		{
			name: "Dark with Winden & Netflix cues reaches high confidence",
			res: domain.DiscoveredResource{
				Title:           "Dark Netflix Winden Family Tree Explained",
				ChannelTitle:    "Netflix",
				ChannelVerified: true,
			},
			wantMatched:      true,
			wantID:           10,
			wantScope:        domain.TargetScopeSeries,
			wantMinComposite: 0.90,
		},
		{
			name: "Dark Season 3 (2020) allowed as aired season year",
			res: domain.DiscoveredResource{
				Title:       "Dark Season 3 (2020) Ending Explained",
				PublishedAt: "2020-06-28",
			},
			wantMatched: true,
			wantID:      10,
			wantScope:   domain.TargetScopeSeason,
			wantSeason:  domain.IntPtr(3),
		},
		{
			name: "Dark 1986 Timeline not rejected as earlier release year",
			res: domain.DiscoveredResource{
				Title: "Dark (2017) 1986 Timeline Explained",
			},
			wantMatched: true,
			wantID:      10,
			wantScope:   domain.TargetScopeSeries,
		},
		{
			name: "The Office (2001) rejected as explicit wrong year",
			res: domain.DiscoveredResource{
				Title: "The Office (2001) Season 1 Recap",
			},
			wantMatched:      false,
			wantReasonSubstr: "2001",
		},
		{
			name: "Severance (2006) rejected as explicit wrong year / exclude",
			res: domain.DiscoveredResource{
				Title: "Severance (2006) Ending Explained",
			},
			wantMatched: false,
		},
		{
			name: "Severance S02E04: Dark Secrets of Lumon does not collide with Dark",
			res: domain.DiscoveredResource{
				Title:       "Severance S02E04: Dark Secrets of Lumon",
				PublishedAt: "2025-02-08",
			},
			wantMatched: true,
			wantID:      1,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(2),
			wantEpisode: domain.IntPtr(4),
		},
		// Stage 8: Air-date validation
		{
			name: "Pre-air breakdown >14 days before air date rejected",
			res: domain.DiscoveredResource{
				Title:       "Severance S02E04 Breakdown & Ending Explained",
				PublishedAt: "2025-01-01T00:00:00Z", // 37 days before 2025-02-07
			},
			wantMatched:      false,
			wantReasonSubstr: "pre-air mismatch",
		},
		{
			name: "Pre-air trailer/theory >14 days before air date allowed",
			res: domain.DiscoveredResource{
				Title:       "Severance S02E04 Teaser Trailer & Theory",
				PublishedAt: "2025-01-01T00:00:00Z",
			},
			wantMatched: true,
			wantID:      1,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(2),
			wantEpisode: domain.IntPtr(4),
		},
		{
			name: "Breakdown within 14-day screener window allowed",
			res: domain.DiscoveredResource{
				Title:       "Severance S02E04 Early Review & Breakdown",
				PublishedAt: "2025-02-04T00:00:00Z", // 3 days before 2025-02-07
			},
			wantMatched: true,
			wantID:      1,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(2),
			wantEpisode: domain.IntPtr(4),
		},
		// Stage 9: All Creator channels
		{
			name: "ScreenCrush Severance breakdown",
			res: domain.DiscoveredResource{
				Title:           "SEVERANCE Season 2 Episode 4 Easter Eggs & Breakdown",
				ChannelTitle:    "ScreenCrush",
				ChannelVerified: true,
				PublishedAt:     "2025-02-07",
			},
			wantMatched:      true,
			wantID:           1,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(2),
			wantEpisode:      domain.IntPtr(4),
			wantMinComposite: 0.95,
		},
		{
			name: "New Rockstars House of the Dragon",
			res: domain.DiscoveredResource{
				Title:           "HOUSE OF THE DRAGON Season 2 Episode 4 Breakdown!",
				ChannelTitle:    "New Rockstars",
				ChannelVerified: true,
				PublishedAt:     "2024-07-08",
			},
			wantMatched:      true,
			wantID:           5,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(2),
			wantEpisode:      domain.IntPtr(4),
			wantMinComposite: 0.95,
		},
		{
			name: "Apple TV official channel on Severance",
			res: domain.DiscoveredResource{
				Title:           "Severance — Inside Season 2 Episode 4 | Apple TV+",
				ChannelTitle:    "Apple TV",
				ChannelVerified: true,
				PublishedAt:     "2025-02-07",
			},
			wantMatched:      true,
			wantID:           1,
			wantScope:        domain.TargetScopeEpisode,
			wantSeason:       domain.IntPtr(2),
			wantEpisode:      domain.IntPtr(4),
			wantMinComposite: 0.95,
		},
		// Stage 10: Negative matching & cross-franchise collisions
		{
			name: "ExcludeTerm Danny Dyer rejects Severance",
			res: domain.DiscoveredResource{
				Title: "Severance Movie Review starring Danny Dyer",
			},
			wantMatched:      false,
			wantReasonSubstr: "excluded",
		},
		{
			name: "ExcludeTerm El Camino rejects Breaking Bad",
			res: domain.DiscoveredResource{
				Title: "El Camino: Breaking Bad Ending Explained",
			},
			wantMatched: false,
		},
		{
			name: "ExcludeTerm The First Shadow stage play",
			res: domain.DiscoveredResource{
				Title: "Stranger Things: The First Shadow Stage Play Review",
			},
			wantMatched: false,
		},
		{
			name: "Video game Fallout 4 gameplay rejected",
			res: domain.DiscoveredResource{
				Title: "Fallout 4 Full Gameplay Walkthrough PS5",
			},
			wantMatched: false,
		},
		{
			name: "Video game Fallout New Vegas mod showcase rejected",
			res: domain.DiscoveredResource{
				Title: "Fallout New Vegas Mod Showcase PC",
			},
			wantMatched: false,
		},
		{
			name: "Video game Fallout 3 & 76 rejected",
			res: domain.DiscoveredResource{
				Title: "Fallout 76 vs Fallout 3 Xbox Gameplay",
			},
			wantMatched: false,
		},
		{
			name: "Video game TLOU Part II Gameplay rejected",
			res: domain.DiscoveredResource{
				Title: "The Last of Us Part II Gameplay Walkthrough",
			},
			wantMatched: false,
		},
		{
			name: "Video game TLOU Part II without TV cues rejected",
			res: domain.DiscoveredResource{
				Title: "The Last of Us Part II Ending Explained",
			},
			wantMatched: false,
		},
		{
			name: "Collision Dark Matter rejected",
			res: domain.DiscoveredResource{
				Title: "Dark Matter Season 1 Episode 1 Breakdown",
			},
			wantMatched: false,
		},
		{
			name: "Collision The Dark Knight rejected",
			res: domain.DiscoveredResource{
				Title: "The Dark Knight Ending Explained",
			},
			wantMatched: false,
		},
		{
			name: "Collision Dark Souls rejected",
			res: domain.DiscoveredResource{
				Title: "Dark Souls Lore Explained",
			},
			wantMatched: false,
		},
		{
			name: "Collision Dark Shadows rejected",
			res: domain.DiscoveredResource{
				Title: "Dark Shadows (2012) Breakdown",
			},
			wantMatched: false,
		},
		{
			name: "Collision Mission Impossible Fallout rejected",
			res: domain.DiscoveredResource{
				Title: "Mission: Impossible - Fallout Ending Explained",
			},
			wantMatched: false,
		},
		{
			name: "Collision The Office UK Ricky Gervais rejected",
			res: domain.DiscoveredResource{
				Title: "The Office UK Best David Brent Moments | Ricky Gervais",
			},
			wantMatched: false,
		},
		{
			name: "Collision The Office Australia rejected",
			res: domain.DiscoveredResource{
				Title: "The Office Australia Season 1 Review",
			},
			wantMatched: false,
		},
		{
			name: "Collision Severance Package rejected",
			res: domain.DiscoveredResource{
				Title: "How to Negotiate Your Severance Package",
			},
			wantMatched: false,
		},
		{
			name: "Reaction video rejected with specific reason",
			res: domain.DiscoveredResource{
				Title: "First Time Watching Dark S01E01 | Blind Reaction",
			},
			wantMatched:      false,
			wantReasonSubstr: "reaction/watch-along content",
		},
		{
			name: "Reacts to video rejected",
			res: domain.DiscoveredResource{
				Title: "Couple Reacts to Breaking Bad Ozymandias",
			},
			wantMatched:      false,
			wantReasonSubstr: "reaction/watch-along content",
		},
		{
			name: "Watch along video rejected",
			res: domain.DiscoveredResource{
				Title: "Severance S02E04 Watch Along",
			},
			wantMatched:      false,
			wantReasonSubstr: "reaction/watch-along content",
		},
		{
			name: "Multi-show roundup Top 10 Best TV Shows rejected as ambiguous",
			res: domain.DiscoveredResource{
				Title: "Top 10 Best TV Shows of All Time Ranked (Breaking Bad, Severance, Dark)",
			},
			wantMatched:   false,
			wantAmbiguous: true,
		},
		{
			name: "Multi-show roundup Every HBO Show Ranked rejected",
			res: domain.DiscoveredResource{
				Title: "Every HBO Show Ranked from Worst to Best",
			},
			wantMatched:   false,
			wantAmbiguous: true,
		},
		{
			name: "Single-show Top 10 Easter Eggs is NOT rejected as roundup",
			res: domain.DiscoveredResource{
				Title:       "Severance S02E04 Top 10 Easter Eggs You Missed",
				PublishedAt: "2025-02-08",
			},
			wantMatched: true,
			wantID:      1,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(2),
			wantEpisode: domain.IntPtr(4),
		},
		{
			name: "Cross-franchise Breaking Bad vs Better Call Saul is ambiguous",
			res: domain.DiscoveredResource{
				Title: "Breaking Bad vs Better Call Saul: Which Is Better?",
			},
			wantMatched:   false,
			wantAmbiguous: true,
		},
		{
			name: "Cross-franchise Breaking Bad and Better Call Saul Timeline is ambiguous",
			res: domain.DiscoveredResource{
				Title: "Breaking Bad and Better Call Saul Timeline Explained",
			},
			wantMatched:   false,
			wantAmbiguous: true,
		},
		{
			name: "Cross-franchise Game of Thrones vs House of the Dragon is ambiguous",
			res: domain.DiscoveredResource{
				Title: "Game of Thrones vs House of the Dragon",
			},
			wantMatched:   false,
			wantAmbiguous: true,
		},
		{
			name: "Cross-franchise Better Call Saul S06E13 with Breaking Bad Connections picks BCS",
			res: domain.DiscoveredResource{
				Title:       "Better Call Saul S06E13 Ending Explained (Breaking Bad Connections)",
				PublishedAt: "2022-08-16",
			},
			wantMatched: true,
			wantID:      3,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(6),
			wantEpisode: domain.IntPtr(13),
		},
		{
			name: "Cross-franchise House of the Dragon S02E08 with GoT Easter Eggs picks HOTD",
			res: domain.DiscoveredResource{
				Title:       "House of the Dragon S02E08 Breakdown | Game of Thrones Easter Eggs",
				PublishedAt: "2024-08-05",
			},
			wantMatched: true,
			wantID:      5,
			wantScope:   domain.TargetScopeEpisode,
			wantSeason:  domain.IntPtr(2),
			wantEpisode: domain.IntPtr(8),
		},
		{
			name: "Unrelated video fails cleanly",
			res: domain.DiscoveredResource{
				Title: "Best Sourdough Bread Recipe for Beginners",
			},
			wantMatched: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := engine.Match(tc.res)
			if got.Matched != tc.wantMatched {
				t.Fatalf("Matched = %v, want %v (reason=%q, amb=%v, id=%d, evidence=%+v)",
					got.Matched, tc.wantMatched, got.NegativeReason, got.Ambiguous, got.CatalogueItemID, got.Evidence)
			}
			if !tc.wantMatched {
				if tc.wantAmbiguous && !got.Ambiguous {
					t.Fatalf("Ambiguous = false, want true (reason=%q)", got.NegativeReason)
				}
				if tc.wantReasonSubstr != "" && !strings.Contains(strings.ToLower(got.NegativeReason), strings.ToLower(tc.wantReasonSubstr)) {
					t.Fatalf("NegativeReason = %q, want substring %q", got.NegativeReason, tc.wantReasonSubstr)
				}
				return
			}
			if got.CatalogueItemID != tc.wantID {
				t.Fatalf("CatalogueItemID = %d, want %d (evidence=%+v)", got.CatalogueItemID, tc.wantID, got.Evidence)
			}
			if got.PrimaryTarget.Scope != tc.wantScope {
				t.Fatalf("PrimaryTarget.Scope = %q, want %q", got.PrimaryTarget.Scope, tc.wantScope)
			}
			if !intPtrEqual(got.PrimaryTarget.Season, tc.wantSeason) {
				t.Fatalf("PrimaryTarget.Season = %v, want %v", ptrVal(got.PrimaryTarget.Season), ptrVal(tc.wantSeason))
			}
			if !intPtrEqual(got.PrimaryTarget.Episode, tc.wantEpisode) {
				t.Fatalf("PrimaryTarget.Episode = %v, want %v", ptrVal(got.PrimaryTarget.Episode), ptrVal(tc.wantEpisode))
			}
			if got.PrimaryTarget.Ordering != "aired" {
				t.Fatalf("PrimaryTarget.Ordering = %q, want %q", got.PrimaryTarget.Ordering, "aired")
			}
			if tc.wantExtraCount > 0 && len(got.ExtraTargets) != tc.wantExtraCount {
				t.Fatalf("len(ExtraTargets) = %d, want %d (%+v)", len(got.ExtraTargets), tc.wantExtraCount, got.ExtraTargets)
			}
			if tc.wantMinComposite > 0 && got.CompositeConfidence < tc.wantMinComposite {
				t.Fatalf("CompositeConfidence = %.4f < %.4f (media=%.4f, target=%.4f, ev=%+v)",
					got.CompositeConfidence, tc.wantMinComposite, got.MediaConfidence, got.TargetConfidence, got.Evidence)
			}
			if tc.wantMaxComposite > 0 && got.CompositeConfidence > tc.wantMaxComposite {
				t.Fatalf("CompositeConfidence = %.4f > %.4f (media=%.4f, target=%.4f)",
					got.CompositeConfidence, tc.wantMaxComposite, got.MediaConfidence, got.TargetConfidence)
			}
			if len(got.Evidence) == 0 {
				t.Fatalf("expected non-empty Evidence")
			}
		})
	}
}

func TestEngine_MovieAndSeasonSummaryFinaleAndAmbiguityMargin(t *testing.T) {
	works := append(pilotCatalogueWorks(),
		CatalogueWorkData{
			Item: domain.CatalogueItem{
				ID:          11,
				Provider:    "tmdb",
				Kind:        domain.MediaKindMovie,
				ExternalID:  "559969",
				Title:       "El Camino: A Breaking Bad Movie",
				DisplayName: "El Camino",
				ReleaseYear: domain.IntPtr(2019),
				Aliases:     []string{"El Camino"},
				Enabled:     true,
			},
		},
		CatalogueWorkData{
			Item: domain.CatalogueItem{
				ID:          12,
				Provider:    "tmdb",
				Kind:        domain.MediaKindTV,
				ExternalID:  "888001",
				Title:       "The Signal",
				ReleaseYear: domain.IntPtr(2024),
				Enabled:     true,
			},
		},
		CatalogueWorkData{
			Item: domain.CatalogueItem{
				ID:          13,
				Provider:    "tmdb",
				Kind:        domain.MediaKindTV,
				ExternalID:  "888002",
				Title:       "The Signal",
				ReleaseYear: domain.IntPtr(2023),
				Enabled:     true,
			},
		},
		CatalogueWorkData{
			Item: domain.CatalogueItem{
				ID:          14,
				Provider:    "tmdb",
				Kind:        domain.MediaKindTV,
				ExternalID:  "999001",
				Title:       "Silo",
				ReleaseYear: domain.IntPtr(2023),
				Enabled:     true,
			},
			Episodes: []domain.EpisodeRecord{
				// Season summary only (IsComplete=true, EpisodeCount=10) without per-episode rows.
				{CatalogueItemID: 14, SeasonNumber: 2, IsSeasonRecord: true, EpisodeCount: 10, IsComplete: true},
			},
		},
	)
	engine := NewEngine(works)

	t.Run("movie target with Breaking Bad exclude interaction", func(t *testing.T) {
		res := engine.Match(domain.DiscoveredResource{
			Title: "El Camino: A Breaking Bad Movie Ending Explained",
		})
		if !res.Matched || res.CatalogueItemID != 11 {
			t.Fatalf("got matched=%v id=%d reason=%q, want movie id 11", res.Matched, res.CatalogueItemID, res.NegativeReason)
		}
		if res.WorkKind != domain.MediaKindMovie || res.PrimaryTarget.Scope != domain.TargetScopeMovie {
			t.Fatalf("got kind=%q scope=%q, want movie/movie", res.WorkKind, res.PrimaryTarget.Scope)
		}
	})

	t.Run("season summary IsComplete resolves Season 2 Finale to episode 10", func(t *testing.T) {
		res := engine.Match(domain.DiscoveredResource{
			Title: "Silo Season 2 Finale Breakdown",
		})
		if !res.Matched || res.CatalogueItemID != 14 {
			t.Fatalf("got matched=%v id=%d reason=%q", res.Matched, res.CatalogueItemID, res.NegativeReason)
		}
		if res.PrimaryTarget.Scope != domain.TargetScopeEpisode ||
			!intPtrEqual(res.PrimaryTarget.Season, domain.IntPtr(2)) ||
			!intPtrEqual(res.PrimaryTarget.Episode, domain.IntPtr(10)) {
			t.Fatalf("got target %+v, want S02E10", res.PrimaryTarget)
		}
	})

	t.Run("tight ambiguity margin rejects duplicate title without year", func(t *testing.T) {
		res := engine.Match(domain.DiscoveredResource{
			Title: "The Signal Season 1 Episode 1 Breakdown",
		})
		if res.Matched || !res.Ambiguous {
			t.Fatalf("got matched=%v ambiguous=%v reason=%q, want Matched=false Ambiguous=true",
				res.Matched, res.Ambiguous, res.NegativeReason)
		}
	})

	t.Run("release year disambiguates duplicate title cleanly", func(t *testing.T) {
		res := engine.Match(domain.DiscoveredResource{
			Title: "The Signal (2024) Season 1 Episode 1 Breakdown",
		})
		if !res.Matched || res.CatalogueItemID != 12 {
			t.Fatalf("got matched=%v id=%d reason=%q, want id 12", res.Matched, res.CatalogueItemID, res.NegativeReason)
		}
	})

	t.Run("Apple TV official channel penalizes Dark", func(t *testing.T) {
		res := engine.Match(domain.DiscoveredResource{
			Title:           "Dark Ending Explained",
			ChannelTitle:    "Apple TV",
			ChannelVerified: true,
		})
		// Confidence is reduced well below high threshold or rejected due to Apple TV conflict.
		if res.Matched && res.CompositeConfidence >= 0.85 {
			t.Fatalf("expected reduced or rejected match when Apple TV hosts Dark video, got %.2f", res.CompositeConfidence)
		}
	})
}

func TestEngine_AdditionalEdgeCases(t *testing.T) {
	pilotEngine := NewEngine(pilotCatalogueWorks())

	t.Run("OriginalTitle indexed for non-English show", func(t *testing.T) {
		eng := NewEngine([]CatalogueWorkData{
			{
				Item: domain.CatalogueItem{
					ID:            99,
					Kind:          domain.MediaKindTV,
					Title:         "Money Heist",
					OriginalTitle: "La Casa de Papel",
					ReleaseYear:   domain.IntPtr(2017),
				},
			},
		})
		res := eng.Match(domain.DiscoveredResource{Title: "La Casa de Papel Season 1 Recap"})
		if !res.Matched || res.CatalogueItemID != 99 || res.PrimaryTarget.Scope != domain.TargetScopeSeason || *res.PrimaryTarget.Season != 1 {
			t.Fatalf("unexpected match for OriginalTitle: %+v", res)
		}
	})

	t.Run("auto-derived acronym without explicit alias", func(t *testing.T) {
		eng := NewEngine([]CatalogueWorkData{
			{
				Item: domain.CatalogueItem{
					ID:          55,
					Kind:        domain.MediaKindTV,
					Title:       "House of the Dragon",
					ReleaseYear: domain.IntPtr(2022),
				},
			},
		})
		res := eng.Match(domain.DiscoveredResource{Title: "HOTD Season 2 Episode 1 Breakdown"})
		if !res.Matched || res.CatalogueItemID != 55 {
			t.Fatalf("expected auto-derived HOTD acronym match, got %+v", res)
		}
	})

	t.Run("number words up to thirty", func(t *testing.T) {
		eng := NewEngine([]CatalogueWorkData{
			{
				Item: domain.CatalogueItem{ID: 77, Kind: domain.MediaKindTV, Title: "Lost"},
				Episodes: []domain.EpisodeRecord{
					{CatalogueItemID: 77, SeasonNumber: 1, EpisodeNumber: 30, AirDate: "2005-05-01", Ordering: "aired"},
				},
			},
		})
		res := eng.Match(domain.DiscoveredResource{Title: "Lost Season One Episode Thirty Breakdown"})
		if !res.Matched || !intPtrEqual(res.PrimaryTarget.Season, domain.IntPtr(1)) || !intPtrEqual(res.PrimaryTarget.Episode, domain.IntPtr(30)) {
			t.Fatalf("expected S01E30, got %+v", res)
		}
	})

	t.Run("missing season air-date proximity switches cleanly between S1 and S2", func(t *testing.T) {
		r1 := pilotEngine.Match(domain.DiscoveredResource{
			Title:       "Severance Ep 4 Breakdown",
			PublishedAt: "2022-03-07T12:00:00Z", // 3 days after S01E04 (2022-03-04)
		})
		if !r1.Matched || !intPtrEqual(r1.PrimaryTarget.Season, domain.IntPtr(1)) || !intPtrEqual(r1.PrimaryTarget.Episode, domain.IntPtr(4)) {
			t.Fatalf("expected S01E04 for 2022-03-07, got %+v", r1)
		}
		r2 := pilotEngine.Match(domain.DiscoveredResource{
			Title:       "Severance Ep 4 Breakdown",
			PublishedAt: "2025-02-10T12:00:00Z", // 3 days after S02E04 (2025-02-07)
		})
		if !r2.Matched || !intPtrEqual(r2.PrimaryTarget.Season, domain.IntPtr(2)) || !intPtrEqual(r2.PrimaryTarget.Episode, domain.IntPtr(4)) {
			t.Fatalf("expected S02E04 for 2025-02-10, got %+v", r2)
		}
	})

	t.Run("missing season without 30d air-date proximity sets TargetConfidence < 0.90", func(t *testing.T) {
		res := pilotEngine.Match(domain.DiscoveredResource{
			Title:       "Fallout Ep 4 Breakdown",
			PublishedAt: "2024-08-01",
		})
		if !res.Matched || res.TargetConfidence >= 0.90 {
			t.Fatalf("expected Matched=true with TargetConfidence < 0.90, got matched=%v targetConf=%.4f", res.Matched, res.TargetConfidence)
		}
		foundInferred := false
		for _, s := range res.Evidence {
			if strings.Contains(strings.ToLower(s.Text), "inferred") {
				foundInferred = true
			}
		}
		if !foundInferred {
			t.Fatalf("expected inferred season evidence, got %+v", res.Evidence)
		}
	})

	t.Run("extra targets contents for multi-season and multi-episode", func(t *testing.T) {
		ms := pilotEngine.Match(domain.DiscoveredResource{Title: "Dark Netflix Seasons 1-2 Recap"})
		if !ms.Matched || ms.PrimaryTarget.Scope != domain.TargetScopeSeries || len(ms.ExtraTargets) != 2 {
			t.Fatalf("unexpected multi-season result: %+v", ms)
		}
		if *ms.ExtraTargets[0].Season != 1 || *ms.ExtraTargets[1].Season != 2 {
			t.Fatalf("unexpected extra seasons: %+v", ms.ExtraTargets)
		}

		me := pilotEngine.Match(domain.DiscoveredResource{
			Title:       "Fallout Episodes 1-3 Recap",
			PublishedAt: "2024-04-12",
		})
		if !me.Matched || !intPtrEqual(me.PrimaryTarget.Episode, domain.IntPtr(1)) || len(me.ExtraTargets) != 2 {
			t.Fatalf("unexpected multi-episode result: %+v", me)
		}
		if *me.ExtraTargets[0].Episode != 2 || *me.ExtraTargets[1].Episode != 3 {
			t.Fatalf("unexpected extra episodes: %+v", me.ExtraTargets)
		}
	})

	t.Run("ampersand equivalence in episode title and creator channel", func(t *testing.T) {
		res := pilotEngine.Match(domain.DiscoveredResource{
			Title:           "Dark Past & Present Explained",
			ChannelTitle:    "Recap and Chill",
			ChannelVerified: true,
			PublishedAt:     "2017-12-05",
		})
		if !res.Matched || res.CatalogueItemID != 10 || !intPtrEqual(res.PrimaryTarget.Season, domain.IntPtr(1)) || !intPtrEqual(res.PrimaryTarget.Episode, domain.IntPtr(3)) {
			t.Fatalf("expected Dark S01E03, got %+v", res)
		}
	})

	t.Run("bare The Office rejected and uncued The Office Recap < 0.95", func(t *testing.T) {
		bare := pilotEngine.Match(domain.DiscoveredResource{Title: "The Office"})
		if bare.Matched || !bare.Ambiguous {
			t.Fatalf("expected bare The Office rejected as ambiguous, got %+v", bare)
		}
		uncued := pilotEngine.Match(domain.DiscoveredResource{Title: "The Office Recap"})
		if !uncued.Matched || uncued.CompositeConfidence >= 0.95 {
			t.Fatalf("expected uncued The Office Recap matched with CompositeConfidence < 0.95, got %+v", uncued)
		}
	})

	t.Run("Season 2 Finale notes finale in Evidence", func(t *testing.T) {
		res := pilotEngine.Match(domain.DiscoveredResource{
			Title:       "Severance Season 2 Finale Breakdown",
			PublishedAt: "2025-03-22",
		})
		hasFinaleSig := false
		for _, s := range res.Evidence {
			if strings.Contains(strings.ToLower(s.Text), "finale") {
				hasFinaleSig = true
			}
		}
		if !hasFinaleSig {
			t.Fatalf("expected finale signal in Evidence: %+v", res.Evidence)
		}
	})
}

func TestScale600WorksIndexOnly(t *testing.T) {
	works := pilotCatalogueWorks()
	for i := 100; i < 700; i++ {
		works = append(works, CatalogueWorkData{
			Item: domain.CatalogueItem{
				ID:          int64(i),
				Provider:    "tmdb",
				Kind:        domain.MediaKindTV,
				ExternalID:  fmt.Sprintf("%d", 500000+i),
				Title:       fmt.Sprintf("Synthetic Anthology Show %d", i),
				ReleaseYear: domain.IntPtr(2000 + (i % 25)),
				Aliases:     []string{fmt.Sprintf("SAS%d", i)},
				Enabled:     true,
			},
			Episodes: []domain.EpisodeRecord{
				{CatalogueItemID: int64(i), SeasonNumber: 1, EpisodeNumber: 1, Title: fmt.Sprintf("Opening %d", i), AirDate: "2024-01-01", Ordering: "aired"},
			},
		})
	}

	engine := NewEngine(works)

	// Verify inverted index retrieves only relevant candidate(s), not all 610 works.
	cands := engine.index.LookupCandidates(Tokenize("Severance S02E04 Explained"), TokenizeSplitApostrophe("Severance S02E04 Explained"), nil)
	if len(cands) != 1 {
		t.Fatalf("expected exactly 1 candidate from inverted index across 610 works, got %d (%v)", len(cands), cands)
	}

	start := time.Now()
	for i := 0; i < 1000; i++ {
		res := engine.Match(domain.DiscoveredResource{
			Title:       "Severance S02E04 Woe's Hollow Breakdown",
			PublishedAt: "2025-02-08",
		})
		if !res.Matched || res.CatalogueItemID != 1 {
			t.Fatalf("iteration %d failed: %+v", i, res)
		}
	}
	elapsed := time.Since(start)
	if elapsed > 2*time.Second {
		t.Fatalf("1000 matches across 610 works took %v, expected < 2s via inverted index", elapsed)
	}
}

func intPtrEqual(a, b *int) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func ptrVal(p *int) string {
	if p == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%d", *p)
}

func TestMatchingV2AmbiguityAndSyntaxRegressions(t *testing.T) {
	ambiguousTitles := []string{
		"From", "You", "Dark", "Lost", "See", "Evil",
		"House", "Friends", "The Office", "The Bear", "Silo", "Fallout",
	}
	for _, title := range ambiguousTitles {
		if !ClassifyTitleAmbiguity(title, nil, nil).RequireDisambiguation {
			t.Errorf("expected ClassifyTitleAmbiguity(%q).RequireDisambiguation == true", title)
		}
	}

	makeWork := func(id int64, extID, title string, year int, seasons ...int) CatalogueWorkData {
		eps := []domain.EpisodeRecord{}
		for _, s := range seasons {
			eps = append(eps, domain.EpisodeRecord{
				CatalogueItemID: id,
				SeasonNumber:    s,
				IsSeasonRecord:  true,
				EpisodeCount:    10,
				IsComplete:      true,
			})
			for e := 1; e <= 6; e++ {
				eps = append(eps, domain.EpisodeRecord{
					CatalogueItemID: id,
					SeasonNumber:    s,
					EpisodeNumber:   e,
					Title:           fmt.Sprintf("%s S%02dE%02d", title, s, e),
					AirDate:         fmt.Sprintf("%04d-01-%02d", year, e),
					Ordering:        "aired",
				})
			}
		}
		return CatalogueWorkData{
			Item: domain.CatalogueItem{
				ID:               id,
				Provider:         "tmdb",
				Kind:             domain.MediaKindTV,
				ExternalID:       extID,
				Title:            title,
				DisplayName:      title,
				ReleaseYear:      domain.IntPtr(year),
				OriginalLanguage: "en",
				Enabled:          true,
			},
			Episodes: eps,
		}
	}

	ambigSet := []CatalogueWorkData{
		makeWork(101, "124364", "From", 2022, 1, 2, 3),
		makeWork(102, "78191", "You", 2018, 1, 2, 3, 4),
		makeWork(103, "70523", "Dark", 2017, 1, 2, 3),
		makeWork(104, "4607", "Lost", 2004, 1, 2),
		makeWork(105, "80752", "See", 2019, 1, 2),
		makeWork(106, "86848", "Evil", 2019, 1, 2),
		makeWork(107, "1408", "House", 2004, 1, 2),
		makeWork(108, "1668", "Friends", 1994, 1, 2),
		makeWork(109, "2316", "The Office", 2005, 1, 2),
		makeWork(110, "136315", "The Bear", 2022, 1, 2),
	}

	fullSet := append([]CatalogueWorkData{}, ambigSet...)
	fullSet = append(fullSet,
		makeWork(111, "125988", "Silo", 2023, 1, 2),
		makeWork(112, "106379", "Fallout", 2024, 1, 2),
		makeWork(113, "95396", "Severance", 2022, 1, 2),
		makeWork(114, "1396", "Breaking Bad", 2008, 1, 2),
		makeWork(115, "100088", "The Last of Us", 2023, 1, 2),
	)

	fullEngine := NewEngine(fullSet)
	ambigOnlyEngine := NewEngine(ambigSet)

	t.Run("Fallout From Vaults to Wasteland with competing From", func(t *testing.T) {
		res := fullEngine.Match(domain.DiscoveredResource{
			Title:       "Fallout — From Vaults to Wasteland Making Season One [Behind the Scenes]",
			PublishedAt: "2024-04-20",
		})
		if !res.Matched || res.CatalogueItemID != 112 || res.PrimaryTarget.Scope != domain.TargetScopeSeason || !intPtrEqual(res.PrimaryTarget.Season, domain.IntPtr(1)) {
			t.Fatalf("expected Fallout S1, got %+v", res)
		}
		// Without Fallout in catalogue, must NEVER mis-match to From!
		noFallout := ambigOnlyEngine.Match(domain.DiscoveredResource{
			Title:       "Fallout — From Vaults to Wasteland Making Season One [Behind the Scenes]",
			PublishedAt: "2024-04-20",
		})
		if noFallout.Matched || noFallout.CatalogueItemID == 101 {
			t.Fatalf("expected unmatched when Fallout absent (never From), got %+v", noFallout)
		}
	})

	t.Run("From the Vault Silo S2 vs absent Silo", func(t *testing.T) {
		res := fullEngine.Match(domain.DiscoveredResource{
			Title:       "From the Vault: Silo Season 2 Explained",
			PublishedAt: "2024-12-01",
		})
		if !res.Matched || res.CatalogueItemID != 111 || res.PrimaryTarget.Scope != domain.TargetScopeSeason || !intPtrEqual(res.PrimaryTarget.Season, domain.IntPtr(2)) {
			t.Fatalf("expected Silo S2, got %+v", res)
		}
		noSilo := ambigOnlyEngine.Match(domain.DiscoveredResource{
			Title:       "From the Vault: Silo Season 2 Explained",
			PublishedAt: "2024-12-01",
		})
		if noSilo.Matched || noSilo.Outcome != domain.MatchOutcomeNone {
			t.Fatalf("expected outcome none without Silo, got %+v", noSilo)
		}
	})

	t.Run("From the Vault alone -> none", func(t *testing.T) {
		res := fullEngine.Match(domain.DiscoveredResource{Title: "From the Vault"})
		if res.Matched || res.Outcome != domain.MatchOutcomeNone {
			t.Fatalf("expected none for From the Vault alone, got %+v", res)
		}
	})

	t.Run("Clickbait pronouns and adjectives with and without target show", func(t *testing.T) {
		cases := []struct {
			title      string
			wantWorkID int64
		}{
			{"What You Missed in Severance", 113},
			{"The Dark Truth About Breaking Bad", 114},
			{"Everything You Missed in The Last of Us", 115},
		}
		for _, tc := range cases {
			got := fullEngine.Match(domain.DiscoveredResource{Title: tc.title})
			if !got.Matched || got.CatalogueItemID != tc.wantWorkID {
				t.Errorf("%q with full catalogue: expected work %d, got matched=%v id=%d reason=%s", tc.title, tc.wantWorkID, got.Matched, got.CatalogueItemID, got.DecisionReason)
			}
			without := ambigOnlyEngine.Match(domain.DiscoveredResource{Title: tc.title})
			if without.Matched {
				t.Errorf("%q without target show: expected unmatched (never From/You/Dark), got matched id=%d", tc.title, without.CatalogueItemID)
			}
		}
	})

	t.Run("Explicit From and Dark matches succeed cleanly", func(t *testing.T) {
		fromRes := fullEngine.Match(domain.DiscoveredResource{
			Title:       "FROM Season 3 Episode 5 Explained",
			PublishedAt: "2024-11-01",
		})
		if !fromRes.Matched || fromRes.CatalogueItemID != 101 ||
			fromRes.PrimaryTarget.Scope != domain.TargetScopeEpisode ||
			!intPtrEqual(fromRes.PrimaryTarget.Season, domain.IntPtr(3)) ||
			!intPtrEqual(fromRes.PrimaryTarget.Episode, domain.IntPtr(5)) {
			t.Fatalf("expected From S03E05, got %+v", fromRes)
		}

		darkRes := fullEngine.Match(domain.DiscoveredResource{
			Title:       "Dark Season 2 Ending Explained",
			PublishedAt: "2019-07-01",
		})
		if !darkRes.Matched || darkRes.CatalogueItemID != 103 ||
			darkRes.PrimaryTarget.Scope != domain.TargetScopeSeason ||
			!intPtrEqual(darkRes.PrimaryTarget.Season, domain.IntPtr(2)) {
			t.Fatalf("expected Dark S2, got %+v", darkRes)
		}
	})

	t.Run("From Silo to Fallout multi or ambiguous with both competitors", func(t *testing.T) {
		res := fullEngine.Match(domain.DiscoveredResource{
			Title:       "From Silo to Fallout: Comparing Two Worlds",
			PublishedAt: "2024-06-01",
		})
		if res.Matched {
			t.Fatalf("expected non-single-winner outcome for multi-show comparison, got %+v", res)
		}
		if res.Outcome != domain.MatchOutcomeMulti && res.Outcome != domain.MatchOutcomeAmbiguous {
			t.Fatalf("expected multi or ambiguous outcome, got %q", res.Outcome)
		}
		seenSilo, seenFallout := false, false
		for _, c := range res.CompetingCandidates {
			if c.CatalogueItemID == 111 {
				seenSilo = true
			}
			if c.CatalogueItemID == 112 {
				seenFallout = true
			}
		}
		if !seenSilo || !seenFallout {
			t.Fatalf("expected both Silo (111) and Fallout (112) in CompetingCandidates, got %+v", res.CompetingCandidates)
		}
	})

	t.Run("Inside the Office of a Hollywood Producer -> none", func(t *testing.T) {
		res := fullEngine.Match(domain.DiscoveredResource{
			Title: "Inside the Office of a Hollywood Producer",
		})
		if res.Matched || res.Outcome != domain.MatchOutcomeNone {
			t.Fatalf("expected none (never The Office), got %+v", res)
		}
	})
}

func TestMatchingV2ReviewerRegressions(t *testing.T) {
	makeEps := func(workID int64, year int, seasons map[int][]string) []domain.EpisodeRecord {
		var eps []domain.EpisodeRecord
		for s, titles := range seasons {
			eps = append(eps, domain.EpisodeRecord{
				CatalogueItemID: workID,
				SeasonNumber:    s,
				IsSeasonRecord:  true,
				EpisodeCount:    len(titles),
				IsComplete:      true,
			})
			for i, epTitle := range titles {
				eps = append(eps, domain.EpisodeRecord{
					CatalogueItemID: workID,
					SeasonNumber:    s,
					EpisodeNumber:   i + 1,
					Title:           epTitle,
					AirDate:         fmt.Sprintf("%04d-04-%02d", year, i+1),
					Ordering:        "aired",
				})
			}
		}
		return eps
	}

	works := []CatalogueWorkData{
		{
			Item: domain.CatalogueItem{
				ID: 1, Provider: "tmdb", Kind: domain.MediaKindTV, ExternalID: "124364",
				Title: "From", DisplayName: "From", ReleaseYear: domain.IntPtr(2022), OriginalLanguage: "en", Enabled: true,
			},
			Episodes: makeEps(1, 2022, map[int][]string{1: {"Long Day's Journey Into Night"}, 2: {"Strangers in a Strange Land"}, 3: {"Shatter"}}),
		},
		{
			Item: domain.CatalogueItem{
				ID: 2, Provider: "tmdb", Kind: domain.MediaKindTV, ExternalID: "4607",
				Title: "Lost", DisplayName: "Lost", ReleaseYear: domain.IntPtr(2004), OriginalLanguage: "en", Enabled: true,
			},
			Episodes: makeEps(2, 2004, map[int][]string{1: {"Pilot: Part 1", "Pilot: Part 2"}}),
		},
		{
			Item: domain.CatalogueItem{
				ID: 3, Provider: "tmdb", Kind: domain.MediaKindTV, ExternalID: "86848",
				Title: "Evil", DisplayName: "Evil", ReleaseYear: domain.IntPtr(2019), OriginalLanguage: "en", Enabled: true,
			},
			Episodes: makeEps(3, 2019, map[int][]string{1: {"Genesis 1"}}),
		},
		{
			Item: domain.CatalogueItem{
				ID: 4, Provider: "tmdb", Kind: domain.MediaKindTV, ExternalID: "70523",
				Title: "Dark", DisplayName: "Dark", ReleaseYear: domain.IntPtr(2017), OriginalLanguage: "de", Enabled: true,
			},
			Episodes: makeEps(4, 2017, map[int][]string{1: {"Secrets", "Lies", "Past and Present"}}),
		},
		{
			Item: domain.CatalogueItem{
				ID: 5, Provider: "tmdb", Kind: domain.MediaKindTV, ExternalID: "106379",
				Title: "Fallout", DisplayName: "Fallout", ReleaseYear: domain.IntPtr(2024), OriginalLanguage: "en", Enabled: true,
			},
			Episodes: makeEps(5, 2024, map[int][]string{1: {"The End", "The Target", "The Head", "The Ghouls"}}),
		},
		{
			Item: domain.CatalogueItem{
				ID: 6, Provider: "tmdb", Kind: domain.MediaKindTV, ExternalID: "1396",
				Title: "Breaking Bad", DisplayName: "Breaking Bad", ReleaseYear: domain.IntPtr(2008), OriginalLanguage: "en", Enabled: true,
			},
			Episodes: makeEps(6, 2008, map[int][]string{5: {"Live Free or Die"}}),
		},
		{
			Item: domain.CatalogueItem{
				ID: 7, Provider: "tmdb", Kind: domain.MediaKindTV, ExternalID: "60059",
				Title: "Better Call Saul", DisplayName: "Better Call Saul", ReleaseYear: domain.IntPtr(2015), OriginalLanguage: "en", Enabled: true,
			},
			Episodes: makeEps(7, 2015, map[int][]string{6: {"Wine and Roses"}}),
		},
	}

	eng := NewEngine(works)

	for _, negTitle := range []string{
		"Got LOST in the woods Explained",
		"The Lost Art of Cinematography in Modern Film",
		"FROM DUSK Till Dawn Ending Explained",
		"EVIL DEAD Rise Explained",
	} {
		t.Run("Negative/"+negTitle, func(t *testing.T) {
			res := eng.Match(domain.DiscoveredResource{Title: negTitle})
			if res.Matched || res.Outcome != domain.MatchOutcomeNone {
				t.Fatalf("%q: expected unmatched Outcome=none, got matched=%v outcome=%q work=%d reason=%s",
					negTitle, res.Matched, res.Outcome, res.CatalogueItemID, res.DecisionReason)
			}
		})
	}

	t.Run("Inflection collision Fallout Becoming The Ghoul stays series/season not S01E04", func(t *testing.T) {
		res := eng.Match(domain.DiscoveredResource{
			Title:       "Fallout Becoming The Ghoul Behind the Scenes",
			PublishedAt: "2024-04-20",
		})
		if !res.Matched || res.CatalogueItemID != 5 {
			t.Fatalf("expected Fallout work 5, got %+v", res)
		}
		if res.PrimaryTarget.Scope == domain.TargetScopeEpisode {
			t.Fatalf("expected series/season scope (must NOT match S01E04 The Ghouls on inflection 'The Ghoul'), got episode target %+v", res.PrimaryTarget)
		}
	})

	t.Run("Generic episode title Dark Season 1 Secrets Explained stays Season 1 not S01E01", func(t *testing.T) {
		res := eng.Match(domain.DiscoveredResource{
			Title:       "Dark Season 1 Secrets Explained",
			PublishedAt: "2018-01-15",
		})
		if !res.Matched || res.CatalogueItemID != 4 {
			t.Fatalf("expected Dark work 4, got %+v", res)
		}
		if res.PrimaryTarget.Scope != domain.TargetScopeSeason || !intPtrEqual(res.PrimaryTarget.Season, domain.IntPtr(1)) {
			t.Fatalf("expected Season 1 target (must NOT narrow onto S01E01 Secrets), got %+v", res.PrimaryTarget)
		}
	})

	t.Run("Symmetric comparison Breaking Bad Season 5 vs Better Call Saul Season 6", func(t *testing.T) {
		res := eng.Match(domain.DiscoveredResource{
			Title: "Breaking Bad Season 5 vs Better Call Saul Season 6",
		})
		if res.Matched || res.Outcome != domain.MatchOutcomeMulti {
			t.Fatalf("expected MatchOutcomeMulti (matched=false), got matched=%v outcome=%q reason=%s",
				res.Matched, res.Outcome, res.DecisionReason)
		}
		if len(res.SecondaryMatches) == 0 || len(res.CompetingCandidates) < 2 {
			t.Fatalf("expected secondary match and >= 2 competing candidates, got sec=%+v comp=%+v",
				res.SecondaryMatches, res.CompetingCandidates)
		}
	})
}
