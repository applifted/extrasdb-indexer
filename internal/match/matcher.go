package match

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/applifted/extrasdb-indexer/internal/domain"
)

// Result holds the deterministic 10-stage matching outcome for one discovered resource.
type Result struct {
	Matched             bool
	CatalogueItemID     int64
	WorkKind            domain.MediaKind
	PrimaryTarget       domain.TargetSpec
	ExtraTargets        []domain.TargetSpec
	MediaConfidence     float64
	TargetConfidence    float64
	CompositeConfidence float64
	Ambiguous           bool
	NegativeReason      string
	Evidence            []domain.MatchSignal
}

// Engine executes deterministic 10-stage matching backed by an inverted TitleIndex.
type Engine struct {
	works []workEntry
	index *TitleIndex
}

// NewEngine pre-normalizes catalogue metadata and constructs the inverted TitleIndex.
func NewEngine(works []CatalogueWorkData) *Engine {
	entries, idx := buildIndex(works)
	return &Engine{
		works: entries,
		index: idx,
	}
}

type scoredCandidate struct {
	workIdx        int
	work           *workEntry
	score          float64
	baseScore      float64
	matchedVariant *nameVariant
	matchPos       int // first token index of matched variant in normalized title
	hasShowCue     bool
	signals        []domain.MatchSignal
}

type workCueTable struct {
	strongCues     []string
	officialNet    []string
	collisionTerms []string
	nounInPhrase   []string
}

var curatedWorkCues = map[string]workCueTable{
	"dark": {
		strongCues: []string{
			"netflix", "winden", "jonas", "kahnwald", "martha", "nielsen", "mikkel",
			"ulrich", "claudia", "tiedemann", "sic mundus", "baran bo odar", "jantje friese",
			"triquetra", "adam", "eva", "origin world", "tannhaus", "german", "deutsch",
		},
		officialNet: []string{"netflix"},
		collisionTerms: []string{
			"dark matter", "dark knight", "the dark knight", "dark souls", "dark shadows",
			"dark winds", "his dark materials", "dark materials", "dark crystal", "the dark crystal",
			"dark harvest", "dark skies", "dark tower", "the dark tower", "dark phoenix",
			"dark web", "dark ages", "dark side", "dark ambient", "dark academia",
			"dark comedy", "dark humor", "dark fantasy", "dark angel",
		},
		nounInPhrase: []string{"the dark truth", "a dark truth", "the dark side", "dark secret", "dark past"},
	},
	"the office": {
		strongCues: []string{
			"dunder mifflin", "scranton", "michael scott", "steve carell", "dwight",
			"schrute", "jim halpert", "pam beesly", "ryan howard", "greg daniels",
			"john krasinski", "rainn wilson", "jenna fischer", "nbc", "peacock",
			"us", "american", "toby flenderson", "stanley hudson", "kevin malone",
		},
		officialNet: []string{"nbc", "peacock"},
		collisionTerms: []string{
			"the office uk", "the office 2001", "the office australia", "ricky gervais",
			"david brent", "gareth keenan", "tim canterbury", "office space", "office hours",
			"box office", "home office", "oval office", "post office", "front office",
			"office depot", "office 365",
		},
		nounInPhrase: []string{"at the office", "in the office", "into the office", "from the office", "to the office"},
	},
	"severance": {
		strongCues: []string{
			"apple tv", "lumon", "kier", "innie", "outie", "mark scout", "helly",
			"macrodata", "mdr", "cobel", "milchick", "cold harbor", "burt", "irving", "dylan",
		},
		officialNet:    []string{"apple tv", "apple tv+"},
		collisionTerms: []string{"severance 2006", "danny dyer", "severance package", "severance pay", "severance agreement"},
	},
	"fallout": {
		strongCues: []string{
			"prime video", "amazon", "vault 33", "lucy maclean", "ella purnell",
			"walton goggins", "the ghoul", "maximus", "vault tec", "brotherhood of steel",
			"moldaver", "hank maclean", "cooper howard", "fallout tv", "fallout series",
		},
		officialNet: []string{"prime video", "amazon prime video"},
		collisionTerms: []string{
			"fallout 3", "fallout 4", "fallout 76", "fallout new vegas", "new vegas",
			"fallout london", "mission impossible fallout", "nuclear fallout",
			"economic fallout", "political fallout", "radioactive fallout",
		},
		nounInPhrase: []string{"the fallout of", "fallout from"},
	},
	"breaking bad": {
		strongCues: []string{
			"walter white", "heisenberg", "jesse pinkman", "albuquerque", "amc",
			"vince gilligan", "los pollos", "pollos hermanos", "hank schrader",
			"skyler white", "gus fring", "bryan cranston", "aaron paul",
		},
		collisionTerms: []string{"el camino", "metastasis"},
	},
	"better call saul": {
		strongCues: []string{
			"jimmy mcgill", "saul goodman", "kim wexler", "chuck mcgill", "lalo salamanca",
			"nacho varga", "howard hamlin", "hhm", "mike ehrmantraut", "gene takavic",
			"bob odenkirk", "rhea seehorn", "amc",
		},
	},
	"game of thrones": {
		strongCues: []string{
			"hbo", "westeros", "jon snow", "daenerys", "tyrion", "stark", "lannister",
			"night king", "winterfell", "iron throne", "red wedding", "white walkers",
			"george rr martin", "ned stark", "arya stark", "cersei",
		},
		officialNet:    []string{"hbo", "hbo max", "max"},
		collisionTerms: []string{"a knight of the seven kingdoms"},
	},
	"house of the dragon": {
		strongCues: []string{
			"hbo", "rhaenyra", "daemon", "alicent", "viserys", "aemond", "aegon",
			"targaryen", "hightower", "velaryon", "dragonstone", "dance of the dragons",
			"syrax", "caraxes", "vhagar", "kings landing", "greens", "blacks",
		},
		officialNet: []string{"hbo", "hbo max", "max"},
	},
	"stranger things": {
		strongCues: []string{
			"netflix", "hawkins", "upside down", "eleven", "vecna", "demogorgon",
			"mind flayer", "duffer", "will byers", "hopper", "eddie munson", "max mayfield",
		},
		officialNet:    []string{"netflix"},
		collisionTerms: []string{"the first shadow"},
	},
	"the last of us": {
		strongCues: []string{
			"hbo", "max", "joel", "ellie", "pedro pascal", "bella ramsey", "cordyceps",
			"fireflies", "clicker", "craig mazin", "neil druckmann",
		},
		officialNet:    []string{"hbo", "hbo max", "max"},
		collisionTerms: []string{"part ii gameplay", "full gameplay", "ps5", "remastered", "walkthrough", "playthrough"},
	},
}

