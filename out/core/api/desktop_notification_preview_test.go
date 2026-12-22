package api

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"most/core/devicesync"
	"most/core/store"
)

func TestDesktopNotificationPreviewProjectsOnlyCurrentScopedContent(t *testing.T) {
	now := time.Date(2031, 1, 2, 3, 4, 5, 0, time.UTC)
	c, _ := newBareCoreWith(t, func() time.Time { return now }, time.UTC)
	ctx := c.ctx
	const account = "signal:fixture"
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Network: "signal", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	id, _, err := c.Store.EnsureConversation(ctx, "!fictional", account, "group")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := c.Store.GetConversation(ctx, id)
	if err != nil || conv == nil {
		t.Fatalf("missing fixture conversation: %v", err)
	}
	conv.Title = "Fixture group"
	item := store.Item{ID: 12, AccountID: account, ConversationID: id, Kind: "message", EventType: "m.room.message",
		SenderName: "Alice", Summary: "One\n\ttwo", Payload: json.RawMessage(`{"msgtype":"m.text","body":"raw body never used directly"}`)}
	decision, membership, err := c.deliveryOf(ctx, conv, now, false)
	if err != nil || decision.Level < store.LevelSilent {
		t.Fatalf("fixture notification policy: %v", err)
	}
	preview := func(source store.Item, category string, include bool) *desktopNotificationPreview {
		return desktopMessagePreview(&source, conv, category, include)
	}
	if p := preview(item, noticeChat, true); p == nil || p.Title != "Alice · Fixture group" ||
		p.Body != "One two" {
		t.Fatalf("missing scoped preview for fictional chat: %+v", p)
	}
	permit, _ := c.grantDesktopPreview(ctx, &item, conv, membership, decision, noticeChat, true)
	if permit == nil || permit.ExpiresTS != now.Add(desktopPreviewLifetime).UnixMilli() {
		t.Fatal("missing timed permit for eligible preview")
	}
	raw, err := json.Marshal(permit)
	if err != nil || !strings.Contains(string(raw), `"version":1,"item_id":12,"conversation_id":`) ||
		strings.Contains(string(raw), "One two") || strings.Contains(string(raw), "Alice") {
		t.Fatal("the host event must carry a permit without any preview content")
	}
	wide := item
	wide.Summary = strings.Repeat("é", 800)
	if p := preview(wide, noticeChat, true); p == nil || len([]rune(p.Body)) != 240 {
		t.Fatal("body was not bounded at a Unicode character boundary")
	}
	attachment := item
	attachment.Summary = "private fixture attachment title"
	attachment.Payload = json.RawMessage(`{"msgtype":"m.file","filename":"Private file"}`)
	if p := preview(attachment, noticeChat, true); p == nil || p.Body != "File" {
		t.Fatal("attachment content should stay a plain label")
	}
	reaction := item
	reaction.Kind, reaction.RelationType = store.KindReactionActivity, "annotation"
	if p := preview(reaction, noticeChat, true); p == nil || p.Body != "New reaction" {
		t.Fatal("reaction preview should use its plain label")
	}
	mail := item
	mail.Kind, mail.Summary = "email", "Unrelated stored preview"
	mail.Payload = json.RawMessage(`{"subject":"Fixture subject","text":"Preview","from":{"name":"Alice","addr":"alice@example.com"}}`)
	if p := preview(mail, noticeEmail, true); p == nil || p.Body != "Fixture subject — Preview" {
		t.Fatal("eligible email did not use its title and snippet")
	}
	for _, unsafe := range []store.Item{
		{ID: 12, AccountID: "signal:other", ConversationID: id, Kind: "message"},
		{ID: 12, AccountID: account, ConversationID: id, Kind: "message", EventType: "m.room.message", Redacted: true},
		{ID: 12, AccountID: account, ConversationID: id, Kind: "message", EventType: "m.room.message", FromMe: true},
		{ID: 12, AccountID: account, ConversationID: id, Kind: "message", EventType: "unsupported.action"},
	} {
		unsafe.Payload, unsafe.Summary = item.Payload, item.Summary
		if preview(unsafe, noticeChat, true) != nil {
			t.Fatal("unsafe event produced a preview")
		}
	}
	if preview(item, noticeChat, false) != nil {
		t.Fatal("known sensitive content reached a preview")
	}
	if permit, outcome := c.grantDesktopPreview(ctx, &item, conv, membership, decision, noticeChat, false); permit != nil || outcome != "origin_no_safe_content" {
		t.Fatal("the native route did not classify withheld content without a permit")
	}
	held := decision
	held.Level = store.LevelSummary
	if permit, outcome := c.grantDesktopPreview(ctx, &item, conv, membership, held, noticeChat, true); permit != nil || outcome != "origin_profile" {
		t.Fatal("held content reached a preview")
	}
	if err := c.Store.SetPref(ctx, "", "profile.active", "unavailable-fixture"); err != nil {
		t.Fatal(err)
	}
	if permit, outcome := c.grantDesktopPreview(ctx, &item, conv, membership, decision, noticeChat, true); permit != nil || outcome != "origin_profile" {
		t.Fatal("out-of-scope content reached a preview")
	}
	if err := c.Store.SetPref(ctx, "", "profile.active", store.GlobalProfile); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.settings.Incognito = true
	c.mu.Unlock()
	if permit, outcome := c.grantDesktopPreview(ctx, &item, conv, membership, decision, noticeChat, true); permit != nil || outcome != "origin_incognito" {
		t.Fatal("Incognito content reached a preview")
	}
}

