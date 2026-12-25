package api

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"maunium.net/go/mautrix/bridgev2/networkid"

	"most/core/directory"
	"most/core/localmx"
	"most/core/networks"
	"most/core/people"
	"most/core/sources/fileimport"
	"most/core/store"
)

// Contact directories (directory.md): the directory scheduler on the core's timers, live search,
// and the requests behind the People directory and the per-account contact settings.

type dirRuntime struct {
	mu             sync.Mutex
	connectedSince map[string]time.Time
	live           *directory.Live
	search         searchOwnership
	sync           *directory.Sync
	running        atomic.Bool
	searchAvatars  map[providerAvatarKey]pendingProviderAvatar
	linkedInOpens  map[linkedInOpenKey]*linkedInOpenCheck
	// afterPass is set while a run's work after its pass is in flight (runDirectory).
	afterPass atomic.Bool
}

// livePref is the global "Search networks while typing" switch (views.md "Contact settings").
const (
	livePrefScope = "global"
	livePrefKey   = "search.networks_while_typing"
)

func (c *Core) live() *directory.Live {
	c.dir.mu.Lock()
	defer c.dir.mu.Unlock()
	if c.dir.live == nil {
		c.dir.live = &directory.Live{
			Store:    c.Store,
			Context:  c.ctx,
			Location: c.location,
			Fold:     people.Fold,
			HasLocalAvatar: func(uri string) bool {
				return c.blobs != nil && c.blobs.HasLocalAvatar(uri)
			},
			Emit: func(r directory.Result) {
				c.scoreLive(&r)
				c.publish(map[string]any{"type": "search.results", "result": r})
			},
			PersonOf: func(ctx context.Context, identityID int64) int64 {
				p, _ := people.Resolve(ctx, c.Store, identityID)
				return p
			},
		}
	}
	return c.dir.live
}

func (c *Core) dirSync() *directory.Sync {
	c.dir.mu.Lock()
	defer c.dir.mu.Unlock()
	if c.dir.sync == nil {
		c.dir.sync = &directory.Sync{
			Store:    c.Store,
			Targets:  c.schedulerTargets,
			Ready:    c.directoryReady,
			Location: c.location,
			Gate:     c.historyGate,
			// Grouping is recomputed through the store's identity hook, only when a page changed
			// something, so nothing is marked here.
		}
	}
	return c.dir.sync
}

// liveSearchOn reports whether live network search is on (on by default).
func (c *Core) liveSearchOn() bool {
	prefs, err := c.Store.Prefs(c.ctx, livePrefScope)
	return err != nil || prefs[livePrefKey] != "off"
}

// startLive starts the live part of a search, leaving out identities the local People section
// already shows. A search that found no person locally may also trigger a directory step.
// Only the profile's accounts are asked (directory.md "Live search").
//
// rail, when not nil, keeps only those accounts (the channel rail's network or account, views.md
// "Search and filters").
func (c *Core) startLive(ctx context.Context, request *ownedSearch, searchID, query string, local []*PeopleRow, profileID string, rail map[string]bool) ([]*LiveSearching, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !c.liveSearchOn() {
		return []*LiveSearching{}, nil
	}
	allowed, all, err := c.Store.ProfileAccounts(ctx, profileID)
	if err != nil {
		return nil, err
	}
	var targets []directory.Target
	for _, t := range c.directoryTargets() {
		if (all || allowed[t.AccountID()]) && (rail == nil || rail[t.AccountID()]) {
			targets = append(targets, t)
		}
	}
	exclude := map[int64]bool{}
	for _, p := range local {
		for _, ii := range p.Identities {
			exclude[ii.ID] = true
		}
	}
	return c.launchLiveSearch(ctx, request, searchID, query, targets, exclude, len(local) == 0)
}

// The ownership check and live start share the lock with cancellation. Local search and
// target selection finish before taking it.
func (c *Core) launchLiveSearch(ctx context.Context, request *ownedSearch, searchID, query string, targets []directory.Target, exclude map[int64]bool, trigger bool) ([]*LiveSearching, error) {
	if request != nil {
		s := &c.dir.search
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.current != request || ctx.Err() != nil {
			return nil, context.Canceled
		}
	}
	out := []*LiveSearching{}
	for _, p := range c.live().Start(searchID, query, targets, exclude) {
		out = append(out, &LiveSearching{Network: p.Network, AccountID: p.AccountID, Name: networkDisplayName(p.Network)})
	}
	if trigger {
		for _, t := range targets {
			c.triggerDirectory(ctx, "search", t.AccountID())
		}
	}
	return out, nil
}

