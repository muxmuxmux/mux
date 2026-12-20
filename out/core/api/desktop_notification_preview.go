package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"
	"time"
	"unicode"

	"maunium.net/go/mautrix/id"

	"most/core/otp"
	"most/core/sources/github"
	"most/core/sources/gmail"
	"most/core/store"
	trk "most/core/tracking"
)

const desktopPreviewLifetime = 15 * time.Second
const desktopPreviewLimit = 64

type desktopNotificationPermit struct {
	Version        int    `json:"version"`
	ItemID         int64  `json:"item_id"`
	ConversationID int64  `json:"conversation_id"`
	ExpiresTS      int64  `json:"expires_ts"`
	Token          string `json:"token"`
	AvatarHint     string `json:"avatar_hint,omitempty"`
}

type desktopNotificationPreview struct {
	Title            string `json:"title"`
	Body             string `json:"body"`
	SenderAvatarPath string `json:"sender_avatar_path,omitempty"`
	Silent           bool   `json:"silent,omitempty"`
}

type desktopNotificationScope struct {
	activeProfile, deliveryProfile string
}

type desktopNotificationGrant struct {
	permit desktopNotificationPermit
	scope  desktopNotificationScope
}

type desktopNotificationGrants struct {
	sync.Mutex
	pending map[string]desktopNotificationGrant
}

func desktopPreviewScope(prefs map[string]string, conv *store.Conversation, membership *store.Membership,
	delivery store.Delivery) (desktopNotificationScope, bool) {
	if membership == nil || delivery.ProfileID == "" || delivery.Level < store.LevelSilent ||
		!membership.In(conv, delivery.ProfileID) || membership.Excluded(store.ThreadIDOf(conv), delivery.ProfileID) {
		return desktopNotificationScope{}, false
	}
	profile := prefs["profile.active"]
	if profile == "" {
		profile = store.GlobalProfile
	}
	if profile != store.EverythingProfile && profile != delivery.ProfileID {
		return desktopNotificationScope{}, false
	}
	return desktopNotificationScope{activeProfile: profile, deliveryProfile: delivery.ProfileID}, true
}

func (c *Core) grantDesktopPreview(ctx context.Context, item *store.Item, conv *store.Conversation,
	membership *store.Membership, delivery store.Delivery, category string, includeBody bool) (*desktopNotificationPermit, string) {
	prefs, err := c.reads.Prefs(ctx, "")
	if err != nil {
		return nil, "origin_unavailable"
	}
	scope, ok := desktopPreviewScope(prefs, conv, membership, delivery)
	if !ok {
		return nil, "origin_profile"
	}
	if c.desktopPreviewIncognito(ctx, c.reads, conv) {
		return nil, "origin_incognito"
	}
	if desktopMessagePreview(item, conv, category, includeBody) == nil {
		return nil, "origin_no_safe_content"
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, "origin_unavailable"
	}
	now := c.now()
	permit := desktopNotificationPermit{Version: 1, ItemID: item.ID, ConversationID: conv.ID,
		ExpiresTS: now.Add(desktopPreviewLifetime).UnixMilli(), Token: hex.EncodeToString(random[:]),
		AvatarHint: c.desktopNotificationAvatarPath(ctx, c.reads, item)}
	grants := &c.desktopNotificationGrants
	grants.Lock()
	defer grants.Unlock()
	if grants.pending == nil {
		grants.pending = make(map[string]desktopNotificationGrant)
	}
	for token, grant := range grants.pending {
		if grant.permit.ExpiresTS <= now.UnixMilli() {
			delete(grants.pending, token)
		}
	}
	if len(grants.pending) >= desktopPreviewLimit {
		return nil, "origin_unavailable"
	}
	grants.pending[permit.Token] = desktopNotificationGrant{permit: permit, scope: scope}
	return &permit, ""
}

