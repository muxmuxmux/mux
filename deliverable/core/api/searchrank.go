package api

import (
	"math"
	"sort"
	"strings"
	"unicode/utf8"
)

// Hub search ranking (views.md "Ranking"). Every weight of the score is here, so the documented
// table and the code stay one:
//
//	score = 100 × type × match × field × (1 + closeWeight × closeness + recentWeight × recency) × diversity

// Match quality, best first.
const (
	matchExact      = 1.00
	matchPrefix     = 0.85
	matchWordPrefix = 0.70
	matchTypo       = 0.45
	matchSubstring  = 0.30
	// Messages match through the full-text index: a whole word, or a word prefix.
	matchTextWord   = 0.75
	matchTextPrefix = 0.65
)

// Field weights: where the match was.
const (
	fieldCode   = 1.3 // a tracking number, order number, booking code or flight number, exactly
	fieldName   = 1.0 // a person's name or a chat's title
	fieldHandle = 0.8 // a handle, email address, phone number or another identity name
	fieldGraph  = 0.7 // a Graph fact: city, employer, group, circle
	fieldText   = 0.5 // message text, file name or transcript
)

// Result type weights.
var typeWeight = map[string]float64{
	"person":   1.0,
	"chat":     0.95,
	"tracking": 0.95, // a delivery, flight, booking or trip, like a conversation
	"file":     0.65,
	"message":  0.6,
	"photo":    0.6,
	"video":    0.6,
	"audio":    0.6,
	"location": 0.6,
	"link":     0.6,
	"event":    0.6,
	"call":     0.5,
}

// Closeness and recency.
const (
	closeWeight  = 0.6
	recentWeight = 0.5

	closeEngaged        = 0.5  // someone the user chats with
	closeCard           = 0.35 // a contact card
	closeDirFriend      = 0.15 // a directory friend or connection
	closeDirMember      = 0.05 // another directory member
	closeSearch         = 0.0  // known only from a live search
	closeGroupChat      = 0.3  // a group chat the user is in, before its volume and recency
	closeTrackingActive = 0.5  // a delivery, flight or booking still under way
	closeVolumeMax      = 0.2  // up to this much for the number of messages…
	closeVolumeFull     = 1000 // …reached at this many
	closeRecentMax      = 0.2  // up to this much for recent activity…
	closeRecentDays     = 90.0 // …fading with this time constant
	closeStarred        = 0.15 // Graph's Keep in touch star
	closeCadence        = 0.05 // a hand-set Keep in touch cadence
	recencyDays         = 30.0 // a message's recency fades with this time constant
	diversityDecay      = 0.6  // each further message of one conversation counts this much of the one before
	maxPerConv          = 5    // at most this many messages of one conversation
	maxHubResults       = 60
	liveWeight          = 0.5 // a live network result scores this much of the same local match…
	liveCap             = 45  // …and never more, below a decent local person or group (66 or more)
	typoMinLen          = 4   // query words shorter than this never match by typo
	typoTwoEditsFrom    = 8   // query words this long allow two edits
)

// closenessIn are the facts closeness is computed from.
type closenessIn struct {
	// tierRank is people.TierRank: 0 chats, 1 card, 2 directory friend, 3 directory member, 4 search;
	// -1 for a group chat.
	tierRank   int
	messages   int
	lastTS     int64
	starred    bool
	hasCadence bool
}

func closeness(in closenessIn, nowMS int64) float64 {
	c := 0.0
	switch in.tierRank {
	case -1:
		c = closeGroupChat
	case 0:
		c = closeEngaged
	case 1:
		c = closeCard
	case 2:
		c = closeDirFriend
	case 3:
		c = closeDirMember
	default:
		c = closeSearch
	}
	if in.messages > 0 {
		c += closeVolumeMax * math.Min(1, math.Log10(1+float64(in.messages))/math.Log10(1+closeVolumeFull))
	}
	if in.lastTS > 0 {
		c += closeRecentMax * decay(nowMS-in.lastTS, closeRecentDays)
	}
	if in.starred {
		c += closeStarred
	}
	if in.hasCadence {
		c += closeCadence
	}
	return math.Min(1, c)
}

// decay is e^(−age ÷ days), 1 for the future.
func decay(ageMS int64, days float64) float64 {
	if ageMS <= 0 {
		return 1
	}
	return math.Exp(-float64(ageMS) / (days * 24 * 3600 * 1000))
}

// recency is a message's freshness, 0 to 1.
func recency(ts, nowMS int64) float64 { return decay(nowMS-ts, recencyDays) }

// score combines the factors into one number.
func score(kind string, match, field, close, recent float64) float64 {
	return 100 * typeWeight[kind] * match * field * (1 + closeWeight*close + recentWeight*recent)
}

