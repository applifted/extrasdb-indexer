package match

import (
	"strings"
	"unicode"
)

// stopwords contains common English and German function words ignored during
// stopword-aware token indexing when at least one non-stopword token remains.
var stopwords = map[string]struct{}{
	"a": {}, "an": {}, "and": {}, "as": {}, "at": {}, "be": {}, "by": {},
	"for": {}, "from": {}, "in": {}, "is": {}, "it": {}, "its": {}, "of": {},
	"on": {}, "or": {}, "that": {}, "the": {}, "this": {}, "to": {}, "with": {},
	"der": {}, "die": {}, "das": {}, "ein": {}, "eine": {}, "und": {}, "von": {},
	"im": {}, "am": {}, "zu": {},
}

// mathAlphaRange maps a contiguous Unicode Mathematical Alphanumeric block back to ASCII.
type mathAlphaRange struct {
	start rune
	end   rune
	base  rune
}

var mathAlphaRanges = []mathAlphaRange{
	// Bold A-Z, a-z
	{0x1D400, 0x1D419, 'A'}, {0x1D41A, 0x1D433, 'a'},
	// Italic A-Z, a-z
	{0x1D434, 0x1D44D, 'A'}, {0x1D44E, 0x1D467, 'a'},
	// Bold Italic A-Z, a-z
	{0x1D468, 0x1D481, 'A'}, {0x1D482, 0x1D49B, 'a'},
	// Sans-serif A-Z, a-z
	{0x1D5A0, 0x1D5B9, 'A'}, {0x1D5BA, 0x1D5D3, 'a'},
	// Sans-serif Bold A-Z, a-z
	{0x1D5D4, 0x1D5ED, 'A'}, {0x1D5EE, 0x1D607, 'a'},
	// Sans-serif Italic A-Z, a-z
	{0x1D608, 0x1D621, 'A'}, {0x1D622, 0x1D63B, 'a'},
	// Sans-serif Bold Italic A-Z, a-z
	{0x1D63C, 0x1D655, 'A'}, {0x1D656, 0x1D66F, 'a'},
	// Monospace A-Z, a-z
	{0x1D670, 0x1D689, 'A'}, {0x1D68A, 0x1D6A3, 'a'},
	// Bold, Double-struck, Sans-serif, Sans-serif Bold, Monospace digits 0-9
	{0x1D7CE, 0x1D7D7, '0'},
	{0x1D7D8, 0x1D7E1, '0'},
	{0x1D7E2, 0x1D7EB, '0'},
	{0x1D7EC, 0x1D7F5, '0'},
	{0x1D7F6, 0x1D7FF, '0'},
}

var romanNumerals = []string{
	"i", "ii", "iii", "iv", "v", "vi", "vii", "viii", "ix", "x", "xi", "xii",
}

// FoldUnicode performs Stage 1 NFKC-equivalent compatibility normalization,
// smart-quote/dash folding, combining mark removal, and Latin diacritic folding,
// preserving case except where folded characters expand cleanly (e.g. ß -> ss).
func FoldUnicode(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))

	for _, r := range s {
		// Strip zero-width and soft-hyphen formatting characters.
		switch r {
		case 0x00AD, 0x200B, 0x200C, 0x200D, 0x2060, 0xFEFF:
			continue
		}

		// Strip combining diacritical marks (NFD/NFKD decomposed accents).
		if unicode.Is(unicode.Mn, r) {
			continue
		}

		// Normalize Unicode whitespace to ASCII space.
		if r == 0x00A0 || r == 0x3000 || r == 0x202F || r == 0x205F || (r >= 0x2000 && r <= 0x200A) {
			b.WriteByte(' ')
			continue
		}

		// Fullwidth ASCII compatibility block.
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}

		// Mathematical alphanumeric compatibility blocks.
		if mapped, ok := mapMathAlpha(r); ok {
			r = mapped
		}

		// Roman numeral compatibility code points (U+2160..U+216B, U+2170..U+217B).
		if r >= 0x2160 && r <= 0x216B {
			b.WriteString(strings.ToUpper(romanNumerals[r-0x2160]))
			continue
		}
		if r >= 0x2170 && r <= 0x217B {
			b.WriteString(romanNumerals[r-0x2170])
			continue
		}

		// Smart quotes, apostrophes, dashes, ellipsis, and compatibility ligatures.
		switch r {
		case '\u2018', '\u2019', '\u201A', '\u201B', '\u02BB', '\u02BC', '\u2032', '`', '\u00B4':
			b.WriteByte('\'')
			continue
		case '\u201C', '\u201D', '\u201E', '\u201F', '\u2033', '\u00AB', '\u00BB':
			b.WriteByte('"')
			continue
		case '\u2010', '\u2011', '\u2012', '\u2013', '\u2014', '\u2015', '\u2212':
			b.WriteByte('-')
			continue
		case '\u2026':
			b.WriteString("...")
			continue
		case '\u00B9':
			b.WriteByte('1')
			continue
		case '\u00B2':
			b.WriteByte('2')
			continue
		case '\u00B3':
			b.WriteByte('3')
			continue
		case '\u2070':
			b.WriteByte('0')
			continue
		case '\uFB00':
			b.WriteString("ff")
			continue
		case '\uFB01':
			b.WriteString("fi")
			continue
		case '\uFB02':
			b.WriteString("fl")
			continue
		case '\uFB03':
			b.WriteString("ffi")
			continue
		case '\uFB04':
			b.WriteString("ffl")
			continue
		case '\uFB05', '\uFB06':
			b.WriteString("st")
			continue
		case 'ß', 'ẞ':
			b.WriteString("ss")
			continue
		case 'æ':
			b.WriteString("ae")
			continue
		case 'Æ':
			b.WriteString("AE")
			continue
		case 'œ':
			b.WriteString("oe")
			continue
		case 'Œ':
			b.WriteString("OE")
			continue
		case 'þ':
			b.WriteString("th")
			continue
		case 'Þ':
			b.WriteString("TH")
			continue
		}

		if r >= 0x2074 && r <= 0x2079 {
			b.WriteByte(byte('4' + (r - 0x2074)))
			continue
		}
		if r >= 0x2080 && r <= 0x2089 {
			b.WriteByte(byte('0' + (r - 0x2080)))
			continue
		}

		if folded, ok := foldLatinRune(r); ok {
			b.WriteRune(folded)
			continue
		}

		b.WriteRune(r)
	}
	return b.String()
}