type creatorRule struct {
	nameNorm        string
	displayName     string
	role            string // "explainer" | "recap" | "official"
	boost           float64
	alignedShows    map[string]struct{}
	conflictShows   map[string]struct{}
	disambigShows   map[string]struct{}
	loreAffinityMap map[string]float64
}

var creatorRules = []creatorRule{
	{nameNorm: "think story", displayName: "Think Story", role: "explainer", boost: 0.03},
	{nameNorm: "heavy spoilers", displayName: "Heavy Spoilers", role: "explainer", boost: 0.03},
	{nameNorm: "screencrush", displayName: "ScreenCrush", role: "explainer", boost: 0.03},
	{nameNorm: "screen crush", displayName: "ScreenCrush", role: "explainer", boost: 0.03},
	{nameNorm: "new rockstars", displayName: "New Rockstars", role: "explainer", boost: 0.03},
	{nameNorm: "man of recaps", displayName: "Man of Recaps", role: "recap", boost: 0.03},
	{nameNorm: "recap and chill", displayName: "Recap & Chill", role: "recap", boost: 0.03},
	{
		nameNorm:    "alt shift x",
		displayName: "Alt Shift X",
		role:        "explainer",
		boost:       0.03,
		loreAffinityMap: map[string]float64{
			"game of thrones":     0.03,
			"house of the dragon": 0.03,
			"severance":           0.01,
		},
	},
	{
		nameNorm:      "hbo",
		displayName:   "HBO",
		role:          "official",
		boost:         0.04,
		alignedShows:  setOf("game of thrones", "house of the dragon", "the last of us"),
		disambigShows: setOf("game of thrones", "house of the dragon", "the last of us"),
	},
	{
		nameNorm:      "hbo max",
		displayName:   "HBO Max",
		role:          "official",
		boost:         0.04,
		alignedShows:  setOf("game of thrones", "house of the dragon", "the last of us"),
		disambigShows: setOf("game of thrones", "house of the dragon", "the last of us"),
	},
	{
		nameNorm:      "netflix",
		displayName:   "Netflix",
		role:          "official",
		boost:         0.04,
		alignedShows:  setOf("stranger things", "dark"),
		disambigShows: setOf("dark", "stranger things"),
	},
	{
		nameNorm:      "apple tv",
		displayName:   "Apple TV",
		role:          "official",
		boost:         0.04,
		alignedShows:  setOf("severance"),
		conflictShows: setOf("dark"), // Apple TV hosts Dark Matter, not Netflix's Dark.
		disambigShows: setOf("severance"),
	},
	{
		nameNorm:      "apple tv+",
		displayName:   "Apple TV+",
		role:          "official",
		boost:         0.04,
		alignedShows:  setOf("severance"),
		conflictShows: setOf("dark"),
		disambigShows: setOf("severance"),
	},
	{
		nameNorm:      "prime video",
		displayName:   "Prime Video",
		role:          "official",
		boost:         0.04,
		alignedShows:  setOf("fallout"),
		disambigShows: setOf("fallout"),
	},
	{
		nameNorm:      "amazon prime video",
		displayName:   "Amazon Prime Video",
		role:          "official",
		boost:         0.04,
		alignedShows:  setOf("fallout"),
		disambigShows: setOf("fallout"),
	},
}

func setOf(vals ...string) map[string]struct{} {
	m := make(map[string]struct{}, len(vals))
	for _, v := range vals {
		m[v] = struct{}{}
	}
	return m
}

var (
	reYear4      = regexp.MustCompile(`\b(19[5-9]\d|20[0-3]\d)\b`)
	reRoundupTop = regexp.MustCompile(`\btop\s+\d+\s+(?:best\s+|worst\s+|greatest\s+|scariest\s+)?(?:tv\s+)?(?:shows|series|movies|films)\b`)
)

