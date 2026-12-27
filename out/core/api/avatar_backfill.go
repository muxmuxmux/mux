package api

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/id"

	"most/core/directory"
	"most/core/localmx"
	"most/core/store"
)

const avatarPageSize = 8
const avatarCursorKey = "avatar/backfill"
const profileRefreshCooldown = 7 * 24 * time.Hour
const idleAvatarBackfillRetry = time.Minute
const avatarBackfillEvery = 10 * time.Second

type avatarDemand struct {
	PersonID            int64  `json:"person_id"`
	ConversationID      int64  `json:"conversation_id"`
	ProfileID           string `json:"profile_id"`
	calendarProfileOnly bool
}

type selectedAvatar struct {
	target   *bridgeTarget
	user     networkid.UserID
	photo    *bridgev2.Avatar
	queuedAt time.Time
}

type avatarCandidate struct {
	id             int64
	native, avatar string
}

type avatarCursor struct {
	Identity, Room int64
}

// Only existing, durable observations qualify. Search previews and synthetic archive or
// story authors have their own acquisition policy.
const knownAvatarIdentity = `
	i.network = ? AND p.is_self = 0
	AND EXISTS (SELECT 1 FROM most_identity_source src WHERE src.identity_id = i.id
		AND src.account_id = ? AND (src.origin IN ('chat', 'directory', 'card', 'lookup') OR (src.origin = 'search' AND src.uses > 0)))
	AND NOT EXISTS (SELECT 1 FROM most_person_mark mark
		JOIN most_identity member ON member.network = mark.network AND member.native_id = mark.native_id
		JOIN most_person_identity link ON link.identity_id = member.id
		WHERE link.person_id = p.id AND mark.mark IN ('hidden', 'blocked'))
	AND NOT EXISTS (SELECT 1 FROM most_forgotten_identity gone
		WHERE gone.network = i.network AND gone.native_id = i.native_id)`

