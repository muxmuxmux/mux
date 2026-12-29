package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"go.mau.fi/util/random"

	"most/core/sources/gmail"
)

// Email drafts synced with Gmail (email.md, Drafts). A reply draft is the composer draft of its email
// thread (most_draft, key conv:<native_id>); a new-email draft is a standalone draft kept in the
// account's source state. Sync state per draft remembers the Gmail UID and the text last synced.

const (
	draftExportDelay  = 10 * time.Second
	draftImportPeriod = 5 * time.Minute
	// draftImportStart is how long after its start an account's drafts are first read.
	draftImportStart = 10 * time.Second
	threadSyncPrefix = "draftsync/"
	standalonePrefix = "edraft/"
	// standaloneGonePrefix keeps the Gmail identity of a new-email draft deleted here until its
	// Gmail copy is deleted too.
	standaloneGonePrefix = "edraftgone/"
)

// draftTestDelay, when set by a test, replaces the export debounce.
var draftTestDelay time.Duration

type emailDraftSync struct {
	mu     sync.Mutex
	timers map[string]*time.Timer
	// busy serializes draft work per account, so an import and an export never race.
	busy map[string]*sync.Mutex
	// edit is held over every read and write back of stored new-email drafts, so none is written
	// back over a newer version. It is taken after busy, and never held while talking to Gmail.
	edit sync.Mutex
}

type draftSyncState struct {
	UID      uint32 `json:"uid"`
	Validity uint32 `json:"validity"`
	// MessageID finds the Gmail draft when its UID is not known (email.md, Drafts).
	MessageID string `json:"message_id,omitempty"`
	Hash      string `json:"hash"`
	Synced    int64  `json:"synced"`
}

// StandaloneDraft is a draft of a new email (no thread), for the Drafts view.
type StandaloneDraft struct {
	ID        string   `json:"id"`
	AccountID string   `json:"account_id"`
	To        []string `json:"to"`
	Cc        []string `json:"cc,omitempty"`
	Subject   string   `json:"subject"`
	Body      string   `json:"body"`
	UpdatedTS int64    `json:"updated_ts"`
	UID       uint32   `json:"uid,omitempty"`
	Validity  uint32   `json:"validity,omitempty"`
	ThrID     string   `json:"thrid,omitempty"`
	MessageID string   `json:"message_id,omitempty"`
	Hash      string   `json:"hash,omitempty"`
}

// inGmail reports whether a draft was saved to Gmail, by UID or at least by Message-ID.
func (d *StandaloneDraft) inGmail() bool { return d.UID != 0 || d.MessageID != "" }

func (d *StandaloneDraft) saved() gmail.SavedDraft {
	return gmail.SavedDraft{UID: d.UID, Validity: d.Validity, ThrID: d.ThrID, MessageID: d.MessageID}
}

func (st draftSyncState) saved() gmail.SavedDraft {
	return gmail.SavedDraft{UID: st.UID, Validity: st.Validity, MessageID: st.MessageID}
}

func textHash(s string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))))
	return hex.EncodeToString(sum[:8])
}

func (c *Core) draftLock(accountID string) *sync.Mutex {
	d := &c.emailDrafts
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy == nil {
		d.busy = map[string]*sync.Mutex{}
	}
	if d.busy[accountID] == nil {
		d.busy[accountID] = &sync.Mutex{}
	}
	return d.busy[accountID]
}

// schedule runs fn after the export debounce, replacing an earlier schedule for the same key.
func (c *Core) scheduleDraft(key string, fn func()) {
	delay := draftExportDelay
	if draftTestDelay > 0 {
		delay = draftTestDelay
	}
	d := &c.emailDrafts
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.timers == nil {
		d.timers = map[string]*time.Timer{}
	}
	if t := d.timers[key]; t != nil {
		t.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		d.mu.Lock()
		// A newer schedule may have replaced this one after it fired: leave that one tracked,
		// so the next schedule can still stop it.
		if d.timers[key] == timer {
			delete(d.timers, key)
		}
		d.mu.Unlock()
		if c.ctx.Err() == nil {
			fn()
		}
	})
	d.timers[key] = timer
}

