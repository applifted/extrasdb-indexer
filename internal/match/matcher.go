package match

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/domain"
)

// MatchVersion is the current matching engine version.
const MatchVersion = domain.MatchVersion

// SecondaryMatch records an additional matched work when Outcome == MatchOutcomeMulti.
type SecondaryMatch struct {
	CatalogueItemID  int64
	WorkKind         domain.MediaKind
	PrimaryTarget    domain.TargetSpec
	MediaConfidence  float64
	TargetConfidence float64
}

// Result holds the deterministic matching outcome, calibrated per-dimension confidences,
// and structured explainable trace for one discovered resource.
type Result struct {
	Matched              bool
	Outcome              domain.MatchOutcome
	MatchVersion         int
	CatalogueItemID      int64
	WorkKind             domain.MediaKind
	PrimaryTarget        domain.TargetSpec
	ExtraTargets         []domain.TargetSpec
	SecondaryMatches     []SecondaryMatch
	MediaConfidence      float64
	TargetConfidence     float64
	CoordinateConfidence float64
	CompositeConfidence  float64
	Ambiguous            bool
	NegativeReason       string
	DecisionReason       string
	ScoreDifference      float64
	Evidence             []domain.MatchSignal
	PositiveEvidence     []domain.MatchSignal
	NegativeEvidence     []domain.MatchSignal
	AmbiguityPenalties   []domain.MatchSignal
	CompetingCandidates  []domain.CandidateScoreSummary
	Trace                domain.MatchTrace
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
	matchEnd       int // exclusive token index of matched variant in normalized title
	matchSeg       int // segment index in SyntaxDoc
	hasShowCue     bool
	stylizedCaps   bool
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
			"fallout 3", "fallout 4", "fallout 76", "fallout new vegas",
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

// Match evaluates res deterministically across all Matching v2 stages using the inverted TitleIndex,
// lexical ambiguity detection, original-case syntax analysis, and calibrated per-dimension scoring.
func (e *Engine) Match(res domain.DiscoveredResource) Result {
	normTitle := NormalizeText(res.Title, true)
	splitTitle := NormalizeText(res.Title, false)
	if normTitle == "" {
		return finalizeResult(Result{
			Matched:        false,
			Outcome:        domain.MatchOutcomeNone,
			NegativeReason: "empty resource title",
			DecisionReason: "empty resource title",
		})
	}

	// Stage 10 pre-check: Reactions & watch-along content.
	if isReactionVideo(normTitle) {
		return finalizeResult(Result{
			Matched:        false,
			Outcome:        domain.MatchOutcomeNone,
			NegativeReason: "reaction/watch-along content",
			DecisionReason: "reaction/watch-along content",
			Evidence: []domain.MatchSignal{
				{Stage: "negative", Text: "reaction/watch-along content detected", Weight: -1.0},
			},
		})
	}

	// Stage 10 pre-check: Multi-show roundups ("Top 10 TV Shows", "Best Shows", "Every Show Ranked").
	if reason, isRoundup := detectMultiShowRoundup(normTitle); isRoundup {
		return finalizeResult(Result{
			Matched:        false,
			Outcome:        domain.MatchOutcomeMulti,
			Ambiguous:      true,
			NegativeReason: reason,
			DecisionReason: reason,
			Evidence: []domain.MatchSignal{
				{Stage: "negative", Text: reason, Weight: -1.0},
			},
		})
	}

	titleTokens := strings.Fields(normTitle)
	splitTokens := strings.Fields(splitTitle)
	rawTokens := RawTokensPreserveCase(res.Title)
	syntaxDoc := AnalyzeSyntax(res.Title)

	// Stage 4: Pre-extract episode/season coordinates once from title.
	coord := extractCoord(res.Title)

	// Stage 10 pre-check: Video game content cues (aware of TV season/episode coordinates or official TV cues on franchise titles).
	if reason, isGame := detectVideoGameContent(res, normTitle, coord); isGame {
		return finalizeResult(Result{
			Matched:        false,
			Outcome:        domain.MatchOutcomeNone,
			NegativeReason: reason,
			DecisionReason: reason,
			Evidence: []domain.MatchSignal{
				{Stage: "negative", Text: reason, Weight: -1.0},
			},
		})
	}

	// Stage 3: Inverted TitleIndex lookup (never linearly scans all works).
	candIndices := e.index.LookupCandidates(titleTokens, splitTokens, res.SeedCatalogueItemID)
	if len(candIndices) == 0 {
		return finalizeResult(Result{
			Matched:        false,
			Outcome:        domain.MatchOutcomeNone,
			NegativeReason: "no matching catalogue work found",
			DecisionReason: "no matching catalogue work found",
		})
	}

	normDesc := NormalizeText(res.DescriptionExcerpt, true)
	splitDesc := NormalizeText(res.DescriptionExcerpt, false)
	normChannel := NormalizeText(res.ChannelTitle, true)
	cRule, hasCreatorRule := matchCreatorRule(res.ChannelTitle, normChannel)

	var surviving []scoredCandidate
	var rejectedReasons []string
	var rejectedSignals []domain.MatchSignal
	var rejectedSummaries []domain.CandidateScoreSummary
	var ambRejectedSummaries []domain.CandidateScoreSummary
	sawAmbiguousReject := false

	for _, wIdx := range candIndices {
		w := &e.works[wIdx]
		cand, rejReason, isAmb := e.evaluateCandidate(
			wIdx, w, res, normTitle, splitTitle, titleTokens, rawTokens, syntaxDoc,
			normDesc, splitDesc, coord, cRule, hasCreatorRule,
		)
		if rejReason != "" {
			rejectedReasons = append(rejectedReasons, rejReason)
			rejectedSignals = append(rejectedSignals, domain.MatchSignal{
				Stage:  "negative",
				Text:   fmt.Sprintf("%s: %s", w.data.Item.Title, rejReason),
				Weight: -0.8,
			})
			sum := domain.CandidateScoreSummary{
				CatalogueItemID: w.data.Item.ID,
				ExternalID:      w.data.Item.ExternalID,
				Title:           w.data.Item.DisplayName,
				Score:           0,
				RequireDisambig: w.data.Item.RequireDisambiguation,
				DecisionNote:    rejReason,
			}
			rejectedSummaries = append(rejectedSummaries, sum)
			if isAmb {
				sawAmbiguousReject = true
				ambRejectedSummaries = append(ambRejectedSummaries, sum)
			}
			continue
		}
		if cand.score > 0 {
			surviving = append(surviving, cand)
		}
	}

	// Span subsumption across surviving catalogue candidates (e.g. "House" inside "House of the Dragon").
	if len(surviving) >= 2 {
		surviving = subsumeOverlappingSpans(surviving, titleTokens, &rejectedSignals)
	}

	if len(surviving) == 0 {
		reason := "no candidate passed matching and negative checks"
		if len(rejectedReasons) > 0 {
			reason = rejectedReasons[0]
		}
		outcome := domain.MatchOutcomeNone
		compCands := rejectedSummaries
		if sawAmbiguousReject {
			outcome = domain.MatchOutcomeAmbiguous
			compCands = ambRejectedSummaries
		}
		return finalizeResult(Result{
			Matched:             false,
			Outcome:             outcome,
			Ambiguous:           sawAmbiguousReject,
			NegativeReason:      reason,
			DecisionReason:      reason,
			Evidence:            rejectedSignals,
			CompetingCandidates: compCands,
		})
	}

	// Stage 10: Cross-franchise and multi-candidate collision resolution across all surviving candidates.
	if len(surviving) >= 2 {
		if ambResult, handled := resolveMultiCandidateCollisions(res.Title, normTitle, coord, surviving); handled {
			return finalizeResult(ambResult)
		}
	}

	sortCandidates(surviving)
	competingSummaries := buildCandidateSummaries(surviving)
	scoreDiff := 1.0
	if len(surviving) >= 2 {
		scoreDiff = round4(clamp01(surviving[0].score) - clamp01(surviving[1].score))
	} else {
		scoreDiff = round4(clamp01(surviving[0].score))
	}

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
			return finalizeResult(Result{
				Matched:             false,
				Outcome:             domain.MatchOutcomeAmbiguous,
				Ambiguous:           true,
				NegativeReason:      reason,
				DecisionReason:      reason,
				ScoreDifference:     round4(margin),
				CompetingCandidates: competingSummaries,
				Evidence:            sigs,
			})
		}
	}

	if best.score < 0.70 {
		reason := fmt.Sprintf("weak match confidence (%.2f) for %q", best.score, best.work.data.Item.Title)
		sigs := append([]domain.MatchSignal{}, best.signals...)
		sigs = append(sigs, domain.MatchSignal{Stage: "negative", Text: reason, Weight: -0.4})
		outcome := domain.MatchOutcomeNone
		if best.work.data.Item.RequireDisambiguation {
			outcome = domain.MatchOutcomeAmbiguous
		}
		return finalizeResult(Result{
			Matched:             false,
			Outcome:             outcome,
			Ambiguous:           best.work.data.Item.RequireDisambiguation,
			NegativeReason:      reason,
			DecisionReason:      reason,
			ScoreDifference:     scoreDiff,
			CompetingCandidates: competingSummaries,
			Evidence:            sigs,
		})
	}

	// Stages 4, 5, 8: Resolve target coordinate & validate air dates.
	targetRes := resolveWorkTarget(res, best.work, coord)
	allSignals := append([]domain.MatchSignal{}, best.signals...)
	allSignals = append(allSignals, targetRes.signals...)

	if targetRes.rejected {
		outcome := domain.MatchOutcomeNone
		if targetRes.ambiguous {
			outcome = domain.MatchOutcomeAmbiguous
		}
		return finalizeResult(Result{
			Matched:             false,
			Outcome:             outcome,
			Ambiguous:           targetRes.ambiguous,
			NegativeReason:      targetRes.reason,
			DecisionReason:      targetRes.reason,
			ScoreDifference:     scoreDiff,
			CompetingCandidates: competingSummaries,
			Evidence:            allSignals,
		})
	}

	mediaConf := round4(clamp01(best.score))
	targetConf := round4(clamp01(targetRes.confidence))
	composite := round4(clamp01(0.55*mediaConf + 0.45*targetConf))

	kind := best.work.data.Item.Kind
	if kind == "" {
		kind = domain.MediaKindTV
	}

	return finalizeResult(Result{
		Matched:              true,
		Outcome:              domain.MatchOutcomeSingle,
		CatalogueItemID:      best.work.data.Item.ID,
		WorkKind:             kind,
		PrimaryTarget:        targetRes.primary,
		ExtraTargets:         targetRes.extras,
		MediaConfidence:      mediaConf,
		TargetConfidence:     targetConf,
		CoordinateConfidence: targetConf,
		CompositeConfidence:  composite,
		DecisionReason:       fmt.Sprintf("matched %q (%s) with media=%.2f target=%.2f", best.work.data.Item.DisplayName, targetRes.primary.Scope, mediaConf, targetConf),
		ScoreDifference:      scoreDiff,
		CompetingCandidates:  competingSummaries,
		Evidence:             allSignals,
	})
}