func TestDesktopNotificationPreviewPermitRechecksCurrentDelivery(t *testing.T) {
	now := time.Date(2031, 1, 2, 3, 4, 5, 0, time.UTC)
	var clock atomic.Int64
	clock.Store(now.UnixMilli())
	c, _ := newBareCoreWith(t, func() time.Time { return time.UnixMilli(clock.Load()) }, time.UTC)
	c.cfg.MacHost = true
	ctx := c.ctx
	const account = "signal:fixture"
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(c.Store.UpsertAccount(ctx, &store.Account{ID: account, Network: "signal", Kind: "chat"}))
	id, _, err := c.Store.EnsureConversation(ctx, "!fictional", account, "group")
	check(err)
	check(c.Store.SetConversationTitle(ctx, id, "Fixture group"))
	conv, err := c.Store.GetConversation(ctx, id)
	check(err)
	sender, _, err := c.Store.EnsureIdentity(ctx, "signal", "fixture-sender", "")
	check(err)
	check(c.Store.SetIdentityName(ctx, sender, "Alice"))
	res, err := c.Store.DB.ExecContext(ctx, "INSERT INTO most_person (display_name) VALUES ('Alice')")
	check(err)
	person, err := res.LastInsertId()
	check(err)
	_, err = c.Store.DB.ExecContext(ctx, "INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, 'auto')", person, sender)
	check(err)
	item := store.Item{NativeID: "$fixture", AccountID: account, ConversationID: id, Kind: "message",
		EventType: "m.room.message", TS: now.UnixMilli(), Summary: "One two", SenderIdentityID: &sender,
		Payload: json.RawMessage(`{"msgtype":"m.text","body":"One two"}`)}
	inserted, err := c.Store.InsertItem(ctx, &item, false)
	check(err)
	if !inserted {
		t.Fatal("fixture item was not committed")
	}
	grant := func() *desktopNotificationPermit {
		t.Helper()
		decision, membership, err := c.deliveryOf(ctx, conv, now, false)
		check(err)
		permit, _ := c.grantDesktopPreview(ctx, &item, conv, membership, decision, noticeChat, true)
		return permit
	}
	permit := func() string {
		t.Helper()
		p := grant()
		if p == nil {
			t.Fatal("eligible fixture must produce a permit")
		}
		return p.Token
	}
	setActive := func(profile string) {
		t.Helper()
		check(c.Store.SetPref(ctx, "", "profile.active", profile))
	}
	hash, err := c.blobs.Put(requestAvatarPNG(t))
	check(err)
	portrait := c.blobs.URI(hash)
	portraitPath, err := c.blobs.PathFor(portrait)
	check(err)
	check(c.Store.SetIdentityAvatar(ctx, sender, string(portrait)))
	if p := grant(); p == nil || p.AvatarHint != portraitPath {
		t.Fatal("eligible chat should provide only the exact sender's cached portrait hint")
	}
	token := permit()
	if preview := c.ConsumeDesktopNotificationPreview(token); preview == nil ||
		preview.Body != "One two" || preview.Title != "Alice · Fixture group" || preview.SenderAvatarPath != portraitPath {
		t.Fatal("the current native preview should use the committed item and its exact sender")
	}
	if c.ConsumeDesktopNotificationPreview(token) != nil {
		t.Fatal("redeemed preview replayed")
	}
	token = permit()
	check(c.Store.SetIdentityAvatar(ctx, sender, "https://example.org/fixture.png"))
	if preview := c.ConsumeDesktopNotificationPreview(token); preview == nil ||
		preview.Body != "One two" || preview.SenderAvatarPath != "" {
		t.Fatal("a replaced portrait must not accompany a valid message preview")
	}
	if p := grant(); p == nil || p.AvatarHint != "" {
		t.Fatal("a remote picture must not be fetched for a notification")
	}
	check(c.Store.SetIdentityAvatar(ctx, sender, string(portrait)))
	token = permit()
	check(c.Store.MarkPerson(ctx, person, store.MarkBlocked))
	if c.ConsumeDesktopNotificationPreview(token) != nil {
		t.Fatal("a preview queued before blocking disclosed the group message")
	}
	check(c.Store.UnmarkPerson(ctx, person, store.MarkBlocked))
	if c.ConsumeDesktopNotificationPreview(permit()) == nil {
		t.Fatal("the sender is eligible again after a new permit is minted")
	}
	token = permit()
	setActive("other-scope")
	if c.ConsumeDesktopNotificationPreview(token) != nil {
		t.Fatal("a queued preview crossed the active profile change")
	}
	setActive(store.GlobalProfile)
	if c.ConsumeDesktopNotificationPreview(token) != nil {
		t.Fatal("a denied claim must remain consumed")
	}
	token = permit()
	check(c.Store.SetShowInIncognito(ctx, conv, true))
	if c.ConsumeDesktopNotificationPreview(token) != nil {
		t.Fatal("a queued preview crossed a chat's Incognito change")
	}
	check(c.Store.SetShowInIncognito(ctx, conv, false))
	token = permit()
	c.mu.Lock()
	c.settings.Incognito = true
	c.mu.Unlock()
	if c.ConsumeDesktopNotificationPreview(token) != nil {
		t.Fatal("a queued preview crossed the global Incognito change")
	}
	c.mu.Lock()
	c.settings.Incognito = false
	c.mu.Unlock()
	token = permit()
	now = now.Add(desktopPreviewLifetime)
	clock.Store(now.UnixMilli())
	if c.ConsumeDesktopNotificationPreview(token) != nil {
		t.Fatal("expired permit disclosed an item")
	}

	held, err := c.Store.CreateProfile(ctx, "Held", "", "")
	check(err)
	loud, err := c.Store.CreateProfile(ctx, "Loud", "", "")
	check(err)
	summary := "summary"
	windows := []store.Window{{Days: []int{1, 2, 3, 4, 5, 6, 7}, Start: "09:00", End: "17:00"}}
	_, err = c.Store.UpdateProfile(ctx, held.ID, store.ProfileSettings{Schedule: &windows, Outside: &summary})
	check(err)
	check(c.Store.SetAccountMember(ctx, held.ID, account, true))
	check(c.Store.SetAccountMember(ctx, loud.ID, account, true))
	setActive(held.ID)
	decision, membership, err := c.deliveryOf(ctx, conv, now, false)
	check(err)
	if decision.ProfileID != loud.ID || !membership.In(conv, held.ID) || grant() != nil {
		t.Fatal("a loud overlapping profile authorized plaintext while the active profile held it")
	}
	setActive(loud.ID)
	token = permit()
	setActive(held.ID)
	if c.ConsumeDesktopNotificationPreview(token) != nil {
		t.Fatal("a previously loud queued preview crossed into the overlapping held profile")
	}
	setActive(store.EverythingProfile)
	if c.ConsumeDesktopNotificationPreview(permit()) == nil {
		t.Fatal("All can display an otherwise eligible exact delivery winner")
	}
	token = permit()
	off := "off"
	_, err = c.Store.UpdateProfile(ctx, loud.ID, store.ProfileSettings{Notify: &off})
	check(err)
	if c.ConsumeDesktopNotificationPreview(token) != nil {
		t.Fatal("a queued preview ignored changed winning delivery policy")
	}
}