// resumeDraftExport schedules an export that failed or was cut short, unless one is waiting already.
func (c *Core) resumeDraftExport(key string, fn func()) {
	d := &c.emailDrafts
	d.mu.Lock()
	waiting := d.timers[key] != nil
	d.mu.Unlock()
	if !waiting {
		c.scheduleDraft(key, fn)
	}
}

// emailDraftTouched is called whenever a composer draft changes; drafts of Gmail email threads are
// saved to Gmail after the debounce.
func (c *Core) emailDraftTouched(key string) {
	native, ok := strings.CutPrefix(key, "conv:")
	if !ok {
		return
	}
	convID, accountID, err := c.Store.ConversationIDByNativeID(c.ctx, native)
	if err != nil || convID == 0 || c.draftAccount(accountID) == nil {
		return
	}
	c.scheduleDraft(accountID+"|"+key, func() { c.exportThreadDraft(accountID, convID, key) })
}

func (c *Core) loadSync(accountID, key string) draftSyncState {
	var st draftSyncState
	_, _ = c.Store.SourceStateJSON(c.ctx, accountID, threadSyncPrefix+key, &st)
	return st
}

func (c *Core) saveSync(accountID, key string, st *draftSyncState) {
	if st == nil {
		_ = c.Store.SetSourceState(c.ctx, accountID, threadSyncPrefix+key, "")
		return
	}
	_ = c.Store.SetSourceStateJSON(c.ctx, accountID, threadSyncPrefix+key, st)
}

func (c *Core) exportThreadDraft(accountID string, convID int64, key string) {
	acc := c.draftAccount(accountID)
	if acc == nil {
		return
	}
	lock := c.draftLock(accountID)
	lock.Lock()
	defer lock.Unlock()
	ctx := c.ctx
	text, err := c.getDraft(key) // includes text the draft debounce has not written yet
	if err != nil {
		return
	}
	st := c.loadSync(accountID, key)
	if strings.TrimSpace(text) == "" {
		if st.UID != 0 || st.MessageID != "" {
			if err = acc.DeleteDraft(ctx, st.saved()); err != nil {
				c.log.Warn().Err(err).Msg("Failed to delete a Gmail draft")
				return
			}
			if st.UID == 0 {
				// Gmail never showed this copy, so it may still appear. The next import then
				// deletes it, or forgets it here. Without a hash no text typed until then counts
				// as saved already.
				st.Hash = ""
				c.saveSync(accountID, key, &st)
				return
			}
		}
		c.saveSync(accountID, key, nil)
		return
	}
	if (st.UID != 0 || st.MessageID != "") && st.Hash == textHash(text) {
		return // Gmail already has this text
	}
	out, err := acc.ReplyDraft(ctx, convID, text)
	if err != nil {
		c.log.Warn().Err(err).Msg("Cannot save this draft to Gmail")
		return
	}
	saved, err := acc.SaveDraft(ctx, out, st.saved())
	if err != nil {
		c.log.Warn().Err(err).Msg("Failed to save a draft to Gmail")
		return
	}
	c.saveSync(accountID, key, &draftSyncState{UID: saved.UID, Validity: saved.Validity, MessageID: saved.MessageID,
		Hash: textHash(text), Synced: time.Now().UnixMilli()})
}

// ---- standalone drafts ----

