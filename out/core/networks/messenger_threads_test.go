//go:build !no_messenger

package networks

import (
	"context"
	"database/sql"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-meta/pkg/connector"
	"go.mau.fi/mautrix-meta/pkg/metadb"
	"go.mau.fi/mautrix-meta/pkg/metaid"
	"go.mau.fi/util/dbutil"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
)

func TestMessengerCommunityThreadRequiresExactMappedParent(t *testing.T) {
	ctx := context.Background()
	sqlite, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer sqlite.Close()
	sqlite.SetMaxOpenConns(1)
	wrapped, err := dbutil.NewWithDB(sqlite, "sqlite3")
	if err != nil {
		t.Fatal(err)
	}
	db := metadb.New("messenger", wrapped, zerolog.Nop())
	if err := db.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	login := &bridgev2.UserLogin{Client: &connector.MetaClient{Main: &connector.MetaConnector{DB: db}}}
	portal := &bridgev2.Portal{Portal: &database.Portal{PortalKey: networkid.PortalKey{ID: "101"}}}
	const rootID = "fixture-root"
	root := &database.Message{ID: metaid.MakeFBMessageID(rootID), Room: portal.PortalKey}
	if err := messengerExistingThread(ctx, login, portal, root); err == nil {
		t.Fatal("a missing subthread would post to the channel")
	}
	if err := db.PutThread(ctx, 101, 200, rootID); err != nil {
		t.Fatal(err)
	}
	wrong := &bridgev2.Portal{Portal: &database.Portal{PortalKey: networkid.PortalKey{ID: "102"}}}
	if err := messengerExistingThread(ctx, login, wrong, root); err == nil {
		t.Fatal("another community's subthread was accepted")
	}
	if err := messengerExistingThread(ctx, login, portal, root); err != nil {
		t.Fatalf("exact native subthread rejected: %v", err)
	}
}
