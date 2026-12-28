package bitchat

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/rs/zerolog"

	"most/core/store"
)

func newInbox(t *testing.T) *Inbox {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "most.db")+"?_foreign_keys=on&_txlock=immediate&_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	st := store.New(db)
	if err = st.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	in := &Inbox{AccountID: AccountID(PeerID{1}), Store: st}
	if err = st.UpsertAccount(ctx, &store.Account{ID: in.AccountID, Kind: "chat", Network: Network, LoginID: PeerID{1}.String()}); err != nil {
		t.Fatal(err)
	}
	return in
}

func TestAPlaceholderNicknameKeepsAKnownPeersName(t *testing.T) {
	ctx := context.Background()
	in := newInbox(t)
	named := PeerInfo{ID: PeerID{2}, Nickname: "Bob"}
	names := func(p PeerInfo) (identity, title string) {
		t.Helper()
		conv, err := in.DMConversation(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		c, err := in.Store.GetConversation(ctx, conv)
		if err != nil {
			t.Fatal(err)
		}
		id, err := in.Identity(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		ident, err := in.Store.GetIdentity(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return ident.DisplayName, c.Title
	}
	if identity, title := names(named); identity != "Bob" || title != "Bob" {
		t.Fatalf("named %q, titled %q", identity, title)
	}
	// After a restart Bob's message arrives before his announcement does.
	mesh, err := in.MeshConversation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stored, err := in.Incoming(ctx, mesh, unnamedPeer(named.ID), "P1", "hello", time.Now(), false); err != nil || !stored {
		t.Fatalf("stored %v, %v", stored, err)
	}
	if identity, title := names(unnamedPeer(named.ID)); identity != "Bob" || title != "Bob" {
		t.Fatalf("a message before the announcement renamed Bob to %q, his chat to %q", identity, title)
	}
	// A peer never announced shows its placeholder until it announces a name.
	stranger := unnamedPeer(PeerID{3})
	if identity, title := names(stranger); identity != stranger.Nickname || title != stranger.Nickname {
		t.Fatalf("a stranger is named %q, titled %q", identity, title)
	}
	if identity, title := names(PeerInfo{ID: stranger.ID, Nickname: "Carol"}); identity != "Carol" || title != "Carol" {
		t.Fatalf("after the announcement: named %q, titled %q", identity, title)
	}
}

func TestASignedPublicMessageBeforeTheAnnouncementIsKept(t *testing.T) {
	me, _ := NewIdentity(nil)
	bob, _ := NewIdentity(nil)
	rec := newRecorder()
	n := NewNode(Options{Identity: me, Nickname: "alice", Events: rec, Log: zerolog.Nop()})
	n.Start()
	defer n.Stop()
	// Bob started a private session through a relay, and his announcement has not come yet.
	n.call(func() { n.peers[bob.PeerID()] = &peer{info: unnamedPeer(bob.PeerID())} })
	send := func(text string, ts uint64, spoil bool) {
		t.Helper()
		p := &Packet{Version: 1, Type: TypeMessage, TTL: 3, Timestamp: ts, Sender: bob.PeerID(), Payload: []byte(text)}
		if err := bob.Sign(p); err != nil {
			t.Fatal(err)
		}
		if spoil {
			p.Signature[0] ^= 0xff
		}
		frame, err := p.Encode(false)
		if err != nil {
			t.Fatal(err)
		}
		n.Receive("carol", frame)
	}
	ts := uint64(time.Now().UnixMilli())
	send("hello", ts, false)
	n.Receive("carol", announceFrame(t, bob, "bob", ts+1))
	// Once his key is known, a bad signature is refused.
	send("forged", ts+2, true)
	send("again", ts+3, false)
	n.call(func() {})
	rec.snapshot(func(r *recorder) bool {
		if len(r.public) != 2 || r.public[0] != unnamedPeer(bob.PeerID()).Nickname+": hello" || r.public[1] != "bob: again" {
			t.Errorf("public messages %q", r.public)
		}
		return true
	})
}