func (c *Core) standaloneDrafts(accountID string) ([]*StandaloneDraft, error) {
	raw, err := c.Store.SourceStatesWithPrefix(c.ctx, accountID, standalonePrefix)
	if err != nil {
		return nil, err
	}
	var out []*StandaloneDraft
	for _, v := range raw {
		var d StandaloneDraft
		if json.Unmarshal([]byte(v), &d) == nil && d.ID != "" {
			out = append(out, &d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedTS > out[j].UpdatedTS })
	return out, nil
}

func (c *Core) putStandalone(d *StandaloneDraft) error {
	return c.Store.SetSourceStateJSON(c.ctx, d.AccountID, standalonePrefix+d.ID, d)
}

func (c *Core) dropStandalone(accountID, id string) error {
	return c.Store.SetSourceState(c.ctx, accountID, standalonePrefix+id, "")
}

func (c *Core) findStandalone(id string) (*StandaloneDraft, error) {
	for _, acc := range c.connectedGmailAll() {
		list, err := c.standaloneDrafts(acc)
		if err != nil {
			return nil, err
		}
		for _, d := range list {
			if d.ID == id {
				return d, nil
			}
		}
	}
	return nil, errors.New("no such draft")
}

// draftAccount returns the running account of accountID if its drafts sync with the server
// (email.md, Drafts); Outlook's stay on the device.
func (c *Core) draftAccount(accountID string) *gmail.Account {
	if acc := c.gmailByID(accountID); acc != nil && acc.SyncsDrafts() {
		return acc
	}
	return nil
}

// connectedGmailAll lists every email account ID (Gmail and Outlook), connected or not.
func (c *Core) connectedGmailAll() []string {
	accounts, err := c.emailAccounts()
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(accounts))
	for _, a := range accounts {
		out = append(out, a.ID)
	}
	return out
}

// standaloneBody is the text a new-email draft's hash is taken of: every field that is saved to
// Gmail. The Cc line is marked, so the result never equals standaloneBodyWithoutCc's.
func standaloneBody(d *StandaloneDraft) string {
	return standaloneBodyWithoutCc(d) + "\ncc:" + strings.Join(d.Cc, ",")
}

// standaloneBodyWithoutCc is what the hash of a draft last synced by a version that left Cc out
// was taken of.
func standaloneBodyWithoutCc(d *StandaloneDraft) string {
	return d.Subject + "\n" + d.Body + "\n" + strings.Join(d.To, ",")
}

// standaloneSynced reports whether a new-email draft still has the text it was last synced with.
// A hash taken without Cc says nothing about Cc, so such a draft counts as synced while its other
// fields are.
func standaloneSynced(d *StandaloneDraft) bool {
	return d.Hash == textHash(standaloneBody(d)) || d.Hash == textHash(standaloneBodyWithoutCc(d))
}

// setStandalone saves a new-email draft and schedules its export. An empty body and subject
// deletes it.
func (c *Core) setStandalone(d *StandaloneDraft) (*StandaloneDraft, error) {
	c.emailDrafts.edit.Lock()
	d, err := c.setStandaloneLocked(d)
	c.emailDrafts.edit.Unlock()
	if err == nil {
		c.publish(map[string]any{"type": "email.drafts.changed"})
	}
	return d, err
}

func (c *Core) setStandaloneLocked(d *StandaloneDraft) (*StandaloneDraft, error) {
	if d.ID != "" {
		cur, err := c.findStandalone(d.ID)
		if err != nil {
			return nil, err
		}
		d.UID, d.Validity, d.ThrID, d.Hash, d.MessageID = cur.UID, cur.Validity, cur.ThrID, cur.Hash, cur.MessageID
		if cur.Hash != "" && cur.Hash == textHash(standaloneBodyWithoutCc(cur)) {
			// A hash taken without Cc: take it again of the stored draft, which is the synced
			// one, so this change is seen also when it is in Cc alone.
			d.Hash = textHash(standaloneBody(cur))
		}
		// The draft stays in the account that created it, whichever one it is to be sent from.
		d.AccountID = cur.AccountID
	} else {
		d.ID = "m" + random.String(12)
	}
	if d.AccountID == "" && len(d.To) > 0 {
		d.AccountID = c.defaultEmailAccount(d.To[0])
	}
	if d.AccountID == "" {
		if all := c.connectedGmail(); len(all) > 0 {
			d.AccountID = all[0].ID
		}
	}
	if d.AccountID == "" {
		return nil, errors.New("no Gmail account to keep the draft in")
	}
	d.UpdatedTS = time.Now().UnixMilli()
	if strings.TrimSpace(d.Body) == "" && strings.TrimSpace(d.Subject) == "" {
		return d, c.deleteStandaloneLocked(d)
	}
	if err := c.putStandalone(d); err != nil {
		return nil, err
	}
	accountID, id := d.AccountID, d.ID
	c.scheduleDraft(accountID+"|"+standalonePrefix+id, func() { c.exportStandalone(accountID, id) })
	return d, nil
}

