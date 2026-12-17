package classify

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/applifted/extrasdb-indexer/internal/domain"
)

const (
	// PolicyV1Strict keeps unsupported ExtrasDB v1 categories marked deferred_v1=true
	// with a local ExtrasCategoryBreakdown fallback instead of mislabeling them.
	PolicyV1Strict = "v1_strict"

	// PolicyMapAllCompatible maps compatible behind-the-scenes production subcategories
	// into ExtrasDB v1's breakdown category while keeping trailers/teasers/interviews/other deferred.
	PolicyMapAllCompatible = "map_all_compatible"
)

// ClassResult holds deterministic granular classification, ExtrasDB v1 reconciliation,
// calibrated confidence, and explainable evidence signals.
type ClassResult struct {
	Subcategory        domain.Subcategory
	ExtrasDBCategory   domain.ExtrasDBCategory
	DeferredV1         bool
	CategoryConfidence float64
	Evidence           []domain.MatchSignal
}

type classPattern struct {
	label  string
	re     *regexp.Regexp
	weight float64
}

type classRule struct {
	subcategory domain.Subcategory
	patterns    []classPattern
}

var (
	// Known show/movie titles containing category keywords so they do not trigger false matches.
	titleStopPhrases = []*regexp.Regexp{
		regexp.MustCompile(`\binterview with the vampire\b`),
		regexp.MustCompile(`\bthe big bang theory\b`),
		regexp.MustCompile(`\bbig bang theory\b`),
		regexp.MustCompile(`\btheory of everything\b`),
		regexp.MustCompile(`\btrailer park boys\b`),
	}

	classificationRules = []classRule{
		{
			subcategory: domain.SubcategoryEndingExplained,
			patterns: []classPattern{
				{label: "ending explained", re: regexp.MustCompile(`\bending explained\b`), weight: 0.96},
				{label: "finale explained", re: regexp.MustCompile(`\bfinale explained\b`), weight: 0.95},
				{label: "ending meaning", re: regexp.MustCompile(`\bending meaning\b`), weight: 0.93},
				{label: "ending breakdown", re: regexp.MustCompile(`\bending breakdown\b`), weight: 0.94},
				{label: "post-credits explained", re: regexp.MustCompile(`\bpost[\s-]?credits(?:\s+scenes?)?\s+explained\b`), weight: 0.94},
			},
		},
		{
			subcategory: domain.SubcategoryEasterEggs,
			patterns: []classPattern{
				{label: "easter eggs", re: regexp.MustCompile(`\beaster eggs?\b`), weight: 0.95},
				{label: "everything you missed", re: regexp.MustCompile(`\beverything you missed\b`), weight: 0.94},
				{label: "what you missed", re: regexp.MustCompile(`\bwhat you missed\b`), weight: 0.93},
				{label: "things you missed", re: regexp.MustCompile(`\bthings you missed\b`), weight: 0.93},
				{label: "details you missed", re: regexp.MustCompile(`\bdetails you missed\b`), weight: 0.93},
				{label: "secrets you missed", re: regexp.MustCompile(`\bsecrets you missed\b`), weight: 0.92},
				{label: "references you missed", re: regexp.MustCompile(`\breferences you missed\b`), weight: 0.92},
				{label: "missed details", re: regexp.MustCompile(`\bmissed details\b`), weight: 0.91},
				{label: "hidden details", re: regexp.MustCompile(`\bhidden details\b`), weight: 0.90},
			},
		},
		{
			subcategory: domain.SubcategoryBloopers,
			patterns: []classPattern{
				{label: "gag reel", re: regexp.MustCompile(`\bgag reel\b`), weight: 0.96},
				{label: "blooper reel", re: regexp.MustCompile(`\bblooper reel\b`), weight: 0.96},
				{label: "bloopers", re: regexp.MustCompile(`\bbloopers?\b`), weight: 0.94},
				{label: "outtakes", re: regexp.MustCompile(`\bouttakes?\b`), weight: 0.91},
			},
		},
		{
			subcategory: domain.SubcategoryDeletedScenes,
			patterns: []classPattern{
				{label: "deleted scenes", re: regexp.MustCompile(`\bdeleted scenes?\b`), weight: 0.96},
				{label: "extended scenes", re: regexp.MustCompile(`\bextended scenes?\b`), weight: 0.92},
				{label: "alternate ending", re: regexp.MustCompile(`\balternat(?:e|ive) ending\b`), weight: 0.93},
				{label: "cut scenes", re: regexp.MustCompile(`\bcut scenes?\b`), weight: 0.90},
			},
		},
		{
			subcategory: domain.SubcategoryMakingOf,
			patterns: []classPattern{
				{label: "the making of", re: regexp.MustCompile(`\bthe making of\b`), weight: 0.95},
				{label: "making of", re: regexp.MustCompile(`\bmaking of\b`), weight: 0.94},
				{label: "how it was made", re: regexp.MustCompile(`\bhow (?:it|they|we) (?:was|were) made\b|\bhow they made\b`), weight: 0.91},
			},
		},
		{
			subcategory: domain.SubcategoryBehindTheScenes,
			patterns: []classPattern{
				{label: "behind the scenes", re: regexp.MustCompile(`\bbehind[\s-]the[\s-]scenes\b`), weight: 0.95},
				{label: "bts", re: regexp.MustCompile(`\bbts\b`), weight: 0.91},
				{label: "set tour", re: regexp.MustCompile(`\bset tour\b|\bon the set\b`), weight: 0.89},
			},
		},
		{
			subcategory: domain.SubcategoryInterview,
			patterns: []classPattern{
				{label: "cast q&a", re: regexp.MustCompile(`\b(?:cast|creator|director|showrunner)\s+q\s*&\s*a\b`), weight: 0.95},
				{label: "q&a", re: regexp.MustCompile(`\bq\s*&\s*a\b`), weight: 0.92},
				{label: "cast interview", re: regexp.MustCompile(`\b(?:cast|creator|director|exclusive)\s+interviews?\b`), weight: 0.95},
				{label: "interview", re: regexp.MustCompile(`\binterviews?\b`), weight: 0.92},
				{label: "roundtable", re: regexp.MustCompile(`\broundtable\b|\bpress junket\b|\bactors on actors\b`), weight: 0.90},
			},
		},
		{
			subcategory: domain.SubcategoryVideoEssay,
			patterns: []classPattern{
				{label: "video essay", re: regexp.MustCompile(`\bvideo essay\b`), weight: 0.96},
				{label: "character study", re: regexp.MustCompile(`\bcharacter study\b`), weight: 0.93},
				{label: "character/thematic analysis", re: regexp.MustCompile(`\b(?:character|thematic|cinematography|philosophical)\s+analysis\b`), weight: 0.93},
				{label: "truth about essay", re: regexp.MustCompile(`\b(?:(?:dark|hidden|real)\s+)?truth about\b`), weight: 0.88},
				{label: "essay", re: regexp.MustCompile(`\bessay\b`), weight: 0.90},
			},
		},
		{
			subcategory: domain.SubcategoryRecap,
			patterns: []classPattern{
				{label: "recap", re: regexp.MustCompile(`\brecap(?:s|ped)?\b`), weight: 0.94},
				{label: "previously on", re: regexp.MustCompile(`\bpreviously on\b`), weight: 0.92},
				{label: "story so far", re: regexp.MustCompile(`\bstory so far\b`), weight: 0.91},
				{label: "everything you need to know", re: regexp.MustCompile(`\beverything you need to know\b|\beverything to remember\b`), weight: 0.91},
				{label: "catch up", re: regexp.MustCompile(`\bcatch[\s-]up\b`), weight: 0.89},
			},
		},
		{
			subcategory: domain.SubcategoryTheory,
			patterns: []classPattern{
				{label: "fan theory", re: regexp.MustCompile(`\bfan theor(?:y|ies)\b`), weight: 0.95},
			},
		},
		{
			subcategory: domain.SubcategoryBreakdown,
			patterns: []classPattern{
				{label: "breakdown", re: regexp.MustCompile(`\bbreakdowns?\b|\bbreak down\b`), weight: 0.94},
				{label: "scene by scene", re: regexp.MustCompile(`\bscene[\s-]by[\s-]scene\b|\bframe[\s-]by[\s-]frame\b`), weight: 0.92},
				{label: "deep dive", re: regexp.MustCompile(`\bdeep dive\b`), weight: 0.90},
				{label: "spoiler review", re: regexp.MustCompile(`\bspoiler (?:review|discussion)\b`), weight: 0.90},
				{label: "episode review", re: regexp.MustCompile(`\bepisode review\b`), weight: 0.89},
				{label: "explained", re: regexp.MustCompile(`\bexplained\b`), weight: 0.88},
			},
		},
		{
			subcategory: domain.SubcategoryTheory,
			patterns: []classPattern{
				{label: "theory/theories", re: regexp.MustCompile(`\btheor(?:y|ies)\b`), weight: 0.92},
				{label: "prediction", re: regexp.MustCompile(`\bpredictions?\b`), weight: 0.91},
				{label: "what happens next", re: regexp.MustCompile(`\bwhat happens next\b`), weight: 0.89},
			},
		},
		{
			subcategory: domain.SubcategoryVideoEssay,
			patterns: []classPattern{
				{label: "analysis", re: regexp.MustCompile(`\banalysis\b|\banaly[sz](?:ed|ing)\b`), weight: 0.90},
			},
		},
		{
			// Catch reaction/parody/music videos before trailer/teaser so "Trailer Reaction" stays other.
			subcategory: domain.SubcategoryOther,
			patterns: []classPattern{
				{label: "reaction/parody/soundtrack", re: regexp.MustCompile(`\breactions?\b|\breacts\b|\breacting\b|\bparod(?:y|ies)\b|\bspoof\b|\bsoundtrack\b|\bmusic video\b|\bfan edit\b|\btribute\b`), weight: 0.78},
			},
		},
		{
			// Match promo/announcement/teaser cues BEFORE generic featurette so TMDB "[Featurette]" tags
			// on Release Date Announcements, First Looks, Inside Looks, and Official Announcements stay promos.
			subcategory: domain.SubcategoryTeaser,
			patterns: []classPattern{
				{label: "official teaser", re: regexp.MustCompile(`\bofficial teaser\b`), weight: 0.96},
				{label: "teaser trailer", re: regexp.MustCompile(`\bteaser trailer\b`), weight: 0.95},
				{label: "release date announcement", re: regexp.MustCompile(`\brelease\s+date\s+announcement\b`), weight: 0.94},
				{label: "official/special announcement", re: regexp.MustCompile(`\b(?:official|special|date|season\s+\d+)\s+announcements?\b`), weight: 0.92},
				{label: "teaser", re: regexp.MustCompile(`\bteasers?\b`), weight: 0.93},
				{label: "first look", re: regexp.MustCompile(`\bfirst look\b|\bsneak peek\b`), weight: 0.90},
				{label: "inside look", re: regexp.MustCompile(`\binside look\b`), weight: 0.86},
				{label: "announcement", re: regexp.MustCompile(`\bannouncements?\b`), weight: 0.89},
				{label: "promo", re: regexp.MustCompile(`\bpromos?\b`), weight: 0.89},
			},
		},
		{
			subcategory: domain.SubcategoryTrailer,
			patterns: []classPattern{
				{label: "official trailer", re: regexp.MustCompile(`\bofficial trailer\b`), weight: 0.96},
				{label: "final/launch trailer", re: regexp.MustCompile(`\b(?:final|red band|launch|main) trailer\b`), weight: 0.95},
				{label: "book trailer", re: regexp.MustCompile(`\bbook trailer\b`), weight: 0.95},
				{label: "trailer", re: regexp.MustCompile(`\btrailers?\b`), weight: 0.92},
			},
		},
		{
			subcategory: domain.SubcategoryFeaturette,
			patterns: []classPattern{
				{label: "featurette", re: regexp.MustCompile(`\bfeaturettes?\b`), weight: 0.95},
				{label: "inside the episode", re: regexp.MustCompile(`\binside (?:the )?episode\b`), weight: 0.93},
				{label: "anatomy of a scene", re: regexp.MustCompile(`\banatomy of a scene\b`), weight: 0.91},
			},
		},
	}
)