// Match evaluates res deterministically across all 10 stages using the inverted TitleIndex.
func (e *Engine) Match(res domain.DiscoveredResource) Result {
	normTitle := NormalizeText(res.Title, true)
	splitTitle := NormalizeText(res.Title, false)
	if normTitle == "" {
		return Result{
			Matched:        false,
			NegativeReason: "empty resource title",
		}
	}

	// Stage 10 pre-check: Reactions & watch-along content.
	if isReactionVideo(normTitle) {
		return Result{
			Matched:        false,
			NegativeReason: "reaction/watch-along content",
			Evidence: []domain.MatchSignal{
				{Stage: "negative", Text: "reaction/watch-along content detected", Weight: -1.0},
			},
		}
	}

	// Stage 10 pre-check: Multi-show roundups ("Top 10 TV Shows", "Best Shows", "Every Show Ranked").
	if reason, isRoundup := detectMultiShowRoundup(normTitle); isRoundup {
		return Result{
			Matched:        false,
			Ambiguous:      true,
			NegativeReason: reason,
			Evidence: []domain.MatchSignal{
				{Stage: "negative", Text: reason, Weight: -1.0},
			},
		}
	}

	// Stage 10 pre-check: Video game content cues.
	if reason, isGame := detectVideoGameContent(normTitle); isGame {
		return Result{
			Matched:        false,
			NegativeReason: reason,
			Evidence: []domain.MatchSignal{
				{Stage: "negative", Text: reason, Weight: -1.0},
			},
		}
	}

	titleTokens := strings.Fields(normTitle)
	splitTokens := strings.Fields(splitTitle)
	rawTokens := RawTokensPreserveCase(res.Title)

	// Stage 3: Inverted TitleIndex lookup (never linearly scans all works).
	candIndices := e.index.LookupCandidates(titleTokens, splitTokens, res.SeedCatalogueItemID)
	if len(candIndices) == 0 {
		return Result{
			Matched:        false,
			NegativeReason: "no matching catalogue work found",
		}
	}

	// Stage 4: Pre-extract episode/season coordinates once from title.
	coord := extractCoord(res.Title)

	normDesc := NormalizeText(res.DescriptionExcerpt, true)
	splitDesc := NormalizeText(res.DescriptionExcerpt, false)
	normChannel := NormalizeText(res.ChannelTitle, true)
	cRule, hasCreatorRule := matchCreatorRule(res.ChannelTitle, normChannel)

	var surviving []scoredCandidate
	var rejectedReasons []string
	var rejectedSignals []domain.MatchSignal
	sawAmbiguousReject := false

	for _, wIdx := range candIndices {
		w := &e.works[wIdx]
		cand, rejReason, isAmb := e.evaluateCandidate(
			wIdx, w, res, normTitle, splitTitle, titleTokens, rawTokens,
			normDesc, splitDesc, coord, cRule, hasCreatorRule,
		)
		if rejReason != "" {
			rejectedReasons = append(rejectedReasons, rejReason)
			rejectedSignals = append(rejectedSignals, domain.MatchSignal{
				Stage:  "negative",
				Text:   fmt.Sprintf("%s: %s", w.data.Item.Title, rejReason),
				Weight: -0.8,
			})
			if isAmb {
				sawAmbiguousReject = true
			}
			continue
		}
		if cand.score > 0 {
			surviving = append(surviving, cand)
		}
	}

	if len(surviving) == 0 {
		reason := "no candidate passed matching and negative checks"
		if len(rejectedReasons) > 0 {
			reason = rejectedReasons[0]
		}
		return Result{
			Matched:        false,
			Ambiguous:      sawAmbiguousReject,
			NegativeReason: reason,
			Evidence:       rejectedSignals,
		}
	}

	// Stage 10: Cross-franchise and multi-candidate collision resolution.
	if len(surviving) >= 2 {
		if ambResult, handled := resolveMultiCandidateCollisions(res.Title, normTitle, coord, surviving); handled {
			return ambResult
		}
	}

	sortCandidates(surviving)

	best := surviving[0]
	if len(surviving) >= 2 {
		second := surviving[1]
		margin := best.score - second.score
		if margin < 0.08 && second.score >= 0.72 {
			reason := fmt.Sprintf(
				"ambiguous match between %q (%.2f) and %q (%.2f)",
				best.work.data.Item.Title, clamp01(best.score),
				second.work.data.Item.Title, clamp01(second.score),
			)
			sigs := append([]domain.MatchSignal{}, best.signals...)
			sigs = append(sigs, domain.MatchSignal{Stage: "negative", Text: reason, Weight: -0.5})
			return Result{
				Matched:        false,
				Ambiguous:      true,
				NegativeReason: reason,
				Evidence:       sigs,
			}
		}
	}

	if best.score < 0.70 {
		reason := fmt.Sprintf("weak match confidence (%.2f) for %q", best.score, best.work.data.Item.Title)
		sigs := append([]domain.MatchSignal{}, best.signals...)
		sigs = append(sigs, domain.MatchSignal{Stage: "negative", Text: reason, Weight: -0.4})
		return Result{
			Matched:        false,
			Ambiguous:      best.work.data.Item.RequireDisambiguation,
			NegativeReason: reason,
			Evidence:       sigs,
		}
	}

	// Stages 4, 5, 8: Resolve target coordinate & validate air dates.
	targetRes := resolveWorkTarget(res, best.work, coord)
	allSignals := append([]domain.MatchSignal{}, best.signals...)
	allSignals = append(allSignals, targetRes.signals...)

	if targetRes.rejected {
		return Result{
			Matched:        false,
			Ambiguous:      targetRes.ambiguous,
			NegativeReason: targetRes.reason,
			Evidence:       allSignals,
		}
	}

	mediaConf := round4(clamp01(best.score))
	targetConf := round4(clamp01(targetRes.confidence))
	composite := round4(clamp01(0.55*mediaConf + 0.45*targetConf))

	kind := best.work.data.Item.Kind
	if kind == "" {
		kind = domain.MediaKindTV
	}

	return Result{
		Matched:             true,
		CatalogueItemID:     best.work.data.Item.ID,
		WorkKind:            kind,
		PrimaryTarget:       targetRes.primary,
		ExtraTargets:        targetRes.extras,
		MediaConfidence:     mediaConf,
		TargetConfidence:    targetConf,
		CompositeConfidence: composite,
		Evidence:            allSignals,
	}
}

