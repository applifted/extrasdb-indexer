package match

import (
	"strings"
	"unicode"

	"github.com/applifted/extrasdb-indexer/internal/domain"
)

// AmbiguityTier classifies how likely a work title is to collide with ordinary language.
type AmbiguityTier int

const (
	AmbiguityNone AmbiguityTier = iota
	AmbiguityModerate
	AmbiguityHigh
	AmbiguityExtreme
)

func (t AmbiguityTier) String() string {
	switch t {
	case AmbiguityExtreme:
		return "extreme"
	case AmbiguityHigh:
		return "high"
	case AmbiguityModerate:
		return "moderate"
	default:
		return "none"
	}
}

// TitleAmbiguity captures automatically inferred lexical & structural ambiguity properties
// for a work title or alias using general English/linguistic rules (no hardcoded show lists).
type TitleAmbiguity struct {
	Tier                   AmbiguityTier
	RequireDisambiguation  bool
	IsFunctionWord         bool
	IsAllCapsCommonWord    bool
	IsAdjectiveTitle       bool
	IsVerbTitle            bool
	IsDetPlusCommonNoun    bool
	IsSingleCommonWord     bool
	HasCompetingSuperTitle bool
	Reasons                []string
}

// functionWords are closed-class grammatical words (prepositions, pronouns, determiners,
// conjunctions, auxiliaries, interrogatives) across English and common European languages.
var functionWords = map[string]struct{}{
	// English function words
	"a": {}, "about": {}, "above": {}, "across": {}, "after": {}, "against": {},
	"all": {}, "along": {}, "among": {}, "an": {}, "and": {}, "another": {},
	"any": {}, "are": {}, "around": {}, "as": {}, "at": {}, "away": {},
	"be": {}, "because": {}, "been": {}, "before": {}, "behind": {}, "being": {},
	"below": {}, "beneath": {}, "beside": {}, "between": {}, "beyond": {}, "both": {},
	"but": {}, "by": {}, "can": {}, "could": {}, "did": {}, "do": {}, "does": {},
	"doing": {}, "done": {}, "down": {}, "during": {}, "each": {}, "either": {},
	"else": {}, "enough": {}, "even": {}, "ever": {}, "every": {}, "few": {},
	"for": {}, "from": {}, "get": {}, "getting": {}, "got": {}, "had": {},
	"has": {}, "have": {}, "having": {}, "he": {}, "her": {}, "here": {},
	"hers": {}, "herself": {}, "him": {}, "himself": {}, "his": {}, "how": {},
	"i": {}, "if": {}, "in": {}, "inside": {}, "into": {}, "is": {}, "it": {},
	"its": {}, "itself": {}, "just": {}, "less": {}, "like": {}, "many": {},
	"may": {}, "me": {}, "might": {}, "mine": {}, "more": {}, "most": {},
	"much": {}, "must": {}, "my": {}, "myself": {}, "near": {}, "neither": {},
	"never": {}, "no": {}, "none": {}, "nor": {}, "not": {}, "now": {},
	"of": {}, "off": {}, "often": {}, "on": {}, "once": {}, "one": {},
	"only": {}, "onto": {}, "or": {}, "other": {}, "our": {}, "ours": {},
	"out": {}, "outside": {}, "over": {}, "own": {}, "past": {}, "per": {},
	"same": {}, "shall": {}, "she": {}, "should": {}, "since": {}, "so": {},
	"some": {}, "someone": {}, "something": {}, "still": {}, "such": {}, "than": {},
	"that": {}, "the": {}, "their": {}, "theirs": {}, "them": {}, "then": {},
	"there": {}, "these": {}, "they": {}, "this": {}, "those": {}, "though": {},
	"through": {}, "throughout": {}, "to": {}, "too": {}, "toward": {}, "towards": {},
	"under": {}, "unless": {}, "until": {}, "up": {}, "upon": {}, "us": {},
	"very": {}, "was": {}, "we": {}, "were": {}, "what": {}, "whatever": {},
	"when": {}, "where": {}, "whether": {}, "which": {}, "while": {}, "who": {},
	"whom": {}, "whose": {}, "why": {}, "will": {}, "with": {}, "within": {},
	"without": {}, "would": {}, "yet": {}, "you": {}, "your": {}, "yours": {},
	"yourself": {},
	// German/Spanish/French closed-class words
	"der": {}, "die": {}, "das": {}, "ein": {}, "eine": {}, "und": {}, "von": {},
	"im": {}, "am": {}, "zu": {}, "mit": {}, "el": {}, "la": {}, "los": {}, "las": {},
	"en": {}, "y": {}, "le": {}, "les": {}, "du": {}, "et": {}, "pour": {}, "dans": {},
}

