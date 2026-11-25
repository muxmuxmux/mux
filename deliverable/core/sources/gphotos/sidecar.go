// Package gphotos reads Google Photos Takeout exports for their metadata only (google-photos.md):
// the JSON sidecars beside each photo give its taken time, its place and the names the user gave
// the people in it. Archives are read as streams; media bytes are skipped and never kept.
package gphotos

import (
	"encoding/json"
	"path"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// Network is the identity network of the names tagged in Google Photos.
const (
	Network   = "gphotos"
	AccountID = "gphotos:takeout"
	Relation  = "photo"
)

// maxSidecar is the largest JSON entry read; a real sidecar is a few hundred bytes.
const maxSidecar = 1 << 20

// Sidecar is one photo's metadata as the export gives it.
type Sidecar struct {
	// Path is the sidecar's path in the archive, such as "Takeout/Google Photos/Trip/x.jpg.json".
	Path  string
	Title string
	// Taken is photoTakenTime in Unix seconds.
	Taken  int64
	HasGeo bool
	Lat    float64
	Lon    float64
	// People are the tagged names as written, without duplicates.
	People []string
}

type geoPoint struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

func (g *geoPoint) ok() bool { return g != nil && !(g.Latitude == 0 && g.Longitude == 0) }

// ParseSidecar reads one sidecar. ok is false for JSON that is not a photo sidecar (album
// metadata.json, print-subscriptions.json and the like): it needs a title and a photoTakenTime.
func ParseSidecar(p string, data []byte) (Sidecar, bool) {
	var doc struct {
		Title          string `json:"title"`
		PhotoTakenTime *struct {
			Timestamp json.RawMessage `json:"timestamp"`
		} `json:"photoTakenTime"`
		GeoData     *geoPoint `json:"geoData"`
		GeoDataExif *geoPoint `json:"geoDataExif"`
		People      []struct {
			Name string `json:"name"`
		} `json:"people"`
	}
	if json.Unmarshal(data, &doc) != nil || strings.TrimSpace(doc.Title) == "" || doc.PhotoTakenTime == nil {
		return Sidecar{}, false
	}
	raw := strings.Trim(string(doc.PhotoTakenTime.Timestamp), `"`)
	ts, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || ts <= 0 {
		return Sidecar{}, false
	}
	s := Sidecar{Path: p, Title: strings.TrimSpace(doc.Title), Taken: ts}
	for _, g := range []*geoPoint{doc.GeoData, doc.GeoDataExif} {
		if g.ok() {
			s.HasGeo, s.Lat, s.Lon = true, g.Latitude, g.Longitude
			break
		}
	}
	seen := map[string]bool{}
	for _, pp := range doc.People {
		name := strings.Join(strings.Fields(pp.Name), " ")
		k := NameKey(name)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		s.People = append(s.People, name)
	}
	return s, true
}

// NameKey is a tagged name's identity native ID: NFC, lower case, accents kept, spaces folded.
func NameKey(name string) string {
	return strings.Join(strings.Fields(strings.ToLower(norm.NFC.String(name))), " ")
}

// PhotoKey is the photo's identity in the index: the folded title and the taken time in seconds.
func PhotoKey(title string, taken int64) string {
	return strings.ToLower(norm.NFC.String(strings.TrimSpace(title))) + "|" + strconv.FormatInt(taken, 10)
}

// IsJSON reports whether an archive entry may be a sidecar.
func IsJSON(p string) bool { return strings.HasSuffix(strings.ToLower(p), ".json") }

var counterRe = regexp.MustCompile(`\((\d+)\)$`)

const supplemental = ".supplemental-metadata"

// MediaNameOf is the media file name a sidecar name belongs to (google-photos.md "Sidecar names"):
// the name without ".json", a "(n)" counter and any leading part of ".supplemental-metadata", with
// the counter put back before the media name's extension. cut is true when the name carries no
// sidecar suffix at all and may be a media name cut short.
func MediaNameOf(sidecar string) (media string, cut bool) {
	n := sidecar
	if strings.HasSuffix(strings.ToLower(n), ".json") {
		n = n[:len(n)-len(".json")]
	}
	counter := ""
	if m := counterRe.FindStringSubmatch(n); m != nil {
		counter = m[1]
		n = n[:len(n)-len(m[0])]
	}
	stripped := false
	if i := strings.LastIndex(n, "."); i >= 0 {
		if suf := strings.ToLower(n[i:]); strings.HasPrefix(supplemental, suf) && len(suf) >= 2 {
			n, stripped = n[:i], true
		}
	}
	if strings.HasSuffix(n, ".") {
		n, stripped = strings.TrimSuffix(n, "."), true
	}
	if counter != "" {
		ext := path.Ext(n)
		n = n[:len(n)-len(ext)] + "(" + counter + ")" + ext
	}
	// "IMG_1234.jpg.json" names its media in full; a name without an extension of its own was cut.
	return n, !stripped && path.Ext(n) == ""
}

// mediaPath is the folded path key of a media entry, for pairing with sidecars.
func mediaPath(p string) string { return strings.ToLower(norm.NFC.String(p)) }