func (e *Engine) evaluateCandidate(
	wIdx int,
	w *workEntry,
	res domain.DiscoveredResource,
	normTitle, splitTitle string,
	titleTokens, rawTokens []string,
	normDesc, splitDesc string,
	coord parsedCoord,
	cRule creatorRule,
	hasCreatorRule bool,
) (scoredCandidate, string, bool) {
	item := w.data.Item
	var sigs []domain.MatchSignal

	// 1. Check ExcludeTerms in title (always) and description (unless title explicitly disambiguates).
	titleHasExplicitAlias := false
	for _, v := range w.variants {
		if v.isDisambiguatingAlias && ContainsPhrase(normTitle, v.norm) {
			titleHasExplicitAlias = true
			break
		}
	}
	for _, ex := range w.excludeNorms {
		if ContainsPhrase(normTitle, ex) || ContainsPhrase(splitTitle, ex) {
			return scoredCandidate{}, fmt.Sprintf("excluded term matched: %q", ex), false
		}
		if !titleHasExplicitAlias && (ContainsPhrase(normDesc, ex) || ContainsPhrase(splitDesc, ex)) {
			return scoredCandidate{}, fmt.Sprintf("excluded term matched in description: %q", ex), false
		}
	}

	// 2. Check built-in collision guards for this work (only if not matching a variant of this work).
	if cues, ok := curatedWorkCues[w.normTitle]; ok {
		for _, col := range cues.collisionTerms {
			if _, isOwnName := w.allNameNorms[col]; isOwnName {
				continue
			}
			if ContainsPhrase(normTitle, col) || ContainsPhrase(splitTitle, col) {
				return scoredCandidate{}, fmt.Sprintf("known title collision: %q", col), false
			}
			if !titleHasExplicitAlias && (ContainsPhrase(normDesc, col) || ContainsPhrase(splitDesc, col)) {
				return scoredCandidate{}, fmt.Sprintf("known title collision in description: %q", col), false
			}
		}
	}

	// Special guard: The Last of Us "Part II" / "Part 2" without TV cues is likely the game.
	if w.normTitle == "the last of us" {
		if (ContainsPhrase(normTitle, "part ii") || ContainsPhrase(normTitle, "part 2")) &&
			coord.kind == coordNone && !ContainsPhrase(normTitle, "hbo") && !ContainsPhrase(normTitle, "series") &&
			!ContainsPhrase(normTitle, "tv") && !ContainsPhrase(normTitle, "show") &&
			!ContainsPhrase(normDesc, "hbo") && !ContainsPhrase(normDesc, "season 2") {
			return scoredCandidate{}, "video game collision: The Last of Us Part II without TV/HBO cues", false
		}
	}

	// 3. Match work title / alias / acronym / bounded fuzzy similarity (Stage 3 & Stage 6).
	baseScore, bestVar, matchPos, varSignal := scoreVariants(w, normTitle, splitTitle, titleTokens, rawTokens, normDesc)
	if baseScore == 0 {
		// Check SeedCatalogueItemID + strong episode title fallback.
		if res.SeedCatalogueItemID != nil && *res.SeedCatalogueItemID == item.ID {
			epMatch := matchEpisodeTitle(res.Title, w, 0)
			if epMatch.confidence >= 0.94 {
				baseScore = 0.86
				matchPos = 0
				sigs = append(sigs, domain.MatchSignal{
					Stage:  "index",
					Text:   fmt.Sprintf("seed work corroborated by episode title %q", epMatch.entry.rec.Title),
					Weight: 0.20,
				})
			}
		}
		if baseScore == 0 {
			return scoredCandidate{}, "", false
		}
	} else {
		sigs = append(sigs, varSignal)
	}

	score := baseScore

	// Check ordinary-noun context penalty (e.g., "The Dark Truth", "The Fallout of", "At The Office").
	if cues, ok := curatedWorkCues[w.normTitle]; ok {
		for _, nounPhrase := range cues.nounInPhrase {
			if ContainsPhrase(normTitle, nounPhrase) {
				score -= 0.25
				sigs = append(sigs, domain.MatchSignal{
					Stage:  "disambiguation",
					Text:   fmt.Sprintf("ordinary-noun phrase penalty (%q)", nounPhrase),
					Weight: -0.25,
				})
				break
			}
		}
	}

	// 4. Release Year Disambiguation (Stage 7).
	yearConfirmed, wrongYearReason := evaluateReleaseYear(w, normTitle, normDesc, res.PublishedAt, coord)
	if wrongYearReason != "" {
		return scoredCandidate{}, wrongYearReason, false
	}
	if yearConfirmed {
		score += 0.06
		sigs = append(sigs, domain.MatchSignal{
			Stage:  "disambiguation",
			Text:   fmt.Sprintf("release year %d confirmed", *item.ReleaseYear),
			Weight: 0.06,
		})
	}

	// 5. RequireDisambiguation & Show Cue Verification (Stage 7).
	var hasShowCue bool
	if item.RequireDisambiguation {
		var cueSigs []domain.MatchSignal
		hasShowCue, cueSigs = collectShowCues(w, normTitle, normDesc, rawTokens, coord, yearConfirmed, bestVar, cRule, hasCreatorRule)
		sigs = append(sigs, cueSigs...)
	}

	hasExtrasCue := hasExtrasKeyword(normTitle)
	if !item.RequireDisambiguation && item.Kind != domain.MediaKindMovie && coord.kind != coordNone && matchPos <= coord.tokenIndex {
		score += 0.03
		sigs = append(sigs, domain.MatchSignal{
			Stage:  "episodes",
			Text:   "TV coordinate anchored to work title",
			Weight: 0.03,
		})
	}
	if item.RequireDisambiguation {
		if !hasShowCue && coord.kind == coordNone && !hasExtrasCue {
			return scoredCandidate{}, fmt.Sprintf("bare ambiguous title %q lacks disambiguation signals", item.Title), true
		}
		if !hasShowCue {
			firstSegNorm := primaryTitleSegment(res.Title)
			inPrimarySeg := bestVar != nil && ContainsPhrase(firstSegNorm, bestVar.norm)
			if coord.kind != coordNone && matchPos <= coord.tokenIndex && inPrimarySeg {
				// Moderate TV coordinate cue only (e.g., "The Office Season 1" could still be UK).
				maxCap := 0.91
				if w.normTitle == "the office" && len(coord.seasons) == 1 && coord.seasons[0] <= 2 {
					maxCap = 0.86
				}
				if score > maxCap {
					score = maxCap
				}
				sigs = append(sigs, domain.MatchSignal{
					Stage:  "disambiguation",
					Text:   "TV coordinate present without unique show/year/network cue",
					Weight: 0.02,
				})
			} else if coord.kind != coordNone && (matchPos > coord.tokenIndex || !inPrimarySeg) {
				// Appears late/after coordinate without show cue (likely ordinary noun inside another show's title).
				if score > 0.65 {
					score = 0.65
				}
				sigs = append(sigs, domain.MatchSignal{
					Stage:  "disambiguation",
					Text:   "ambiguous title appears after coordinate without show cue",
					Weight: -0.25,
				})
			} else {
				// Extras cue only (e.g., "Dark Ending Explained" without Netflix/2017/Season/Episode/Winden).
				if score > 0.78 {
					score = 0.78
				}
				sigs = append(sigs, domain.MatchSignal{
					Stage:  "disambiguation",
					Text:   "no show disambiguation cue; confidence capped below high threshold",
					Weight: -0.15,
				})
			}
		} else {
			score += 0.05
		}
	}

	// 6. Creator-Specific Patterns (Stage 9).
	if hasCreatorRule {
		creatorBoost := cRule.boost
		if res.ChannelVerified {
			creatorBoost += 0.02
		}
		if aff, ok := cRule.loreAffinityMap[w.normTitle]; ok {
			creatorBoost += aff
		}
		if _, conflict := cRule.conflictShows[w.normTitle]; conflict {
			score -= 0.12
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "creator",
				Text:   fmt.Sprintf("channel %s conflicts with %s", cRule.displayName, item.Title),
				Weight: -0.12,
			})
		} else if _, aligned := cRule.alignedShows[w.normTitle]; aligned {
			score += creatorBoost + 0.02
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "creator",
				Text:   fmt.Sprintf("official channel alignment: %s (verified=%v)", cRule.displayName, res.ChannelVerified),
				Weight: creatorBoost + 0.02,
			})
		} else {
			score += creatorBoost
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "creator",
				Text:   fmt.Sprintf("creator channel pattern: %s (verified=%v)", cRule.displayName, res.ChannelVerified),
				Weight: creatorBoost,
			})
		}
	} else if res.ChannelVerified {
		score += 0.01
		sigs = append(sigs, domain.MatchSignal{Stage: "creator", Text: "verified channel", Weight: 0.01})
	}

	// 7. Movie vs TV coordinate sanity.
	if item.Kind == domain.MediaKindMovie && (coord.kind == coordSxE || coord.kind == coordSeasonOnly || coord.kind == coordMultiSeason || coord.kind == coordSeasonFinale) {
		score -= 0.15
		sigs = append(sigs, domain.MatchSignal{
			Stage:  "episodes",
			Text:   "TV season/episode markers conflict with movie work",
			Weight: -0.15,
		})
	}

	// 8. SeedCatalogueItemID minor corroboration (never forces an unmatched work).
	if res.SeedCatalogueItemID != nil && *res.SeedCatalogueItemID == item.ID {
		score += 0.02
		sigs = append(sigs, domain.MatchSignal{Stage: "index", Text: "seed_catalogue_item_id corroborated", Weight: 0.02})
	}

	return scoredCandidate{
		workIdx:        wIdx,
		work:           w,
		score:          score,
		baseScore:      baseScore,
		matchedVariant: bestVar,
		matchPos:       matchPos,
		hasShowCue:     hasShowCue,
		signals:        sigs,
	}, "", false
}