// liveScore is a live network result's score: the local score scaled down and capped, so it
// never ranks above a local person or group matching at a word's start.
func liveScore(match, field, close float64) float64 {
	return math.Round(math.Min(liveCap, liveWeight*score("person", match, field, close, 0))*100) / 100
}

// nameMatch rates how well a folded query matches a folded name: exact, prefix, word prefix, typo
// or substring, 0 for none. Every query word must match for a word or typo match.
func nameMatch(name, q string) float64 {
	if q == "" || name == "" {
		return 0
	}
	if name == q {
		return matchExact
	}
	if strings.HasPrefix(name, q) {
		return matchPrefix
	}
	words := splitWords(name)
	terms := splitWords(q)
	if len(terms) == 0 {
		return 0
	}
	if allTerms(terms, words, func(t, w string) bool { return strings.HasPrefix(w, t) }) {
		return matchWordPrefix
	}
	if allTerms(terms, words, func(t, w string) bool { return strings.HasPrefix(w, t) || typoMatch(t, w) }) &&
		anyTerm(terms, func(t string) bool { return utf8.RuneCountInString(t) >= typoMinLen }) {
		return matchTypo
	}
	if strings.Contains(name, q) {
		return matchSubstring
	}
	return 0
}

// textMatch rates a message the full-text index matched: every query word a whole word of the text,
// or else a word prefix.
func textMatch(text, q string) float64 {
	words := splitWords(text)
	terms := splitWords(q)
	if len(terms) > 0 && allTerms(terms, words, func(t, w string) bool { return t == w }) {
		return matchTextWord
	}
	return matchTextPrefix
}

func allTerms(terms, words []string, ok func(t, w string) bool) bool {
	for _, t := range terms {
		found := false
		for _, w := range words {
			if ok(t, w) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func anyTerm(terms []string, ok func(string) bool) bool {
	for _, t := range terms {
		if ok(t) {
			return true
		}
	}
	return false
}

// splitWords splits folded text into words at anything that is not a letter or digit.
func splitWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r >= 0x80 && !isSpaceOrPunct(r))
	})
}

func isSpaceOrPunct(r rune) bool {
	switch r {
	case ' ', '–', '—', '‘', '’', '“', '”', '…', '·':
		return true
	}
	return false
}

// typoMatch reports whether a query word is within the allowed edits of a word, or of the word's
// start as long as the query word (so a typo while still typing matches too).
func typoMatch(t, w string) bool {
	n := utf8.RuneCountInString(t)
	if n < typoMinLen {
		return false
	}
	max := 1
	if n >= typoTwoEditsFrom {
		max = 2
	}
	if editDistance(t, w, max) <= max {
		return true
	}
	wr := []rune(w)
	if len(wr) > n {
		return editDistance(t, string(wr[:n]), max) <= max
	}
	return false
}

// editDistance is the Damerau–Levenshtein (optimal string alignment) distance of a and b, or max+1
// as soon as it must exceed max.
func editDistance(a, b string, max int) int {
	ar, br := []rune(a), []rune(b)
	if d := len(ar) - len(br); d > max || -d > max {
		return max + 1
	}
	prev2 := make([]int, len(br)+1)
	prev := make([]int, len(br)+1)
	cur := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		cur[0] = i
		rowMin := cur[0]
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			v := min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && ar[i-1] == br[j-2] && ar[i-2] == br[j-1] {
				v = min(v, prev2[j-2]+1)
			}
			cur[j] = v
			rowMin = min(rowMin, v)
		}
		if rowMin > max {
			return max + 1
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(br)]
}

// ranked is one scored hub search result before it is sent.
type ranked struct {
	res  *RankedResult
	conv int64 // the message's conversation, for diversity
	ts   int64
	name string
}

// rankAll applies the per-conversation diversity to messages, then orders everything by score,
// most recent first on a tie, then name, and keeps the best.
func rankAll(rs []*ranked, limit int) []*RankedResult {
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].res.Score > rs[j].res.Score })
	perConv := map[int64]int{}
	kept := rs[:0]
	for _, r := range rs {
		if r.conv != 0 {
			n := perConv[r.conv]
			if n >= maxPerConv {
				continue
			}
			perConv[r.conv] = n + 1
			r.res.Score *= math.Pow(diversityDecay, float64(n))
		}
		kept = append(kept, r)
	}
	sort.SliceStable(kept, func(i, j int) bool {
		a, b := kept[i], kept[j]
		if a.res.Score != b.res.Score {
			return a.res.Score > b.res.Score
		}
		if a.ts != b.ts {
			return a.ts > b.ts
		}
		return a.name < b.name
	})
	if len(kept) > limit {
		kept = kept[:limit]
	}
	out := make([]*RankedResult, len(kept))
	for i, r := range kept {
		r.res.Score = math.Round(r.res.Score*100) / 100
		out[i] = r.res
	}
	return out
}
