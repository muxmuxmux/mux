package pinsync

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestEncodeRejectsWhatAPeerMustNotSend(t *testing.T) {
	keys := []string{Digest([]byte("a")), Digest([]byte("b")), Digest([]byte("c"))}
	slices.Sort(keys)
	valid := func() Snapshot {
		return Snapshot{Version: Version, Generation: strings.Repeat("0f", 16), Revision: 1,
			Pins: []Pin{{Key: keys[0], Pinned: true, Clock: 1}, {Key: keys[1], Clock: MaxClock}}}
	}
	if _, err := valid().Encode(); err != nil {
		t.Fatal(err)
	}
	none := valid()
	none.Pins = []Pin{}
	if _, err := none.Encode(); err != nil {
		t.Errorf("no pins: %v", err)
	}
	for name, edit := range map[string]func(*Snapshot){
		"unknown version":  func(s *Snapshot) { s.Version++ },
		"short generation": func(s *Snapshot) { s.Generation = "0f" },
		"no revision":      func(s *Snapshot) { s.Revision = 0 },
		"no pin list":      func(s *Snapshot) { s.Pins = nil },
		"repeated key":     func(s *Snapshot) { s.Pins[1].Key = keys[0] },
		"unsorted keys":    func(s *Snapshot) { slices.Reverse(s.Pins) },
		"readable key":     func(s *Snapshot) { s.Pins[1].Key = "alice" },
		"no clock":         func(s *Snapshot) { s.Pins[0].Clock = 0 },
		"clock too late":   func(s *Snapshot) { s.Pins[0].Clock = MaxClock + 1 },
		"too many pins":    func(s *Snapshot) { s.Pins = make([]Pin, MaxPins+1) },
	} {
		s := valid()
		edit(&s)
		if data, err := s.Encode(); !errors.Is(err, ErrInvalid) || data != nil {
			t.Errorf("%s: encoded %q, %v", name, data, err)
		}
	}
}

func TestKeyIsSharedByThePairOnly(t *testing.T) {
	got := Key("device-a", "device-b", "account", "room")
	if got != Key("device-b", "device-a", "account", "room") {
		t.Error("the two devices disagree")
	}
	if got == Key("device-a", "device-c", "account", "room") || got == Key("device-a", "device-b", "account", "other") ||
		Key("a", "b", "account", "room") == Key("a", "b", "accountr", "oom") {
		t.Error("two rooms or pairs share a key")
	}
}

// Two devices that apply each other's pin in either order agree on the result.
func TestWinsPicksOneSideOfEveryConflict(t *testing.T) {
	pins := []Pin{{Clock: 1}, {Clock: 1, Pinned: true}, {Clock: 2}, {Clock: 2, Pinned: true}}
	for _, a := range pins {
		if a.Wins(a) {
			t.Errorf("%+v replaces itself", a)
		}
		for _, b := range pins {
			if a != b && a.Wins(b) == b.Wins(a) {
				t.Errorf("no single winner between %+v and %+v", a, b)
			}
		}
	}
	if !pins[2].Wins(pins[1]) || !pins[0].Wins(pins[1]) {
		t.Error("a later change, or an unpin on a tie, must win")
	}
}
