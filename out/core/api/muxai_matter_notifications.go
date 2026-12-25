package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"most/core/muxai"
	"most/core/otp"
	"most/core/prompts"
	"most/core/store"
	"most/core/toolbroker"
)

type matterNoticeAuthorityKey struct{}
type matterNoticeAuthority struct {
	runID    int64
	validate func(context.Context, *store.Store) error
	writes   map[int64]matterNoticeWrite
}

type matterNoticeWrite struct {
	revision int64
	refs     []store.AnalyzerRef
}

// Incoming tool writes run serially. Only a committed change to the Matter's
// details binds that revision and its exact source versions for this turn.
func rememberMatterNoticeWrite(ctx context.Context, call *toolbroker.Call, before, saved store.InboxFollowup, refs []store.AnalyzerRef) {
	if call.Source != toolbroker.SourceMuxAIBackground || len(refs) == 0 ||
		before.Content == saved.Content && before.Summary == saved.Summary && before.NextAction == saved.NextAction {
		return
	}
	if authority, _ := ctx.Value(matterNoticeAuthorityKey{}).(matterNoticeAuthority); authority.writes != nil {
		authority.writes[saved.ID] = matterNoticeWrite{saved.Revision, refs}
	}
}

type matterNoticeArgs struct {
	Profile        string `json:"profile_id"`
	ID             int64  `json:"id"`
	Revision       int64  `json:"expected_revision"`
	Reason         string `json:"reason"`
	Content        string `json:"content"`
	ItemID         int64  `json:"source_item_id,omitempty"`
	ConversationID int64  `json:"conversation_id,omitempty"`
}

type matterNoticeGrant struct {
	profile      string
	id, revision int64
	deadline     time.Time
	body         string
}

type matterNotices struct {
	sync.Mutex
	pending     map[string]matterNoticeGrant
	directTurns map[string]bool
}

func (c *Core) registerMuxAIMatterNotification() {
	doc := prompts.MustTool("mux__notify_matter")
	c.muxAIBroker().MustRegister(toolbroker.RegistryMux, toolbroker.Tool{
		Name: muxai.NotifyMatterTool, Description: doc.Description, Input: doc.Input, Matter: true,
		ExplicitMatterInstruction: c.explicitMatterNoticeInstruction,
		Group:                     toolbroker.GroupLocal, Approval: toolbroker.ApprovalAlways, AlwaysCard: true,
		Scopes:     []toolbroker.Scope{toolbroker.ScopeMatterWrite},
		CardReason: "Review this one-time local Matter notification.",
		Prepare:    c.prepareMatterNotice, Execute: c.applyMatterNotice,
	})
}

func (c *Core) explicitMatterNoticeInstruction(call *toolbroker.Call) bool {
	if call.Source != toolbroker.SourceMuxAI {
		return false
	}
	target := c.muxFollowupTarget(call.SessionID)
	text, supplied := c.muxAITurnText(call.SessionID)
	if target <= 0 || !supplied {
		return false
	}
	var p matterNoticeArgs
	if call.Decode(&p) != nil || p.ID != target || p.Revision <= 0 || p.ItemID != 0 || p.ConversationID != 0 {
		return false
	}
	text = strings.ToLower(strings.TrimSpace(text))
	text = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(text, "."), "!"))
	text = strings.TrimPrefix(text, "please ")
	switch text {
	case "notify me now", "notify me about this matter now", "notify me now about this matter", "send me a notification now":
		return true
	}
	return false
}

func (c *Core) planMatterNotice(ctx context.Context, call *toolbroker.Call) (matterNoticeArgs, store.InboxFollowup, error) {
	var p matterNoticeArgs
	var row store.InboxFollowup
	if err := call.Decode(&p); err != nil {
		return p, row, err
	}
	if p.ID <= 0 || p.Revision <= 0 || !slices.Contains([]string{"time_sensitive", "action_needed", "material_update"}, p.Reason) ||
		p.Reason == "material_update" && call.Source != toolbroker.SourceMuxAIBackground ||
		utf8.RuneCountInString(p.Content) > 180 {
		return p, row, toolbroker.Errorf(toolbroker.ErrInvalidArgument, "provide a short notice and the exact open Matter revision")
	}
	if err := c.checkMatterAccess(ctx, call); err != nil {
		return p, row, err
	}
	if c.matterNoticePrivate() {
		return p, row, toolbroker.Errorf(toolbroker.ErrDenied, "Matter notifications are unavailable in this privacy mode")
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return p, row, err
	}
	row, _, err = c.getMatter(ctx, members, call, p.ID)
	if err != nil || row.ClosedTS != 0 || row.Revision != p.Revision {
		return p, row, toolbroker.Errorf(toolbroker.ErrStaleReview, "the Matter or its access changed")
	}
	if err := c.checkMatterNoticeEvidence(ctx, c.reads, call, p, row); err != nil {
		return p, row, err
	}
	return p, row, nil
}

