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

type coordKind int

const (
	coordNone coordKind = iota
	coordSxE
	coordMultiEpisode
	coordSeasonOnly
	coordMultiSeason
	coordEpisodeOnly
	coordSeasonFinale
	coordSeasonPremiere
	coordSpecial
)

type parsedCoord struct {
	kind        coordKind
	seasons     []int
	episodes    []int
	matchedText string
	tokenIndex  int
	isSpecial   bool
}

var numberWords = map[string]int{
	"zero": 0, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5,
	"six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10,
	"eleven": 11, "twelve": 12, "thirteen": 13, "fourteen": 14, "fifteen": 15,
	"sixteen": 16, "seventeen": 17, "eighteen": 18, "nineteen": 19, "twenty": 20,
	"thirty": 30,
}

// genericSingleEpTitles are 1-word episode titles that appear frequently in general
// video titles ("Secrets", "Lies", "Pilot", "The End") and must match cleanly as the
// primary residual episode subject rather than inside a phrase like "All Secrets Revealed".
var genericSingleEpTitles = map[string]struct{}{
	"secrets": {}, "secret": {}, "lies": {}, "truth": {}, "truths": {},
	"pilot": {}, "finale": {}, "end": {}, "beginning": {}, "beginnings": {},
	"endings": {}, "home": {}, "family": {}, "friends": {}, "time": {},
	"uno": {}, "fly": {}, "special": {}, "chapter": {},
}

var (
	reMultiSxE       = regexp.MustCompile(`\bs0*(\d{1,2})[\s._-]*e0*(\d{1,3})(?:-e?0*(\d{1,3})|-s0*(\d{1,2})[\s._-]*e0*(\d{1,3})|\s+(?:to|through|and|&)\s+(?:s0*(\d{1,2})[\s._-]*)?e0*(\d{1,3}))\b`)
	reDoubleSxE      = regexp.MustCompile(`\bs0*(\d{1,2})e0*(\d{1,3})e0*(\d{1,3})\b`)
	reSeasonMultiEp  = regexp.MustCompile(`\bseasons?\s*0*(\d{1,2})[\s,:-]*(?:episodes?|eps?\.?)\s*0*(\d{1,3})(?:-0*(\d{1,3})|\s+(?:to|through)\s+0*(\d{1,3})|\s+(?:and|&)\s+(?:ep\.?\s*|episode\s*)?0*(\d{1,3}))\b`)
	reSeasonEp       = regexp.MustCompile(`\b(?:season|s)\s*0*(\d{1,2})[\s,:-]*(?:episode|ep\.?)\s*0*(\d{1,3})\b`)
	reSxE            = regexp.MustCompile(`\bs0*(\d{1,2})[\s._-]*e0*(\d{1,3})\b`)
	reNxM            = regexp.MustCompile(`\b(\d{1,2})x(\d{1,3})\b`)
	reMultiSeasonRng = regexp.MustCompile(`\b(?:seasons?|s)\s*0*(\d{1,2})\s*(?:-|to|through)\s*(?:seasons?\s*|s\s*)?0*(\d{1,2})\b`)
	reMultiSeasonLst = regexp.MustCompile(`\bseasons?\s*0*(\d{1,2})(?:\s*,\s*0*(\d{1,2}))*\s*(?:and|&)\s*(?:seasons?\s*)?0*(\d{1,2})\b`)
	reMultiSxxAndSyy = regexp.MustCompile(`\bs0*(\d{1,2})\s*(?:and|&)\s*s0*(\d{1,2})\b`)
	reSeasonFinale   = regexp.MustCompile(`\b(?:season\s*0*(\d{1,2})|s0*(\d{1,2}))\s*(?:episode\s*)?finale\b`)
	reSeasonPremiere = regexp.MustCompile(`\b(?:season\s*0*(\d{1,2})|s0*(\d{1,2}))\s*(?:episode\s*)?premiere\b`)
	reMultiEpOnly    = regexp.MustCompile(`\b(?:episodes?|eps?\.?)\s*0*(\d{1,3})(?:-0*(\d{1,3})|\s+(?:to|through)\s+0*(\d{1,3})|\s+(?:and|&)\s+(?:ep\.?\s*|episode\s*)?0*(\d{1,3}))\b`)
	reEpOnly         = regexp.MustCompile(`\b(?:episode|ep\.?)\s*0*(\d{1,3})\b|\bep0*(\d{1,3})\b|\be(\d{2,3})\b`)
	reSeasonOnly     = regexp.MustCompile(`\bseason\s*0*(\d{1,2})\b|\bs0*(\d{1,2})\b`)
	reSpecialCue     = regexp.MustCompile(`\b(?:holiday|christmas|halloween|reunion)?\s*special(?:\s*episode)?\b`)
	reSpecialIgnore  = regexp.MustCompile(`\bspecial\s+(?:look|features?|effects?|edition|guest|thanks|report|mention)\b`)
)

// prepEpisodeParseText folds Unicode, normalizes '&' to 'and', preserves numeric hyphens,
// and converts English number words (zero..thirty) into digits in season/episode contexts.
func prepEpisodeParseText(raw string) string {
	s := strings.ToLower(FoldUnicode(raw))
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "&", " and ")

	// Tokenize keeping '-' separated cleanly when joining numbers, while spacing other punctuation.
	var b strings.Builder
	b.Grow(len(s) + 8)
	runes := []rune(s)
	for i, r := range runes {
		switch {
		case isAlphaNum(r):
			b.WriteRune(r)
		case r == '-':
			prevDigit := i > 0 && (runes[i-1] >= '0' && runes[i-1] <= '9')
			nextDigit := i+1 < len(runes) && (runes[i+1] >= '0' && runes[i+1] <= '9')
			prevS := i > 0 && isAlphaNum(runes[i-1])
			nextS := i+1 < len(runes) && (runes[i+1] == 's' || runes[i+1] == 'e' || (runes[i+1] >= '0' && runes[i+1] <= '9'))
			if (prevDigit && nextDigit) || (prevS && nextS) {
				b.WriteByte('-')
			} else {
				b.WriteByte(' ')
			}
		case r == '\'':
			// Collapse intra-word apostrophes.
			if i > 0 && i+1 < len(runes) && isAlphaNum(runes[i-1]) && isAlphaNum(runes[i+1]) {
				continue
			}
			b.WriteByte(' ')
		default:
			b.WriteByte(' ')
		}
	}

	fields := strings.Fields(b.String())
	if len(fields) == 0 {
		return ""
	}

	// Replace English number words one..thirty in season/episode contexts (including ranges/lists).
	out := make([]string, 0, len(fields))
	inNumCtx := false
	for i := 0; i < len(fields); i++ {
		tok := fields[i]
		switch tok {
		case "season", "seasons", "episode", "episodes", "ep", "eps", "chapter":
			inNumCtx = true
			out = append(out, tok)
			continue
		}

		if inNumCtx {
			if n, consumed := parseNumberWords(fields, i); consumed > 0 {
				out = append(out, strconv.Itoa(n))
				i += consumed - 1
				continue
			}
			// Keep context active across conjunctions / range separators.
			if tok == "and" || tok == "to" || tok == "through" || tok == "-" {
				out = append(out, tok)
				continue
			}
			if _, err := strconv.Atoi(tok); err == nil {
				out = append(out, tok)
				continue
			}
			inNumCtx = false
		}
		out = append(out, tok)
	}

	return strings.Join(out, " ")
}

func parseNumberWords(tokens []string, idx int) (int, int) {
	if idx >= len(tokens) {
		return 0, 0
	}
	t := tokens[idx]
	// Handle hyphenated compounds if present ("twenty-four").
	if strings.Contains(t, "-") {
		parts := strings.Split(t, "-")
		if len(parts) == 2 && parts[0] == "twenty" {
			if u, ok := numberWords[parts[1]]; ok && u >= 1 && u <= 9 {
				return 20 + u, 1
			}
		}
		return 0, 0
	}
	v, ok := numberWords[t]
	if !ok {
		return 0, 0
	}
	if v == 20 && idx+1 < len(tokens) {
		if u, ok2 := numberWords[tokens[idx+1]]; ok2 && u >= 1 && u <= 9 {
			return 20 + u, 2
		}
	}
	return v, 1
}