func scoreVariants(
	w *workEntry,
	normTitle, splitTitle string,
	titleTokens, rawTokens []string,
	normDesc string,
) (float64, *nameVariant, int, domain.MatchSignal) {
	splitTokens := strings.Fields(splitTitle)
	contentTitleTokens := ContentTokens(titleTokens)

	bestScore := 0.0
	var bestVar *nameVariant
	bestPos := 9999
	var bestSig domain.MatchSignal

	for i := range w.variants {
		v := &w.variants[i]
		if len(v.tokens) == 0 {
			continue
		}

		if v.isAcronym {
			pos := containsTokenSlice(titleTokens, v.tokens)
			if pos < 0 {
				continue
			}
			upperMatch := hasAcronymCasing(rawTokens, v.norm)
			if v.isCommonWordAcronym && !upperMatch {
				// Lowercase "got" only qualifies if corroborating cues exist in title/desc.
				if !hasAcronymContext(w, normTitle, normDesc) {
					continue
				}
			}
			sc := 0.91
			if upperMatch {
				sc = 0.95
			}
			if v.isCommonWordAcronym && !upperMatch {
				sc = 0.78
			}
			if sc > bestScore {
				bestScore = sc
				bestVar = v
				bestPos = pos
				bestSig = domain.MatchSignal{
					Stage:  "index",
					Text:   fmt.Sprintf("matched acronym %q", v.raw),
					Weight: sc,
				}
			}
			continue
		}

		// Exact token-phrase match (collapsed or split apostrophe).
		if pos := containsTokenSlice(titleTokens, v.tokens); pos >= 0 {
			sc := 0.94
			if v.isDisambiguatingAlias {
				sc = 0.97
			}
			// Longer multi-word exact matches are slightly more specific than 1-word matches.
			if len(v.tokens) >= 2 && sc < 0.96 {
				sc = 0.96
			}
			if sc > bestScore {
				bestScore = sc
				bestVar = v
				bestPos = pos
				bestSig = domain.MatchSignal{
					Stage:  "index",
					Text:   fmt.Sprintf("exact title/alias match %q", v.raw),
					Weight: sc,
				}
			}
			continue
		}
		if pos := containsTokenSlice(splitTokens, v.splitTokens); pos >= 0 {
			sc := 0.93
			if len(v.splitTokens) >= 2 {
				sc = 0.95
			}
			if sc > bestScore {
				bestScore = sc
				bestVar = v
				bestPos = pos
				bestSig = domain.MatchSignal{
					Stage:  "index",
					Text:   fmt.Sprintf("split-apostrophe match %q", v.raw),
					Weight: sc,
				}
			}
			continue
		}

		// Stopword-stripped exact phrase match (e.g., "Last of Us" / "Game Thrones").
		if len(v.contentTokens) >= 2 {
			if pos := containsTokenSlice(contentTitleTokens, v.contentTokens); pos >= 0 {
				sc := 0.90
				if sc > bestScore {
					bestScore = sc
					bestVar = v
					bestPos = pos
					bestSig = domain.MatchSignal{
						Stage:  "normalize",
						Text:   fmt.Sprintf("content-token match %q", v.raw),
						Weight: sc,
					}
				}
				continue
			}
		}
	}

	if bestScore > 0 {
		return bestScore, bestVar, bestPos, bestSig
	}

	// Stage 6: Bounded fuzzy similarity fallback when no exact match succeeded.
	if w.data.Item.RequireDisambiguation && w.isSingleWord {
		return 0, nil, 9999, domain.MatchSignal{}
	}

	for i := range w.variants {
		v := &w.variants[i]
		if v.isAcronym || len(v.tokens) == 0 || len(v.tokens) > 8 {
			continue
		}
		if len(v.tokens) == 1 {
			target := v.norm
			if len([]rune(target)) < 6 {
				continue
			}
			for pos, tok := range titleTokens {
				if len([]rune(tok)) < 5 {
					continue
				}
				sim := LevenshteinSimilarity(tok, target)
				if sim >= 0.82 {
					sc := 0.72 + 0.17*sim
					if sc > bestScore {
						bestScore = sc
						bestVar = v
						bestPos = pos
						bestSig = domain.MatchSignal{
							Stage:  "fuzzy",
							Text:   fmt.Sprintf("bounded fuzzy match %q ~= %q (%.2f)", tok, v.raw, sim),
							Weight: sc,
						}
					}
				}
			}
			continue
		}

		k := len(v.tokens)
		minW := k - 1
		if minW < 2 {
			minW = 2
		}
		maxW := k + 1
		for winSize := minW; winSize <= maxW; winSize++ {
			if len(titleTokens) < winSize {
				continue
			}
			for pos := 0; pos <= len(titleTokens)-winSize; pos++ {
				win := titleTokens[pos : pos+winSize]
				winStr := strings.Join(win, " ")
				jac := TokenJaccard(win, v.tokens)
				lev := LevenshteinSimilarity(winStr, v.norm)
				sim := 0.50*jac + 0.50*lev
				if sim >= 0.84 {
					sc := 0.72 + 0.17*sim
					if sc > bestScore {
						bestScore = sc
						bestVar = v
						bestPos = pos
						bestSig = domain.MatchSignal{
							Stage:  "fuzzy",
							Text:   fmt.Sprintf("bounded fuzzy phrase match %q ~= %q (%.2f)", winStr, v.raw, sim),
							Weight: sc,
						}
					}
				}
			}
		}
	}

	return bestScore, bestVar, bestPos, bestSig
}