func mapMathAlpha(r rune) (rune, bool) {
	if r < 0x1D400 || r > 0x1D7FF {
		return 0, false
	}
	for _, mr := range mathAlphaRanges {
		if r >= mr.start && r <= mr.end {
			return mr.base + (r - mr.start), true
		}
	}
	switch r {
	case 0x210E: // Planck constant (italic h)
		return 'h', true
	}
	return 0, false
}

// foldLatinRune maps precomposed accented Latin characters to ASCII equivalents,
// preserving uppercase vs lowercase so acronym casing checks remain intact.
func foldLatinRune(r rune) (rune, bool) {
	isUpper := unicode.IsUpper(r)
	low := unicode.ToLower(r)

	var base rune
	switch low {
	case 'à', 'á', 'â', 'ã', 'ä', 'å', 'ā', 'ă', 'ą', 'ǎ', 'ȁ', 'ȃ', 'ȧ', 'ạ', 'ả', 'ấ', 'ầ', 'ẩ', 'ẫ', 'ậ', 'ắ', 'ằ', 'ẳ', 'ẵ', 'ặ':
		base = 'a'
	case 'ç', 'ć', 'ĉ', 'ċ', 'č', 'ƈ':
		base = 'c'
	case 'ď', 'đ', 'ð', 'ḍ', 'ḏ', 'ḑ':
		base = 'd'
	case 'è', 'é', 'ê', 'ë', 'ē', 'ĕ', 'ė', 'ę', 'ě', 'ȅ', 'ȇ', 'ẹ', 'ẻ', 'ẽ', 'ế', 'ề', 'ể', 'ễ', 'ệ':
		base = 'e'
	case 'ĝ', 'ğ', 'ġ', 'ģ', 'ǧ', 'ḡ':
		base = 'g'
	case 'ĥ', 'ħ', 'ḥ', 'ḧ', 'ḩ', 'ḫ':
		base = 'h'
	case 'ì', 'í', 'î', 'ï', 'ĩ', 'ī', 'ĭ', 'į', 'ı', 'ǐ', 'ȉ', 'ȋ', 'ị', 'ỉ':
		base = 'i'
	case 'ĵ':
		base = 'j'
	case 'ķ', 'ǩ', 'ḳ', 'ḵ':
		base = 'k'
	case 'ĺ', 'ļ', 'ľ', 'ŀ', 'ł', 'ḷ', 'ḹ', 'ḻ', 'ḽ':
		base = 'l'
	case 'ñ', 'ń', 'ņ', 'ň', 'ṅ', 'ṇ', 'ṉ', 'ṋ':
		base = 'n'
	case 'ò', 'ó', 'ô', 'õ', 'ö', 'ø', 'ō', 'ŏ', 'ő', 'ơ', 'ǒ', 'ǫ', 'ǭ', 'ǿ', 'ọ', 'ỏ', 'ố', 'ồ', 'ổ', 'ỗ', 'ộ', 'ớ', 'ờ', 'ở', 'ỡ', 'ợ':
		base = 'o'
	case 'ŕ', 'ŗ', 'ř', 'ȑ', 'ȓ', 'ṙ', 'ṛ', 'ṝ', 'ṟ':
		base = 'r'
	case 'ś', 'ŝ', 'ş', 'š', 'ș', 'ṡ', 'ṣ', 'ṥ', 'ṧ', 'ṩ':
		base = 's'
	case 'ţ', 'ť', 'ŧ', 'ț', 'ṫ', 'ṭ', 'ṯ', 'ṱ':
		base = 't'
	case 'ù', 'ú', 'û', 'ü', 'ũ', 'ū', 'ŭ', 'ů', 'ű', 'ų', 'ư', 'ǔ', 'ǖ', 'ǘ', 'ǚ', 'ǜ', 'ụ', 'ủ', 'ứ', 'ừ', 'ử', 'ữ', 'ự':
		base = 'u'
	case 'ŵ', 'ẁ', 'ẃ', 'ẅ':
		base = 'w'
	case 'ý', 'ÿ', 'ŷ', 'ỳ', 'ỵ', 'ỷ', 'ỹ':
		base = 'y'
	case 'ź', 'ż', 'ž', 'ẑ', 'ẓ', 'ẕ':
		base = 'z'
	default:
		return 0, false
	}

	if isUpper {
		return unicode.ToUpper(base), true
	}
	return base, true
}