// ConsumeDesktopNotificationPreview is available only to the Mac host's native ABI.
// A claim is single-use even if the current scope or data no longer permits its preview.
func (c *Core) ConsumeDesktopNotificationPreview(token string) *desktopNotificationPreview {
	if !c.cfg.MacHost || len(token) != 32 {
		return nil
	}
	c.callMu.Lock()
	if c.callsClosed {
		c.callMu.Unlock()
		return nil
	}
	c.callWG.Add(1)
	c.callMu.Unlock()
	defer c.callWG.Done()

	if preview, found := c.takeMatterNotice(c.ctx, token); found {
		return preview
	}
	grants := &c.desktopNotificationGrants
	grants.Lock()
	grant, ok := grants.pending[token]
	delete(grants.pending, token)
	grants.Unlock()
	if !ok || grant.permit.ExpiresTS <= c.now().UnixMilli() {
		return nil
	}

	ctx, cancel := context.WithTimeout(c.ctx, 400*time.Millisecond)
	defer cancel()
	current, closeView, err := c.reads.ReadSnapshot(ctx)
	if err != nil {
		return nil
	}
	defer closeView()
	item, err := current.GetItem(ctx, grant.permit.ItemID)
	if err != nil || item == nil || item.ConversationID != grant.permit.ConversationID {
		return nil
	}
	conv, err := current.GetConversation(ctx, grant.permit.ConversationID)
	if err != nil || conv == nil || item.AccountID != conv.AccountID || conv.Muted && !item.MentionsMe ||
		conv.Archived && isEmailNetwork(conv.Network) || accountPrefsIn(ctx, current, item.AccountID).Muted {
		return nil
	}
	if item.SenderIdentityID != nil {
		if blocked, err := current.IdentityBlocked(ctx, *item.SenderIdentityID); err != nil || blocked {
			return nil
		}
	}
	if muted, err := current.EmailSenderMuted(ctx, item); err != nil || muted {
		return nil
	}
	category, noticeTS := c.itemNoticeCategory(ctx, conv, item)
	categories, err := notificationCategoriesIn(ctx, current)
	if err != nil || !categories.allows(category, noticeTS) {
		return nil
	}
	preview := desktopMessagePreview(item, conv, category, true)
	if preview == nil {
		return nil
	}
	prefs, err := current.Prefs(ctx, "")
	if err != nil {
		return nil
	}
	membership, err := current.LoadMembership(ctx)
	if err != nil {
		return nil
	}
	now := c.now()
	delivery := membership.Decide(conv, now, c.location(), store.ParseQuiet(prefs[quietPref]), false)
	scope, allowed := desktopPreviewScope(prefs, conv, membership, delivery)
	if !allowed || scope != grant.scope || grant.permit.ExpiresTS <= now.UnixMilli() ||
		c.desktopPreviewIncognito(ctx, current, conv) || ctx.Err() != nil {
		return nil
	}
	if grant.permit.AvatarHint != "" &&
		grant.permit.AvatarHint == c.desktopNotificationAvatarPath(ctx, current, item) {
		preview.SenderAvatarPath = grant.permit.AvatarHint
	}
	if ctx.Err() != nil || grant.permit.ExpiresTS <= c.now().UnixMilli() {
		return nil
	}
	return preview
}

func (c *Core) desktopNotificationAvatarPath(ctx context.Context, st *store.Store, item *store.Item) string {
	if item.SenderIdentityID == nil || (item.Kind != "message" && item.Kind != "email" && item.Kind != store.KindReactionActivity) {
		return ""
	}
	// Resolve only an existing on-device blob. Notification redemption never fetches a picture.
	uri := identityNotificationAvatarIn(ctx, st, *item.SenderIdentityID, item.Kind == "email")
	if uri == "" {
		return ""
	}
	path, _ := c.blobs.PathFor(id.ContentURIString(uri))
	return path
}

func (c *Core) desktopPreviewIncognito(ctx context.Context, st *store.Store, conv *store.Conversation) bool {
	c.mu.Lock()
	incognito := c.settings.Incognito || c.storyPrivacyUnknown
	c.mu.Unlock()
	if incognito {
		return true
	}
	if !store.IncognitoEligible(conv) {
		return false
	}
	show, err := st.ShowInIncognito(ctx, conv)
	return show || err != nil
}