func (c *Core) checkMatterNoticeEvidence(ctx context.Context, reader *store.Store, call *toolbroker.Call,
	p matterNoticeArgs, matter store.InboxFollowup) error {
	if call.Source != toolbroker.SourceMuxAIBackground {
		return nil
	}
	deny := toolbroker.Errorf(toolbroker.ErrDenied, "the alert requires fresh linked evidence and a saved action, upcoming deadline, or material update")
	authority, _ := ctx.Value(matterNoticeAuthorityKey{}).(matterNoticeAuthority)
	ref, exact := matterIncomingRef(ctx, p.ItemID, p.ConversationID)
	if authority.runID <= 0 || authority.validate == nil || !exact || authority.validate(ctx, reader) != nil {
		return deny
	}
	if !slices.ContainsFunc(matter.Sources, func(s store.InboxFollowupSource) bool {
		return s.ItemID == ref.ItemID && s.ConversationID == ref.ConversationID
	}) && !slices.ContainsFunc(matter.Links, func(l store.InboxFollowupLink) bool {
		return (l.Kind == "message" || l.Kind == "email" || l.Kind == "event") && l.ID == ref.ItemID && l.ConversationID == ref.ConversationID
	}) {
		return deny
	}
	members, err := reader.LoadMembership(ctx)
	if err != nil {
		return err
	}
	item, err := analyzerCurrentItem(ctx, reader, call.Profile, members, ref)
	now := c.now()
	if err != nil || item == nil || item.TS < now.Add(-24*time.Hour).UnixMilli() || item.TS > now.UnixMilli() {
		return deny
	}
	if p.Reason == "time_sensitive" && matter.DueTS > now.UnixMilli() && matter.DueTS <= now.Add(24*time.Hour).UnixMilli() {
		return nil
	}
	if p.Reason == "action_needed" && strings.TrimSpace(matter.NextAction) != "" {
		return nil
	}
	if p.Reason == "material_update" {
		if write, ok := authority.writes[matter.ID]; ok && write.revision == matter.Revision && slices.Contains(write.refs, ref) {
			return nil
		}
	}
	return deny
}

func (c *Core) prepareMatterNotice(ctx context.Context, call *toolbroker.Call) (*toolbroker.Review, error) {
	p, row, err := c.planMatterNotice(ctx, call)
	if err != nil {
		return nil, err
	}
	detail, err := json.Marshal(map[string]any{"id": p.ID, "revision": p.Revision, "reason": p.Reason})
	if err != nil {
		return nil, err
	}
	summary := "Show one Matter notification"
	if title := matterNoticeLine(row.Title, 100); title != "" {
		summary += " for " + title
	}
	review := &toolbroker.Review{Summary: summary, Detail: detail, TTL: time.Minute}
	if call.Source == toolbroker.SourceMuxAIBackground {
		review.Conversations = []string{idStr(p.ConversationID)}
	}
	return review, nil
}

func (c *Core) matterNoticeLevel(ctx context.Context, reader *store.Store, profile string) store.Level {
	prefs, err := reader.Prefs(ctx, "")
	if err != nil {
		return store.LevelOff
	}
	active := prefs["profile.active"]
	if active == "" {
		active = store.GlobalProfile
	}
	if active != profile {
		return store.LevelOff
	}
	prefsProfile := profile
	if profile == store.EverythingProfile {
		prefsProfile = store.GlobalProfile
	}
	p, err := reader.GetProfile(ctx, prefsProfile)
	if err != nil || p == nil {
		return store.LevelOff
	}
	now, loc := c.now(), c.location()
	quiet, _ := store.ParseQuiet(prefs[quietPref]).Ceiling(now, loc)
	return min(quiet, p.LevelAt(now, loc, false))
}

func matterNoticeLine(s string, limit int) string {
	line := desktopPreviewLine(s, limit)
	if otp.Score(otp.Input{Text: s}) != nil {
		return ""
	}
	return line
}

func (c *Core) matterNoticePrivate() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.receiptPolicyLocked().Incognito || c.storyPrivacyUnknown
}

