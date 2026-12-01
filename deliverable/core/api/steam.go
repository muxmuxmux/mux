package api

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"most/core/directory"
	"most/core/networks"
	"most/core/people"
	"most/core/secrets"
	"most/core/store"
)

const steamNetwork = "steam"

type steamCredentials struct {
	AccountName string `json:"account_name"`
	Token       string `json:"refresh_token"`
}

type steamRosterFriend struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	AvatarHash   string `json:"avatar_hash"`
	Status       string `json:"status"`
	Game         string `json:"game"`
	InGame       bool   `json:"in_game"`
	RichPresence string `json:"rich_presence"`
	LastOnline   int64  `json:"last_online"`
}

type steamMessage struct {
	PeerName  string `json:"peer_name"`
	Peer      string `json:"peer"`
	Timestamp int64  `json:"timestamp"`
	Ordinal   uint32 `json:"ordinal"`
	Text      string `json:"text"`
	Outgoing  bool   `json:"outgoing"`
	Backfill  bool   `json:"backfill"`
}

func steamSecretKey(id string) string { return id + "/refresh_token" }

func steamID(value string) bool {
	id, err := strconv.ParseUint(value, 10, 64)
	return err == nil && strconv.FormatUint(id, 10) == value && id>>32 == 0x01100001 && uint32(id) != 0
}

func (c *Core) steamEnabled() bool { return c.cfg.SteamAndroid && c.cfg.SecretsKey != "" }

func (c *Core) steamNetworkInfo() *NetworkInfo {
	return &NetworkInfo{ID: steamNetwork, DisplayName: "Steam", Running: true,
		Capabilities: &networks.SteamCapabilities,
		Flows:        []LoginFlow{{ID: "qr", Name: "Steam Guard QR", Description: "Approve the QR code in Steam Mobile", Recommended: true}},
	}
}

