package classify

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/domain"
)

// SpoilerResult captures the conservative spoiler boundary assessment for a resource.
type SpoilerResult struct {
	Spoilers    domain.SpoilerSpec
	Confidence  float64
	Uncertainty string
	Evidence    []domain.MatchSignal
}

type episodeRef struct {
	Season            int
	Episode           int
	HasExplicitSeason bool
	Start             int
	End               int
}

type seasonMentions struct {
	Spoiled    []int
	PrepBefore []int
}

var (
	// Negated spoiler disclaimers (including "No Season 2 Spoilers", "Without S2 Spoilers") must be masked before scanning for spoiler warnings.
	negatedSpoilerRe = regexp.MustCompile(
		`\b(?:no|without|zero|free of|non[\s-])\s*(?:(?:book|novel|manga|comic|comics|comic book|game|video game|source material|series|future|full|season(?:\s+\d{1,2})?|s\d{1,2}|episodes?(?:\s+\d{1,3})?|ep\.?\s*\d{1,3})\s+)*spoilers?\b|\bspoiler[\s-]?free\b`,
	)

	// Source-material / cross-medium spoiler patterns.
	sourceMaterialSpoilerPatterns = []struct {
		label string
		re    *regexp.Regexp
	}{
		{label: "book/novel spoilers", re: regexp.MustCompile(`\b(?:book|novel)\s+spoilers?\b`)},
		{label: "comic/manga spoilers", re: regexp.MustCompile(`\b(?:comic\s*book|comics?|manga)\s+spoilers?\b`)},
		{label: "game spoilers", re: regexp.MustCompile(`\b(?:video\s+game|game)\s+spoilers?\b`)},
		{label: "source material comparison", re: regexp.MustCompile(`\b(?:source\s+material|lore)\s+spoilers?\b|\b(?:from|in|compared\s+to|based\s+on|adapted\s+from)\s+(?:the\s+)?(?:video\s+)?(?:books?|novels?|comics?|manga|games?)\b|\b(?:video\s+)?(?:book|comic|game)\s+(?:vs\.?|to)\s+(?:show|movie|film|series|tv|screen)\b`)},
	}

	// Global / unbounded series / leak / alert cues.
	spoilerAlertRe       = regexp.MustCompile(`\bspoilers?\s+alert\b`)
	fullSpoilersRe       = regexp.MustCompile(`\bfull\s+(?:series\s+)?spoilers?\b|\bmajor\s+spoilers?\b`)
	seriesWideRe         = regexp.MustCompile(`\b(?:entire|whole|all|complete)\s+series\b|\ball\s+seasons?\b|\bseries[\s-]wide\b|\bseries\s+(?:recap|retrospective|spoilers?)\b|\b(?:full|complete)\s+retrospective\b`)
	leakRe               = regexp.MustCompile(`\bleak(?:s|ed)?\b`)
	unboundedFutureRe    = regexp.MustCompile(`\b(?:future|upcoming)\s+(?:episodes?|seasons?|spoilers?|events?|storylines?|plots?|installments?|sequels?|parts?)\b|\b(?:next|later)\s+(?:episodes?|week)\b|\brest\s+of\s+(?:the\s+)?season\b|\blater\s+this\s+season\b`)
	nextSeasonRe         = regexp.MustCompile(`\b(?:next|future|upcoming)\s+season\b`)
	seasonTheoryRe       = regexp.MustCompile(`\b(?:season\s+(\d{1,2})|s(\d{1,2}))\s+(?:theor(?:y|ies)|predictions?|speculation|spoilers?|setup)\b`)
	futureOfShowRe       = regexp.MustCompile(`\bfuture\s+of\b|\band\s+beyond\b|\bseason\s+\d{1,2}\s+to\s+(?:the\s+)?(?:present|now|end|finale|future)\b`)
	partInstallmentRe    = regexp.MustCompile(`\bpart\s+(?:(ii|iii|iv|v|vi)|([2-9]))\b`)
	seasonPartContextRe  = regexp.MustCompile(`\bseason\s+\d{1,2}\s*\(?\s*part\s+(?:ii|iii|iv|v|vi|[2-9])\b`)
	futureGeneralRe      = regexp.MustCompile(`\bfuture\b`)
	whatHappensNextRe    = regexp.MustCompile(`\bwhat\s+happens\s+next\b`)
	postCreditsRe        = regexp.MustCompile(`\bpost[\s-]?credits\b`)
	postCreditsFutureRe  = regexp.MustCompile(`\b(?:theor(?:y|ies)|predictions?|future|next\s+season|sequel|spin[\s-]?off|spinoff|teases?|sets?\s+up|setup)\b`)
	compilationRe        = regexp.MustCompile(`\bcompilation\b|\bmontage\b|\ball\s+(?:funny\s+)?(?:bloopers|moments|scenes|deaths)\b`)
	fullSeasonPhraseRe   = regexp.MustCompile(`\b(?:full|whole|entire|complete)\s+season(?:\s+(\d{1,2}))?\b|\ball\s+of\s+season\s+(\d{1,2})\b`)
	movieFranchiseRiskRe = regexp.MustCompile(`\b(?:sequel|series|franchise|universe)\s+spoilers?\b|\b(?:entire|whole|all|complete)\s+(?:series|trilogy|saga|franchise)\b|\ball\s+(?:movies|films)\b|\b(?:next|future|upcoming)\s+(?:movie|film|sequel|installment)\b|\btrilogy\b`)

	// Finale cues.
	leadingIntoFinaleRe   = regexp.MustCompile(`\b(?:leading\s+into|heading\s+into|before|ahead\s+of)\s+(?:the\s+)?(?:(?:season|series)\s+)?finale\b`)
	explicitSpoilFinaleRe = regexp.MustCompile(`\b(?:spoils?|discusses?|covers?|includes?|previews?|teases?)\s+(?:the\s+)?(?:(?:season|series)\s+)?finale\b`)
	finaleMentionRe       = regexp.MustCompile(`\b(?:(season\s+(\d{1,2}))\s+)?(series|season)?\s*finale\b`)

	// Episode parsing patterns (ordered from explicit S+E to standalone E).
	seCompactRe  = regexp.MustCompile(`\bs(\d{1,2})\s*e(\d{1,3})(?:\s*(?:-|to|through|&|and)\s*e?(\d{1,3}))?\b`)
	seWordsRe    = regexp.MustCompile(`\b(?:season\s+|s)(\d{1,2})(?:\s*[,:|/-]|\s)+(?:episodes?|eps?\.?)\s+(\d{1,3})(?:\s*(?:-|to|through|&|and)\s*(?:(?:episodes?|eps?\.?)\s+)?(\d{1,3}))?\b`)
	seCrossRe    = regexp.MustCompile(`\b(\d{1,2})x(\d{2})\b`)
	epOnlyRe     = regexp.MustCompile(`\b(?:episodes?|eps?\.?)\s+(\d{1,3})(?:\s*(?:-|to|through|&|and)\s*(\d{1,3}))?\b`)
	seasonRange  = regexp.MustCompile(`\bseasons?\s+(\d{1,2})\s*(?:-|to|through)\s*(\d{1,2})\b`)
	seasonListRe = regexp.MustCompile(`\bseasons?\s+(\d{1,2})\s*(?:,\s*(?:and|&)|and|&|,)\s*(\d{1,2})(?:\s*(?:,\s*(?:and|&)|,|and|&)\s*(\d{1,2}))?\b`)
	sShortRange  = regexp.MustCompile(`\bs(\d{1,2})\s*(?:-|to|through|&)\s*s?(\d{1,2})\b`)
	seasonOnlyRe = regexp.MustCompile(`\bseason\s+(\d{1,2})\b|\bs(\d{1,2})\b`)

	prepPrefixRe = regexp.MustCompile(`(?:(?:before|prior\s+to)(?:\s+watching)?|ahead\s+of|leading\s+into|going\s+into|heading\s+into|ready\s+for|prep(?:aring)?\s+for|need\s+to\s+know\s+for|remember\s+for|waiting\s+for|until)\s*$`)
)

