package classify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/applifted/extrasdb-indexer/internal/domain"
)

func TestClassifyAll15Subcategories(t *testing.T) {
	tests := []struct {
		name          string
		title         string
		desc          string
		wantSub       domain.Subcategory
		wantCatStrict domain.ExtrasDBCategory
		wantDefStrict bool
		wantCatCompat domain.ExtrasDBCategory
		wantDefCompat bool
		minConfidence float64
	}{
		{
			name:          "recap",
			title:         "Severance Season 1 Recap Before Season 2",
			wantSub:       domain.SubcategoryRecap,
			wantCatStrict: domain.ExtrasCategoryRecap,
			wantCatCompat: domain.ExtrasCategoryRecap,
			minConfidence: 0.90,
		},
		{
			name:          "breakdown",
			title:         "Severance Season 2 Episode 4 Breakdown",
			wantSub:       domain.SubcategoryBreakdown,
			wantCatStrict: domain.ExtrasCategoryBreakdown,
			wantCatCompat: domain.ExtrasCategoryBreakdown,
			minConfidence: 0.90,
		},
		{
			name:          "ending_explained",
			title:         "Severance Season 2 Finale Ending Explained",
			wantSub:       domain.SubcategoryEndingExplained,
			wantCatStrict: domain.ExtrasCategoryBreakdown,
			wantCatCompat: domain.ExtrasCategoryBreakdown,
			minConfidence: 0.92,
		},
		{
			name:          "bloopers",
			title:         "The Office Season 3 Gag Reel & Bloopers",
			wantSub:       domain.SubcategoryBloopers,
			wantCatStrict: domain.ExtrasCategoryBloopers,
			wantCatCompat: domain.ExtrasCategoryBloopers,
			minConfidence: 0.90,
		},
		{
			name:          "behind_the_scenes",
			title:         "House of the Dragon Behind the Scenes BTS",
			wantSub:       domain.SubcategoryBehindTheScenes,
			wantCatStrict: domain.ExtrasCategoryBreakdown,
			wantDefStrict: true,
			wantCatCompat: domain.ExtrasCategoryBreakdown,
			wantDefCompat: false,
			minConfidence: 0.90,
		},
		{
			name:          "deleted_scenes",
			title:         "Breaking Bad Season 5 Deleted Scenes",
			wantSub:       domain.SubcategoryDeletedScenes,
			wantCatStrict: domain.ExtrasCategoryBreakdown,
			wantDefStrict: true,
			wantCatCompat: domain.ExtrasCategoryBreakdown,
			wantDefCompat: false,
			minConfidence: 0.90,
		},
		{
			name:          "interview",
			title:         "Severance Cast Q&A and Exclusive Interview",
			wantSub:       domain.SubcategoryInterview,
			wantCatStrict: domain.ExtrasCategoryBreakdown,
			wantDefStrict: true,
			wantCatCompat: domain.ExtrasCategoryBreakdown,
			wantDefCompat: true,
			minConfidence: 0.90,
		},
		{
			name:          "featurette",
			title:         "The Last of Us Featurette: Inside the Episode",
			wantSub:       domain.SubcategoryFeaturette,
			wantCatStrict: domain.ExtrasCategoryBreakdown,
			wantDefStrict: true,
			wantCatCompat: domain.ExtrasCategoryBreakdown,
			wantDefCompat: false,
			minConfidence: 0.90,
		},
		{
			name:          "making_of",
			title:         "The Making of Fallout",
			wantSub:       domain.SubcategoryMakingOf,
			wantCatStrict: domain.ExtrasCategoryBreakdown,
			wantDefStrict: true,
			wantCatCompat: domain.ExtrasCategoryBreakdown,
			wantDefCompat: false,
			minConfidence: 0.90,
		},
		{
			name:          "easter_eggs",
			title:         "Fallout Episode 1 Everything You Missed & Easter Eggs",
			wantSub:       domain.SubcategoryEasterEggs,
			wantCatStrict: domain.ExtrasCategoryBreakdown,
			wantCatCompat: domain.ExtrasCategoryBreakdown,
			minConfidence: 0.90,
		},
		{
			name:          "theory",
			title:         "Severance Season 2 Episode 5 Theories & Predictions",
			wantSub:       domain.SubcategoryTheory,
			wantCatStrict: domain.ExtrasCategoryBreakdown,
			wantCatCompat: domain.ExtrasCategoryBreakdown,
			minConfidence: 0.90,
		},
		{
			name:          "video_essay",
			title:         "Dark: Why Time Loops Break Tragedy (Video Essay)",
			wantSub:       domain.SubcategoryVideoEssay,
			wantCatStrict: domain.ExtrasCategoryBreakdown,
			wantCatCompat: domain.ExtrasCategoryBreakdown,
			minConfidence: 0.90,
		},
		{
			name:          "trailer",
			title:         "Breaking Bad Season 5 Official Trailer",
			wantSub:       domain.SubcategoryTrailer,
			wantCatStrict: domain.ExtrasCategoryBreakdown,
			wantDefStrict: true,
			wantCatCompat: domain.ExtrasCategoryBreakdown,
			wantDefCompat: true,
			minConfidence: 0.90,
		},
		{
			name:          "teaser",
			title:         "The Last of Us Season 2 Official Teaser",
			wantSub:       domain.SubcategoryTeaser,
			wantCatStrict: domain.ExtrasCategoryBreakdown,
			wantDefStrict: true,
			wantCatCompat: domain.ExtrasCategoryBreakdown,
			wantDefCompat: true,
			minConfidence: 0.90,
		},
		{
			name:          "other",
			title:         "Severance Season 2 Official Soundtrack Suite",
			wantSub:       domain.SubcategoryOther,
			wantCatStrict: domain.ExtrasCategoryBreakdown,
			wantDefStrict: true,
			wantCatCompat: domain.ExtrasCategoryBreakdown,
			wantDefCompat: true,
			minConfidence: 0.40,
		},
	}

	seen := make(map[domain.Subcategory]bool)
	for _, tc := range tests {
		seen[tc.wantSub] = true
		t.Run(tc.name, func(t *testing.T) {
			res := domain.DiscoveredResource{
				Title:              tc.title,
				DescriptionExcerpt: tc.desc,
			}

			strictRes := Classify(res, PolicyV1Strict)
			if strictRes.Subcategory != tc.wantSub {
				t.Fatalf("v1_strict Subcategory = %q, want %q (evidence=%+v)", strictRes.Subcategory, tc.wantSub, strictRes.Evidence)
			}
			if strictRes.ExtrasDBCategory != tc.wantCatStrict || strictRes.DeferredV1 != tc.wantDefStrict {
				t.Fatalf("v1_strict reconcile = (%q, %t), want (%q, %t)", strictRes.ExtrasDBCategory, strictRes.DeferredV1, tc.wantCatStrict, tc.wantDefStrict)
			}
			if strictRes.CategoryConfidence < tc.minConfidence {
				t.Fatalf("CategoryConfidence = %v, want >= %v", strictRes.CategoryConfidence, tc.minConfidence)
			}
			if len(strictRes.Evidence) == 0 {
				t.Fatal("expected non-empty Evidence")
			}

			compatRes := Classify(res, PolicyMapAllCompatible)
			if compatRes.Subcategory != tc.wantSub {
				t.Fatalf("map_all_compatible Subcategory = %q, want %q", compatRes.Subcategory, tc.wantSub)
			}
			if compatRes.ExtrasDBCategory != tc.wantCatCompat || compatRes.DeferredV1 != tc.wantDefCompat {
				t.Fatalf("map_all_compatible reconcile = (%q, %t), want (%q, %t)", compatRes.ExtrasDBCategory, compatRes.DeferredV1, tc.wantCatCompat, tc.wantDefCompat)
			}
		})
	}

	if len(seen) != len(domain.ValidSubcategories) {
		t.Fatalf("covered %d subcategories, want all %d", len(seen), len(domain.ValidSubcategories))
	}
}