type ruleMatch struct {
	subcategory domain.Subcategory
	label       string
	weight      float64
}

// Classify deterministically assigns a granular Subcategory, reconciles the ExtrasDB v1
// category under the configured policy, and emits confidence and explainable evidence.
func Classify(res domain.DiscoveredResource, policy string) ClassResult {
	normTitle := normalizeForClassification(res.Title)
	normDesc := normalizeForClassification(res.DescriptionExcerpt)

	var evidence []domain.MatchSignal
	var sub domain.Subcategory
	var conf float64

	titleMatch, titleMatches := matchRules(normTitle)
	descMatch, _ := matchRules(normDesc)

	switch {
	case titleMatch != nil:
		sub = titleMatch.subcategory
		conf = titleMatch.weight
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "classify:title",
			Text:   fmt.Sprintf("matched %s phrase %q in title", sub, titleMatch.label),
			Weight: titleMatch.weight,
		})

		// Check if another competing distinct subcategory also appeared in the title.
		for _, m := range titleMatches[1:] {
			if m.subcategory != sub && m.subcategory != domain.SubcategoryOther {
				// Promotional words like trailer/teaser inside a breakdown/analysis title are expected subjects, not conflicts.
				if (m.subcategory == domain.SubcategoryTrailer || m.subcategory == domain.SubcategoryTeaser) &&
					isAnalyticalSubcategory(sub) {
					continue
				}
				evidence = append(evidence, domain.MatchSignal{
					Stage:  "classify:title_secondary",
					Text:   fmt.Sprintf("secondary %s phrase %q in title", m.subcategory, m.label),
					Weight: -0.04,
				})
				conf -= 0.04
				break
			}
		}

		// Corroborating match in description boosts confidence slightly.
		if descMatch != nil && descMatch.subcategory == sub {
			evidence = append(evidence, domain.MatchSignal{
				Stage:  "classify:description",
				Text:   fmt.Sprintf("description corroborated %s via %q", sub, descMatch.label),
				Weight: 0.02,
			})
			conf += 0.02
		}

	case descMatch != nil:
		sub = descMatch.subcategory
		// Description-only classification stays noticeably more conservative than an explicit title match.
		conf = math.Min(0.82, math.Max(0.75, descMatch.weight-0.14))
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "classify:description",
			Text:   fmt.Sprintf("title lacked category cue; matched %s phrase %q in description", sub, descMatch.label),
			Weight: conf,
		})

	default:
		sub = domain.SubcategoryOther
		conf = 0.45
		evidence = append(evidence, domain.MatchSignal{
			Stage:  "classify:fallback",
			Text:   "no subcategory keywords matched in title or description; defaulting to other",
			Weight: conf,
		})
	}

	conf = clampConfidence(conf)
	cat, deferred := ReconcileExtrasDBCategory(sub, policy)

	effectivePolicy := normalizePolicy(policy)
	evidence = append(evidence, domain.MatchSignal{
		Stage:  "classify:reconcile",
		Text:   fmt.Sprintf("reconciled %s -> %s (policy=%s, deferred_v1=%t)", sub, cat, effectivePolicy, deferred),
		Weight: 0,
	})

	return ClassResult{
		Subcategory:        sub,
		ExtrasDBCategory:   cat,
		DeferredV1:         deferred,
		CategoryConfidence: conf,
		Evidence:           evidence,
	}
}

