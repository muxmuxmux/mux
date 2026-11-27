// Package geo is Graph's on-device gazetteer (graph.md "The gazetteer"): GeoNames cities15000
// (CC-BY 4.0, see deliverable/NOTICE), compacted by deliverable/scripts/build-gazetteer.py into
// cities.tsv.gz. Matching never leaves the device.
package geo

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

//go:embed cities.tsv.gz
var citiesGz []byte

//go:embed countries.tsv
var countriesTSV string

// Place is one gazetteer place.
type Place struct {
	ID         int     `json:"-"`
	Name       string  `json:"name"`
	Lat        float64 `json:"lat"`
	Lon        float64 `json:"lon"`
	Country    string  `json:"country"` // ISO 3166-1 alpha-2
	Region     string  `json:"region,omitempty"`
	Population int     `json:"population"`
}

var (
	once      sync.Once
	places    []Place
	byName    map[string][]int // folded name or alternate name → place indexes
	countries map[string]string
	names     map[string]string // country code → English name
)

var foldPunctuation = strings.NewReplacer("-", " ", ".", " ", "'", "")

// Fold lowercases, drops diacritics and folds spaces, so "  São  Paulo" and "sao paulo" are one.
func Fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return strings.Join(strings.Fields(foldPunctuation.Replace(b.String())), " ")
}

func load() {
	byName = map[string][]int{}
	countries = map[string]string{}
	names = map[string]string{}
	for _, line := range strings.Split(countriesTSV, "\n") {
		p := strings.Split(line, "\t")
		if len(p) < 3 {
			continue
		}
		countries[Fold(p[0])] = p[0]
		countries[Fold(p[1])] = p[0]
		countries[Fold(p[2])] = p[0]
		names[p[0]] = p[2]
	}
	for alias, code := range map[string]string{"usa": "US", "united states of america": "US", "uk": "GB", "england": "GB",
		"scotland": "GB", "wales": "GB", "great britain": "GB", "slovensko": "SK", "cesko": "CZ", "czechia": "CZ",
		"deutschland": "DE", "osterreich": "AT", "espana": "ES", "italia": "IT", "polska": "PL", "magyarorszag": "HU",
		"nederland": "NL", "schweiz": "CH", "suisse": "CH", "brasil": "BR", "mexico": "MX", "turkiye": "TR",
		"mongolia": "MN", "south korea": "KR", "korea": "KR", "russia": "RU", "uae": "AE"} {
		countries[alias] = code
	}
	zr, err := gzip.NewReader(bytes.NewReader(citiesGz))
	if err != nil {
		return
	}
	sc := bufio.NewScanner(zr)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		p := strings.Split(sc.Text(), "\t")
		if len(p) < 7 {
			continue
		}
		lat, _ := strconv.ParseFloat(p[1], 64)
		lon, _ := strconv.ParseFloat(p[2], 64)
		pop, _ := strconv.Atoi(p[5])
		i := len(places)
		places = append(places, Place{ID: i, Name: p[0], Lat: lat, Lon: lon, Country: p[3], Region: p[4], Population: pop})
		seen := map[string]bool{}
		for _, n := range append([]string{p[0]}, strings.Split(p[6], "|")...) {
			k := Fold(n)
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			byName[k] = append(byName[k], i)
		}
	}
}

func ensure() { once.Do(load) }

// CountryCode is the ISO code of a country name or code, "" when unknown.
func CountryCode(s string) string {
	ensure()
	return countries[Fold(s)]
}

// CountryName is the English name of a country code.
func CountryName(code string) string {
	ensure()
	return names[strings.ToUpper(code)]
}

// City matches a city name, optionally in a country (a name or code); the most populous match wins.
func City(city, country string) (Place, bool) {
	ensure()
	cands := byName[Fold(city)]
	if len(cands) == 0 {
		return Place{}, false
	}
	cc := ""
	if country != "" {
		cc = CountryCode(country)
	}
	best := -1
	for _, i := range cands {
		if cc != "" && places[i].Country != cc {
			continue
		}
		if best < 0 || places[i].Population > places[best].Population {
			best = i
		}
	}
	if best < 0 {
		return Place{}, false
	}
	return places[best], true
}

// Locate matches a free-text place ("Café X, Rua Y 3, 1200-1 Lisboa, Portugal"), part by part
// from its last comma-separated part to its first. A part may carry a postal code before or after
// the city, which is dropped.
func Locate(text string) (Place, bool) {
	parts := strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == '\n' || r == ';' || r == '·' })
	country := ""
	for i := len(parts) - 1; i >= 0; i-- {
		part := strings.TrimSpace(parts[i])
		if part == "" {
			continue
		}
		if country == "" && i == len(parts)-1 && CountryCode(part) != "" && len(parts) > 1 {
			country = part
			continue
		}
		for _, cand := range candidates(part) {
			if p, ok := City(cand, country); ok {
				return p, true
			}
		}
	}
	return Place{}, false
}

// candidates are a part with digits (postal codes) dropped, and its trailing and leading words.
func candidates(part string) []string {
	var words []string
	for _, w := range strings.Fields(part) {
		if strings.IndexFunc(w, unicode.IsDigit) >= 0 {
			continue
		}
		words = append(words, w)
	}
	if len(words) == 0 {
		return nil
	}
	out := []string{strings.Join(words, " ")}
	for n := len(words) - 1; n >= 1 && n >= len(words)-3; n-- {
		out = append(out, strings.Join(words[len(words)-n:], " "), strings.Join(words[:n], " "))
	}
	return out
}

// Nearest is the nearest place to a point within maxKm.
func Nearest(lat, lon, maxKm float64) (Place, bool) {
	ensure()
	best, bestD := -1, maxKm
	for i := range places {
		if d := Distance(lat, lon, places[i].Lat, places[i].Lon); d <= bestD {
			best, bestD = i, d
		}
	}
	if best < 0 {
		return Place{}, false
	}
	return places[best], true
}

// Largest is the most populous place within km of a point.
func Largest(lat, lon, km float64) (Place, bool) {
	ensure()
	best := -1
	for i := range places {
		if Distance(lat, lon, places[i].Lat, places[i].Lon) <= km && (best < 0 || places[i].Population > places[best].Population) {
			best = i
		}
	}
	if best < 0 {
		return Place{}, false
	}
	return places[best], true
}

// Distance is the great-circle distance in km.
func Distance(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Min(1, math.Sqrt(a)))
}

// Capital is a country's most populous gazetteer place, where the map centres for the country.
func Capital(code string) (Place, bool) {
	ensure()
	best := -1
	for i := range places {
		if places[i].Country == code && (best < 0 || places[i].Population > places[best].Population) {
			best = i
		}
	}
	if best < 0 {
		return Place{}, false
	}
	return places[best], true
}
