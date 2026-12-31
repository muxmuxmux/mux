package dedup

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// icsZone is a time zone an iCalendar object defines itself (VTIMEZONE, RFC 5545 3.6.5). Outlook
// names zones "Eastern Standard Time" and the like, which only this definition explains.
type icsZone []*icsObservance

// icsObservance is one STANDARD or DAYLIGHT part: from each onset on, clocks are at offset seconds
// east of UTC. Onsets are wall-clock times, held as if they were UTC.
type icsObservance struct {
	onsets       []time.Time // DTSTART and any RDATEs
	from, offset int
	yearly       bool // DTSTART repeats every year on the day the fields below pick
	month        time.Month
	weekday      time.Weekday
	anyWeekday   bool
	nth          int   // which of the matching days, from the month's end when negative; 0 for the first
	days         []int // days of the month, or nil for all
	until        time.Time
	invalid      bool
}

// maxZoneParts bounds the work a hostile definition can cause; a real one has at most hundreds.
const maxZoneParts = 1000

// icsZones reads the time zones an iCalendar object defines, by TZID. A zone with a part mux cannot
// read is left out.
func icsZones(lines []string) map[string]icsZone {
	var out map[string]icsZone
	var zone icsZone
	var part *icsObservance
	inZone, id, parts := false, "", 0
	for _, line := range lines {
		prop, params, value, ok := cutProperty(line)
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch {
		case prop == "BEGIN" && strings.EqualFold(value, "VTIMEZONE"):
			inZone, id, zone, part, parts = true, "", nil, nil, 0
		case !inZone:
		case prop == "END" && strings.EqualFold(value, "VTIMEZONE"):
			inZone = false
			if id == "" || len(zone) == 0 || parts > maxZoneParts ||
				slices.ContainsFunc(zone, func(o *icsObservance) bool { return o.invalid || len(o.onsets) == 0 }) {
				continue
			}
			if out == nil {
				out = map[string]icsZone{}
			}
			out[id] = zone
		case prop == "BEGIN":
			part = &icsObservance{}
			zone, parts = append(zone, part), parts+1
		case prop == "END":
			part = nil
		case part == nil:
			if prop == "TZID" {
				id = value
			}
		case prop == "DTSTART" || prop == "RDATE":
			for v := range strings.SplitSeq(value, ",") {
				t, err := time.Parse("20060102T150405", v)
				if err != nil || strings.Contains(strings.ToUpper(params), "PERIOD") {
					part.invalid = true
					break
				}
				part.onsets, parts = append(part.onsets, t), parts+1
			}
		case prop == "TZOFFSETFROM":
			part.from = part.parseOffset(value)
		case prop == "TZOFFSETTO":
			part.offset = part.parseOffset(value)
		case prop == "RRULE":
			part.parseRule(value)
		}
	}
	return out
}

// parseOffset reads +HHMM or +HHMMSS as seconds.
func (o *icsObservance) parseOffset(v string) int {
	if (len(v) != 5 && len(v) != 7) || (v[0] != '+' && v[0] != '-') {
		o.invalid = true
		return 0
	}
	n, err := strconv.ParseUint(v[1:], 10, 32)
	if err != nil {
		o.invalid = true
		return 0
	}
	if len(v) == 5 {
		n *= 100
	}
	seconds := int(n/10000*3600 + n/100%100*60 + n%100)
	if v[0] == '-' {
		return -seconds
	}
	return seconds
}

var icsWeekdays = map[string]time.Weekday{"SU": time.Sunday, "MO": time.Monday, "TU": time.Tuesday,
	"WE": time.Wednesday, "TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday}

// parseRule reads the yearly rules zone definitions use, such as the second Sunday of March. Any
// other rule makes the part invalid.
func (o *icsObservance) parseRule(rule string) {
	weekday := false
	for part := range strings.SplitSeq(strings.ToUpper(rule), ";") {
		k, v, _ := strings.Cut(part, "=")
		var err error
		switch k {
		case "", "WKST":
		case "FREQ":
			o.yearly = v == "YEARLY"
		case "INTERVAL":
			o.invalid = o.invalid || v != "1"
		case "BYMONTH":
			var m int
			m, err = strconv.Atoi(v)
			o.month = time.Month(m)
		case "BYDAY":
			day, known := icsWeekdays[v[max(len(v)-2, 0):]]
			if !known {
				o.invalid = true
				return
			}
			o.weekday, weekday = day, true
			if n := v[:len(v)-2]; n != "" {
				o.nth, err = strconv.Atoi(n)
			}
		case "BYMONTHDAY":
			for d := range strings.SplitSeq(v, ",") {
				n, dayErr := strconv.Atoi(d)
				if dayErr != nil || n < 1 || n > 31 {
					o.invalid = true
					return
				}
				o.days = append(o.days, n)
			}
		case "UNTIL":
			for _, layout := range []string{"20060102T150405Z", "20060102T150405", "20060102"} {
				if o.until, err = time.Parse(layout, v); err == nil {
					break
				}
			}
		default:
			o.invalid = true
		}
		o.invalid = o.invalid || err != nil
	}
	// The day is one weekday of the month, one date, or the weekday among some dates.
	one := weekday && (o.nth != 0) != (len(o.days) > 0) || !weekday && len(o.days) == 1
	o.anyWeekday = !weekday
	if !o.yearly || o.month < time.January || o.month > time.December || !one {
		o.invalid = true
	}
}

// yearOnset is the rule's onset in a year, at DTSTART's time of day.
func (o *icsObservance) yearOnset(year int) (time.Time, bool) {
	hour, minute, second := o.onsets[0].Clock()
	var match []time.Time
	for d := 1; d <= 31; d++ {
		t := time.Date(year, o.month, d, hour, minute, second, 0, time.UTC)
		if t.Month() != o.month {
			break
		}
		if len(o.days) > 0 && !slices.Contains(o.days, d) || !o.anyWeekday && t.Weekday() != o.weekday {
			continue
		}
		match = append(match, t)
	}
	i := max(o.nth-1, 0)
	if o.nth < 0 {
		i = len(match) + o.nth
	}
	if i < 0 || i >= len(match) {
		return time.Time{}, false
	}
	return match[i], true
}

// lastOnset is the part's latest onset at or before a wall-clock time.
func (o *icsObservance) lastOnset(wall time.Time) (last time.Time, ok bool) {
	consider := func(t time.Time) {
		if !t.After(wall) && (!ok || t.After(last)) {
			last, ok = t, true
		}
	}
	for _, t := range o.onsets {
		consider(t)
	}
	if !o.yearly {
		return last, ok
	}
	year := wall.Year()
	if !o.until.IsZero() {
		year = min(year, o.until.Year())
	}
	for _, y := range [2]int{year, year - 1} {
		t, exists := o.yearOnset(y)
		if !exists || t.Before(o.onsets[0]) ||
			(!o.until.IsZero() && t.Add(-time.Duration(o.from)*time.Second).After(o.until)) {
			continue
		}
		consider(t)
	}
	return last, ok
}

// at is the zone's offset at a wall-clock time held as if it were UTC.
func (z icsZone) at(wall time.Time) *time.Location {
	var last, first time.Time
	offset, found := z[0].from, false
	for _, o := range z {
		if t, ok := o.lastOnset(wall); ok && (!found || t.After(last)) {
			last, offset, found = t, o.offset, true
		}
	}
	for _, o := range z {
		// Before every onset, the zone is where its first change starts from.
		if t := o.onsets[0]; !found && (first.IsZero() || t.Before(first)) {
			first, offset = t, o.from
		}
	}
	return time.FixedZone("", offset)
}
