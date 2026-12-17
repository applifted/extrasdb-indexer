package match

import (
	"sort"
	"strings"
	"time"

	"github.com/applifted/extrasdb-indexer/internal/domain"
)

// CatalogueWorkData pairs a catalogue work with its cached season summaries and episode records.
type CatalogueWorkData struct {
	Item     domain.CatalogueItem
	Episodes []domain.EpisodeRecord
}

type nameVariant struct {
	raw                   string
	norm                  string
	splitNorm             string
	tokens                []string
	splitTokens           []string
	contentTokens         []string
	isAcronym             bool
	isCommonWordAcronym   bool
	isDisambiguatingAlias bool
}

type episodeEntry struct {
	rec         domain.EpisodeRecord
	normTitle   string
	splitTitle  string
	normOrig    string
	splitOrig   string
	titleTokens []string
	origTokens  []string
	nameForms   []epNameForm
	airDate     time.Time
	hasAirDate  bool
	airYear     int
}

type workEntry struct {
	data             CatalogueWorkData
	variants         []nameVariant
	allNameNorms     map[string]struct{}
	excludeNorms     []string
	episodes         []episodeEntry
	specials         []episodeEntry
	seasonSummaries  map[int]domain.EpisodeRecord
	episodesBySeason map[int][]episodeEntry
	episodesByNum    map[int][]episodeEntry
	airYears         map[int]struct{}
	normTitle        string
	maxSeason        int
	isSingleWord     bool
	ambiguity        TitleAmbiguity
	cuePhrases       []string
	cueTokenSet      map[string]struct{}
}

// TitleIndex is an inverted index built once in NewEngine over title, original_title,
// display_name, aliases, and derived acronyms so Match evaluates only relevant candidate works.
type TitleIndex struct {
	tokenWorks   map[string][]int
	trigramWorks map[string][]int
	idToIdx      map[int64]int
}

// commonWordAcronyms are short acronyms colliding with high-frequency English words
// that require acronym casing or corroborating context before matching.
var commonWordAcronyms = map[string]struct{}{
	"got": {},
	"its": {},
	"her": {},
	"him": {},
	"his": {},
	"our": {},
	"out": {},
	"the": {},
	"was": {},
	"who": {},
	"you": {},
}

func buildIndex(works []CatalogueWorkData) ([]workEntry, *TitleIndex) {
	entries := make([]workEntry, len(works))
	idx := &TitleIndex{
		tokenWorks:   make(map[string][]int, len(works)*4),
		trigramWorks: make(map[string][]int, len(works)*8),
		idToIdx:      make(map[int64]int, len(works)),
	}

	allTitles := make([]string, 0, len(works)*2)
	for _, w := range works {
		if w.Item.Title != "" {
			allTitles = append(allTitles, w.Item.Title)
		}
		if w.Item.OriginalTitle != "" && w.Item.OriginalTitle != w.Item.Title {
			allTitles = append(allTitles, w.Item.OriginalTitle)
		}
	}
	titleTokenMap := BuildNormalizedTitleMap(allTitles)

	tokenSeen := make(map[string]map[int]struct{})
	trigramSeen := make(map[string]map[int]struct{})

	for i, w := range works {
		entry := buildWorkEntry(w, titleTokenMap)
		entries[i] = entry
		if w.Item.ID != 0 {
			idx.idToIdx[w.Item.ID] = i
		}

		for _, v := range entry.variants {
			indexTokens := v.contentTokens
			if len(indexTokens) == 0 {
				indexTokens = v.tokens
			}
			// Index both content tokens and full tokens so single-stopword matches still index.
			for _, tok := range indexTokens {
				addPosting(idx.tokenWorks, tokenSeen, tok, i)
				if !v.isAcronym && len([]rune(tok)) >= 5 {
					for _, tri := range CharTrigrams(tok) {
						addPosting(idx.trigramWorks, trigramSeen, tri, i)
					}
				}
			}
			for _, tok := range v.splitTokens {
				if _, stop := stopwords[tok]; !stop || len(v.tokens) == 1 {
					addPosting(idx.tokenWorks, tokenSeen, tok, i)
				}
			}
		}
	}

	for k := range idx.tokenWorks {
		sort.Ints(idx.tokenWorks[k])
	}
	for k := range idx.trigramWorks {
		sort.Ints(idx.trigramWorks[k])
	}

	return entries, idx
}

func addPosting(m map[string][]int, seen map[string]map[int]struct{}, key string, workIdx int) {
	if key == "" {
		return
	}
	s, ok := seen[key]
	if !ok {
		s = make(map[int]struct{})
		seen[key] = s
	}
	if _, exists := s[workIdx]; !exists {
		s[workIdx] = struct{}{}
		m[key] = append(m[key], workIdx)
	}
}