// ReconcileExtrasDBCategory maps all 15 granular subcategories onto ExtrasDB v1 categories
// according to the active category policy ("v1_strict" or "map_all_compatible").
func ReconcileExtrasDBCategory(sub domain.Subcategory, policy string) (cat domain.ExtrasDBCategory, deferred bool) {
	effectivePolicy := normalizePolicy(policy)

	switch sub {
	case domain.SubcategoryRecap:
		return domain.ExtrasCategoryRecap, false
	case domain.SubcategoryBloopers:
		return domain.ExtrasCategoryBloopers, false
	case domain.SubcategoryBreakdown,
		domain.SubcategoryEndingExplained,
		domain.SubcategoryEasterEggs,
		domain.SubcategoryTheory,
		domain.SubcategoryVideoEssay:
		return domain.ExtrasCategoryBreakdown, false
	case domain.SubcategoryBehindTheScenes,
		domain.SubcategoryDeletedScenes,
		domain.SubcategoryMakingOf,
		domain.SubcategoryFeaturette:
		if effectivePolicy == PolicyMapAllCompatible {
			return domain.ExtrasCategoryBreakdown, false
		}
		return domain.ExtrasCategoryBreakdown, true
	case domain.SubcategoryInterview,
		domain.SubcategoryTrailer,
		domain.SubcategoryTeaser,
		domain.SubcategoryOther:
		return domain.ExtrasCategoryBreakdown, true
	default:
		return domain.ExtrasCategoryBreakdown, true
	}
}