// extractCoord extracts the primary season/episode coordinate from raw title text.
func extractCoord(rawTitle string) parsedCoord {
	text := prepEpisodeParseText(rawTitle)
	if text == "" {
		return parsedCoord{}
	}

	tokenOffset := func(byteIdx int) int {
		if byteIdx <= 0 {
			return 0
		}
		return len(strings.Fields(text[:byteIdx]))
	}

	// 1. Multi-episode S02E04-E05 / S02E04-05 / S01E01 & E02
	if loc := reMultiSxE.FindStringSubmatchIndex(text); loc != nil {
		s1, _ := strconv.Atoi(text[loc[2]:loc[3]])
		e1, _ := strconv.Atoi(text[loc[4]:loc[5]])
		s2 := s1
		e2 := 0
		switch {
		case loc[6] >= 0:
			e2, _ = strconv.Atoi(text[loc[6]:loc[7]])
		case loc[8] >= 0 && loc[10] >= 0:
			s2, _ = strconv.Atoi(text[loc[8]:loc[9]])
			e2, _ = strconv.Atoi(text[loc[10]:loc[11]])
		case loc[14] >= 0:
			if loc[12] >= 0 {
				s2, _ = strconv.Atoi(text[loc[12]:loc[13]])
			}
			e2, _ = strconv.Atoi(text[loc[14]:loc[15]])
		}
		matchStr := text[loc[0]:loc[1]]
		if s1 >= 0 && s1 <= 40 && s1 == s2 && e1 >= 1 && e2 >= e1 && e2-e1 <= 25 {
			eps := expandOrList(matchStr, e1, e2)
			return parsedCoord{
				kind:        coordMultiEpisode,
				seasons:     []int{s1},
				episodes:    eps,
				matchedText: matchStr,
				tokenIndex:  tokenOffset(loc[0]),
				isSpecial:   s1 == 0,
			}
		}
	}

	// 2. S04E08E09 double episode format
	if loc := reDoubleSxE.FindStringSubmatchIndex(text); loc != nil {
		s, _ := strconv.Atoi(text[loc[2]:loc[3]])
		e1, _ := strconv.Atoi(text[loc[4]:loc[5]])
		e2, _ := strconv.Atoi(text[loc[6]:loc[7]])
		if s >= 0 && s <= 40 && e1 >= 1 && e2 >= e1 && e2-e1 <= 10 {
			return parsedCoord{
				kind:        coordMultiEpisode,
				seasons:     []int{s},
				episodes:    []int{e1, e2},
				matchedText: text[loc[0]:loc[1]],
				tokenIndex:  tokenOffset(loc[0]),
				isSpecial:   s == 0,
			}
		}
	}

	// 3. Season 2 Episodes 1-3
	if loc := reSeasonMultiEp.FindStringSubmatchIndex(text); loc != nil {
		s, _ := strconv.Atoi(text[loc[2]:loc[3]])
		e1, _ := strconv.Atoi(text[loc[4]:loc[5]])
		e2 := firstCapturedInt(text, loc, 6, 8, 10)
		matchStr := text[loc[0]:loc[1]]
		if s >= 0 && s <= 40 && e1 >= 1 && e2 >= e1 && e2-e1 <= 25 && !followedByListNoun(text, loc[1]) {
			return parsedCoord{
				kind:        coordMultiEpisode,
				seasons:     []int{s},
				episodes:    expandOrList(matchStr, e1, e2),
				matchedText: matchStr,
				tokenIndex:  tokenOffset(loc[0]),
				isSpecial:   s == 0,
			}
		}
	}

	// 4. Season 2 Episode 4 / S02 Ep 4
	if loc := reSeasonEp.FindStringSubmatchIndex(text); loc != nil {
		s, _ := strconv.Atoi(text[loc[2]:loc[3]])
		e, _ := strconv.Atoi(text[loc[4]:loc[5]])
		if s >= 0 && s <= 40 && e >= 1 && e <= 300 {
			return parsedCoord{
				kind:        coordSxE,
				seasons:     []int{s},
				episodes:    []int{e},
				matchedText: text[loc[0]:loc[1]],
				tokenIndex:  tokenOffset(loc[0]),
				isSpecial:   s == 0,
			}
		}
	}

	// 5. S02E04 / S2E4 / s02 e04
	if loc := reSxE.FindStringSubmatchIndex(text); loc != nil {
		s, _ := strconv.Atoi(text[loc[2]:loc[3]])
		e, _ := strconv.Atoi(text[loc[4]:loc[5]])
		if s >= 0 && s <= 40 && e >= 1 && e <= 300 {
			return parsedCoord{
				kind:        coordSxE,
				seasons:     []int{s},
				episodes:    []int{e},
				matchedText: text[loc[0]:loc[1]],
				tokenIndex:  tokenOffset(loc[0]),
				isSpecial:   s == 0,
			}
		}
	}

	// 6. 2x04
	if loc := reNxM.FindStringSubmatchIndex(text); loc != nil {
		s, _ := strconv.Atoi(text[loc[2]:loc[3]])
		eStr := text[loc[4]:loc[5]]
		e, _ := strconv.Atoi(eStr)
		// Guard against 4x4, 2x2, etc. unless 2-digit padded episode like 4x04.
		if s >= 0 && s <= 35 && e >= 1 && e <= 150 && (len(eStr) >= 2 || s != e) {
			return parsedCoord{
				kind:        coordSxE,
				seasons:     []int{s},
				episodes:    []int{e},
				matchedText: text[loc[0]:loc[1]],
				tokenIndex:  tokenOffset(loc[0]),
				isSpecial:   s == 0,
			}
		}
	}

	// 7. Season N Finale / Premiere
	if loc := reSeasonFinale.FindStringSubmatchIndex(text); loc != nil {
		sStr := ""
		if loc[2] >= 0 {
			sStr = text[loc[2]:loc[3]]
		} else if loc[4] >= 0 {
			sStr = text[loc[4]:loc[5]]
		}
		if s, err := strconv.Atoi(sStr); err == nil && s >= 1 && s <= 40 {
			return parsedCoord{
				kind:        coordSeasonFinale,
				seasons:     []int{s},
				matchedText: text[loc[0]:loc[1]],
				tokenIndex:  tokenOffset(loc[0]),
			}
		}
	}
	if loc := reSeasonPremiere.FindStringSubmatchIndex(text); loc != nil {
		sStr := ""
		if loc[2] >= 0 {
			sStr = text[loc[2]:loc[3]]
		} else if loc[4] >= 0 {
			sStr = text[loc[4]:loc[5]]
		}
		if s, err := strconv.Atoi(sStr); err == nil && s >= 1 && s <= 40 {
			return parsedCoord{
				kind:        coordSeasonPremiere,
				seasons:     []int{s},
				matchedText: text[loc[0]:loc[1]],
				tokenIndex:  tokenOffset(loc[0]),
			}
		}
	}

	// 8. Multi-season: Seasons 1-2 / S01-S02 / Season 1 and 2 / S01 & S02
	if loc := reMultiSeasonRng.FindStringSubmatchIndex(text); loc != nil {
		s1, _ := strconv.Atoi(text[loc[2]:loc[3]])
		s2, _ := strconv.Atoi(text[loc[4]:loc[5]])
		if s1 >= 1 && s2 > s1 && s2-s1 <= 20 {
			seasons := make([]int, 0, s2-s1+1)
			for s := s1; s <= s2; s++ {
				seasons = append(seasons, s)
			}
			return parsedCoord{
				kind:        coordMultiSeason,
				seasons:     seasons,
				matchedText: text[loc[0]:loc[1]],
				tokenIndex:  tokenOffset(loc[0]),
			}
		}
	}
	if loc := reMultiSeasonLst.FindStringSubmatchIndex(text); loc != nil {
		seasons := extractAllInts(text[loc[0]:loc[1]], 1, 40)
		if len(seasons) >= 2 {
			return parsedCoord{
				kind:        coordMultiSeason,
				seasons:     seasons,
				matchedText: text[loc[0]:loc[1]],
				tokenIndex:  tokenOffset(loc[0]),
			}
		}
	}
	if loc := reMultiSxxAndSyy.FindStringSubmatchIndex(text); loc != nil {
		s1, _ := strconv.Atoi(text[loc[2]:loc[3]])
		s2, _ := strconv.Atoi(text[loc[4]:loc[5]])
		if s1 >= 1 && s2 >= 1 && s1 <= 40 && s2 <= 40 && s1 != s2 {
			seasons := []int{s1, s2}
			sort.Ints(seasons)
			return parsedCoord{
				kind:        coordMultiSeason,
				seasons:     seasons,
				matchedText: text[loc[0]:loc[1]],
				tokenIndex:  tokenOffset(loc[0]),
			}
		}
	}

	// 9. Multi-episode without explicit season: Episodes 1-3 / Episodes 1 and 2
	// Also pair with an explicit single Season N elsewhere in the title (e.g. "Season 2 (Part 1) Episodes 1-3").
	if loc := reMultiEpOnly.FindStringSubmatchIndex(text); loc != nil {
		e1, _ := strconv.Atoi(text[loc[2]:loc[3]])
		e2 := firstCapturedInt(text, loc, 4, 6, 8)
		matchStr := text[loc[0]:loc[1]]
		if e1 >= 1 && e2 >= e1 && e2-e1 <= 25 && !followedByListNoun(text, loc[1]) {
			if singleSeason, ok := extractUniqueSeason(text); ok {
				return parsedCoord{
					kind:        coordMultiEpisode,
					seasons:     []int{singleSeason},
					episodes:    expandOrList(matchStr, e1, e2),
					matchedText: matchStr,
					tokenIndex:  tokenOffset(loc[0]),
					isSpecial:   singleSeason == 0,
				}
			}
			return parsedCoord{
				kind:        coordMultiEpisode,
				episodes:    expandOrList(matchStr, e1, e2),
				matchedText: matchStr,
				tokenIndex:  tokenOffset(loc[0]),
			}
		}
	}

	// 10. Single Episode without season: Episode 4 / Ep 4 / Ep4 / E04
	// Also pair with an explicit single Season N elsewhere in the title (e.g. "Season 2 (Part II) Episode 1").
	if loc := reEpOnly.FindStringSubmatchIndex(text); loc != nil {
		eStr := ""
		for g := 2; g+1 < len(loc); g += 2 {
			if loc[g] >= 0 {
				eStr = text[loc[g]:loc[g+1]]
				break
			}
		}
		if e, err := strconv.Atoi(eStr); err == nil && e >= 1 && e <= 300 {
			if singleSeason, ok := extractUniqueSeason(text); ok {
				return parsedCoord{
					kind:        coordSxE,
					seasons:     []int{singleSeason},
					episodes:    []int{e},
					matchedText: text[loc[0]:loc[1]],
					tokenIndex:  tokenOffset(loc[0]),
					isSpecial:   singleSeason == 0,
				}
			}
			return parsedCoord{
				kind:        coordEpisodeOnly,
				episodes:    []int{e},
				matchedText: text[loc[0]:loc[1]],
				tokenIndex:  tokenOffset(loc[0]),
			}
		}
	}

	// 11. Season only: Season 2 / S02 / S2
	if loc := reSeasonOnly.FindStringSubmatchIndex(text); loc != nil {
		sStr := ""
		if loc[2] >= 0 {
			sStr = text[loc[2]:loc[3]]
		} else if loc[4] >= 0 {
			sStr = text[loc[4]:loc[5]]
		}
		if s, err := strconv.Atoi(sStr); err == nil && s >= 0 && s <= 40 {
			return parsedCoord{
				kind:        coordSeasonOnly,
				seasons:     []int{s},
				matchedText: text[loc[0]:loc[1]],
				tokenIndex:  tokenOffset(loc[0]),
				isSpecial:   s == 0,
			}
		}
	}

	// 12. Special cue without explicit S00Exx
	if !reSpecialIgnore.MatchString(text) {
		if loc := reSpecialCue.FindStringIndex(text); loc != nil {
			return parsedCoord{
				kind:        coordSpecial,
				seasons:     []int{0},
				matchedText: strings.TrimSpace(text[loc[0]:loc[1]]),
				tokenIndex:  tokenOffset(loc[0]),
				isSpecial:   true,
			}
		}
	}

	return parsedCoord{}
}

