package match

import (
	"strings"
	"unicode"
)

// SyntaxToken represents one token extracted from original text while preserving
// casing, punctuation delimiters, and segment boundaries.
type SyntaxToken struct {
	Raw          string
	Norm         string
	SplitNorm    string
	Index        int
	SegmentIndex int
	IsAllCaps    bool
	IsTitleCase  bool
	IsLower      bool
	IsNumeric    bool
	DelimBefore  bool // preceded by :, |, (, [, ", or spaced dash / em-dash
	DelimAfter   bool // followed by :, |, (, [, ", ), ], or spaced dash / em-dash
	PrepBefore   bool // immediately preceded by comma/dash/quote/colon
	AfterText    string
	BeforeText   string
}

// SyntaxDoc holds original-case tokens and segment structure for a resource title or description.
type SyntaxDoc struct {
	Raw               string
	Tokens            []SyntaxToken
	WholeTitleAllCaps bool
	HasMultipleSegs   bool
}

var (
	prepositionTriggers = setOf(
		"in", "into", "inside", "at", "from", "to", "around", "behind", "near",
		"outside", "through", "under", "over", "across", "on", "upon", "by",
		"with", "without", "about", "of", "for", "against", "between", "among",
	)

	fromLeftTriggers = setOf(
		"stories", "story", "inspiration", "inspired", "scenes", "scene", "clips", "clip",
		"quotes", "quote", "announcement", "message", "letter", "call", "lessons", "lesson",
		"takeaways", "details", "moments", "photos", "cast", "actors", "away", "apart",
		"aside", "different", "made", "adapted", "based", "coming", "fall", "fallout",
		"escape", "far", "down", "up", "out", "back", "react", "reacting", "reacts",
		"straight", "directly", "learned", "deleted", "cut", "hidden", "secrets",
	)

	fromRightDetOrPronoun = setOf(
		"the", "a", "an", "my", "our", "your", "his", "her", "their", "its",
		"this", "that", "these", "those", "every", "all", "some", "each", "any",
	)

	youLeftTriggers = setOf(
		"what", "everything", "things", "details", "secrets", "clues", "reasons", "moments",
		"all", "if", "when", "did", "do", "does", "can", "could", "would", "should",
		"will", "have", "are", "were", "thank", "for", "before", "with", "about",
		"to", "why", "how", "where", "that", "anything", "something", "nothing",
		"see", "saw", "told", "showed", "asked", "need", "want", "tell",
	)

	youRightTriggers = setOf(
		"missed", "need", "should", "must", "know", "think", "see", "saw", "got",
		"were", "are", "have", "had", "wont", "dont", "didnt", "cant", "can",
		"will", "would", "might", "notice", "noticed", "remember", "forgot", "expect",
	)

	seeRightTriggers = setOf(
		"why", "how", "what", "if", "when", "who", "where", "the", "a", "an",
		"this", "that", "it", "him", "her", "them", "all", "more", "you", "me", "us",
	)

	seeLeftTriggers = setOf(
		"to", "you", "we", "they", "can", "will", "could", "would", "should",
		"didnt", "dont", "cant", "lets", "must", "might",
	)

	lostRightTriggers = setOf(
		"in", "the", "a", "an", "his", "her", "their", "my", "our", "all", "it", "to",
		"footage", "media", "tapes", "episode", "episodes", "scenes", "scene",
	)

	lostLeftTriggers = setOf(
		"get", "getting", "got", "was", "were", "is", "are", "been", "be", "all", "have", "has",
	)

	adjLeftDetTriggers = setOf(
		"the", "a", "an", "very", "so", "too", "most", "more", "this", "that",
		"his", "her", "their", "its", "our", "my", "your",
	)

	adjRightHeadNouns = setOf(
		"truth", "truths", "side", "sides", "secret", "secrets", "past", "history",
		"origin", "origins", "meaning", "theory", "theories", "matter", "knight",
		"souls", "soul", "shadows", "shadow", "winds", "crystal", "harvest", "skies",
		"tower", "ages", "age", "web", "humor", "comedy", "fantasy", "angel",
		"phoenix", "horse", "place", "world", "mind", "heart", "times", "days",
		"nights", "way", "path", "power", "force", "twist", "twists", "magic",
		"art", "turn", "turns", "future", "legacy", "reality", "nature",
	)

	nounRightComplementHeads = setOf(
		"package", "pay", "agreement", "market", "music", "room", "space", "hours",
		"depot", "truth", "side", "producer", "producers", "building", "work", "job",
		"meeting", "party", "manager", "assistant",
	)

	// nonTitlePrefixWords are words that legitimately precede a show title without making it an ordinary-noun phrase.
	titleSafePrefixWords = setOf(
		"official", "watch", "new", "full", "complete", "entire", "every", "inside",
		"behind", "making", "analyzing", "explaining", "recapping", "reviewing",
		"netflix", "hbo", "max", "apple", "amazon", "prime", "amc", "fx", "bbc", "nbc",
	)

	coordAndExtrasStop = setOf(
		"season", "seasons", "episode", "episodes", "ep", "eps", "series", "movie", "film",
		"explained", "ending", "finale", "premiere", "recap", "breakdown", "review",
		"analysis", "theory", "theories", "prediction", "predictions", "trailer", "teaser",
		"featurette", "interview", "bloopers", "gag", "deleted", "behind", "making",
		"easter", "hidden", "details", "things", "everything", "what", "why", "how",
		"all", "top", "best", "official", "full", "complete", "first", "sneak", "special",
		"vs", "versus", "comparing", "comparison",
	)

	phraseConnectorWords = setOf("of", "the", "and", "in", "on", "at", "to", "for", "with", "from", "till", "until", "a", "an")

	syntaxInitialismsReplacer = strings.NewReplacer("U.S.A.", "USA", "U.S.", "US", "U.K.", "UK", "u.s.a.", "usa", "u.s.", "us", "u.k.", "uk")
)