func hasAcronymCasing(rawTokens []string, acronymNorm string) bool {
	for _, rt := range rawTokens {
		if strings.ToLower(rt) != acronymNorm {
			continue
		}
		uppers := 0
		for _, r := range rt {
			if r >= 'A' && r <= 'Z' {
				uppers++
			}
		}
		if uppers >= 2 {
			return true
		}
	}
	return false
}

func hasAcronymContext(w *workEntry, normTitle, normDesc string) bool {
	if cues, ok := curatedWorkCues[w.normTitle]; ok {
		for _, c := range cues.strongCues {
			if ContainsPhrase(normTitle, c) || ContainsPhrase(normDesc, c) {
				return true
			}
		}
	}
	return false
}

func evaluateReleaseYear(w *workEntry, normTitle, normDesc, publishedAt string, coord parsedCoord) (confirmed bool, rejectReason string) {
	item := w.data.Item
	if item.ReleaseYear == nil {
		return false, ""
	}
	ry := *item.ReleaseYear
	ryStr := strconv.Itoa(ry)

	if ContainsPhrase(normTitle, ryStr) || ContainsPhrase(normDesc, ryStr) {
		confirmed = true
	}

	pubYear := 0
	if dt, ok := parseDate(publishedAt); ok {
		pubYear = dt.Year()
	}

	matches := reYear4.FindAllStringIndex(normTitle, -1)
	for _, loc := range matches {
		yStr := normTitle[loc[0]:loc[1]]
		y, _ := strconv.Atoi(yStr)
		if y == ry {
			continue
		}
		if pubYear > 0 && y == pubYear {
			continue
		}
		if _, isAirYr := w.airYears[y]; isAirYr {
			// Aired season year (e.g. Dark Season 3 (2020)) is compatible unless
			// explicitly attached to the bare title without season/episode context.
			if coord.kind != coordNone || y > ry {
				continue
			}
		}

		// Check whether year appears adjacent to the show title or with version/remake/movie context.
		adjacentToTitle := false
		prefix := strings.TrimSpace(normTitle[:loc[0]])
		suffix := strings.TrimSpace(normTitle[loc[1]:])
		for normName := range w.allNameNorms {
			if strings.HasSuffix(normName, " "+ryStr) {
				continue
			}
			if strings.HasSuffix(prefix, normName) || strings.HasPrefix(suffix, normName) {
				adjacentToTitle = true
				break
			}
		}
		versionCue := strings.HasPrefix(suffix, "version") || strings.HasPrefix(suffix, "remake") ||
			strings.HasPrefix(suffix, "series") || strings.HasPrefix(suffix, "movie") ||
			strings.HasPrefix(suffix, "film") || strings.HasPrefix(suffix, "uk") ||
			strings.HasPrefix(suffix, "us") || strings.HasPrefix(suffix, "australia")

		if versionCue || (adjacentToTitle && !hasTimelineKeyword(normTitle) && !confirmed) {
			return false, fmt.Sprintf("conflicting release year %d (expected %d)", y, ry)
		}
		if y < ry && y >= ry-30 && coord.kind == coordNone && !hasTimelineKeyword(normTitle) && !confirmed {
			return false, fmt.Sprintf("conflicting earlier release year %d (expected %d)", y, ry)
		}
	}

	return confirmed, ""
}

func hasTimelineKeyword(normTitle string) bool {
	return ContainsPhrase(normTitle, "timeline") || ContainsPhrase(normTitle, "year") || ContainsPhrase(normTitle, "years")
}

func collectShowCues(
	w *workEntry,
	normTitle, normDesc string,
	rawTokens []string,
	coord parsedCoord,
	yearConfirmed bool,
	bestVar *nameVariant,
	cRule creatorRule,
	hasCreatorRule bool,
) (bool, []domain.MatchSignal) {
	var sigs []domain.MatchSignal
	strong := false

	if yearConfirmed {
		strong = true
	}
	if bestVar != nil && bestVar.isDisambiguatingAlias {
		strong = true
		sigs = append(sigs, domain.MatchSignal{
			Stage:  "disambiguation",
			Text:   fmt.Sprintf("disambiguating alias %q", bestVar.raw),
			Weight: 0.08,
		})
	}
	if hasCreatorRule {
		if _, ok := cRule.disambigShows[w.normTitle]; ok {
			strong = true
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "disambiguation",
				Text:   fmt.Sprintf("official network channel %s confirms show", cRule.displayName),
				Weight: 0.10,
			})
		}
	}

	if cues, ok := curatedWorkCues[w.normTitle]; ok {
		for _, c := range cues.strongCues {
			if c == "us" && !ContainsPhrase(normTitle, "us") && !ContainsPhrase(normDesc, "us") {
				continue
			}
			// Require uppercase "US" in title when checking bare "us" so pronoun "us" doesn't disambiguate!
			if c == "us" {
				if !hasExactCaseToken(rawTokens, "US") && !ContainsPhrase(normTitle, "the office us") && !ContainsPhrase(normDesc, "the office us") {
					continue
				}
			}
			if ContainsPhrase(normTitle, c) || ContainsPhrase(normDesc, c) {
				strong = true
				sigs = append(sigs, domain.MatchSignal{
					Stage:  "disambiguation",
					Text:   fmt.Sprintf("show cue matched: %q", c),
					Weight: 0.08,
				})
				break
			}
		}
	}

	// Language/origin country fallback for generic catalogue works.
	switch strings.ToLower(w.data.Item.OriginalLanguage) {
	case "de":
		if ContainsPhrase(normTitle, "german") || ContainsPhrase(normTitle, "deutsch") || ContainsPhrase(normDesc, "german") {
			strong = true
			sigs = append(sigs, domain.MatchSignal{Stage: "disambiguation", Text: "language cue: german", Weight: 0.08})
		}
	}

	// Season > 2 for The Office uniquely identifies US version (UK only had 2 seasons).
	if w.normTitle == "the office" && len(coord.seasons) > 0 && coord.seasons[0] >= 3 {
		strong = true
		sigs = append(sigs, domain.MatchSignal{Stage: "disambiguation", Text: "season >= 3 uniquely identifies US series", Weight: 0.08})
	}

	// Unique episode title match also strongly confirms identity.
	epRes := matchEpisodeTitle(normTitle, w, 0)
	if epRes.confidence >= 0.94 {
		strong = true
		sigs = append(sigs, domain.MatchSignal{
			Stage:  "disambiguation",
			Text:   fmt.Sprintf("episode title cue %q", epRes.entry.rec.Title),
			Weight: 0.08,
		})
	}

	return strong, sigs
}