func firstCapturedInt(s string, loc []int, groupStarts ...int) int {
	for _, g := range groupStarts {
		if g+1 < len(loc) && loc[g] >= 0 {
			n, _ := strconv.Atoi(s[loc[g]:loc[g+1]])
			return n
		}
	}
	return 0
}

func followedByListNoun(text string, endIdx int) bool {
	rest := strings.TrimSpace(text[endIdx:])
	if rest == "" {
		return false
	}
	nextTok := strings.Fields(rest)[0]
	switch nextTok {
	case "things", "reasons", "easter", "details", "moments", "facts", "secrets", "clues", "theories", "mistakes", "questions", "ways", "signs":
		return true
	}
	return false
}

func extractUniqueSeason(text string) (int, bool) {
	all := reSeasonOnly.FindAllStringSubmatch(text, -1)
	if len(all) == 0 {
		return 0, false
	}
	season := -1
	for _, m := range all {
		sStr := m[1]
		if sStr == "" {
			sStr = m[2]
		}
		s, err := strconv.Atoi(sStr)
		if err != nil || s < 0 || s > 40 {
			continue
		}
		if season == -1 {
			season = s
		} else if season != s {
			return 0, false
		}
	}
	if season == -1 {
		return 0, false
	}
	return season, true
}

func expandOrList(matchStr string, a, b int) []int {
	if strings.Contains(matchStr, " and ") || strings.Contains(matchStr, " & ") {
		if a == b {
			return []int{a}
		}
		return []int{a, b}
	}
	out := make([]int, 0, b-a+1)
	for i := a; i <= b; i++ {
		out = append(out, i)
	}
	return out
}

var commaDashSpaceReplacer = strings.NewReplacer(",", " ", "-", " ")

func extractAllInts(s string, minVal, maxVal int) []int {
	seen := make(map[int]struct{})
	var out []int
	for _, f := range strings.Fields(commaDashSpaceReplacer.Replace(s)) {
		n, err := strconv.Atoi(f)
		if err != nil {
			continue
		}
		if n >= minVal && n <= maxVal {
			if _, ok := seen[n]; !ok {
				seen[n] = struct{}{}
				out = append(out, n)
			}
		}
	}
	sort.Ints(out)
	return out
}

type episodeTitleMatch struct {
	entry           episodeEntry
	confidence      float64
	method          string
	ambiguous       bool
	isGenericSingle bool
}

var fillerSuffixTokens = map[string]struct{}{
	"explained": {}, "recap": {}, "breakdown": {}, "review": {}, "ending": {},
	"easter": {}, "eggs": {}, "summary": {}, "analysis": {}, "theories": {},
	"theory": {}, "hidden": {}, "details": {}, "things": {}, "you": {}, "missed": {},
	"trailer": {}, "teaser": {}, "bloopers": {}, "deleted": {}, "scenes": {},
	"behind": {}, "the": {}, "interview": {}, "featurette": {},
	"making": {}, "of": {}, "spoiler": {}, "spoilers": {}, "discussion": {},
	"episode": {}, "ep": {}, "season": {}, "full": {}, "complete": {}, "deep": {}, "dive": {},
}

