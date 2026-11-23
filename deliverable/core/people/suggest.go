package people

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Suggestion proposes merging two persons that look like the same person (people.md).
type Suggestion struct {
	// ID is derived from the members' identities, so it survives recomputation.
	ID string `json:"id"`
	// PersonIDs are the two persons, in person order.
	PersonIDs [2]int64 `json:"person_ids"`
	// Reason says why, in plain words: "Similar names", or "Name in your contacts" when a contact
	// card's name matched (people.md "Suggestions").
	Reason string `json:"reason"`
	// refsA and refsB are the identities of the two persons, for the dismiss op.
	refsA, refsB []Ref
}

// nameWords splits a name into its comparable words: case-, accent- and punctuation-insensitive,
// keeping words of at least three letters.
func nameWords(name string) []string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	folded, _, err := transform.String(t, name)
	if err != nil {
		folded = name
	}
	folded = strings.ToLower(folded)
	fields := strings.FieldsFunc(folded, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	var out []string
	seen := map[string]bool{}
	for _, f := range fields {
		letters := 0
		for _, r := range f {
			if unicode.IsLetter(r) {
				letters++
			}
		}
		if letters < 3 || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

// nameWordsAll folds a name like nameWords (case, accents, punctuation) but keeps every word that has
// a letter, in order, for exact full-name comparison.
func nameWordsAll(name string) []string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	folded, _, err := transform.String(t, name)
	if err != nil {
		folded = name
	}
	// An apostrophe is part of its word: "Dave's" is one word, not "dave" and "s" (people.md).
	folded = strings.NewReplacer("'", "", "’", "", "ʼ", "", "`", "").Replace(folded)
	fields := strings.FieldsFunc(strings.ToLower(folded), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	var out []string
	for _, f := range fields {
		for _, r := range f {
			if unicode.IsLetter(r) {
				out = append(out, f)
				break
			}
		}
	}
	return out
}

// suggest finds pairs of persons on different networks, with no shared key, whose names are similar:
// every word of one name appears in the other. Self, split-apart and dismissed pairs are skipped.
func (e *Engine) suggest(snap *snapshot, g *grouping, plans []*personPlan) []*Suggestion {
	type cand struct {
		plan     *personPlan
		networks map[string]bool
		names    [][]string
		keys     map[string]bool
		// cardNames are the names (joined words) that come from contact cards.
		cardNames map[string]bool
		// hasChat is true when the person has a chat or email identity, not only contact cards.
		hasChat bool
	}
	cands := make([]*cand, len(plans))
	index := map[string][]int{} // word → candidate indexes, ascending
	for ci, p := range plans {
		c := &cand{plan: p, networks: map[string]bool{}, keys: map[string]bool{}, cardNames: map[string]bool{}}
		cands[ci] = c
		if p.self || snap.onlyInMarketplace(p.members) {
			continue
		}
		seenName := map[string]bool{}
		addName := func(name string, card bool) {
			if looksLikePhone(name) {
				return
			}
			words := nameWords(name)
			key := strings.Join(words, " ")
			if len(words) == 0 {
				return
			}
			if card {
				c.cardNames[key] = true
			}
			if seenName[key] {
				return
			}
			seenName[key] = true
			c.names = append(c.names, words)
		}
		addName(p.name, false)
		for _, i := range p.members {
			id := snap.idents[i]
			// Contact cards count as names, not as networks (people.md "Suggestions"), so a contact
			// saved twice, or a card and a chat identity, can still be suggested.
			card := IsContactNetwork(id.Ref.Network)
			if !card {
				c.hasChat = true
				c.networks[id.Ref.Network] = true
			}
			for _, k := range id.Keys {
				c.keys[k] = true
			}
			addName(id.Name, card)
		}
		words := map[string]bool{}
		for _, n := range c.names {
			for _, w := range n {
				words[w] = true
			}
		}
		for w := range words {
			index[w] = append(index[w], ci)
		}
	}
	for w := range index {
		sort.Ints(index[w])
	}

	seen := map[[2]int]bool{}
	var out []*Suggestion
	for ai, a := range cands {
		if a.plan.self {
			continue
		}
		for _, words := range a.names {
			// Persons whose names contain every word of this name.
			var hits []int
			for wi, w := range words {
				if wi == 0 {
					hits = append([]int(nil), index[w]...)
					continue
				}
				hits = intersect(hits, index[w])
				if len(hits) == 0 {
					break
				}
			}
			for _, bi := range hits {
				if bi == ai {
					continue
				}
				pk := [2]int{min(ai, bi), max(ai, bi)}
				if seen[pk] {
					continue
				}
				b := cands[bi]
				if (!a.hasChat && !b.hasChat) || !containsName(b.names, words) || !disjoint(a.networks, b.networks) || !disjoint(a.keys, b.keys) {
					continue
				}
				seen[pk] = true
				if g.keptApart(a.plan.members, b.plan.members) || g.wasDismissed(a.plan.members, b.plan.members) {
					continue
				}
				first, second := cands[pk[0]].plan, cands[pk[1]].plan
				s := &Suggestion{PersonIDs: [2]int64{first.id, second.id}, Reason: "Similar names"}
				if a.cardNames[strings.Join(words, " ")] || cardHas(b.cardNames, words) {
					s.Reason = "Name in your contacts"
				}
				for _, i := range first.members {
					s.refsA = append(s.refsA, snap.idents[i].Ref)
				}
				for _, i := range second.members {
					s.refsB = append(s.refsB, snap.idents[i].Ref)
				}
				s.ID = suggestionID(s.refsA, s.refsB)
				out = append(out, s)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PersonIDs[0] != out[j].PersonIDs[0] {
			return out[i].PersonIDs[0] < out[j].PersonIDs[0]
		}
		return out[i].PersonIDs[1] < out[j].PersonIDs[1]
	})
	return out
}

// cardHas reports whether one of a person's contact-card names contains every word.
func cardHas(cardNames map[string]bool, words []string) bool {
	for key := range cardNames {
		if containsName([][]string{strings.Fields(key)}, words) {
			return true
		}
	}
	return false
}

func containsName(names [][]string, words []string) bool {
	for _, n := range names {
		all := true
		for _, w := range words {
			if !contains(n, w) {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}

func contains(sorted []string, w string) bool {
	i := sort.SearchStrings(sorted, w)
	return i < len(sorted) && sorted[i] == w
}

func intersect(a, b []int) []int {
	var out []int
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] == b[j]:
			out = append(out, a[i])
			i++
			j++
		case a[i] < b[j]:
			i++
		default:
			j++
		}
	}
	return out
}

func disjoint(a, b map[string]bool) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	for k := range a {
		if b[k] {
			return false
		}
	}
	return true
}

func suggestionID(a, b []Ref) string {
	all := append(append([]Ref(nil), a...), b...)
	sort.Slice(all, func(i, j int) bool { return all[i].less(all[j]) })
	h := sha256.New()
	for _, r := range all {
		h.Write([]byte(r.Network))
		h.Write([]byte{0})
		h.Write([]byte(r.NativeID))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:20]
}

func sameSuggestions(a, b []*Suggestion) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].PersonIDs != b[i].PersonIDs || a[i].Reason != b[i].Reason {
			return false
		}
	}
	return true
}