func hasExactCaseToken(rawTokens []string, want string) bool {
	for _, rt := range rawTokens {
		if rt == want {
			return true
		}
	}
	return false
}

func hasExtrasKeyword(normTitle string) bool {
	extras := []string{
		"explained", "ending explained", "recap", "breakdown", "easter eggs",
		"bloopers", "deleted scenes", "behind the scenes", "featurette",
		"interview", "making of", "theory", "theories", "video essay",
		"trailer", "teaser", "analysis", "review",
	}
	for _, kw := range extras {
		if ContainsPhrase(normTitle, kw) {
			return true
		}
	}
	return false
}

func matchCreatorRule(rawChannel, normChannel string) (creatorRule, bool) {
	if normChannel == "" {
		return creatorRule{}, false
	}
	lowRaw := strings.ToLower(FoldUnicode(rawChannel))
	for _, r := range creatorRules {
		if normChannel == r.nameNorm || ContainsPhrase(normChannel, r.nameNorm) || strings.Contains(lowRaw, r.nameNorm) {
			return r, true
		}
	}
	return creatorRule{}, false
}

func isReactionVideo(normTitle string) bool {
	// Guard scientific reaction terms.
	if ContainsPhrase(normTitle, "chemical reaction") || ContainsPhrase(normTitle, "chain reaction") || ContainsPhrase(normTitle, "nuclear reaction") {
		return false
	}
	phrases := []string{
		"reacts to", "reacting to", "first time watching", "watch along",
		"watchalong", "blind reaction", "live reaction", "group reaction",
		"fan reaction", "couple reacts", "cast reacts",
	}
	for _, p := range phrases {
		if ContainsPhrase(normTitle, p) {
			return true
		}
	}
	for _, tok := range strings.Fields(normTitle) {
		if tok == "reaction" || tok == "reactions" {
			return true
		}
	}
	return false
}

func detectMultiShowRoundup(normTitle string) (string, bool) {
	roundupPhrases := []string{
		"best tv shows", "best shows", "best series", "every show", "all tv shows",
		"tv shows ranked", "shows ranked", "series ranked", "shows like", "tv shows like",
		"shows to watch", "movies and shows", "worst tv shows", "canceled shows", "cancelled shows",
		"netflix shows ranked", "hbo shows ranked", "apple tv shows ranked", "prime video shows ranked",
		"every hbo show", "every netflix show", "best netflix shows", "best hbo shows",
	}
	for _, p := range roundupPhrases {
		if ContainsPhrase(normTitle, p) {
			return fmt.Sprintf("multi-show roundup detected (%q)", p), true
		}
	}
	if reRoundupTop.MatchString(normTitle) {
		return "multi-show roundup detected (top-N shows list)", true
	}
	return "", false
}

func detectVideoGameContent(normTitle string) (string, bool) {
	gamePhrases := []string{
		"gameplay", "walkthrough", "playthrough", "lets play", "ps5", "ps4", "xbox",
		"nintendo switch", "mod showcase", "speedrun", "full game", "cutscenes",
		"remastered", "part ii gameplay", "fallout 3", "fallout 4", "fallout 76",
		"new vegas", "fallout new vegas", "fallout london",
	}
	for _, p := range gamePhrases {
		if ContainsPhrase(normTitle, p) {
			return fmt.Sprintf("video game content cue (%q)", p), true
		}
	}
	for _, tok := range strings.Fields(normTitle) {
		if tok == "mod" || tok == "mods" || tok == "modding" {
			return fmt.Sprintf("video game content cue (%q)", tok), true
		}
		if tok == "pc" && !ContainsPhrase(normTitle, "pc culture") && !ContainsPhrase(normTitle, "politically correct") {
			return "video game content cue (\"pc\")", true
		}
	}
	return "", false
}

func (c *scoredCandidate) safeNorm() string {
	if c != nil && c.matchedVariant != nil {
		return c.matchedVariant.norm
	}
	if c != nil && c.work != nil {
		return c.work.normTitle
	}
	return ""
}