var reChapterPrefix = regexp.MustCompile(`^chapter\s+(?:[a-z0-9]+)\s*[:\-]\s*`)

// matchEpisodeTitle checks Stage 5 episode Title & OriginalTitle against work episodes.
// If seasonFilter > 0, only episodes in that season are considered.
func matchEpisodeTitle(rawTitle string, w *workEntry, seasonFilter int) episodeTitleMatch {
	if len(w.episodes) == 0 {
		return episodeTitleMatch{}
	}

	normCollapsed := NormalizeText(rawTitle, true)
	normSplit := NormalizeText(rawTitle, false)
	if normCollapsed == "" {
		return episodeTitleMatch{}
	}

	// Build residual tokens by stripping work title/alias tokens, episode numbers, and filler suffixes.
	residualTokens := extractResidualEpisodeTokens(normCollapsed, w)
	residualStr := strings.Join(residualTokens, " ")
	residualSplitTokens := extractResidualEpisodeTokens(normSplit, w)
	residualSplitStr := strings.Join(residualSplitTokens, " ")
	fullTokens := strings.Fields(normCollapsed)

	type epScore struct {
		ep              episodeEntry
		score           float64
		method          string
		isGenericSingle bool
	}
	var matches []epScore

	for _, ep := range w.episodes {
		if seasonFilter > 0 && ep.rec.SeasonNumber != seasonFilter {
			continue
		}
		if ep.normTitle == "" && ep.normOrig == "" {
			continue
		}

		bestScore := 0.0
		bestMethod := ""
		bestGenericSingle := false

		candidates := ep.nameForms
		if len(candidates) == 0 {
			candidates = buildEpisodeNameForms(ep.rec.Title, ep.rec.OriginalTitle)
		}
		for _, cand := range candidates {
			if cand.norm == "" {
				continue
			}
			candTokCount := len(cand.tokens)
			isGenericSingle := cand.isGenericSingle

			// 1. Exact residual match (after removing show name + filler words).
			if residualStr != "" && (residualStr == cand.norm || residualSplitStr == cand.splitNorm) {
				score := 0.96
				if candTokCount >= 2 {
					score = 0.98
				}
				if score > bestScore {
					bestScore = score
					bestMethod = fmt.Sprintf("exact residual episode title match %q", cand.raw)
					bestGenericSingle = isGenericSingle
				}
				continue
			}

			// 2. Contiguous phrase match inside full title (for >= 2 token titles, or non-generic single unique words >= 6 chars).
			if candTokCount >= 2 || (!isGenericSingle && cand.normRuneLen >= 6) {
				if ContainsPhrase(normCollapsed, cand.norm) || ContainsPhrase(normSplit, cand.splitNorm) {
					score := 0.95
					if candTokCount >= 2 {
						score = 0.97
					}
					if score > bestScore {
						bestScore = score
						bestMethod = fmt.Sprintf("phrase match episode title %q", cand.raw)
						bestGenericSingle = isGenericSingle
					}
					continue
				}
			}

			// 3. High-threshold fuzzy episode title match when residual or sliding window is close.
			if cand.normRuneLen >= 6 && !isGenericSingle {
				if residualStr != "" && len(residualTokens) <= candTokCount+2 && hasAnyTokenOverlap(residualTokens, cand.tokens) {
					jac := TokenJaccard(residualTokens, cand.tokens)
					if jac >= 0.72 {
						sim := 0.5*jac + 0.5*LevenshteinSimilarity(residualStr, cand.norm)
						if sim >= 0.86 {
							score := 0.86 + 0.08*sim
							if score > bestScore {
								bestScore = score
								bestMethod = fmt.Sprintf("fuzzy residual episode title match %q (%.2f)", cand.raw, sim)
								bestGenericSingle = false
							}
						}
					}
				}
				// Sliding window check across full title tokens for embedded multi-word episode title typos,
				// skipping pure plural/singular inflection differences (e.g. "The Ghoul" vs "The Ghouls")
				// and known character/lore cue phrases without air-date corroboration.
				if candTokCount >= 2 && len(fullTokens) >= candTokCount {
					for i := 0; i <= len(fullTokens)-candTokCount; i++ {
						win := fullTokens[i : i+candTokCount]
						if !hasAnyTokenOverlap(win, cand.tokens) {
							continue
						}
						jac := TokenJaccard(win, cand.tokens)
						if jac < 0.74 {
							continue
						}
						winStr := strings.Join(win, " ")
						if isCueOrInflectionCollision(win, winStr, cand.tokens, cand.norm, w.cuePhrases) {
							continue
						}
						sim := 0.5*jac + 0.5*LevenshteinSimilarity(winStr, cand.norm)
						if sim >= 0.87 {
							score := 0.85 + 0.08*sim
							if score > bestScore {
								bestScore = score
								bestMethod = fmt.Sprintf("fuzzy phrase episode title match %q (%.2f)", cand.raw, sim)
								bestGenericSingle = false
							}
						}
					}
				}
			}
		}

		if bestScore > 0 {
			matches = append(matches, epScore{ep: ep, score: bestScore, method: bestMethod, isGenericSingle: bestGenericSingle})
		}
	}

	if len(matches) == 0 {
		return episodeTitleMatch{}
	}

	sort.Slice(matches, func(i, j int) bool {
		if math.Abs(matches[i].score-matches[j].score) > 1e-6 {
			return matches[i].score > matches[j].score
		}
		if matches[i].ep.rec.SeasonNumber != matches[j].ep.rec.SeasonNumber {
			return matches[i].ep.rec.SeasonNumber < matches[j].ep.rec.SeasonNumber
		}
		return matches[i].ep.rec.EpisodeNumber < matches[j].ep.rec.EpisodeNumber
	})

	if len(matches) >= 2 && math.Abs(matches[0].score-matches[1].score) < 0.02 {
		return episodeTitleMatch{ambiguous: true}
	}

	return episodeTitleMatch{
		entry:           matches[0].ep,
		confidence:      matches[0].score,
		method:          matches[0].method,
		isGenericSingle: matches[0].isGenericSingle,
	}
}

func hasAnyTokenOverlap(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}
	return false
}

type epNameForm struct {
	raw             string
	norm            string
	splitNorm       string
	tokens          []string
	normRuneLen     int
	isGenericSingle bool
}

func buildEpisodeNameForms(title, orig string) []epNameForm {
	var forms []epNameForm
	seen := make(map[string]struct{})
	appendForm := func(rawForm, splitSource, norm string) {
		if norm == "" {
			return
		}
		if _, ok := seen[norm]; ok {
			return
		}
		seen[norm] = struct{}{}
		toks := strings.Fields(norm)
		_, listedGeneric := genericSingleEpTitles[norm]
		forms = append(forms, epNameForm{
			raw:             rawForm,
			norm:            norm,
			splitNorm:       NormalizeText(splitSource, false),
			tokens:          toks,
			normRuneLen:     len([]rune(norm)),
			isGenericSingle: len(toks) == 1 && (listedGeneric || isCommonDictionaryWord(norm)),
		})
	}
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		appendForm(raw, raw, NormalizeText(raw, true))
		// Also strip "Chapter N: ..." prefixes common in Stranger Things, etc.
		low := strings.ToLower(FoldUnicode(raw))
		if stripped := reChapterPrefix.ReplaceAllString(low, ""); stripped != low {
			appendForm(strings.TrimSpace(stripped), stripped, NormalizeText(stripped, true))
		}
	}
	add(title)
	add(orig)
	return forms
}

