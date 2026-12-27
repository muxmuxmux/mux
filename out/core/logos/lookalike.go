package logos

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
	"golang.org/x/text/unicode/norm"
)

// Lookalike domains (sender-logos.md "Lookalike domains"): a website icon is never shown for a
// domain that imitates one the user already corresponds with, since any site can copy a familiar
// icon. There is no built-in brand list; the known domains come from the user's own people.

// confusables maps characters that render like an ASCII letter or digit to it: Cyrillic, Greek and
// other common homoglyphs, and digits that pass for letters.
var confusables = map[rune]string{
	'а': "a", 'е': "e", 'о': "o", 'р': "p", 'с': "c", 'у': "y", 'х': "x", 'і': "i", 'ј': "j",
	'ѕ': "s", 'ԁ': "d", 'ɡ': "g", 'һ': "h", 'ӏ': "l", 'ԛ': "q", 'ԝ': "w", 'к': "k", 'м': "m",
	'н': "h", 'т': "t", 'в': "b", 'п': "n", 'ь': "b",
	'α': "a", 'ο': "o", 'ρ': "p", 'ν': "v", 'τ': "t", 'ι': "i", 'κ': "k", 'χ': "x", 'υ': "u",
	'ε': "e", 'μ': "u", 'η': "n",
	'ı': "i", 'ł': "l", 'ŀ': "l", 'ø': "o", 'ð': "d", 'đ': "d", 'ħ': "h",
	'0': "o", '1': "l", '3': "e", '5': "s", '|': "l",
}

// skeleton reduces a domain to the characters it looks like: Unicode labels decoded, homoglyphs
// and look-alike digits mapped, accents dropped, and "rn" and "vv" read as "m" and "w".
func skeleton(domain string) string {
	if u, err := idna.ToUnicode(domain); err == nil {
		domain = u
	}
	domain = strings.ToLower(domain)
	var b strings.Builder
	for _, r := range domain {
		if m, ok := confusables[r]; ok {
			b.WriteString(m)
			continue
		}
		if r < 0x80 {
			b.WriteRune(r)
			continue
		}
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if base, ok := latinBase(r); ok {
			b.WriteRune(base)
			continue
		}
		b.WriteRune(r)
	}
	return digraphs.Replace(b.String())
}

// digraphs are the letter pairs that read as one letter.
var digraphs = strings.NewReplacer("rn", "m", "vv", "w", "cl", "d")

// latinBase strips the accents of a Latin letter (é → e).
func latinBase(r rune) (rune, bool) {
	base, _ := utf8.DecodeRuneInString(norm.NFD.String(string(r)))
	return base, base >= 'a' && base <= 'z'
}

// label is the part of an organisational domain before its public suffix.
func label(domain string) string {
	suffix, _ := publicsuffix.PublicSuffix(domain)
	return strings.TrimSuffix(strings.TrimSuffix(domain, suffix), ".")
}

// editDistance is the optimal string alignment distance: insertions, deletions, substitutions
// and swaps of adjacent characters.
func editDistance(a, b string) int {
	x, y := []rune(a), []rune(b)
	d := make([][]int, len(x)+1)
	for i := range d {
		d[i] = make([]int, len(y)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(x); i++ {
		for j := 1; j <= len(y); j++ {
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && x[i-1] == y[j-2] && x[i-2] == y[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(x)][len(y)]
}

// Lookalike returns the known organisational domain that domain imitates, or "". A domain the
// user knows is never a lookalike. Two domains are alike when their skeletons are equal (an IDN
// homograph, look-alike digits, "rn" for "m") or close: at most one edit for labels of 4 to 11
// characters and two for longer ones. Labels shorter than 4 characters are never compared.
func Lookalike(domain string, known map[string]int) string {
	return lookalike(domain, known, knownSkeletons)
}

// knownDomain is a domain a lookalike could imitate, with what comparing it needs.
type knownDomain struct {
	name, skeleton string
	// The lengths, in characters, of the skeletons of the domain and of its label.
	skeletonLength, labelLength int
}

// knownSkeletons reads the known domains with a personal person, in name order.
func knownSkeletons(known map[string]int) []knownDomain {
	out := make([]knownDomain, 0, len(known))
	for k, n := range known {
		if n > 0 {
			sk := skeleton(k)
			out = append(out, knownDomain{k, sk, utf8.RuneCountInString(sk), utf8.RuneCountInString(skeleton(label(k)))})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

func lookalike(domain string, known map[string]int, skeletons func(map[string]int) []knownDomain) string {
	domain = strings.ToLower(strings.TrimSuffix(domain, "."))
	if domain == "" || known[domain] > 0 {
		return ""
	}
	sk := skeleton(domain)
	lab := skeleton(label(domain))
	skLen, labLen := utf8.RuneCountInString(sk), utf8.RuneCountInString(lab)
	for _, k := range skeletons(known) {
		if k.skeleton == sk {
			return k.name
		}
		// No limit allows more than two edits, and skeletons whose lengths differ by more are
		// further apart than that.
		if d := skLen - k.skeletonLength; d > 2 || d < -2 {
			continue
		}
		short := min(labLen, k.labelLength)
		if short < 4 {
			continue
		}
		limit := 1
		if short >= 12 {
			limit = 2
		}
		// Compare whole domains, so a swapped suffix (example.co for example.com) counts too.
		if editDistance(sk, k.skeleton) <= limit {
			return k.name
		}
	}
	return ""
}
