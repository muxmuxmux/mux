// Package tracking finds deliveries, flights and other bookings in emails and texts (tracking.md
// "Detection") and folds what they say into a status card. It is pure: no I/O and no logging.
// Callers must never log a finding's numbers, codes, names or the text it came from (safety.md).
package tracking

import (
	"sort"
	"strings"
	"time"
)

// Kinds of tracked things.
const (
	KindDelivery   = "delivery"
	KindFlight     = "flight"
	KindLodging    = "lodging"
	KindCar        = "car"
	KindTrain      = "train"
	KindBus        = "bus"
	KindEvent      = "event"
	KindRestaurant = "restaurant"
)

// The types tracked things are filtered and searched by (views.md "Search and filters", "Channel
// rail"): each kind belongs to one, and trips are their own.
const (
	TypeDeliveries = "deliveries"
	TypeFlights    = "flights"
	TypeStays      = "stays"
	TypeCars       = "cars"
	TypeBookings   = "bookings"
	TypeTrips      = "trips"
)

// Types are the tracking types, in their order.
var Types = []string{TypeDeliveries, TypeFlights, TypeStays, TypeCars, TypeBookings, TypeTrips}

// TypeOf is the type a tracking kind belongs to.
func TypeOf(kind string) string {
	switch kind {
	case KindDelivery:
		return TypeDeliveries
	case KindFlight:
		return TypeFlights
	case KindLodging:
		return TypeStays
	case KindCar:
		return TypeCars
	}
	return TypeBookings // trains, buses, events, restaurants
}

// Delivery stages, in order (tracking.md "Status card"), and the off-bar states.
const (
	StageOrdered        = "ordered"
	StageShipped        = "shipped"
	StageInTransit      = "in_transit"
	StageOutForDelivery = "out_for_delivery"
	StageDelivered      = "delivered"
	StageException      = "exception"
	StagePickup         = "pickup"
	StatusCancelled     = "cancelled"
)

// Flight and booking statuses.
const (
	FlightScheduled = "scheduled"
	FlightOnTime    = "on_time"
	FlightDelayed   = "delayed"
	FlightBoarding  = "boarding"
	FlightDeparted  = "departed"
	FlightLanded    = "landed"
	StatusConfirmed = "confirmed"
	// StatusCompleted is a stay, rental, event or booking that is over.
	StatusCompleted = "completed"
)

// Methods a finding came from.
const (
	MethodMarkup = "markup"
	MethodRules  = "rules"
)

// Stages are the delivery stages on the stage bar, in order.
var Stages = []string{StageOrdered, StageShipped, StageInTransit, StageOutForDelivery, StageDelivered}

// StageLabels are the stage bar's labels.
var StageLabels = []string{"Ordered", "Shipped", "In transit", "Out for delivery", "Delivered"}

// StageRank is a delivery status's place on the stage bar; -1 when it is not on it.
func StageRank(s string) int {
	switch s {
	case StagePickup:
		return 3
	}
	for i, v := range Stages {
		if v == s {
			return i
		}
	}
	return -1
}

// Input is one email or text.
type Input struct {
	// Network is the item's network: "gmail", "outlook" or "gmessages".
	Network string
	// TS is the message's own time.
	TS time.Time
	// From is the sender's address (email) or handle (text: a phone number, short code or name).
	From     string
	FromName string
	Subject  string
	// Text is the plain text (an email's text part or stripped HTML; a text's body).
	Text string
	// HTML is an email's HTML body, for markup.
	HTML string
	// Domain is the authenticated From domain of an email ("" when not authenticated), so links
	// from the email are used only on that domain (tracking.md "The authentication gate").
	Domain string
	// Zone is the phone's time zone, for dates the message gives without one.
	Zone *time.Location
}

// Place is an airport, station or address.
type Place struct {
	Code     string `json:"code,omitempty"`
	Name     string `json:"name,omitempty"`
	Terminal string `json:"terminal,omitempty"`
	Gate     string `json:"gate,omitempty"`
}

func (p Place) empty() bool { return p == Place{} }

// Parcel is one tracking number with its carrier.
type Parcel struct {
	Carrier string `json:"carrier,omitempty"` // carrier ID, such as "ups"
	Number  string `json:"number"`
}

// Times are one end of a trip: the scheduled time as the source gave it, local to the place
// ("2026-12-12T18:30"), its instant when the zone is known, and live estimates or actuals.
type Times struct {
	Local     string `json:"local,omitempty"`
	TS        int64  `json:"ts,omitempty"`
	EstLocal  string `json:"est_local,omitempty"`
	EstTS     int64  `json:"est_ts,omitempty"`
	ActLocal  string `json:"act_local,omitempty"`
	ActTS     int64  `json:"act_ts,omitempty"`
	ZoneKnown bool   `json:"zone_known,omitempty"`
}