func extractResidualEpisodeTokens(normTitle string, w *workEntry) []string {
	tokens := strings.Fields(normTitle)
	if len(tokens) == 0 {
		return nil
	}

	// Remove longest matching work name variant occurrence first.
	bestStart, bestLen := -1, 0
	for _, v := range w.variants {
		if len(v.tokens) == 0 {
			continue
		}
		if pos := containsTokenSlice(tokens, v.tokens); pos >= 0 && len(v.tokens) > bestLen {
			bestStart = pos
			bestLen = len(v.tokens)
		}
		if len(v.splitTokens) > 0 {
			if pos := containsTokenSlice(tokens, v.splitTokens); pos >= 0 && len(v.splitTokens) > bestLen {
				bestStart = pos
				bestLen = len(v.splitTokens)
			}
		}
	}
	if bestStart >= 0 {
		trimmed := make([]string, 0, len(tokens)-bestLen)
		trimmed = append(trimmed, tokens[:bestStart]...)
		trimmed = append(trimmed, tokens[bestStart+bestLen:]...)
		tokens = trimmed
	}

	// Strip trailing/leading filler words and SxxEyy / numeric markers while keeping middle words intact.
	isFiller := func(tok string) bool {
		if _, ok := fillerSuffixTokens[tok]; ok {
			return true
		}
		if reSxE.MatchString(tok) || reSeasonOnly.MatchString(tok) || reEpOnly.MatchString(tok) {
			return true
		}
		return false
	}
	for len(tokens) > 0 && isFiller(tokens[0]) {
		tokens = tokens[1:]
	}
	for len(tokens) > 0 && isFiller(tokens[len(tokens)-1]) {
		tokens = tokens[:len(tokens)-1]
	}

	// Also strip trailing filler clause after removing leading show name if multiple filler tokens remain at the end.
	out := make([]string, 0, len(tokens))
	for _, t := range tokens {
		if isFiller(t) {
			continue
		}
		out = append(out, t)
	}
	// If removing all filler words emptied out an episode title made of filler words (e.g. "The End"),
	// keep original non-show tokens before all-filler removal.
	if len(out) == 0 {
		return tokens
	}
	return out
}

// parseDate parses YYYY-MM-DD or RFC3339 timestamps into a UTC date.
func parseDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			t = t.UTC()
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), true
		}
	}
	if len(s) >= 10 {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), true
		}
	}
	return time.Time{}, false
}

func isSeasonPromoOrProduction(normTitle string, res domain.DiscoveredResource) bool {
	if isPreviewOrTheory(normTitle) {
		return true
	}
	cues := []string{
		"featurette", "behind the scenes", "bts", "making of", "set tour",
		"interview", "q and a", "panel", "comic con", "wrap", "underway",
		"get ready for", "ahead of", "before season", "meet the", "cast",
	}
	for _, c := range cues {
		if ContainsPhrase(normTitle, c) {
			return true
		}
	}
	if res.SourceKind == "api" && strings.HasPrefix(res.SourceRef, "tmdb:") {
		return true
	}
	return false
}

func episodeTitleAirDateCorroborated(ep episodeEntry, pubDate time.Time, hasPubDate bool) bool {
	if !hasPubDate || !ep.hasAirDate {
		return false
	}
	daysPast := pubDate.Sub(ep.airDate).Hours() / 24.0
	return daysPast >= -2 && daysPast <= 45
}

func isPreviewOrTheory(normTitle string) bool {
	cues := []string{
		"trailer", "teaser", "promo", "preview", "sneak peek", "first look",
		"theory", "theories", "prediction", "predictions", "speculation",
		"what to expect", "release date", "leak", "leaks", "rumor", "rumors",
		"countdown", "announcement",
	}
	for _, c := range cues {
		if ContainsPhrase(normTitle, c) {
			return true
		}
	}
	return false
}

// resolveEpisodeTarget combines Stage 4, Stage 5, and Stage 8 to determine PrimaryTarget,
// ExtraTargets, TargetConfidence, and air-date validation for a matched TV or Movie work.
type targetResolution struct {
	primary    domain.TargetSpec
	extras     []domain.TargetSpec
	confidence float64
	signals    []domain.MatchSignal
	rejected   bool
	ambiguous  bool
	reason     string
}

