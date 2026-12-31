package tracking

import (
	"regexp"
	"strings"
	"time"
)

// Rides: taxis and ride-hailing (tracking.md "Rides").

// KindRide is a taxi or ride-hailing trip.
const KindRide = "ride"

// Ride statuses.
const (
	RideScheduled = "scheduled"
	RideArriving  = "arriving"
)

// RideService is a taxi or ride-hailing service `most` recognises.
type RideService struct {
	Name    string
	Domains []string
}

// RideServices are the services read by rule.
var RideServices = []RideService{
	{"Uber", []string{"uber.com"}},
	{"Lyft", []string{"lyft.com", "lyftmail.com"}},
	{"Bolt", []string{"bolt.eu"}},
	{"FREENOW", []string{"free-now.com", "freenow.com"}},
	{"Beck Taxi", []string{"becktaxi.com"}},
	{"Curb", []string{"gocurb.com", "curb.com"}},
}

func rideOfDomain(domain string) *RideService {
	for i := range RideServices {
		for _, d := range RideServices[i].Domains {
			if domainIs(domain, d) {
				return &RideServices[i]
			}
		}
	}
	return nil
}

func rideByName(name string) *RideService {
	n := strings.ToLower(strings.TrimSpace(name))
	for i := range RideServices {
		s := strings.ToLower(RideServices[i].Name)
		if n == s || strings.HasPrefix(n, s+" ") || strings.HasPrefix(n, s+":") {
			return &RideServices[i]
		}
	}
	return nil
}

var (
	fareRe         = regexp.MustCompile(`(?i)\b(?:total|fare|amount charged|you paid|trip fare)\b[^\n0-9$€£]{0,24}?((?:CA|US|A|C|NZ)?\$|€|£|CHF|EUR|USD|CAD|GBP)\s?(\d{1,4}[.,]\d{2})`)
	driverRe       = regexp.MustCompile(`(?:You rode with|[Yy]our driver(?:,| was| is)?|Driver:|[Dd]river)\s+([A-Z][a-z]{1,20})\b`)
	carRe          = regexp.MustCompile(`(?i)\b(?:vehicle|car)\s*:\s*([^\n]{3,40})|\bin an? ((?:white|black|silver|grey|gray|blue|red|green)\s+[A-Z][A-Za-z]+(?:\s+[A-Z0-9][A-Za-z0-9]+)?)`)
	rideIDRe       = regexp.MustCompile(`(?i)\b(?:trip|ride)\s*(?:id|#|number)\s*[:#]?\s*([A-Za-z0-9-]{6,40})\b`)
	rideEndpointRe = regexp.MustCompile(`(?i)^(pick[- ]?up(?: location)?|from|drop[- ]?off(?: location)?|to|destination)(?:[\t ]*:[\t ]*(.*))?$`)
	rideStopRe     = regexp.MustCompile(`(?i)^((?:[01]?\d|2[0-3]):[0-5]\d(?:[\t ]*[AP]\.?M\.?)?)(?:[\t ]+[·•–—-][\t ]+(.+))?$`)
	rideNonPlaceRe = regexp.MustCompile(`(?i)^(?:total|subtotal|fare|trip (?:fare|id)|driver|vehicle|you rode with|thanks for riding|view receipt|receipt)\b`)
	scheduledRe    = regexp.MustCompile(`(?i)\b(?:scheduled|reserved|reservation)\b`)
	arrivingRe2    = regexp.MustCompile(`(?i)\b(?:is arriving|arriving now|arriving in|is here|has arrived|on (?:the|their) way to (?:you|pick))\b`)
	completedRe    = regexp.MustCompile(`(?i)\b(?:thanks for riding|thanks for travell?ing|your (?:\w+ )*trip with|receipt|you rode with|trip (?:summary|completed))\b`)
	foodRe         = regexp.MustCompile(`(?i)\b(?:uber ?eats|eats order|your order|restaurant order|grocery order|courier delivery|delivered to your door)\b`)
	receiptLinkRe  = regexp.MustCompile(`(?i)href\s*=\s*["'](https://[^"']*(?:receipt|trips|rides|invoice)[^"']*)["']`)
)