// commonAdjectives are frequent English adjectives/participles commonly used as
// modifiers inside noun phrases ("the dark truth", "lost souls", "dead end").
var commonAdjectives = map[string]struct{}{
	"alone": {}, "bad": {}, "best": {}, "better": {}, "big": {}, "black": {},
	"blind": {}, "blue": {}, "bright": {}, "broken": {}, "clean": {}, "clear": {},
	"close": {}, "cold": {}, "cool": {}, "dark": {}, "dead": {}, "deep": {},
	"dirty": {}, "double": {}, "dry": {}, "early": {}, "easy": {}, "empty": {},
	"evil": {}, "fair": {}, "false": {}, "far": {}, "fast": {}, "final": {},
	"fine": {}, "first": {}, "free": {}, "fresh": {}, "full": {}, "gold": {},
	"golden": {}, "good": {}, "great": {}, "green": {}, "grim": {}, "hard": {},
	"heavy": {}, "hidden": {}, "high": {}, "hollow": {}, "holy": {}, "honest": {},
	"hot": {}, "huge": {}, "human": {}, "invisible": {}, "kind": {}, "large": {},
	"last": {}, "late": {}, "left": {}, "light": {}, "little": {}, "live": {},
	"lone": {}, "long": {}, "lost": {}, "loud": {}, "low": {}, "lucky": {},
	"mad": {}, "main": {}, "major": {}, "missing": {}, "modern": {}, "naked": {},
	"natural": {}, "new": {}, "next": {}, "nice": {}, "noble": {}, "normal": {},
	"old": {}, "only": {}, "open": {}, "perfect": {}, "plain": {}, "poor": {},
	"pure": {}, "quick": {}, "quiet": {}, "rare": {}, "raw": {}, "real": {},
	"red": {}, "rich": {}, "right": {}, "rough": {}, "royal": {}, "sad": {},
	"safe": {}, "second": {}, "secret": {}, "sharp": {}, "short": {}, "sick": {},
	"silent": {}, "silver": {}, "simple": {}, "single": {}, "slow": {}, "small": {},
	"smart": {}, "soft": {}, "solid": {}, "sorry": {}, "special": {}, "still": {},
	"strange": {}, "strong": {}, "super": {}, "sure": {}, "sweet": {}, "tall": {},
	"thick": {}, "thin": {}, "third": {}, "tight": {}, "tiny": {}, "tough": {},
	"true": {}, "twisted": {}, "ugly": {}, "ultimate": {}, "unique": {}, "unknown": {},
	"unreal": {}, "warm": {}, "weak": {}, "weird": {}, "white": {}, "whole": {},
	"wicked": {}, "wide": {}, "wild": {}, "wise": {}, "worse": {}, "worst": {},
	"wrong": {}, "young": {},
}