func resolveWorkTarget(res domain.DiscoveredResource, w *workEntry, coord parsedCoord) targetResolution {
	normTitle := NormalizeText(res.Title, true)
	previewOrTheory := isPreviewOrTheory(normTitle)
	pubDate, hasPubDate := parseDate(res.PublishedAt)

	if w.data.Item.Kind == domain.MediaKindMovie {
		return targetResolution{
			primary: domain.TargetSpec{
				Scope:    domain.TargetScopeMovie,
				Ordering: "aired",
			},
			confidence: 0.97,
			signals: []domain.MatchSignal{
				{Stage: "episodes", Text: "resolved movie target", Weight: 0.10},
			},
		}
	}

	var sigs []domain.MatchSignal

	// Helper to look up episode entry by (season, episode).
	findEp := func(season, epNum int) (episodeEntry, bool) {
		for _, ep := range w.episodes {
			if ep.rec.SeasonNumber == season && ep.rec.EpisodeNumber == epNum {
				return ep, true
			}
		}
		return episodeEntry{}, false
	}

	// Stage 8 pre-air check helper for an episode entry.
	checkPreAir := func(ep episodeEntry) (bool, string) {
		if !hasPubDate || !ep.hasAirDate {
			return true, ""
		}
		daysBefore := ep.airDate.Sub(pubDate).Hours() / 24.0
		if daysBefore > 14 && !previewOrTheory {
			return false, fmt.Sprintf(
				"pre-air mismatch: resource published %s is %.0f days before S%02dE%02d air date %s",
				pubDate.Format("2006-01-02"), daysBefore, ep.rec.SeasonNumber, ep.rec.EpisodeNumber, ep.airDate.Format("2006-01-02"),
			)
		}
		return true, ""
	}

	// Stage 5: Episode title matching (constrained to coord season if explicit).
	seasonFilter := 0
	if len(coord.seasons) == 1 && (coord.kind == coordSeasonOnly || coord.kind == coordSxE || coord.kind == coordMultiEpisode) {
		seasonFilter = coord.seasons[0]
	}
	epTitleRes := matchEpisodeTitle(res.Title, w, seasonFilter)

	switch coord.kind {
	case coordSxE:
		s, e := coord.seasons[0], coord.episodes[0]
		ordering := "aired"
		conf := 0.97
		sigs = append(sigs, domain.MatchSignal{
			Stage:  "episodes",
			Text:   fmt.Sprintf("extracted explicit S%02dE%02d (%s)", s, e, coord.matchedText),
			Weight: 0.15,
		})
		if ep, ok := findEp(s, e); ok {
			if ep.rec.Ordering != "" {
				ordering = ep.rec.Ordering
			}
			if okAir, reason := checkPreAir(ep); !okAir {
				sigs = append(sigs, domain.MatchSignal{Stage: "air_date", Text: reason, Weight: -1.0})
				return targetResolution{rejected: true, reason: reason, signals: sigs}
			}
			if hasPubDate && ep.hasAirDate {
				sigs = append(sigs, domain.MatchSignal{Stage: "air_date", Text: "air-date check passed", Weight: 0.05})
			}
			if epTitleRes.entry.rec.EpisodeNumber == e && epTitleRes.entry.rec.SeasonNumber == s && epTitleRes.confidence > 0 {
				conf = 0.99
				sigs = append(sigs, domain.MatchSignal{Stage: "episodes", Text: epTitleRes.method, Weight: 0.10})
			}
		} else if len(w.episodes) > 0 && s > w.maxSeason && w.maxSeason > 0 {
			// Check if season exists in summaries or episodes; slightly lower confidence if season/episode not cached yet.
			conf = 0.88
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "episodes",
				Text:   fmt.Sprintf("S%02dE%02d not yet in local episode cache", s, e),
				Weight: -0.05,
			})
		}
		return targetResolution{
			primary: domain.TargetSpec{
				Scope:    domain.TargetScopeEpisode,
				Season:   domain.IntPtr(s),
				Episode:  domain.IntPtr(e),
				Ordering: ordering,
			},
			confidence: conf,
			signals:    sigs,
		}

	case coordMultiEpisode:
		if len(coord.seasons) == 1 {
			s := coord.seasons[0]
			eps := coord.episodes
			if ep, ok := findEp(s, eps[0]); ok {
				if okAir, reason := checkPreAir(ep); !okAir {
					sigs = append(sigs, domain.MatchSignal{Stage: "air_date", Text: reason, Weight: -1.0})
					return targetResolution{rejected: true, reason: reason, signals: sigs}
				}
			}
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "episodes",
				Text:   fmt.Sprintf("extracted multi-episode S%02dE%02d..E%02d (%d episodes)", s, eps[0], eps[len(eps)-1], len(eps)),
				Weight: 0.14,
			})
			var extras []domain.TargetSpec
			for _, e := range eps[1:] {
				extras = append(extras, domain.TargetSpec{
					Scope:    domain.TargetScopeEpisode,
					Season:   domain.IntPtr(s),
					Episode:  domain.IntPtr(e),
					Ordering: "aired",
				})
			}
			return targetResolution{
				primary: domain.TargetSpec{
					Scope:    domain.TargetScopeEpisode,
					Season:   domain.IntPtr(s),
					Episode:  domain.IntPtr(eps[0]),
					Ordering: "aired",
				},
				extras:     extras,
				confidence: 0.95,
				signals:    sigs,
			}
		}
		// Multi-episode without season (e.g. "Episodes 1-3").
		e1 := coord.episodes[0]
		inferredSeason, inferredConf, airSigs, rejReason, isAmb := inferSeasonForEpisode(w, e1, pubDate, hasPubDate, previewOrTheory)
		sigs = append(sigs, airSigs...)
		if rejReason != "" {
			return targetResolution{rejected: true, ambiguous: isAmb, reason: rejReason, signals: sigs}
		}
		var extras []domain.TargetSpec
		for _, e := range coord.episodes[1:] {
			extras = append(extras, domain.TargetSpec{
				Scope:    domain.TargetScopeEpisode,
				Season:   domain.IntPtr(inferredSeason),
				Episode:  domain.IntPtr(e),
				Ordering: "aired",
			})
		}
		return targetResolution{
			primary: domain.TargetSpec{
				Scope:    domain.TargetScopeEpisode,
				Season:   domain.IntPtr(inferredSeason),
				Episode:  domain.IntPtr(e1),
				Ordering: "aired",
			},
			extras:     extras,
			confidence: inferredConf,
			signals:    sigs,
		}

	case coordSeasonFinale:
		s := coord.seasons[0]
		seasonEps := w.episodesBySeason[s]
		summary, hasSummary := w.seasonSummaries[s]
		if len(seasonEps) > 0 {
			// Find max aired episode <= pubDate + 14d (or max episode if pubDate missing or preview/theory).
			var chosen *episodeEntry
			allPreAir := hasPubDate && !previewOrTheory
			for i := range seasonEps {
				ep := &seasonEps[i]
				if hasPubDate && ep.hasAirDate {
					daysBefore := ep.airDate.Sub(pubDate).Hours() / 24.0
					if daysBefore <= 14 {
						allPreAir = false
						chosen = ep
					} else if previewOrTheory {
						chosen = ep
					}
				} else {
					allPreAir = false
					chosen = ep
				}
			}
			if allPreAir && chosen == nil {
				firstEp := seasonEps[0]
				reason := fmt.Sprintf(
					"pre-air mismatch: resource published %s before Season %d finale aired (%s)",
					pubDate.Format("2006-01-02"), s, seasonEps[len(seasonEps)-1].airDate.Format("2006-01-02"),
				)
				if firstEp.hasAirDate {
					sigs = append(sigs, domain.MatchSignal{Stage: "air_date", Text: reason, Weight: -1.0})
					return targetResolution{rejected: true, reason: reason, signals: sigs}
				}
			}
			if chosen == nil {
				chosen = &seasonEps[len(seasonEps)-1]
			}
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "episodes",
				Text:   fmt.Sprintf("season %d finale resolved to max aired episode S%02dE%02d", s, s, chosen.rec.EpisodeNumber),
				Weight: 0.14,
			})
			return targetResolution{
				primary: domain.TargetSpec{
					Scope:    domain.TargetScopeEpisode,
					Season:   domain.IntPtr(s),
					Episode:  domain.IntPtr(chosen.rec.EpisodeNumber),
					Ordering: chosen.rec.Ordering,
				},
				confidence: 0.94,
				signals:    sigs,
			}
		}
		if hasSummary && summary.IsComplete && summary.EpisodeCount > 0 {
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "episodes",
				Text:   fmt.Sprintf("season %d finale resolved via complete season summary to S%02dE%02d", s, s, summary.EpisodeCount),
				Weight: 0.12,
			})
			return targetResolution{
				primary: domain.TargetSpec{
					Scope:    domain.TargetScopeEpisode,
					Season:   domain.IntPtr(s),
					Episode:  domain.IntPtr(summary.EpisodeCount),
					Ordering: "aired",
				},
				confidence: 0.92,
				signals:    sigs,
			}
		}
		sigs = append(sigs, domain.MatchSignal{
			Stage:  "episodes",
			Text:   fmt.Sprintf("season %d finale unresolved to episode; falling back to season scope", s),
			Weight: 0.05,
		})
		return targetResolution{
			primary: domain.TargetSpec{
				Scope:    domain.TargetScopeSeason,
				Season:   domain.IntPtr(s),
				Ordering: "aired",
			},
			confidence: 0.80,
			signals:    sigs,
		}

	case coordSeasonPremiere:
		s := coord.seasons[0]
		if ep, ok := findEp(s, 1); ok {
			if okAir, reason := checkPreAir(ep); !okAir {
				sigs = append(sigs, domain.MatchSignal{Stage: "air_date", Text: reason, Weight: -1.0})
				return targetResolution{rejected: true, reason: reason, signals: sigs}
			}
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "episodes",
				Text:   fmt.Sprintf("season %d premiere resolved to S%02dE01", s, s),
				Weight: 0.14,
			})
			return targetResolution{
				primary: domain.TargetSpec{
					Scope:    domain.TargetScopeEpisode,
					Season:   domain.IntPtr(s),
					Episode:  domain.IntPtr(1),
					Ordering: ep.rec.Ordering,
				},
				confidence: 0.94,
				signals:    sigs,
			}
		}
		sigs = append(sigs, domain.MatchSignal{
			Stage:  "episodes",
			Text:   fmt.Sprintf("season %d premiere resolved to season %d", s, s),
			Weight: 0.08,
		})
		return targetResolution{
			primary: domain.TargetSpec{
				Scope:    domain.TargetScopeSeason,
				Season:   domain.IntPtr(s),
				Ordering: "aired",
			},
			confidence: 0.85,
			signals:    sigs,
		}

	case coordMultiSeason:
		extras := make([]domain.TargetSpec, 0, len(coord.seasons))
		for _, s := range coord.seasons {
			extras = append(extras, domain.TargetSpec{
				Scope:    domain.TargetScopeSeason,
				Season:   domain.IntPtr(s),
				Ordering: "aired",
			})
		}
		sigs = append(sigs, domain.MatchSignal{
			Stage:  "episodes",
			Text:   fmt.Sprintf("multi-season recap/coverage (%v) mapped to series with %d season extra_targets", coord.seasons, len(extras)),
			Weight: 0.12,
		})
		return targetResolution{
			primary: domain.TargetSpec{
				Scope:    domain.TargetScopeSeries,
				Ordering: "aired",
			},
			extras:     extras,
			confidence: 0.94,
			signals:    sigs,
		}

	case coordEpisodeOnly:
		e := coord.episodes[0]
		// Stage 5 episode title check can disambiguate the missing season cleanly.
		if epTitleRes.confidence > 0 && epTitleRes.entry.rec.EpisodeNumber == e {
			ep := epTitleRes.entry
			if okAir, reason := checkPreAir(ep); !okAir {
				sigs = append(sigs, domain.MatchSignal{Stage: "air_date", Text: reason, Weight: -1.0})
				return targetResolution{rejected: true, reason: reason, signals: sigs}
			}
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "episodes",
				Text:   fmt.Sprintf("episode %d disambiguated to S%02dE%02d via %s", e, ep.rec.SeasonNumber, e, epTitleRes.method),
				Weight: 0.15,
			})
			return targetResolution{
				primary: domain.TargetSpec{
					Scope:    domain.TargetScopeEpisode,
					Season:   domain.IntPtr(ep.rec.SeasonNumber),
					Episode:  domain.IntPtr(e),
					Ordering: ep.rec.Ordering,
				},
				confidence: epTitleRes.confidence,
				signals:    sigs,
			}
		}

		inferredSeason, inferredConf, airSigs, rejReason, isAmb := inferSeasonForEpisode(w, e, pubDate, hasPubDate, previewOrTheory)
		sigs = append(sigs, airSigs...)
		if rejReason != "" {
			return targetResolution{rejected: true, ambiguous: isAmb, reason: rejReason, signals: sigs}
		}
		return targetResolution{
			primary: domain.TargetSpec{
				Scope:    domain.TargetScopeEpisode,
				Season:   domain.IntPtr(inferredSeason),
				Episode:  domain.IntPtr(e),
				Ordering: "aired",
			},
			confidence: inferredConf,
			signals:    sigs,
		}

	case coordSeasonOnly:
		s := coord.seasons[0]
		// Check if Stage 5 episode title inside Season s pinpoints a distinct (non-generic or air-date-confirmed) episode!
		if epTitleRes.confidence > 0 && epTitleRes.entry.rec.SeasonNumber == s &&
			(!epTitleRes.isGenericSingle || episodeTitleAirDateCorroborated(epTitleRes.entry, pubDate, hasPubDate)) {
			ep := epTitleRes.entry
			if okAir, reason := checkPreAir(ep); !okAir {
				sigs = append(sigs, domain.MatchSignal{Stage: "air_date", Text: reason, Weight: -1.0})
				return targetResolution{rejected: true, reason: reason, signals: sigs}
			}
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "episodes",
				Text:   fmt.Sprintf("season %d narrowed to S%02dE%02d via %s", s, s, ep.rec.EpisodeNumber, epTitleRes.method),
				Weight: 0.15,
			})
			return targetResolution{
				primary: domain.TargetSpec{
					Scope:    domain.TargetScopeEpisode,
					Season:   domain.IntPtr(s),
					Episode:  domain.IntPtr(ep.rec.EpisodeNumber),
					Ordering: ep.rec.Ordering,
				},
				confidence: epTitleRes.confidence,
				signals:    sigs,
			}
		}

		// Pre-air check for whole season when all episodes in season s are >14 days in the future.
		// Allow official featurettes, BTS, trailers, teasers, panels, and "get ready for" recaps released pre-season.
		if hasPubDate && !isSeasonPromoOrProduction(normTitle, res) && len(w.episodesBySeason[s]) > 0 {
			earliest := w.episodesBySeason[s][0]
			if earliest.hasAirDate {
				daysBefore := earliest.airDate.Sub(pubDate).Hours() / 24.0
				if daysBefore > 14 {
					reason := fmt.Sprintf("pre-air mismatch: resource published %s is %.0f days before Season %d premiere (%s)",
						pubDate.Format("2006-01-02"), daysBefore, s, earliest.airDate.Format("2006-01-02"))
					sigs = append(sigs, domain.MatchSignal{Stage: "air_date", Text: reason, Weight: -1.0})
					return targetResolution{rejected: true, reason: reason, signals: sigs}
				}
			}
		}

		seasonConf := 0.95
		if w.maxSeason > 0 && s > w.maxSeason {
			seasonConf = 0.86
		}
		sigs = append(sigs, domain.MatchSignal{
			Stage:  "episodes",
			Text:   fmt.Sprintf("extracted season target S%02d (%s)", s, coord.matchedText),
			Weight: 0.12,
		})
		return targetResolution{
			primary: domain.TargetSpec{
				Scope:    domain.TargetScopeSeason,
				Season:   domain.IntPtr(s),
				Ordering: "aired",
			},
			confidence: seasonConf,
			signals:    sigs,
		}

	case coordSpecial:
		if epTitleRes.confidence > 0 && (epTitleRes.entry.rec.IsSpecial || epTitleRes.entry.rec.SeasonNumber == 0) {
			ep := epTitleRes.entry
			if okAir, reason := checkPreAir(ep); !okAir {
				sigs = append(sigs, domain.MatchSignal{Stage: "air_date", Text: reason, Weight: -1.0})
				return targetResolution{rejected: true, reason: reason, signals: sigs}
			}
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "episodes",
				Text:   fmt.Sprintf("matched special episode S00E%02d via %s", ep.rec.EpisodeNumber, epTitleRes.method),
				Weight: 0.14,
			})
			return targetResolution{
				primary: domain.TargetSpec{
					Scope:    domain.TargetScopeEpisode,
					Season:   domain.IntPtr(0),
					Episode:  domain.IntPtr(ep.rec.EpisodeNumber),
					Ordering: ep.rec.Ordering,
				},
				confidence: epTitleRes.confidence,
				signals:    sigs,
			}
		}
		if len(w.specials) == 1 {
			sp := w.specials[0]
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "episodes",
				Text:   fmt.Sprintf("special resolved to sole special S00E%02d", sp.rec.EpisodeNumber),
				Weight: 0.08,
			})
			return targetResolution{
				primary: domain.TargetSpec{
					Scope:    domain.TargetScopeEpisode,
					Season:   domain.IntPtr(0),
					Episode:  domain.IntPtr(sp.rec.EpisodeNumber),
					Ordering: sp.rec.Ordering,
				},
				confidence: 0.86,
				signals:    sigs,
			}
		}
		sigs = append(sigs, domain.MatchSignal{
			Stage:  "episodes",
			Text:   "special cue resolved to specials season S00",
			Weight: 0.06,
		})
		return targetResolution{
			primary: domain.TargetSpec{
				Scope:    domain.TargetScopeSeason,
				Season:   domain.IntPtr(0),
				Ordering: "aired",
			},
			confidence: 0.82,
			signals:    sigs,
		}

	default:
		// No explicit season/episode coordinate in Stage 4: try Stage 5 episode title matching.
		if epTitleRes.ambiguous {
			reason := "episode title matched multiple episodes equally across seasons"
			sigs = append(sigs, domain.MatchSignal{Stage: "episodes", Text: reason, Weight: -0.5})
			return targetResolution{rejected: true, ambiguous: true, reason: reason, signals: sigs}
		}
		if epTitleRes.confidence > 0 {
			ep := epTitleRes.entry
			if okAir, reason := checkPreAir(ep); !okAir {
				sigs = append(sigs, domain.MatchSignal{Stage: "air_date", Text: reason, Weight: -1.0})
				return targetResolution{rejected: true, reason: reason, signals: sigs}
			}
			epConf := epTitleRes.confidence
			if epTitleRes.isGenericSingle && !episodeTitleAirDateCorroborated(ep, pubDate, hasPubDate) {
				if epConf > 0.82 {
					epConf = 0.82
				}
				sigs = append(sigs, domain.MatchSignal{
					Stage:  "episodes",
					Text:   fmt.Sprintf("generic 1-word episode title %q capped without air-date corroboration", ep.rec.Title),
					Weight: -0.10,
				})
			}
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "episodes",
				Text:   fmt.Sprintf("%s -> S%02dE%02d", epTitleRes.method, ep.rec.SeasonNumber, ep.rec.EpisodeNumber),
				Weight: 0.15,
			})
			return targetResolution{
				primary: domain.TargetSpec{
					Scope:    domain.TargetScopeEpisode,
					Season:   domain.IntPtr(ep.rec.SeasonNumber),
					Episode:  domain.IntPtr(ep.rec.EpisodeNumber),
					Ordering: ep.rec.Ordering,
				},
				confidence: epConf,
				signals:    sigs,
			}
		}

		// Series-level fallback for TV work.
		conf := 0.86
		if ContainsPhrase(normTitle, "complete series") || ContainsPhrase(normTitle, "full series") ||
			ContainsPhrase(normTitle, "entire series") || ContainsPhrase(normTitle, "series recap") ||
			ContainsPhrase(normTitle, "all seasons") || ContainsPhrase(normTitle, "timeline") {
			conf = 0.94
			sigs = append(sigs, domain.MatchSignal{Stage: "episodes", Text: "explicit series-level scope cue", Weight: 0.10})
		} else {
			sigs = append(sigs, domain.MatchSignal{Stage: "episodes", Text: "no season/episode coordinate; defaulting to series target", Weight: 0.04})
		}
		return targetResolution{
			primary: domain.TargetSpec{
				Scope:    domain.TargetScopeSeries,
				Ordering: "aired",
			},
			confidence: conf,
			signals:    sigs,
		}
	}
}