func TestClassifyCompoundPrecedenceAndGuards(t *testing.T) {
	tests := []struct {
		name    string
		title   string
		desc    string
		wantSub domain.Subcategory
		maxConf float64
		minConf float64
	}{
		{
			name:    "ending explained beats breakdown",
			title:   "Severance Season 2 Episode 10 Ending Explained & Breakdown",
			wantSub: domain.SubcategoryEndingExplained,
			minConf: 0.90,
			maxConf: 0.98,
		},
		{
			name:    "trailer breakdown is breakdown not trailer",
			title:   "House of the Dragon Season 2 Trailer Breakdown",
			wantSub: domain.SubcategoryBreakdown,
			minConf: 0.90,
			maxConf: 0.98,
		},
		{
			name:    "teaser trailer is teaser not trailer",
			title:   "The Last of Us Season 2 Teaser Trailer",
			wantSub: domain.SubcategoryTeaser,
			minConf: 0.90,
			maxConf: 0.98,
		},
		{
			name:    "trailer reaction is other not trailer",
			title:   "Fallout Season 2 Trailer Reaction",
			wantSub: domain.SubcategoryOther,
			minConf: 0.70,
			maxConf: 0.85,
		},
		{
			name:    "trailer analysis is video_essay not trailer",
			title:   "Dune Part Two Official Trailer Analysis",
			wantSub: domain.SubcategoryVideoEssay,
			minConf: 0.88,
			maxConf: 0.98,
		},
		{
			name:    "title trailer not overridden by description boilerplate",
			title:   "Severance Season 2 Official Trailer | Apple TV+",
			desc:    "Watch our episode breakdown and Season 1 recap on the channel!",
			wantSub: domain.SubcategoryTrailer,
			minConf: 0.90,
			maxConf: 0.98,
		},
		{
			name:    "show title guard Big Bang Theory",
			title:   "The Big Bang Theory Season 1 Recap",
			wantSub: domain.SubcategoryRecap,
			minConf: 0.90,
			maxConf: 0.98,
		},
		{
			name:    "show title guard Interview with the Vampire",
			title:   "Interview with the Vampire Season 2 Episode 1 Breakdown",
			wantSub: domain.SubcategoryBreakdown,
			minConf: 0.90,
			maxConf: 0.98,
		},
		{
			name:    "show title guard Trailer Park Boys",
			title:   "Trailer Park Boys Season 4 Outtakes & Bloopers",
			wantSub: domain.SubcategoryBloopers,
			minConf: 0.90,
			maxConf: 0.98,
		},
		{
			name:    "description fallback when title lacks cue",
			title:   "Severance S02E04 — Woe's Hollow",
			desc:    "Scene-by-scene breakdown and discussion of episode 4.",
			wantSub: domain.SubcategoryBreakdown,
			minConf: 0.75,
			maxConf: 0.82,
		},
		{
			name:    "unclassified fallback",
			title:   "Severance S02E04 Discussion",
			wantSub: domain.SubcategoryOther,
			minConf: 0.40,
			maxConf: 0.55,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Classify(domain.DiscoveredResource{
				Title:              tc.title,
				DescriptionExcerpt: tc.desc,
			}, "")
			if got.Subcategory != tc.wantSub {
				t.Fatalf("Subcategory = %q, want %q (evidence=%+v)", got.Subcategory, tc.wantSub, got.Evidence)
			}
			if got.CategoryConfidence < tc.minConf || got.CategoryConfidence > tc.maxConf {
				t.Fatalf("CategoryConfidence = %v, want within [%v, %v]", got.CategoryConfidence, tc.minConf, tc.maxConf)
			}
		})
	}
}