func buildWorkEntry(w CatalogueWorkData, titleTokenMap map[string][]prenormalizedTitle) workEntry {
	item := w.Item
	amb := ClassifyTitleAmbiguityIndexed(item.Title, item.Aliases, titleTokenMap)
	if item.RequireDisambiguationOverride != nil {
		item.RequireDisambiguation = *item.RequireDisambiguationOverride
	} else if amb.RequireDisambiguation {
		item.RequireDisambiguation = true
	}
	w.Item = item

	entry := workEntry{
		data:             w,
		allNameNorms:     make(map[string]struct{}),
		seasonSummaries:  make(map[int]domain.EpisodeRecord),
		episodesBySeason: make(map[int][]episodeEntry),
		episodesByNum:    make(map[int][]episodeEntry),
		airYears:         make(map[int]struct{}),
		normTitle:        NormalizeText(item.Title, true),
		ambiguity:        amb,
		cueTokenSet:      make(map[string]struct{}),
	}

	titleTokens := Tokenize(item.Title)
	origTitleTokens := Tokenize(item.OriginalTitle)
	entry.isSingleWord = len(titleTokens) == 1

	seenNorms := make(map[string]struct{})
	addVariant := func(raw string, isAcronym, isAlias bool) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		norm := NormalizeText(raw, true)
		splitNorm := NormalizeText(raw, false)
		if norm == "" {
			return
		}
		entry.allNameNorms[norm] = struct{}{}
		if splitNorm != "" {
			entry.allNameNorms[splitNorm] = struct{}{}
		}
		if _, dup := seenNorms[norm]; dup {
			return
		}
		seenNorms[norm] = struct{}{}

		tokens := strings.Fields(norm)
		splitTokens := strings.Fields(splitNorm)
		content := ContentTokens(tokens)
		acronym := isAcronym || isLikelyAcronym(raw, norm, titleTokens)
		_, commonWord := commonWordAcronyms[norm]

		// Only treat an alias as disambiguating when it adds specificity beyond the bare title
		// (e.g., "Dark Netflix", "The Office US", "Dunder Mifflin", NOT a single common word or bare TMDB translation).
		disambig := false
		if !acronym && norm != entry.normTitle && norm != NormalizeText(item.OriginalTitle, true) {
			if len(tokens) > len(titleTokens) {
				disambig = true
			} else if isAlias {
				aliasAmb := ClassifyTitleAmbiguity(raw, nil, nil)
				if !aliasAmb.RequireDisambiguation && len(tokens) >= 2 && containsTokenSlice(titleTokens, tokens) < 0 {
					disambig = true
				}
			}
		}
		_ = origTitleTokens

		entry.variants = append(entry.variants, nameVariant{
			raw:                   raw,
			norm:                  norm,
			splitNorm:             splitNorm,
			tokens:                tokens,
			splitTokens:           splitTokens,
			contentTokens:         content,
			isAcronym:             acronym,
			isCommonWordAcronym:   acronym && commonWord,
			isDisambiguatingAlias: disambig,
		})
	}

	addVariant(item.Title, false, false)
	addVariant(item.OriginalTitle, false, false)
	addVariant(item.DisplayName, false, false)
	for _, a := range item.Aliases {
		addVariant(a, false, true)
	}

	// Derive acronym automatically for multi-word titles >= 3 words (e.g. HOTD, TLOU, BCS, GoT)
	// when not already specified in Aliases.
	if len(titleTokens) >= 3 {
		var acr strings.Builder
		for _, tok := range titleTokens {
			rs := []rune(tok)
			if len(rs) > 0 {
				acr.WriteRune(rs[0])
			}
		}
		if acrStr := acr.String(); len(acrStr) >= 3 {
			addVariant(strings.ToUpper(acrStr), true, true)
		}
	}

	// Pre-normalize exclude terms in both collapsed and split apostrophe forms.
	seenExcl := make(map[string]struct{})
	for _, ex := range item.ExcludeTerms {
		if n := NormalizeText(ex, true); n != "" {
			if _, ok := seenExcl[n]; !ok {
				seenExcl[n] = struct{}{}
				entry.excludeNorms = append(entry.excludeNorms, n)
			}
		}
		if sn := NormalizeText(ex, false); sn != "" {
			if _, ok := seenExcl[sn]; !ok {
				seenExcl[sn] = struct{}{}
				entry.excludeNorms = append(entry.excludeNorms, sn)
			}
		}
	}

	for _, ep := range w.Episodes {
		if ep.Ordering == "" {
			ep.Ordering = "aired"
		}
		if ep.IsSeasonRecord {
			entry.seasonSummaries[ep.SeasonNumber] = ep
			if ep.SeasonNumber > entry.maxSeason {
				entry.maxSeason = ep.SeasonNumber
			}
			continue
		}

		ee := episodeEntry{
			rec:         ep,
			normTitle:   NormalizeText(ep.Title, true),
			splitTitle:  NormalizeText(ep.Title, false),
			normOrig:    NormalizeText(ep.OriginalTitle, true),
			splitOrig:   NormalizeText(ep.OriginalTitle, false),
			titleTokens: Tokenize(ep.Title),
			origTokens:  Tokenize(ep.OriginalTitle),
			nameForms:   buildEpisodeNameForms(ep.Title, ep.OriginalTitle),
		}
		if ep.AirDate != "" {
			if dt, ok := parseDate(ep.AirDate); ok {
				ee.airDate = dt
				ee.hasAirDate = true
				ee.airYear = dt.Year()
				entry.airYears[dt.Year()] = struct{}{}
			}
		}

		entry.episodes = append(entry.episodes, ee)
		if ep.IsSpecial || ep.SeasonNumber == 0 {
			entry.specials = append(entry.specials, ee)
		} else {
			if ep.SeasonNumber > entry.maxSeason {
				entry.maxSeason = ep.SeasonNumber
			}
			entry.episodesBySeason[ep.SeasonNumber] = append(entry.episodesBySeason[ep.SeasonNumber], ee)
			entry.episodesByNum[ep.EpisodeNumber] = append(entry.episodesByNum[ep.EpisodeNumber], ee)
		}
	}

	// Ensure episodes in each season are ordered deterministically by episode_number.
	for s := range entry.episodesBySeason {
		eps := entry.episodesBySeason[s]
		sort.Slice(eps, func(i, j int) bool {
			return eps[i].rec.EpisodeNumber < eps[j].rec.EpisodeNumber
		})
		entry.episodesBySeason[s] = eps
	}
	for n := range entry.episodesByNum {
		eps := entry.episodesByNum[n]
		sort.Slice(eps, func(i, j int) bool {
			if eps[i].rec.SeasonNumber != eps[j].rec.SeasonNumber {
				return eps[i].rec.SeasonNumber < eps[j].rec.SeasonNumber
			}
			return eps[i].rec.EpisodeNumber < eps[j].rec.EpisodeNumber
		})
		entry.episodesByNum[n] = eps
	}

	entry.cuePhrases = buildWorkCuePhrases(&entry)
	for _, cp := range entry.cuePhrases {
		for _, tok := range strings.Fields(cp) {
			if len([]rune(tok)) >= 4 {
				entry.cueTokenSet[tok] = struct{}{}
			}
		}
	}
	for _, a := range item.Aliases {
		for _, tok := range Tokenize(a) {
			if len([]rune(tok)) >= 4 {
				entry.cueTokenSet[tok] = struct{}{}
			}
		}
	}

	return entry
}

