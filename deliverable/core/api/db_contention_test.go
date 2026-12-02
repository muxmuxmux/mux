package api

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mau.fi/util/dbutil"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/loginseal"
)

// TestBridgeCatchUpWritesDoNotFailLocked runs the startup catch-up against the pool openDB opens:
// one bridge backfills in back-to-back transactions while the other bridges each record their user
// portal rows through bridgev2's own query. Every write must wait its turn; none may fail with
// "database is locked". The connections' busy timeout is scaled down to keep the test short.
func TestBridgeCatchUpWritesDoNotFailLocked(t *testing.T) {
	ctx := context.Background()
	db, err := openDB(filepath.Join(t.TempDir(), "most.db"), loginseal.NewRegistry(), dbutil.NoopLogger)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const bridges, portals = 6, 40
	owner := database.User{MXID: "@owner:most.local"}
	bdbs := make([]*database.Database, bridges)
	logins := make([]*database.UserLogin, bridges)
	for b := range bdbs {
		bdb := database.New(networkid.BridgeID(fmt.Sprintf("bridge%d", b)), database.MetaTypes{}, db)
		if err = bdb.Upgrade(ctx); err != nil {
			t.Fatal(err)
		}
		user := owner
		if err = bdb.User.Insert(ctx, &user); err != nil {
			t.Fatal(err)
		}
		logins[b] = &database.UserLogin{ID: "1", UserMXID: owner.MXID, RemoteName: "Alice"}
		if err = bdb.UserLogin.Insert(ctx, logins[b]); err != nil {
			t.Fatal(err)
		}
		for p := 0; p < portals; p++ {
			if err = bdb.Portal.Insert(ctx, &database.Portal{PortalKey: networkid.PortalKey{ID: networkid.PortalID(fmt.Sprint(p))}}); err != nil {
				t.Fatal(err)
			}
		}
		bdbs[b] = bdb
	}

	// Scale the busy timeout down on every pooled connection.
	db.RawDB.SetMaxIdleConns(5)
	conns := make([]interface{ Close() error }, 0, 5)
	for i := 0; i < 5; i++ {
		c, err := db.RawDB.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = c.ExecContext(ctx, "PRAGMA busy_timeout = 100"); err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
	}
	for _, c := range conns {
		_ = c.Close()
	}

	stop := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	var locked []error
	fail := func(err error) {
		if err == nil {
			return
		}
		if !strings.Contains(err.Error(), "database is locked") {
			t.Error(err)
			return
		}
		mu.Lock()
		locked = append(locked, err)
		mu.Unlock()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		backfill := bdbs[0]
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			fail(db.DoTxn(ctx, nil, func(ctx context.Context) error {
				for p := 0; p < 5; p++ {
					up := &database.UserPortal{
						BridgeID: backfill.BridgeID, UserMXID: owner.MXID, LoginID: logins[0].ID,
						Portal: networkid.PortalKey{ID: networkid.PortalID(fmt.Sprint((i + p) % portals))},
					}
					if err := backfill.UserPortal.Put(ctx, up); err != nil {
						return err
					}
				}
				time.Sleep(10 * time.Millisecond) // converting and storing the batch
				return nil
			}))
		}
	}()
	for b := 1; b < bridges; b++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				key := networkid.PortalKey{ID: networkid.PortalID(fmt.Sprint(i % portals))}
				_, err := bdbs[b].UserPortal.GetOrCreate(ctx, logins[b], key)
				fail(err)
				time.Sleep(time.Millisecond)
			}
		}()
	}
	time.Sleep(1500 * time.Millisecond)
	close(stop)
	wg.Wait()
	if len(locked) > 0 {
		t.Fatalf("%d bridge writes failed: %v", len(locked), locked[0])
	}
}