func TestReconcileExtrasDBCategoryAllPolicies(t *testing.T) {
	for _, sub := range domain.ValidSubcategories {
		catEmpty, defEmpty := ReconcileExtrasDBCategory(sub, "")
		catStrict, defStrict := ReconcileExtrasDBCategory(sub, "v1_strict")
		if catEmpty != catStrict || defEmpty != defStrict {
			t.Fatalf("empty policy and v1_strict differ for %q: (%q,%t) vs (%q,%t)", sub, catEmpty, defEmpty, catStrict, defStrict)
		}
		if catStrict != domain.ExtrasCategoryBreakdown && catStrict != domain.ExtrasCategoryRecap && catStrict != domain.ExtrasCategoryBloopers {
			t.Fatalf("invalid ExtrasDBCategory %q for %q", catStrict, sub)
		}
	}

	// Unknown policy falls back safely to v1_strict.
	catUnk, defUnk := ReconcileExtrasDBCategory(domain.SubcategoryBehindTheScenes, "unknown_policy")
	if catUnk != domain.ExtrasCategoryBreakdown || !defUnk {
		t.Fatalf("expected unknown policy to behave as v1_strict for behind_the_scenes, got (%q, %t)", catUnk, defUnk)
	}
}

func TestAssessSpoilersSingleEpisodeCleanAndImplicit(t *testing.T) {
	episodes := []domain.EpisodeRecord{
		{SeasonNumber: 2, EpisodeNumber: 4, Title: "Woe's Hollow", AirDate: "2025-02-07"},
		{SeasonNumber: 2, EpisodeNumber: 5, Title: "Trojan's Horse", AirDate: "2025-02-14"},
	}
	target := domain.TargetSpec{
		Scope:    domain.TargetScopeEpisode,
		Season:   domain.IntPtr(2),
		Episode:  domain.IntPtr(4),
		Ordering: "aired",
	}

	// Clean explicit single-episode breakdown after air date.
	clean := AssessSpoilers(
		domain.DiscoveredResource{
			Title:       "Severance Season 2 Episode 4 Breakdown",
			PublishedAt: "2025-02-07T16:00:00Z",
		},
		target,
		nil,
		episodes,
		domain.SubcategoryBreakdown,
	)
	if clean.Spoilers.Status != domain.SpoilerThroughEpisode || clean.Spoilers.Season == nil || *clean.Spoilers.Season != 2 || clean.Spoilers.Episode == nil || *clean.Spoilers.Episode != 4 {
		t.Fatalf("unexpected clean spoilers: %+v", clean.Spoilers)
	}
	if clean.Confidence < 0.88 {
		t.Fatalf("expected clean confidence >= 0.88, got %v", clean.Confidence)
	}
	if clean.Uncertainty != "" {
		t.Fatalf("expected empty uncertainty, got %q", clean.Uncertainty)
	}

	// Thursday evening release within 48h window of Friday air date should remain clean.
	appleDrop := AssessSpoilers(
		domain.DiscoveredResource{
			Title:       "Severance S02E04 Breakdown",
			PublishedAt: "2025-02-06T22:00:00Z",
		},
		target,
		nil,
		episodes,
		domain.SubcategoryBreakdown,
	)
	if appleDrop.Spoilers.Status != domain.SpoilerThroughEpisode || appleDrop.Uncertainty != "" || appleDrop.Confidence < 0.88 {
		t.Fatalf("expected Apple TV+ Thursday-night release to stay clean, got %+v", appleDrop)
	}

	// Implicit match (no S02E04 / episode title in resource text).
	implicit := AssessSpoilers(
		domain.DiscoveredResource{
			Title:       "Severance Deep Dive Review",
			PublishedAt: "2025-02-08T12:00:00Z",
		},
		target,
		nil,
		episodes,
		domain.SubcategoryBreakdown,
	)
	if implicit.Spoilers.Status != domain.SpoilerThroughEpisode || implicit.Confidence < 0.75 || implicit.Confidence > 0.82 {
		t.Fatalf("expected implicit confidence ~0.78, got %+v", implicit)
	}

	// Pre-air breakdown (>48h before air date) reduces confidence with uncertainty note.
	preAir := AssessSpoilers(
		domain.DiscoveredResource{
			Title:       "Severance S02E04 Breakdown",
			PublishedAt: "2025-02-01T12:00:00Z",
		},
		target,
		nil,
		episodes,
		domain.SubcategoryBreakdown,
	)
	if preAir.Uncertainty == "" || preAir.Confidence >= 0.75 {
		t.Fatalf("expected pre-air uncertainty and confidence < 0.75, got %+v", preAir)
	}
}