func TestDesktopNotificationPreviewRedeemsTrackingAndGitHub(t *testing.T) {
	for _, fixture := range []struct {
		kind, network, eventType, category, payload, title, body string
	}{
		{"tracking", "tracking", "most.tracking", noticeFlights,
			`{"source":"reminder","status":"checkin","authenticated":true,"status_label":"Private location or URL"}`,
			"Flight", "Check-in is open"},
		{"tracking", "tracking", "most.tracking", noticeFlights,
			`{"source":"service","status":"delayed","authenticated":true,"text":"Private service data"}`,
			"Flight", "Delayed"},
		{"github", "github", "", noticeChat,
			`{"type":"review","review_state":"CHANGES_REQUESTED","body":"Private source text"}`,
			"Fixture thread", "Changes requested"},
	} {
		t.Run(fixture.body, func(t *testing.T) {
			c, events := newBareCore(t)
			c.cfg.MacHost = true
			ctx := c.ctx
			account := fixture.network + ":preview-fixture"
			if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Network: fixture.network, Kind: "chat"}); err != nil {
				t.Fatal(err)
			}
			id, _, err := c.Store.EnsureConversation(ctx, "notification-fixture", account, "thread")
			if err != nil {
				t.Fatal(err)
			}
			if err := c.Store.SetConversationTitle(ctx, id, "Fixture\nthread"); err != nil {
				t.Fatal(err)
			}
			if fixture.kind == "tracking" {
				if _, err := c.Store.DB.ExecContext(ctx, `INSERT INTO most_tracking(conversation_id,kind,created_ts,updated_ts) VALUES (?,'flight',1,1)`, id); err != nil {
					t.Fatal(err)
				}
			}
			item := store.Item{AccountID: account, ConversationID: id, Kind: fixture.kind, EventType: fixture.eventType,
				NativeID: "notification-source-fixture", TS: c.now().UnixMilli(), Summary: "Private item summary", Payload: json.RawMessage(fixture.payload)}
			if inserted, err := c.Store.InsertItem(ctx, &item, true); err != nil || !inserted {
				t.Fatalf("store fixture: %v", err)
			}
			(*sink)(c).ItemAdded(ctx, &item, true)
			permit := emittedDesktopPreviewPermit(t, events())
			if got := c.ConsumeDesktopNotificationPreview(permit); got == nil || got.Title != fixture.title || got.Body != fixture.body {
				t.Fatalf("wrong scoped preview for %s: %+v", fixture.kind, got)
			}
			(*sink)(c).ItemAdded(ctx, &item, true)
			permit = emittedDesktopPreviewPermit(t, events())
			if err := c.Store.SetPref(ctx, noticeScope, fixture.category, `{"enabled":false}`); err != nil {
				t.Fatal(err)
			}
			if c.ConsumeDesktopNotificationPreview(permit) != nil {
				t.Fatal("a queued preview survived notification category revocation")
			}
			if fixture.kind == "tracking" {
				item.Payload = json.RawMessage(`{"source":"email","status":"delayed","authenticated":false}`)
				conv, err := c.Store.GetConversation(ctx, id)
				if err != nil || conv == nil {
					t.Fatalf("load fixture: %v", err)
				}
				if desktopMessagePreview(&item, conv, fixture.category, true) != nil {
					t.Fatal("unverified Tracking evidence generated a preview")
				}
			}
		})
	}
}

