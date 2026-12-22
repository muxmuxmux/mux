package api

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"

	"most/core/localmx"
	"most/core/networks"
	"most/core/store"
)

func TestAvatarBackfillCandidatesPageAndRequireExactSource(t *testing.T) {
	c, _ := newBareCore(t)
	const account = "linkedin:fixture"
	const otherAccount = "linkedin:other"
	for _, a := range []string{account, otherAccount} {
		if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: a, Kind: "chat", Network: "linkedin"}); err != nil {
			t.Fatal(err)
		}
	}
	add := func(account, origin, native string) int64 {
		t.Helper()
		ids, err := c.Store.ImportIdentities(c.ctx, account, origin, 0, []store.DirectoryEntry{
			{Network: "linkedin", NativeID: native, Name: "Fixture " + native},
		})
		if err != nil {
			t.Fatal(err)
		}
		return ids[0]
	}
	searchOnly := add(account, store.OriginSearch, "search-only")
	other := add(otherAccount, store.OriginDirectory, "other-account")
	hidden := add(account, store.OriginDirectory, "hidden")
	if _, err := c.Store.DB.Exec(`INSERT INTO most_person_mark (network,native_id,mark,ts)
		VALUES ('linkedin','hidden','hidden',1)`); err != nil {
		t.Fatal(err)
	}
	for i := range avatarPageSize + 1 {
		add(account, store.OriginDirectory, fmt.Sprintf("known-%02d", i))
	}
	if _, err := c.people.Recompute(c.ctx); err != nil {
		t.Fatal(err)
	}
	target := &bridgeTarget{network: "linkedin", accountID: account}
	first, err := c.avatarCandidates(c.ctx, target, 0, 0)
	if err != nil || len(first) != avatarPageSize {
		t.Fatalf("first page = %v, err = %v", first, err)
	}
	last := first[len(first)-1].id
	second, err := c.avatarCandidates(c.ctx, target, last, 0)
	if err != nil || len(second) != 1 || second[0].id <= last {
		t.Fatalf("second page = %v, err = %v", second, err)
	}
	for _, item := range append(first, second...) {
		if item.id == searchOnly || item.id == other || item.id == hidden {
			t.Fatalf("ineligible source in page: %+v", item)
		}
	}
}

func TestVisibleMessengerAvatarRestoreUsesProfileAndEmitsConversationChange(t *testing.T) {
	c, events := newBareCore(t)
	const account = "messenger:fixture"
	room := "!synthetic-group:most.local"
	if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: account, Kind: "chat", Network: "messenger"}); err != nil {
		t.Fatal(err)
	}
	cid, _, err := c.Store.EnsureConversation(c.ctx, room, account, "group")
	if err != nil {
		t.Fatal(err)
	}
	hash, err := c.blobs.Put([]byte("synthetic cached fixture"))
	if err != nil {
		t.Fatal(err)
	}
	uri := string(c.blobs.URI(hash))
	raw, _ := json.Marshal(map[string]string{"url": uri})
	state := &store.StateEvent{RoomID: room, Type: "m.room.avatar", Content: raw, TS: 1}
	if err := c.Store.PutState(c.ctx, state); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		n := 0
		for _, evt := range events() {
			if evt["type"] == "conversation.changed" {
				n++
			}
		}
		return n
	}
	before := count()
	c.prioritizeAvatar(c.ctx, avatarDemand{ConversationID: cid, ProfileID: "outside-fixture"})
	got, err := c.Store.GetConversation(c.ctx, cid)
	if err != nil || got.Avatar != "" || count() != before {
		t.Fatalf("out-of-scope avatar = %v, err = %v", got, err)
	}
	c.prioritizeAvatar(c.ctx, avatarDemand{ConversationID: cid, ProfileID: store.EverythingProfile})
	got, err = c.Store.GetConversation(c.ctx, cid)
	if err != nil || got.Avatar != uri || count() != before+1 {
		t.Fatalf("restored avatar = %v, err = %v, events = %d", got, err, count()-before)
	}
	c.prioritizeAvatar(c.ctx, avatarDemand{ConversationID: cid, ProfileID: store.EverythingProfile})
	if count() != before+1 {
		t.Fatal("cached avatar emitted a redundant invalidation")
	}
}