func TestAssessSpoilersEpisodeSpoilsLaterEpisode(t *testing.T) {
	target := domain.TargetSpec{
		Scope:    domain.TargetScopeEpisode,
		Season:   domain.IntPtr(2),
		Episode:  domain.IntPtr(4),
		Ordering: "aired",
	}

	t.Run("discusses episode 5 raises ceiling to S02E05", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title:              "Severance S02E04 Breakdown",
				DescriptionExcerpt: "Also discusses episode 5 teaser clues.",
			},
			target,
			nil,
			nil,
			domain.SubcategoryBreakdown,
		)
		if got.Spoilers.Status != domain.SpoilerThroughEpisode || got.Spoilers.Season == nil || *got.Spoilers.Season != 2 || got.Spoilers.Episode == nil || *got.Spoilers.Episode != 5 {
			t.Fatalf("got %+v, want through_episode S02E05", got.Spoilers)
		}
		if got.Uncertainty == "" {
			t.Fatal("expected explanatory uncertainty note when raising ceiling")
		}
	})

	t.Run("spoils season 2 episode 6 raises ceiling to S02E06", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "Severance S02E04 Breakdown (Spoils Season 2 Episode 6)",
			},
			target,
			nil,
			nil,
			domain.SubcategoryBreakdown,
		)
		if got.Spoilers.Status != domain.SpoilerThroughEpisode || *got.Spoilers.Season != 2 || *got.Spoilers.Episode != 6 {
			t.Fatalf("got %+v, want through_episode S02E06", got.Spoilers)
		}
	})

	t.Run("earlier season 1 episode 8 callback does NOT bump S02E04", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title:              "Severance S02E04 Breakdown",
				DescriptionExcerpt: "Includes callbacks to Season 1 Episode 8.",
			},
			target,
			nil,
			nil,
			domain.SubcategoryBreakdown,
		)
		if got.Spoilers.Status != domain.SpoilerThroughEpisode || *got.Spoilers.Season != 2 || *got.Spoilers.Episode != 4 {
			t.Fatalf("got %+v, want through_episode S02E04 (not S02E08!)", got.Spoilers)
		}
	})

	t.Run("extraTargets raises ceiling", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "Severance S02E04 and S02E05 Combined Breakdown",
			},
			target,
			[]domain.TargetSpec{{Scope: domain.TargetScopeEpisode, Season: domain.IntPtr(2), Episode: domain.IntPtr(5), Ordering: "aired"}},
			nil,
			domain.SubcategoryBreakdown,
		)
		if got.Spoilers.Status != domain.SpoilerThroughEpisode || *got.Spoilers.Season != 2 || *got.Spoilers.Episode != 5 {
			t.Fatalf("got %+v, want through_episode S02E05", got.Spoilers)
		}
	})

	t.Run("leading into finale unbounded returns unknown", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "Severance S02E04 Breakdown — Leading into Finale",
			},
			target,
			nil,
			nil, // no complete season record bounding finale episode count
			domain.SubcategoryBreakdown,
		)
		if got.Spoilers.Status != domain.SpoilerUnknown || got.Uncertainty == "" {
			t.Fatalf("expected unknown with uncertainty for unbounded finale, got %+v", got)
		}
	})

	t.Run("leading into finale bounded by complete season bumps to finale episode", func(t *testing.T) {
		completeSeason := []domain.EpisodeRecord{
			{SeasonNumber: 2, IsSeasonRecord: true, EpisodeCount: 10, IsComplete: true},
		}
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "Severance S02E04 Breakdown — Leading into Finale",
			},
			target,
			nil,
			completeSeason,
			domain.SubcategoryBreakdown,
		)
		if got.Spoilers.Status != domain.SpoilerThroughEpisode || *got.Spoilers.Season != 2 || *got.Spoilers.Episode != 10 {
			t.Fatalf("expected through_episode S02E10 when season is complete, got %+v", got)
		}
	})
}

func TestAssessSpoilersFinaleAndEndingExplained(t *testing.T) {
	episodes := []domain.EpisodeRecord{
		{SeasonNumber: 2, IsSeasonRecord: true, EpisodeCount: 10, IsComplete: true},
		{SeasonNumber: 2, EpisodeNumber: 10, AirDate: "2025-03-21"},
	}
	target := domain.TargetSpec{
		Scope:    domain.TargetScopeEpisode,
		Season:   domain.IntPtr(2),
		Episode:  domain.IntPtr(10),
		Ordering: "aired",
	}

	t.Run("clean finale ending explained", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title:       "Severance Season 2 Episode 10 Finale Ending Explained",
				PublishedAt: "2025-03-21T15:00:00Z",
			},
			target,
			nil,
			episodes,
			domain.SubcategoryEndingExplained,
		)
		if got.Spoilers.Status != domain.SpoilerThroughEpisode || *got.Spoilers.Season != 2 || *got.Spoilers.Episode != 10 {
			t.Fatalf("expected through_episode S02E10, got %+v", got)
		}
		if got.Uncertainty != "" || got.Confidence < 0.88 {
			t.Fatalf("expected clean confidence >= 0.88, got %+v", got)
		}
	})

	t.Run("finale ending explained with season 3 theories", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "Severance Season 2 Finale Ending Explained & Season 3 Theories",
			},
			target,
			nil,
			episodes,
			domain.SubcategoryEndingExplained,
		)
		if got.Spoilers.Status != domain.SpoilerUnknown || got.Uncertainty == "" {
			t.Fatalf("expected unknown with uncertainty for Season 3 theories, got %+v", got)
		}
	})

	t.Run("finale ending explained with season 3 prediction", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "House of the Dragon Season 2 Ending Explained + Season 3 Prediction",
			},
			target,
			nil,
			episodes,
			domain.SubcategoryEndingExplained,
		)
		if got.Spoilers.Status != domain.SpoilerUnknown || got.Uncertainty == "" {
			t.Fatalf("expected unknown with uncertainty for Season 3 prediction, got %+v", got)
		}
	})

	t.Run("finale ending explained discussing future", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title:              "Severance Season 2 Finale Ending Explained",
				DescriptionExcerpt: "What this cliffhanger means for the future of Lumon.",
			},
			target,
			nil,
			episodes,
			domain.SubcategoryEndingExplained,
		)
		if got.Spoilers.Status != domain.SpoilerUnknown || got.Uncertainty == "" {
			t.Fatalf("expected unknown with uncertainty for future speculation, got %+v", got)
		}
	})

	t.Run("finale ending explained with post-credits setup", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "Fallout Finale Ending Explained & Post-Credits Teases Season 2",
			},
			domain.TargetSpec{Scope: domain.TargetScopeEpisode, Season: domain.IntPtr(1), Episode: domain.IntPtr(8), Ordering: "aired"},
			nil,
			nil,
			domain.SubcategoryEndingExplained,
		)
		if got.Spoilers.Status != domain.SpoilerUnknown || got.Uncertainty == "" {
			t.Fatalf("expected unknown with uncertainty for post-credits future setup, got %+v", got)
		}
	})

	t.Run("finale ending explained with post-credits scene note", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "Fallout S01E08 Ending Explained & Post-Credits Scene",
			},
			domain.TargetSpec{Scope: domain.TargetScopeEpisode, Season: domain.IntPtr(1), Episode: domain.IntPtr(8), Ordering: "aired"},
			nil,
			nil,
			domain.SubcategoryEndingExplained,
		)
		if got.Uncertainty == "" || got.Confidence > 0.72 {
			t.Fatalf("expected conservative uncertainty note and lowered confidence for post-credits, got %+v", got)
		}
	})
}

