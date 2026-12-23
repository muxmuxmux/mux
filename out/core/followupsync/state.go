// Package followupsync defines causal field edits for replicated Inbox Follow-ups.
package followupsync

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	Version           = 1
	MaxOperationBytes = 128 << 10
	MaxReplicas       = 9 // one local device and the eight supported paired peers
	maxTimestamp      = 253402300799999
)

var (
	ErrInvalid  = errors.New("invalid Follow-up sync operation")
	ErrDisabled = errors.New("Follow-up sync is disabled for this device")
)

type Field string

const (
	Title      Field = "title"
	Progress   Field = "progress"
	Content    Field = "content"
	Summary    Field = "summary"
	NextAction Field = "next_action"
	Due        Field = "due"
	Lifecycle  Field = "lifecycle"
)

var textLimits = map[Field]int{Title: 200, Progress: 1000, Content: 16000, Summary: 280, NextAction: 1000}

func (f Field) IsText() bool {
	_, ok := textLimits[f]
	return ok
}

type Value struct {
	Text      string `json:"text,omitempty"`
	Timestamp int64  `json:"ts,omitempty"`
}

func (v Value) valid(field Field) bool {
	if limit, ok := textLimits[field]; ok {
		return v.Timestamp == 0 && utf8.ValidString(v.Text) && utf8.RuneCountInString(v.Text) <= limit &&
			(field != Title || strings.TrimSpace(v.Text) != "")
	}
	if v.Timestamp < 0 || v.Timestamp > maxTimestamp {
		return false
	}
	switch field {
	case Due:
		return v.Text == ""
	case Lifecycle:
		switch v.Text {
		case "open", "waiting":
			return v.Timestamp == 0
		case "done", "dismissed":
			return v.Timestamp > 0
		}
	}
	return false
}

func validHex(s string, size int) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == size && hex.EncodeToString(b) == s
}

type Dot struct {
	Writer   string `json:"writer"`
	Sequence int64  `json:"sequence"`
}

func (d Dot) less(other Dot) int {
	if d.Sequence < other.Sequence {
		return -1
	}
	if d.Sequence > other.Sequence {
		return 1
	}
	return strings.Compare(d.Writer, other.Writer)
}

type Clock map[string]int64

func (c Clock) observes(d Dot) bool { return c[d.Writer] >= d.Sequence }

type Operation struct {
	Record string          `json:"record"`
	Dot    Dot             `json:"dot"`
	Seen   Clock           `json:"seen,omitempty"`
	Patch  map[Field]Value `json:"patch,omitempty"`
	Review *Review         `json:"review,omitempty"`
}

const (
	ReviewAttempted = "attempted"
	ReviewRequired  = "needs_review"
	ReviewProposed  = "proposed"
	ReviewApplied   = "auto_applied"
)

// Review is an advisory model receipt. A separate causal patch records a user's choice.
type Review struct {
	Conflict string `json:"conflict"`
	Field    Field  `json:"field"`
	Outcome  string `json:"outcome"`
	Text     string `json:"text,omitempty"`
}

func (r Review) Valid() bool {
	if !validHex(r.Conflict, 32) || !r.Field.IsText() {
		return false
	}
	switch r.Outcome {
	case ReviewAttempted, ReviewRequired:
		return r.Text == ""
	case ReviewProposed, ReviewApplied:
		return strings.TrimSpace(r.Text) != "" && (Value{Text: r.Text}).valid(r.Field)
	}
	return false
}

// Encode enforces a closed field allowlist and a size limit before journal insertion.
func (op Operation) Encode() ([]byte, error) {
	if !validHex(op.Record, 16) || !validHex(op.Dot.Writer, 32) || op.Dot.Sequence < 1 ||
		len(op.Seen) > MaxReplicas || op.Seen.observes(op.Dot) || len(op.Patch) > len(textLimits)+2 ||
		(op.Review == nil) == (len(op.Patch) == 0) || (op.Review != nil && (!op.Review.Valid() || len(op.Seen) != 0)) {
		return nil, ErrInvalid
	}
	for actor, sequence := range op.Seen {
		if !validHex(actor, 32) || sequence < 1 {
			return nil, ErrInvalid
		}
	}
	for field, value := range op.Patch {
		if !value.valid(field) {
			return nil, ErrInvalid
		}
	}
	data, err := json.Marshal(op)
	if err != nil || len(data) > MaxOperationBytes {
		return nil, ErrInvalid
	}
	return data, nil
}

