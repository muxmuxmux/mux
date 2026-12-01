package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"strings"

	"slices"
	"testing"
	"time"

	"most/core/graph"
	"most/core/knowledge"
	"most/core/secrets"
	"most/core/store"
)

func TestSteamAccountAndMessageCopies(t *testing.T) {
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))

	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	c, err := New(Config{DataDir: t.TempDir(), Networks: []string{"none"}, SteamAndroid: true, SecretsKey: key})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)

	const account = "steam/76561197960265770"
	const peer = "76561197960265771"
	creds := steamCredentials{AccountName: "alice-fixture", Token: "synthetic-token"}
	call(t, c, "steam.register", map[string]any{"id": account, "account": creds})
	var got steamCredentials
	if err = json.Unmarshal(call(t, c, "steam.credentials", map[string]string{"id": account}), &got); err != nil || got != creds {
		t.Fatalf("credential round trip failed: %v", err)
	}
	history := steamMessage{Peer: peer, Timestamp: 1700000000, Ordinal: 7, Text: "Hello", Backfill: true}
	var saved []*store.Item
	ingest := func(method string, message steamMessage) *store.Item {
		t.Helper()
		saved = nil
		if err := json.Unmarshal(call(t, c, method, map[string]any{"id": account, "messages": []steamMessage{message}}), &saved); err != nil ||
			len(saved) != 1 || saved[0] == nil {
			t.Fatalf("message ingestion failed: %v", err)
		}
		return saved[0]
	}
	first := ingest("steam.ingest", history)
	history.Backfill = false
	if dup := ingest("steam.ingest", history); dup.ID != first.ID {
		t.Fatal("live event duplicated history")
	}
	reply := steamMessage{Peer: peer, Timestamp: history.Timestamp, Ordinal: 8, Text: "Hi", Outgoing: true}
	sent := ingest("steam.sent", reply)
	if echo := ingest("steam.ingest", reply); echo.ID != sent.ID || !echo.FromMe {
		t.Fatal("echo duplicated sent item")
	}
	if target := call(t, c, "steam.target", map[string]int64{"conversation_id": first.ConversationID}); !json.Valid(target) ||
		string(target) != `{"id":"steam/76561197960265770","peer":"76561197960265771"}` {
		t.Fatalf("wrong target: %s", target)
	}
	if features, err := c.features(first.ConversationID); err != nil || !features.Chat || features.ReadReceipts {
		t.Fatalf("Steam text features: %+v, %v", features, err)
	}
	call(t, c, "account.remove", map[string]string{"account_id": account})
	if _, err := c.secrets.Get(steamSecretKey(account)); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("refresh token survived account removal: %v", err)
	}
}

