package graph

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"most/core/store"
)

// TestMomentsAndLift: today's birthday is a lifting moment; an anniversary today is a moment that
// does not lift; tomorrow's birthday is not a moment; a dismissed one goes.
func TestMomentsAndLift(t *testing.T) {
	f := newFixture(t)
	nadja := f.person("Nadja", "engaged", "androidcontacts/device/a")
	dave := f.person("Dave", "card", "androidcontacts/device/b")
	f.person("Later", "card", "androidcontacts/device/c")
	f.on()
	f.ingest(birthdayCard("a", "1988-11-23"),
		ContactCard{NativeID: "device/b", Events: []CardEvent{{Type: "anniversary", Date: "2016-11-23"}}},
		birthdayCard("c", "1988-11-24"))
	dec, err := f.g.Decorate(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(dec) != 2 {
		t.Fatalf("decorations %+v", dec)
	}
	for _, d := range dec {
		switch d.PersonID {
		case nadja:
			if !d.Lift || d.Line != "Birthday today · turns 38" {
				t.Fatalf("nadja %+v", d)
			}
		case dave:
			if d.Lift || d.Line != "Anniversary · 10 years today" {
				t.Fatalf("dave %+v", d)
			}
		default:
			t.Fatalf("unexpected %+v", d)
		}
	}
	ms, _ := f.g.PersonMoments(f.ctx, nadja)
	if len(ms) != 1 || len(ms[0].Why) == 0 {
		t.Fatalf("person moments %+v", ms)
	}
	if err = f.g.Act(f.ctx, ms[0].Key, ActDismiss, 0); err != nil {
		t.Fatal(err)
	}
	if ms, _ = f.g.PersonMoments(f.ctx, nadja); len(ms) != 0 {
		t.Fatal("dismissed moment still shows")
	}
	// Off: nothing.
	_ = f.g.SetState(f.ctx, StatePaused)
	if dec, _ = f.g.Decorate(f.ctx); len(dec) != 0 {
		t.Fatal("decorations while paused")
	}
}

// TestStarAndCadence: a hand-set cadence makes someone due regardless of their peak; Never keeps
// them out; starred people are listed.
func TestStarAndCadence(t *testing.T) {
	f := newFixture(t)
	big := f.person("Big", "engaged", "whatsapp/1")
	small := f.person("Small", "engaged", "whatsapp/2")
	// Big: weekly for a year, still talking. Small: three chats, the last 40 days ago.
	f.talk(big, weekly(f.now.AddDate(-1, 0, 1), 52), func(i int) bool { return i%2 == 0 })
	f.talk(small, weekly(f.now.AddDate(0, 0, -54), 3), func(i int) bool { return i%2 == 0 })
	f.on()
	scr, err := f.g.Reconnect(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(scr.Fading) != 0 {
		t.Fatalf("fading before cadence %+v", scr.Fading)
	}
	if err = f.g.SetCadence(f.ctx, small, 30); err != nil {
		t.Fatal(err)
	}
	scr, _ = f.g.Reconnect(f.ctx)
	if len(scr.Fading) != 1 || scr.Fading[0].Person.ID != small ||
		scr.Fading[0].Line != "You wanted to keep in touch every month; last 1 month ago" {
		t.Fatalf("fading %+v", scr.Fading)
	}
	if n := len(f.cards(KindFading)); n != 1 {
		t.Fatalf("today reconnect %d", n)
	}
	if err = f.g.SetCadence(f.ctx, small, -1); err != nil {
		t.Fatal(err)
	}
	if scr, _ = f.g.Reconnect(f.ctx); len(scr.Fading) != 0 {
		t.Fatal("Never still due")
	}
	if err = f.g.SetStar(f.ctx, big, true); err != nil {
		t.Fatal(err)
	}
	scr, _ = f.g.Reconnect(f.ctx)
	if len(scr.Starred) != 1 || scr.Starred[0].Person.ID != big {
		t.Fatalf("starred %+v", scr.Starred)
	}
	if k, _ := f.g.PersonKeep(f.ctx, big); !k.Starred {
		t.Fatal("keep not starred")
	}
	// Big's last message was theirs (odd items are theirs) a few days ago: Waiting on you.
	found := false
	for _, c := range scr.Waiting {
		found = found || c.Person.ID == big
	}
	if !found {
		t.Fatalf("waiting %+v", scr.Waiting)
	}
}

// TestBirthdayNotify: off by default; on, it fires once on the day after 9:00, never at night.
// TestBirthdayNotifyAcrossRestart: a birthday announcement whose 9:00 passed while most was off is
// made once when Graph opens again the same day (before 21:00), and a further restart does not
// repeat it.
func TestBirthdayNotifyAcrossRestart(t *testing.T) {
	f := newFixture(t)
	f.person("Alice", "card", "androidcontacts/device/a")
	f.on()
	f.ingest(birthdayCard("a", "1990-11-23"))
	if err := f.g.SetNotifyInTown(f.ctx, false); err != nil {
		t.Fatal(err)
	}
	f.now = time.Date(2026, 11, 23, 8, 0, 0, 0, f.loc)
	if n, _ := f.g.DueBirthdays(f.ctx); n != nil {
		t.Fatal("fired before 9")
	}
	reopen := func() {
		f.g.Close()
		g, err := New(f.dir, f.st.DB)
		if err != nil {
			t.Fatal(err)
		}
		g.Now = func() time.Time { return f.now }
		g.Location = func() *time.Location { return f.loc }
		t.Cleanup(g.Close)
		f.g = g
	}
	// Off from 8:00 to 10:00; at 10:00 the core reads the notices but stops before marking the
	// day, so the next start announces them again rather than never.
	f.now = time.Date(2026, 11, 23, 10, 0, 0, 0, f.loc)
	reopen()
	if n, day, err := f.g.PendingBirthdays(f.ctx); err != nil || len(n) != 1 || day != "2026-11-23" {
		t.Fatalf("pending %+v %q %v", n, day, err)
	}
	f.now = time.Date(2026, 11, 23, 11, 0, 0, 0, f.loc)
	reopen()
	n, err := f.g.DueBirthdays(f.ctx)
	if err != nil || len(n) != 1 || !strings.HasPrefix(n[0].Text, "Alice's birthday") {
		t.Fatalf("notices after the restart %+v %v", n, err)
	}
	f.now = f.now.Add(time.Hour)
	reopen()
	if n, _ = f.g.DueBirthdays(f.ctx); n != nil {
		t.Fatalf("a second restart announced again: %+v", n)
	}
}

func TestBirthdayNotify(t *testing.T) {
	f := newFixture(t)
	f.person("Nadja", "card", "androidcontacts/device/a")
	f.on()
	f.ingest(birthdayCard("a", "1988-11-23"))
	f.now = time.Date(2026, 11, 23, 8, 0, 0, 0, f.loc)
	if err := f.g.SetNotifyInTown(f.ctx, false); err != nil {
		t.Fatal(err)
	}
	if err := f.g.SetNotifyBirthdays(f.ctx, false); err != nil {
		t.Fatal(err)
	}
	if f.g.NextNotifyDue(f.ctx) != 0 {
		t.Fatal("due while off")
	}
	if err := f.g.SetNotifyBirthdays(f.ctx, true); err != nil {
		t.Fatal(err)
	}
	if due := f.g.NextNotifyDue(f.ctx); due != time.Date(2026, 11, 23, 9, 0, 0, 0, f.loc).UnixMilli() {
		t.Fatalf("due %v", time.UnixMilli(due))
	}
	if n, _ := f.g.DueBirthdays(f.ctx); n != nil {
		t.Fatal("fired before 9")
	}
	f.now = f.now.Add(2 * time.Hour)
	n, err := f.g.DueBirthdays(f.ctx)
	if err != nil || len(n) != 1 || n[0].Text != "Nadja's birthday · turns 38" {
		t.Fatalf("notices %+v %v", n, err)
	}
	if n, _ = f.g.DueBirthdays(f.ctx); n != nil {
		t.Fatal("fired twice")
	}
	// Nobody's birthday tomorrow: Graph asks for no wake-up.
	if due := f.g.NextNotifyDue(f.ctx); due != 0 {
		t.Fatalf("next due with nothing to announce %v", time.UnixMilli(due))
	}
	f.person("Tomas", "card", "androidcontacts/device/b")
	f.ingest(birthdayCard("a", "1988-11-23"), birthdayCard("b", "1990-11-24"))
	if due := f.g.NextNotifyDue(f.ctx); due != time.Date(2026, 11, 24, 9, 0, 0, 0, f.loc).UnixMilli() {
		t.Fatalf("next due %v", time.UnixMilli(due))
	}
}

// TestCachesDropAfterTheWrite: what a view reads while a change waits to be written is not kept
// as the state after it.
func TestCachesDropAfterTheWrite(t *testing.T) {
	for name, change := range map[string]func(*fixture) error{
		"dismiss": func(f *fixture) error {
			return f.g.Act(f.ctx, "birthday:androidcontacts/device/a:2026", ActDismiss, 0)
		},
		"city":   func(f *fixture) error { _, err := f.g.SetMyCity(f.ctx, "Bratislava", nil, nil); return err },
		"source": func(f *fixture) error { return f.g.SetSourceOn(f.ctx, SourceNetworkMail, false) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.on()
			db, err := f.g.conn(true)
			if err != nil {
				t.Fatal(err)
			}
			tx, err := db.Begin() // holds graph.db's one connection, so the change's write waits
			if err != nil {
				t.Fatal(err)
			}
			waits := db.Stats().WaitCount
			done := make(chan error, 1)
			go func() { done <- change(f) }()
			for deadline := time.Now().Add(10 * time.Second); db.Stats().WaitCount == waits; time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the change did not wait for the connection")
				}
			}
			gen := f.g.gen.Load()
			if err = tx.Rollback(); err != nil {
				t.Fatal(err)
			}
			if err = <-done; err != nil {
				t.Fatal(err)
			}
			if f.g.gen.Load() == gen {
				t.Fatal("what was read before the write is still current after it")
			}
		})
	}
}