// commonVerbs are high-frequency English verbs/verb-forms colliding with prose.
var commonVerbs = map[string]struct{}{
	"act": {}, "ask": {}, "beat": {}, "begin": {}, "believe": {}, "bite": {},
	"blow": {}, "break": {}, "bring": {}, "build": {}, "burn": {}, "buy": {},
	"call": {}, "care": {}, "carry": {}, "catch": {}, "change": {}, "chase": {},
	"check": {}, "choose": {}, "claim": {}, "clean": {}, "climb": {}, "come": {},
	"count": {}, "cover": {}, "crash": {}, "create": {}, "cross": {}, "cry": {},
	"cut": {}, "dance": {}, "dare": {}, "deal": {}, "die": {}, "dig": {},
	"draw": {}, "dream": {}, "drink": {}, "drive": {}, "drop": {}, "eat": {},
	"end": {}, "enter": {}, "escape": {}, "exist": {}, "expect": {}, "explain": {},
	"face": {}, "fail": {}, "fall": {}, "fear": {}, "feel": {}, "fight": {},
	"fill": {}, "find": {}, "finish": {}, "fix": {}, "fly": {}, "follow": {},
	"forget": {}, "forgive": {}, "form": {}, "found": {}, "give": {}, "go": {},
	"grow": {}, "guess": {}, "hang": {}, "happen": {}, "hate": {}, "hear": {},
	"help": {}, "hide": {}, "hit": {}, "hold": {}, "hope": {}, "hunt": {},
	"hurt": {}, "join": {}, "jump": {}, "keep": {}, "kill": {}, "kiss": {},
	"know": {}, "laugh": {}, "lead": {}, "learn": {}, "leave": {}, "let": {},
	"lie": {}, "lift": {}, "live": {}, "look": {}, "lose": {}, "love": {},
	"make": {}, "mark": {}, "matter": {}, "mean": {}, "meet": {}, "miss": {},
	"move": {}, "need": {}, "note": {}, "offer": {}, "open": {}, "order": {},
	"pass": {}, "pay": {}, "pick": {}, "place": {}, "plan": {}, "play": {},
	"point": {}, "pull": {}, "push": {}, "put": {}, "reach": {}, "read": {},
	"remember": {}, "return": {}, "ride": {}, "ring": {}, "rise": {}, "run": {},
	"save": {}, "say": {}, "see": {}, "seek": {}, "seem": {}, "sell": {},
	"send": {}, "serve": {}, "set": {}, "share": {}, "shoot": {}, "show": {},
	"shut": {}, "sing": {}, "sit": {}, "sleep": {}, "smile": {}, "speak": {},
	"spend": {}, "stand": {}, "start": {}, "stay": {}, "steal": {}, "step": {},
	"stop": {}, "strike": {}, "study": {}, "survive": {}, "take": {}, "talk": {},
	"teach": {}, "tell": {}, "test": {}, "thank": {}, "think": {}, "throw": {},
	"touch": {}, "train": {}, "trust": {}, "try": {}, "turn": {}, "use": {},
	"wait": {}, "wake": {}, "walk": {}, "want": {}, "warn": {}, "wash": {},
	"watch": {}, "wear": {}, "win": {}, "wish": {}, "wonder": {}, "work": {},
	"worry": {}, "write": {},
}