// AnalyzeSyntax parses raw text preserving case, delimiters, and title segments.
func AnalyzeSyntax(raw string) SyntaxDoc {
	folded := FoldUnicode(raw)
	doc := SyntaxDoc{Raw: raw}
	if strings.TrimSpace(folded) == "" {
		return doc
	}

	if strings.ContainsRune(folded, '.') {
		folded = syntaxInitialismsReplacer.Replace(folded)
	}
	runes := []rune(folded)
	n := len(runes)

	seg := 0
	var between strings.Builder
	i := 0
	for i < n {
		r := runes[i]
		if r == '&' {
			before := between.String()
			between.Reset()
			if hasSegmentDelimiter(before) {
				seg++
			}
			doc.Tokens = append(doc.Tokens, SyntaxToken{
				Raw:          "&",
				Norm:         "and",
				SplitNorm:    "and",
				Index:        len(doc.Tokens),
				SegmentIndex: seg,
				DelimBefore:  hasAnyDelimiter(before),
				BeforeText:   before,
			})
			i++
			continue
		}
		if isAlphaNum(r) {
			before := between.String()
			between.Reset()
			if hasSegmentDelimiter(before) && len(doc.Tokens) > 0 {
				seg++
			}
			start := i
			for i < n {
				if isAlphaNum(runes[i]) {
					i++
					continue
				}
				if runes[i] == '\'' && i+1 < n && isAlphaNum(runes[i+1]) {
					i++
					continue
				}
				break
			}
			rawTok := string(runes[start:i])
			normTok := NormalizeText(rawTok, true)
			splitTok := NormalizeText(rawTok, false)
			if normTok == "" {
				continue
			}
			isAllCaps, isTitle, isLower, isNum := classifyTokenCase(rawTok)
			tok := SyntaxToken{
				Raw:          rawTok,
				Norm:         normTok,
				SplitNorm:    splitTok,
				Index:        len(doc.Tokens),
				SegmentIndex: seg,
				IsAllCaps:    isAllCaps,
				IsTitleCase:  isTitle,
				IsLower:      isLower,
				IsNumeric:    isNum,
				DelimBefore:  hasAnyDelimiter(before),
				BeforeText:   before,
			}
			doc.Tokens = append(doc.Tokens, tok)
			continue
		}
		between.WriteRune(r)
		i++
	}

	trailing := between.String()
	for idx := range doc.Tokens {
		if idx+1 < len(doc.Tokens) {
			doc.Tokens[idx].AfterText = doc.Tokens[idx+1].BeforeText
			doc.Tokens[idx].DelimAfter = doc.Tokens[idx+1].DelimBefore
		} else {
			doc.Tokens[idx].AfterText = trailing
			doc.Tokens[idx].DelimAfter = true
		}
		if idx == 0 {
			doc.Tokens[idx].DelimBefore = true
		}
	}

	alphaCount := 0
	allCapsCount := 0
	for _, tok := range doc.Tokens {
		if !tok.IsNumeric && tok.Raw != "&" {
			alphaCount++
			if tok.IsAllCaps {
				allCapsCount++
			}
		}
	}
	doc.WholeTitleAllCaps = alphaCount >= 3 && allCapsCount == alphaCount
	doc.HasMultipleSegs = seg > 0
	return doc
}

