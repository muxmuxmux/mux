//go:build goolm

package matrix

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

func TestRoomMessageEncryptionRefusesDowngrade(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"event_id":"$sent"}`))
	}))
	defer server.Close()
	cli, err := mautrix.NewClient(server.URL, "@alice:example.com", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cli.StateStore = mautrix.NewMemoryStateStore()
	c := &MatrixClient{cli: cli}
	clear, megolm, unknown := id.RoomID("!clear:example.com"), id.RoomID("!megolm:example.com"), id.RoomID("!unknown:example.com")
	if err := cli.StateStore.SetEncryptionEvent(ctx, megolm, &event.EncryptionEventContent{Algorithm: id.AlgorithmMegolmV1}); err != nil {
		t.Fatal(err)
	}
	if err := cli.StateStore.SetEncryptionEvent(ctx, unknown, &event.EncryptionEventContent{Algorithm: "example.com.future"}); err != nil {
		t.Fatal(err)
	}
	if encrypted, err := c.roomMessageEncryption(ctx, megolm); err != nil || !encrypted {
		t.Fatalf("the exact Megolm room state is missing: %v", err)
	}
	if c.RoomUsesMessageEncryption(ctx, megolm) {
		t.Fatal("saved Megolm state alone cannot confirm encryption after crypto stops")
	}
	content := &event.MessageEventContent{MsgType: event.MsgText, Body: "Fixture"}
	if _, err := c.sendRoomEvent(ctx, megolm, event.EventMessage, content, true); !errors.Is(err, errMessageCryptoUnavailable) {
		t.Fatalf("a prepared encrypted send with stopped crypto must fail closed: %v", err)
	}
	for _, test := range []struct {
		room           id.RoomID
		preparedSecure bool
	}{
		{clear, true},   // The encryption state disappeared after preparation.
		{megolm, false}, // Clear content was prepared before encryption was enabled.
		{unknown, false},
	} {
		if _, err := c.sendRoomEvent(ctx, test.room, event.EventMessage, content, test.preparedSecure); err == nil {
			t.Fatalf("unexpected send to %s (prepared secure: %v)", test.room, test.preparedSecure)
		}
	}
	if requests.Load() != 0 {
		t.Fatal("a blocked or encrypted send reached the transport in the clear")
	}
	if _, err := c.sendRoomEvent(ctx, clear, event.EventMessage, content, false); err != nil || requests.Load() != 1 {
		t.Fatalf("the original clear route is unavailable: requests %d, %v", requests.Load(), err)
	}
}