// AssessSpoilers separates what a resource covers (target) from what it potentially spoils.
// It conservatively defaults to SpoilerUnknown whenever later boundaries are unbounded or
// cross-medium/future spoilers are detected.
func AssessSpoilers(
	res domain.DiscoveredResource,
	target domain.TargetSpec,
	extraTargets []domain.TargetSpec,
	episodes []domain.EpisodeRecord,
	sub domain.Subcategory,
) SpoilerResult {
	combinedRaw := strings.TrimSpace(res.Title + " " + res.DescriptionExcerpt)
	norm := normalizeSpoilerText(combinedRaw)
	masked := maskNegatedSpoilers(norm)

	var evidence []domain.MatchSignal

	// 1. Source-material & leak cues make boundaries inherently unbounded in ExtrasDB v1.
	for _, p := range sourceMaterialSpoilerPatterns {
		if p.re.MatchString(masked) {
			reason := fmt.Sprintf("references %s outside aired show/movie boundary", p.label)
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "spoilers:source_material",
				Text:   reason,
				Weight: -0.60,
			})
			return unknownSpoiler(reason, 0.40, evidence)
		}
	}
	if leakRe.MatchString(masked) {
		reason := "references leaks or unverified pre-release material"
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:leaks",
			Text:   reason,
			Weight: -0.60,
		})
		return unknownSpoiler(reason, 0.35, evidence)
	}
	if spoilerAlertRe.MatchString(masked) {
		reason := "explicit spoiler alert without verified bounded scope"
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:alert",
			Text:   reason,
			Weight: -0.50,
		})
		return unknownSpoiler(reason, 0.45, evidence)
	}

	// 2. Movie target handling.
	if target.Scope == domain.TargetScopeMovie {
		return assessMovieSpoilers(masked, sub, evidence)
	}

	// 3. Global TV/series-wide and explicit future-episode/season uncertainty checks.
	if seriesWideRe.MatchString(masked) {
		reason := "series-wide recap or retrospective spoils all aired seasons"
		if sub == domain.SubcategoryBloopers || compilationRe.MatchString(masked) {
			reason = "compilation may contain scenes from the entire series"
		}
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:series_wide",
			Text:   reason,
			Weight: -0.55,
		})
		return unknownSpoiler(reason, 0.42, evidence)
	}

	if fullSpoilersRe.MatchString(masked) {
		reason := "full-spoilers warning without verified episode/season boundary"
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:full_spoilers",
			Text:   reason,
			Weight: -0.50,
		})
		return unknownSpoiler(reason, 0.45, evidence)
	}

	// Parse episode and season references cleanly.
	var defaultSeason *int
	if target.Season != nil {
		s := *target.Season
		defaultSeason = &s
	}
	epRefs, consumedEpSpans := extractEpisodeRefs(masked, defaultSeason)
	seasons := extractSeasonRefs(masked, consumedEpSpans)

	// Check explicit future-season theory/prediction cues (e.g. "season 3 theories").
	if reason, ok := detectFutureSeasonTheoryOrFuture(masked, target, sub, seasons); ok {
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:future_cue",
			Text:   reason,
			Weight: -0.55,
		})
		return unknownSpoiler(reason, 0.42, evidence)
	}

	// 4. Category-specific handling for bloopers/compilations and recaps.
	if sub == domain.SubcategoryBloopers || (compilationRe.MatchString(masked) && sub != domain.SubcategoryRecap) {
		return assessBlooperOrCompilationSpoilers(masked, target, extraTargets, episodes, epRefs, seasons, sub, evidence)
	}

	if sub == domain.SubcategoryRecap {
		return assessRecapSpoilers(masked, target, extraTargets, episodes, epRefs, seasons, evidence)
	}

	// 5. Series-scoped non-recap/non-blooper targets cannot be safely bounded unless strictly scoped.
	if target.Scope == domain.TargetScopeSeries {
		reason := "series-level resource without bounded season or episode spoiler boundary"
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:series_scope",
			Text:   reason,
			Weight: -0.50,
		})
		return unknownSpoiler(reason, 0.45, evidence)
	}

	// 6. Future episode / unbounded next-episode cues.
	if unboundedFutureRe.MatchString(masked) {
		reason := "discusses upcoming or unbounded future episodes"
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:unbounded_future",
			Text:   reason,
			Weight: -0.50,
		})
		return unknownSpoiler(reason, 0.42, evidence)
	}
	if sub == domain.SubcategoryTheory && whatHappensNextRe.MatchString(masked) {
		reason := "theory speculates about future episodes"
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:theory_future",
			Text:   reason,
			Weight: -0.50,
		})
		return unknownSpoiler(reason, 0.42, evidence)
	}

	// 7. Season-scoped non-recap/non-blooper targets.
	if target.Scope == domain.TargetScopeSeason {
		return assessSeasonTargetSpoilers(masked, target, extraTargets, episodes, seasons, sub, evidence)
	}

	// 8. Episode-scoped targets (breakdown, ending_explained, easter_eggs, theory, video_essay, etc.).
	if target.Scope == domain.TargetScopeEpisode {
		return assessEpisodeTargetSpoilers(res, masked, target, extraTargets, episodes, epRefs, seasons, sub, evidence)
	}

	reason := fmt.Sprintf("unsupported target scope %q for spoiler boundary", target.Scope)
	evidence = append(evidence, domain.MatchSignal{
		Stage:  "spoilers:unknown_scope",
		Text:   reason,
		Weight: -0.50,
	})
	return unknownSpoiler(reason, 0.40, evidence)
}