func classifyTokenCase(raw string) (allCaps, titleCase, lower, numeric bool) {
	letters := 0
	uppers := 0
	lowers := 0
	firstUpper := false
	for _, r := range raw {
		if unicode.IsLetter(r) {
			if letters == 0 && unicode.IsUpper(r) {
				firstUpper = true
			}
			letters++
			if unicode.IsUpper(r) {
				uppers++
			} else if unicode.IsLower(r) {
				lowers++
			}
		}
	}
	if letters == 0 {
		return false, false, false, true
	}
	if uppers == letters && letters >= 2 {
		return true, false, false, false
	}
	if lowers == letters {
		return false, false, true, false
	}
	if firstUpper && uppers == 1 && lowers > 0 {
		return false, true, false, false
	}
	return false, false, false, false
}

func hasSegmentDelimiter(s string) bool {
	if strings.ContainsAny(s, ":|([") {
		return true
	}
	// Spaced dash (including folded em-dash/en-dash " - ").
	if strings.Contains(s, " -") || strings.Contains(s, "- ") {
		return true
	}
	return false
}

func hasAnyDelimiter(s string) bool {
	if hasSegmentDelimiter(s) {
		return true
	}
	return strings.ContainsAny(s, `")]'`)
}

// syntaxAssessment summarizes syntactic & casing evidence for one candidate span.
type syntaxAssessment struct {
	Delta            float64
	Disqualified     bool
	DisqualifyReason string
	StylizedAllCaps  bool
	PositiveFraming  bool
	Signals          []domainSignalSpec
}

type domainSignalSpec struct {
	Stage  string
	Text   string
	Weight float64
}