func (c *Core) deleteStandalone(d *StandaloneDraft) error {
	c.emailDrafts.edit.Lock()
	err := c.deleteStandaloneLocked(d)
	c.emailDrafts.edit.Unlock()
	if err == nil {
		c.publish(map[string]any{"type": "email.drafts.changed"})
	}
	return err
}

func (c *Core) deleteStandaloneLocked(d *StandaloneDraft) error {
	accountID, id := d.AccountID, d.ID
	// A save may have replaced the Gmail copy since d was read.
	var stored StandaloneDraft
	if found, err := c.Store.SourceStateJSON(c.ctx, accountID, standalonePrefix+id, &stored); err != nil {
		return err
	} else if found {
		d = &stored
	}
	if d.inGmail() {
		// Remembered until Gmail deleted its copy: an import that still sees the copy must not
		// take it for a new draft.
		if err := c.Store.SetSourceStateJSON(c.ctx, accountID, standaloneGonePrefix+id, d.saved()); err != nil {
			return err
		}
	}
	if err := c.dropStandalone(accountID, id); err != nil {
		return err
	}
	if acc := c.draftAccount(accountID); acc != nil && d.inGmail() {
		go func() {
			lock := c.draftLock(accountID)
			lock.Lock()
			defer lock.Unlock()
			c.deleteGoneDraft(acc, accountID, id)
		}()
	}
	return nil
}

// deleteGoneDraft deletes the Gmail copy of a new-email draft deleted here, unless that was done
// already. The caller holds the account's draft lock.
func (c *Core) deleteGoneDraft(acc *gmail.Account, accountID, id string) {
	var gone gmail.SavedDraft
	if found, err := c.Store.SourceStateJSON(c.ctx, accountID, standaloneGonePrefix+id, &gone); err != nil || !found {
		return
	}
	if err := acc.DeleteDraft(c.ctx, gone); err != nil {
		c.log.Warn().Err(err).Msg("Failed to delete a Gmail draft")
		return
	}
	if gone.UID == 0 {
		// Gmail never showed this copy, so it may still appear. The next import then deletes it, or
		// forgets it here.
		return
	}
	_ = c.Store.SetSourceState(c.ctx, accountID, standaloneGonePrefix+id, "")
}

func addrs(list []string) []gmail.Address {
	out := make([]gmail.Address, 0, len(list))
	for _, a := range list {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, gmail.Address{Addr: a})
		}
	}
	return out
}

func (c *Core) exportStandalone(accountID, id string) {
	acc := c.draftAccount(accountID)
	if acc == nil {
		return
	}
	lock := c.draftLock(accountID)
	lock.Lock()
	defer lock.Unlock()
	d, err := c.findStandalone(id)
	if err != nil || d.AccountID != accountID {
		return
	}
	exported := textHash(standaloneBody(d))
	if d.inGmail() && d.Hash == exported {
		return
	}
	saved, err := acc.SaveDraft(c.ctx, gmail.DraftOut{To: addrs(d.To), Cc: addrs(d.Cc), Subject: d.Subject, Text: d.Body}, d.saved())
	if err != nil {
		c.log.Warn().Err(err).Msg("Failed to save a draft to Gmail")
		return
	}
	// The save takes a while and the draft can change under it. Only the Gmail identity is
	// recorded, on the draft as it is now: text typed meanwhile stays and is saved by its own
	// export, and a draft sent or deleted meanwhile does not come back.
	c.emailDrafts.edit.Lock()
	var current StandaloneDraft
	found, err := c.Store.SourceStateJSON(c.ctx, accountID, standalonePrefix+id, &current)
	if err == nil && found {
		current.UID, current.ThrID, current.Validity, current.MessageID, current.Hash = saved.UID, saved.ThrID, saved.Validity, saved.MessageID, exported
		_ = c.putStandalone(&current)
	} else if err == nil {
		err = c.Store.SetSourceStateJSON(c.ctx, accountID, standaloneGonePrefix+id, saved)
	}
	c.emailDrafts.edit.Unlock()
	if err == nil && !found {
		c.deleteGoneDraft(acc, accountID, id)
	}
}