func TestIdleAvatarBackfillSkipsUnchangedCursor(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	net, err := networks.Get("linkedin")
	if err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.bridges["linkedin"] = &bridgeHandle{net: net}
	c.mu.Unlock()
	if err := c.startBridge("linkedin"); err != nil {
		t.Fatal(err)
	}
	h, err := c.bridge("linkedin")
	if err != nil {
		t.Fatal(err)
	}
	owner, err := h.br.GetUserByMXID(ctx, localmx.OwnerMXID)
	if err != nil {
		t.Fatal(err)
	}
	login, err := owner.NewLogin(ctx, &database.UserLogin{ID: "fixture-avatar"}, &bridgev2.NewLoginParams{
		LoadUserLogin: func(_ context.Context, l *bridgev2.UserLogin) error {
			l.Client = &linkedInAvatarLogin{}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	account := localmx.AccountID(h.mx.BridgeID, login.ID)
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "linkedin", BridgeID: h.mx.BridgeID, LoginID: string(login.ID)}); err != nil {
		t.Fatal(err)
	}
	ids, err := c.Store.ImportIdentities(ctx, account, store.OriginDirectory, 0, []store.DirectoryEntry{{Network: "linkedin", NativeID: "fixture-avatar-target", Name: "Fixture"}})
	if err != nil || len(ids) != 1 {
		t.Fatalf("import %d %v", len(ids), err)
	}
	if _, err := c.people.Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	var cadence avatarBackfillCadence
	var cursors []int64
	scans := 0
	for i := range 12 {
		cadence.step(time.Unix(int64(i*10), 0), true, func(after string) (string, bool) {
			scans++
			next, worked := c.backfillAvatars(ctx, after)
			if worked {
				t.Fatal("missing fixture artwork counted as progress")
			}
			if next != "" {
				var cursor avatarCursor
				if _, err := c.Store.SourceStateJSON(ctx, account, avatarCursorKey, &cursor); err != nil {
					t.Fatal(err)
				}
				cursors = append(cursors, cursor.Identity)
			}
			return next, worked
		})
	}
	if scans != 4 || len(cursors) != 2 || cursors[0] != ids[0] || cursors[1] != 0 {
		t.Fatalf("12 ticks: %d scans, cursor writes %v; want 4 scans and one visit/reset pair", scans, cursors)
	}

	room := "!synthetic-group:most.local"
	cid, _, err := c.Store.EnsureConversation(ctx, room, account, "group")
	if err != nil {
		t.Fatal(err)
	}
	hash, err := c.blobs.Put([]byte("synthetic cached artwork"))
	if err != nil {
		t.Fatal(err)
	}
	uri := string(c.blobs.URI(hash))
	content, err := json.Marshal(map[string]string{"url": uri})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.PutState(ctx, &store.StateEvent{RoomID: room, Type: "m.room.avatar", Content: content, TS: 1}); err != nil {
		t.Fatal(err)
	}
	cadence.step(time.Unix(120, 0), true, func(string) (string, bool) {
		t.Fatal("idle hold should still apply to periodic scans")
		return "", false
	})
	c.prioritizeAvatar(ctx, avatarDemand{ConversationID: cid, ProfileID: store.EverythingProfile})
	got, err := c.Store.GetConversation(ctx, cid)
	if err != nil || got == nil || got.Avatar != uri {
		t.Fatalf("visible group did not recover cached artwork during hold: %v, %v", got, err)
	}

	periodicRoom := "!synthetic-periodic-group:most.local"
	periodicID, _, err := c.Store.EnsureConversation(ctx, periodicRoom, account, "group")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.PutState(ctx, &store.StateEvent{RoomID: periodicRoom, Type: "m.room.avatar", Content: content, TS: 1}); err != nil {
		t.Fatal(err)
	}
	cadence.step(time.Unix(140, 0), true, func(after string) (string, bool) {
		next, worked := c.backfillAvatars(ctx, after)
		if !worked {
			t.Fatal("periodic recovery must count actual cached artwork as progress")
		}
		return next, worked
	})
	got, err = c.Store.GetConversation(ctx, periodicID)
	if err != nil || got == nil || got.Avatar != uri {
		t.Fatalf("periodic scan did not recover cached artwork: %v, %v", got, err)
	}
}

func TestIdleAvatarBackfillUsesAppVisibility(t *testing.T) {
	c, _ := newBareCore(t)
	if c.idleAvatarBackfill() {
		t.Fatal("missing Android device state must preserve normal cadence")
	}
	c.device.mu.Lock()
	c.device.state = &DeviceState{ScreenOn: true}
	c.device.mu.Unlock()
	if !c.idleAvatarBackfill() {
		t.Fatal("screen on alone must not count as Mux foreground")
	}
	c.github.mu.Lock()
	c.github.foreground = true
	c.github.mu.Unlock()
	if c.idleAvatarBackfill() {
		t.Fatal("Mux foreground must preserve normal cadence")
	}
	c.github.mu.Lock()
	c.github.foreground = false
	c.github.mu.Unlock()
	c.device.mu.Lock()
	c.device.state.Charging = true
	c.device.mu.Unlock()
	if c.idleAvatarBackfill() {
		t.Fatal("charging must preserve normal cadence")
	}
}

func TestAvatarBackfillCadencePreservesProgressAndForeground(t *testing.T) {
	var cadence avatarBackfillCadence
	start := time.Unix(0, 0)
	scans := 0
	scan := func(after string) (string, bool) {
		scans++
		switch scans {
		case 1:
			return "account-a", true
		case 2:
			if after != "account-a" {
				t.Fatalf("round lost account cursor: %q", after)
			}
			return "", false
		case 3:
			return "account-a", false
		default:
			return "", false
		}
	}
	cadence.step(start, true, scan)
	cadence.step(start.Add(10*time.Second), true, scan)
	cadence.step(start.Add(20*time.Second), true, scan)
	cadence.step(start.Add(30*time.Second), true, scan)
	cadence.step(start.Add(40*time.Second), true, scan)
	if scans != 4 {
		t.Fatalf("wanted full productive round and a hold after the next empty round; got %d scans", scans)
	}
	cadence.step(start.Add(50*time.Second), false, scan)
	cadence.step(start.Add(60*time.Second), false, scan)
	if scans != 6 {
		t.Fatalf("foreground or charging should immediately restore normal cadence; got %d scans", scans)
	}
}

func TestAvatarBackfillTimerWaitsThroughAnIdleHold(t *testing.T) {
	start := time.Unix(100, 0)
	var cadence avatarBackfillCadence
	scans := 0
	cadence.step(start, true, func(string) (string, bool) {
		scans++
		return "", false
	})
	if wait := cadence.nextDelay(start, start.Add(2*time.Second)); wait != 58*time.Second {
		t.Fatalf("idle timer would interrupt the existing one-minute hold in %v", wait)
	}
	if cadence.resume(true) {
		t.Fatal("a state notification while still idle canceled the hold")
	}
	retry := start.Add(time.Minute)
	cadence.step(retry, true, func(string) (string, bool) {
		scans++
		return "account-a", true
	})
	if wait := cadence.nextDelay(retry, retry.Add(2*time.Second)); wait != 8*time.Second || scans != 2 {
		t.Fatalf("productive retry did not return to regular pacing: wait %v, scans %d", wait, scans)
	}
}

func TestAvatarBackfillTimerResumesWhenForegroundOrCharging(t *testing.T) {
	start := time.Unix(100, 0)
	var cadence avatarBackfillCadence
	cadence.step(start, true, func(string) (string, bool) { return "", false })
	resumed := start.Add(15 * time.Second)
	if !cadence.resume(false) || cadence.resume(false) {
		t.Fatal("the held timer should be reset only once on leaving idle")
	}
	if wait := cadence.nextDelay(resumed, resumed); wait != 10*time.Second {
		t.Fatalf("normal cadence after leaving idle: %v", wait)
	}
}