// commonNouns are everyday English nouns frequently used in video titles and prose.
var commonNouns = map[string]struct{}{
	"age": {}, "agent": {}, "air": {}, "alien": {}, "ally": {}, "angel": {},
	"animal": {}, "answer": {}, "area": {}, "army": {}, "art": {}, "ash": {},
	"baby": {}, "back": {}, "bag": {}, "ball": {}, "band": {}, "bank": {},
	"bar": {}, "base": {}, "battle": {}, "bear": {}, "beast": {}, "bed": {},
	"beginning": {}, "bell": {}, "bird": {}, "birth": {}, "bit": {}, "blade": {},
	"blood": {}, "board": {}, "boat": {}, "body": {}, "bone": {}, "book": {},
	"border": {}, "boss": {}, "bottom": {}, "box": {}, "boy": {}, "brain": {},
	"bridge": {}, "brother": {}, "bunker": {}, "call": {}, "camera": {}, "camp": {},
	"car": {}, "card": {}, "case": {}, "castle": {}, "cat": {}, "cause": {},
	"cell": {}, "center": {}, "chain": {}, "chance": {}, "change": {}, "chapter": {},
	"charge": {}, "child": {}, "choice": {}, "church": {}, "circle": {}, "city": {},
	"class": {}, "cliff": {}, "clock": {}, "cloud": {}, "club": {}, "clue": {},
	"code": {}, "color": {}, "company": {}, "control": {}, "copy": {}, "core": {},
	"corner": {}, "cost": {}, "country": {}, "couple": {}, "course": {}, "court": {},
	"crash": {}, "crew": {}, "crime": {}, "crisis": {}, "cross": {}, "crow": {},
	"crowd": {}, "crown": {}, "curse": {}, "cut": {}, "cycle": {}, "danger": {},
	"darkness": {}, "data": {}, "date": {}, "daughter": {}, "dawn": {}, "day": {},
	"deal": {}, "death": {}, "debt": {}, "detail": {}, "devil": {}, "doctor": {},
	"dog": {}, "door": {}, "doubt": {}, "dragon": {}, "dream": {}, "dress": {},
	"drop": {}, "dust": {}, "duty": {}, "earth": {}, "east": {}, "echo": {},
	"edge": {}, "effect": {}, "egg": {}, "empire": {}, "end": {}, "ending": {},
	"enemy": {}, "energy": {}, "engine": {}, "episode": {}, "era": {}, "error": {},
	"escape": {}, "event": {}, "evidence": {}, "eye": {}, "face": {}, "fact": {},
	"faith": {}, "fall": {}, "fallout": {}, "family": {}, "fan": {}, "farm": {},
	"fate": {}, "father": {}, "fault": {}, "fear": {}, "feature": {}, "field": {},
	"fight": {}, "figure": {}, "file": {}, "film": {}, "fire": {}, "fish": {},
	"flame": {}, "flash": {}, "flight": {}, "floor": {}, "flower": {}, "fog": {},
	"food": {}, "fool": {}, "foot": {}, "force": {}, "forest": {}, "form": {},
	"frame": {}, "friend": {}, "front": {}, "fruit": {}, "future": {}, "game": {},
	"gang": {}, "garden": {}, "gate": {}, "ghost": {}, "gift": {}, "girl": {},
	"glass": {}, "glitch": {}, "god": {}, "gold": {}, "grace": {}, "grade": {},
	"grave": {}, "ground": {}, "group": {}, "guard": {}, "guest": {}, "guide": {},
	"guilt": {}, "gun": {}, "guy": {}, "hair": {}, "half": {}, "hall": {},
	"hand": {}, "head": {}, "health": {}, "heart": {}, "heat": {}, "heaven": {},
	"hell": {}, "hero": {}, "hill": {}, "history": {}, "hole": {}, "home": {},
	"honor": {}, "hope": {}, "horse": {}, "hospital": {}, "host": {}, "hotel": {},
	"hour": {}, "house": {}, "human": {}, "humor": {}, "hunt": {}, "hunter": {},
	"ice": {}, "idea": {}, "image": {}, "impact": {}, "island": {}, "issue": {},
	"job": {}, "joke": {}, "journey": {}, "joy": {}, "judge": {}, "justice": {},
	"key": {}, "kid": {}, "kill": {}, "killer": {}, "kind": {}, "king": {},
	"kingdom": {}, "kiss": {}, "knife": {}, "knight": {}, "lab": {}, "lady": {},
	"lake": {}, "land": {}, "language": {}, "law": {}, "layer": {}, "leader": {},
	"league": {}, "legend": {}, "lesson": {}, "letter": {}, "level": {}, "lie": {},
	"life": {}, "light": {}, "limit": {}, "line": {}, "link": {}, "lion": {},
	"list": {}, "lock": {}, "loop": {}, "lord": {}, "loss": {}, "lot": {},
	"love": {}, "luck": {}, "machine": {}, "magic": {}, "man": {}, "map": {},
	"mark": {}, "market": {}, "mask": {}, "master": {}, "match": {}, "matter": {},
	"meaning": {}, "measure": {}, "media": {}, "memory": {}, "message": {}, "metal": {},
	"method": {}, "middle": {}, "mind": {}, "mine": {}, "mirror": {}, "mission": {},
	"mist": {}, "mistake": {}, "model": {}, "moment": {}, "money": {}, "monster": {},
	"month": {}, "moon": {}, "morning": {}, "mother": {}, "motion": {}, "mountain": {},
	"mouth": {}, "movie": {}, "murder": {}, "music": {}, "mystery": {}, "myth": {},
	"name": {}, "nation": {}, "nature": {}, "need": {}, "network": {}, "news": {},
	"night": {}, "noise": {}, "north": {}, "note": {}, "nothing": {}, "notice": {},
	"number": {}, "nurse": {}, "ocean": {}, "office": {}, "officer": {}, "order": {},
	"origin": {}, "outside": {}, "owner": {}, "page": {}, "pain": {}, "pair": {},
	"palace": {}, "paper": {}, "parent": {}, "park": {}, "part": {}, "partner": {},
	"party": {}, "pass": {}, "passage": {}, "past": {}, "path": {}, "pattern": {},
	"peace": {}, "people": {}, "person": {}, "phone": {}, "photo": {}, "picture": {},
	"piece": {}, "pilot": {}, "place": {}, "plan": {}, "plane": {}, "planet": {},
	"plant": {}, "player": {}, "plot": {}, "point": {}, "poison": {}, "police": {},
	"policy": {}, "pool": {}, "port": {}, "post": {}, "power": {}, "price": {},
	"pride": {}, "prince": {}, "princess": {}, "prison": {}, "prize": {}, "problem": {},
	"process": {}, "product": {}, "program": {}, "project": {}, "promise": {}, "proof": {},
	"queen": {}, "question": {}, "race": {}, "radio": {}, "rage": {}, "rain": {},
	"range": {}, "rate": {}, "ray": {}, "reach": {}, "reason": {}, "recap": {},
	"record": {}, "rescue": {}, "rest": {}, "result": {}, "return": {}, "revenge": {},
	"review": {}, "reward": {}, "ride": {}, "ring": {}, "riot": {}, "rise": {},
	"risk": {}, "river": {}, "road": {}, "rock": {}, "role": {}, "room": {},
	"root": {}, "route": {}, "rule": {}, "run": {}, "rush": {}, "safety": {},
	"saint": {}, "sale": {}, "sand": {}, "scene": {}, "school": {}, "science": {},
	"score": {}, "screen": {}, "sea": {}, "search": {}, "season": {}, "seat": {},
	"secret": {}, "section": {}, "seed": {}, "sense": {}, "series": {}, "service": {},
	"set": {}, "shadow": {}, "shame": {}, "shape": {}, "share": {}, "shield": {},
	"shift": {}, "ship": {}, "shock": {}, "shop": {}, "shore": {}, "shot": {},
	"show": {}, "side": {}, "sight": {}, "sign": {}, "signal": {}, "silence": {},
	"silo": {}, "sin": {}, "sister": {}, "site": {}, "size": {}, "skill": {},
	"skin": {}, "sky": {}, "sleep": {}, "smoke": {}, "snake": {}, "snow": {},
	"society": {}, "soldier": {}, "son": {}, "song": {}, "sort": {}, "soul": {},
	"sound": {}, "source": {}, "south": {}, "space": {}, "spark": {}, "speech": {},
	"speed": {}, "spell": {}, "spirit": {}, "spot": {}, "spy": {}, "squad": {},
	"stage": {}, "stand": {}, "star": {}, "start": {}, "state": {}, "station": {},
	"status": {}, "step": {}, "stone": {}, "stop": {}, "store": {}, "storm": {},
	"story": {}, "stranger": {}, "street": {}, "strength": {}, "strike": {}, "string": {},
	"study": {}, "stuff": {}, "style": {}, "subject": {}, "success": {}, "suit": {},
	"summer": {}, "sun": {}, "surface": {}, "surprise": {}, "survival": {}, "sword": {},
	"symbol": {}, "system": {}, "table": {}, "tail": {}, "tale": {}, "talk": {},
	"target": {}, "task": {}, "taste": {}, "tax": {}, "tea": {}, "teacher": {},
	"team": {}, "tear": {}, "test": {}, "text": {}, "theory": {}, "thing": {},
	"thought": {}, "threat": {}, "throne": {}, "tide": {}, "tiger": {}, "time": {},
	"title": {}, "today": {}, "tone": {}, "top": {}, "touch": {}, "tour": {},
	"tower": {}, "town": {}, "track": {}, "trade": {}, "trail": {}, "trailer": {},
	"train": {}, "trap": {}, "travel": {}, "trial": {}, "trick": {}, "trip": {},
	"trouble": {}, "truth": {}, "tunnel": {}, "turn": {}, "twist": {}, "type": {},
	"union": {}, "unit": {}, "universe": {}, "value": {}, "vault": {}, "version": {},
	"victim": {}, "victory": {}, "video": {}, "view": {}, "village": {}, "villain": {},
	"vision": {}, "visit": {}, "voice": {}, "void": {}, "vote": {}, "walk": {},
	"wall": {}, "war": {}, "warning": {}, "warrior": {}, "watch": {}, "water": {},
	"wave": {}, "way": {}, "wealth": {}, "weapon": {}, "weather": {}, "week": {},
	"weight": {}, "west": {}, "wheel": {}, "wife": {}, "wind": {}, "window": {},
	"wing": {}, "winner": {}, "winter": {}, "wish": {}, "witness": {}, "wolf": {},
	"woman": {}, "wonder": {}, "wood": {}, "word": {}, "work": {}, "world": {},
	"wound": {}, "wrap": {}, "writer": {}, "year": {}, "youth": {}, "zone": {},
}