// rideRules finds a ride in a service's email or text.
func rideRules(in *Input) []Finding {
	domain := strings.ToLower(in.Domain)
	if domain == "" {
		if _, d, ok := strings.Cut(strings.ToLower(in.From), "@"); ok {
			domain = d
		}
	}
	svc := rideOfDomain(domain)
	if svc == nil && !isEmail(in) {
		svc = rideByName(in.FromName)
		if svc == nil {
			svc = rideByName(in.Text)
		}
	}
	if svc == nil {
		return nil
	}
	text := in.Subject + "\n" + in.Text
	// Food orders and parcels from the same companies are no rides.
	if foodRe.MatchString(text) {
		return nil
	}
	f := Finding{Method: MethodRules}
	f.Kind = KindRide
	f.Company = svc.Name
	switch {
	case arrivingRe2.MatchString(text):
		f.Status = RideArriving
	case completedRe.MatchString(text):
		f.Status = StatusCompleted
	case scheduledRe.MatchString(text):
		f.Status = RideScheduled
	default:
		return nil // a promotion or an account notice
	}
	if m := rideIDRe.FindStringSubmatch(text); m != nil && hasDigit(m[1]) {
		f.Confirmation = m[1]
	}
	if m := fareRe.FindStringSubmatch(text); m != nil {
		cur := m[1]
		if cur == "C$" {
			cur = "CA$"
		}
		f.Fare = cur + strings.ReplaceAll(m[2], ",", ".")
	}
	if m := driverRe.FindStringSubmatch(text); m != nil && !strings.EqualFold(m[1], "is") {
		f.Driver = m[1]
	}
	if m := carRe.FindStringSubmatch(text); m != nil {
		f.Name = strings.TrimSpace(firstNonEmpty(m[1], m[2]))
	}
	if m := receiptLinkRe.FindStringSubmatch(in.HTML); m != nil {
		f.ManageURL = safeLink(in, strings.ReplaceAll(m[1], "&amp;", "&"), "")
	}
	loc := in.Zone
	if loc == nil {
		loc = time.Local
	}
	day := in.TS.In(loc)
	if ds := findDates(text, in.TS); len(ds) > 0 {
		d := ds[0].date
		day = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc)
	}
	at := func(clock string) Times {
		cs := findClocks(clock)
		if len(cs) == 0 {
			return Times{}
		}
		t := time.Date(day.Year(), day.Month(), day.Day(), cs[0].h, cs[0].m, 0, 0, time.UTC)
		return atLocal(t, nil, loc)
	}
	pickup, dropoff, stops := rideEndpoints(in.Text)
	f.From.Name, f.To.Name = pickup.address, dropoff.address
	if len(stops) == 2 && pickup.agreesWith(stops[0].address) && dropoff.agreesWith(stops[1].address) {
		f.Start, f.End = at(stops[0].clock), at(stops[1].clock)
		f.From.Name = firstNonEmpty(f.From.Name, stops[0].address)
		f.To.Name = firstNonEmpty(f.To.Name, stops[1].address)
	}
	if f.Start.Local == "" {
		// "scheduled for Sat 12 Dec at 6:00 PM", "pick-up at 18:00", or the text's own time.
		if cs := findClocks(text); len(cs) > 0 && f.Status != RideArriving {
			f.Start = at(text[cs[0].pos:cs[0].end])
		} else {
			f.Start = atLocal(in.TS.In(loc), nil, loc)
		}
	}
	for _, p := range []*Place{&f.From, &f.To} {
		if m := parenCodeRe.FindStringSubmatch(p.Name); m != nil && knownAirport(m[1]) {
			p.Code = m[1]
		}
	}
	f.Line = StatusLabel(KindRide, f.Status)
	return []Finding{f}
}

type labeledRideStop struct {
	address   string
	ambiguous bool
}

func (p *labeledRideStop) add(address string) {
	if address == "" || p.ambiguous {
		return
	}
	if p.address != "" && !strings.EqualFold(p.address, address) {
		p.address = ""
		p.ambiguous = true
		return
	}
	p.address = address
}

func (p labeledRideStop) agreesWith(address string) bool {
	return !p.ambiguous && (p.address == "" || strings.EqualFold(p.address, address))
}

type timedRideStop struct {
	clock, address string
}

func rideEndpoints(body string) (pickup, dropoff labeledRideStop, stops []timedRideStop) {
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if m := rideEndpointRe.FindStringSubmatch(line); m != nil {
			place := rideStopAddress(lines, i, m[2])
			label := strings.ToLower(m[1])
			if label == "from" || strings.HasPrefix(label, "pick") {
				pickup.add(place)
			} else {
				dropoff.add(place)
			}
		}
		if m := rideStopRe.FindStringSubmatch(line); m != nil && len(stops) < 3 {
			if place := rideStopAddress(lines, i, m[2]); place != "" {
				stops = append(stops, timedRideStop{clock: m[1], address: place})
			}
		}
	}
	return
}

func rideStopAddress(lines []string, at int, inline string) string {
	address := strings.TrimSpace(inline)
	for i := at + 1; address == "" && i < len(lines) && i <= at+2; i++ {
		address = strings.TrimSpace(lines[i])
	}
	if len(address) < 3 || len(address) > 160 || rideEndpointRe.MatchString(address) ||
		rideStopRe.MatchString(address) || rideNonPlaceRe.MatchString(address) {
		return ""
	}
	return address
}

// rideKeys are a ride's match keys: its trip ID, or the service and the half hours around its
// pick-up (tracking.md "Rides").
func rideKeys(d *Details, add func(t, v string)) {
	if d.Confirmation != "" {
		add("res", KindRide+":"+normNumber(d.Confirmation))
	}
	if d.Start.TS == 0 {
		return
	}
	svc := foldKey(d.Company)
	half := int64(30 * time.Minute / time.Millisecond)
	b := d.Start.TS / half * half
	other := b + half
	if d.Start.TS-b < half/2 {
		other = b - half
	}
	for _, slot := range []int64{b, other} {
		add("ride", svc+":"+time.UnixMilli(slot).UTC().Format("2006-01-02T15:04"))
	}
}