func (c *Core) handleSteam(method string, raw json.RawMessage) (any, error) {
	if !c.steamEnabled() {
		return nil, errors.New("Steam requires Android encrypted storage")
	}
	c.steamMu.Lock()
	defer c.steamMu.Unlock()
	if method == "steam.target" {
		p, err := parse[struct {
			ConversationID int64 `json:"conversation_id"`
		}](raw)
		if err != nil {
			return nil, err
		}
		conv, err := c.Store.GetConversation(c.ctx, p.ConversationID)
		if err != nil || conv == nil || conv.Network != steamNetwork {
			return nil, err
		}
		peer := strings.TrimPrefix(conv.NativeID, conv.AccountID+"/")
		if !steamID(peer) {
			return nil, errors.New("Invalid Steam conversation")
		}
		return map[string]string{"id": conv.AccountID, "peer": peer}, nil
	}
	if method == "steam.accounts" {
		return c.Store.ListAccountsByNetwork(c.ctx, steamNetwork)
	}

	p, err := parse[struct {
		ID         string               `json:"id"`
		Account    steamCredentials     `json:"account"`
		State      string               `json:"state"`
		Friends    *[]steamRosterFriend `json:"friends"`
		Incoming   *[]steamRosterFriend `json:"incoming"`
		AvatarHash string               `json:"avatar_hash"`
		Peer       string               `json:"peer"`
		PersonID   int64                `json:"person_id"`
		IdentityID int64                `json:"identity_id"`
		ProfileID  string               `json:"profile_id"`
		Messages   []steamMessage       `json:"messages"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if method == "steam.playing" {
		return c.steamPlaying(p.ProfileID)
	}
	if !strings.HasPrefix(p.ID, steamNetwork+"/") || !steamID(strings.TrimPrefix(p.ID, steamNetwork+"/")) {
		return nil, errors.New("Invalid Steam account")
	}
	if method == "steam.register" {
		return c.registerSteam(p.ID, p.Account)
	}
	account, err := c.Store.GetAccount(c.ctx, p.ID)
	if err != nil {
		return nil, err
	}
	if account == nil || account.Network != steamNetwork {
		return nil, errors.New("Steam account is unavailable")
	}

	switch method {
	case "steam.roster":
		if p.Friends == nil {
			return nil, errors.New("Steam roster must be complete")
		}
		for _, friend := range *p.Friends {
			if !steamID(friend.ID) {
				return nil, errors.New("Invalid Steam friend ID")
			}
		}
		if p.Incoming != nil {
			if err := c.replaceSteamRequests(account, *p.Incoming); err != nil {
				return nil, err
			}
		}
		return nil, c.replaceSteamRoster(account, *p.Friends)
	case "steam.friend_target":
		return c.steamFriendTarget(p.ID, p.PersonID, p.IdentityID, p.ProfileID)
	case "steam.avatar":
		return nil, c.refreshSteamAvatar(account.ID, p.Peer, p.AvatarHash, fetchSteamAvatar)
	case "steam.credentials":
		raw, err := c.secrets.Get(steamSecretKey(p.ID))
		if err != nil {
			return nil, err
		}
		var creds steamCredentials
		if err = json.Unmarshal([]byte(raw), &creds); err != nil {
			return nil, errors.New("Steam sign-in is unavailable")
		}
		return creds, nil
	case "steam.state":
		switch p.State {
		case "CONNECTING", "CONNECTED", "TRANSIENT_DISCONNECT", "BAD_CREDENTIALS":
		default:
			return nil, errors.New("Invalid Steam connection state")
		}
		if p.State != "CONNECTED" {
			c.steamPresence.Delete(p.ID)
		}
		changed, err := c.Store.SetAccountState(c.ctx, p.ID, p.State, "", "", "")
		if changed {
			c.publishAccount(p.ID)
		}
		return nil, err
	case "steam.ingest", "steam.sent":
		if method == "steam.sent" && (len(p.Messages) != 1 || !p.Messages[0].Outgoing || p.Messages[0].Backfill) {
			return nil, errors.New("Invalid Steam send confirmation")
		}
		if len(p.Messages) > 100 {
			return nil, errors.New("Steam message page is too large")
		}
		items := make([]*store.Item, 0, len(p.Messages))
		for _, message := range p.Messages {
			item, err := c.ingestSteamMessage(p.ID, message)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
			if method == "steam.sent" && item != nil {
				c.clearConversationDraft(item.ConversationID)
			}
		}
		return items, nil
	default:
		return nil, errors.New("Unknown Steam operation")
	}
}

func (c *Core) replaceSteamRequests(account *store.Account, incoming []steamRosterFriend) error {
	requests := make([]*store.StoredRequest, 0, len(incoming))
	for _, person := range incoming {
		if !steamID(person.ID) {
			return errors.New("Invalid Steam requester ID")
		}
		if account.ID == steamNetwork+"/"+person.ID {
			continue
		}
		requests = append(requests, &store.StoredRequest{
			Network: steamNetwork, Kind: store.RequestFriend, NativeID: person.ID,
			Name: strings.TrimSpace(person.Name), Context: "Friend request",
			URL: "https://steamcommunity.com/profiles/" + strings.TrimPrefix(account.ID, steamNetwork+"/") + "/friends/pending",
		})
	}
	seeded, err := c.Store.SourceState(c.ctx, account.ID, requestsSeededKey)
	if err != nil {
		return err
	}
	fresh, changed, err := c.Store.ReplaceRequests(c.ctx, account.ID, []string{store.RequestFriend}, requests, seeded == "")
	if err != nil {
		return err
	}
	if seeded == "" {
		_ = c.Store.SetSourceState(c.ctx, account.ID, requestsSeededKey, "1")
	}
	for _, request := range fresh {
		_ = c.Store.MarkRequestNotified(c.ctx, request.ID)
		c.announceRequest(storedRequestView(request), request.ScopeConversation())
	}
	if changed {
		c.publishRequestsChanged()
	}
	return nil
}

func (c *Core) replaceSteamRoster(account *store.Account, friends []steamRosterFriend) error {
	state, err := directory.LoadState(c.ctx, c.Store, account.ID, steamNetwork)
	if err != nil || state.Mode == directory.ModeOff {
		return err
	}
	entries := make([]store.DirectoryEntry, 0, len(friends))
	seen := make(map[string]bool, len(friends))
	for _, friend := range friends {
		if account.ID == steamNetwork+"/"+friend.ID || seen[friend.ID] {
			continue
		}
		seen[friend.ID] = true
		entry := store.DirectoryEntry{
			Network: steamNetwork, NativeID: friend.ID, Name: strings.TrimSpace(friend.Name), Relation: "friend",
		}
		if validSteamAvatarHash(friend.AvatarHash) {
			entry.Extra = map[string]string{"steam_avatar_expected": friend.AvatarHash}
		}
		entries = append(entries, entry)
	}
	changed, err := c.Store.ReplaceDirectorySnapshot(c.ctx, account.ID, entries)
	if changed {
		c.steamRosterDirty.Store(true)
		c.markPeopleDirty()
	}
	if err != nil {
		return err
	}
	c.updateSteamPresence(account.ID, friends)
	state.Count = len(entries)
	state.LastFull = c.now().UnixMilli()
	return state.Save(c.ctx, c.Store, account.ID)
}

func (c *Core) registerSteam(id string, creds steamCredentials) (*store.Account, error) {
	if creds.AccountName == "" || creds.Token == "" {
		return nil, errors.New("Steam sign-in returned incomplete credentials")
	}
	raw, err := json.Marshal(creds)
	if err != nil {
		return nil, err
	}
	key := steamSecretKey(id)
	old, err := c.secrets.Get(key)
	if err != nil && !errors.Is(err, secrets.ErrNotFound) {
		return nil, err
	}
	if err = c.secrets.Put(key, string(raw)); err != nil {
		return nil, err
	}
	account := &store.Account{ID: id, Kind: "chat", Network: steamNetwork,
		LoginID: strings.TrimPrefix(id, steamNetwork+"/"), RemoteName: creds.AccountName, State: "CONNECTED"}
	if err = c.Store.UpsertAccount(c.ctx, account); err != nil {
		if old != "" {
			return nil, errors.Join(err, c.secrets.Put(key, old))
		}
		return nil, errors.Join(err, c.secrets.Delete(key))
	}
	c.publishAccount(id)
	return account, nil
}

func (c *Core) ingestSteamMessage(account string, msg steamMessage) (*store.Item, error) {
	if !steamID(msg.Peer) || msg.Timestamp <= 0 || msg.Timestamp > int64(^uint32(0)) || msg.Text == "" {
		return nil, errors.New("Invalid Steam message")
	}
	ctx := c.ctx
	chat := account + "/" + msg.Peer
	native := chat + "/" + strconv.FormatInt(msg.Timestamp, 10) + "/" + strconv.FormatUint(uint64(msg.Ordinal), 10)
	if it, err := c.Store.ItemByNativeID(ctx, native); err != nil || it != nil {
		return it, err
	}
	identity, _, err := c.Store.EnsureIdentity(ctx, steamNetwork, msg.Peer, "")
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(msg.PeerName)
	if name != "" {
		if err = c.Store.SetIdentityName(ctx, identity, name); err != nil {
			return nil, err
		}
	}
	if err = c.Store.AddIdentitySource(ctx, identity, account, store.OriginChat, "", 0); err != nil {
		return nil, err
	}
	if _, err = people.Resolve(ctx, c.Store, identity); err != nil {
		return nil, err
	}
	conv, created, err := c.Store.EnsureConversation(ctx, chat, account, "dm")
	if err != nil {
		return nil, err
	}
	if err = c.Store.AddConversationIdentity(ctx, conv, identity); err != nil {
		return nil, err
	}
	if created || name != "" {
		if name == "" {
			name = "Steam friend " + msg.Peer
		}
		if err = c.Store.SetConversationTitle(ctx, conv, name); err != nil {
			return nil, err
		}
	}
	payload, err := json.Marshal(map[string]string{"msgtype": "m.text", "body": msg.Text})
	if err != nil {
		return nil, err
	}
	item := &store.Item{AccountID: account, ConversationID: conv, Kind: "message", EventType: "m.room.message",
		NativeID: native, TS: time.Unix(msg.Timestamp, 0).UnixMilli(), FromMe: msg.Outgoing, Summary: msg.Text, Payload: payload}
	if !msg.Outgoing {
		item.SenderIdentityID = &identity
	}
	inserted, err := c.Store.InsertItem(ctx, item, msg.Backfill)
	if err != nil {
		return nil, err
	}
	if !inserted {
		return c.Store.ItemByNativeID(ctx, native)
	}
	(*sink)(c).ItemAdded(ctx, item, msg.Backfill)
	c.markPeopleDirty()
	c.publish(map[string]any{"type": "hub.changed"})
	return item, nil
}