func TestDesktopNotificationPreviewRedeemsPairedMuxMessage(t *testing.T) {
	c, events := newBareCore(t)
	c.cfg.MacHost = true
	peer := devicesync.Peer{ID: strings.Repeat("a", 64), Name: "Fixture phone", Purpose: devicesync.PurposeMessages}
	msg := devicesync.ChatMessage{ID: strings.Repeat("b", 32), Body: "Meet by the fountain", Time: c.now().UnixMilli()}
	if err := c.receiveMuxChat(c.ctx, peer, msg); err != nil {
		t.Fatal(err)
	}
	permit := emittedDesktopPreviewPermit(t, events())
	if got := c.ConsumeDesktopNotificationPreview(permit); got == nil || got.Title != peer.Name || got.Body != msg.Body {
		t.Fatalf("the paired receive did not yield a scoped normal message preview: %+v", got)
	}
	msg.ID = strings.Repeat("c", 32)
	if err := c.receiveMuxChat(c.ctx, peer, msg); err != nil {
		t.Fatal(err)
	}
	permit = emittedDesktopPreviewPermit(t, events())
	c.mu.Lock()
	c.settings.Incognito = true
	c.mu.Unlock()
	if c.ConsumeDesktopNotificationPreview(permit) != nil {
		t.Fatal("the pending paired-message preview crossed an Incognito change")
	}
}