func assessMovieSpoilers(masked string, sub domain.Subcategory, evidence []domain.MatchSignal) SpoilerResult {
	if movieFranchiseRiskRe.MatchString(masked) {
		reason := "discusses sequel, series, or franchise spoilers beyond this movie"
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:movie_franchise",
			Text:   reason,
			Weight: -0.55,
		})
		return unknownSpoiler(reason, 0.42, evidence)
	}
	if sub == domain.SubcategoryTheory && (futureGeneralRe.MatchString(masked) || whatHappensNextRe.MatchString(masked)) {
		reason := "movie theory discusses future or sequel developments"
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:movie_theory",
			Text:   reason,
			Weight: -0.45,
		})
		return unknownSpoiler(reason, 0.48, evidence)
	}
	if sub == domain.SubcategoryEndingExplained && postCreditsRe.MatchString(masked) {
		if postCreditsFutureRe.MatchString(masked) {
			reason := "movie ending explanation discusses post-credits future or sequel setup"
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "spoilers:movie_post_credits",
				Text:   reason,
				Weight: -0.45,
			})
			return unknownSpoiler(reason, 0.48, evidence)
		}
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:movie_post_credits",
			Text:   "discusses movie post-credits scene; capped at through_movie with uncertainty note",
			Weight: 0.72,
		})
		return SpoilerResult{
			Spoilers: domain.SpoilerSpec{
				Status: domain.SpoilerThroughMovie,
			},
			Confidence:  0.72,
			Uncertainty: "discusses post-credits scene which may tease future installments",
			Evidence:    evidence,
		}
	}

	conf := 0.90
	if sub == domain.SubcategoryOther {
		conf = 0.80
	}
	evidence = append(evidence, domain.MatchSignal{
		Stage:  "spoilers:movie",
		Text:   "movie-scoped resource with no sequel/franchise/source-material cues",
		Weight: conf,
	})
	return SpoilerResult{
		Spoilers: domain.SpoilerSpec{
			Status: domain.SpoilerThroughMovie,
		},
		Confidence: conf,
		Evidence:   evidence,
	}
}

func assessBlooperOrCompilationSpoilers(
	masked string,
	target domain.TargetSpec,
	extraTargets []domain.TargetSpec,
	episodes []domain.EpisodeRecord,
	epRefs []episodeRef,
	seasons seasonMentions,
	sub domain.Subcategory,
	evidence []domain.MatchSignal,
) SpoilerResult {
	// Multiple seasons in extraTargets or text cannot be strictly scoped to one verified season.
	spoiledSeasons := uniquePositiveInts(seasons.Spoiled)
	if len(spoiledSeasons) > 1 || len(extraTargets) > 0 {
		reason := "compilation may contain scenes from multiple or all seasons"
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:compilation",
			Text:   reason,
			Weight: -0.55,
		})
		return unknownSpoiler(reason, 0.40, evidence)
	}

	// Strictly scoped to one episode?
	if target.Scope == domain.TargetScopeEpisode && target.Season != nil && target.Episode != nil &&
		!compilationRe.MatchString(masked) && len(spoiledSeasons) == 0 {
		for _, ref := range epRefs {
			if ref.HasExplicitSeason && ref.Season == *target.Season && ref.Episode == *target.Episode {
				if episodesContainEpisode(episodes, *target.Season, *target.Episode) {
					conf := 0.85
					evidence = append(evidence, domain.MatchSignal{
						Stage:  "spoilers:bloopers_episode",
						Text:   fmt.Sprintf("bloopers strictly scoped to verified S%02dE%02d", *target.Season, *target.Episode),
						Weight: conf,
					})
					return SpoilerResult{
						Spoilers: domain.SpoilerSpec{
							Status:  domain.SpoilerThroughEpisode,
							Season:  domain.IntPtr(*target.Season),
							Episode: domain.IntPtr(*target.Episode),
						},
						Confidence: conf,
						Evidence:   evidence,
					}
				}
			}
		}
	}

	// Strictly scoped to one verified season? (e.g., "Season 1 Bloopers")
	if len(spoiledSeasons) == 1 {
		s := spoiledSeasons[0]
		// Do not trust season scoping if the text ALSO says compilation without clearly tying to that season,
		// OR wait: "Season 1 Bloopers Compilation" IS strictly scoped to Season 1!
		// Ensure it doesn't contradict target season if target is a different season.
		if (target.Season == nil || *target.Season == s) && episodesContainSeason(episodes, s) {
			conf := 0.86
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "spoilers:bloopers_season",
				Text:   fmt.Sprintf("%s strictly scoped to verified season %d", sub, s),
				Weight: conf,
			})
			return SpoilerResult{
				Spoilers: domain.SpoilerSpec{
					Status: domain.SpoilerThroughSeason,
					Season: domain.IntPtr(s),
				},
				Confidence: conf,
				Evidence:   evidence,
			}
		}
	}

	reason := "compilation may contain scenes from the entire series"
	evidence = append(evidence, domain.MatchSignal{
		Stage:  "spoilers:compilation_unscoped",
		Text:   reason,
		Weight: -0.55,
	})
	return unknownSpoiler(reason, 0.40, evidence)
}

