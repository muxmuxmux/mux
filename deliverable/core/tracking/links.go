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

// anchorRe finds links with their text.
var anchorRe = regexp.MustCompile(`(?is)<a\s[^>]*?href\s*=\s*["']([^"']{8,1000})["'][^>]*>(.*?)</a>`)

var (
	trackTextRe   = regexp.MustCompile(`(?i)\btrack(?:ing)?\b|\bsuivre\b|\bsuivi\b`)
	tagRe         = regexp.MustCompile(`(?s)<[^>]*>`)
	trackParamRe  = regexp.MustCompile(`(?i)^(?:tracking[_-]?(?:number|num|no|id|code)?|tracking_?numbers?|tracknum(?:ber)?s?|track_?id|tn|trk|awb|parcel_?(?:number|id))$`)
	orderParamRe  = regexp.MustCompile(`(?i)^(?:order[_-]?(?:id|number|no|num)|orderid|ordernumber)$`)
	tokenRe       = regexp.MustCompile(`[0-9A-Za-z]{10,34}`)
	amazonOrderIn = regexp.MustCompile(`\b\d{3}-\d{7}-\d{7}\b`)
)

// LinkHints is what an email's links say about a delivery: tracking numbers in "Track package"
// buttons or tracking parameters, an order number in a link, and whether there is a track button.
type LinkHints struct {
	Parcels     []Parcel
	Order       string
	TrackButton bool
}

// linkHints reads an HTML body's links (tracking.md "Carrier links"). Numbers from carriers' own
// pages come with their carrier; a number in a shop's tracking link is taken only when it matches a
// known pattern, or when the email names its carrier.
func linkHints(html, text string) LinkHints {
	var h LinkHints
	h.Parcels = linkParcels(html)
	seen := map[string]bool{}
	for _, p := range h.Parcels {
		seen[p.Number] = true
	}
	lower := strings.ToLower(text)
	named := ""
	for _, c := range Carriers {
		for _, w := range c.Words {
			if c.ID != "amazon" && containsWord(lower, w) {
				named = c.ID
			}
		}
	}
	for _, m := range anchorRe.FindAllStringSubmatch(html, 300) {
		raw := strings.ReplaceAll(m[1], "&amp;", "&")
		label := strings.TrimSpace(tagRe.ReplaceAllString(m[2], " "))
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			continue
		}
		button := trackTextRe.MatchString(label)
		if button {
			h.TrackButton = true
		}
		var cands []string
		for k, vs := range u.Query() {
			switch {
			case trackParamRe.MatchString(k):
				for _, v := range vs {
					cands = append(cands, strings.Split(v, ",")...)
				}
			case orderParamRe.MatchString(k) && h.Order == "":
				for _, v := range vs {
					if v = strings.TrimSpace(v); len(v) >= 5 && len(v) <= 25 && hasDigit(v) {
						h.Order = v
					}
				}
			case button:
				for _, v := range vs {
					cands = append(cands, tokenRe.FindAllString(v, 3)...)
				}
			}
		}
		if h.Order == "" {
			if o := amazonOrderIn.FindString(raw); o != "" {
				h.Order = o
			}
		}
		if button {
			cands = append(cands, tokenRe.FindAllString(u.Path, 3)...)
		}
		for _, cnd := range cands {
			n := normNumber(cnd)
			if len(n) < 10 || len(n) > 34 || !hasDigit(n) || seen[n] || allSame(n) {
				continue
			}
			carrier := ""
			if ps := findParcels("tracking "+n, named); len(ps) == 1 && ps[0].Number == n {
				carrier = ps[0].Carrier
			} else if named == "" || !isDigits(n) {
				continue
			} else {
				carrier = named
			}
			seen[n] = true
			h.Parcels = append(h.Parcels, Parcel{Carrier: carrier, Number: n})
		}
	}
	if h.Order == "" {
		// A shop whose buttons go through a click-tracking redirect still writes its order page's
		// address in the plain text: "…/OrderStatusDetailsView?orderId=1180012345".
		for _, m := range textOrderParamRe.FindAllStringSubmatch(text, 5) {
			if v := m[1]; hasDigit(v) {
				h.Order = v
				break
			}
		}
	}
	return h
}

// textOrderParamRe is an order parameter in an address written out in the text.
var textOrderParamRe = regexp.MustCompile(`(?i)https?://[^\s)>"]*[?&](?:order[_-]?(?:id|number|no|num)|orderid|ordernumber)=([A-Za-z0-9-]{5,25})\b`)

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