func TestDesktopNotificationPreviewRedeemsCurrentMail(t *testing.T) {
	for _, fixture := range []struct {
		name, network, payload, title, body string
	}{
		{"ordinary mail", "gmail",
			`{"from":{"name":"Alex Example","addr":"alex@example.com"},"subject":"Garden plans","text":"I'll bring seeds.","quoted":"Earlier private note"}`,
			"Alex Example", "Garden plans — I'll bring seeds."},
		{"attachment-only mail", "imap",
			`{"from":{"addr":"documents@example.org"},"attachments":[{"name":"Private fixture name.pdf","type":"application/pdf"}],"quoted":"Earlier private note"}`,
			"documents@example.org", "Attachment"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			c, events := newBareCore(t)
			c.cfg.MacHost = true
			ctx := c.ctx
			account := fixture.network + ":mail-preview-fixture"
			if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Network: fixture.network, Kind: "email"}); err != nil {
				t.Fatal(err)
			}
			id, _, err := c.Store.EnsureConversation(ctx, "mail-preview-fixture", account, "email_thread")
			if err != nil {
				t.Fatal(err)
			}
			if err := c.Store.SetConversationTitle(ctx, id, "Earlier thread title"); err != nil {
				t.Fatal(err)
			}
			item := store.Item{AccountID: account, ConversationID: id, Kind: "email", NativeID: "mail-preview-current",
				TS: c.now().UnixMilli(), Summary: "Earlier item summary", Payload: json.RawMessage(fixture.payload)}
			if inserted, err := c.Store.InsertItem(ctx, &item, true); err != nil || !inserted {
				t.Fatalf("store fictional mail: %v", err)
			}
			(*sink)(c).ItemAdded(ctx, &item, true)
			permit := emittedDesktopPreviewPermit(t, events())
			if got := c.ConsumeDesktopNotificationPreview(permit); got == nil || got.Title != fixture.title || got.Body != fixture.body {
				t.Fatalf("unexpected native mail preview: %+v", got)
			}
			(*sink)(c).ItemAdded(ctx, &item, true)
			permit = emittedDesktopPreviewPermit(t, events())
			if err := c.Store.SetPref(ctx, noticeScope, noticeEmail, `{"enabled":false}`); err != nil {
				t.Fatal(err)
			}
			if c.ConsumeDesktopNotificationPreview(permit) != nil {
				t.Fatal("queued email preview survived notification category revocation")
			}
		})
	}
}

func emittedDesktopPreviewPermit(t *testing.T, events []map[string]any) string {
	t.Helper()
	for i := len(events) - 1; i >= 0; i-- {
		if events[i]["type"] != "item.added" {
			continue
		}
		if dto, ok := events[i]["desktop_preview"].(map[string]any); ok {
			if token, ok := dto["token"].(string); ok && token != "" {
				return token
			}
		}
		break
	}
	t.Fatal("eligible sink event had no native preview permit")
	return ""
}