// Details is what is known about one tracked thing. A finding carries what one message said; the
// card is the fold of the findings (Fold).
type Details struct {
	Kind   string `json:"kind"`
	Status string `json:"status,omitempty"`
	// StatusTS is when the status was reached, when the source says so.
	StatusTS int64 `json:"status_ts,omitempty"`

	// Deliveries.
	Store       string   `json:"store,omitempty"`
	StoreKey    string   `json:"store_key,omitempty"`
	Item        string   `json:"item,omitempty"`
	MoreItems   int      `json:"more_items,omitempty"`
	Order       string   `json:"order,omitempty"`
	Parcels     []Parcel `json:"parcels,omitempty"`
	ExpectedTS  int64    `json:"expected_ts,omitempty"`
	ExpectedEnd int64    `json:"expected_end,omitempty"`
	DeliveredTS int64    `json:"delivered_ts,omitempty"`

	// Flights, trains and buses.
	Airline     string `json:"airline,omitempty"` // IATA code
	AirlineName string `json:"airline_name,omitempty"`
	Number      string `json:"number,omitempty"` // flight, train or bus number without the airline code
	Date        string `json:"date,omitempty"`   // local departure date, 2006-01-02
	From        Place  `json:"from,omitempty"`
	To          Place  `json:"to,omitempty"`
	Depart      Times  `json:"depart,omitempty"`
	Arrive      Times  `json:"arrive,omitempty"`
	DelayMin    int    `json:"delay_min,omitempty"`
	PNR         string `json:"pnr,omitempty"`

	Passengers    []string `json:"passengers,omitempty"`
	Seats         []string `json:"seats,omitempty"`
	Baggage       string   `json:"baggage,omitempty"`
	BoardingGroup string   `json:"boarding_group,omitempty"`
	CheckinURL    string   `json:"checkin_url,omitempty"`
	ManageURL     string   `json:"manage_url,omitempty"`
	TicketToken   string   `json:"ticket_token,omitempty"`

	// Hotels, cars, events and restaurants.
	Name         string `json:"name,omitempty"`
	Company      string `json:"company,omitempty"`
	Address      string `json:"address,omitempty"`
	Confirmation string `json:"confirmation,omitempty"`
	Start        Times  `json:"start,omitempty"`
	End          Times  `json:"end,omitempty"`
	PartySize    int    `json:"party_size,omitempty"`
}

// Key is one match key (tracking.md "Merging").
type Key struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// String is the key as stored: "tn:1Z…".
func (k Key) String() string { return k.Type + ":" + k.Value }

// Strong reports whether the key may create and merge chats; a booking code only links.
func (k Key) Strong() bool { return k.Type != "pnr" && k.Type != "fnum" }

// Finding is one thing one message says about one tracked thing.
type Finding struct {
	Details
	Method string `json:"method"`
	// Line is the one-line change it brings, for the chat's item ("Shipped").
	Line string `json:"line,omitempty"`
}

// Keys are the finding's match keys, strong ones first.
func (f *Finding) Keys() []Key { return KeysOf(&f.Details) }

// KeysOf computes the match keys of details.
func KeysOf(d *Details) []Key {
	var out []Key
	add := func(t, v string) {
		if v == "" {
			return
		}
		k := Key{t, v}
		for _, o := range out {
			if o == k {
				return
			}
		}
		out = append(out, k)
	}
	switch d.Kind {
	case KindDelivery:
		for _, p := range d.Parcels {
			add("tn", normNumber(p.Number))
		}
		if d.Order != "" {
			store := d.StoreKey
			if store == "" {
				store = foldKey(d.Store)
			}
			if store != "" {
				add("order", store+":"+normNumber(d.Order))
			}
		}
	case KindFlight:
		if d.Airline != "" && d.Number != "" && d.Date != "" {
			add("flight", d.Airline+d.Number+":"+d.Date)
		} else if d.Airline != "" && d.Number != "" {
			// A check-in or change notice without its date links to that flight around its time.
			add("fnum", d.Airline+d.Number)
		}
		add("pnr", strings.ToUpper(d.PNR))
	default:
		if d.Confirmation != "" {
			add("res", d.Kind+":"+normNumber(d.Confirmation))
		} else if d.Name != "" && d.Start.Local != "" {
			add("res", d.Kind+":"+foldKey(d.Name)+":"+datePart(d.Start.Local))
		}
		if d.Kind == KindTrain || d.Kind == KindBus {
			if d.Number != "" && d.Date != "" {
				add("res", d.Kind+":"+foldKey(d.Company)+d.Number+":"+d.Date)
			}
		}
		add("pnr", strings.ToUpper(d.PNR))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Strong() && !out[j].Strong() })
	return out
}

func normNumber(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// foldKey is a name as a key part: lowercase letters and digits only.
func foldKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func datePart(local string) string {
	if len(local) >= 10 {
		return local[:10]
	}
	return local
}