// ---- import ----

// draftPoll is one account's draft import as a poll (battery.md "Polls").
type draftPoll struct {
	// next is when the import is due, on the wall clock; zero for an account whose drafts do not sync.
	next time.Time
	// running is set while an import runs: the account has no due time then.
	running bool
	// opened is set when the app opens while an import runs: that import counts as the one the open
	// asks for, unless it fails.
	opened bool
}

// dueAt is when the import is due as seen at now, or zero. A due time further off than the period is
// one the clock was set back from, and counts as due.
func (p *draftPoll) dueAt(now time.Time) time.Time {
	if p.running || p.next.IsZero() {
		return time.Time{}
	}
	if p.next.Sub(now) > draftImportPeriod {
		return now
	}
	return p.next
}

// ended records the end of the running import and when the next one is due.
func (p *draftPoll) ended(now time.Time, failed bool) {
	p.next = now.Add(draftImportPeriod)
	if p.opened && failed {
		p.next = now
	}
	p.running, p.opened = false, false
}

// nextDraftImportDue is when the first account's drafts are read next (Unix ms, 0 for none).
func (c *Core) nextDraftImportDue() int64 {
	now := batteryWallNow()
	var next time.Time
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, h := range c.gmail {
		if due := h.drafts.dueAt(now); !due.IsZero() && (next.IsZero() || due.Before(next)) {
			next = due
		}
	}
	if next.IsZero() {
		return 0
	}
	return next.UnixMilli()
}

// pollDraftImports reads the drafts of the accounts whose import is due, off the caller's goroutine.
// The caller checks that polls may run now.
func (c *Core) pollDraftImports() {
	soon := batteryWallNow().Add(timerSlack)
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, h := range c.gmail {
		due := h.drafts.dueAt(soon)
		if due.IsZero() || due.After(soon) {
			continue
		}
		h.drafts.running = true
		c.sourcesWG.Add(1)
		go c.runDraftImport(id, h)
	}
}

func (c *Core) runDraftImport(accountID string, h *gmailHandle) {
	defer c.sourcesWG.Done()
	err := c.importDrafts(accountID)
	if err != nil {
		c.log.Debug().Err(err).Str("account", accountID).Msg("Draft import failed")
	}
	c.mu.Lock()
	h.drafts.ended(batteryWallNow(), err != nil)
	c.mu.Unlock()
	c.wakeReminderLoop()
}

// importDraftsOnOpen reads every account's drafts once because the app opened.
func (c *Core) importDraftsOnOpen() {
	now := batteryWallNow()
	c.mu.Lock()
	for _, h := range c.gmail {
		if !h.drafts.next.IsZero() {
			h.drafts.next, h.drafts.opened = now, h.drafts.running
		}
	}
	c.mu.Unlock()
	c.pollDraftImports()
}

// importDrafts applies Gmail's drafts to most (email.md, Drafts): the newest edit wins, and when both
// sides changed the Gmail version is kept and the most version saved as a separate draft.
func (c *Core) importDrafts(accountID string) error {
	acc := c.draftAccount(accountID)
	if acc == nil {
		return nil
	}
	lock := c.draftLock(accountID)
	lock.Lock()
	defer lock.Unlock()
	drafts, validity, err := acc.ListDrafts(c.ctx)
	if err != nil {
		return err
	}
	if c.draftAccount(accountID) != acc {
		return nil // removed or restarted meanwhile
	}
	c.emailDrafts.edit.Lock()
	changed, gone, err := c.applyDrafts(acc, accountID, drafts, validity)
	c.emailDrafts.edit.Unlock()
	for _, id := range gone {
		c.deleteGoneDraft(acc, accountID, id)
	}
	if changed {
		c.publishHubChanged()
		c.publish(map[string]any{"type": "email.drafts.changed"})
	}
	return err
}