func buildWorkCuePhrases(entry *workEntry) []string {
	item := entry.data.Item
	seen := make(map[string]struct{})
	var out []string
	addCue := func(raw string) {
		norm := NormalizeText(raw, true)
		if norm == "" || norm == entry.normTitle {
			return
		}
		if _, ok := entry.allNameNorms[norm]; ok {
			return
		}
		// Skip single very common English words or bare numbers as standalone cues.
		toks := strings.Fields(norm)
		if len(toks) == 1 && (isCommonDictionaryWord(toks[0]) || isAllDigits(toks[0]) || len([]rune(toks[0])) < 3) {
			return
		}
		if _, dup := seen[norm]; !dup {
			seen[norm] = struct{}{}
			out = append(out, norm)
		}
	}

	for _, kw := range item.ContextKeywords {
		addCue(kw)
	}
	// Extract capitalized multi-word proper names / uncommon identifiers from overview.
	if item.Overview != "" {
		sDoc := AnalyzeSyntax(item.Overview)
		for i := 0; i < len(sDoc.Tokens); i++ {
			t := sDoc.Tokens[i]
			if !t.IsTitleCase || t.DelimBefore && i == 0 {
				continue
			}
			// Two-word proper names (e.g. "Walter White", "Boyd Stevens", "Vault 33").
			if i+1 < len(sDoc.Tokens) && (sDoc.Tokens[i+1].IsTitleCase || sDoc.Tokens[i+1].IsNumeric) && !t.DelimAfter {
				addCue(t.Norm + " " + sDoc.Tokens[i+1].Norm)
			} else if len([]rune(t.Norm)) >= 6 && !isCommonDictionaryWord(t.Norm) {
				addCue(t.Norm)
			}
		}
	}

	// Language / origin cues automatically from ISO-639-1 metadata.
	switch strings.ToLower(strings.TrimSpace(item.OriginalLanguage)) {
	case "de":
		addCue("german")
		addCue("deutsch")
	case "es":
		addCue("spanish")
		addCue("espanol")
	case "fr":
		addCue("french")
	case "ko":
		addCue("korean")
	case "ja":
		addCue("japanese")
	}

	// Supplemental cues when offline YAML/tests omit TMDB ContextKeywords/Overview.
	if cues, ok := curatedWorkCues[entry.normTitle]; ok {
		for _, c := range cues.strongCues {
			addCue(c)
		}
	}
	return out
}