// searchNetworkNow runs the explicit "Search <network> for …" tap.
func (c *Core) searchNetworkNow(searchID, accountID, query string) (any, bool, error) {
	t := c.directoryTarget(accountID)
	if t == nil {
		return nil, true, errors.New("that account isn't logged in")
	}
	ctx, cancel := context.WithTimeout(c.ctx, 45*time.Second)
	defer cancel()
	r := c.live().RunNow(ctx, searchID, t, query, nil)
	c.scoreLive(&r)
	return r, true, nil
}

// addLiveIdentity marks a live result the user picked as used (a lookup of the account) and
// returns its identity and person.
func (c *Core) addLiveIdentity(accountID, userID string) (map[string]int64, error) {
	t := c.directoryTarget(accountID)
	network := ""
	if t != nil {
		network = t.Network()
	} else if a, _ := c.Store.GetAccount(c.ctx, accountID); a != nil {
		network = a.Network
	}
	var identityID int64
	if err := c.Store.DB.QueryRowContext(c.ctx, `SELECT id FROM most_identity WHERE network = ? AND native_id = ?`, network, userID).Scan(&identityID); err != nil {
		return nil, errors.New("search again; this result is no longer known")
	}
	if err := c.Store.UseIdentity(c.ctx, identityID, accountID); err != nil {
		return nil, err
	}
	personID, err := people.Resolve(c.ctx, c.Store, identityID)
	if err != nil {
		return nil, err
	}
	c.markPeopleDirty()
	if bridge, ok := t.(*bridgeTarget); ok {
		c.queueSelectedAvatar(bridge, networkid.UserID(userID), c.takeSearchAvatar(bridge, networkid.UserID(userID)))
		go c.readPublicHandle(bridge, identityID, userID)
	}
	return map[string]int64{"identity_id": identityID, "person_id": personID}, nil
}

// runDirectory runs the due directory steps in the background, one pass at a time.
func (c *Core) runDirectory(reason string) {
	if !c.dir.running.CompareAndSwap(false, true) {
		return
	}
	go func() {
		n := c.dirSync().RunDue(c.ctx)
		// The pass is over: a step that comes due from here on starts the next run, also while
		// this one still records correspondents and reads public handles. Held until the run
		// ended, it would make the timer loop retry a due step it cannot start.
		c.dir.running.Store(false)
		if n > 0 {
			c.log.Info().Int("steps", n).Str("reason", reason).Msg("Ran contact directory steps")
			c.publish(map[string]any{"type": "directory.changed"})
			c.publishNextTimer()
		}
		if !c.dir.afterPass.CompareAndSwap(false, true) {
			return // an earlier run is still at it
		}
		defer c.dir.afterPass.Store(false)
		c.collectCorrespondents()
		c.readBackgroundPublicHandles()
	}()
}

// triggerDirectory runs a triggered step in the background (directory.md "Triggers").
func (c *Core) triggerDirectory(ctx context.Context, kind, accountID string) {
	go func() {
		if ctx.Err() != nil {
			return
		}
		if n := c.dirSync().Trigger(ctx, kind, accountID); n > 0 {
			c.log.Info().Int("steps", n).Str("trigger", kind).Msg("Ran triggered contact directory steps")
			c.publish(map[string]any{"type": "directory.changed"})
			c.publishNextTimer()
		}
	}()
}

// nextDirectoryDue is the directory scheduler's next wake time, for nextTimerDue.
func (c *Core) nextDirectoryDue() int64 {
	return c.dirSync().NextDue(c.ctx)
}

// DirectoryStatus is one account's directory, for settings and the connection doctor.
type DirectoryStatus struct {
	*directory.Status
	Name string `json:"name"`
}