// applyDrafts makes the stored drafts match Gmail's as just listed. It reports whether a draft
// changed, and the drafts deleted here whose copies Gmail still has. The caller holds the
// account's draft lock and the edit lock.
func (c *Core) applyDrafts(acc *gmail.Account, accountID string, drafts []gmail.Draft, validity uint32) (changed bool, gone []string, err error) {
	ctx := c.ctx
	deleted, err := c.goneDrafts(accountID)
	if err != nil {
		return false, nil, err
	}
	drafts = slices.DeleteFunc(drafts, func(g gmail.Draft) bool {
		for id, was := range deleted {
			if was.UID == g.UID && was.Validity == validity || was.MessageID != "" && was.MessageID == g.MessageID {
				gone = append(gone, id)
				return true
			}
		}
		return false
	})
	for id := range deleted {
		if !slices.Contains(gone, id) {
			_ = c.Store.SetSourceState(ctx, accountID, standaloneGonePrefix+id, "") // Gmail has no copy left
		}
	}
	standalone, err := c.standaloneDrafts(accountID)
	if err != nil {
		return false, gone, err
	}
	byThrID := map[string]*StandaloneDraft{}
	byUID := map[uint32]*StandaloneDraft{}
	byMessageID := map[string]*StandaloneDraft{}
	for _, d := range standalone {
		if d.ThrID != "" {
			byThrID[d.ThrID] = d
		}
		if d.UID != 0 {
			byUID[d.UID] = d
		}
		if d.MessageID != "" {
			byMessageID[d.MessageID] = d
		}
	}
	seenThreadKeys := map[string]bool{}
	seenStandalone := map[string]bool{}
	// Gmail can hold several reply drafts of one thread, and the composer one: the newest, the last
	// listed. Each of them in turn would replace the thread's draft at every import.
	newestReply := map[string]uint32{}
	for _, g := range drafts {
		if g.InReplyTo != "" {
			newestReply[acc.DraftThread(g)] = g.UID
		}
	}
	for _, g := range drafts {
		native := acc.DraftThread(g)
		convID, _, err := c.Store.ConversationIDByNativeID(ctx, native)
		if err != nil {
			return changed, gone, err
		}
		if convID != 0 && g.InReplyTo != "" {
			if newestReply[native] != g.UID {
				continue
			}
			key := "conv:" + native
			seenThreadKeys[key] = true
			st := c.loadSync(accountID, key)
			if (st.UID == g.UID && st.Validity == validity) || (st.MessageID != "" && st.MessageID == g.MessageID) {
				// Ours, unchanged; learn its UID if the save could not see it.
				if st.UID != g.UID || st.Validity != validity {
					st.UID, st.Validity = g.UID, validity
					c.saveSync(accountID, key, &st)
				}
				if local, err := c.getDraft(key); err == nil && textHash(local) != st.Hash {
					c.resumeDraftExport(accountID+"|"+key, func() { c.exportThreadDraft(accountID, convID, key) })
				}
				continue
			}
			local, err := c.getDraft(key)
			if err != nil {
				return changed, gone, err
			}
			localChanged := strings.TrimSpace(local) != "" && textHash(local) != st.Hash
			if localChanged && textHash(local) != textHash(g.Text) {
				// Both sides changed, or were written apart: keep Gmail's, and the most version as
				// a draft of its own.
				out, _ := acc.ReplyDraft(ctx, convID, local)
				keep := &StandaloneDraft{ID: "m" + random.String(12), AccountID: accountID, Subject: out.Subject, Body: local,
					UpdatedTS: time.Now().UnixMilli()}
				for _, a := range out.To {
					keep.To = append(keep.To, a.Addr)
				}
				for _, a := range out.Cc {
					keep.Cc = append(keep.Cc, a.Addr)
				}
				if err = c.putStandalone(keep); err != nil {
					return changed, gone, err
				}
				id := keep.ID
				c.scheduleDraft(accountID+"|"+standalonePrefix+id, func() { c.exportStandalone(accountID, id) })
			}
			if replaced, err := c.replaceDraft(key, local, g.Text); err != nil {
				return changed, gone, err
			} else if !replaced {
				// Typed in just now: the next import finds both sides changed.
				changed = changed || localChanged
				continue
			}
			c.saveSync(accountID, key, &draftSyncState{UID: g.UID, Validity: validity, MessageID: g.MessageID,
				Hash: textHash(g.Text), Synced: time.Now().UnixMilli()})
			changed = true
			continue
		}
		// A new-email draft.
		d := byUID[g.UID]
		if d == nil && g.MessageID != "" {
			d = byMessageID[g.MessageID]
		}
		if d == nil {
			d = byThrID[g.ThrID]
		}
		if d != nil && ((d.UID == g.UID && d.Validity == validity) || (d.MessageID != "" && d.MessageID == g.MessageID)) {
			// Ours, unchanged; learn its UID and thread if the save could not see them.
			seenStandalone[d.ID] = true
			if d.UID != g.UID || d.Validity != validity || d.ThrID == "" {
				d.UID, d.Validity, d.ThrID = g.UID, validity, g.ThrID
				_ = c.putStandalone(d)
			}
			// Text with a replacement character was not typed here: it is an import whose bytes
			// could not be kept, and Gmail has the better copy.
			if !standaloneSynced(d) && !strings.ContainsRune(standaloneBody(d), utf8.RuneError) {
				id := d.ID
				c.resumeDraftExport(accountID+"|"+standalonePrefix+id, func() { c.exportStandalone(accountID, id) })
			}
			continue
		}
		incoming := &StandaloneDraft{AccountID: accountID, Subject: g.Subject, Body: g.Text, UID: g.UID, Validity: validity,
			ThrID: g.ThrID, MessageID: g.MessageID, UpdatedTS: g.Date.UnixMilli()}
		for _, a := range g.To {
			incoming.To = append(incoming.To, a.Addr)
		}
		for _, a := range g.Cc {
			incoming.Cc = append(incoming.Cc, a.Addr)
		}
		incoming.Hash = textHash(standaloneBody(incoming))
		if d == nil {
			// The copy of a save whose answer was lost belongs to the draft that was saved.
			for _, local := range standalone {
				if !local.inGmail() && !seenStandalone[local.ID] && textHash(standaloneBody(local)) == incoming.Hash {
					d = local
					break
				}
			}
		}
		if d == nil {
			incoming.ID = "g" + g.ThrID
			if g.ThrID == "" {
				incoming.ID = "g" + random.String(12)
			}
		} else {
			incoming.ID = d.ID
			if !standaloneSynced(d) && textHash(standaloneBody(d)) != incoming.Hash {
				// Both changed: the most version becomes its own draft. It has no hash when an
				// import found its Gmail copy gone, as while Gmail replaces it, and it was not
				// saved again since.
				keep := *d
				keep.ID, keep.UID, keep.Validity, keep.ThrID, keep.Hash, keep.MessageID = "m"+random.String(12), 0, 0, "", "", ""
				if err = c.putStandalone(&keep); err != nil {
					return changed, gone, err
				}
				id := keep.ID
				c.scheduleDraft(accountID+"|"+standalonePrefix+id, func() { c.exportStandalone(accountID, id) })
				seenStandalone[keep.ID] = true
			}
		}
		seenStandalone[incoming.ID] = true
		_ = c.putStandalone(incoming)
		changed = true
	}
	// Drafts deleted in Gmail go in most too, unless edited in most since the last sync.
	threadStates, err := c.Store.SourceStatesWithPrefix(ctx, accountID, threadSyncPrefix)
	if err != nil {
		return changed, gone, err
	}
	for k, v := range threadStates {
		key := strings.TrimPrefix(k, threadSyncPrefix)
		var st draftSyncState
		if v == "" || json.Unmarshal([]byte(v), &st) != nil || (st.UID == 0 && st.MessageID == "") || seenThreadKeys[key] {
			continue
		}
		local, err := c.getDraft(key)
		if err != nil {
			return changed, gone, err
		}
		if textHash(local) == st.Hash {
			if _, err = c.replaceDraft(key, local, ""); err != nil {
				return changed, gone, err
			}
			changed = true
		}
		c.saveSync(accountID, key, nil)
	}
	for _, d := range standalone {
		if seenStandalone[d.ID] {
			continue
		}
		if !d.inGmail() {
			id := d.ID
			c.resumeDraftExport(accountID+"|"+standalonePrefix+id, func() { c.exportStandalone(accountID, id) })
			continue
		}
		if standaloneSynced(d) {
			_ = c.dropStandalone(accountID, d.ID)
		} else {
			d.UID, d.Validity, d.Hash, d.MessageID = 0, 0, "", ""
			_ = c.putStandalone(d)
			id := d.ID
			c.scheduleDraft(accountID+"|"+standalonePrefix+id, func() { c.exportStandalone(accountID, id) })
		}
		changed = true
	}
	return changed, gone, c.resumeThreadExports(accountID, seenThreadKeys)
}