// evaluateCandidateSyntax inspects original casing, punctuation framing, prepositional/POS
// patterns, and longer proper-noun phrase subsumption on span [start, end) in doc.
func evaluateCandidateSyntax(
	doc SyntaxDoc,
	start, end int,
	w *workEntry,
	coord parsedCoord,
	epMatch episodeTitleMatch,
	hasKnownShowCue bool,
	isTMDBSeed bool,
) syntaxAssessment {
	var out syntaxAssessment
	if start < 0 || end <= start || end > len(doc.Tokens) {
		return out
	}

	amb := w.ambiguity
	firstTok := doc.Tokens[start]
	lastTok := doc.Tokens[end-1]
	spanLen := end - start
	isSingleTok := spanLen == 1
	normSingle := firstTok.Norm

	// Check whether the matched span sits immediately before a TV coordinate or delimiter.
	followedByCoord := coord.kind != coordNone && coord.tokenIndex >= end && coord.tokenIndex <= end+1
	followedByDelim := lastTok.DelimAfter && (end == len(doc.Tokens) || hasSegmentDelimiter(lastTok.AfterText))
	followedByExtras := end < len(doc.Tokens) && isExtrasHeadToken(doc.Tokens[end].Norm)

	// 1. Stylized ALL-CAPS check for common-word single-token titles (e.g. "FROM", "SEE", "DARK")
	// inside mixed-case headlines. Note: function-word syntax disqualifiers still run below so
	// clickbait emphasis like "What YOU Missed" or "FROM the Vault" never falsely passes.
	if isSingleTok && !doc.WholeTitleAllCaps && (amb.IsAllCapsCommonWord || (amb.IsSingleCommonWord && len([]rune(normSingle)) >= 3)) {
		if firstTok.IsAllCaps {
			out.StylizedAllCaps = true
			out.Delta += 0.10
			out.Signals = append(out.Signals, domainSignalSpec{
				Stage:  "syntax",
				Text:   "stylized ALL-CAPS match distinguishes title from ordinary lowercase word",
				Weight: 0.10,
			})
		} else if firstTok.IsLower && amb.IsAllCapsCommonWord {
			out.Disqualified = true
			out.DisqualifyReason = "lowercase function word in mixed-case title"
			out.Delta -= 0.70
			out.Signals = append(out.Signals, domainSignalSpec{
				Stage:  "syntax",
				Text:   out.DisqualifyReason,
				Weight: -0.70,
			})
			return out
		}
	}

	// 2. General lowercase penalty for ambiguous titles inside mixed-case headlines.
	if !out.StylizedAllCaps && w.data.Item.RequireDisambiguation && !doc.WholeTitleAllCaps && !hasKnownShowCue {
		allLower := true
		for i := start; i < end; i++ {
			if !doc.Tokens[i].IsLower {
				allLower = false
				break
			}
		}
		if allLower && !followedByCoord && !followedByDelim {
			out.Delta -= 0.40
			out.Signals = append(out.Signals, domainSignalSpec{
				Stage:  "syntax",
				Text:   "ambiguous title appears completely lowercase in mixed-case text",
				Weight: -0.40,
			})
			if amb.Tier >= AmbiguityHigh {
				out.Disqualified = true
				out.DisqualifyReason = "lowercase ambiguous title without structural/show cues"
				return out
			}
		}
	}

	// 3. Prepositional / function-word syntactic disqualifiers.
	if isSingleTok && amb.IsFunctionWord {
		switch normSingle {
		case "from":
			// Allow "From — Season 1 ..." or "From: ..." or "FROM Season 3 ...".
			if !followedByDelim && !(followedByCoord && firstTok.DelimBefore) {
				if start > 0 && !firstTok.DelimBefore {
					prev := doc.Tokens[start-1].Norm
					if _, isTrigger := fromLeftTriggers[prev]; isTrigger {
						out.Disqualified = true
						out.DisqualifyReason = "prepositional usage (<word> from ...)"
						out.Delta -= 0.75
						out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.75})
						return out
					}
				}
				if end < len(doc.Tokens) && !lastTok.DelimAfter {
					next := doc.Tokens[end].Norm
					if _, isDet := fromRightDetOrPronoun[next]; isDet {
						out.Disqualified = true
						out.DisqualifyReason = "prepositional usage (from <determiner/pronoun> ...)"
						out.Delta -= 0.75
						out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.75})
						return out
					}
					if hasFromXToY(doc.Tokens, end) {
						out.Disqualified = true
						out.DisqualifyReason = "prepositional range usage (from X to Y)"
						out.Delta -= 0.75
						out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.75})
						return out
					}
					// If "From" is NOT followed directly by a TV coordinate, extras keyword, or show cue,
					// and next word is a noun/gerund (not a show cue), reject regardless of ALL-CAPS clickbait!
					if !followedByCoord && !followedByExtras && !hasKnownShowCue {
						out.Disqualified = true
						out.DisqualifyReason = "prepositional/non-title usage of \"from\""
						out.Delta -= 0.70
						out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.70})
						return out
					}
				}
			} else if !followedByDelim && hasFromXToY(doc.Tokens, end) {
				// Even if followed by a coord like "From Season 1 to Season 2", if preceded by another word or in range, check!
				if start > 0 {
					out.Disqualified = true
					out.DisqualifyReason = "prepositional range usage (from X to Y)"
					out.Delta -= 0.75
					out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.75})
					return out
				}
			}

		case "you":
			if start > 0 && !firstTok.DelimBefore {
				if _, ok := youLeftTriggers[doc.Tokens[start-1].Norm]; ok {
					out.Disqualified = true
					out.DisqualifyReason = "pronoun usage (<word> you ...)"
					out.Delta -= 0.75
					out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.75})
					return out
				}
			}
			if end < len(doc.Tokens) && !lastTok.DelimAfter {
				if _, ok := youRightTriggers[doc.Tokens[end].Norm]; ok {
					out.Disqualified = true
					out.DisqualifyReason = "pronoun usage (you <verb> ...)"
					out.Delta -= 0.75
					out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.75})
					return out
				}
			}

		default:
			// Generic function word (e.g. "us", "it", "her", "him", "who", "in", "on", "at", "for", "to", "by")
			if !followedByDelim && !followedByCoord && !hasKnownShowCue {
				out.Disqualified = true
				out.DisqualifyReason = "closed-class function word without title framing or show cues"
				out.Delta -= 0.70
				out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.70})
				return out
			}
		}
	}

	// 4. Common verb syntactic disqualifiers ("see why", "lost in ...", general verb frames).
	if isSingleTok && amb.IsVerbTitle && !followedByDelim && !followedByCoord && !hasKnownShowCue {
		if normSingle == "see" {
			if end < len(doc.Tokens) {
				if _, ok := seeRightTriggers[doc.Tokens[end].Norm]; ok {
					out.Disqualified = true
					out.DisqualifyReason = "verb usage (see <clause/object>)"
					out.Delta -= 0.75
					out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.75})
					return out
				}
			}
			if start > 0 && !firstTok.DelimBefore {
				if _, ok := seeLeftTriggers[doc.Tokens[start-1].Norm]; ok {
					out.Disqualified = true
					out.DisqualifyReason = "verb usage (<subject/aux> see)"
					out.Delta -= 0.75
					out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.75})
					return out
				}
			}
		} else if normSingle == "lost" {
			if end < len(doc.Tokens) && !lastTok.DelimAfter {
				if _, ok := lostRightTriggers[doc.Tokens[end].Norm]; ok {
					out.Disqualified = true
					out.DisqualifyReason = "verb/participle usage (lost <prep/noun>)"
					out.Delta -= 0.75
					out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.75})
					return out
				}
			}
			if start > 0 && !firstTok.DelimBefore {
				if _, ok := lostLeftTriggers[doc.Tokens[start-1].Norm]; ok {
					out.Disqualified = true
					out.DisqualifyReason = "verb/participle usage (<aux> lost)"
					out.Delta -= 0.75
					out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.75})
					return out
				}
			}
		} else {
			if start > 0 && !firstTok.DelimBefore {
				if _, ok := lostLeftTriggers[doc.Tokens[start-1].Norm]; ok {
					out.Disqualified = true
					out.DisqualifyReason = "verb usage (<aux/subj> <verb>)"
					out.Delta -= 0.75
					out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.75})
					return out
				}
			}
			if end < len(doc.Tokens) && !lastTok.DelimAfter && !followedByExtras {
				nextNorm := doc.Tokens[end].Norm
				if setContains(prepositionTriggers, nextNorm) || setContains(adjLeftDetTriggers, nextNorm) {
					out.Disqualified = true
					out.DisqualifyReason = "verb usage (<verb> <prep/det>)"
					out.Delta -= 0.75
					out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.75})
					return out
				}
			}
		}
	}

	// 5. Adjective pre-nominal modifier disqualifier (e.g. "The Dark Truth About...", "Dark Secrets of...").
	if isSingleTok && amb.IsAdjectiveTitle && !out.StylizedAllCaps && !followedByDelim && !followedByCoord {
		hasDetLeft := start > 0 && !firstTok.DelimBefore && setContains(adjLeftDetTriggers, doc.Tokens[start-1].Norm)
		hasNounRight := end < len(doc.Tokens) && !lastTok.DelimAfter && setContains(adjRightHeadNouns, doc.Tokens[end].Norm)
		// Allow if right token is a corroborated non-generic / air-date-confirmed episode title of this show
		isCorroboratedEpNext := end < len(doc.Tokens) && epMatch.confidence >= 0.94 && !epMatch.isGenericSingle &&
			containsTokenSlice(epMatch.entry.titleTokens, []string{doc.Tokens[end].Norm}) >= 0

		if hasDetLeft && (hasNounRight || !hasKnownShowCue) {
			out.Disqualified = true
			out.DisqualifyReason = "determiner + adjective modifier phrase (e.g. \"the <adj> <noun>\")"
			out.Delta -= 0.75
			out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.75})
			return out
		}
		if hasNounRight && !isCorroboratedEpNext {
			// Also check "Dark Secrets of ..." (noun + "of") or without show cue.
			hasOfAfter := end+1 < len(doc.Tokens) && doc.Tokens[end+1].Norm == "of"
			if hasOfAfter || !hasKnownShowCue {
				out.Disqualified = true
				out.DisqualifyReason = "adjective + noun collocation without show cue"
				out.Delta -= 0.70
				out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.70})
				return out
			}
		}
	}

	// 6. Prepositional noun / det+noun usage (e.g. "Inside the Office of a Hollywood Producer", "The Fallout of...").
	// Note: Referential prepositions like "What You Missed in Fallout" or "From Silo to Fallout" point AT a capitalized show
	// and must NOT be disqualified unless followed by "of <det/noun>" or lowercase ordinary-noun usage.
	if (amb.IsDetPlusCommonNoun || (isSingleTok && amb.IsSingleCommonWord && !amb.IsFunctionWord)) && !followedByDelim {
		hasPrepLeft := start > 0 && !firstTok.DelimBefore && setContains(prepositionTriggers, doc.Tokens[start-1].Norm)
		hasOfRight := end < len(doc.Tokens) && !lastTok.DelimAfter && doc.Tokens[end].Norm == "of"
		hasFromRight := end < len(doc.Tokens) && !lastTok.DelimAfter && doc.Tokens[end].Norm == "from"
		allTitleOrCaps := true
		for i := start; i < end; i++ {
			if doc.Tokens[i].IsLower {
				allTitleOrCaps = false
				break
			}
		}

		// "<prep> the <noun> of ..." or "<prep> <lowercase det+noun>" (e.g. "Inside the Office of a Hollywood Producer", "at the office")
		if amb.IsDetPlusCommonNoun && hasPrepLeft && (hasOfRight || !allTitleOrCaps) {
			out.Disqualified = true
			out.DisqualifyReason = "prepositional noun phrase (<prep> " + strings.Join(normSlice(doc.Tokens[start:end]), " ") + ")"
			out.Delta -= 0.75
			out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.75})
			return out
		}
		// "<noun> of <det/noun>" without show cue (e.g. "The Fallout of the Crash", "Office of a Producer")
		if hasOfRight && !hasKnownShowCue && end+1 < len(doc.Tokens) {
			nextAfterOf := doc.Tokens[end+1].Norm
			if setContains(fromRightDetOrPronoun, nextAfterOf) || !allTitleOrCaps {
				out.Disqualified = true
				out.DisqualifyReason = "noun phrase followed by \"of\" complement"
				out.Delta -= 0.70
				out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.70})
				return out
			}
		}
		// "<noun> from <NP>" (e.g. "Fallout from the Election")
		if isSingleTok && hasFromRight && !hasKnownShowCue {
			out.Disqualified = true
			out.DisqualifyReason = "ordinary noun followed by \"from\" prepositional complement"
			out.Delta -= 0.70
			out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.70})
			return out
		}
		// "<title> <non-TV head noun>" (e.g. "Fallout Package", "Office Producer").
		if end < len(doc.Tokens) && !lastTok.DelimAfter && setContains(nounRightComplementHeads, doc.Tokens[end].Norm) {
			out.Disqualified = true
			out.DisqualifyReason = "ordinary compound noun phrase"
			out.Delta -= 0.70
			out.Signals = append(out.Signals, domainSignalSpec{Stage: "syntax", Text: out.DisqualifyReason, Weight: -0.70})
			return out
		}
		// Preceded immediately by a non-title modifying word (e.g. "Nuclear Fallout", "Grain Silo", "Data Silos", "Home Office").
		if start > 0 && !firstTok.DelimBefore && !followedByCoord && !hasKnownShowCue {
			prevNorm := doc.Tokens[start-1].Norm
			if !setContains(titleSafePrefixWords, prevNorm) && !setContains(prepositionTriggers, prevNorm) &&
				prevNorm != "the" && prevNorm != "a" && prevNorm != "an" &&
				prevNorm != "vs" && prevNorm != "versus" && prevNorm != "and" {
				out.Delta -= 0.45
				out.Signals = append(out.Signals, domainSignalSpec{
					Stage:  "syntax",
					Text:   "ambiguous title preceded by modifying word without show cue",
					Weight: -0.45,
				})
			}
		}
	}

	// 7. Longer-Phrase Span Subsumption (when the longer title is NOT in local catalogue, e.g.
	//    "House of the Dragon Season 2 Breakdown" when only "House" is in catalogue,
	//    "Lost Highway Ending Explained" when only "Lost" is in catalogue,
	//    or "In the Dark Season 1 Recap" when only "Dark" is in catalogue).
	if isSingleTok && w.data.Item.RequireDisambiguation && !out.StylizedAllCaps && !hasKnownShowCue && !doc.WholeTitleAllCaps {
		if start >= 2 && !firstTok.DelimBefore && !doc.Tokens[start-1].DelimBefore {
			prev2 := doc.Tokens[start-2]
			prev1 := doc.Tokens[start-1]
			if (prev2.Index == 0 || prev2.DelimBefore) && (prev2.IsTitleCase || prev2.IsAllCaps) &&
				setContains(prepositionTriggers, prev2.Norm) && !setContains(titleSafePrefixWords, prev2.Norm) &&
				(prev1.Norm == "the" || prev1.Norm == "a" || prev1.Norm == "an") {
				longerPhrase := prev2.Raw + " " + prev1.Raw + " " + firstTok.Raw
				out.Disqualified = true
				out.DisqualifyReason = "span subsumed by longer multi-word title phrase (" + longerPhrase + ")"
				out.Delta -= 0.70
				out.Signals = append(out.Signals, domainSignalSpec{
					Stage:  "syntax",
					Text:   out.DisqualifyReason,
					Weight: -0.70,
				})
				return out
			}
		}
	}
	if w.data.Item.RequireDisambiguation && !followedByDelim && !followedByCoord && !followedByExtras && !hasKnownShowCue && !(isTMDBSeed && !amb.IsFunctionWord) {
		if longerPhrase, ok := detectLongerCapitalizedPhrase(doc, start, end, w, epMatch); ok {
			out.Disqualified = true
			out.DisqualifyReason = "span subsumed by longer multi-word subject phrase (" + longerPhrase + ")"
			out.Delta -= 0.70
			out.Signals = append(out.Signals, domainSignalSpec{
				Stage:  "syntax",
				Text:   out.DisqualifyReason,
				Weight: -0.70,
			})
			return out
		}
	}

	// 8. Positive title-framing signals.
	if (start == 0 || firstTok.DelimBefore) && (followedByDelim || followedByCoord || followedByExtras) {
		out.PositiveFraming = true
		out.Delta += 0.04
		out.Signals = append(out.Signals, domainSignalSpec{
			Stage:  "syntax",
			Text:   "clean title-boundary framing before delimiter/coordinate/extras cue",
			Weight: 0.04,
		})
	}

	return out
}

