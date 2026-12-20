//go:build goolm && !no_matrix

package api

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/localmx"
	"most/core/networks"
	"most/core/store"
)

type calendarAvatarClient struct {
	bridgev2.NetworkAPI
	read func(context.Context, networkid.UserID) *bridgev2.UserInfo
}

func (*calendarAvatarClient) IsLoggedIn() bool                                  { return true }
func (*calendarAvatarClient) Disconnect()                                       {}
func (*calendarAvatarClient) IsThisUser(context.Context, networkid.UserID) bool { return false }
func (f *calendarAvatarClient) GetUserInfo(ctx context.Context, g *bridgev2.Ghost) (*bridgev2.UserInfo, error) {
	return f.read(ctx, g.ID), nil
}

func TestCalendarAvatarLookupUsesKnownIdentityAndCurrentPermission(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	net, err := networks.Get("matrix")
	must(t, err)
	c.mu.Lock()
	c.bridges["matrix"] = &bridgeHandle{net: net}
	c.mu.Unlock()
	must(t, c.startBridge("matrix"))
	h, err := c.bridge("matrix")
	must(t, err)
	owner, err := h.br.GetUserByMXID(ctx, localmx.OwnerMXID)
	must(t, err)
	client := &calendarAvatarClient{}
	login, err := owner.NewLogin(ctx, &database.UserLogin{ID: "fixture-owner"}, &bridgev2.NewLoginParams{
		LoadUserLogin: func(_ context.Context, l *bridgev2.UserLogin) error { l.Client = client; return nil },
	})
	must(t, err)
	account := localmx.AccountID(h.mx.BridgeID, login.ID)
	other := localmx.AccountID(h.mx.BridgeID, "fixture-other")
	for _, account := range []string{account, other} {
		must(t, c.Store.UpsertAccount(ctx, &store.Account{ID: account, Network: "matrix", Kind: "chat"}))
	}
	c.noteConnected(account, true)
	c.dir.mu.Lock()
	c.dir.connectedSince[account] = time.Now().Add(-3 * time.Minute)
	c.dir.mu.Unlock()

	var photo bytes.Buffer
	must(t, jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 4, 4)), nil))
	setProfile := func(t *testing.T, profile string) { must(t, c.Store.SetPref(ctx, "", "profile.active", profile)) }
	setIncognito := func(on bool) {
		c.mu.Lock()
		c.settings.Incognito = on
		c.mu.Unlock()
	}

	for _, tc := range []struct {
		name                         string
		setUp, duringRead, duringGet func(*testing.T)
		competing, replace, unassign bool
		reads, downloads             int
	}{
		{name: "eligible", reads: 1, downloads: 1},
		{name: "competing-account", competing: true},
		{name: "profile-before", setUp: func(t *testing.T) { setProfile(t, store.EverythingProfile) }},
		{name: "incognito-before", setUp: func(t *testing.T) { setIncognito(true) }},
		{name: "profile-during", duringRead: func(t *testing.T) { setProfile(t, store.EverythingProfile) }, reads: 1},
		{name: "membership-during", unassign: true, reads: 1},
		{name: "incognito-during", duringGet: func(t *testing.T) { setIncognito(true) }, reads: 1, downloads: 1},
		{name: "avatar-changed", replace: true, reads: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer setProfile(t, store.GlobalProfile)
			defer setIncognito(false)
			profileID := store.GlobalProfile
			if tc.unassign {
				profile, err := c.Store.CreateProfile(ctx, "Work Fixture", "", "")
				must(t, err)
				profileID = profile.ID
				must(t, c.Store.SetAccountMember(ctx, profileID, account, true))
				setProfile(t, profileID)
			}
			user := networkid.UserID("@" + tc.name + ":example.com")
			mxid := string(h.mx.FormatGhostMXID(user))
			address := tc.name + "@example.com"
			ids, err := c.Store.ImportIdentities(ctx, account, store.OriginDirectory, 0, []store.DirectoryEntry{{
				Network: "matrix", NativeID: string(user), MXID: mxid, Name: "Guest Fixture", Keys: [][2]string{{"email", address}},
			}})
			must(t, err)
			if tc.competing {
				must(t, c.Store.AddIdentitySource(ctx, ids[0], other, store.OriginDirectory, "", 0))
			}
			_, err = c.people.Recompute(ctx)
			must(t, err)
			contacts, err := c.reads.CalendarParticipantContacts(ctx, profileID, []string{address})
			must(t, err)
			if contacts[address].PersonID <= 0 || contacts[address].Avatar != "" {
				t.Fatalf("fixture lacks an exact known contact without an avatar: %+v", contacts)
			}
			var reads, downloads int
			var replacement string
			client.read = func(_ context.Context, got networkid.UserID) *bridgev2.UserInfo {
				reads++
				if got != user {
					t.Errorf("provider read for %s, want %s", got, user)
				}
				if tc.duringRead != nil {
					tc.duringRead(t)
				}
				if tc.unassign {
					must(t, c.Store.SetAccountMember(ctx, profileID, account, false))
				}
				if tc.replace {
					hash, err := c.blobs.Put([]byte("newer fixture avatar"))
					must(t, err)
					replacement = string(c.blobs.URI(hash))
					must(t, c.Store.SetIdentityAvatar(ctx, ids[0], replacement))
				}
				return &bridgev2.UserInfo{Avatar: &bridgev2.Avatar{ID: "portrait-fixture", Get: func(ctx context.Context) ([]byte, error) {
					downloads++
					if tc.duringGet != nil {
						tc.duringGet(t)
					}
					return photo.Bytes(), ctx.Err()
				}}}
			}
			if tc.setUp != nil {
				tc.setUp(t)
			}
			c.prioritizeAvatar(ctx, avatarDemand{PersonID: contacts[address].PersonID,
				ProfileID: profileID, calendarProfileOnly: true})
			if reads != tc.reads || downloads != tc.downloads {
				t.Fatalf("provider reads/downloads = %d/%d, want %d/%d", reads, downloads, tc.reads, tc.downloads)
			}
			identity, err := c.Store.IdentityByMXID(ctx, mxid)
			must(t, err)
			if identity == nil {
				t.Fatal("fixture identity disappeared")
			}
			if tc.name == "eligible" {
				if !c.blobs.HasLocalAvatar(identity.Avatar) {
					t.Fatal("eligible portrait was not published as a local avatar")
				}
			} else if identity.Avatar != replacement {
				t.Fatalf("unavailable portrait replaced the current avatar: %+v", identity)
			}
		})
	}
}