func resolveMultiCandidateCollisions(rawTitle, normTitle string, coord parsedCoord, candidates []scoredCandidate) (Result, bool) {
	// Identify strong candidates (baseScore >= 0.84).
	var strong []int
	for i := range candidates {
		if candidates[i].score >= 0.80 {
			strong = append(strong, i)
		}
	}
	if len(strong) < 2 {
		return Result{}, false
	}

	sortCandidates(candidates)
	a := &candidates[0]
	b := &candidates[1]
	if a.score < 0.80 || b.score < 0.80 {
		return Result{}, false
	}

	// Check symmetric comparison / conjunction ("Show A vs Show B", "Show A and Show B", "Show A / Show B").
	nameA := a.safeNorm()
	nameB := b.safeNorm()
	if hasSymmetricJoin(rawTitle, normTitle, nameA, nameB) {
		reason := fmt.Sprintf("cross-franchise or multi-show collision between %q and %q", a.work.data.Item.Title, b.work.data.Item.Title)
		sigs := append([]domain.MatchSignal{}, a.signals...)
		sigs = append(sigs, domain.MatchSignal{Stage: "negative", Text: reason, Weight: -1.0})
		return Result{
			Matched:        false,
			Ambiguous:      true,
			NegativeReason: reason,
			Evidence:       sigs,
		}, true
	}

	// Apply primary-show dominance indicators (primary segment, coordinate anchor, episode title, reference framing).
	firstSegNorm := primaryTitleSegment(rawTitle)
	applyPrimaryIndicators := func(c *scoredCandidate, other *scoredCandidate) {
		cNorm := c.safeNorm()
		otherNorm := other.safeNorm()
		inFirstSeg := ContainsPhrase(firstSegNorm, cNorm)
		otherInFirstSeg := ContainsPhrase(firstSegNorm, otherNorm)
		if inFirstSeg && !otherInFirstSeg {
			c.score += 0.06
			c.signals = append(c.signals, domain.MatchSignal{
				Stage:  "disambiguation",
				Text:   fmt.Sprintf("%q appears in primary title segment", c.work.data.Item.Title),
				Weight: 0.06,
			})
		}

		// Check if coordinate sits closer after c than other.
		if coord.kind != coordNone && c.matchPos <= coord.tokenIndex && (other.matchPos > coord.tokenIndex || c.matchPos > other.matchPos) {
			c.score += 0.06
			c.signals = append(c.signals, domain.MatchSignal{
				Stage:  "disambiguation",
				Text:   fmt.Sprintf("season/episode coordinate %q anchored to %q", coord.matchedText, c.work.data.Item.Title),
				Weight: 0.06,
			})
		}

		// Check if c is framed as secondary reference ("... Breaking Bad Connections/Easter Eggs/References").
		if isSecondaryReferenceFraming(normTitle, cNorm) {
			c.score -= 0.12
			c.signals = append(c.signals, domain.MatchSignal{
				Stage:  "disambiguation",
				Text:   fmt.Sprintf("%q appears in secondary reference/connection context", c.work.data.Item.Title),
				Weight: -0.12,
			})
		}

		// Episode title match exclusively belonging to c.
		epRes := matchEpisodeTitle(rawTitle, c.work, 0)
		if epRes.confidence >= 0.94 {
			c.score += 0.08
			c.signals = append(c.signals, domain.MatchSignal{
				Stage:  "disambiguation",
				Text:   fmt.Sprintf("episode title %q identifies %q", epRes.entry.rec.Title, c.work.data.Item.Title),
				Weight: 0.08,
			})
		}

		// Season existence check (e.g., S06 exists in Better Call Saul, not Breaking Bad).
		if len(coord.seasons) > 0 && c.work.maxSeason > 0 && coord.seasons[0] > c.work.maxSeason {
			c.score -= 0.12
			c.signals = append(c.signals, domain.MatchSignal{
				Stage:  "episodes",
				Text:   fmt.Sprintf("season %d exceeds %q max season %d", coord.seasons[0], c.work.data.Item.Title, c.work.maxSeason),
				Weight: -0.12,
			})
		}
	}

	applyPrimaryIndicators(a, b)
	applyPrimaryIndicators(b, a)
	sortCandidates(candidates)

	// Re-check margin after dominance signals.
	if len(candidates) >= 2 {
		best := candidates[0]
		second := candidates[1]
		if best.score-second.score < 0.08 && second.score >= 0.78 {
			reason := fmt.Sprintf(
				"cross-franchise collision between %q and %q without clear primary show",
				best.work.data.Item.Title, second.work.data.Item.Title,
			)
			sigs := append([]domain.MatchSignal{}, best.signals...)
			sigs = append(sigs, domain.MatchSignal{Stage: "negative", Text: reason, Weight: -0.8})
			return Result{
				Matched:        false,
				Ambiguous:      true,
				NegativeReason: reason,
				Evidence:       sigs,
			}, true
		}
	}

	return Result{}, false
}

func hasSymmetricJoin(rawTitle, normTitle, nameA, nameB string) bool {
	if nameA == "" || nameB == "" {
		return false
	}
	connectors := []string{"vs", "versus", "and", "or"}
	for _, conn := range connectors {
		if ContainsPhrase(normTitle, nameA+" "+conn+" "+nameB) || ContainsPhrase(normTitle, nameB+" "+conn+" "+nameA) {
			return true
		}
	}
	// Check slash separator in folded raw text ("Breaking Bad / Better Call Saul").
	folded := strings.ToLower(FoldUnicode(rawTitle))
	if strings.Contains(folded, "/") {
		parts := strings.SplitN(folded, "/", 2)
		if len(parts) == 2 {
			p0 := NormalizeText(parts[0], true)
			p1 := NormalizeText(parts[1], true)
			if (ContainsPhrase(p0, nameA) && ContainsPhrase(p1, nameB)) ||
				(ContainsPhrase(p0, nameB) && ContainsPhrase(p1, nameA)) {
				return true
			}
		}
	}
	return false
}

func primaryTitleSegment(rawTitle string) string {
	folded := FoldUnicode(rawTitle)
	for _, sep := range []string{"|", "(", "[", " - ", ":"} {
		if idx := strings.Index(folded, sep); idx > 0 {
			folded = folded[:idx]
		}
	}
	return NormalizeText(folded, true)
}

func isSecondaryReferenceFraming(normTitle, showNorm string) bool {
	refSuffixes := []string{
		"connections", "connection", "easter eggs", "easter egg", "references", "reference",
		"cameo", "cameos", "callback", "callbacks", "ties", "tie ins", "links",
	}
	for _, suf := range refSuffixes {
		if ContainsPhrase(normTitle, showNorm+" "+suf) {
			return true
		}
	}
	return false
}

func sortCandidates(cands []scoredCandidate) {
	sort.Slice(cands, func(i, j int) bool {
		if math.Abs(cands[i].score-cands[j].score) > 1e-6 {
			return cands[i].score > cands[j].score
		}
		return cands[i].work.data.Item.ID < cands[j].work.data.Item.ID
	})
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}