func hasFromXToY(tokens []SyntaxToken, afterEnd int) bool {
	limit := afterEnd + 6
	if limit > len(tokens) {
		limit = len(tokens)
	}
	for i := afterEnd; i < limit; i++ {
		if tokens[i].DelimBefore {
			break
		}
		if i > afterEnd && tokens[i].Norm == "to" && i+1 < len(tokens) {
			return true
		}
	}
	return false
}

func detectLongerCapitalizedPhrase(doc SyntaxDoc, start, end int, w *workEntry, epMatch episodeTitleMatch) (string, bool) {
	if doc.WholeTitleAllCaps {
		return "", false
	}
	// Do not misinterpret "From <ShowA> to <ShowB>" as a multi-word title "<ShowA> to <ShowB>".
	if start > 0 && doc.Tokens[start-1].Norm == "from" && hasFromXToY(doc.Tokens, start) {
		return "", false
	}

	// Case A: Followed immediately (no delimiter) by capitalized words forming a longer title
	// like "House of the Dragon", "Lost Highway", "Dark Matter", "From Dusk Till Dawn".
	if end < len(doc.Tokens) && !doc.Tokens[end-1].DelimAfter {
		var ext []string
		capContentCount := 0
		for i := end; i < len(doc.Tokens) && i < end+5; i++ {
			tok := doc.Tokens[i]
			if tok.DelimBefore && i > end {
				break
			}
			if _, isStop := coordAndExtrasStop[tok.Norm]; isStop {
				break
			}
			if reSxE.MatchString(tok.Norm) || reSeasonOnly.MatchString(tok.Norm) || reEpOnly.MatchString(tok.Norm) {
				break
			}
			// Check if tok belongs to a matched episode title (or original title) or known work cue.
			if epMatch.confidence >= 0.90 && (containsTokenSlice(epMatch.entry.titleTokens, []string{tok.Norm}) >= 0 ||
				containsTokenSlice(epMatch.entry.origTokens, []string{tok.Norm}) >= 0) {
				break
			}
			if _, isOwnCue := w.cueTokenSet[tok.Norm]; isOwnCue {
				break
			}
			if _, isConn := phraseConnectorWords[tok.Norm]; isConn {
				ext = append(ext, tok.Raw)
				if tok.DelimAfter {
					break
				}
				continue
			}
			if tok.IsTitleCase || tok.IsAllCaps {
				capContentCount++
				ext = append(ext, tok.Raw)
				if tok.DelimAfter {
					break
				}
				continue
			}
			break
		}
		if capContentCount >= 1 && len(ext) >= 1 {
			// Verify the extended span isn't just an alias of w itself.
			fullPhraseNorm := NormalizeText(strings.Join(append(rawSlice(doc.Tokens[start:end]), ext...), " "), true)
			if _, isSelf := w.allNameNorms[fullPhraseNorm]; !isSelf {
				return strings.Join(append(rawSlice(doc.Tokens[start:end]), ext...), " "), true
			}
		}
	}

	// Case B: Preceded immediately (no delimiter) by determiner "The/A/An" when w does NOT include it,
	// AND followed by capitalized noun (e.g. "The [Dark] [Knight]", "The [Lost] [World]").
	if start > 0 && !doc.Tokens[start].DelimBefore && end < len(doc.Tokens) && !doc.Tokens[end-1].DelimAfter {
		prev := doc.Tokens[start-1]
		next := doc.Tokens[end]
		if (prev.Norm == "the" || prev.Norm == "a" || prev.Norm == "an") && (next.IsTitleCase || next.IsAllCaps) {
			if _, isStop := coordAndExtrasStop[next.Norm]; !isStop {
				if _, isCue := w.cueTokenSet[next.Norm]; !isCue {
					fullNorm := NormalizeText(prev.Raw+" "+doc.Tokens[start].Raw+" "+next.Raw, true)
					twoNorm := NormalizeText(prev.Raw+" "+doc.Tokens[start].Raw, true)
					_, isSelfFull := w.allNameNorms[fullNorm]
					_, isSelfTwo := w.allNameNorms[twoNorm]
					if !isSelfFull && !isSelfTwo {
						return prev.Raw + " " + doc.Tokens[start].Raw + " " + next.Raw, true
					}
				}
			}
		}
	}

	return "", false
}

func isExtrasHeadToken(norm string) bool {
	switch norm {
	case "explained", "recap", "breakdown", "review", "ending", "easter",
		"bloopers", "gag", "deleted", "behind", "featurette", "interview",
		"making", "theory", "theories", "prediction", "predictions", "video",
		"trailer", "teaser", "analysis", "overview", "announcement", "cast",
		"finale", "premiere", "special":
		return true
	}
	return false
}

func setContains(m map[string]struct{}, k string) bool {
	_, ok := m[k]
	return ok
}

func normSlice(toks []SyntaxToken) []string {
	out := make([]string, len(toks))
	for i, t := range toks {
		out[i] = t.Norm
	}
	return out
}

func rawSlice(toks []SyntaxToken) []string {
	out := make([]string, len(toks))
	for i, t := range toks {
		out[i] = t.Raw
	}
	return out
}
