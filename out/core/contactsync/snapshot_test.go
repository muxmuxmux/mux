package contactsync

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func key(name string) string { return Digest([]byte(name)) }

func TestEncodeRejectsWhatAPeerMustNotSend(t *testing.T) {
	a, b, c := key("a"), key("b"), key("c")
	valid := func(version int, decisions ...Decision) Snapshot {
		return Snapshot{Version: version, Generation: strings.Repeat("0f", 16), Revision: 1, Decisions: decisions}
	}
	many := make([]string, maxRefs+1)
	for i := range many {
		many[i] = key(strings.Repeat("x", i))
	}
	for name, s := range map[string]Snapshot{
		"empty":           valid(Version),
		"merge and split": valid(Version, Decision{Together: []string{a, b}}, Decision{Together: []string{a}, ApartFrom: []string{c}}),
		"ordered":         valid(OrderedVersion, Decision{Together: []string{a, b}, Clock: 4}, Decision{Together: many, Clock: 5}),
	} {
		if s.Decisions == nil {
			s.Decisions = []Decision{}
		}
		if _, err := s.Encode(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	change := func(edit func(*Snapshot)) Snapshot {
		s := valid(OrderedVersion, Decision{Together: []string{a, b}, Clock: 4}, Decision{Together: []string{b, c}, Clock: 5})
		s.Decisions = slices.Clone(s.Decisions)
		edit(&s)
		return s
	}
	for name, edit := range map[string]func(*Snapshot){
		"unknown version":       func(s *Snapshot) { s.Version = 3 },
		"clock in version 1":    func(s *Snapshot) { s.Version = Version },
		"short generation":      func(s *Snapshot) { s.Generation = "0f" },
		"upper-case generation": func(s *Snapshot) { s.Generation = strings.Repeat("0F", 16) },
		"no revision":           func(s *Snapshot) { s.Revision = 0 },
		"no decisions list":     func(s *Snapshot) { s.Decisions = nil },
		"one member":            func(s *Snapshot) { s.Decisions[0].Together = []string{a} },
		"nobody together":       func(s *Snapshot) { s.Decisions[0] = Decision{ApartFrom: []string{a, b}, Clock: 4} },
		"repeated member":       func(s *Snapshot) { s.Decisions[0].ApartFrom = []string{a} },
		"readable member":       func(s *Snapshot) { s.Decisions[0].Together = []string{a, "16135550101"} },
		"equal clocks":          func(s *Snapshot) { s.Decisions[1].Clock = 4 },
		"clock at the end":      func(s *Snapshot) { s.Decisions[1].Clock = MaxClock },
		"too many decisions":    func(s *Snapshot) { s.Decisions = make([]Decision, maxOrderedDecisions+1) },
	} {
		if data, err := change(edit).Encode(); !errors.Is(err, ErrInvalid) || data != nil {
			t.Errorf("%s: encoded %q, %v", name, data, err)
		}
	}
	if _, err := valid(Version, Decision{Together: many}).Encode(); !errors.Is(err, ErrInvalid) {
		t.Errorf("version 1 took %d members: %v", len(many), err)
	}
}

func TestIdentityKeyIsSharedByThePairOnly(t *testing.T) {
	got := IdentityKey("device-a", "device-b", "telegram", "301")
	if got == "" || got != IdentityKey("device-b", "device-a", "telegram", "301") {
		t.Fatalf("the two devices disagree: %q", got)
	}
	for _, other := range []string{
		IdentityKey("device-a", "device-c", "telegram", "301"),
		IdentityKey("device-a", "device-b", "discord", "301"),
		IdentityKey("device-a", "device-b", "telegram", "302"),
	} {
		if other == "" || other == got {
			t.Errorf("another pair, network or person has key %q", other)
		}
	}
	for _, native := range []string{"", "0", "0301", "+301", "-1", "alice", "18446744073709551616"} {
		if k := IdentityKey("device-a", "device-b", "telegram", native); k != "" {
			t.Errorf("%q has a key", native)
		}
	}
	if IdentityKey("device-a", "device-b", "whatsapp", "16135550101") != "" {
		t.Error("a phone number was tagged")
	}
}