func assessRecapSpoilers(
	masked string,
	target domain.TargetSpec,
	extraTargets []domain.TargetSpec,
	episodes []domain.EpisodeRecord,
	epRefs []episodeRef,
	seasons seasonMentions,
	evidence []domain.MatchSignal,
) SpoilerResult {
	// Check if any extraTarget is series-wide.
	for _, et := range extraTargets {
		if et.Scope == domain.TargetScopeSeries {
			reason := "series-wide recap spoils all aired seasons"
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "spoilers:recap_series",
				Text:   reason,
				Weight: -0.55,
			})
			return unknownSpoiler(reason, 0.45, evidence)
		}
	}

	// Collect all explicitly spoiled seasons from text, target, and extraTargets.
	maxSeason := 0
	seasonCount := 0
	seenSeason := make(map[int]bool)
	addSeason := func(s int) {
		if s < 0 {
			return
		}
		if !seenSeason[s] {
			seenSeason[s] = true
			seasonCount++
		}
		if s > maxSeason {
			maxSeason = s
		}
	}

	for _, s := range seasons.Spoiled {
		addSeason(s)
	}
	if target.Scope == domain.TargetScopeSeason && target.Season != nil {
		addSeason(*target.Season)
	}
	for _, et := range extraTargets {
		if et.Season != nil {
			addSeason(*et.Season)
		}
	}

	// Check if this is purely a single-episode recap (and not a season recap).
	if target.Scope == domain.TargetScopeEpisode && target.Season != nil && target.Episode != nil && seasonCount == 0 {
		// Check whether episode mentions bump past target.
		maxS, maxE, hasExplicitMatch, unboundedReason := maxEpisodeCeiling(*target.Season, *target.Episode, epRefs, extraTargets, episodes, masked)
		if unboundedReason != "" {
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "spoilers:recap_unbounded",
				Text:   unboundedReason,
				Weight: -0.50,
			})
			return unknownSpoiler(unboundedReason, 0.45, evidence)
		}
		if maxS > *target.Season || (maxS == *target.Season && maxE > *target.Episode) {
			reason := fmt.Sprintf("episode recap references later episode S%02dE%02d beyond target S%02dE%02d", maxS, maxE, *target.Season, *target.Episode)
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "spoilers:recap_episode_bump",
				Text:   reason,
				Weight: 0.82,
			})
			return SpoilerResult{
				Spoilers: domain.SpoilerSpec{
					Status:  domain.SpoilerThroughEpisode,
					Season:  domain.IntPtr(maxS),
					Episode: domain.IntPtr(maxE),
				},
				Confidence:  0.82,
				Uncertainty: reason,
				Evidence:    evidence,
			}
		}

		conf := 0.78
		if hasExplicitMatch {
			conf = 0.89
		}
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:recap_episode",
			Text:   fmt.Sprintf("single-episode recap bounded to S%02dE%02d", *target.Season, *target.Episode),
			Weight: conf,
		})
		return SpoilerResult{
			Spoilers: domain.SpoilerSpec{
				Status:  domain.SpoilerThroughEpisode,
				Season:  domain.IntPtr(*target.Season),
				Episode: domain.IntPtr(*target.Episode),
			},
			Confidence: conf,
			Evidence:   evidence,
		}
	}

	// If target was an episode but text explicitly stated a season recap (e.g. "Season 2 Recap"),
	// include target season as minimum if needed.
	if target.Scope == domain.TargetScopeEpisode && target.Season != nil && seasonCount > 0 {
		addSeason(*target.Season)
	}

	// Series-scoped recap with no bounded season numbers -> unknown.
	if seasonCount == 0 {
		reason := "series-wide recap spoils all aired seasons"
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:recap_series",
			Text:   reason,
			Weight: -0.55,
		})
		return unknownSpoiler(reason, 0.45, evidence)
	}

	// If a season recap explicitly references an episode or unverified later season,
	// conservatively mark unknown rather than under-reporting the spoiler boundary.
	if len(episodes) > 0 {
		for _, s := range seasons.Spoiled {
			if !episodesContainSeason(episodes, s) {
				reason := fmt.Sprintf("recap references unverified or future season %d", s)
				evidence = append(evidence, domain.MatchSignal{
					Stage:  "spoilers:recap_unverified_season",
					Text:   reason,
					Weight: -0.50,
				})
				return unknownSpoiler(reason, 0.45, evidence)
			}
		}
	}
	for _, ref := range epRefs {
		if ref.HasExplicitSeason && ref.Season > maxSeason && !isPrepBeforeOffset(masked, ref.Start) {
			reason := fmt.Sprintf("recap references later episode S%02dE%02d beyond season %d", ref.Season, ref.Episode, maxSeason)
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "spoilers:recap_later_episode",
				Text:   reason,
				Weight: -0.50,
			})
			return unknownSpoiler(reason, 0.45, evidence)
		}
	}

	conf := 0.91
	if seasonCount > 1 {
		conf = 0.88
	} else if len(seasons.Spoiled) == 0 {
		conf = 0.84
	}
	evidence = append(evidence, domain.MatchSignal{
		Stage:  "spoilers:recap_season",
		Text:   fmt.Sprintf("season recap bounded through_season %d; ExtrasDB through= hides same-season recaps until Season %d", maxSeason, maxSeason+1),
		Weight: conf,
	})
	return SpoilerResult{
		Spoilers: domain.SpoilerSpec{
			Status: domain.SpoilerThroughSeason,
			Season: domain.IntPtr(maxSeason),
		},
		Confidence: conf,
		Evidence:   evidence,
	}
}

func assessSeasonTargetSpoilers(
	masked string,
	target domain.TargetSpec,
	extraTargets []domain.TargetSpec,
	episodes []domain.EpisodeRecord,
	seasons seasonMentions,
	sub domain.Subcategory,
	evidence []domain.MatchSignal,
) SpoilerResult {
	if target.Season == nil {
		reason := "missing season coordinate on season target"
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:missing_coord",
			Text:   reason,
			Weight: -0.50,
		})
		return unknownSpoiler(reason, 0.40, evidence)
	}

	maxSeason := *target.Season
	if len(episodes) > 0 && !episodesContainSeason(episodes, maxSeason) {
		reason := fmt.Sprintf("target season %d has no aired episodes in catalogue", maxSeason)
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:unverified_target_season",
			Text:   reason,
			Weight: -0.50,
		})
		return unknownSpoiler(reason, 0.42, evidence)
	}
	for _, et := range extraTargets {
		if et.Scope == domain.TargetScopeSeries {
			reason := "extra target covers entire series"
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "spoilers:extra_series",
				Text:   reason,
				Weight: -0.55,
			})
			return unknownSpoiler(reason, 0.42, evidence)
		}
		if et.Season != nil && *et.Season > maxSeason {
			maxSeason = *et.Season
		}
	}
	for _, s := range seasons.Spoiled {
		if s > maxSeason {
			if len(episodes) > 0 && !episodesContainSeason(episodes, s) {
				reason := fmt.Sprintf("mentions unverified later season %d", s)
				evidence = append(evidence, domain.MatchSignal{
					Stage:  "spoilers:unverified_season",
					Text:   reason,
					Weight: -0.50,
				})
				return unknownSpoiler(reason, 0.45, evidence)
			}
			maxSeason = s
		}
	}

	if sub == domain.SubcategoryTheory {
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:season_theory",
			Text:   fmt.Sprintf("season %d theory capped conservatively with uncertainty note", maxSeason),
			Weight: 0.70,
		})
		return SpoilerResult{
			Spoilers: domain.SpoilerSpec{
				Status: domain.SpoilerThroughSeason,
				Season: domain.IntPtr(maxSeason),
			},
			Confidence:  0.70,
			Uncertainty: "fan theory may include speculation beyond aired season",
			Evidence:    evidence,
		}
	}

	conf := 0.86
	if sub == domain.SubcategoryTrailer || sub == domain.SubcategoryTeaser {
		conf = 0.74
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:season_promo",
			Text:   fmt.Sprintf("season %d promo capped at through_season %d", maxSeason, maxSeason),
			Weight: conf,
		})
		return SpoilerResult{
			Spoilers: domain.SpoilerSpec{
				Status: domain.SpoilerThroughSeason,
				Season: domain.IntPtr(maxSeason),
			},
			Confidence:  conf,
			Uncertainty: "promotional trailer or teaser may include out-of-context season scenes",
			Evidence:    evidence,
		}
	}

	evidence = append(evidence, domain.MatchSignal{
		Stage:  "spoilers:season",
		Text:   fmt.Sprintf("season-scoped resource bounded through_season %d", maxSeason),
		Weight: conf,
	})
	return SpoilerResult{
		Spoilers: domain.SpoilerSpec{
			Status: domain.SpoilerThroughSeason,
			Season: domain.IntPtr(maxSeason),
		},
		Confidence: conf,
		Evidence:   evidence,
	}
}