func (c *Core) applyMatterNotice(ctx context.Context, call *toolbroker.Call, _ *toolbroker.Review) (*toolbroker.Result, error) {
	p, row, err := c.planMatterNotice(ctx, call)
	if err != nil {
		return nil, err
	}
	receipt := c.muxAIFollowupReceipt(ctx, call.Profile, row)
	if len(receipt) != 1 {
		return nil, toolbroker.Errorf(toolbroker.ErrDenied, "the Matter link is unavailable")
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	now := c.now()
	var origin store.MatterNotificationOrigin
	if call.Source == toolbroker.SourceMuxAIBackground {
		authority, _ := ctx.Value(matterNoticeAuthorityKey{}).(matterNoticeAuthority)
		ref, _ := matterIncomingRef(ctx, p.ItemID, p.ConversationID)
		origin = store.MatterNotificationOrigin{RunID: authority.runID, SourceVersion: ref.Fingerprint}
	}
	claimed, err := c.Store.ClaimMatterNotification(ctx, call.Profile, p.ID, p.Revision, origin, now,
		func(reader *store.Store, latest store.InboxFollowup) error {
			if c.matterNoticeLevel(ctx, reader, call.Profile) < store.LevelSilent {
				return toolbroker.Errorf(toolbroker.ErrDenied, "notifications are off in the current profile")
			}
			return c.checkMatterNoticeEvidence(ctx, reader, call, p, latest)
		})
	if err != nil {
		return nil, err
	}
	if !claimed {
		return matterResult(map[string]any{"status": "incoming_notice_already_used"})
	}
	if err := c.checkMatterAccess(ctx, call); err != nil {
		return nil, err
	}
	if c.matterNoticePrivate() {
		return nil, toolbroker.Errorf(toolbroker.ErrDenied, "Matter notifications are unavailable in this privacy mode")
	}
	direct := call.AutoApproved && call.Source == toolbroker.SourceMuxAI
	if direct && !c.explicitMatterNoticeInstruction(call) {
		return nil, toolbroker.Errorf(toolbroker.ErrDenied, "the direct Matter notification request is no longer active")
	}
	token, deadline := hex.EncodeToString(nonce[:]), now.Add(desktopPreviewLifetime)
	grant := matterNoticeGrant{call.Profile, p.ID, p.Revision, deadline, matterNoticeLine(p.Content, 180)}
	notices := &c.matterNotices
	notices.Lock()
	if direct {
		if notices.directTurns[call.SessionID] {
			notices.Unlock()
			return matterResult(map[string]any{"status": "direct_notice_already_used"})
		}
		if notices.directTurns == nil {
			notices.directTurns = make(map[string]bool)
		}
		notices.directTurns[call.SessionID] = true
	}
	if notices.pending == nil {
		notices.pending = make(map[string]matterNoticeGrant)
	}
	for old, previous := range notices.pending {
		if !now.Before(previous.deadline) {
			delete(notices.pending, old)
		}
	}
	notices.pending[token] = grant
	notices.Unlock()
	time.AfterFunc(desktopPreviewLifetime, func() {
		notices.Lock()
		delete(notices.pending, token)
		notices.Unlock()
	})
	c.publish(map[string]any{"type": "matter.notification", "link": receipt[0].LocalLink, "token": token,
		"expires_ts": deadline.UnixMilli()})
	return matterResult(map[string]any{"status": "handed_to_local_app"})
}

func (c *Core) takeMatterNotice(ctx context.Context, token string) (*desktopNotificationPreview, bool) {
	if len(token) != 32 {
		return nil, false
	}
	notices := &c.matterNotices
	notices.Lock()
	grant, ok := notices.pending[token]
	delete(notices.pending, token)
	notices.Unlock()
	if !ok || !c.now().Before(grant.deadline) {
		return nil, ok
	}
	ctx, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	if !c.muxFollowupContextAllowed() || c.matterNoticePrivate() {
		return nil, true
	}
	row, err := c.getScopedFollowup(ctx, grant.profile, grant.id)
	level := c.matterNoticeLevel(ctx, c.reads, grant.profile)
	if err != nil || row.Revision != grant.revision || row.ClosedTS != 0 ||
		level < store.LevelSilent || !c.now().Before(grant.deadline) {
		return nil, true
	}
	title := matterNoticeLine(row.Title, 100)
	if title == "" {
		title = "Mux AI"
	}
	for _, body := range []string{grant.body, matterNoticeLine(row.NextAction, 180), matterNoticeLine(row.Summary, 180), "Open Matter"} {
		if body != "" {
			return &desktopNotificationPreview{Title: title, Body: body, Silent: level == store.LevelSilent}, true
		}
	}
	return nil, true
}