func TestAssessSpoilersBloopersAndCompilations(t *testing.T) {
	episodes := []domain.EpisodeRecord{
		{SeasonNumber: 1, IsSeasonRecord: true, EpisodeCount: 6, IsComplete: true},
		{SeasonNumber: 1, EpisodeNumber: 4, AirDate: "2005-04-12"},
		{SeasonNumber: 2, IsSeasonRecord: true, EpisodeCount: 22, IsComplete: true},
	}

	t.Run("full series blooper compilation is unknown", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "The Office Bloopers Compilation (Funniest Moments)",
			},
			domain.TargetSpec{Scope: domain.TargetScopeSeries, Ordering: "aired"},
			nil,
			episodes,
			domain.SubcategoryBloopers,
		)
		if got.Spoilers.Status != domain.SpoilerUnknown || !strings.Contains(strings.ToLower(got.Uncertainty), "entire series") {
			t.Fatalf("expected unknown with entire-series compilation uncertainty, got %+v", got)
		}
	})

	t.Run("unscoped bloopers attached to season target stays unknown", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "The Office Gag Reel Compilation",
			},
			domain.TargetSpec{Scope: domain.TargetScopeSeason, Season: domain.IntPtr(1), Ordering: "aired"},
			nil,
			episodes,
			domain.SubcategoryBloopers,
		)
		if got.Spoilers.Status != domain.SpoilerUnknown || got.Uncertainty == "" {
			t.Fatalf("expected unknown when blooper text is not strictly scoped to season, got %+v", got)
		}
	})

	t.Run("season 1 bloopers maps to through_season 1", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "The Office Season 1 Bloopers",
			},
			domain.TargetSpec{Scope: domain.TargetScopeSeason, Season: domain.IntPtr(1), Ordering: "aired"},
			nil,
			episodes,
			domain.SubcategoryBloopers,
		)
		if got.Spoilers.Status != domain.SpoilerThroughSeason || got.Spoilers.Season == nil || *got.Spoilers.Season != 1 {
			t.Fatalf("expected through_season 1, got %+v", got)
		}
	})

	t.Run("multi-season bloopers stays unknown", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "The Office Season 1 & 2 Bloopers",
			},
			domain.TargetSpec{Scope: domain.TargetScopeSeason, Season: domain.IntPtr(2), Ordering: "aired"},
			nil,
			episodes,
			domain.SubcategoryBloopers,
		)
		if got.Spoilers.Status != domain.SpoilerUnknown || got.Uncertainty == "" {
			t.Fatalf("expected unknown for multi-season bloopers, got %+v", got)
		}
	})

	t.Run("episode-scoped bloopers maps to through_episode", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "The Office S01E04 Bloopers",
			},
			domain.TargetSpec{Scope: domain.TargetScopeEpisode, Season: domain.IntPtr(1), Episode: domain.IntPtr(4), Ordering: "aired"},
			nil,
			episodes,
			domain.SubcategoryBloopers,
		)
		if got.Spoilers.Status != domain.SpoilerThroughEpisode || *got.Spoilers.Season != 1 || *got.Spoilers.Episode != 4 {
			t.Fatalf("expected through_episode S01E04, got %+v", got)
		}
	})
}