func assessEpisodeTargetSpoilers(
	res domain.DiscoveredResource,
	masked string,
	target domain.TargetSpec,
	extraTargets []domain.TargetSpec,
	episodes []domain.EpisodeRecord,
	epRefs []episodeRef,
	seasons seasonMentions,
	sub domain.Subcategory,
	evidence []domain.MatchSignal,
) SpoilerResult {
	if target.Season == nil || target.Episode == nil {
		reason := "missing season or episode coordinate on episode target"
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:missing_coord",
			Text:   reason,
			Weight: -0.50,
		})
		return unknownSpoiler(reason, 0.40, evidence)
	}

	baseS := *target.Season
	baseE := *target.Episode

	// If extraTargets or explicit text explicitly indicates a whole-season scope >= baseS.
	for _, et := range extraTargets {
		if et.Scope == domain.TargetScopeSeries {
			reason := "extra target covers entire series"
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "spoilers:extra_series",
				Text:   reason,
				Weight: -0.55,
			})
			return unknownSpoiler(reason, 0.42, evidence)
		}
		if et.Scope == domain.TargetScopeSeason && et.Season != nil && *et.Season >= baseS {
			reason := fmt.Sprintf("extra target covers full season %d beyond episode S%02dE%02d", *et.Season, baseS, baseE)
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "spoilers:extra_season",
				Text:   reason,
				Weight: 0.84,
			})
			return SpoilerResult{
				Spoilers: domain.SpoilerSpec{
					Status: domain.SpoilerThroughSeason,
					Season: domain.IntPtr(*et.Season),
				},
				Confidence:  0.84,
				Uncertainty: reason,
				Evidence:    evidence,
			}
		}
	}

	// Check explicit full-season phrases in text (e.g., "full season 2").
	if m := fullSeasonPhraseRe.FindStringSubmatch(masked); len(m) > 0 {
		s := baseS
		for _, grp := range m[1:] {
			if grp != "" {
				if parsed, err := strconv.Atoi(grp); err == nil {
					s = parsed
				}
			}
		}
		if s >= baseS {
			reason := fmt.Sprintf("discusses full season %d beyond single episode target", s)
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "spoilers:full_season",
				Text:   reason,
				Weight: 0.84,
			})
			return SpoilerResult{
				Spoilers: domain.SpoilerSpec{
					Status: domain.SpoilerThroughSeason,
					Season: domain.IntPtr(s),
				},
				Confidence:  0.84,
				Uncertainty: reason,
				Evidence:    evidence,
			}
		}
	}

	// Check later whole-season mentions (e.g. "also spoils season 3").
	for _, s := range seasons.Spoiled {
		if s > baseS {
			if len(episodes) > 0 && episodesContainSeason(episodes, s) {
				reason := fmt.Sprintf("references later season %d beyond target S%02dE%02d", s, baseS, baseE)
				evidence = append(evidence, domain.MatchSignal{
					Stage:  "spoilers:later_season",
					Text:   reason,
					Weight: 0.80,
				})
				return SpoilerResult{
					Spoilers: domain.SpoilerSpec{
						Status: domain.SpoilerThroughSeason,
						Season: domain.IntPtr(s),
					},
					Confidence:  0.80,
					Uncertainty: reason,
					Evidence:    evidence,
				}
			}
			reason := fmt.Sprintf("references later or unverified season %d", s)
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "spoilers:unverified_season",
				Text:   reason,
				Weight: -0.50,
			})
			return unknownSpoiler(reason, 0.42, evidence)
		}
	}

	// Check post-credits uncertainty on analytical TV episode coverage.
	if (sub == domain.SubcategoryEndingExplained ||
		sub == domain.SubcategoryBreakdown ||
		sub == domain.SubcategoryTheory ||
		sub == domain.SubcategoryEasterEggs ||
		sub == domain.SubcategoryVideoEssay) && postCreditsRe.MatchString(masked) {
		if postCreditsFutureRe.MatchString(masked) {
			reason := "ending explanation discusses post-credits future setup or theories"
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "spoilers:post_credits_future",
				Text:   reason,
				Weight: -0.50,
			})
			return unknownSpoiler(reason, 0.45, evidence)
		}
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:post_credits",
			Text:   "discusses post-credits scene; verify no future-season spoilers",
			Weight: 0.70,
		})
		return SpoilerResult{
			Spoilers: domain.SpoilerSpec{
				Status:  domain.SpoilerThroughEpisode,
				Season:  domain.IntPtr(baseS),
				Episode: domain.IntPtr(baseE),
			},
			Confidence:  0.70,
			Uncertainty: "discusses post-credits scene which may reference future plot setup",
			Evidence:    evidence,
		}
	}

	// Compute ceiling from explicit episode mentions, extraTargets, and finale phrases.
	maxS, maxE, hasExplicitTargetMention, unboundedReason := maxEpisodeCeiling(baseS, baseE, epRefs, extraTargets, episodes, masked)
	if unboundedReason != "" {
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:unbounded_episode",
			Text:   unboundedReason,
			Weight: -0.50,
		})
		return unknownSpoiler(unboundedReason, 0.45, evidence)
	}

	// Check finale wording when episodes do not confirm finale count.
	if finaleMentionRe.MatchString(masked) && !finaleTargetsEarlierSeason(masked, baseS) {
		if finEp, ok := seasonFinaleEpisode(episodes, baseS); ok {
			if finEp > maxE {
				maxS = baseS
				maxE = finEp
			}
		} else if explicitSpoilFinaleRe.MatchString(masked) {
			reason := "mentions finale spoilers without bounded season episode count"
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "spoilers:unbounded_finale",
				Text:   reason,
				Weight: -0.50,
			})
			return unknownSpoiler(reason, 0.45, evidence)
		} else if !hasExplicitTargetMention {
			// Cannot verify which episode number is the finale from episodes; cap conservatively at through_season.
			reason := fmt.Sprintf("finale reference without confirmed episode count; conservatively bounded to season %d", baseS)
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "spoilers:unconfirmed_finale",
				Text:   reason,
				Weight: 0.76,
			})
			return SpoilerResult{
				Spoilers: domain.SpoilerSpec{
					Status: domain.SpoilerThroughSeason,
					Season: domain.IntPtr(baseS),
				},
				Confidence:  0.76,
				Uncertainty: reason,
				Evidence:    evidence,
			}
		}
	}

	// Check publication date against episode air date (allow 48h window for timezone/evening drops).
	preAir := false
	if epRec, ok := findEpisodeRecord(episodes, maxS, maxE); ok && epRec.AirDate != "" && res.PublishedAt != "" {
		if pubTime, okPub := parseFlexibleTime(res.PublishedAt); okPub {
			if airTime, okAir := parseFlexibleTime(epRec.AirDate); okAir {
				if pubTime.Before(airTime.Add(-48 * time.Hour)) {
					preAir = true
				}
			}
		}
	}
	if preAir {
		if sub == domain.SubcategoryTheory {
			reason := fmt.Sprintf("theory published before S%02dE%02d air date", maxS, maxE)
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "spoilers:pre_air_theory",
				Text:   reason,
				Weight: -0.50,
			})
			return unknownSpoiler(reason, 0.42, evidence)
		}
		reason := fmt.Sprintf("published more than 48h before S%02dE%02d air date", maxS, maxE)
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:pre_air",
			Text:   reason,
			Weight: 0.68,
		})
		return SpoilerResult{
			Spoilers: domain.SpoilerSpec{
				Status:  domain.SpoilerThroughEpisode,
				Season:  domain.IntPtr(maxS),
				Episode: domain.IntPtr(maxE),
			},
			Confidence:  0.68,
			Uncertainty: reason,
			Evidence:    evidence,
		}
	}

	// Ceiling raised past target episode?
	if maxS > baseS || (maxS == baseS && maxE > baseE) {
		note := fmt.Sprintf("resource target is S%02dE%02d but discusses/spoils S%02dE%02d", baseS, baseE, maxS, maxE)
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:later_episode",
			Text:   note,
			Weight: 0.82,
		})
		return SpoilerResult{
			Spoilers: domain.SpoilerSpec{
				Status:  domain.SpoilerThroughEpisode,
				Season:  domain.IntPtr(maxS),
				Episode: domain.IntPtr(maxE),
			},
			Confidence:  0.82,
			Uncertainty: note,
			Evidence:    evidence,
		}
	}

	if sub == domain.SubcategoryTheory {
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:episode_theory",
			Text:   fmt.Sprintf("episode theory scoped to S%02dE%02d without future cues", baseS, baseE),
			Weight: 0.72,
		})
		return SpoilerResult{
			Spoilers: domain.SpoilerSpec{
				Status:  domain.SpoilerThroughEpisode,
				Season:  domain.IntPtr(baseS),
				Episode: domain.IntPtr(baseE),
			},
			Confidence:  0.72,
			Uncertainty: "fan theory may include speculation beyond aired episode",
			Evidence:    evidence,
		}
	}

	// Standard single-episode breakdown / ending_explained / easter_eggs / video_essay / etc.
	conf := 0.78
	if hasExplicitTargetMention {
		conf = 0.90
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:episode_explicit",
			Text:   fmt.Sprintf("explicitly scoped to S%02dE%02d with no later-episode cues", baseS, baseE),
			Weight: conf,
		})
	} else if epRec, ok := findEpisodeRecord(episodes, baseS, baseE); ok && epRec.Title != "" &&
		strings.Contains(masked, normalizeSpoilerText(epRec.Title)) {
		conf = 0.84
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:episode_title",
			Text:   fmt.Sprintf("matched episode title %q for S%02dE%02d with no later-episode cues", epRec.Title, baseS, baseE),
			Weight: conf,
		})
	} else {
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "spoilers:episode_implicit",
			Text:   fmt.Sprintf("implicitly scoped to target S%02dE%02d without explicit episode tag in text", baseS, baseE),
			Weight: conf,
		})
	}

	return SpoilerResult{
		Spoilers: domain.SpoilerSpec{
			Status:  domain.SpoilerThroughEpisode,
			Season:  domain.IntPtr(baseS),
			Episode: domain.IntPtr(baseE),
		},
		Confidence: clampConfidence(conf),
		Evidence:   evidence,
	}
}