// goneDrafts returns the Gmail identities of the new-email drafts deleted here whose copies Gmail
// may still have, by draft ID.
func (c *Core) goneDrafts(accountID string) (map[string]gmail.SavedDraft, error) {
	raw, err := c.Store.SourceStatesWithPrefix(c.ctx, accountID, standaloneGonePrefix)
	if err != nil {
		return nil, err
	}
	out := map[string]gmail.SavedDraft{}
	for k, v := range raw {
		var was gmail.SavedDraft
		if json.Unmarshal([]byte(v), &was) == nil {
			out[strings.TrimPrefix(k, standaloneGonePrefix)] = was
		}
	}
	return out, nil
}

// resumeThreadExports exports the reply drafts of an account's threads that Gmail has no draft of;
// inGmail holds the keys it has one of.
func (c *Core) resumeThreadExports(accountID string, inGmail map[string]bool) error {
	rows, err := c.Store.DB.QueryContext(c.ctx, `SELECT d.thread_key, c.id FROM most_draft d
		JOIN most_conversation c ON c.native_id = substr(d.thread_key, 6)
		WHERE d.thread_key LIKE 'conv:%' AND c.account_id = ? AND c.kind = 'email_thread'`, accountID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var convID int64
		if err = rows.Scan(&key, &convID); err != nil {
			return err
		}
		if !inGmail[key] {
			c.resumeDraftExport(accountID+"|"+key, func() { c.exportThreadDraft(accountID, convID, key) })
		}
	}
	return rows.Err()
}