func inferSeasonForEpisode(
	w *workEntry,
	epNum int,
	pubDate time.Time,
	hasPubDate bool,
	previewOrTheory bool,
) (season int, confidence float64, sigs []domain.MatchSignal, rejectReason string, isAmbiguous bool) {
	cands := w.episodesByNum[epNum]
	if len(cands) == 0 {
		if len(w.episodes) == 0 {
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "episodes",
				Text:   fmt.Sprintf("episode %d inferred as S01E%02d without cached episode metadata", epNum, epNum),
				Weight: 0.04,
			})
			return 1, 0.78, sigs, "", false
		}
		if w.maxSeason <= 1 {
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "episodes",
				Text:   fmt.Sprintf("episode %d inferred as S01E%02d for single-season work", epNum, epNum),
				Weight: 0.05,
			})
			return 1, 0.82, sigs, "", false
		}
		reason := fmt.Sprintf("episode %d not found in multi-season work catalogue", epNum)
		sigs = append(sigs, domain.MatchSignal{Stage: "episodes", Text: reason, Weight: -0.5})
		return 0, 0, sigs, reason, true
	}

	if hasPubDate {
		type airCandidate struct {
			ep       episodeEntry
			daysPast float64
		}
		var within30 []airCandidate
		var priorAired []airCandidate
		var futureOnly []episodeEntry

		for _, ep := range cands {
			if !ep.hasAirDate {
				priorAired = append(priorAired, airCandidate{ep: ep, daysPast: 99999})
				continue
			}
			daysPast := pubDate.Sub(ep.airDate).Hours() / 24.0
			if daysPast < -14 {
				futureOnly = append(futureOnly, ep)
				continue
			}
			priorAired = append(priorAired, airCandidate{ep: ep, daysPast: daysPast})
			if daysPast >= -1 && daysPast <= 30 {
				within30 = append(within30, airCandidate{ep: ep, daysPast: daysPast})
			}
		}

		if len(within30) == 1 {
			picked := within30[0]
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "air_date",
				Text:   fmt.Sprintf("inferred season %d via closest prior air date (%.0f days before publish)", picked.ep.rec.SeasonNumber, math.Max(0, picked.daysPast)),
				Weight: 0.12,
			})
			return picked.ep.rec.SeasonNumber, 0.91, sigs, "", false
		}
		if len(within30) > 1 {
			sort.Slice(within30, func(i, j int) bool {
				return math.Abs(within30[i].daysPast) < math.Abs(within30[j].daysPast)
			})
			if math.Abs(within30[1].daysPast-within30[0].daysPast) >= 3 {
				picked := within30[0]
				sigs = append(sigs, domain.MatchSignal{
					Stage:  "air_date",
					Text:   fmt.Sprintf("inferred season %d via closest prior air date (%.0f days)", picked.ep.rec.SeasonNumber, math.Max(0, picked.daysPast)),
					Weight: 0.10,
				})
				return picked.ep.rec.SeasonNumber, 0.90, sigs, "", false
			}
		}

		if len(priorAired) == 0 && len(futureOnly) > 0 && !previewOrTheory {
			ep := futureOnly[0]
			daysBefore := ep.airDate.Sub(pubDate).Hours() / 24.0
			reason := fmt.Sprintf("pre-air mismatch: resource published %s is %.0f days before S%02dE%02d air date %s",
				pubDate.Format("2006-01-02"), daysBefore, ep.rec.SeasonNumber, epNum, ep.airDate.Format("2006-01-02"))
			sigs = append(sigs, domain.MatchSignal{Stage: "air_date", Text: reason, Weight: -1.0})
			return 0, 0, sigs, reason, false
		}

		if len(priorAired) == 1 {
			picked := priorAired[0]
			sigs = append(sigs, domain.MatchSignal{
				Stage:  "air_date",
				Text:   fmt.Sprintf("inferred season %d as sole aired candidate for episode %d (>30d gap)", picked.ep.rec.SeasonNumber, epNum),
				Weight: 0.06,
			})
			return picked.ep.rec.SeasonNumber, 0.85, sigs, "", false
		}

		if len(priorAired) > 1 {
			// If latest aired season was reasonably recent (<= 90d) while previous was >= 180d earlier,
			// infer latest season with lower confidence < 0.90; otherwise reject as ambiguous.
			sort.Slice(priorAired, func(i, j int) bool {
				return priorAired[i].daysPast < priorAired[j].daysPast
			})
			if priorAired[0].daysPast <= 90 && priorAired[1].daysPast-priorAired[0].daysPast >= 180 {
				picked := priorAired[0]
				sigs = append(sigs, domain.MatchSignal{
					Stage:  "air_date",
					Text:   fmt.Sprintf("inferred season %d (%.0f days since air date, >30d window)", picked.ep.rec.SeasonNumber, picked.daysPast),
					Weight: 0.05,
				})
				return picked.ep.rec.SeasonNumber, 0.84, sigs, "", false
			}
			reason := fmt.Sprintf("episode %d is ambiguous across %d aired seasons without season number or <=30d air-date proximity", epNum, len(priorAired))
			sigs = append(sigs, domain.MatchSignal{Stage: "air_date", Text: reason, Weight: -0.5})
			return 0, 0, sigs, reason, true
		}
	}

	// Missing publish date.
	if len(cands) == 1 {
		picked := cands[0]
		sigs = append(sigs, domain.MatchSignal{
			Stage:  "episodes",
			Text:   fmt.Sprintf("inferred season %d as sole season containing episode %d (no publish date)", picked.rec.SeasonNumber, epNum),
			Weight: 0.05,
		})
		return picked.rec.SeasonNumber, 0.84, sigs, "", false
	}

	reason := fmt.Sprintf("episode %d is ambiguous across %d seasons without season number or publish date", epNum, len(cands))
	sigs = append(sigs, domain.MatchSignal{Stage: "episodes", Text: reason, Weight: -0.5})
	return 0, 0, sigs, reason, true
}

func isCueOrInflectionCollision(win []string, winStr string, candTokens []string, candNorm string, cuePhrases []string) bool {
	if winStr == "" || winStr == candNorm {
		return false
	}
	for _, cue := range cuePhrases {
		if cue == winStr {
			return true
		}
	}
	if winStr+"s" == candNorm || candNorm+"s" == winStr || winStr+"es" == candNorm || candNorm+"es" == winStr {
		return true
	}
	if len(win) == len(candTokens) && len(win) >= 2 {
		samePrefix := true
		for i := 0; i < len(win)-1; i++ {
			if win[i] != candTokens[i] {
				samePrefix = false
				break
			}
		}
		if samePrefix {
			lw, lc := win[len(win)-1], candTokens[len(candTokens)-1]
			if lw+"s" == lc || lc+"s" == lw || lw+"es" == lc || lc+"es" == lw {
				return true
			}
		}
	}
	return false
}