func detectFutureSeasonTheoryOrFuture(
	masked string,
	target domain.TargetSpec,
	sub domain.Subcategory,
	seasons seasonMentions,
) (string, bool) {
	targetSeason := 0
	if target.Season != nil {
		targetSeason = *target.Season
	}

	if nextSeasonRe.MatchString(masked) {
		return "references next or future season speculation", true
	}
	if futureOfShowRe.MatchString(masked) {
		return "discusses future or unbounded post-season trajectory", true
	}

	for _, idx := range partInstallmentRe.FindAllStringSubmatchIndex(masked, -1) {
		r1, r2 := "", ""
		if idx[2] >= 0 && idx[3] >= 0 {
			r1 = masked[idx[2]:idx[3]]
		}
		if idx[4] >= 0 && idx[5] >= 0 {
			r2 = masked[idx[4]:idx[5]]
		}
		partNum := parsePartNumber(r1, r2)
		if partNum <= 0 {
			continue
		}
		winStart := idx[0] - 20
		if winStart < 0 {
			winStart = 0
		}
		if seasonPartContextRe.MatchString(masked[winStart:idx[1]]) {
			continue
		}
		if targetSeason > 0 && partNum > targetSeason {
			return fmt.Sprintf("references future installment Part %d beyond season %d", partNum, targetSeason), true
		}
		if partNum >= 3 {
			return fmt.Sprintf("references future installment Part %d", partNum), true
		}
	}

	if m := seasonTheoryRe.FindStringSubmatch(masked); len(m) > 0 {
		s := 0
		for _, g := range m[1:] {
			if g != "" {
				if parsed, err := strconv.Atoi(g); err == nil {
					s = parsed
				}
			}
		}
		if s == 0 || s > targetSeason || sub == domain.SubcategoryEndingExplained || sub == domain.SubcategoryTheory {
			return fmt.Sprintf("discusses season %d theories or predictions", s), true
		}
	}

	if (sub == domain.SubcategoryEndingExplained || sub == domain.SubcategoryTheory) && futureGeneralRe.MatchString(masked) {
		return "ending explanation or theory references future events", true
	}

	// If text has "theory/prediction" together with a spoiled season > targetSeason.
	if (sub == domain.SubcategoryTheory || sub == domain.SubcategoryEndingExplained) && targetSeason > 0 {
		for _, s := range seasons.Spoiled {
			if s > targetSeason {
				return fmt.Sprintf("references season %d beyond target season %d", s, targetSeason), true
			}
		}
	}

	return "", false
}