func TestAssessSpoilersRecaps(t *testing.T) {
	t.Run("season 1 recap gets through_season 1 with through= evidence", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "Severance Season 1 Recap",
			},
			domain.TargetSpec{Scope: domain.TargetScopeSeason, Season: domain.IntPtr(1), Ordering: "aired"},
			nil,
			nil,
			domain.SubcategoryRecap,
		)
		if got.Spoilers.Status != domain.SpoilerThroughSeason || got.Spoilers.Season == nil || *got.Spoilers.Season != 1 {
			t.Fatalf("expected through_season 1, got %+v", got)
		}
		foundThroughNote := false
		for _, ev := range got.Evidence {
			if strings.Contains(ev.Text, "through=") {
				foundThroughNote = true
			}
		}
		if !foundThroughNote {
			t.Fatalf("expected ExtrasDB through= evidence note, got %+v", got.Evidence)
		}
	})

	t.Run("multi-season recap uses max season and ignores Before Season N+1", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "Dark Season 1 and 2 Recap (Before Season 3)",
			},
			domain.TargetSpec{Scope: domain.TargetScopeSeason, Season: domain.IntPtr(2), Ordering: "aired"},
			[]domain.TargetSpec{{Scope: domain.TargetScopeSeason, Season: domain.IntPtr(1), Ordering: "aired"}},
			nil,
			domain.SubcategoryRecap,
		)
		if got.Spoilers.Status != domain.SpoilerThroughSeason || got.Spoilers.Season == nil || *got.Spoilers.Season != 2 {
			t.Fatalf("expected through_season 2 (ignoring Before Season 3), got %+v", got)
		}
	})

	t.Run("season range recap ahead of later season", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "Game of Thrones Seasons 1-7 Recap Ahead of Season 8",
			},
			domain.TargetSpec{Scope: domain.TargetScopeSeason, Season: domain.IntPtr(7), Ordering: "aired"},
			nil,
			nil,
			domain.SubcategoryRecap,
		)
		if got.Spoilers.Status != domain.SpoilerThroughSeason || *got.Spoilers.Season != 7 {
			t.Fatalf("expected through_season 7, got %+v", got)
		}
	})

	t.Run("oxford comma multi-season recap", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "Dark Seasons 1, 2, and 3 Recap",
			},
			domain.TargetSpec{Scope: domain.TargetScopeSeason, Season: domain.IntPtr(1), Ordering: "aired"},
			nil,
			nil,
			domain.SubcategoryRecap,
		)
		if got.Spoilers.Status != domain.SpoilerThroughSeason || *got.Spoilers.Season != 3 {
			t.Fatalf("expected through_season 3, got %+v", got)
		}
	})

	t.Run("season 1 recap spoiling later season episode triggers unknown", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title:              "Severance Season 1 Recap",
				DescriptionExcerpt: "Also spoils Season 2 Episode 1 opening twist.",
			},
			domain.TargetSpec{Scope: domain.TargetScopeSeason, Season: domain.IntPtr(1), Ordering: "aired"},
			nil,
			nil,
			domain.SubcategoryRecap,
		)
		if got.Spoilers.Status != domain.SpoilerUnknown || got.Uncertainty == "" {
			t.Fatalf("expected unknown when season 1 recap spoils S02E01, got %+v", got)
		}
	})

	t.Run("full series recap / retrospective gets unknown", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{
				Title: "Breaking Bad Full Series Recap & Retrospective",
			},
			domain.TargetSpec{Scope: domain.TargetScopeSeries, Ordering: "aired"},
			nil,
			nil,
			domain.SubcategoryRecap,
		)
		if got.Spoilers.Status != domain.SpoilerUnknown || !strings.Contains(got.Uncertainty, "series-wide recap") {
			t.Fatalf("expected unknown with series-wide recap uncertainty, got %+v", got)
		}
	})
}

func TestAssessSpoilersTheoryAndBookComicSpoilerUncertainty(t *testing.T) {
	epTarget := domain.TargetSpec{
		Scope:    domain.TargetScopeEpisode,
		Season:   domain.IntPtr(2),
		Episode:  domain.IntPtr(4),
		Ordering: "aired",
	}

	cases := []struct {
		name string
		res  domain.DiscoveredResource
		sub  domain.Subcategory
	}{
		{
			name: "theory discussing future episodes",
			res:  domain.DiscoveredResource{Title: "Severance S02E04 Theory: What Happens in Future Episodes"},
			sub:  domain.SubcategoryTheory,
		},
		{
			name: "spoiler alert",
			res:  domain.DiscoveredResource{Title: "Breaking Bad S02E04 Breakdown (Spoiler Alert)"},
			sub:  domain.SubcategoryBreakdown,
		},
		{
			name: "full spoilers",
			res:  domain.DiscoveredResource{Title: "Dark S02E04 Breakdown — Full Spoilers"},
			sub:  domain.SubcategoryBreakdown,
		},
		{
			name: "comic spoilers",
			res:  domain.DiscoveredResource{Title: "The Walking Dead S02E04 Breakdown (Comic Spoilers)"},
			sub:  domain.SubcategoryBreakdown,
		},
		{
			name: "book spoilers",
			res:  domain.DiscoveredResource{Title: "House of the Dragon S02E04 Breakdown (Book Spoilers)"},
			sub:  domain.SubcategoryBreakdown,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := AssessSpoilers(tc.res, epTarget, nil, nil, tc.sub)
			if got.Spoilers.Status != domain.SpoilerUnknown || got.Uncertainty == "" {
				t.Fatalf("expected unknown with uncertainty, got %+v", got)
			}
		})
	}

	t.Run("negated no book spoilers stays through_episode", func(t *testing.T) {
		got := AssessSpoilers(
			domain.DiscoveredResource{Title: "House of the Dragon S02E04 Breakdown (No Book Spoilers)"},
			epTarget,
			nil,
			nil,
			domain.SubcategoryBreakdown,
		)
		if got.Spoilers.Status != domain.SpoilerThroughEpisode || *got.Spoilers.Season != 2 || *got.Spoilers.Episode != 4 {
			t.Fatalf("expected through_episode S02E04 when negated, got %+v", got)
		}
	})
}

func TestAssessSpoilersMovie(t *testing.T) {
	movieTarget := domain.TargetSpec{
		Scope:    domain.TargetScopeMovie,
		Ordering: "aired",
	}

	clean := AssessSpoilers(
		domain.DiscoveredResource{Title: "Dune: Part Two Ending Explained"},
		movieTarget,
		nil,
		nil,
		domain.SubcategoryEndingExplained,
	)
	if clean.Spoilers.Status != domain.SpoilerThroughMovie || clean.Uncertainty != "" || clean.Confidence < 0.88 {
		t.Fatalf("expected clean through_movie, got %+v", clean)
	}

	franchise := AssessSpoilers(
		domain.DiscoveredResource{Title: "Spider-Man Breakdown (Sequel Spoilers & Franchise Spoilers)"},
		movieTarget,
		nil,
		nil,
		domain.SubcategoryBreakdown,
	)
	if franchise.Spoilers.Status != domain.SpoilerUnknown || franchise.Uncertainty == "" {
		t.Fatalf("expected unknown for movie franchise/sequel spoilers, got %+v", franchise)
	}

	book := AssessSpoilers(
		domain.DiscoveredResource{Title: "Dune: Part Two Breakdown (Book Spoilers)"},
		movieTarget,
		nil,
		nil,
		domain.SubcategoryBreakdown,
	)
	if book.Spoilers.Status != domain.SpoilerUnknown || book.Uncertainty == "" {
		t.Fatalf("expected unknown for movie book spoilers, got %+v", book)
	}
}