// NormalizeText performs Stage 1 + Stage 2 normalization:
// folds Unicode/diacritics/smart-quotes, lowercases, normalizes '&' to 'and',
// collapses dotted initialisms (u.s. -> us, u.k. -> uk), and optionally collapses
// or splits apostrophes (collapseApostrophe=true: "Woe's Hollow" -> "woes hollow";
// false: "Woe's Hollow" -> "woe s hollow").
func NormalizeText(s string, collapseApostrophe bool) string {
	folded := strings.ToLower(FoldUnicode(s))
	if folded == "" {
		return ""
	}

	// Normalize common dotted country abbreviations before punctuation stripping.
	folded = collapseDottedInitialisms(folded)

	var b strings.Builder
	b.Grow(len(folded) + 8)
	runes := []rune(folded)
	lastSpace := true

	writeSpace := func() {
		if !lastSpace && b.Len() > 0 {
			b.WriteByte(' ')
			lastSpace = true
		}
	}

	for i, r := range runes {
		switch {
		case r == '&':
			writeSpace()
			b.WriteString("and")
			lastSpace = false
			writeSpace()
		case r == '\'':
			if collapseApostrophe {
				prevAlpha := i > 0 && isAlphaNum(runes[i-1])
				nextAlpha := i+1 < len(runes) && isAlphaNum(runes[i+1])
				if prevAlpha && nextAlpha {
					// Collapse intra-word apostrophes ("woe's" -> "woes", "don't" -> "dont").
					continue
				}
			}
			writeSpace()
		case isAlphaNum(r):
			b.WriteRune(r)
			lastSpace = false
		default:
			writeSpace()
		}
	}

	return strings.TrimSpace(b.String())
}

var (
	dottedInitialismsLowerReplacer = strings.NewReplacer(
		"u.s.a.", "usa",
		"u.s.a", "usa",
		"u.s.", "us",
		"u.k.", "uk",
	)
	dottedInitialismsUpperReplacer = strings.NewReplacer(
		"U.S.A.", "USA",
		"U.S.", "US",
		"U.K.", "UK",
	)
)

func collapseDottedInitialisms(s string) string {
	if !strings.ContainsRune(s, '.') {
		return s
	}
	// Replace u.s.a., u.s., u.k. cleanly on non-alphanumeric boundaries.
	return dottedInitialismsLowerReplacer.Replace(s)
}