func (e *Engine) evaluateCandidate(
	wIdx int,
	w *workEntry,
	res domain.DiscoveredResource,
	normTitle, splitTitle string,
	titleTokens, rawTokens []string,
	syntaxDoc SyntaxDoc,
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
		// Allow "fallout new vegas" ONLY when anchored to Fallout TV context without gameplay/mod words.
		if ex == "fallout new vegas" && allowFalloutNewVegasTV(res, normTitle, coord) {
			continue
		}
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
			if col == "fallout new vegas" && allowFalloutNewVegasTV(res, normTitle, coord) {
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
	baseScore, bestVar, matchPos, matchEnd, varSignal := scoreVariants(w, normTitle, splitTitle, titleTokens, rawTokens, normDesc)
	if baseScore == 0 {
		// Check SeedCatalogueItemID + non-generic distinctive episode title fallback.
		if res.SeedCatalogueItemID != nil && *res.SeedCatalogueItemID == item.ID {
			epMatch := matchEpisodeTitle(res.Title, w, 0)
			if epMatch.confidence >= 0.94 && !epMatch.isGenericSingle {
				baseScore = 0.86
				matchPos = 0
				matchEnd = 1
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

	matchSeg := 0
	if matchPos >= 0 && matchPos < len(syntaxDoc.Tokens) {
		matchSeg = syntaxDoc.Tokens[matchPos].SegmentIndex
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

	// 5. Collect Show Cues & Episode Title match before syntactic evaluation so valid cues aren't penalized.
	pubDate, hasPubDate := parseDate(res.PublishedAt)
	epRes := matchEpisodeTitle(res.Title, w, 0)
	hasShowCue, cueSigs := collectShowCues(w, normTitle, normDesc, rawTokens, coord, yearConfirmed, bestVar, cRule, hasCreatorRule, epRes, pubDate, hasPubDate)
	if item.RequireDisambiguation {
		sigs = append(sigs, cueSigs...)
	}

	// Compute TMDB API video seed provenance early so syntactic span subsumption does not
	// discard a non-function-word work's own TMDB API association when unpenalized.
	isTMDBSeed := res.SeedCatalogueItemID != nil && *res.SeedCatalogueItemID == item.ID &&
		res.SourceKind == "api" && strings.HasPrefix(res.SourceRef, "tmdb:")

	// 6. Original-Case Syntactic & Longer-Span Subsumption Analysis (Matching v2).
	syn := evaluateCandidateSyntax(syntaxDoc, matchPos, matchEnd, w, coord, epRes, hasShowCue, isTMDBSeed)
	for _, sSig := range syn.Signals {
		sigs = append(sigs, domain.MatchSignal{Stage: sSig.Stage, Text: sSig.Text, Weight: sSig.Weight})
	}
	if syn.Disqualified {
		return scoredCandidate{}, syn.DisqualifyReason, false
	}
	score += syn.Delta

	// TMDB API video seed provenance (e.g. "FROM — Season 1 - Overview", "Fallout — Season Two - New Vegas Featurette",
	// or unpenalized title mentions on the work's own TMDB feed) corroborates the candidate cleanly.
	if isTMDBSeed && (matchPos == 0 || syn.PositiveFraming || syn.StylizedAllCaps || (!w.ambiguity.IsFunctionWord && syn.Delta >= 0)) {
		if !hasShowCue && item.RequireDisambiguation {
			hasShowCue = true
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "disambiguation",
				Text:   "TMDB video seed provenance corroborates framed title",
				Weight: 0.06,
			})
		}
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

	// Check if match sits cleanly in segment 0 or at the start of a delimited segment immediately before coord/extras.
	inAnchoredSeg := matchSeg == 0 || (matchPos > 0 && matchPos < len(syntaxDoc.Tokens) && syntaxDoc.Tokens[matchPos].DelimBefore && (coord.kind == coordNone || (coord.tokenIndex >= matchEnd && coord.tokenIndex <= matchEnd+2)))

	if item.RequireDisambiguation {
		if !hasShowCue && !syn.StylizedAllCaps && coord.kind == coordNone && !hasExtrasCue {
			return scoredCandidate{}, fmt.Sprintf("bare ambiguous title %q lacks disambiguation signals", item.Title), true
		}
		if !hasShowCue {
			if w.ambiguity.Tier >= AmbiguityExtreme {
				// Extreme function words (e.g. "From", "You") without a known show cue
				// only survive if strictly framed at start of title before a coordinate/delimiter.
				if !(matchPos == 0 && (syn.PositiveFraming || (coord.kind != coordNone && coord.tokenIndex <= matchEnd+1))) {
					return scoredCandidate{}, fmt.Sprintf("highly ambiguous function-word title %q lacks framing or show cues", item.Title), false
				}
				if !syn.StylizedAllCaps && score > 0.84 {
					score = 0.84
					sigs = append(sigs, domain.MatchSignal{
						Stage:  "disambiguation",
						Text:   "function-word title without show/casing cue capped in manual review",
						Weight: -0.10,
					})
				}
			} else if coord.kind != coordNone && matchPos <= coord.tokenIndex && inAnchoredSeg {
				// Moderate TV coordinate cue only (e.g., "Dark Season 2 Ending Explained", "Silo Season 2 Explained").
				maxCap := 0.90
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
			} else if coord.kind != coordNone && (matchPos > coord.tokenIndex || !inAnchoredSeg) {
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

	// 7. Creator-Specific Patterns (Stage 9).
	// Note: generic verified channels do NOT rescue an uncued RequireDisambiguation candidate above caps!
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
		} else if !item.RequireDisambiguation || hasShowCue {
			score += creatorBoost
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "creator",
				Text:   fmt.Sprintf("creator channel pattern: %s (verified=%v)", cRule.displayName, res.ChannelVerified),
				Weight: creatorBoost,
			})
		}
	} else if res.ChannelVerified && (!item.RequireDisambiguation || hasShowCue) {
		score += 0.01
		sigs = append(sigs, domain.MatchSignal{Stage: "creator", Text: "verified channel", Weight: 0.01})
	}

	// 8. Movie vs TV coordinate sanity.
	if item.Kind == domain.MediaKindMovie && (coord.kind == coordSxE || coord.kind == coordSeasonOnly || coord.kind == coordMultiSeason || coord.kind == coordSeasonFinale) {
		score -= 0.15
		sigs = append(sigs, domain.MatchSignal{
			Stage:  "episodes",
			Text:   "TV season/episode markers conflict with movie work",
			Weight: -0.15,
		})
	}

	// 9. SeedCatalogueItemID minor corroboration (never rescues ambiguous uncued words).
	if res.SeedCatalogueItemID != nil && *res.SeedCatalogueItemID == item.ID && (!item.RequireDisambiguation || hasShowCue) {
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
		matchEnd:       matchEnd,
		matchSeg:       matchSeg,
		hasShowCue:     hasShowCue,
		stylizedCaps:   syn.StylizedAllCaps,
		signals:        sigs,
	}, "", false
}

func scoreVariants(
	w *workEntry,
	normTitle, splitTitle string,
	titleTokens, rawTokens []string,
	normDesc string,
) (float64, *nameVariant, int, int, domain.MatchSignal) {
	splitTokens := strings.Fields(splitTitle)
	contentTitleTokens := ContentTokens(titleTokens)

	bestScore := 0.0
	var bestVar *nameVariant
	bestPos := 9999
	bestEnd := 9999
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
				bestEnd = pos + len(v.tokens)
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
				bestEnd = pos + len(v.tokens)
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
				if bestPos >= len(titleTokens) {
					bestPos = 0
				}
				bestEnd = bestPos + len(v.tokens)
				if bestEnd > len(titleTokens) {
					bestEnd = len(titleTokens)
				}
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
					startIdx, endIdx := locateContentSpan(titleTokens, v.contentTokens)
					bestScore = sc
					bestVar = v
					bestPos = startIdx
					bestEnd = endIdx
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
		return bestScore, bestVar, bestPos, bestEnd, bestSig
	}

	// Stage 6: Bounded fuzzy similarity fallback when no exact match succeeded.
	// Strictly forbid fuzzy matching on single short/common words or plural/singular inflections.
	if w.data.Item.RequireDisambiguation && (w.isSingleWord || w.ambiguity.IsDetPlusCommonNoun) {
		return 0, nil, 9999, 9999, domain.MatchSignal{}
	}

	for i := range w.variants {
		v := &w.variants[i]
		if v.isAcronym || len(v.tokens) == 0 || len(v.tokens) > 8 {
			continue
		}
		if len(v.tokens) == 1 {
			target := v.norm
			if len([]rune(target)) < 7 || isCommonDictionaryWord(target) {
				continue
			}
			for pos, tok := range titleTokens {
				if len([]rune(tok)) < 6 || isCommonDictionaryWord(tok) {
					continue
				}
				if isInflectionOnlyDiff(tok, target) {
					continue
				}
				sim := LevenshteinSimilarity(tok, target)
				if sim >= 0.82 {
					sc := 0.72 + 0.17*sim
					if sc > bestScore {
						bestScore = sc
						bestVar = v
						bestPos = pos
						bestEnd = pos + 1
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
						bestEnd = pos + winSize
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

	return bestScore, bestVar, bestPos, bestEnd, bestSig
}

func isInflectionOnlyDiff(a, b string) bool {
	return a+"s" == b || b+"s" == a || a+"es" == b || b+"es" == a ||
		(strings.HasSuffix(a, "y") && a[:len(a)-1]+"ies" == b) ||
		(strings.HasSuffix(b, "y") && b[:len(b)-1]+"ies" == a)
}

func locateContentSpan(titleTokens, contentNeedles []string) (int, int) {
	if len(contentNeedles) == 0 {
		return 0, 0
	}
	first := contentNeedles[0]
	last := contentNeedles[len(contentNeedles)-1]
	start := -1
	for i, t := range titleTokens {
		if t == first {
			start = i
			break
		}
	}
	if start < 0 {
		return 0, len(titleTokens)
	}
	end := start + 1
	for j := start; j < len(titleTokens); j++ {
		if titleTokens[j] == last {
			end = j + 1
			break
		}
	}
	return start, end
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
	for _, c := range w.cuePhrases {
		if ContainsPhrase(normTitle, c) || ContainsPhrase(normDesc, c) {
			return true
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
		if strings.HasSuffix(prefix, "awards") || strings.HasSuffix(prefix, "bafta") ||
			strings.HasSuffix(prefix, "oscars") || strings.HasSuffix(prefix, "emmys") ||
			strings.HasSuffix(prefix, "festival") || strings.HasSuffix(prefix, "comic con") {
			continue
		}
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
	epRes episodeTitleMatch,
	pubDate time.Time,
	hasPubDate bool,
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

	// General catalogue metadata cues (TMDB overview, cast, creators, keywords, language, plus fallback).
	for _, c := range w.cuePhrases {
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

	// Special US uppercase check for bare "US" (never match lowercase pronoun "us").
	if w.normTitle == "the office" {
		if hasExactCaseToken(rawTokens, "US") || ContainsPhrase(normTitle, "the office us") || ContainsPhrase(normDesc, "the office us") {
			strong = true
			sigs = append(sigs, domain.MatchSignal{Stage: "disambiguation", Text: "show cue matched: \"US\"", Weight: 0.08})
		}
	}

	// Season > 2 for The Office uniquely identifies US version (UK only had 2 seasons).
	if w.normTitle == "the office" && len(coord.seasons) > 0 && coord.seasons[0] >= 3 {
		strong = true
		sigs = append(sigs, domain.MatchSignal{Stage: "disambiguation", Text: "season >= 3 uniquely identifies US series", Weight: 0.08})
	}

	// Episode title match confirms identity ONLY if non-generic OR corroborated by air-date proximity!
	if epRes.confidence >= 0.94 {
		if !epRes.isGenericSingle || episodeTitleAirDateCorroborated(epRes.entry, pubDate, hasPubDate) {
			strong = true
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "disambiguation",
				Text:   fmt.Sprintf("episode title cue %q", epRes.entry.rec.Title),
				Weight: 0.08,
			})
		} else {
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "disambiguation",
				Text:   fmt.Sprintf("generic 1-word episode title %q requires corroborating show/air-date cues", epRes.entry.rec.Title),
				Weight: 0.0,
			})
		}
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
		"comparing", "comparison", "versus", "vs",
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

func detectVideoGameContent(res domain.DiscoveredResource, normTitle string, coord parsedCoord) (string, bool) {
	gamePhrases := []string{
		"gameplay", "walkthrough", "playthrough", "lets play", "ps5", "ps4", "xbox",
		"nintendo switch", "mod showcase", "speedrun", "full game", "cutscenes",
		"remastered", "part ii gameplay", "fallout 3", "fallout 4", "fallout 76",
		"fallout london",
	}
	for _, p := range gamePhrases {
		if ContainsPhrase(normTitle, p) {
			return fmt.Sprintf("video game content cue (%q)", p), true
		}
	}
	// Reject "fallout new vegas" or bare "new vegas" ONLY when not confirmed as Fallout TV content.
	if ContainsPhrase(normTitle, "fallout new vegas") || ContainsPhrase(normTitle, "new vegas") {
		if !allowFalloutNewVegasTV(res, normTitle, coord) {
			return "video game content cue (\"new vegas\")", true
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

func allowFalloutNewVegasTV(res domain.DiscoveredResource, normTitle string, coord parsedCoord) bool {
	if hasExplicitGameNounOrPlatform(normTitle) {
		return false
	}
	if !ContainsPhrase(normTitle, "fallout") {
		return false
	}
	if coord.kind != coordNone {
		return true
	}
	normChannel := NormalizeText(res.ChannelTitle, true)
	isOfficialFalloutChannel := res.ChannelVerified && (normChannel == "prime video" || normChannel == "amazon prime video" || normChannel == "official studio")
	hasTVShowCue := ContainsPhrase(normTitle, "prime video") || ContainsPhrase(normTitle, "fallout tv") ||
		ContainsPhrase(normTitle, "tv series") || ContainsPhrase(normTitle, "television series") ||
		ContainsPhrase(normTitle, "amazon")
	return isOfficialFalloutChannel && (hasTVShowCue || ContainsPhrase(normTitle, "featurette") || ContainsPhrase(normTitle, "behind the scenes"))
}

func hasExplicitGameNounOrPlatform(normTitle string) bool {
	for _, p := range []string{"gameplay", "walkthrough", "playthrough", "lets play", "ps5", "ps4", "xbox", "nintendo switch", "mod showcase", "speedrun", "full game", "remastered"} {
		if ContainsPhrase(normTitle, p) {
			return true
		}
	}
	for _, tok := range strings.Fields(normTitle) {
		if tok == "mod" || tok == "mods" || tok == "modding" || tok == "pc" || tok == "rpg" {
			return true
		}
	}
	return false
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

func subsumeOverlappingSpans(cands []scoredCandidate, titleTokens []string, rejectedSignals *[]domain.MatchSignal) []scoredCandidate {
	keep := make([]bool, len(cands))
	for i := range keep {
		keep[i] = true
	}
	for i := range cands {
		for j := range cands {
			if i == j {
				continue
			}
			a := &cands[i]
			b := &cands[j]
			lenA := a.matchEnd - a.matchPos
			lenB := b.matchEnd - b.matchPos
			if lenB <= lenA {
				continue
			}
			if b.matchPos <= a.matchPos && a.matchEnd <= b.matchEnd {
				// Confirm a does not appear in a separate non-overlapping span in titleTokens.
				hasSeparate := false
				if a.matchedVariant != nil && len(a.matchedVariant.tokens) > 0 {
					for pos := 0; pos <= len(titleTokens)-len(a.matchedVariant.tokens); pos++ {
						end := pos + len(a.matchedVariant.tokens)
						if end <= b.matchPos || pos >= b.matchEnd {
							if containsTokenSlice(titleTokens[pos:end], a.matchedVariant.tokens) == 0 {
								hasSeparate = true
								break
							}
						}
					}
				}
				if !hasSeparate {
					keep[i] = false
					*rejectedSignals = append(*rejectedSignals, domain.MatchSignal{
						Stage:  "syntax",
						Text:   fmt.Sprintf("%s: span subsumed by longer catalogue title %q", a.work.data.Item.Title, b.work.data.Item.Title),
						Weight: -0.75,
					})
					break
				}
			}
		}
	}
	out := make([]scoredCandidate, 0, len(cands))
	for i, c := range cands {
		if keep[i] {
			out = append(out, c)
		}
	}
	return out
}

func resolveMultiCandidateCollisions(rawTitle, normTitle string, coord parsedCoord, candidates []scoredCandidate) (Result, bool) {
	sortCandidates(candidates)
	var strongIndices []int
	for i := range candidates {
		if candidates[i].score >= 0.72 {
			strongIndices = append(strongIndices, i)
		}
	}
	if len(strongIndices) < 2 {
		return Result{}, false
	}

	// Check symmetric comparison / conjunction across ALL strong candidate pairs (not just top 2!).
	for i := 0; i < len(strongIndices); i++ {
		for j := i + 1; j < len(strongIndices); j++ {
			a := &candidates[strongIndices[i]]
			b := &candidates[strongIndices[j]]
			if a.score < 0.76 || b.score < 0.76 {
				continue
			}
			nameA := a.safeNorm()
			nameB := b.safeNorm()
			if hasSymmetricJoin(rawTitle, normTitle, nameA, nameB) {
				reason := fmt.Sprintf("cross-franchise or multi-show comparison between %q and %q", a.work.data.Item.Title, b.work.data.Item.Title)
				sigs := append([]domain.MatchSignal{}, a.signals...)
				sigs = append(sigs, domain.MatchSignal{Stage: "negative", Text: reason, Weight: -1.0})
				secondary := make([]SecondaryMatch, 0, len(strongIndices))
				for _, idx := range strongIndices {
					sc := &candidates[idx]
					if sc.score < 0.76 {
						continue
					}
					secondary = append(secondary, SecondaryMatch{
						CatalogueItemID:  sc.work.data.Item.ID,
						WorkKind:         sc.work.data.Item.Kind,
						PrimaryTarget:    domain.TargetSpec{Scope: domain.TargetScopeSeries, Ordering: "aired"},
						MediaConfidence:  round4(clamp01(sc.score)),
						TargetConfidence: 0.70,
					})
				}
				return Result{
					Matched:             false,
					Outcome:             domain.MatchOutcomeMulti,
					SecondaryMatches:    secondary,
					Ambiguous:           true,
					NegativeReason:      reason,
					DecisionReason:      reason,
					ScoreDifference:     round4(clamp01(a.score) - clamp01(b.score)),
					CompetingCandidates: buildCandidateSummaries(candidates),
					Evidence:            sigs,
				}, true
			}
		}
	}

	// Apply primary-show dominance indicators across all surviving candidates.
	firstSegNorm := primaryTitleSegment(rawTitle)
	snapshot := make([]scoredCandidate, len(candidates))
	copy(snapshot, candidates)

	for i := range candidates {
		c := &candidates[i]
		cNorm := c.safeNorm()
		inFirstSeg := ContainsPhrase(firstSegNorm, cNorm)

		otherInFirstSeg := false
		closerBeforeCoord := false
		hasEarlierOtherBeforeCoord := false
		for j := range snapshot {
			if i == j {
				continue
			}
			other := &snapshot[j]
			if other.score < 0.72 {
				continue
			}
			if ContainsPhrase(firstSegNorm, other.safeNorm()) {
				otherInFirstSeg = true
			}
			if coord.kind != coordNone && c.matchPos <= coord.tokenIndex {
				if other.matchPos > coord.tokenIndex {
					closerBeforeCoord = true
				} else if c.matchSeg == other.matchSeg && (coord.tokenIndex-c.matchEnd) < (coord.tokenIndex-other.matchEnd) {
					closerBeforeCoord = true
				} else if other.matchPos <= coord.tokenIndex {
					hasEarlierOtherBeforeCoord = true
				}
			}
		}

		if inFirstSeg && !otherInFirstSeg {
			c.score += 0.06
			c.signals = append(c.signals, domain.MatchSignal{
				Stage:  "disambiguation",
				Text:   fmt.Sprintf("%q appears in primary title segment", c.work.data.Item.Title),
				Weight: 0.06,
			})
		}

		if closerBeforeCoord && !hasEarlierOtherBeforeCoord {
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

		// Episode title match belonging to c.
		epRes := matchEpisodeTitle(rawTitle, c.work, 0)
		if epRes.confidence >= 0.94 && !epRes.isGenericSingle {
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
				Matched:             false,
				Outcome:             domain.MatchOutcomeAmbiguous,
				Ambiguous:           true,
				NegativeReason:      reason,
				DecisionReason:      reason,
				ScoreDifference:     round4(clamp01(best.score) - clamp01(second.score)),
				CompetingCandidates: buildCandidateSummaries(candidates),
				Evidence:            sigs,
			}, true
		}
	}

	return Result{}, false
}

func hasSymmetricJoin(rawTitle, normTitle, nameA, nameB string) bool {
	if nameA == "" || nameB == "" {
		return false
	}
	connectors := []string{"vs", "versus", "and", "or", "to"}
	tokens := strings.Fields(normTitle)
	tokA := strings.Fields(nameA)
	tokB := strings.Fields(nameB)
	if posA := containsTokenSlice(tokens, tokA); posA >= 0 {
		if posB := containsTokenSlice(tokens, tokB); posB >= 0 && posA != posB {
			firstEnd, secondStart := posA+len(tokA), posB
			if posB < posA {
				firstEnd, secondStart = posB+len(tokB), posA
			}
			gap := secondStart - firstEnd
			if gap >= 1 && gap <= 4 {
				// Allow adjacent connector OR coordinate interstitial words like "Season 5 vs Better Call Saul".
				between := tokens[firstEnd:secondStart]
				hasConn := false
				allCoordOrConn := true
				for _, bt := range between {
					isConn := false
					for _, conn := range connectors {
						if bt == conn {
							isConn = true
							hasConn = true
							break
						}
					}
					if isConn {
						continue
					}
					if bt != "season" && bt != "seasons" && bt != "episode" && bt != "episodes" &&
						!reSeasonOnly.MatchString(bt) && !reSxE.MatchString(bt) && !isAllDigits(bt) {
						allCoordOrConn = false
						break
					}
				}
				if hasConn && allCoordOrConn {
					return true
				}
			}
		}
	}
	if ContainsPhrase(normTitle, "comparing") || ContainsPhrase(normTitle, "comparison") {
		if ContainsPhrase(normTitle, nameA) && ContainsPhrase(normTitle, nameB) {
			return true
		}
	}
	// Check slash separators across multiple slash-joined titles ("ShowA / ShowB / ShowC").
	folded := strings.ToLower(FoldUnicode(rawTitle))
	if strings.Contains(folded, "/") {
		parts := strings.Split(folded, "/")
		hasA, hasB := false, false
		for _, p := range parts {
			np := NormalizeText(p, true)
			if ContainsPhrase(np, nameA) {
				hasA = true
			}
			if ContainsPhrase(np, nameB) {
				hasB = true
			}
		}
		if hasA && hasB {
			return true
		}
	}
	return false
}

func buildCandidateSummaries(cands []scoredCandidate) []domain.CandidateScoreSummary {
	out := make([]domain.CandidateScoreSummary, 0, len(cands))
	for _, c := range cands {
		varName := ""
		if c.matchedVariant != nil {
			varName = c.matchedVariant.raw
		}
		note := fmt.Sprintf("score=%.3f", clamp01(c.score))
		if c.hasShowCue {
			note += " (show_cue)"
		}
		out = append(out, domain.CandidateScoreSummary{
			CatalogueItemID: c.work.data.Item.ID,
			ExternalID:      c.work.data.Item.ExternalID,
			Title:           c.work.data.Item.DisplayName,
			Score:           round4(clamp01(c.score)),
			RequireDisambig: c.work.data.Item.RequireDisambiguation,
			MatchedVariant:  varName,
			DecisionNote:    note,
		})
	}
	return out
}

func finalizeResult(res Result) Result {
	res.MatchVersion = MatchVersion
	if res.Outcome == "" {
		if res.Matched {
			res.Outcome = domain.MatchOutcomeSingle
		} else if res.Ambiguous {
			res.Outcome = domain.MatchOutcomeAmbiguous
		} else {
			res.Outcome = domain.MatchOutcomeNone
		}
	}
	if res.CoordinateConfidence == 0 && res.TargetConfidence > 0 {
		res.CoordinateConfidence = res.TargetConfidence
	}
	if res.DecisionReason == "" {
		res.DecisionReason = res.NegativeReason
	}
	for _, sig := range res.Evidence {
		switch {
		case sig.Stage == "negative" || sig.Weight < 0:
			if sig.Stage == "disambiguation" || sig.Stage == "syntax" {
				res.AmbiguityPenalties = append(res.AmbiguityPenalties, sig)
			} else {
				res.NegativeEvidence = append(res.NegativeEvidence, sig)
			}
		case sig.Weight > 0:
			res.PositiveEvidence = append(res.PositiveEvidence, sig)
		}
	}
	res.Trace = domain.MatchTrace{
		MatchVersion:         MatchVersion,
		Outcome:              res.Outcome,
		DecisionReason:       res.DecisionReason,
		PositiveEvidence:     res.PositiveEvidence,
		NegativeEvidence:     res.NegativeEvidence,
		AmbiguityPenalties:   res.AmbiguityPenalties,
		CompetingCandidates:  res.CompetingCandidates,
		ScoreDifference:      res.ScoreDifference,
		MediaConfidence:      res.MediaConfidence,
		CoordinateConfidence: res.CoordinateConfidence,
	}
	return res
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

// ResolveSelectedCandidate resolves target coordinates for a shortlisted candidate work selected by
// an optional AIDisambiguator when deterministic matching returned ambiguous or borderline.
func (e *Engine) ResolveSelectedCandidate(res domain.DiscoveredResource, base Result, catalogueItemID int64, aiRes *AIDisambigResult) Result {
	wIdx, ok := e.index.idToIdx[catalogueItemID]
	if !ok {
		return base
	}
	w := &e.works[wIdx]
	coord := extractCoord(res.Title)
	targetRes := resolveWorkTarget(res, w, coord)
	if targetRes.rejected {
		base.Matched = false
		base.Outcome = domain.MatchOutcomeNone
		base.NegativeReason = targetRes.reason
		base.DecisionReason = targetRes.reason
		base.Trace.AIUsed = true
		if aiRes != nil {
			base.Trace.AIProvider = aiRes.Provider
			base.Trace.AIDecision = fmt.Sprintf("select:%d (rejected: %s)", catalogueItemID, targetRes.reason)
		}
		return base
	}

	mediaConf := 0.85
	for _, c := range base.CompetingCandidates {
		if c.CatalogueItemID == catalogueItemID && c.Score > 0 {
			mediaConf = c.Score
			break
		}
	}
	if aiRes != nil && aiRes.Confidence > 0 {
		mediaConf = math.Min(0.92, (mediaConf+aiRes.Confidence)/2.0)
	}
	mediaConf = round4(clamp01(mediaConf))
	targetConf := round4(clamp01(targetRes.confidence))
	composite := round4(math.Min(0.93, clamp01(0.55*mediaConf+0.45*targetConf)))

	kind := w.data.Item.Kind
	if kind == "" {
		kind = domain.MediaKindTV
	}
	sigs := append([]domain.MatchSignal{}, base.Evidence...)
	sigs = append(sigs, targetRes.signals...)
	if aiRes != nil {
		sigs = append(sigs, domain.MatchSignal{
			Stage:  "ai_disambiguation",
			Text:   fmt.Sprintf("%s selected candidate %d (%s)", aiRes.Provider, catalogueItemID, w.data.Item.DisplayName),
			Weight: 0.05,
		})
	}

	out := finalizeResult(Result{
		Matched:              true,
		Outcome:              domain.MatchOutcomeSingle,
		CatalogueItemID:      w.data.Item.ID,
		WorkKind:             kind,
		PrimaryTarget:        targetRes.primary,
		ExtraTargets:         targetRes.extras,
		MediaConfidence:      mediaConf,
		TargetConfidence:     targetConf,
		CoordinateConfidence: targetConf,
		CompositeConfidence:  composite,
		DecisionReason:       fmt.Sprintf("ai disambiguated to %q (%s)", w.data.Item.DisplayName, targetRes.primary.Scope),
		ScoreDifference:      base.ScoreDifference,
		CompetingCandidates:  base.CompetingCandidates,
		Evidence:             sigs,
	})
	out.Trace.AIUsed = true
	if aiRes != nil {
		out.Trace.AIProvider = aiRes.Provider
		out.Trace.AIDecision = fmt.Sprintf("select:%d", catalogueItemID)
	}
	return out
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}