// emailDraftsList lists the standalone drafts of every Gmail account, newest first.
func (c *Core) emailDraftsList(allowed map[string]bool) ([]*StandaloneDraft, error) {
	var out []*StandaloneDraft
	for _, acc := range c.connectedGmailAll() {
		if allowed != nil && !allowed[acc] {
			continue
		}
		list, err := c.standaloneDrafts(acc)
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedTS > out[j].UpdatedTS })
	if out == nil {
		out = []*StandaloneDraft{}
	}
	return out, nil
}

// replaceDraft writes a draft that came from Gmail over the text read here before, dropping that
// text's wait for the draft debounce, which would otherwise overwrite it. Text typed since it was
// read stays, and replaced is false.
func (c *Core) replaceDraft(key, was, text string) (replaced bool, err error) {
	d := &c.drafts
	d.mu.Lock()
	defer d.mu.Unlock()
	current, waiting := d.pending[key]
	if !waiting {
		if current, err = c.Store.ComposerDraft(c.ctx, key); err != nil {
			return false, err
		}
	}
	if current.Text != was {
		return false, nil
	}
	if t := d.timers[key]; t != nil {
		t.Stop()
		delete(d.timers, key)
	}
	delete(d.pending, key)
	return true, c.Store.SetDraft(c.ctx, key, text)
}