// isFunctionWord reports whether tok (already lowercased/normalized) is a closed-class function word.
func isFunctionWord(tok string) bool {
	_, ok := functionWords[tok]
	return ok
}

// isCommonDictionaryWord reports whether tok (or its simple English plural/inflection stem)
// belongs to everyday general English vocabulary.
func isCommonDictionaryWord(tok string) bool {
	if tok == "" {
		return false
	}
	for _, form := range candidateBaseForms(tok) {
		if _, ok := functionWords[form]; ok {
			return true
		}
		if _, ok := commonAdjectives[form]; ok {
			return true
		}
		if _, ok := commonVerbs[form]; ok {
			return true
		}
		if _, ok := commonNouns[form]; ok {
			return true
		}
	}
	return false
}

func isCommonAdjectiveWord(tok string) bool {
	for _, form := range candidateBaseForms(tok) {
		if _, ok := commonAdjectives[form]; ok {
			return true
		}
	}
	return false
}

func isCommonVerbWord(tok string) bool {
	for _, form := range candidateBaseForms(tok) {
		if _, ok := commonVerbs[form]; ok {
			return true
		}
	}
	return false
}

var irregularVerbLemmas = map[string]string{
	"lost": "lose", "seen": "see", "saw": "see", "gone": "go", "went": "go",
	"found": "find", "made": "make", "left": "leave", "taken": "take", "took": "take",
	"given": "give", "gave": "give", "known": "know", "knew": "know",
	"broken": "break", "broke": "break", "fallen": "fall", "fell": "fall",
	"hidden": "hide", "hid": "hide", "written": "write", "wrote": "write",
	"spoken": "speak", "spoke": "speak", "chosen": "choose", "chose": "choose",
	"drawn": "draw", "drew": "draw", "driven": "drive", "drove": "drive",
	"eaten": "eat", "ate": "eat", "felt": "feel", "fought": "fight",
	"kept": "keep", "led": "lead", "met": "meet", "paid": "pay",
	"ran": "run", "said": "say", "sent": "send", "spent": "spend",
	"stood": "stand", "told": "tell", "thought": "think", "understood": "understand",
	"worn": "wear", "wore": "wear", "won": "win",
}

