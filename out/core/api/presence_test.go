package api

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"

	"most/core/networks"
	"most/core/store"
)

func presencePerson(t *testing.T, c *Core, name, network, native string) int64 {
	t.Helper()
	ident, _, err := c.Store.EnsureIdentity(context.Background(), network, native, "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Store.DB.Exec(`INSERT INTO most_person (display_name) VALUES (?)`, name)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := res.LastInsertId()
	if _, err = c.Store.DB.Exec(`INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, 'auto')`, pid, ident); err != nil {
		t.Fatal(err)
	}
	return pid
}

// TestPresenceOnlineListsOnlyOnlinePeople covers chat-networks.md "Contact presence": only
// online counts, on every network, within the active profile's accounts.
func TestPresenceOnlineListsOnlyOnlinePeople(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := context.Background()
	for _, acc := range []*store.Account{
		{ID: "discord:d", Kind: "chat", Network: "discord"},
		{ID: "messenger:m", Kind: "chat", Network: "messenger"},
	} {
		if err := c.Store.UpsertAccount(ctx, acc); err != nil {
			t.Fatal(err)
		}
	}
	alice := presencePerson(t, c, "Alice", "discord", "22")
	presencePerson(t, c, "Carol", "discord", "23")
	presencePerson(t, c, "Erin", "discord", "24")
	bob := presencePerson(t, c, "Bob", "messenger", "1001")
	presencePerson(t, c, "Dan", "messenger", "1002")
	now := c.now()
	for native, presence := range map[string]string{"22": "Online", "23": "Idle", "24": "Do not disturb"} {
		body, _ := json.Marshal(map[string]any{"presence": presence, "custom": "Busy day"})
		if _, err := c.Store.RecordProfileAbout(ctx, "discord:d", "discord", []string{native}, string(body), now.UnixMilli(), 0); err != nil {
			t.Fatal(err)
		}
	}
	login := &bridgev2.UserLogin{UserLogin: &database.UserLogin{ID: "m"}}
	c.onContactPresence(networks.ContactPresenceEvent{Network: "messenger", Login: login, Contacts: []networks.ContactPresence{
		{NativeID: "1001", Online: true, Expires: now.Add(time.Minute)},
		{NativeID: "1002", Online: false},
		{NativeID: "9999", Online: true, Expires: now.Add(time.Minute)},
	}})
	read := func(profile string) []onlineContact {
		t.Helper()
		var out []onlineContact
		if err := json.Unmarshal(call(t, c, "presence.online", map[string]any{"profile_id": profile}), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	got := read("")
	if len(got) != 2 || got[0].PersonID != alice || got[0].Networks[0] != "discord" ||
		got[1].PersonID != bob || got[1].Networks[0] != "messenger" {
		t.Fatalf("online = %+v", got)
	}

	var profile store.Profile
	if err := json.Unmarshal(call(t, c, "profiles.create", map[string]any{"name": "Work"}), &profile); err != nil {
		t.Fatal(err)
	}
	if got := read(profile.ID); len(got) != 0 {
		t.Fatalf("presence leaked into a profile without the accounts: %+v", got)
	}

	// A newer row turning Bob inactive, a reset, and an expired row all remove him.
	c.onContactPresence(networks.ContactPresenceEvent{Network: "messenger", Login: login, Contacts: []networks.ContactPresence{{NativeID: "1001"}}})
	if got := read(""); len(got) != 1 || got[0].PersonID != alice {
		t.Fatalf("inactive row kept Bob online: %+v", got)
	}
	c.onContactPresence(networks.ContactPresenceEvent{Network: "messenger", Login: login, Contacts: []networks.ContactPresence{
		{NativeID: "1001", Online: true, Expires: now.Add(time.Minute)}}})
	c.onContactPresence(networks.ContactPresenceEvent{Network: "messenger", Login: login, Reset: true})
	if got := read(""); len(got) != 1 {
		t.Fatalf("reset kept Messenger presence: %+v", got)
	}
	c.onContactPresence(networks.ContactPresenceEvent{Network: "messenger", Login: login, Contacts: []networks.ContactPresence{
		{NativeID: "1001", Online: true, Expires: now.Add(-time.Second)}}})
	if got := read(""); len(got) != 1 {
		t.Fatalf("expired row counted as online: %+v", got)
	}
}

func TestSteamOnlineIsPlainOnlineOnly(t *testing.T) {
	for _, tc := range []struct {
		p    steamPersona
		want bool
	}{
		{steamPersona{status: "Online"}, true},
		{steamPersona{status: "Online", inGame: true}, false},
		{steamPersona{status: "Away"}, false},
		{steamPersona{status: "Busy"}, false},
		{steamPersona{status: "Offline"}, false},
		{steamPersona{status: "Looking to play"}, false},
	} {
		if got := steamOnline(tc.p); got != tc.want {
			t.Fatalf("steamOnline(%+v) = %v", tc.p, got)
		}
	}
}

// TestPresenceAnnouncesContactOnlineAgainAfterExpiry covers chat-networks.md "Contact presence": a
// row counts until its expiry, so a contact who is online again after it lapsed changes the tier.
func TestPresenceAnnouncesContactOnlineAgainAfterExpiry(t *testing.T) {
	start := time.Now()
	var elapsed atomic.Int64
	c, events := newBareCoreWith(t, func() time.Time { return start.Add(time.Duration(elapsed.Load())) }, nil)
	ctx := context.Background()
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: "messenger:m", Kind: "chat", Network: "messenger"}); err != nil {
		t.Fatal(err)
	}
	bob := presencePerson(t, c, "Bob", "messenger", "1001")
	login := &bridgev2.UserLogin{UserLogin: &database.UserLogin{ID: "m"}}
	online := func() {
		c.onContactPresence(networks.ContactPresenceEvent{Network: "messenger", Login: login, Contacts: []networks.ContactPresence{
			{NativeID: "1001", Online: true, Expires: c.now().Add(time.Minute)}}})
	}
	announced := func() int {
		n := 0
		for _, evt := range events() {
			if evt["type"] == "presence.changed" {
				n++
			}
		}
		return n
	}
	read := func() []onlineContact {
		t.Helper()
		var out []onlineContact
		if err := json.Unmarshal(call(t, c, "presence.online", map[string]any{"profile_id": ""}), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	online()
	if announced() != 1 {
		t.Fatalf("first online row announced %d changes", announced())
	}
	// A newer row for a contact who still counts as online changes nothing.
	online()
	if announced() != 1 {
		t.Fatalf("a renewed row announced %d changes", announced())
	}
	elapsed.Store(int64(2 * time.Minute))
	if got := read(); len(got) != 0 {
		t.Fatalf("lapsed row still online: %+v", got)
	}
	online()
	if announced() != 2 {
		t.Fatalf("online again after the row lapsed announced %d changes", announced())
	}
	if got := read(); len(got) != 1 || got[0].PersonID != bob {
		t.Fatalf("online = %+v", got)
	}
}

// TestPresenceAnnouncesARowReachingItsExpiry covers chat-networks.md "Contact presence": a row
// counts until its expiry, and the tier is told when one lapses without a newer row.
func TestPresenceAnnouncesARowReachingItsExpiry(t *testing.T) {
	start := time.Now()
	var elapsed atomic.Int64
	c, events := newBareCoreWith(t, func() time.Time { return start.Add(time.Duration(elapsed.Load())) }, nil)
	ctx := context.Background()
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: "messenger:m", Kind: "chat", Network: "messenger"}); err != nil {
		t.Fatal(err)
	}
	presencePerson(t, c, "Bob", "messenger", "1001")
	dan := presencePerson(t, c, "Dan", "messenger", "1002")
	login := &bridgev2.UserLogin{UserLogin: &database.UserLogin{ID: "m"}}
	c.onContactPresence(networks.ContactPresenceEvent{Network: "messenger", Login: login, Contacts: []networks.ContactPresence{
		{NativeID: "1001", Online: true, Expires: start.Add(time.Minute)},
		{NativeID: "1002", Online: true, Expires: start.Add(5 * time.Minute)}}})
	announced := func() int {
		n := 0
		for _, evt := range events() {
			if evt["type"] == "presence.changed" {
				n++
			}
		}
		return n
	}
	timerAt := func() int64 {
		c.presenceMu.Lock()
		defer c.presenceMu.Unlock()
		return c.presence.expiryAt
	}
	read := func() []onlineContact {
		t.Helper()
		var out []onlineContact
		if err := json.Unmarshal(call(t, c, "presence.online", map[string]any{"profile_id": ""}), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if announced() != 1 || timerAt() != start.Add(time.Minute).UnixMilli() {
		t.Fatalf("after the first rows: %d changes, timer at %d", announced(), timerAt())
	}
	// A pass before any row's time announces nothing and keeps waiting for the earliest row.
	elapsed.Store(int64(30 * time.Second))
	c.presenceExpired()
	if announced() != 1 || len(read()) != 2 || timerAt() != start.Add(time.Minute).UnixMilli() {
		t.Fatalf("an early pass: %d changes, online %+v, timer at %d", announced(), read(), timerAt())
	}
	elapsed.Store(int64(2 * time.Minute))
	c.presenceExpired()
	if got := read(); announced() != 2 || len(got) != 1 || got[0].PersonID != dan {
		t.Fatalf("after Bob's row lapsed: %d changes, online %+v", announced(), got)
	}
	if timerAt() != start.Add(5*time.Minute).UnixMilli() {
		t.Fatalf("the timer did not move to the next row: %d", timerAt())
	}
	// The network's own offline row for a contact already announced changes nothing.
	c.onContactPresence(networks.ContactPresenceEvent{Network: "messenger", Login: login, Contacts: []networks.ContactPresence{{NativeID: "1001"}}})
	if announced() != 2 {
		t.Fatalf("an offline row after the lapse announced %d changes", announced())
	}
	elapsed.Store(int64(6 * time.Minute))
	c.presenceExpired()
	if announced() != 3 || len(read()) != 0 || timerAt() != 0 {
		t.Fatalf("after the last row lapsed: %d changes, online %+v, timer at %d", announced(), read(), timerAt())
	}
	c.presenceExpired()
	if announced() != 3 {
		t.Fatalf("a pass with no rows announced %d changes", announced())
	}
}

// TestPresenceNewRowAnnouncesAnEarlierLapse: a Go timer stops while the phone sleeps, so another
// contact's row can arrive after a row lapsed and before the timer fires. The lapse is still announced.
func TestPresenceNewRowAnnouncesAnEarlierLapse(t *testing.T) {
	start := time.Now()
	var elapsed atomic.Int64
	c, events := newBareCoreWith(t, func() time.Time { return start.Add(time.Duration(elapsed.Load())) }, nil)
	login := &bridgev2.UserLogin{UserLogin: &database.UserLogin{ID: "m"}}
	online := func(native string, until time.Duration) {
		c.onContactPresence(networks.ContactPresenceEvent{Network: "messenger", Login: login, Contacts: []networks.ContactPresence{
			{NativeID: native, Online: true, Expires: start.Add(until)}}})
	}
	announced := func() int {
		n := 0
		for _, evt := range events() {
			if evt["type"] == "presence.changed" {
				n++
			}
		}
		return n
	}
	online("1001", 10*time.Minute)
	online("1002", time.Hour)
	if announced() != 2 {
		t.Fatalf("two contacts online announced %d changes", announced())
	}
	elapsed.Store(int64(20 * time.Minute))
	online("1002", 2*time.Hour)
	if announced() != 3 {
		t.Fatalf("a renewed row after another lapsed: %d changes", announced())
	}
	online("1002", 3*time.Hour)
	if announced() != 3 {
		t.Fatalf("the lapse was announced again: %d changes", announced())
	}
}

// TestPresenceExpiryTimerFires: the timer itself reports the lapse, with no other event.
func TestPresenceExpiryTimerFires(t *testing.T) {
	start := time.Now()
	var elapsed atomic.Int64
	c, events := newBareCoreWith(t, func() time.Time { return start.Add(time.Duration(elapsed.Load())) }, nil)
	login := &bridgev2.UserLogin{UserLogin: &database.UserLogin{ID: "m"}}
	c.onContactPresence(networks.ContactPresenceEvent{Network: "messenger", Login: login, Contacts: []networks.ContactPresence{
		{NativeID: "1001", Online: true, Expires: start.Add(20 * time.Millisecond)}}})
	// The clock passes the row's time; a pass that ran before this found nothing and set itself again.
	elapsed.Store(int64(time.Second))
	deadline := time.Now().Add(30 * time.Second)
	for {
		n := 0
		for _, evt := range events() {
			if evt["type"] == "presence.changed" {
				n++
			}
		}
		if n == 2 {
			break
		}
		if n > 2 || time.Now().After(deadline) {
			t.Fatalf("the expiry timer announced %d changes", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
	c.presenceMu.Lock()
	left, at := len(c.presence.accounts["messenger:m"]), c.presence.expiryAt
	c.presenceMu.Unlock()
	if left != 0 || at != 0 {
		t.Fatalf("after the timer: %d rows, timer at %d", left, at)
	}
}