func isAlphaNum(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// Tokenize normalizes s with collapsed apostrophes and returns whitespace-separated tokens.
func Tokenize(s string) []string {
	norm := NormalizeText(s, true)
	if norm == "" {
		return nil
	}
	return strings.Fields(norm)
}

// TokenizeSplitApostrophe normalizes s with apostrophes split into separate tokens
// (e.g. "Woe's Hollow" -> ["woe", "s", "hollow"]).
func TokenizeSplitApostrophe(s string) []string {
	norm := NormalizeText(s, false)
	if norm == "" {
		return nil
	}
	return strings.Fields(norm)
}

// ContentTokens removes common stopwords while preserving all tokens as a fallback
// if stopword removal would leave zero tokens (e.g. titles like "From" or "It").
func ContentTokens(tokens []string) []string {
	if len(tokens) == 0 {
		return nil
	}
	out := make([]string, 0, len(tokens))
	for _, t := range tokens {
		if _, isStop := stopwords[t]; !isStop {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return append([]string(nil), tokens...)
	}
	return out
}

// CharTrigrams returns unique 3-character grams for a normalized token of length >= 5.
func CharTrigrams(token string) []string {
	runes := []rune(token)
	if len(runes) < 5 {
		return nil
	}
	seen := make(map[string]struct{}, len(runes)-2)
	out := make([]string, 0, len(runes)-2)
	for i := 0; i <= len(runes)-3; i++ {
		g := string(runes[i : i+3])
		if _, ok := seen[g]; !ok {
			seen[g] = struct{}{}
			out = append(out, g)
		}
	}
	return out
}

// BoundedLevenshtein computes edit distance capped cleanly at maxDist+1.
// Returns maxDist+1 immediately if length difference exceeds maxDist or strings exceed 96 runes.
func BoundedLevenshtein(a, b string, maxDist int) int {
	ra := []rune(a)
	rb := []rune(b)
	la, lb := len(ra), len(rb)
	if la > 96 || lb > 96 {
		return maxDist + 1
	}
	diff := la - lb
	if diff < 0 {
		diff = -diff
	}
	if diff > maxDist {
		return maxDist + 1
	}
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}

	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		rowMin := curr[0]
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			v := del
			if ins < v {
				v = ins
			}
			if sub < v {
				v = sub
			}
			curr[j] = v
			if v < rowMin {
				rowMin = v
			}
		}
		if rowMin > maxDist {
			return maxDist + 1
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

// LevenshteinSimilarity returns normalized similarity in [0, 1], returning 0 if
// length/distance exceeds bounded budget.
func LevenshteinSimilarity(a, b string) float64 {
	if a == b {
		if a == "" {
			return 0
		}
		return 1.0
	}
	ra := []rune(a)
	rb := []rune(b)
	maxLen := len(ra)
	if len(rb) > maxLen {
		maxLen = len(rb)
	}
	if maxLen == 0 || maxLen > 96 {
		return 0
	}
	maxDist := maxLen / 3
	if maxDist < 1 {
		maxDist = 1
	}
	dist := BoundedLevenshtein(a, b, maxDist)
	if dist > maxDist {
		return 0
	}
	return 1.0 - float64(dist)/float64(maxLen)
}

// TokenJaccard computes Jaccard similarity in [0, 1] over two token slices,
// allowing minor single-character token matches via bounded Levenshtein (>= 0.80)
// for tokens of length >= 5.
func TokenJaccard(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	setA := uniqueStrings(a)
	setB := uniqueStrings(b)

	matchedScore := 0.0
	usedB := make([]bool, len(setB))
	for _, ta := range setA {
		exact := false
		for j, tb := range setB {
			if !usedB[j] && ta == tb {
				matchedScore += 1.0
				usedB[j] = true
				exact = true
				break
			}
		}
		if exact || len([]rune(ta)) < 5 {
			continue
		}
		bestIdx := -1
		bestSim := 0.7999
		for j, tb := range setB {
			if usedB[j] || len([]rune(tb)) < 5 {
				continue
			}
			if sim := LevenshteinSimilarity(ta, tb); sim > bestSim {
				bestSim = sim
				bestIdx = j
			}
		}
		if bestIdx >= 0 {
			matchedScore += bestSim
			usedB[bestIdx] = true
		}
	}

	union := float64(len(setA)+len(setB)) - matchedScore
	if union <= 0 {
		return 0
	}
	return matchedScore / union
}

func uniqueStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" {
			continue
		}
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}

// RawTokensPreserveCase returns ASCII-folded tokens preserving case for acronym checks
// (e.g. distinguishing "GoT"/"GOT" from English verb "got", and "U.S." -> "US").
func RawTokensPreserveCase(s string) []string {
	folded := FoldUnicode(s)
	if folded == "" {
		return nil
	}
	if strings.ContainsRune(folded, '.') {
		folded = dottedInitialismsUpperReplacer.Replace(folded)
	}
	var tokens []string
	var cur strings.Builder
	for _, r := range folded {
		if isAlphaNum(r) {
			cur.WriteRune(r)
		} else if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

// ContainsPhrase checks whether normalized phrase appears as a contiguous sequence
// of whole tokens inside normalized haystack text.
func ContainsPhrase(haystackNorm, phraseNorm string) bool {
	if haystackNorm == "" || phraseNorm == "" {
		return false
	}
	if haystackNorm == phraseNorm {
		return true
	}
	hTokens := strings.Fields(haystackNorm)
	pTokens := strings.Fields(phraseNorm)
	return containsTokenSlice(hTokens, pTokens) >= 0
}

func containsTokenSlice(haystack, needle []string) int {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return -1
	}
	for i := 0; i <= len(haystack)-len(needle); i++ {
		ok := true
		for j := 0; j < len(needle); j++ {
			if haystack[i+j] != needle[j] {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}