func Decode(data []byte) (Operation, error) {
	var op Operation
	if len(data) > MaxOperationBytes {
		return op, ErrInvalid
	}
	reader := json.NewDecoder(bytes.NewReader(data))
	reader.DisallowUnknownFields()
	if err := reader.Decode(&op); err != nil || reader.Decode(new(any)) != io.EOF {
		return op, ErrInvalid
	}
	canonical, err := op.Encode()
	if err != nil || !bytes.Equal(data, canonical) {
		return op, ErrInvalid
	}
	return op, nil
}

type Variant struct {
	Dot   Dot   `json:"dot"`
	Seen  Clock `json:"seen,omitempty"`
	Value Value `json:"value"`
}

type State struct {
	Seen   Clock               `json:"seen,omitempty"`
	Fields map[Field][]Variant `json:"fields,omitempty"`
}

func (s *State) Apply(op Operation) error {
	if _, err := op.Encode(); err != nil {
		return err
	}
	if op.Review != nil {
		return nil
	}
	causal := maps.Clone(op.Seen)
	if s.Seen == nil {
		s.Seen = Clock{}
	}
	s.Seen[op.Dot.Writer] = max(s.Seen[op.Dot.Writer], op.Dot.Sequence)
	for writer, sequence := range causal {
		s.Seen[writer] = max(s.Seen[writer], sequence)
	}
	if s.Fields == nil {
		s.Fields = map[Field][]Variant{}
	}
	for field, value := range op.Patch {
		current := s.Fields[field]
		if slices.ContainsFunc(current, func(v Variant) bool {
			return v.Dot == op.Dot || v.Seen.observes(op.Dot) ||
				v.Dot.Writer == op.Dot.Writer && v.Dot.Sequence > op.Dot.Sequence
		}) {
			continue
		}
		current = slices.DeleteFunc(current, func(v Variant) bool {
			return causal.observes(v.Dot) || v.Dot.Writer == op.Dot.Writer && v.Dot.Sequence < op.Dot.Sequence
		})
		current = append(current, Variant{Dot: op.Dot, Seen: causal, Value: value})
		slices.SortFunc(current, func(a, b Variant) int { return a.Dot.less(b.Dot) })
		s.Fields[field] = current
	}
	return nil
}

// Value picks a provisional display value. A concurrent closure wins display over open or
// waiting, so an offline edit does not bring a closed Follow-up back into the Inbox.
func (s State) Value(field Field) (Value, bool) {
	variants := s.Fields[field]
	if len(variants) == 0 {
		return Value{}, false
	}
	if field == Lifecycle {
		for _, v := range slices.Backward(variants) {
			if v.Value.Timestamp > 0 {
				return v.Value, true
			}
		}
	}
	return variants[len(variants)-1].Value, true
}

type Conflict struct {
	ID       string    `json:"id"`
	Field    Field     `json:"field"`
	Variants []Variant `json:"variants"`
}

// Conflicts exposes the competing values and a deterministic conflict ID independent of arrival
// order. The operation journal retains prior variants after a resolution supersedes them.
func (s State) Conflicts(record string) []Conflict {
	var out []Conflict
	for _, field := range slices.Sorted(maps.Keys(s.Fields)) {
		variants := s.Fields[field]
		if len(variants) < 2 || !slices.ContainsFunc(variants[1:], func(v Variant) bool {
			return v.Value != variants[0].Value
		}) {
			continue
		}
		dots := make([]Dot, len(variants))
		for i, v := range variants {
			dots[i] = v.Dot
		}
		raw, _ := json.Marshal([]any{Version, record, field, dots})
		digest := sha256.Sum256(raw)
		out = append(out, Conflict{ID: hex.EncodeToString(digest[:]), Field: field, Variants: slices.Clone(variants)})
	}
	return out
}