func (c *Core) avatarCandidates(ctx context.Context, target *bridgeTarget, after, person int64) ([]avatarCandidate, error) {
	rows, err := c.Store.DB.QueryContext(ctx, `
		SELECT i.id, i.native_id, i.avatar
		FROM most_identity i JOIN most_person_identity pi ON pi.identity_id = i.id
		JOIN most_person p ON p.id = pi.person_id
		WHERE `+knownAvatarIdentity+` AND i.id > ? AND (? = 0 OR p.id = ?)
		AND (i.avatar = '' OR i.avatar LIKE 'mxc://most.local/%')
		ORDER BY i.id LIMIT ?`, target.network, target.accountID, after, person, person, avatarPageSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var candidates []avatarCandidate
	for rows.Next() {
		var item avatarCandidate
		if err := rows.Scan(&item.id, &item.native, &item.avatar); err != nil {
			return nil, err
		}
		candidates = append(candidates, item)
	}
	return candidates, rows.Err()
}

func backgroundProfilePhoto(network string) bool {
	// These connectors have a profile read that can return a portrait. LinkedIn only
	// supplies one via messages and typeahead, and Gmail has no portrait read.
	switch network {
	case "googlechat", "telegram", "slack", "matrix", "reddit", "signal", "line", "twitter":
		return true
	}
	return false
}

func (c *Core) acquireIdentityAvatar(ctx context.Context, target *bridgeTarget, item avatarCandidate, visible bool, allowed func() bool) bool {
	if c.blobs.HasLocalAvatar(item.avatar) || store.IsLinkedInArchiveIdentity(target.network, item.native) || store.IsInstagramStoryAuthor(target.network, item.native) {
		return false
	}
	login := target.login
	mx, ok := login.Bridge.Matrix.(*localmx.Connector)
	if !ok || !login.Client.IsLoggedIn() {
		return false
	}
	client := login.Client
	user := networkid.UserID(item.native)
	cached, err := login.Bridge.DB.Ghost.GetByID(ctx, user)
	if err != nil {
		return false
	}
	if cached != nil && cached.AvatarSet && c.blobs.HasLocalAvatar(string(cached.AvatarMXC)) {
		return allowed() && c.Store.RestoreIdentityAvatar(ctx, item.id, item.avatar, string(cached.AvatarMXC)) == nil
	}
	if !backgroundProfilePhoto(target.network) || !c.directoryReady(target.accountID) {
		return false
	}
	st, err := directory.LoadState(ctx, c.Store, target.accountID, target.network)
	if err != nil || st.Mode == directory.ModeOff || (!visible && st.Mode != directory.ModeWeekly) {
		return false
	}
	refresh := profileRefresh{target, user}
	if !c.profileRefreshDue(ctx, refresh, c.now()) {
		return false
	}
	// A bridge ghost and its projected identity are network-global. A background write
	// must never publish an account-specific lookup result into a multi-account identity.
	checkScope := func(ctx context.Context) bool {
		var exclusive bool
		err := c.Store.DB.QueryRowContext(ctx, `
			SELECT NOT EXISTS (SELECT 1 FROM most_identity_source other
				JOIN most_account a ON a.id = other.account_id AND a.network = i.network
				WHERE other.identity_id = i.id AND other.account_id <> ?)
			FROM most_identity i JOIN most_person_identity pi ON pi.identity_id = i.id
			JOIN most_person p ON p.id = pi.person_id WHERE i.id = ? AND i.avatar = ?
				AND (i.avatar = '' OR i.avatar LIKE 'mxc://most.local/%')
				AND `+knownAvatarIdentity, target.accountID, item.id, item.avatar, target.network, target.accountID).Scan(&exclusive)
		return err == nil && exclusive
	}
	if !allowed() || !checkScope(ctx) {
		return false
	}
	published := false
	_ = c.live().RunLookup(ctx, target, func(ctx context.Context) error {
		if !allowed() || !login.Client.IsLoggedIn() || !checkScope(ctx) || !c.claimProfileRefresh(refresh, c.now()) {
			return nil
		}
		ghost, err := login.Bridge.GetGhostByID(ctx, user)
		if err != nil {
			return err
		}
		info, err := client.GetUserInfo(ctx, ghost)
		if err != nil || info == nil || !usableSearchAvatar(info.Avatar) || ctx.Err() != nil {
			return err
		}
		photo := *info.Avatar
		current := func(ctx context.Context) bool {
			return ctx.Err() == nil && allowed() && login.Client == client && client.IsLoggedIn() && checkScope(ctx)
		}
		if !current(ctx) {
			return nil
		}
		photo.Get = func(ctx context.Context) ([]byte, error) {
			if !current(ctx) {
				return nil, context.Canceled
			}
			contents, err := info.Avatar.Get(ctx)
			if err == nil && !current(ctx) {
				return nil, context.Canceled
			}
			if err == nil && (len(contents) == 0 || len(contents) > 8<<20) {
				return nil, errors.New("invalid avatar size")
			}
			return contents, err
		}
		published = mx.ApplyProfileRefresh(ctx, ghost, &bridgev2.UserInfo{Avatar: &photo})
		if published {
			c.markPeopleDirty()
		} else {
			identity, err := c.Store.IdentityByMXID(ctx, string(mx.FormatGhostMXID(user)))
			published = err == nil && identity != nil && c.blobs.HasLocalAvatar(identity.Avatar)
		}
		return nil
	})
	return published
}

func (c *Core) restoreConversationAvatar(ctx context.Context, room *store.Conversation) {
	if room == nil || room.Avatar != "" || room.Kind == "dm" {
		return
	}
	state, err := c.Store.GetState(ctx, room.NativeID, "m.room.avatar", "")
	if err != nil || state == nil {
		return
	}
	c.projectConversationAvatar(ctx, room, state)
}

func (c *Core) projectConversationAvatar(ctx context.Context, room *store.Conversation, state *store.StateEvent) bool {
	var photo struct {
		URL string `json:"url"`
	}
	if json.Unmarshal(state.Content, &photo) != nil || !c.blobs.HasLocalAvatar(photo.URL) {
		return false
	}
	if changed, err := c.Store.ProjectConversationAvatar(ctx, room.ID, state, photo.URL, true); err == nil && changed {
		c.markPeopleDirty()
		(*sink)(c).ConversationChanged(ctx, room.ID)
		return true
	}
	return false
}

func (c *Core) acquireConversationAvatar(ctx context.Context, target *bridgeTarget, room *store.Conversation, visible bool) bool {
	if room.Kind != "group" || room.Avatar != "" {
		return false
	}
	state, err := c.Store.GetState(ctx, room.NativeID, "m.room.avatar", "")
	if err != nil {
		return false
	}
	if state != nil {
		return c.projectConversationAvatar(ctx, room, state)
	}
	bridgeID, key, ok := localmx.ParseRoomID(id.RoomID(room.NativeID))
	login := target.login
	if !ok || bridgeID != target.bridgeID || room.AccountID != target.accountID ||
		(key.Receiver != "" && key.Receiver != login.ID) {
		return false
	}
	if key.Receiver == "" {
		logins, err := login.Bridge.GetUserLoginsInPortal(ctx, key)
		if err != nil || len(logins) != 1 || logins[0] != login {
			return false
		}
	}
	cache, err := login.Bridge.DB.Portal.GetByMXID(ctx, id.RoomID(room.NativeID))
	if err != nil || cache == nil {
		return false
	}
	published := false
	publish := func(uri string) {
		if changed, err := c.Store.SaveMissingConversationAvatar(ctx, room, uri); err == nil && changed {
			published = true
			c.markPeopleDirty()
			(*sink)(c).ConversationChanged(ctx, room.ID)
		}
	}
	if cache.AvatarSet && c.blobs.HasLocalAvatar(string(cache.AvatarMXC)) {
		publish(string(cache.AvatarMXC))
		return published
	}
	// The pinned Messenger connector has no GetChatInfo for ordinary Messenger threads.
	// Matrix and Signal expose an avatar on an exact authenticated group metadata read.
	if target.network != "matrix" && target.network != "signal" {
		return false
	}
	if !c.directoryReady(target.accountID) {
		return false
	}
	st, err := directory.LoadState(ctx, c.Store, target.accountID, target.network)
	if err != nil || st.Mode == directory.ModeOff || (!visible && st.Mode != directory.ModeWeekly) {
		return false
	}
	attempt := "avatar/room/" + room.NativeID
	var last int64
	now := c.now()
	if found, err := c.Store.SourceStateJSON(ctx, target.accountID, attempt, &last); err != nil ||
		(found && now.Sub(time.UnixMilli(last)) < profileRefreshCooldown) {
		return false
	}
	_ = c.live().RunLookup(ctx, target, func(ctx context.Context) error {
		portal, err := login.Bridge.GetPortalByMXID(ctx, id.RoomID(room.NativeID))
		if err != nil || portal == nil || !login.Client.IsLoggedIn() {
			return err
		}
		if err := c.Store.SetSourceStateJSON(ctx, target.accountID, attempt, now.UnixMilli()); err != nil {
			return err
		}
		info, err := login.Client.GetChatInfo(ctx, portal)
		if err != nil || info == nil || info.Avatar == nil || info.Avatar.Remove {
			return err
		}
		photo := info.Avatar
		if c.blobs.HasLocalAvatar(string(photo.MXC)) {
			publish(string(photo.MXC))
			return nil
		}
		if !usableSearchAvatar(photo) {
			return nil
		}
		data, err := photo.Get(ctx)
		if err != nil || ctx.Err() != nil || !login.Client.IsLoggedIn() || len(data) == 0 || len(data) > 8<<20 {
			return err
		}
		hash, err := c.blobs.Put(data)
		if err == nil {
			publish(string(c.blobs.URI(hash)))
		}
		return err
	})
	return published
}

func (c *Core) queueVisibleAvatar(demand avatarDemand) {
	if c.avatarVisible == nil || (demand.PersonID <= 0 && demand.ConversationID <= 0) {
		return
	}
	select {
	case c.avatarVisible <- demand:
	default:
	}
}

func (c *Core) prioritizeAvatar(ctx context.Context, demand avatarDemand) {
	active := func() bool {
		return ctx.Err() == nil && (!demand.calendarProfileOnly ||
			!c.receiptPolicy().Incognito && c.checkCalendarReadProfile(ctx, demand.ProfileID) == nil)
	}
	if !active() {
		return
	}
	allowed, all, err := c.Store.ProfileAccounts(ctx, demand.ProfileID)
	if err != nil {
		return
	}
	if demand.ConversationID > 0 {
		room, err := c.Store.GetConversation(ctx, demand.ConversationID)
		if err == nil && room != nil && (all || allowed[room.AccountID]) {
			if target, ok := c.directoryTarget(room.AccountID).(*bridgeTarget); ok && room.Kind == "group" {
				c.acquireConversationAvatar(ctx, target, room, true)
			} else {
				c.restoreConversationAvatar(ctx, room)
			}
		}
	}
	if demand.PersonID <= 0 {
		return
	}
	for _, t := range c.directoryTargets() {
		target, ok := t.(*bridgeTarget)
		if !ok || (!all && !allowed[target.accountID]) {
			continue
		}
		canFetch := active
		if demand.calendarProfileOnly {
			canFetch = func() bool {
				if !active() {
					return false
				}
				accounts, all, err := c.reads.ProfileAccounts(ctx, demand.ProfileID)
				return err == nil && (all || accounts[target.accountID])
			}
		}
		items, _ := c.avatarCandidates(ctx, target, 0, demand.PersonID)
		for _, item := range items {
			if !active() {
				return
			}
			c.acquireIdentityAvatar(ctx, target, item, true, canFetch)
		}
	}
}

func (c *Core) backfillAvatars(ctx context.Context, nextAccount string) (string, bool) {
	for _, t := range c.directoryTargets() {
		target, ok := t.(*bridgeTarget)
		if !ok || target.accountID <= nextAccount {
			continue
		}
		var cursor avatarCursor
		if _, err := c.Store.SourceStateJSON(ctx, target.accountID, avatarCursorKey, &cursor); err != nil {
			return target.accountID, false
		}
		previous := cursor
		progress := false
		rooms, err := c.Store.ConversationsMissingAvatar(ctx, target.accountID, cursor.Room, avatarPageSize)
		if err == nil {
			if len(rooms) == 0 {
				cursor.Room = 0
			}
			for _, room := range rooms {
				if len(c.avatarSelected)+len(c.avatarVisible) > 0 || ctx.Err() != nil {
					break
				}
				progress = c.acquireConversationAvatar(ctx, target, room, false) || progress
				cursor.Room = room.ID
			}
		}
		items, err := c.avatarCandidates(ctx, target, cursor.Identity, 0)
		if err == nil {
			if len(items) == 0 {
				cursor.Identity = 0
			}
			for _, item := range items {
				if len(c.avatarSelected)+len(c.avatarVisible) > 0 || ctx.Err() != nil {
					break
				}
				progress = c.acquireIdentityAvatar(ctx, target, item, false, func() bool { return ctx.Err() == nil }) || progress
				cursor.Identity = item.id
			}
		}
		if cursor != previous {
			_ = c.Store.SetSourceStateJSON(ctx, target.accountID, avatarCursorKey, cursor)
		}
		return target.accountID, progress
	}
	return "", false
}

func (c *Core) queueSelectedAvatar(target *bridgeTarget, user networkid.UserID, photo *bridgev2.Avatar) {
	if !usableSearchAvatar(photo) {
		return
	}
	select {
	case c.avatarSelected <- selectedAvatar{target, user, photo, c.now()}:
	default:
	}
}

func (c *Core) applySelectedAvatar(selected selectedAvatar) {
	if c.now().Sub(selected.queuedAt) >= searchAvatarLifetime {
		return
	}
	current, ok := c.directoryTarget(selected.target.accountID).(*bridgeTarget)
	if !ok || current.login != selected.target.login {
		return
	}
	client := current.login.Client
	photo := *selected.photo
	photo.Get = func(ctx context.Context) ([]byte, error) {
		data, err := selected.photo.Get(ctx)
		if err != nil {
			return nil, err
		}
		latest, ok := c.directoryTarget(current.accountID).(*bridgeTarget)
		if !ok || latest.login != current.login || latest.login.Client != client {
			return nil, context.Canceled
		}
		return data, nil
	}
	c.applySearchAvatar(current, selected.user, &photo)
}

// avatarBackfillCadence limits tick-driven scans after a complete round of accounts
// yielded no usable artwork. Foreground and explicit avatar requests do not use this hold.
type avatarBackfillCadence struct {
	nextAccount string
	roundWorked bool
	retryAt     time.Time
}

func (a *avatarBackfillCadence) step(now time.Time, onBatteryInBackground bool, scan func(string) (string, bool)) {
	if onBatteryInBackground && now.Before(a.retryAt) {
		return
	}
	a.retryAt = time.Time{}
	next, worked := scan(a.nextAccount)
	a.nextAccount = next
	a.roundWorked = a.roundWorked || worked
	if next == "" {
		if onBatteryInBackground && !a.roundWorked {
			a.retryAt = now.Add(idleAvatarBackfillRetry)
		}
		a.roundWorked = false
	}
}

// nextDelay keeps the regular interval measured from the start of the scan. An
// idle hold instead waits until its absolute retry time without waking between them.
func (a *avatarBackfillCadence) nextDelay(started, now time.Time) time.Duration {
	next := a.retryAt
	if next.IsZero() {
		next = started.Add(avatarBackfillEvery)
	}
	return max(0, next.Sub(now))
}

func (a *avatarBackfillCadence) resume(idle bool) bool {
	if idle || a.retryAt.IsZero() {
		return false
	}
	a.retryAt = time.Time{}
	return true
}

func (c *Core) wakeAvatarBackfill() {
	if c.cfg.MacHost {
		return
	}
	select {
	case c.avatarWake <- struct{}{}:
	default:
	}
}

// Android supplies a device snapshot. Unknown platforms and Mac keep their usual cadence.
func (c *Core) idleAvatarBackfill() bool {
	st := c.lastDeviceState()
	return st != nil && !c.cfg.MacHost && !st.Charging && !c.appVisible()
}

func (c *Core) avatarLoop() {
	defer c.peopleWG.Done()
	timer := time.NewTimer(avatarBackfillEvery)
	defer timer.Stop()
	var backfill avatarBackfillCadence
	for {
		select {
		case <-c.ctx.Done():
			return
		case selected := <-c.avatarSelected:
			c.applySelectedAvatar(selected)
			continue
		default:
		}
		select {
		case <-c.ctx.Done():
			return
		case selected := <-c.avatarSelected:
			c.applySelectedAvatar(selected)
		case demand := <-c.avatarVisible:
			c.prioritizeAvatar(c.ctx, demand)
		case <-c.avatarWake:
			if backfill.resume(c.idleAvatarBackfill()) {
				timer.Reset(avatarBackfillEvery)
			}
		case <-timer.C:
			started := c.now()
			backfill.step(started, c.idleAvatarBackfill(), func(after string) (string, bool) {
				return c.backfillAvatars(c.ctx, after)
			})
			timer.Reset(backfill.nextDelay(started, c.now()))
		}
	}
}