func TestAIClassifierNoopAndHTTP(t *testing.T) {
	ctx := context.Background()
	res := domain.DiscoveredResource{Title: "Severance S02E04 Breakdown"}
	target := domain.TargetSpec{Scope: domain.TargetScopeEpisode, Season: domain.IntPtr(2), Episode: domain.IntPtr(4), Ordering: "aired"}

	for _, tc := range []struct {
		provider string
		model    string
		apiKey   string
	}{
		{"none", "", ""},
		{"", "", "some-key"},
		{"gemini", "gemini-2.5-flash", ""},
		{"openrouter", "google/gemini-2.5-flash", ""},
		{"disabled", "m", "k"},
		{"unsupported-provider", "m", "k"},
	} {
		clf := NewClassifier(tc.provider, tc.model, tc.apiKey)
		if _, ok := clf.(NoopClassifier); !ok {
			t.Fatalf("expected NoopClassifier for (%q,%q), got %T", tc.provider, tc.model, clf)
		}
		hint, err := clf.Classify(ctx, res, target)
		if err != nil || hint != nil {
			t.Fatalf("expected (nil, nil) from NoopClassifier, got (%+v, %v)", hint, err)
		}
	}

	// Constructing HTTPClassifier must not perform any network call.
	geminiClf := NewClassifier("gemini", "gemini-2.5-flash", "super-secret-gemini-key")
	httpClf, ok := geminiClf.(*HTTPClassifier)
	if !ok {
		t.Fatalf("expected *HTTPClassifier, got %T", geminiClf)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Fatalf("API key must not be sent in query string, got %q", r.URL.RawQuery)
		}
		if r.Header.Get("x-goog-api-key") != "super-secret-gemini-key" {
			t.Fatalf("missing x-goog-api-key header")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []any{
				map[string]any{
					"content": map[string]any{
						"parts": []any{
							map[string]any{
								"text": "```json\n{\"subcategory\":\"ending_explained\",\"spoiler_status\":\"through_episode\",\"spoiler_season\":2,\"spoiler_episode\":4,\"category_confidence\":0.91,\"spoiler_confidence\":0.89,\"reasoning\":\"explicit episode ending explanation\"}\n```",
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	httpClf.Endpoint = srv.URL
	hint, err := httpClf.Classify(ctx, res, target)
	if err != nil {
		t.Fatalf("gemini mock Classify failed: %v", err)
	}
	if hint == nil || hint.Subcategory != domain.SubcategoryEndingExplained || hint.Spoilers == nil || hint.Spoilers.Status != domain.SpoilerThroughEpisode {
		t.Fatalf("unexpected gemini hint: %+v", hint)
	}

	// OpenRouter error response must never leak API key.
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer super-secret-openrouter-key" {
			t.Fatalf("missing Bearer auth header")
		}
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer errSrv.Close()

	orClf := NewClassifier("openrouter", "google/gemini-2.5-flash", "super-secret-openrouter-key").(*HTTPClassifier)
	orClf.Endpoint = errSrv.URL
	_, err = orClf.Classify(ctx, res, target)
	if err == nil {
		t.Fatal("expected error on HTTP 401")
	}
	if strings.Contains(err.Error(), "super-secret-openrouter-key") {
		t.Fatalf("API key leaked in error message: %v", err)
	}
}

func TestPromoFalsePositivesAndFutureSpoilerBoundaries(t *testing.T) {
	t.Run("promo false positives stay trailer/teaser and deferred_v1 instead of featurette", func(t *testing.T) {
		cases := []struct {
			title    string
			wantSubs []domain.Subcategory
		}{
			{
				title:    "Stranger Things 5 | Official Release Date Announcement | Netflix [Featurette]",
				wantSubs: []domain.Subcategory{domain.SubcategoryTeaser, domain.SubcategoryTrailer},
			},
			{
				title:    "Dune Messiah Book Trailer Preview [Featurette]",
				wantSubs: []domain.Subcategory{domain.SubcategoryTrailer, domain.SubcategoryTeaser},
			},
			{
				title:    "Fallout Season 2 Official First Look / Teaser [Featurette]",
				wantSubs: []domain.Subcategory{domain.SubcategoryTeaser, domain.SubcategoryTrailer},
			},
			{
				title:    "Severance Season 3 Official Announcement | Apple TV+ [Featurette]",
				wantSubs: []domain.Subcategory{domain.SubcategoryTeaser, domain.SubcategoryTrailer},
			},
		}
		for _, tc := range cases {
			c := Classify(domain.DiscoveredResource{Title: tc.title}, PolicyMapAllCompatible)
			if !c.DeferredV1 {
				t.Errorf("%q: expected DeferredV1=true for promo under map_all_compatible, got sub=%q (signals=%+v)",
					tc.title, c.Subcategory, c.Evidence)
			}
			okSub := false
			for _, ws := range tc.wantSubs {
				if c.Subcategory == ws {
					okSub = true
				}
			}
			if !okSub {
				t.Errorf("%q: expected subcategory in %v, got %q", tc.title, tc.wantSubs, c.Subcategory)
			}
		}
	})

	t.Run("future installment spoiler cues yield unknown spoiler boundary", func(t *testing.T) {
		eps := []domain.EpisodeRecord{
			{SeasonNumber: 5, EpisodeNumber: 1, Title: "S5E1"},
			{SeasonNumber: 5, EpisodeNumber: 8, Title: "S5 Finale"},
		}
		cases := []struct {
			name   string
			title  string
			target domain.TargetSpec
			subcat domain.Subcategory
		}{
			{
				name:   "Part III mentioned on Season 5 Part II target",
				title:  "Stranger Things Season 5 Part II Ending Explained & Part III Theories",
				target: domain.TargetSpec{Scope: domain.TargetScopeSeason, Season: domain.IntPtr(5), Ordering: "aired"},
				subcat: domain.SubcategoryEndingExplained,
			},
			{
				name:   "Season N+1 anticipation in current season video",
				title:  "Severance Season 2 Episode 10 Breakdown & Season 3 Setups",
				target: domain.TargetSpec{Scope: domain.TargetScopeEpisode, Season: domain.IntPtr(2), Episode: domain.IntPtr(10), Ordering: "aired"},
				subcat: domain.SubcategoryBreakdown,
			},
			{
				name:   "Series-wide blooper compilation without safe season scope",
				title:  "Complete Series Bloopers and Gag Reel Compilation",
				target: domain.TargetSpec{Scope: domain.TargetScopeSeason, Season: domain.IntPtr(1), Ordering: "aired"},
				subcat: domain.SubcategoryBehindTheScenes,
			},
		}
		for _, tc := range cases {
			sp := AssessSpoilers(domain.DiscoveredResource{Title: tc.title}, tc.target, nil, eps, tc.subcat)
			if sp.Spoilers.Status != domain.SpoilerUnknown || sp.Uncertainty == "" {
				t.Errorf("%s (%q): expected SpoilerUnknown + uncertainty, got %+v (unc=%q, ev=%+v)",
					tc.name, tc.title, sp.Spoilers, sp.Uncertainty, sp.Evidence)
			}
		}
	})
}

type memClassifyBudgetStore struct {
	mu       sync.Mutex
	requests int
	units    int
	err      error
}

func (m *memClassifyBudgetStore) GetTodayAPIUsage(_ context.Context, _, _ string) (int, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return 0, 0, m.err
	}
	return m.requests, m.units, nil
}

func (m *memClassifyBudgetStore) RecordAPIUsage(_ context.Context, _, _ string, requestsDelta, unitsDelta int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests += requestsDelta
	m.units += unitsDelta
	return nil
}

func TestAIClassifierBudgetGuardrailsAndConcurrency(t *testing.T) {
	if _, ok := NewClassifierWithBudget("gemini", "gemini-2.5-flash", "", AIBudgetConfig{MaxCallsPerRun: 5}).(NoopClassifier); !ok {
		t.Fatal("expected NoopClassifier when API key is empty")
	}
	if _, ok := NewClassifierWithBudget("none", "gemini-2.5-flash", "tok", AIBudgetConfig{MaxCallsPerRun: 5}).(NoopClassifier); !ok {
		t.Fatal("expected NoopClassifier when provider is none")
	}

	target := domain.TargetSpec{Scope: domain.TargetScopeSeason, Season: domain.IntPtr(1), Ordering: "aired"}
	res := domain.DiscoveredResource{Title: "Severance: Cold Harbor Special"}

	// 1. Fail closed when budget store returns error.
	cFail := NewClassifierWithBudget("gemini", "gemini-2.5-flash", "tok-fail", AIBudgetConfig{
		MaxDailyBudgetUSD: 1.0,
		Store:             &memClassifyBudgetStore{err: errors.New("db closed")},
	})
	if _, err := cFail.Classify(context.Background(), res, target); !errors.Is(err, ErrAIBudgetExceeded) {
		t.Fatalf("expected ErrAIBudgetExceeded on failing budget store, got %v", err)
	}

	// 2. Daily spending cap checked against store.
	bs := &memClassifyBudgetStore{requests: 5}
	cDaily := NewClassifierWithBudget("gemini", "gemini-2.5-flash", "tok-daily", AIBudgetConfig{
		MaxDailyBudgetUSD:       0.05,
		EstimatedCostPerCallUSD: 0.01,
		Store:                   bs,
	})
	if _, err := cDaily.Classify(context.Background(), res, target); !errors.Is(err, ErrAIBudgetExceeded) {
		t.Fatalf("expected daily budget ErrAIBudgetExceeded at 5/5 prior calls, got %v", err)
	}

	// 3. Concurrent reservation safety under -race with MaxCallsPerRun: 1.
	var hits atomic.Int32
	gate := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		<-gate
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{{
				"content": map[string]any{"parts": []map[string]string{{
					"text": `{"subcategory":"featurette","category_confidence":0.85,"spoiler_status":"through_season","spoiler_season":1,"spoiler_confidence":0.80,"reasoning":"special featurette"}`,
				}}},
			}},
		})
	}))
	defer srv.Close()

	liveStore := &memClassifyBudgetStore{}
	cConc := NewClassifierWithBudget("gemini", "gemini-2.5-flash", "tok-conc", AIBudgetConfig{
		MaxCallsPerRun:    1,
		MaxDailyBudgetUSD: 1.0,
		Store:             liveStore,
	}).(*HTTPClassifier)
	cConc.Endpoint = srv.URL

	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := cConc.Classify(context.Background(), res, target)
			errs <- err
		}()
	}
	for hits.Load() == 0 {
	}
	close(gate)
	wg.Wait()
	close(errs)

	var okCount, errCount int
	for err := range errs {
		if err == nil {
			okCount++
		} else if errors.Is(err, ErrAIBudgetExceeded) {
			errCount++
		} else {
			t.Fatalf("unexpected classify error: %v", err)
		}
	}
	if okCount != 1 || errCount != 1 || hits.Load() != 1 {
		t.Fatalf("expected 1 success, 1 ErrAIBudgetExceeded, 1 hit; got ok=%d err=%d hits=%d",
			okCount, errCount, hits.Load())
	}
	if reqs, _, _ := liveStore.GetTodayAPIUsage(context.Background(), "ai", "gemini"); reqs != 1 {
		t.Fatalf("expected 1 recorded AI usage call, got %d", reqs)
	}
}
