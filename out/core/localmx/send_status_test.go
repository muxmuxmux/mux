package localmx

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mattn/go-sqlite3"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"most/core/store"
)

// pendingSends stores one pending chat send and one pending Blast attempt and returns their IDs.
func pendingSends(t *testing.T, c *Connector) (chat, blast id.EventID) {
	t.Helper()
	ctx := context.Background()
	st := c.Store
	room := RoomIDFor("whatsapp", networkid.PortalKey{ID: "alice", Receiver: "login"}).String()
	account := AccountID("whatsapp", "login")
	if err := st.UpsertAccount(ctx, &store.Account{ID: account, Network: "whatsapp", LoginID: "login", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	conv, _, err := st.EnsureConversation(ctx, room, account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	group, err := st.SaveBlastGroup(ctx, 0, 0, "Fixture", nil)
	if err != nil {
		t.Fatal(err)
	}
	dispatch, err := st.CreateSavedBlast(ctx, "Hi", []*store.BroadcastRecipient{{ConversationID: conv, Network: "whatsapp",
		Text: "Hi", FrozenAccountID: account, FrozenConversationNativeID: room}}, group, 1, "review")
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.GetBroadcast(ctx, dispatch)
	if err != nil {
		t.Fatal(err)
	}
	recipient := b.Recipients[0].ID
	if claimed, err := st.MarkRecipientSending(ctx, recipient); err != nil || !claimed {
		t.Fatalf("claim = %v, %v", claimed, err)
	}
	chat, blast = "$chat", "$blast"
	for native, sendCtx := range map[id.EventID]context.Context{
		chat:  store.WithChatSend(ctx, store.ChatSendRoute{ProfileID: "everything", NativeID: room, Network: "whatsapp"}),
		blast: store.WithBlastRecipient(ctx, recipient),
	} {
		if _, err := st.InsertItem(sendCtx, &store.Item{AccountID: account, ConversationID: conv, Kind: "message", NativeID: string(native),
			EventType: "m.room.message", FromMe: true, TS: time.Now().UnixMilli(), Summary: "Hi", SendStatus: "pending"}, false); err != nil {
			t.Fatal(err)
		}
	}
	return chat, blast
}

func sendStatusOf(t *testing.T, c *Connector, native id.EventID) string {
	t.Helper()
	it, err := c.Store.ItemByNativeID(context.Background(), string(native))
	if err != nil || it == nil {
		t.Fatalf("item %s = %v, %v", native, it, err)
	}
	return it.SendStatus
}

// A connector's error comes with bridgev2's retriable status, which schedules no retry. A chat send
// and a Blast attempt both show what it says about delivery: failed when certain, else uncertain.
func TestRetriableStatusShowsTheOutcomeOfTrackedSends(t *testing.T) {
	for want, certain := range map[string]bool{"failed": true, "uncertain": false} {
		t.Run(want, func(t *testing.T) {
			c, _ := newTestConnector(t)
			chat, blast := pendingSends(t, c)
			status := bridgev2.WrapErrorInStatus(errors.New("fictional network error")).WithIsCertain(certain)
			for _, native := range []id.EventID{chat, blast} {
				c.SendMessageStatus(context.Background(), &status, &bridgev2.MessageStatusEventInfo{SourceEventID: native})
				if got := sendStatusOf(t, c, native); got != want {
					t.Errorf("%s = %q, want %q", native, got, want)
				}
			}
		})
	}
}

// failingReads opens SQLite connections whose next query fails while armed is set.
type failingReads struct {
	dsn   string
	armed atomic.Bool
}

type failingReadConn struct {
	*sqlite3.SQLiteConn
	reads *failingReads
}

func (f *failingReads) Driver() driver.Driver { return &sqlite3.SQLiteDriver{} }

func (f *failingReads) Connect(context.Context) (driver.Conn, error) {
	conn, err := f.Driver().Open(f.dsn)
	if err != nil {
		return nil, err
	}
	return &failingReadConn{conn.(*sqlite3.SQLiteConn), f}, nil
}

func (c *failingReadConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if c.reads.armed.CompareAndSwap(true, false) {
		return nil, sqlite3.Error{Code: sqlite3.ErrBusy}
	}
	return c.SQLiteConn.QueryContext(ctx, query, args)
}

// An uncertain send stays uncertain, and so without Retry, when the database is busy at the moment
// its kind is looked up.
func TestUncertainSendStaysUncertainWhenItsLookupFails(t *testing.T) {
	ctx := context.Background()
	c, _ := newTestConnector(t)
	reads := &failingReads{dsn: "file:" + t.TempDir() + "/most.db?_foreign_keys=on&_txlock=immediate&_busy_timeout=5000"}
	db := sql.OpenDB(reads)
	t.Cleanup(func() { db.Close() })
	c.Store = store.New(db)
	if err := c.Store.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	chat, blast := pendingSends(t, c)
	for _, native := range []id.EventID{chat, blast} {
		reads.armed.Store(true)
		c.SendMessageStatus(ctx, &bridgev2.MessageStatus{Status: event.MessageStatusFail, Message: "no acknowledgement"},
			&bridgev2.MessageStatusEventInfo{SourceEventID: native})
		if reads.armed.Load() {
			t.Fatal("the lookup never ran")
		}
		if got := sendStatusOf(t, c, native); got != "uncertain" {
			t.Errorf("%s = %q, want uncertain", native, got)
		}
	}
}