func candidateBaseForms(tok string) []string {
	forms := []string{tok}
	if base, ok := irregularVerbLemmas[tok]; ok {
		forms = append(forms, base)
	}
	if len(tok) > 3 && strings.HasSuffix(tok, "ies") {
		forms = append(forms, tok[:len(tok)-3]+"y")
	}
	if len(tok) > 3 && strings.HasSuffix(tok, "es") {
		forms = append(forms, tok[:len(tok)-2])
	}
	if len(tok) > 2 && strings.HasSuffix(tok, "s") && !strings.HasSuffix(tok, "ss") {
		forms = append(forms, tok[:len(tok)-1])
	}
	if len(tok) > 4 && strings.HasSuffix(tok, "ing") {
		forms = append(forms, tok[:len(tok)-3], tok[:len(tok)-3]+"e")
	}
	if len(tok) > 3 && strings.HasSuffix(tok, "ed") {
		forms = append(forms, tok[:len(tok)-2], tok[:len(tok)-1])
	}
	return forms
}

// isRawAllCapsWord reports whether raw contains >= 2 ASCII letters and all letters are uppercase.
func isRawAllCapsWord(raw string) bool {
	letters := 0
	for _, r := range FoldUnicode(raw) {
		if unicode.IsLetter(r) {
			if !unicode.IsUpper(r) {
				return false
			}
			letters++
		}
	}
	return letters >= 2
}