// visit adds a phone calendar event in Bratislava that the person with the email address attends.
func (f *fixture) visit(native, email string, start time.Time) {
	f.t.Helper()
	if err := f.st.UpsertAccount(f.ctx, &store.Account{ID: "androidcalendar:x", Kind: "calendar", Network: "androidcalendar"}); err != nil {
		f.t.Fatal(err)
	}
	cid, _, err := f.st.EnsureConversation(f.ctx, "conv/"+native, "androidcalendar:x", "event")
	if err != nil {
		f.t.Fatal(err)
	}
	it := &store.Item{AccountID: "androidcalendar:x", ConversationID: cid, Kind: "event", NativeID: native, TS: start.UnixMilli(),
		Payload: []byte(fmt.Sprintf(`{"title":%q,"location":"Main Square 1, Bratislava","start":%d,"end":%d}`, native, start.UnixMilli(),
			start.Add(time.Hour).UnixMilli()))}
	if _, err = f.st.InsertItem(f.ctx, it, false); err != nil {
		f.t.Fatal(err)
	}
	id, _, err := f.st.EnsureIdentity(f.ctx, "email", email, "")
	if err != nil {
		f.t.Fatal(err)
	}
	if err = f.st.AddItemIdentity(f.ctx, it.ID, id, "attendee"); err != nil {
		f.t.Fatal(err)
	}
}