// Only the committed incoming item can supply text. The desktop does not derive a
// preview from the general event or fall back to the conversation's last message.
func desktopMessagePreview(item *store.Item, conv *store.Conversation, category string, includeBody bool) *desktopNotificationPreview {
	if item.ID <= 0 || item.ConversationID != conv.ID || item.AccountID != conv.AccountID ||
		item.FromMe || item.Redacted || item.HasDeletedContent || item.ArchiveReadOnly || conv.ArchiveReadOnly ||
		conv.Request {
		return nil
	}
	if item.Kind == "tracking" {
		return desktopTrackingPreview(item, conv, category)
	}
	if item.Kind == "github" && includeBody {
		return desktopGitHubPreview(item, conv, category)
	}
	if category != noticeChat && category != noticeEmail {
		return nil
	}

	body, sender := "", item.SenderName
	switch item.Kind {
	case store.KindReactionActivity:
		body = "New reaction"
	case "email":
		if item.RelationType != "" || category != noticeEmail {
			return nil
		}
		mail, err := gmail.DecodePayload(item.Payload)
		if err != nil || mail.Unreadable || mail.AutoReply {
			return nil
		}
		if strings.TrimSpace(sender) == "" {
			sender = mail.From.Name
		}
		if strings.TrimSpace(sender) == "" {
			sender = mail.From.Addr
		}
		if !includeBody || otp.Score(otp.Input{Text: mail.Text, Subject: mail.Subject, Sender: mail.From.Addr,
			SenderName: sender, Network: conv.Network}) != nil {
			return nil
		}
		body = gmail.EmailSummary(mail.Subject, mail.Text)
		if body == "" && len(mail.Attachments) > 0 {
			body = "Attachment"
		}
		if strings.TrimSpace(sender) == "" {
			sender = "Email"
		}
	case "message":
		if item.RelationType != "" || category != noticeChat {
			return nil
		}
		switch item.EventType {
		case "m.sticker":
			body = "Sticker"
		case "m.room.message":
			var payload struct {
				MsgType string `json:"msgtype"`
			}
			if json.Unmarshal(item.Payload, &payload) != nil {
				return nil
			}
			switch payload.MsgType {
			case "m.text", "m.emote":
				if !includeBody || otp.Score(otp.Input{Text: item.Summary, SenderName: sender, Network: conv.Network}) != nil {
					return nil
				}
				body = item.Summary
			case "m.image":
				body = "Photo"
			case "m.video":
				body = "Video"
			case "m.audio":
				body = "Audio message"
			case "m.file":
				body = "File"
			default:
				return nil
			}
		default:
			return nil
		}
	default:
		return nil
	}
	title := strings.TrimSpace(sender)
	if title == "" {
		title = conv.Title
	} else if conv.Kind == "group" && conv.Title != "" && title != conv.Title {
		title += " · " + conv.Title
	}
	title = desktopPreviewLine(title, 100)
	body = desktopPreviewLine(body, 240)
	if title == "" || body == "" {
		return nil
	}
	return &desktopNotificationPreview{Title: title, Body: body}
}

func desktopTrackingPreview(item *store.Item, conv *store.Conversation, category string) *desktopNotificationPreview {
	if conv.Network != "tracking" || item.EventType != "most.tracking" || item.RelationType != "" {
		return nil
	}
	var payload struct {
		Source        string `json:"source"`
		Status        string `json:"status"`
		Authenticated bool   `json:"authenticated"`
	}
	if json.Unmarshal(item.Payload, &payload) != nil || !payload.Authenticated {
		return nil
	}
	var title, kind string
	switch category {
	case noticeShopping:
		title, kind = "Shopping", trk.KindDelivery
	case noticeFlights:
		title, kind = "Flight", trk.KindFlight
	case noticeRides:
		title, kind = "Ride or car rental", trk.KindRide
	case noticeStays:
		title, kind = "Stay", trk.KindLodging
	default:
		return nil
	}
	var body string
	switch payload.Source {
	case "reminder":
		body = desktopTrackingReminderLabel(category, payload.Status)
	case "email", "sms", "service":
		body = trk.StatusLabel(kind, payload.Status)
	}
	if body == "" {
		return nil
	}
	return &desktopNotificationPreview{Title: title, Body: body}
}

func desktopTrackingReminderLabel(category, status string) string {
	switch {
	case category == noticeFlights && status == "checkin":
		return "Check-in is open"
	case category == noticeFlights && status == "leave":
		return "Time to leave for the airport"
	case category == noticeRides && status == "pickup":
		return "Car pick-up soon"
	case category == noticeRides && status == "return":
		return "Car return soon"
	case category == noticeRides && status == "ride":
		return "Ride arriving soon"
	case category == noticeShopping && status == "return_window":
		return "Return window closing soon"
	default:
		return ""
	}
}

func desktopGitHubPreview(item *store.Item, conv *store.Conversation, category string) *desktopNotificationPreview {
	if conv.Network != github.Network || category != noticeChat || item.RelationType != "" {
		return nil
	}
	p, err := github.DecodePayload(item.Payload)
	if err != nil {
		return nil
	}
	var body string
	switch p.Type {
	case "opening":
		body = "New thread"
	case "comment", "review_comment":
		body = "New comment"
	case "review":
		body = github.ReviewLabel(p.ReviewState)
	case "ci_failed":
		body = "Checks failed"
	case "security_alert":
		body = "Security alert"
	case "release":
		body = "New release"
	default:
		return nil
	}
	title := desktopPreviewLine(conv.Title, 100)
	if title == "" {
		title = "GitHub"
	}
	return &desktopNotificationPreview{Title: title, Body: body}
}

func desktopPreviewLine(text string, limit int) string {
	text = text[:min(len(text), 4096)]
	text = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), r >= '\u202a' && r <= '\u202e', r >= '\u2066' && r <= '\u2069':
			return -1
		default:
			return r
		}
	}, text)
	runes := []rune(strings.Join(strings.Fields(text), " "))
	return string(runes[:min(len(runes), limit)])
}