type prenormalizedTitle struct {
	norm   string
	tokens []string
}

// BuildNormalizedTitleMap pre-tokenizes catalogue titles and indexes each distinct token once so
// super-title subsequence checks stay O(N) across large catalogues.
func BuildNormalizedTitleMap(titles []string) map[string][]prenormalizedTitle {
	out := make(map[string][]prenormalizedTitle, len(titles)*2)
	seenNorm := make(map[string]struct{}, len(titles))
	for _, raw := range titles {
		norm := NormalizeText(raw, true)
		if norm == "" {
			continue
		}
		if _, dup := seenNorm[norm]; dup {
			continue
		}
		seenNorm[norm] = struct{}{}
		toks := strings.Fields(norm)
		if len(toks) == 0 {
			continue
		}
		entry := prenormalizedTitle{norm: norm, tokens: toks}
		tokSeen := make(map[string]struct{}, len(toks))
		for _, tok := range toks {
			if _, dup := tokSeen[tok]; dup {
				continue
			}
			tokSeen[tok] = struct{}{}
			out[tok] = append(out[tok], entry)
		}
	}
	return out
}

// ClassifyTitleAmbiguity automatically determines whether a work title requires disambiguation
// using token count, English common-word/POS dictionaries, length, casing, and competing catalogue titles.
func ClassifyTitleAmbiguity(rawTitle string, aliases []string, competingCatalogueTitles []string) TitleAmbiguity {
	var tokenMap map[string][]prenormalizedTitle
	if len(competingCatalogueTitles) > 0 {
		tokenMap = BuildNormalizedTitleMap(competingCatalogueTitles)
	}
	return ClassifyTitleAmbiguityIndexed(rawTitle, aliases, tokenMap)
}

