package tracking

import (
	"regexp"
	"strings"
	"time"
)

const MethodReviewed = "analyzer_review"

type MissingFact struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

var reviewedGate = regexp.MustCompile(`(?i)^(?:departure gate|boarding position)\s*:\s*([A-Z]?\d{1,3}[A-Z]?)\s*$`)
var reviewedDay = regexp.MustCompile(`(?i)^(?:expected at your address|expected arrival date|delivery arrival date)\s*:\s*(\d{4}-\d{2}-\d{2})\s*$`)

// MissingReviewedFact reads direct statements from an already authenticated,
// exact Tracking source. It never infers a replacement for a confirmed field.
func MissingReviewedFact(d Details, text string, source time.Time) *MissingFact {
	var pattern *regexp.Regexp
	var field string
	switch {
	case d.Kind == KindFlight && d.From.Gate == "" && !reviewTerminal(d):
		pattern, field = reviewedGate, "departure_gate"
	case d.Kind == KindDelivery && d.ExpectedTS == 0 && d.ExpectedDate == "" && !reviewTerminal(d):
		pattern, field = reviewedDay, "expected_delivery_date"
	default:
		return nil
	}
	if len(text) > 8*1024 {
		return nil
	}
	var found string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "```") || strings.HasPrefix(lower, "<blockquote") ||
			strings.Contains(lower, "forwarded message") || strings.Contains(lower, "original message") ||
			strings.HasPrefix(lower, "on ") && strings.HasSuffix(lower, " wrote:") {
			break
		}
		match := pattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		value := strings.ToUpper(match[1])
		if found != "" && value != found {
			return nil
		}
		found = value
	}
	if found == "" {
		return nil
	}
	if field == "expected_delivery_date" {
		day, err := time.ParseInLocation(time.DateOnly, found, source.Location())
		if err != nil || day.Format(time.DateOnly) < source.Format(time.DateOnly) || day.After(source.AddDate(0, 3, 0)) {
			return nil
		}
	}
	return &MissingFact{Field: field, Value: found}
}

func (f MissingFact) Finding(kind string, location *time.Location) (Finding, bool) {
	result := Finding{Method: MethodReviewed, Details: Details{Kind: kind}}
	switch {
	case kind == KindFlight && f.Field == "departure_gate" && reviewedGate.MatchString("Departure gate: "+f.Value):
		result.From.Gate = f.Value
		result.Line = "Reviewed departure gate: " + f.Value
	case kind == KindDelivery && f.Field == "expected_delivery_date":
		day, err := time.ParseInLocation(time.DateOnly, f.Value, location)
		if err != nil || day.Format(time.DateOnly) != f.Value {
			return Finding{}, false
		}
		result.ExpectedTS, result.ExpectedDate = day.UnixMilli(), f.Value
		result.Line = "Reviewed expected delivery: " + f.Value
	default:
		return Finding{}, false
	}
	return result, true
}

func reviewTerminal(d Details) bool {
	return d.Status == StatusCancelled || d.Status == StageDelivered || d.Status == FlightDeparted || d.Status == FlightLanded
}

// ReviewedFieldVersion identifies the original field evidence and its visible value. ValueTS
// distinguishes civil-date evidence recorded in different zones.
type ReviewedFieldVersion struct {
	SourceID string `json:"source_id"`
	SourceTS int64  `json:"source_ts"`
	Value    string `json:"value"`
	ValueTS  int64  `json:"value_ts,omitempty"`
}

func HasReviewedField(d Details) bool {
	return d.Kind == KindFlight && d.From.Gate != "" ||
		d.Kind == KindDelivery && (d.ExpectedTS > 0 || d.ExpectedDate != "")
}

// ReviewFieldVersion represents a known gate or a civil date with no time window.
func ReviewFieldVersion(d Details, sourceID string, sourceTS int64) (ReviewedFieldVersion, bool) {
	v := ReviewedFieldVersion{SourceID: sourceID, SourceTS: sourceTS}
	if sourceID == "" || sourceTS <= 0 || reviewTerminal(d) {
		return v, false
	}
	switch d.Kind {
	case KindFlight:
		v.Value = strings.ToUpper(d.From.Gate)
	case KindDelivery:
		if d.ExpectedTS <= 0 || d.ExpectedEnd > 0 || d.ExpectedEndDate != "" || d.ExpectedWindow {
			return v, false
		}
		v.Value, v.ValueTS = d.ExpectedDate, d.ExpectedTS
	}
	return v, v.Value != ""
}

func ApplyReviewedCorrection(d *Details, f Finding, before ReviewedFieldVersion, sourceTS int64) bool {
	if d.Kind != f.Kind || f.ReviewAfter == nil || *f.ReviewAfter != before || sourceTS <= before.SourceTS {
		return false
	}
	current, ok := ReviewFieldVersion(*d, before.SourceID, before.SourceTS)
	if !ok || current != before {
		return false
	}
	switch d.Kind {
	case KindFlight:
		if f.From.Gate == "" || strings.EqualFold(f.From.Gate, before.Value) {
			return false
		}
		d.From.Gate, d.GateChanged = f.From.Gate, true
	case KindDelivery:
		if f.ExpectedTS <= 0 || f.ExpectedDate == "" || f.ExpectedDate == before.Value {
			return false
		}
		d.ExpectedTS, d.ExpectedDate = f.ExpectedTS, f.ExpectedDate
	default:
		return false
	}
	return true
}

// FillReviewedFact supplies a field missing from ordinary evidence.
func FillReviewedFact(d *Details, f Finding) bool {
	if d.Kind != f.Kind || reviewTerminal(*d) {
		return false
	}
	if d.Kind == KindFlight && d.From.Gate == "" && f.From.Gate != "" {
		d.From.Gate = f.From.Gate
		return true
	}
	if d.Kind == KindDelivery && d.ExpectedTS == 0 && d.ExpectedDate == "" && f.ExpectedTS > 0 && f.ExpectedDate != "" {
		d.ExpectedTS, d.ExpectedDate = f.ExpectedTS, f.ExpectedDate
		return true
	}
	return false
}