func parsePartNumber(roman, digit string) int {
	switch strings.ToLower(roman) {
	case "ii":
		return 2
	case "iii":
		return 3
	case "iv":
		return 4
	case "v":
		return 5
	case "vi":
		return 6
	}
	if digit != "" {
		if n, err := strconv.Atoi(digit); err == nil {
			return n
		}
	}
	return 0
}

func maxEpisodeCeiling(
	baseS int,
	baseE int,
	epRefs []episodeRef,
	extraTargets []domain.TargetSpec,
	episodes []domain.EpisodeRecord,
	masked string,
) (maxS int, maxE int, hasExplicitTargetMention bool, unboundedReason string) {
	maxS, maxE = baseS, baseE

	for _, et := range extraTargets {
		if et.Scope == domain.TargetScopeEpisode && et.Season != nil && et.Episode != nil {
			if *et.Season > maxS || (*et.Season == maxS && *et.Episode > maxE) {
				maxS = *et.Season
				maxE = *et.Episode
			}
		}
	}

	for _, ref := range epRefs {
		if ref.Season == baseS && ref.Episode == baseE {
			if ref.HasExplicitSeason || baseS == 1 || countDistinctSeasons(episodes) <= 1 {
				hasExplicitTargetMention = true
			} else if !hasExplicitTargetMention {
				// Standalone "Episode E" on a multi-season show still confirms the episode number.
				hasExplicitTargetMention = true
			}
		}
		if ref.Season > maxS || (ref.Season == maxS && ref.Episode > maxE) {
			if ref.Season > baseS && len(episodes) > 0 && !episodesContainSeason(episodes, ref.Season) {
				return 0, 0, hasExplicitTargetMention, fmt.Sprintf("mentions unverified or future season %d episode %d", ref.Season, ref.Episode)
			}
			// Verify the mentioned later episode does not exceed a known complete season count.
			if finEp, ok := seasonFinaleEpisode(episodes, ref.Season); ok && ref.Episode > finEp {
				return 0, 0, hasExplicitTargetMention, fmt.Sprintf("mentions S%02dE%02d exceeding season %d episode count %d", ref.Season, ref.Episode, ref.Season, finEp)
			}
			maxS = ref.Season
			maxE = ref.Episode
		}
	}

	if leadingIntoFinaleRe.MatchString(masked) && !finaleTargetsEarlierSeason(masked, baseS) {
		finEp, ok := seasonFinaleEpisode(episodes, baseS)
		if !ok {
			return 0, 0, hasExplicitTargetMention, "mentions leading into finale without bounded season episode count"
		}
		if finEp > maxE {
			maxS = baseS
			maxE = finEp
		}
	}

	return maxS, maxE, hasExplicitTargetMention, ""
}

func extractEpisodeRefs(masked string, defaultSeason *int) ([]episodeRef, [][2]int) {
	var refs []episodeRef
	var spans [][2]int

	addSpan := func(start, end int) {
		spans = append(spans, [2]int{start, end})
	}
	overlaps := func(start, end int) bool {
		for _, sp := range spans {
			if start < sp[1] && end > sp[0] {
				return true
			}
		}
		return false
	}

	appendRange := func(season int, e1Str, e2Str string, explicitSeason bool, start, end int) {
		e1, err := strconv.Atoi(e1Str)
		if err != nil || e1 < 1 {
			return
		}
		refs = append(refs, episodeRef{
			Season:            season,
			Episode:           e1,
			HasExplicitSeason: explicitSeason,
			Start:             start,
			End:               end,
		})
		if e2Str != "" {
			if e2, err2 := strconv.Atoi(e2Str); err2 == nil && e2 >= e1 && e2-e1 <= 50 {
				for e := e1 + 1; e <= e2; e++ {
					refs = append(refs, episodeRef{
						Season:            season,
						Episode:           e,
						HasExplicitSeason: explicitSeason,
						Start:             start,
						End:               end,
					})
				}
			}
		}
	}

	for _, idx := range seCompactRe.FindAllStringSubmatchIndex(masked, -1) {
		s, err := strconv.Atoi(masked[idx[2]:idx[3]])
		if err != nil {
			continue
		}
		e2 := ""
		if idx[6] >= 0 && idx[7] >= 0 {
			e2 = masked[idx[6]:idx[7]]
		}
		appendRange(s, masked[idx[4]:idx[5]], e2, true, idx[0], idx[1])
		addSpan(idx[0], idx[1])
	}

	for _, idx := range seWordsRe.FindAllStringSubmatchIndex(masked, -1) {
		if overlaps(idx[0], idx[1]) {
			continue
		}
		s, err := strconv.Atoi(masked[idx[2]:idx[3]])
		if err != nil {
			continue
		}
		e2 := ""
		if idx[6] >= 0 && idx[7] >= 0 {
			e2 = masked[idx[6]:idx[7]]
		}
		appendRange(s, masked[idx[4]:idx[5]], e2, true, idx[0], idx[1])
		addSpan(idx[0], idx[1])
	}

	for _, idx := range seCrossRe.FindAllStringSubmatchIndex(masked, -1) {
		if overlaps(idx[0], idx[1]) {
			continue
		}
		s, err := strconv.Atoi(masked[idx[2]:idx[3]])
		if err != nil {
			continue
		}
		appendRange(s, masked[idx[4]:idx[5]], "", true, idx[0], idx[1])
		addSpan(idx[0], idx[1])
	}

	if defaultSeason != nil {
		for _, idx := range epOnlyRe.FindAllStringSubmatchIndex(masked, -1) {
			if overlaps(idx[0], idx[1]) {
				continue
			}
			e2 := ""
			if idx[4] >= 0 && idx[5] >= 0 {
				e2 = masked[idx[4]:idx[5]]
			}
			appendRange(*defaultSeason, masked[idx[2]:idx[3]], e2, false, idx[0], idx[1])
			addSpan(idx[0], idx[1])
		}
	}

	return refs, spans
}