func isLikelyAcronym(raw, norm string, titleTokens []string) bool {
	if len(strings.Fields(norm)) != 1 || len(titleTokens) < 2 {
		return false
	}
	// Check if raw is mostly uppercase/mixed acronym (HOTD, GoT, BCS, TLOU, BrBa).
	upperCount := 0
	for _, r := range raw {
		if r >= 'A' && r <= 'Z' {
			upperCount++
		}
	}
	if upperCount >= 2 && len([]rune(norm)) <= 6 {
		return true
	}
	// Check initials of titleTokens.
	if len(titleTokens) >= 3 {
		var acr strings.Builder
		for _, t := range titleTokens {
			rs := []rune(t)
			if len(rs) > 0 {
				acr.WriteRune(rs[0])
			}
		}
		if norm == acr.String() {
			return true
		}
	}
	return false
}

var skipTrigramTokens = map[string]struct{}{
	"season": {}, "seasons": {}, "episode": {}, "episodes": {}, "explained": {},
	"breakdown": {}, "recap": {}, "recaps": {}, "bloopers": {}, "behind": {},
	"scenes": {}, "featurette": {}, "featurettes": {}, "trailer": {}, "trailers": {},
	"teaser": {}, "teasers": {}, "interview": {}, "interviews": {}, "theories": {},
	"theory": {}, "ending": {}, "finale": {}, "making": {}, "deleted": {},
	"easter": {}, "official": {}, "review": {}, "reviews": {}, "analysis": {},
	"guide": {}, "summary": {}, "special": {}, "series": {}, "movies": {},
	"complete": {}, "things": {}, "missed": {}, "everything": {}, "secrets": {},
	"hidden": {}, "details": {},
}

// LookupCandidates returns sorted unique candidate work indices retrieved via the inverted index.
func (idx *TitleIndex) LookupCandidates(titleTokens, splitTokens []string, seedWorkID *int64) []int {
	if idx == nil {
		return nil
	}
	candidateSet := make(map[int]struct{})

	allQueryTokens := make([]string, 0, len(titleTokens)+len(splitTokens))
	allQueryTokens = append(allQueryTokens, titleTokens...)
	allQueryTokens = append(allQueryTokens, splitTokens...)

	for _, tok := range allQueryTokens {
		if postings, ok := idx.tokenWorks[tok]; ok {
			for _, wIdx := range postings {
				candidateSet[wIdx] = struct{}{}
			}
		}
	}

	// Bounded trigram lookup for typo resilience on longer query tokens (>= 6 runes),
	// or >= 5 runes when no exact token candidates matched.
	// Skip tokens already found in tokenWorks, common extras/stop words, and ultra-dense
	// trigram buckets when exact token matches already exist.
	hasExactCandidates := len(candidateSet) > 0
	minGramTokenLen := 6
	if !hasExactCandidates {
		minGramTokenLen = 5
	}
	for _, tok := range titleTokens {
		if len([]rune(tok)) < minGramTokenLen {
			continue
		}
		if hasExactCandidates {
			if _, isExact := idx.tokenWorks[tok]; isExact {
				continue
			}
		}
		if _, isStop := stopwords[tok]; isStop {
			continue
		}
		if _, skip := skipTrigramTokens[tok]; skip {
			continue
		}
		tris := CharTrigrams(tok)
		if len(tris) == 0 {
			continue
		}
		hitCounts := make(map[int]int)
		for _, tri := range tris {
			postings := idx.trigramWorks[tri]
			if hasExactCandidates && len(postings) > 40 {
				continue
			}
			for _, wIdx := range postings {
				hitCounts[wIdx]++
			}
		}
		minRequired := (len(tris) + 1) / 2
		for wIdx, hits := range hitCounts {
			if hits >= minRequired {
				candidateSet[wIdx] = struct{}{}
			}
		}
	}

	if seedWorkID != nil {
		if wIdx, ok := idx.idToIdx[*seedWorkID]; ok {
			candidateSet[wIdx] = struct{}{}
		}
	}

	out := make([]int, 0, len(candidateSet))
	for wIdx := range candidateSet {
		out = append(out, wIdx)
	}
	sort.Ints(out)
	return out
}
