package api

import (
	"crypto/sha256"
	"testing"
	"time"

	"most/core/otp"
	"most/core/store"
)

func liveSMSCodeEvents(events []map[string]any) []map[string]any {
	var out []map[string]any
	for _, event := range events {
		if event["type"] == "desktop.sms_code_ready" {
			out = append(out, event)
		}
	}
	return out
}

func liveSMSCodePending(c *Core) int {
	c.desktopSMSCodeGrants.Lock()
	defer c.desktopSMSCodeGrants.Unlock()
	return len(c.desktopSMSCodeGrants.pending)
}

// The Mac's automatic copy of a live SMS code (sync.md "Live SMS") is offered only while Copy
// codes automatically is on, and its event names a single-use claim, never the message or code.
func TestDesktopSMSCodeOfferFollowsSettingsAndCarriesNoCode(t *testing.T) {
	c, events := newBareCore(t)
	now := c.now()
	item := store.DeviceSyncLiveSMS{ItemID: 5, ConversationID: 9, Inserted: true, CodeReady: true}
	digest := sha256.Sum256([]byte("Your Example code is 482913"))
	set := func(autoCopy, off, incognito bool) {
		c.mu.Lock()
		c.settings.OTPAutoCopy, c.settings.OTPOff, c.settings.Incognito = autoCopy, off, incognito
		c.mu.Unlock()
	}

	for _, refused := range [][3]bool{{false, false, false}, {true, true, false}, {true, false, true}} {
		set(refused[0], refused[1], refused[2])
		c.offerDesktopSMSCode("peer", item, digest, now.UnixMilli(), now)
	}
	if n, sent := liveSMSCodePending(c), len(liveSMSCodeEvents(events())); n != 0 || sent != 0 {
		t.Fatalf("a code was offered against the settings: %d pending, %d events", n, sent)
	}

	set(true, false, false)
	c.offerDesktopSMSCode("peer", item, digest, now.UnixMilli(), now)
	ready := liveSMSCodeEvents(events())
	if len(ready) != 1 || liveSMSCodePending(c) != 1 {
		t.Fatalf("offers: %d events, %d pending", len(ready), liveSMSCodePending(c))
	}
	token, _ := ready[0]["token"].(string)
	if len(ready[0]) != 2 || len(token) != 32 {
		t.Fatalf("the event carries more than its claim: %v", ready[0])
	}

	// A claim is spent by its first use, also one that is refused: this core is not the Mac host.
	if code := c.ConsumeDesktopSMSCode(token); code != nil {
		t.Fatalf("a code was released outside the Mac host: %+v", code)
	}
	if liveSMSCodePending(c) != 0 {
		t.Fatal("a refused claim stayed redeemable")
	}
	c.cfg.MacHost = true
	if c.ConsumeDesktopSMSCode(token) != nil || c.ConsumeDesktopSMSCode("") != nil {
		t.Fatal("a spent or unknown claim released a code")
	}
}

// Pending claims are bounded, and expired ones make room again.
func TestDesktopSMSCodeOffersAreBoundedAndExpire(t *testing.T) {
	c, events := newBareCore(t)
	c.mu.Lock()
	c.settings.OTPAutoCopy = true
	c.mu.Unlock()
	now := time.UnixMilli(1_700_000_000_000)
	item := store.DeviceSyncLiveSMS{ItemID: 5, ConversationID: 9, CodeReady: true}
	var digest [sha256.Size]byte
	for i := 0; i < desktopSMSCodeGrantLimit+4; i++ {
		c.offerDesktopSMSCode("peer", item, digest, now.UnixMilli(), now)
	}
	if n, sent := liveSMSCodePending(c), len(liveSMSCodeEvents(events())); n != desktopSMSCodeGrantLimit || sent != desktopSMSCodeGrantLimit {
		t.Fatalf("pending claims: %d with %d events, want %d", n, sent, desktopSMSCodeGrantLimit)
	}
	later := now.Add(desktopSMSCodeGrantLifetime)
	c.offerDesktopSMSCode("peer", item, digest, later.UnixMilli(), later)
	if n := liveSMSCodePending(c); n != 1 {
		t.Fatalf("expired claims stayed: %d pending", n)
	}
}

func TestDesktopSMSCodeFreshnessAndExpiry(t *testing.T) {
	now := time.UnixMilli(1_700_000_000_000)
	at := func(d time.Duration) int64 { return now.Add(d).UnixMilli() }
	for _, tc := range []struct {
		name              string
		message, observed time.Duration
		want              bool
	}{
		{"just arrived", -2 * time.Second, -time.Second, true},
		{"old message seen now", -desktopSMSCodeFreshness, -time.Second, false},
		{"fresh message from an old observation", -2 * time.Second, -desktopSMSCodeFreshness, false},
		{"message from the future", time.Minute, -time.Second, false},
		{"observation from the future", -2 * time.Second, time.Minute, false},
	} {
		if got := freshDesktopSMSCode(at(tc.message), at(tc.observed), now); got != tc.want {
			t.Errorf("%s: fresh = %v, want %v", tc.name, got, tc.want)
		}
	}

	ts := now.UnixMilli()
	for _, tc := range []struct {
		name      string
		expiresIn int
		want      time.Duration
	}{
		{"no stated validity", 0, otpDefaultExpiry},
		{"a shorter stated validity", 120, 2 * time.Minute},
		{"a longer stated validity is capped", 3600, otpDefaultExpiry},
	} {
		if got := desktopSMSCodeExpiry(ts, &otp.Code{ExpiresIn: tc.expiresIn}); got != now.Add(tc.want).UnixMilli() {
			t.Errorf("%s: expires %v after the message, want %v", tc.name, time.Duration(got-ts)*time.Millisecond, tc.want)
		}
	}
}