func TestSteamRosterUpdatesGraphWithoutCreatingChats(t *testing.T) {
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))

	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	ready := make(chan struct{}, 1)
	directoryChanges := make(chan struct{}, 1)
	c, err := New(Config{DataDir: t.TempDir(), Networks: []string{"none"}, SteamAndroid: true, SecretsKey: key,
		OnEvent: func(raw []byte) {
			var evt struct{ Type string }
			if json.Unmarshal(raw, &evt) != nil {
				return
			}
			switch evt.Type {
			case "core.ready":
				ready <- struct{}{}
			case "directory.changed":
				select {
				case directoryChanges <- struct{}{}:
				default:
				}
			}
		}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("core did not become ready")
	}

	const account = "steam/76561197960265770"
	const first = "76561197960265771"
	const second = "76561197960265772"
	call(t, c, "steam.register", map[string]any{"id": account, "account": steamCredentials{"fixture", "fixture-only"}})
	roster := func(friends ...steamRosterFriend) {
		if friends == nil {
			friends = []steamRosterFriend{}
		}
		call(t, c, "steam.roster", map[string]any{"id": account, "friends": friends})
	}
	steamNodes := func() map[string]graph.NetworkNode {
		var result graph.NetworkResult
		if err := json.Unmarshal(call(t, c, "graph.network", nil), &result); err != nil {
			t.Fatal(err)
		}
		nodes := map[string]graph.NetworkNode{}
		for _, node := range result.Nodes {
			if node.SteamFriend && slices.Contains(node.Networks, "steam") {
				nodes[node.Person.Name] = node
			}
		}
		return nodes
	}
	waitFor := func(check func(map[string]graph.NetworkNode) bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			nodes := steamNodes()
			if check(nodes) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("unexpected Steam Graph nodes: %+v", nodes)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	roster(steamRosterFriend{ID: first, Name: "Alice"}, steamRosterFriend{ID: second, Name: "Bob"}, steamRosterFriend{ID: "76561197960265770", Name: "Self"})
	select {
	case <-directoryChanges:
	case <-time.After(5 * time.Second):
		t.Fatal("Steam roster change did not notify directory readers")
	}
	waitFor(func(nodes map[string]graph.NetworkNode) bool {
		return len(nodes) == 2 && nodes["Alice"].Tier == "directory" && nodes["Bob"].Tier == "directory"
	})
	steamEvidence := func() knowledge.RecordPage {
		t.Helper()
		var page knowledge.RecordPage
		if err := json.Unmarshal(call(t, c, "data.source_records", knowledge.RecordQuery{
			AccountID: account, Collection: store.SteamRosterCollection,
		}), &page); err != nil {
			t.Fatal(err)
		}
		return page
	}
	beforePresence := steamEvidence()
	roster(steamRosterFriend{ID: first, Name: "Alice", Status: "online", Game: "Fixture Game"}, steamRosterFriend{ID: second, Name: "Bob"})
	if afterPresence := steamEvidence(); beforePresence.Revision != 1 || len(beforePresence.Records) != 2 ||
		afterPresence.Revision != beforePresence.Revision || !json.Valid(call(t, c, "data.source_coverage", map[string]string{"account_id": account})) {
		t.Fatalf("session presence refreshed persistent evidence: before=%+v after=%+v", beforePresence, afterPresence)
	}
	// Cache the graph before applying an avatar as the background Android worker would.
	avatarHash := strings.Repeat("a", 40)
	roster(steamRosterFriend{ID: first, Name: "Alice", AvatarHash: avatarHash}, steamRosterFriend{ID: second, Name: "Bob"})
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	downloads := 0
	fetch := func(_ context.Context, hash string) ([]byte, error) {
		downloads++
		if hash != avatarHash {
			t.Fatalf("unexpected avatar download: %s", hash)
		}
		return photo.Bytes(), nil
	}
	refresh := func(hash string) {
		t.Helper()
		if err := c.refreshSteamAvatar(account, first, hash, fetch); err != nil {
			t.Fatal(err)
		}
	}
	refresh(avatarHash)
	waitFor(func(nodes map[string]graph.NetworkNode) bool {
		return strings.HasPrefix(nodes["Alice"].Person.Avatar, "mxc://most.local/")
	})
	refresh(avatarHash)
	roster(steamRosterFriend{ID: first, Name: "Alice", AvatarHash: "bad"}, steamRosterFriend{ID: second, Name: "Bob"})
	waitFor(func(nodes map[string]graph.NetworkNode) bool {
		return strings.HasPrefix(nodes["Alice"].Person.Avatar, "mxc://most.local/")
	})
	roster(steamRosterFriend{ID: first, Name: "Alice", AvatarHash: steamDefaultAvatar}, steamRosterFriend{ID: second, Name: "Bob"})
	refresh(avatarHash) // An older queued download cannot replace the new hash.
	refresh(steamDefaultAvatar)
	waitFor(func(nodes map[string]graph.NetworkNode) bool {
		return len(nodes) == 2 && nodes["Alice"].Person.Avatar == ""
	})
	if downloads != 1 {
		t.Fatalf("downloaded %d times", downloads)
	}

	var chats int
	if err := c.Store.DB.QueryRowContext(c.ctx, "SELECT COUNT(*) FROM most_conversation WHERE account_id = ?", account).Scan(&chats); err != nil || chats != 0 {
		t.Fatalf("directory made %d chats: %v", chats, err)
	}
	r, _ := json.Marshal(map[string]any{"method": "steam.roster", "params": map[string]any{"id": account}})
	var invalid Response
	_ = json.Unmarshal(c.Call(r), &invalid)
	if invalid.OK || len(steamNodes()) != 2 {
		t.Fatal("missing snapshot cleared the prior roster")
	}
	call(t, c, "steam.ingest", map[string]any{"id": account, "messages": []steamMessage{{
		Peer: first, Timestamp: 1700000000, Ordinal: 1, Text: "Existing chat",
	}}})
	roster(steamRosterFriend{ID: second, Name: "Bob Updated"})
	waitFor(func(nodes map[string]graph.NetworkNode) bool {
		return len(nodes) == 1 && nodes["Bob Updated"].SteamFriend
	})
	roster()
	waitFor(func(nodes map[string]graph.NetworkNode) bool { return len(nodes) == 0 })
	if conv, _, err := c.Store.ConversationIDByNativeID(c.ctx, account+"/"+first); err != nil || conv == 0 {
		t.Fatalf("chat went away with the friend relation: %v", err)
	}
}

func TestSteamIncomingFriendRequests(t *testing.T) {
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	c, err := New(Config{DataDir: t.TempDir(), Networks: []string{"none"}, SteamAndroid: true, SecretsKey: key})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)
	const account = "steam/76561197960265770"
	const requester = "76561197960265771"
	call(t, c, "steam.register", map[string]any{"id": account, "account": steamCredentials{"fixture", "fixture-only"}})
	payload := map[string]any{"id": account, "friends": []steamRosterFriend{}}
	list := func() []RequestView {
		t.Helper()
		var response struct{ Requests []RequestView }
		if err := json.Unmarshal(call(t, c, "requests.list", nil), &response); err != nil {
			t.Fatal(err)
		}
		return response.Requests
	}
	payload["incoming"] = []steamRosterFriend{{ID: requester, Name: "Alice"}, {ID: "76561197960265770", Name: "Self"}}
	call(t, c, "steam.roster", payload)
	rows := list()
	if len(rows) != 1 || rows[0].Name != "Alice" || rows[0].Kind != store.RequestFriend ||
		rows[0].Network != steamNetwork || rows[0].OpenURL == "" || rows[0].Accept != "" || rows[0].Decline != "" {
		t.Fatalf("unexpected request rows: %+v", rows)
	}
	id := rows[0].ID
	delete(payload, "incoming")
	call(t, c, "steam.roster", payload)
	if len(list()) != 1 {
		t.Fatal("an omitted request snapshot cleared the stored request")
	}
	payload["incoming"] = []steamRosterFriend{{ID: requester, Name: "Alice Updated"}}
	call(t, c, "steam.roster", payload)
	if rows := list(); len(rows) != 1 || rows[0].ID != id || rows[0].Name != "Alice Updated" {
		t.Fatalf("persona update failed: %+v", rows)
	}
	payload["incoming"] = []steamRosterFriend{}
	call(t, c, "steam.roster", payload)
	if len(list()) != 0 {
		t.Fatal("request survived an empty complete snapshot")
	}
}