// TestNotifyDueForAVisitor: the phone is asked to wake on the coming day with a visitor, also one
// the calendar gained since the last answer, and not once the switch is off.
func TestNotifyDueForAVisitor(t *testing.T) {
	f := newFixture(t)
	f.person("Alice", "card", "androidcontacts/device/a", "email/alice@example.com")
	f.on()
	f.ingest(ContactCard{NativeID: "device/a", Addresses: []CardAddress{{City: "Toronto", Country: "Canada"}}})
	if _, err := f.g.SetMyCity(f.ctx, "Bratislava", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.g.MarkBirthdaysDone(f.ctx, "2026-11-23"); err != nil {
		t.Fatal(err)
	}
	due := func(want int64) {
		t.Helper()
		if got := f.g.NextNotifyDue(f.ctx); got != want {
			t.Fatalf("at %s: due %v, want %v", f.now, time.UnixMilli(got).In(f.loc), time.UnixMilli(want).In(f.loc))
		}
	}
	tomorrow := time.Date(2026, 11, 24, 9, 0, 0, 0, f.loc).UnixMilli()
	due(0)
	f.visit("Dinner", "alice@example.com", time.Date(2026, 11, 24, 19, 0, 0, 0, f.loc))
	f.now = f.now.Add(time.Hour)
	due(tomorrow)
	if err := f.g.SetNotifyInTown(f.ctx, false); err != nil {
		t.Fatal(err)
	}
	due(0)
	if err := f.g.SetNotifyInTown(f.ctx, true); err != nil {
		t.Fatal(err)
	}
	due(tomorrow)
}

// TestNotifyNotDueForADismissedBirthday: a birthday the user dismissed does not wake the phone.
func TestNotifyNotDueForADismissedBirthday(t *testing.T) {
	f := newFixture(t)
	f.person("Alice", "card", "androidcontacts/device/a")
	f.on()
	f.ingest(birthdayCard("a", "1990-11-24"))
	if err := f.g.MarkBirthdaysDone(f.ctx, "2026-11-23"); err != nil {
		t.Fatal(err)
	}
	if due := f.g.NextNotifyDue(f.ctx); due != time.Date(2026, 11, 24, 9, 0, 0, 0, f.loc).UnixMilli() {
		t.Fatalf("due %v", time.UnixMilli(due))
	}
	if err := f.g.Act(f.ctx, "birthday:androidcontacts/device/a:2026", ActDismiss, 0); err != nil {
		t.Fatal(err)
	}
	if due := f.g.NextNotifyDue(f.ctx); due != 0 {
		t.Fatalf("due %v for a dismissed birthday", time.UnixMilli(due))
	}
}