func (c *Core) directoryStatuses() ([]*DirectoryStatus, error) {
	now := time.Now().In(c.location())
	out := []*DirectoryStatus{}
	for _, t := range c.directoryTargets() {
		st, err := directory.LoadState(c.ctx, c.Store, t.AccountID(), t.Network())
		if err != nil {
			return nil, err
		}
		out = append(out, &DirectoryStatus{Status: directory.StatusOf(t, st, now), Name: networkDisplayName(t.Network())})
	}
	return out, nil
}

func (c *Core) handleDirectory(method string, params json.RawMessage) (result any, ok bool, err error) {
	ok = true
	switch method {
	case "directory.status":
		res, err := c.directoryStatuses()
		return res, ok, err

	case "directory.set_mode":
		p, err := parse[struct {
			AccountID string `json:"account_id"`
			Mode      string `json:"mode"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		if p.Mode != directory.ModeOff && p.Mode != directory.ModeOnDemand && p.Mode != directory.ModeWeekly {
			return nil, ok, errors.New("mode must be off, on_demand or weekly")
		}
		t := c.directoryTarget(p.AccountID)
		if t == nil {
			return nil, ok, errors.New("that account isn't logged in")
		}
		if _, err = directory.SetMode(c.ctx, c.Store, t, p.Mode); err != nil {
			return nil, ok, err
		}
		c.publishNextTimer()
		c.publish(map[string]any{"type": "directory.changed"})
		return map[string]bool{"ok": true}, ok, nil

	case "directory.remove":
		p, err := parse[struct {
			AccountID string `json:"account_id"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		n, err := c.Store.RemoveAccountSources(c.ctx, p.AccountID, store.OriginDirectory, store.OriginSearch)
		if err == nil {
			c.markPeopleDirty()
			c.publish(map[string]any{"type": "directory.changed"})
		}
		return map[string]int{"removed": n}, ok, err

	case "directory.trigger":
		p, err := parse[struct {
			Kind      string `json:"kind"`
			AccountID string `json:"account_id"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		c.triggerDirectory(c.ctx, p.Kind, p.AccountID)
		return map[string]bool{"ok": true}, ok, nil

	case "directory.prioritize_avatar":
		p, err := parse[avatarDemand](params)
		if err != nil {
			return nil, ok, err
		}
		c.queueVisibleAvatar(p)
		return map[string]bool{"ok": true}, ok, nil

	case "directory.refresh_person":
		p, err := parse[struct {
			PersonID  int64  `json:"person_id"`
			ProfileID string `json:"profile_id"`
			AccountID string `json:"account_id"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		go c.refreshPerson(p.PersonID, p.ProfileID, p.AccountID)
		return map[string]bool{"ok": true}, ok, nil

	case "directory.facebook_profile_preview":
		p, err := parse[struct {
			AccountID string `json:"account_id"`
			FD        int    `json:"fd"`
			Path      string `json:"path"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		result, err := c.previewFacebookOwner(p.AccountID, p.FD, p.Path)
		return result, ok, err
	case "directory.facebook_profile":
		p, err := parse[struct {
			AccountID string `json:"account_id"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		profile, err := c.Store.FacebookArchiveProfile(c.ctx, p.AccountID)
		return struct {
			Profile *store.FacebookArchiveProfile `json:"profile,omitempty"`
		}{profile}, ok, err

	case "directory.import":
		p, err := parse[struct {
			AccountID           string `json:"account_id"`
			FD                  int    `json:"fd"`
			Path                string `json:"path"`
			ArchiveKey          string `json:"archive_key"`
			KeepWaiting         bool   `json:"keep_waiting"`
			Incremental         bool   `json:"incremental"`
			IncludeOwnerProfile bool   `json:"include_owner_profile"`
			OwnerProfileDigest  string `json:"owner_profile_digest"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		kind, err := c.fileImportKind(p.AccountID)
		if err != nil {
			return nil, ok, err
		}
		if p.AccountID == legacyFileImportID(kind) {
			return nil, ok, errors.New("Pick a LinkedIn or Messenger account for this import")
		}
		if (p.ArchiveKey != "" || p.KeepWaiting) && kind != fileimport.LinkedIn {
			return nil, ok, errors.New("An archive key requires a LinkedIn account")
		}
		if p.Incremental && kind != fileimport.Facebook && kind != fileimport.Instagram {
			return nil, ok, errors.New("Pick a Facebook or Instagram account for this monthly archive")
		}
		if (p.IncludeOwnerProfile || p.OwnerProfileDigest != "") && (kind != fileimport.Facebook || !p.IncludeOwnerProfile) {
			return nil, ok, errors.New("Review the Facebook profile before saving it")
		}

		file, err := openImport(p.FD, p.Path, "directory-export")
		if err != nil {
			return nil, ok, err
		}
		defer file.Close()
		if kind == fileimport.LinkedIn {
			res, err := c.importLinkedInArchive(p.AccountID, file, p.ArchiveKey, p.KeepWaiting)
			return res, ok, err
		}
		if p.FD > 0 && (kind == fileimport.Facebook || kind == fileimport.Instagram) {
			seekable, stageErr := stageMetaPickerStream(c.ctx, file, c.cfg.CacheDir, maxMetaPickerStream, metaPickerIdle)
			if stageErr != nil {
				return nil, ok, stageErr
			}
			if seekable != file {
				defer seekable.Close()
				file = seekable
			}
		}
		if p.IncludeOwnerProfile {
			res, err := c.applyReviewedFacebookOwner(file, p.AccountID, p.OwnerProfileDigest, p.Incremental)
			return res, ok, err
		}

		records, err := fileimport.Read(file, kind)
		if err != nil {
			stage, section, class := fileimport.Classify(err)
			c.log.Info().Str("stage", "file_parse_result").Str("kind", kind).Str("parse_stage", stage).
				Str("section", section).Str("error_class", class).Msg("Provider archive")
			// Classified failures have fixed messages. Others can contain field contents.
			var failure *fileimport.Failure
			if errors.As(err, &failure) && class != fileimport.ClassRead {
				return nil, ok, err
			}
			if kind == fileimport.Instagram {
				return nil, ok, errors.New("Couldn't read this export. Pick an Instagram ZIP containing Followers and following in JSON")
			}
			return nil, ok, errors.New("Couldn't read this export. Pick the provider's ZIP or the extracted connections or friends file")
		}
		entries, err := fileimport.DirectoryEntries(kind, p.AccountID, records)
		if err != nil {
			return nil, ok, err
		}
		apply := c.Store.ReplaceFileImport
		if p.Incremental {
			apply = c.Store.MergeMetaFileImport
		}
		res, err := apply(c.ctx, p.AccountID, entries)
		if err != nil {
			return nil, ok, err
		}
		c.fileImportChanged(p.AccountID)
		// The standard last step of an import (data-exports.md "Matching after an import").
		if match, merr := c.matchImport(p.AccountID); merr == nil {
			res.Match = &match
		}
		return res, ok, nil

	case "directory.linkedin_archive_imported":
		p, err := parse[struct {
			AccountID  string `json:"account_id"`
			ArchiveKey string `json:"archive_key"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		imported, err := c.Store.LinkedInArchiveImported(c.ctx, p.AccountID, p.ArchiveKey)
		return map[string]bool{"imported": imported}, ok, err

	case "directory.archive_collection.resolve", "directory.archive_collection.bind":
		p, err := parse[metaArchiveBinding](params)
		if err != nil {
			return nil, ok, err
		}
		result, err := c.resolveMetaArchiveBinding(p, method == "directory.archive_collection.bind")
		return result, ok, err

	case "directory.archive_collection":
		p, err := parse[struct {
			AccountID      string `json:"account_id"`
			ArchiveKey     string `json:"archive_key"`
			ManifestDigest string `json:"manifest_digest"`
			PartCount      int    `json:"part_count"`
			ReadOnly       bool   `json:"read_only"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		if p.ReadOnly {
			row, err := c.Store.InspectMetaArchiveCollection(c.ctx, p.AccountID, p.ArchiveKey, p.ManifestDigest, p.PartCount)
			return row, ok, err
		}
		c.metaArchiveWork.commit.Lock()
		row, err := c.Store.MetaArchiveCollection(c.ctx, p.AccountID, p.ArchiveKey, p.ManifestDigest, p.PartCount)
		c.metaArchiveWork.commit.Unlock()
		if err == nil {
			c.fileExportStatusChanged(p.AccountID)
		}
		return row, ok, err

	case "directory.import_ready_archive":
		p, err := parse[providerArchiveRequest](params)
		if err != nil {
			return nil, ok, err
		}
		result, err := c.importProviderArchive(p)
		return result, ok, err

	case "directory.verify_export_profile":
		p, err := parse[struct {
			AccountID string `json:"account_id"`
			Profile   string `json:"profile"`
			Cookie    string `json:"cookie"`
			UserAgent string `json:"user_agent"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		verified := false
		if p.Cookie != "" {
			verified = c.verifyLinkedInExportProfile(p.AccountID, p.Cookie, p.UserAgent)
		} else {
			verified = c.verifyMetaExportProfile(p.AccountID, p.Profile)
		}
		return map[string]bool{"verified": verified}, ok, nil

	case "directory.archive_history", "directory.archive_observation":
		p, err := parse[struct {
			AccountID string                   `json:"account_id"`
			Archive   store.FileArchiveHistory `json:"archive"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		if _, err = c.fileImportKind(p.AccountID); err != nil {
			return nil, ok, err
		}
		if method == "directory.archive_observation" {
			err = c.Store.ObserveFileArchive(c.ctx, p.AccountID, p.Archive)
			if err == nil {
				c.fileExportStatusChanged(p.AccountID)
			}
			return nil, ok, err
		}
		history, err := c.Store.FileArchiveHistory(c.ctx, p.AccountID)
		return history, ok, err

	case "directory.accept_export", "directory.set_export_state":
		p, err := parse[struct {
			AccountID     string                `json:"account_id"`
			State         store.FileExportState `json:"state"`
			ArchiveKey    string                `json:"archive_key"`
			Detail        string                `json:"detail"`
			ConnectedOnly bool                  `json:"connected_only"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		var status store.FileImportStatus
		if method == "directory.accept_export" {
			if p.ConnectedOnly {
				status, err = c.Store.ConnectFileExport(c.ctx, p.AccountID)
			} else {
				status, err = c.Store.AcceptFileExport(c.ctx, p.AccountID)
			}
		} else {
			status, err = c.Store.SetFileExportProgress(c.ctx, p.AccountID, p.State, p.ArchiveKey, p.Detail)
		}
		if err == nil {
			c.fileExportStatusChanged(p.AccountID)
		}
		return status, ok, err

	case "directory.set_export_folder_issue":
		p, err := parse[struct {
			AccountID string                      `json:"account_id"`
			Issue     store.FileExportFolderIssue `json:"issue"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		status, changed, err := c.Store.SetFileExportFolderIssue(c.ctx, p.AccountID, p.Issue)
		if err == nil && changed {
			c.fileExportStatusChanged(p.AccountID)
		}
		return status, ok, err

	case "directory.waiting_exports":
		offers, err := c.Store.ActiveFileExports(c.ctx)
		waiting := make([]store.FileExportAccount, 0, len(offers))
		for _, e := range offers {
			if e.State == store.FileExportWaiting && e.Issue == "" {
				waiting = append(waiting, e)
			}
		}
		return waiting, ok, err

	case "directory.linkedin_export_pickups":
		pickups, err := c.Store.LinkedInExportPickups(c.ctx)
		return pickups, ok, err

	case "directory.linkedin_archive":
		p, err := parse[struct {
			AccountID    string `json:"account_id"`
			Kind         string `json:"kind"`
			Offset       int    `json:"offset"`
			Conversation string `json:"conversation"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		rows, err := c.Store.LinkedInArchivePage(c.ctx, p.AccountID, p.Kind, p.Conversation, p.Offset)
		return rows, ok, err

	case "directory.linkedin_chat_archive":
		p, err := parse[struct {
			ConversationID int64 `json:"conversation_id"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		info, err := c.linkedInChatArchive(c.ctx, p.ConversationID)
		return info, ok, err

	case "directory.import_status", "directory.remove_import":
		p, err := parse[struct {
			AccountID string `json:"account_id"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		kind, err := c.fileImportKind(p.AccountID)
		if err != nil {
			return nil, ok, err
		}
		id := store.FileImportAccountID(p.AccountID)
		if p.AccountID == legacyFileImportID(kind) {
			id = p.AccountID
		}
		if method == "directory.import_status" {
			res, err := c.Store.FileImportStatus(c.ctx, id)
			return res, ok, err
		}
		res, err := c.Store.ReplaceFileImport(c.ctx, p.AccountID, nil)
		if err == nil {
			if id == p.AccountID {
				c.publish(map[string]any{"type": "account.removed", "account_id": id})
			}
			c.fileImportChanged(p.AccountID)
		}
		return res, ok, err

	case "directory.live":
		return map[string]bool{"on": c.liveSearchOn()}, ok, nil

	case "directory.set_live":
		p, err := parse[struct {
			On bool `json:"on"`
		}](params)
		if err != nil {
			return nil, ok, err
		}
		v := "on"
		if !p.On {
			v = "off"
		}
		return map[string]bool{"on": p.On}, ok, c.Store.SetPref(c.ctx, livePrefScope, livePrefKey, v)
	}
	return nil, false, nil
}

func (c *Core) fileImportKind(accountID string) (string, error) {
	a, err := c.Store.GetAccount(c.ctx, accountID)
	if err != nil {
		return "", err
	}
	if a != nil {
		switch a.Network {
		case "linkedin", store.LinkedInExportNetwork:
			return fileimport.LinkedIn, nil
		case "messenger", store.FacebookExportNetwork:
			return fileimport.Facebook, nil
		case "instagram":
			return fileimport.Instagram, nil
		}
	}
	return "", errors.New("This account does not support file imports")
}

func legacyFileImportID(kind string) string {
	if kind == fileimport.LinkedIn {
		return store.LinkedInExportNetwork + ":device"
	}
	network, _, _ := fileimport.NetworkOf(kind)
	return network + ":device"
}

func (c *Core) fileImportChanged(accountID string) {
	c.markPeopleDirty()
	if c.graph != nil {
		c.graph.MainChanged()
		c.graphChanged()
	}
	c.fileExportStatusChanged(accountID)
}

func (c *Core) fileExportStatusChanged(accountID string) {
	c.publish(map[string]any{"type": "directory.import_changed", "account_id": accountID})
	c.publishAccount(accountID)
}

type profileRefresh struct {
	target *bridgeTarget
	userID networkid.UserID
}

// profileRefreshes selects exact login and identity pairs with provenance in the active profile.
func (c *Core) profileRefreshes(personID int64, profileID, accountID string, targets []directory.Target) []profileRefresh {
	allowed, all, err := c.Store.ProfileAccounts(c.ctx, profileID)
	if err != nil {
		return nil
	}
	person, err := c.people.Person(c.ctx, personID)
	if err != nil || person == nil {
		return nil
	}
	byAccount := make(map[string]*bridgeTarget)
	for _, candidate := range targets {
		if target, ok := candidate.(*bridgeTarget); ok && (accountID == "" || target.accountID == accountID) &&
			(all || allowed[target.accountID]) {
			byAccount[target.accountID] = target
		}
	}
	var refreshes []profileRefresh
	for _, identity := range person.Identities {
		if store.IsInstagramStoryAuthor(identity.Network, identity.NativeID) || store.IsLinkedInArchiveIdentity(identity.Network, identity.NativeID) {
			continue
		}
		seen := make(map[string]bool)
		for _, source := range identity.Sources {
			target := byAccount[source.AccountID]
			if target == nil || target.network != identity.Network || seen[target.accountID] {
				continue
			}
			seen[target.accountID] = true
			refreshes = append(refreshes, profileRefresh{target, networkid.UserID(identity.NativeID)})
		}
	}
	return refreshes
}

func (c *Core) refreshPerson(personID int64, profileID, accountID string) {
	c.refreshPersonWhile(c.ctx, personID, profileID, accountID, 30*time.Second, func() bool { return c.ctx.Err() == nil })
}

func (c *Core) refreshPersonWhile(ctx context.Context, personID int64, profileID, accountID string, stepTimeout time.Duration, allowed func() bool) {
	for _, refresh := range c.profileRefreshes(personID, profileID, accountID, c.directoryTargets()) {
		if !allowed() {
			return
		}
		login := refresh.target.login
		if login.Client == nil || !login.Client.IsLoggedIn() || refresh.target.network == "linkedin" {
			// The pinned LinkedIn connector gets live profiles from messages and search results.
			continue
		}
		ghost, err := login.Bridge.GetGhostByID(ctx, refresh.userID)
		if err != nil || ghost == nil || !c.claimProfileRefresh(refresh, time.Now()) || !allowed() {
			continue
		}
		client := login.Client
		step, cancel := context.WithTimeout(ctx, stepTimeout)
		info, err := client.GetUserInfo(step, ghost)
		if err == nil && info != nil && client == login.Client && allowed() && c.profileRefreshStillOwned(ctx, personID, profileID, refresh) {
			if mx, ok := login.Bridge.Matrix.(*localmx.Connector); ok && refresh.target.network == "googlechat" {
				c.recordGoogleChatProfile(step, personID, refresh, info)
				if mx.ApplyProfileRefresh(step, ghost, info) {
					c.markPeopleDirty()
				}
			} else {
				ghost.UpdateInfo(step, info)
			}
		}
		cancel()
	}
}

func (c *Core) profileRefreshStillOwned(ctx context.Context, personID int64, profile string, refresh profileRefresh) bool {
	allowed, all, err := c.reads.ProfileAccounts(ctx, profile)
	if err != nil || !all && !allowed[refresh.target.accountID] {
		return false
	}
	person, err := c.people.Person(ctx, personID)
	if err != nil || person == nil || refresh.target.login.Client == nil || !refresh.target.login.Client.IsLoggedIn() {
		return false
	}
	for _, identity := range person.Identities {
		if identity.Network == refresh.target.network && identity.NativeID == string(refresh.userID) &&
			slices.ContainsFunc(identity.Sources, func(source *store.IdentitySource) bool { return source.AccountID == refresh.target.accountID }) {
			return true
		}
	}
	return false
}

// Claim before fetching so concurrent profile opens follow the same per-account cooldown.
func (c *Core) claimProfileRefresh(refresh profileRefresh, now time.Time) bool {
	c.dir.mu.Lock()
	defer c.dir.mu.Unlock()
	if !c.profileRefreshDue(c.ctx, refresh, now) {
		return false
	}
	return c.Store.SetSourceStateJSON(c.ctx, refresh.target.accountID, "refresh/"+string(refresh.userID), now.UnixMilli()) == nil
}

func (c *Core) profileRefreshDue(ctx context.Context, refresh profileRefresh, now time.Time) bool {
	var last int64
	found, err := c.Store.SourceStateJSON(ctx, refresh.target.accountID, "refresh/"+string(refresh.userID), &last)
	return err == nil && (!found || now.Sub(time.UnixMilli(last)) >= profileRefreshCooldown)
}

// publicHandleKey is the per-account source state that records a member whose public handle was
// already read, so it is never requested again (data-exports.md "File imports").
func publicHandleKey(userID string) string { return "public-handle/" + userID }

// readPublicHandle reads the public handle of a result the user explicitly opened, on a network
// whose search results lack it (LinkedIn's public profile slug), once per member and account,
// under the account's lookup budget and backoff. The handle lets the exact slug link join the
// result to the user's imported connection; a namesake stays separate.
func (c *Core) readPublicHandle(target *bridgeTarget, identityID int64, userID string) {
	c.readPublicHandleWhile(c.ctx, target, identityID, userID, func() bool { return c.ctx.Err() == nil })
}

func (c *Core) readPublicHandleWhile(ctx context.Context, target *bridgeTarget, identityID int64, userID string, allowed func() bool) {
	n, err := networks.Get(target.network)
	if err != nil || n.PublicHandles == nil || target.login == nil || target.login.Client == nil || !target.login.Client.IsLoggedIn() {
		return
	}
	c.recordPublicHandleWhile(ctx, target, identityID, userID, allowed, func(ctx context.Context) (string, error) {
		handles, err := n.PublicHandles(ctx, target.login, []string{userID})
		return handles[userID], err
	})
}

// recordPublicHandle runs fetch at most once per member and account, under the lookup budget, and
// saves a handle it returns.
func (c *Core) recordPublicHandle(target directory.Target, identityID int64, userID string, fetch func(context.Context) (string, error)) {
	c.recordPublicHandleWhile(c.ctx, target, identityID, userID, func() bool { return c.ctx.Err() == nil }, fetch)
}

func (c *Core) recordPublicHandleWhile(parent context.Context, target directory.Target, identityID int64, userID string,
	allowed func() bool, fetch func(context.Context) (string, error)) {
	// A public handle the identity already has (from a chat or a search) needs no request.
	if handle, err := c.Store.IdentityHandle(c.ctx, identityID); err != nil || handle != "" && !strings.EqualFold(handle, userID) {
		return
	}
	key := publicHandleKey(userID)
	var done bool
	if found, err := c.Store.SourceStateJSON(c.ctx, target.AccountID(), key, &done); err != nil || found {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()
	var slug string
	err := c.live().RunLookup(ctx, target, func(ctx context.Context) error {
		if !allowed() {
			return context.Canceled
		}
		var err error
		slug, err = fetch(ctx)
		return err
	})
	outcome := "saved"
	switch {
	case errors.Is(err, directory.ErrLookupLimited):
		outcome = "limited"
	case err != nil:
		outcome = "error"
	case slug == "":
		outcome = "none"
	}
	// The outcome class only: never the member, the handle or the error text.
	c.log.Info().Str("network", target.Network()).Str("outcome", outcome).Msg("Read an opened member's public handle")
	if err != nil || !allowed() {
		return
	}
	if c.Store.SetSourceStateJSON(c.ctx, target.AccountID(), key, true) != nil || slug == "" {
		return
	}
	if c.Store.SetIdentityHandle(c.ctx, identityID, slug) == nil {
		c.markPeopleDirty()
	}
}

// publicHandleRead is one live identity whose public handle an account can read.
type publicHandleRead struct {
	identity *people.IdentityInfo
	account  string
}

// publicHandleReads lists, for a person the user opened, the live LinkedIn identities worth a
// public-handle read and the accounts that know them: only a member LinkedIn reports as
// first-degree, or one the user explicitly looked up, can be the user's connection.
func publicHandleReads(identities []*people.IdentityInfo, degree func(int64) int) []publicHandleRead {
	var out []publicHandleRead
	for _, ii := range identities {
		if ii.Network != "linkedin" || store.IsLinkedInArchiveIdentity(ii.Network, ii.NativeID) {
			continue
		}
		if degree(ii.ID) != 1 && !slices.ContainsFunc(ii.Sources, func(src *store.IdentitySource) bool { return src.Origin == store.OriginLookup }) {
			continue
		}
		seen := map[string]bool{}
		for _, src := range ii.Sources {
			if seen[src.AccountID] || strings.HasPrefix(src.AccountID, store.FileImportAccountID("")) {
				continue
			}
			seen[src.AccountID] = true
			out = append(out, publicHandleRead{ii, src.AccountID})
		}
	}
	return out
}

// readPersonPublicHandles reads, for a person the user opened, the public handle of each live
// identity on a network that has one to read and lacks it (LinkedIn's public profile slug)
// (data-exports.md "File imports"). Each member is read at most once per account, under the
// lookup budget.
func (c *Core) readPersonPublicHandles(ctx context.Context, d *people.PersonDetail, p personHistoryRequest) {
	if d == nil || d.IsSelf || !c.personOnDemandAllowed(ctx, p) {
		return
	}
	degree := func(id int64) int {
		var n int
		_ = c.Store.IdentityExtraField(ctx, id, store.ConnectionDegreeField, &n)
		return n
	}
	for _, read := range publicHandleReads(d.Identities, degree) {
		if !c.personOnDemandAllowed(ctx, p) {
			return
		}
		if bridge, ok := c.directoryTarget(read.account).(*bridgeTarget); ok {
			refresh := profileRefresh{target: bridge, userID: networkid.UserID(read.identity.NativeID)}
			allowed := func() bool {
				return c.personOnDemandAllowed(ctx, p) && c.profileRefreshStillOwned(ctx, p.PersonID, p.ProfileID, refresh)
			}
			if allowed() {
				c.readPublicHandleWhile(ctx, bridge, read.identity.ID, read.identity.NativeID, allowed)
			}
		}
	}
}