func normalizePolicy(policy string) string {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "", PolicyV1Strict:
		return PolicyV1Strict
	case PolicyMapAllCompatible:
		return PolicyMapAllCompatible
	default:
		return PolicyV1Strict
	}
}

func normalizeForClassification(text string) string {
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
	norm := strings.ToLower(replacer.Replace(text))
	for _, stop := range titleStopPhrases {
		norm = stop.ReplaceAllString(norm, " ")
	}
	return strings.Join(strings.Fields(norm), " ")
}

func matchRules(normText string) (*ruleMatch, []ruleMatch) {
	if normText == "" {
		return nil, nil
	}
	var all []ruleMatch
	seenSub := make(map[domain.Subcategory]bool)
	for _, rule := range classificationRules {
		for _, p := range rule.patterns {
			if p.re.MatchString(normText) {
				if !seenSub[rule.subcategory] {
					seenSub[rule.subcategory] = true
					all = append(all, ruleMatch{
						subcategory: rule.subcategory,
						label:       p.label,
						weight:      p.weight,
					})
				}
				break
			}
		}
	}
	if len(all) == 0 {
		return nil, nil
	}
	best := all[0]
	return &best, all
}

func isAnalyticalSubcategory(sub domain.Subcategory) bool {
	switch sub {
	case domain.SubcategoryBreakdown,
		domain.SubcategoryEndingExplained,
		domain.SubcategoryEasterEggs,
		domain.SubcategoryTheory,
		domain.SubcategoryVideoEssay,
		domain.SubcategoryRecap:
		return true
	default:
		return false
	}
}

func clampConfidence(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 0.98 {
		return 0.98
	}
	return math.Round(v*1000) / 1000
}
