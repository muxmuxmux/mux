package tracking

import (
	"net/url"
	"regexp"
	"strings"
)

// Tracking links: many shops link the carrier's own tracking page with the number in the URL. A
// number read from a carrier link is as good as one in the text (tracking.md "Known senders
// without markup").

var hrefRe = regexp.MustCompile(`(?i)href\s*=\s*["']([^"']{10,600})["']`)

// carrierParams are the query parameters that carry the number, per carrier.
var carrierParams = map[string][]string{
	"ups":        {"tracknum", "trackNums", "InquiryNumber1", "track_number"},
	"fedex":      {"trknbr", "tracknumbers", "tracknumber"},
	"usps":       {"tLabels", "qtc_tLabels1", "tlabels"},
	"canadapost": {"searchFor", "trackingNumber", "trackingId"},
	"purolator":  {"pin", "search"},
	"dhl":        {"tracking-id", "AWB", "trackingNumber", "piececode"},
}

var detailsPathRe = regexp.MustCompile(`(?i)/(?:details|track|tracking)/([0-9A-Z]{10,30})\b`)

// linkParcels reads tracking numbers from links to carriers' tracking pages in an HTML body.
func linkParcels(html string) []Parcel {
	var out []Parcel
	seen := map[string]bool{}
	for _, m := range hrefRe.FindAllStringSubmatch(html, 200) {
		raw := strings.ReplaceAll(m[1], "&amp;", "&")
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			continue
		}
		c := carrierOfDomain(u.Hostname())
		if c == nil {
			continue
		}
		var cands []string
		q := u.Query()
		for _, p := range carrierParams[c.ID] {
			for k, vs := range q {
				if strings.EqualFold(k, p) {
					for _, v := range vs {
						cands = append(cands, strings.Split(v, ",")...)
					}
				}
			}
		}
		for _, s := range []string{u.Path, u.Fragment} {
			if mm := detailsPathRe.FindStringSubmatch(s); mm != nil {
				cands = append(cands, mm[1])
			}
		}
		for _, n := range cands {
			n = normNumber(n)
			if len(n) < 10 || len(n) > 30 || !hasDigit(n) || seen[n] || allSame(n) {
				continue
			}
			seen[n] = true
			out = append(out, Parcel{Carrier: c.ID, Number: n})
		}
	}
	return out
}
