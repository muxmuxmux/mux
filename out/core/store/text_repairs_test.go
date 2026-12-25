package store

import (
	"context"
	"testing"
)

// TestTextRepairsReadEachMessageOnce: one build checks each stored message once, a new build and a
// build without a name check them all.
func TestTextRepairsReadEachMessageOnce(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if err := s.UpsertAccount(ctx, &Account{ID: "messenger:1", Kind: "chat", Network: "messenger"}); err != nil {
		t.Fatal(err)
	}
	conv, _, err := s.EnsureConversation(ctx, "!example:most.local", "messenger:1", "group")
	if err != nil {
		t.Fatal(err)
	}
	add := func(nativeID, content string) {
		t.Helper()
		if _, err := s.InsertItem(ctx, &Item{AccountID: "messenger:1", ConversationID: conv, Kind: "message", NativeID: nativeID,
			TS: 1000, EventType: "m.room.message", Summary: "Old text", Payload: []byte(content)}, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, content string
		repair        func(build string, seen *int) (int, error)
	}{
		{"cards", `{"msgtype":"m.image","com.beeper.meta.full_post_title":"A listing"}`, func(build string, seen *int) (int, error) {
			return s.RefreshCardSummaries(ctx, build, func(string, []byte) (string, bool) { *seen++; return "New text " + build, true })
		}},
		{"placeholders", `{"msgtype":"m.notice","fi.mau.whatsapp.undecryptable":true}`, func(build string, seen *int) (int, error) {
			return s.RefreshPlaceholders(ctx, build, func(string, []byte) (string, string, bool) { *seen++; return "message", "New text " + build, true })
		}},
	} {
		add("$"+c.name+"-1", c.content)
		for i, step := range []struct {
			build         string
			seen, changed int
		}{{"a", 1, 1}, {"a", 0, 0}, {"b", 1, 1}, {"", 1, 1}, {"", 1, 0}, {"b", 0, 0}, {"a", 1, 1}} {
			seen := 0
			if n, err := c.repair(step.build, &seen); err != nil || n != step.changed || seen != step.seen {
				t.Fatalf("%s step %d: changed %d, read %d, %v; want %+v", c.name, i, n, seen, err, step)
			}
		}
		add("$"+c.name+"-2", c.content)
		seen := 0
		if n, err := c.repair("a", &seen); err != nil || n != 1 || seen != 1 {
			t.Fatalf("%s: a message stored since: changed %d, read %d, %v", c.name, n, seen, err)
		}
	}
	// A repair that failed is not recorded as done.
	add("$cards-3", `{"com.beeper.meta.full_post_title":"A listing"}`)
	if _, err = s.DB.Exec(`CREATE TRIGGER refuse BEFORE UPDATE ON most_item BEGIN SELECT RAISE(ABORT, 'refused'); END`); err != nil {
		t.Fatal(err)
	}
	seen := 0
	summarize := func(string, []byte) (string, bool) { seen++; return "New text a", true }
	if _, err = s.RefreshCardSummaries(ctx, "a", summarize); err == nil {
		t.Fatal("a failed repair was not reported")
	}
	if _, err = s.DB.Exec(`DROP TRIGGER refuse`); err != nil {
		t.Fatal(err)
	}
	if n, err := s.RefreshCardSummaries(ctx, "a", summarize); err != nil || n != 1 || seen != 2 {
		t.Fatalf("after a failed repair: changed %d, read %d, %v", n, seen, err)
	}
}

// TestRefusedStickerDeletionKeepsItRecent: a deletion the network refused leaves the sticker in its
// chat, so it stays among the recent ones too.
func TestRefusedStickerDeletionKeepsItRecent(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if err := s.UpsertAccount(ctx, &Account{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"}); err != nil {
		t.Fatal(err)
	}
	conv, _, err := s.EnsureConversation(ctx, "!example:most.local", "whatsapp:1", "dm")
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range []*Item{
		{NativeID: "$sticker", EventType: "m.sticker", BlobRef: "blob"},
		{NativeID: "$deletion", EventType: "m.room.redaction", RelationType: "redaction", RelatesTo: "$sticker", FromMe: true, SendStatus: "failed"},
	} {
		it.AccountID, it.ConversationID, it.Kind, it.TS = "whatsapp:1", conv, "message", 1000
		if _, err := s.InsertItem(ctx, it, false); err != nil {
			t.Fatal(err)
		}
	}
	if items, err := s.RecentStickerItems(ctx, 10, 0); err != nil || len(items) != 1 {
		t.Fatalf("after a refused deletion: %d stickers, %v", len(items), err)
	}
	if _, err = s.DB.Exec(`UPDATE most_item SET send_status = 'sent' WHERE native_id = '$deletion'`); err != nil {
		t.Fatal(err)
	}
	if items, err := s.RecentStickerItems(ctx, 10, 0); err != nil || len(items) != 0 {
		t.Fatalf("after a deletion: %d stickers, %v", len(items), err)
	}
}