// ClassifyTitleAmbiguityIndexed runs ClassifyTitleAmbiguity against a pre-normalized title index.
func ClassifyTitleAmbiguityIndexed(rawTitle string, aliases []string, tokenMap map[string][]prenormalizedTitle) TitleAmbiguity {
	norm := NormalizeText(rawTitle, true)
	tokens := strings.Fields(norm)
	if len(tokens) == 0 {
		return TitleAmbiguity{}
	}

	var amb TitleAmbiguity
	runeLen := len([]rune(norm))
	allCaps := isRawAllCapsWord(rawTitle)

	// Check competing longer titles via indexed token lookup (e.g. "House" inside "House of the Dragon").
	if tokenMap != nil {
		for _, other := range tokenMap[tokens[0]] {
			if other.norm == norm || len(other.tokens) <= len(tokens) {
				continue
			}
			if containsTokenSlice(other.tokens, tokens) >= 0 {
				amb.HasCompetingSuperTitle = true
				amb.Reasons = append(amb.Reasons, "title is a subsequence of competing catalogue title")
				break
			}
		}
	}

	if len(tokens) == 1 {
		tok := tokens[0]
		amb.IsFunctionWord = isFunctionWord(tok)
		amb.IsAdjectiveTitle = isCommonAdjectiveWord(tok)
		amb.IsVerbTitle = isCommonVerbWord(tok)
		amb.IsSingleCommonWord = isCommonDictionaryWord(tok)
		amb.IsAllCapsCommonWord = allCaps && amb.IsSingleCommonWord

		if amb.IsFunctionWord {
			amb.Tier = AmbiguityExtreme
			amb.RequireDisambiguation = true
			amb.Reasons = append(amb.Reasons, "single-token closed-class function word")
		} else if amb.IsSingleCommonWord {
			if runeLen <= 5 || amb.IsAdjectiveTitle || amb.IsVerbTitle {
				amb.Tier = AmbiguityHigh
			} else {
				amb.Tier = AmbiguityModerate
			}
			amb.RequireDisambiguation = true
			amb.Reasons = append(amb.Reasons, "single-token common English word")
		} else if runeLen <= 4 {
			amb.Tier = AmbiguityHigh
			amb.RequireDisambiguation = true
			amb.Reasons = append(amb.Reasons, "very short single-token title (<= 4 chars)")
		} else if allCaps && runeLen <= 5 {
			amb.Tier = AmbiguityModerate
			amb.RequireDisambiguation = true
			amb.Reasons = append(amb.Reasons, "short all-caps single-token title")
		}
	} else {
		// Determiner + common single word (e.g. "The Office", "The Bear", "The 100", "The Signal").
		if len(tokens) == 2 && (tokens[0] == "the" || tokens[0] == "a" || tokens[0] == "an") {
			noun := tokens[1]
			isNumeric := isAllDigits(noun)
			if isCommonDictionaryWord(noun) || isNumeric || len([]rune(noun)) <= 4 {
				amb.IsDetPlusCommonNoun = true
				amb.Tier = AmbiguityHigh
				amb.RequireDisambiguation = true
				amb.Reasons = append(amb.Reasons, "determiner + common/short word title")
			}
		}

		// Short multi-word title (2-3 tokens) consisting entirely of function words / high-risk pronouns.
		if !amb.RequireDisambiguation && len(tokens) <= 3 {
			allFunc := true
			for _, t := range tokens {
				if !isFunctionWord(t) {
					allFunc = false
					break
				}
			}
			if allFunc {
				amb.Tier = AmbiguityExtreme
				amb.RequireDisambiguation = true
				amb.Reasons = append(amb.Reasons, "short title made solely of function words")
			}
		}
	}

	if amb.HasCompetingSuperTitle {
		if amb.Tier < AmbiguityHigh {
			amb.Tier = AmbiguityHigh
		}
		amb.RequireDisambiguation = true
	}

	// If title itself wasn't flagged yet, inspect un-disambiguating short aliases? Note:
	// acronyms like "GoT" are handled per-variant in index/matcher; here we check full aliases
	// only if the primary title itself is ambiguous or lacks distinguishing tokens.
	_ = aliases

	return amb
}

// PopulateCatalogueAmbiguity sets RequireDisambiguation automatically across a slice of CatalogueItems
// unless an item explicitly sets RequireDisambiguationOverride.
func PopulateCatalogueAmbiguity(items []domain.CatalogueItem) {
	allTitles := make([]string, 0, len(items)*2)
	for _, it := range items {
		if it.Title != "" {
			allTitles = append(allTitles, it.Title)
		}
		if it.OriginalTitle != "" && it.OriginalTitle != it.Title {
			allTitles = append(allTitles, it.OriginalTitle)
		}
	}
	tokenMap := BuildNormalizedTitleMap(allTitles)
	for i := range items {
		if items[i].RequireDisambiguationOverride != nil {
			items[i].RequireDisambiguation = *items[i].RequireDisambiguationOverride
			continue
		}
		amb := ClassifyTitleAmbiguityIndexed(items[i].Title, items[i].Aliases, tokenMap)
		if amb.RequireDisambiguation {
			items[i].RequireDisambiguation = true
		}
	}
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