func TestSteamFirstMessageTargetUsesExactAccountAndProfile(t *testing.T) {
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	c, err := New(Config{DataDir: t.TempDir(), Networks: []string{"none"}, SteamAndroid: true, SecretsKey: key})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)
	const left = "steam/76561197960265770"
	const right = "steam/76561197960265771"
	const peer = "76561197960265772"
	for _, account := range []string{left, right} {
		call(t, c, "steam.register", map[string]any{"id": account, "account": steamCredentials{"fixture", "fixture-only"}})
	}
	roster := func(account string, friends ...steamRosterFriend) {
		if friends == nil {
			friends = []steamRosterFriend{}
		}
		call(t, c, "steam.roster", map[string]any{"id": account, "friends": friends})
	}
	friend := steamRosterFriend{ID: peer, Name: "Alice", Status: "Online", Game: "Fixture Game", RichPresence: "In the lobby"}
	roster(left, friend)
	if _, err := c.people.Recompute(c.ctx); err != nil {
		t.Fatal(err)
	}
	var person, identity int64
	err = c.Store.DB.QueryRowContext(c.ctx, `SELECT pi.person_id, i.id FROM most_identity i
		JOIN most_person_identity pi ON pi.identity_id = i.id WHERE i.network = 'steam' AND i.native_id = ?`, peer).Scan(&person, &identity)
	if err != nil {
		t.Fatal(err)
	}
	var work store.Profile
	if err = json.Unmarshal(call(t, c, "profiles.create", map[string]any{"name": "Work"}), &work); err != nil {
		t.Fatal(err)
	}
	call(t, c, "profiles.set_account", map[string]any{"profile_id": work.ID, "account_id": right, "member": true})
	target := func(account, profile string) Response {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"method": "steam.friend_target", "params": map[string]any{
			"id": account, "person_id": person, "identity_id": identity, "profile_id": profile,
		}})
		var result Response
		if err := json.Unmarshal(c.Call(raw), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	if !target(left, "").OK || target(right, "").OK || target(left, work.ID).OK {
		t.Fatal("resolve ignored the account's roster or active profile")
	}
	readPlaying := func(profileID string) []steamPlayingContact {
		t.Helper()
		var playing []steamPlayingContact
		if err := json.Unmarshal(call(t, c, "steam.playing", map[string]any{"profile_id": profileID}), &playing); err != nil {
			t.Fatal(err)
		}
		return playing
	}
	if playing := readPlaying(work.ID); len(playing) != 0 {
		t.Fatalf("activity leaked from another profile: %+v", playing)
	}
	roster(right, friend)
	if !target(right, work.ID).OK {
		t.Fatal("confirmed friend unavailable on the selected account")
	}
	for _, profileID := range []string{"", work.ID} {
		if playing := readPlaying(profileID); len(playing) != 1 || playing[0].PersonID != person ||
			playing[0].Name != "Alice" || playing[0].Game != "Fixture Game" {
			t.Fatalf("incorrect strip activity: %+v", playing)
		}
	}
	readOption := func() *NewChatOption {
		t.Helper()
		var options personView
		if err := json.Unmarshal(call(t, c, "person.get", map[string]any{"person_id": person, "profile_id": work.ID}), &options); err != nil {
			t.Fatal(err)
		}
		if len(options.NewChats) != 1 || options.NewChats[0].AccountID != right {
			t.Fatalf("incorrect scoped channels: %+v", options.NewChats)
		}
		return options.NewChats[0]
	}
	if option := readOption(); !option.Available || option.SteamStatus != "Online" ||
		option.SteamGame != "Fixture Game" || !option.SteamInGame || option.SteamRichPresence != "In the lobby" {
		t.Fatalf("incorrect scoped presence: %+v", option)
	}
	roster(right, steamRosterFriend{ID: peer, Name: "Alice", Status: "Away", InGame: true})
	if option := readOption(); option.SteamStatus != "Away" || !option.SteamInGame || option.SteamGame != "" {
		t.Fatalf("unnamed game status: %+v", option)
	}
	roster(right, steamRosterFriend{ID: peer, Name: "Alice", Status: "Online"})
	if option := readOption(); option.SteamInGame || option.SteamGame != "" || option.SteamRichPresence != "" {
		t.Fatalf("stopped game stayed visible: %+v", option)
	}
	if playing := readPlaying(work.ID); len(playing) != 0 {
		t.Fatalf("stopped game stayed in the strip: %+v", playing)
	}
	roster(right, friend)
	call(t, c, "steam.state", map[string]any{"id": right, "state": "TRANSIENT_DISCONNECT"})
	if playing := readPlaying(work.ID); len(playing) != 0 {
		t.Fatalf("disconnected game stayed in the strip: %+v", playing)
	}
	call(t, c, "steam.state", map[string]any{"id": right, "state": "CONNECTED"})
	lastOnline := c.now().UnixMilli() - 60_000
	roster(right, steamRosterFriend{ID: peer, Name: "Alice", Status: "Offline", LastOnline: lastOnline,
		InGame: true, Game: "Stale game", RichPresence: "Stale presence"})
	if option := readOption(); option.SteamStatus != "Offline" || option.SteamLastOnline != lastOnline ||
		option.SteamInGame || option.SteamGame != "" || option.SteamRichPresence != "" {
		t.Fatalf("incorrect offline presence: %+v", option)
	}
	call(t, c, "steam.state", map[string]any{"id": right, "state": "TRANSIENT_DISCONNECT"})
	if option := readOption(); option.SteamStatus != "" || option.SteamLastOnline != 0 {
		t.Fatalf("disconnected presence stayed visible: %+v", option)
	}
	call(t, c, "steam.state", map[string]any{"id": right, "state": "CONNECTED"})
	roster(right, friend)
	var count int
	if err = c.Store.DB.QueryRowContext(c.ctx, "SELECT COUNT(*) FROM most_conversation WHERE account_id LIKE 'steam/%'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("target lookup created %d chats: %v", count, err)
	}
	var sent []*store.Item
	if err = json.Unmarshal(call(t, c, "steam.sent", map[string]any{"id": right, "messages": []steamMessage{{
		Peer: peer, Text: "Fixture message", Timestamp: 1700000000, Ordinal: 7, Outgoing: true,
	}}}), &sent); err != nil || len(sent) != 1 || sent[0].ConversationID == 0 {
		t.Fatalf("confirmed send did not create a conversation: %+v, %v", sent, err)
	}
	if err = c.Store.DB.QueryRowContext(c.ctx, "SELECT COUNT(*) FROM most_conversation WHERE account_id = ?", left).Scan(&count); err != nil || count != 0 {
		t.Fatalf("confirmation leaked to another Steam account: %d, %v", count, err)
	}
	roster(right)
	if target(right, work.ID).OK || !target(left, "").OK {
		t.Fatal("revocation did not respect the individual account")
	}
}