func extractSeasonRefs(masked string, consumedSpans [][2]int) seasonMentions {
	var out seasonMentions
	spans := append([][2]int(nil), consumedSpans...)

	overlaps := func(start, end int) bool {
		for _, sp := range spans {
			if start < sp[1] && end > sp[0] {
				return true
			}
		}
		return false
	}
	isPrepContext := func(start int) bool {
		return isPrepBeforeOffset(masked, start)
	}
	record := func(start, end int, nums []int) {
		spans = append(spans, [2]int{start, end})
		if isPrepContext(start) {
			out.PrepBefore = append(out.PrepBefore, nums...)
			return
		}
		out.Spoiled = append(out.Spoiled, nums...)
	}

	for _, idx := range seasonRange.FindAllStringSubmatchIndex(masked, -1) {
		if overlaps(idx[0], idx[1]) {
			continue
		}
		s1, err1 := strconv.Atoi(masked[idx[2]:idx[3]])
		s2, err2 := strconv.Atoi(masked[idx[4]:idx[5]])
		if err1 != nil || err2 != nil || s2 < s1 || s2-s1 > 30 {
			continue
		}
		var nums []int
		for s := s1; s <= s2; s++ {
			nums = append(nums, s)
		}
		record(idx[0], idx[1], nums)
	}

	for _, idx := range seasonListRe.FindAllStringSubmatchIndex(masked, -1) {
		if overlaps(idx[0], idx[1]) {
			continue
		}
		var nums []int
		for _, pair := range [][2]int{{idx[2], idx[3]}, {idx[4], idx[5]}, {idx[6], idx[7]}} {
			if pair[0] >= 0 && pair[1] >= 0 {
				if s, err := strconv.Atoi(masked[pair[0]:pair[1]]); err == nil {
					nums = append(nums, s)
				}
			}
		}
		if len(nums) > 0 {
			record(idx[0], idx[1], nums)
		}
	}

	for _, idx := range sShortRange.FindAllStringSubmatchIndex(masked, -1) {
		if overlaps(idx[0], idx[1]) {
			continue
		}
		s1, err1 := strconv.Atoi(masked[idx[2]:idx[3]])
		s2, err2 := strconv.Atoi(masked[idx[4]:idx[5]])
		if err1 != nil || err2 != nil || s2 < s1 || s2-s1 > 30 {
			continue
		}
		var nums []int
		for s := s1; s <= s2; s++ {
			nums = append(nums, s)
		}
		record(idx[0], idx[1], nums)
	}

	for _, idx := range seasonOnlyRe.FindAllStringSubmatchIndex(masked, -1) {
		if overlaps(idx[0], idx[1]) {
			continue
		}
		var raw string
		if idx[2] >= 0 && idx[3] >= 0 {
			raw = masked[idx[2]:idx[3]]
		} else if idx[4] >= 0 && idx[5] >= 0 {
			raw = masked[idx[4]:idx[5]]
		}
		if s, err := strconv.Atoi(raw); err == nil {
			record(idx[0], idx[1], []int{s})
		}
	}

	return out
}

func finaleTargetsEarlierSeason(masked string, targetSeason int) bool {
	matches := finaleMentionRe.FindAllStringSubmatch(masked, -1)
	if len(matches) == 0 {
		return false
	}
	sawCurrentOrGeneric := false
	sawEarlier := false
	for _, m := range matches {
		if len(m) > 2 && m[2] != "" {
			if s, err := strconv.Atoi(m[2]); err == nil && s < targetSeason {
				sawEarlier = true
				continue
			}
		}
		sawCurrentOrGeneric = true
	}
	return sawEarlier && !sawCurrentOrGeneric
}

func seasonFinaleEpisode(episodes []domain.EpisodeRecord, season int) (int, bool) {
	for _, ep := range episodes {
		if ep.IsSeasonRecord && ep.SeasonNumber == season && ep.IsComplete && ep.EpisodeCount > 0 {
			return ep.EpisodeCount, true
		}
	}
	return 0, false
}

func findEpisodeRecord(episodes []domain.EpisodeRecord, season, episode int) (domain.EpisodeRecord, bool) {
	for _, ep := range episodes {
		if !ep.IsSeasonRecord && !ep.IsSpecial && ep.SeasonNumber == season && ep.EpisodeNumber == episode {
			return ep, true
		}
	}
	return domain.EpisodeRecord{}, false
}

func episodesContainSeason(episodes []domain.EpisodeRecord, season int) bool {
	if len(episodes) == 0 {
		return true
	}
	for _, ep := range episodes {
		if ep.SeasonNumber == season {
			return true
		}
	}
	return false
}

func episodesContainEpisode(episodes []domain.EpisodeRecord, season, episode int) bool {
	if len(episodes) == 0 {
		return true
	}
	_, ok := findEpisodeRecord(episodes, season, episode)
	return ok
}

func countDistinctSeasons(episodes []domain.EpisodeRecord) int {
	seen := make(map[int]bool)
	for _, ep := range episodes {
		if !ep.IsSpecial && ep.SeasonNumber > 0 {
			seen[ep.SeasonNumber] = true
		}
	}
	return len(seen)
}

func uniquePositiveInts(in []int) []int {
	seen := make(map[int]bool)
	var out []int
	for _, v := range in {
		if v >= 0 && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func normalizeSpoilerText(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	replacer := strings.NewReplacer(
		"\u2018", "'",
		"\u2019", "'",
		"\u201c", `"`,
		"\u201d", `"`,
		"\u2013", "-",
		"\u2014", "-",
	)
	cleaned := strings.ToLower(replacer.Replace(text))
	words := strings.Fields(cleaned)
	wordNums := map[string]string{
		"one": "1", "two": "2", "three": "3", "four": "4", "five": "5",
		"six": "6", "seven": "7", "eight": "8", "nine": "9", "ten": "10",
		"eleven": "11", "twelve": "12", "thirteen": "13", "fourteen": "14", "fifteen": "15",
		"sixteen": "16", "seventeen": "17", "eighteen": "18", "nineteen": "19", "twenty": "20",
	}
	for i, w := range words {
		stripped := strings.TrimRight(w, ".,:;!?)]")
		suffix := w[len(stripped):]
		if rep, ok := wordNums[stripped]; ok {
			words[i] = rep + suffix
		}
	}
	return strings.Join(words, " ")
}

func maskNegatedSpoilers(norm string) string {
	if norm == "" {
		return ""
	}
	return strings.Join(strings.Fields(negatedSpoilerRe.ReplaceAllString(norm, " ")), " ")
}

func parseFlexibleTime(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func isPrepBeforeOffset(masked string, start int) bool {
	winStart := start - 40
	if winStart < 0 {
		winStart = 0
	}
	prefix := strings.TrimSpace(masked[winStart:start])
	prefix = strings.TrimRight(prefix, "([:- ")
	return prepPrefixRe.MatchString(prefix)
}

func unknownSpoiler(uncertainty string, conf float64, evidence []domain.MatchSignal) SpoilerResult {
	return SpoilerResult{
		Spoilers: domain.SpoilerSpec{
			Status: domain.SpoilerUnknown,
		},
		Confidence:  math.Round(conf*1000) / 1000,
		Uncertainty: uncertainty,
		Evidence:    evidence,
	}
}
