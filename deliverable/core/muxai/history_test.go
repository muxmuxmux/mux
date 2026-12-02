package muxai

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"

	"most/core/store"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "most.db")+"?_foreign_keys=on&_txlock=immediate&_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := store.New(db)
	if err = s.Upgrade(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestHistoryRoundTripsThroughTheStore(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	conv, err := EnsureHost(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := EnsureHost(ctx, st); again != conv {
		t.Fatal("a second conversation was created")
	}
	h := &History{Store: st, ConvID: conv}
	m := newMockAPI(t,
		reply{calls: []scriptedCall{{"c1", "mux__echo", `{"text":"ping"}`}}, model: "m1"},
		reply{text: "pong", model: "m1"})
	u := Item{ID: newID("u_"), Kind: KindUser, Trust: TrustUserInstruction, Text: "echo ping"}
	if err := h.Append(ctx, u); err != nil {
		t.Fatal(err)
	}
	res := newTurn(adapters(m)["responses"], h, &fakeRegistry{t: t}, "echo ping").Run(ctx)
	if res.Status != StatusCompleted {
		t.Fatal(res.Status, res.Err)
	}
	items, err := h.Items(ctx)
	if err != nil {
		t.Fatal(err)
	}
	kinds := ""
	for _, it := range items {
		kinds += string(it.Kind) + ","
	}
	if kinds != "user,tool_call,tool_result,assistant," {
		t.Fatalf("history %s", kinds)
	}
	if items[3].Model != "m1" || items[0].Trust != TrustUserInstruction {
		t.Fatalf("attribution lost: %+v", items[3])
	}
	c, _ := st.GetConversation(ctx, conv)
	if c.Network != Network || c.Title != Title {
		t.Fatalf("conversation %+v", c)
	}
}
