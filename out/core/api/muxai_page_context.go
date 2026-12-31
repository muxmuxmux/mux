package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"math"
	"strings"
	"time"

	"most/core/muxai"
	"most/core/prompts"
	"most/core/store"
	"most/core/toolbroker"
)

const (
	muxAIPageGroupLimit = 24
	muxAIMapImageLimit  = 4 << 20
	muxAIMapImageSide   = 1536
)

var errMuxAIPageUnavailable = errors.New("the selected page context is no longer available in this profile")

type muxAIPageOccurrence struct {
	AccountID  string `json:"account_id"`
	CalendarID string `json:"calendar_id"`
	EventID    string `json:"event_id"`
	Start      *int64 `json:"start"`
}

type muxAIMapViewport struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
	Zoom      *float64 `json:"zoom"`
}

func (v muxAIMapViewport) valid() bool {
	return v.Latitude != nil && v.Longitude != nil && v.Zoom != nil &&
		math.Abs(*v.Latitude) <= 90 && math.Abs(*v.Longitude) <= 180 && *v.Zoom >= 0 && *v.Zoom <= 24
}

type muxAIPageReference struct {
	Page             string               `json:"page"`
	PageID           string               `json:"page_id,omitempty"`
	GroupID          int64                `json:"group_id"`
	ConversationIDs  []int64              `json:"conversation_ids"`
	ConversationID   int64                `json:"conversation_id"`
	PersonID         int64                `json:"person_id"`
	ItemID           int64                `json:"item_id"`
	EventID          int64                `json:"event_id"`
	Occurrence       *muxAIPageOccurrence `json:"calendar_occurrence"`
	Date             string               `json:"date"`
	PlaceID          string               `json:"place_id"`
	Latitude         *float64             `json:"latitude"`
	Longitude        *float64             `json:"longitude"`
	PlaceLabel       string               `json:"place_label"`
	Viewport         *muxAIMapViewport    `json:"viewport,omitempty"`
	RecentMessageIDs []int64              `json:"recent_message_ids,omitempty"`
}

func (p muxAIPageReference) validate() error {
	invalid := errors.New("invalid Mux AI page context")
	if p.Page != "generic" && p.PageID != "" {
		return invalid
	}
	if p.ConversationID < 0 || p.PersonID < 0 || p.ItemID < 0 || p.EventID < 0 || p.GroupID < 0 {
		return invalid
	}
	isGroup := p.Page == "group_chat" || p.Page == "group_profile"
	if !isGroup && p.GroupID != 0 || !isGroup && p.Page != "person_chat" && len(p.ConversationIDs) != 0 {
		return invalid
	}
	mapPlace := p.PlaceID != "" || p.PlaceLabel != "" || p.Latitude != nil || p.Longitude != nil
	if p.Page != "map" && mapPlace || p.Page != "calendar" && (p.Date != "" || p.EventID != 0 || p.Occurrence != nil) {
		return invalid
	}
	switch p.Page {
	case "generic":
		if muxAIGenericPageLabels[p.PageID] == "" || p.ConversationID != 0 || p.ItemID != 0 || p.PersonID != 0 {
			return invalid
		}
	case "chat", "email":
		if p.ConversationID == 0 || p.PersonID != 0 {
			return invalid
		}
	case "group_chat", "group_profile":
		if p.GroupID == 0 || len(p.ConversationIDs) == 0 || len(p.ConversationIDs) > muxAIPageGroupLimit ||
			p.ConversationID != 0 || p.ItemID != 0 || p.PersonID != 0 {
			return invalid
		}
	case "person_chat", "person_profile", "calendar", "map":
		if p.ConversationID != 0 || p.ItemID != 0 || (p.PersonID != 0 && p.Page == "calendar") ||
			(p.PersonID == 0 && (p.Page == "person_chat" || p.Page == "person_profile")) {
			return invalid
		}
	default:
		return invalid
	}
	if len(p.ConversationIDs) > muxAIPageGroupLimit {
		return invalid
	}
	seen := map[int64]bool{}
	for _, id := range p.ConversationIDs {
		if id <= 0 || seen[id] {
			return invalid
		}
		seen[id] = true
	}
	if len(p.RecentMessageIDs) > muxAIPageRecentLimit {
		return invalid
	}
	if len(p.RecentMessageIDs) > 0 {
		if p.Page != "chat" && p.Page != "person_chat" && p.Page != "group_chat" ||
			p.Page == "person_chat" && len(p.ConversationIDs) == 0 {
			return invalid
		}
		clear(seen)
		for _, id := range p.RecentMessageIDs {
			if id <= 0 || seen[id] {
				return invalid
			}
			seen[id] = true
		}
	}
	if o := p.Occurrence; o != nil {
		if p.EventID != 0 || o.Start == nil || o.AccountID == "" || o.CalendarID == "" || o.EventID == "" ||
			len(o.AccountID) > 512 || len(o.CalendarID) > 512 || len(o.EventID) > 512 {
			return invalid
		}
	}
	if p.Date != "" {
		if date, err := time.Parse(time.DateOnly, p.Date); err != nil || date.Year() < 1 || date.Format(time.DateOnly) != p.Date {
			return invalid
		}
	}
	if (p.Latitude == nil) != (p.Longitude == nil) || (p.Latitude != nil &&
		(math.IsNaN(*p.Latitude) || math.IsNaN(*p.Longitude) || math.Abs(*p.Latitude) > 90 || math.Abs(*p.Longitude) > 180)) {
		return invalid
	}
	if p.Viewport != nil && (p.Page != "map" || !p.Viewport.valid()) {
		return invalid
	}
	if len(p.PlaceID) > 256 || len(p.PlaceLabel) > 1024 || (p.PlaceID != "" && p.PersonID == 0) {
		return invalid
	}
	return nil
}

// The source identity stays local. A reused Store row cannot silently retarget a request.
type muxAIPageIdentity struct {
	conversation string
	item         string
	person       string
	group        string
	recent       string
}

type muxAIPageAttachment struct {
	identity muxAIPageIdentity
	text     string
}

func (c *Core) resolveMuxAIPage(ctx context.Context, profile string, page muxAIPageReference) (muxAIPageAttachment, error) {
	if err := c.checkCompareProfile(ctx, profile); err != nil {
		return muxAIPageAttachment{}, err
	}
	if c.receiptPolicy().Incognito {
		return muxAIPageAttachment{}, errors.New("page context is unavailable in Incognito")
	}
	if c.AssistantApprovalPolicy().Decide(toolbroker.GroupRead) != toolbroker.DecisionAllow {
		return muxAIPageAttachment{}, errors.New("allow Mux AI to read in its permissions to use page context")
	}
	attachment := muxAIPageAttachment{}
	data := map[string]any{"page": page.Page}
	if page.Page == "generic" {
		label := muxAIGenericPageLabels[page.PageID]
		if label == "" || !c.appVisible() {
			return attachment, errMuxAIPageUnavailable
		}
		data["page_id"], data["page_label"] = page.PageID, label
	}
	if occurrence := page.Occurrence; occurrence != nil {
		id, err := c.reads.CalendarOccurrenceItemID(ctx, occurrence.AccountID, occurrence.CalendarID, occurrence.EventID, *occurrence.Start)
		if err != nil {
			return attachment, err
		}
		page.EventID = id
	}
	if page.Date != "" {
		data["displayed_date"] = page.Date
	}
	if page.ConversationID != 0 || page.EventID != 0 || page.PersonID != 0 || page.GroupID != 0 {
		members, err := c.reads.LoadMembership(ctx)
		if err != nil {
			return attachment, err
		}
		if page.ConversationID != 0 || page.EventID != 0 {
			if err := c.muxAIPageSource(ctx, members, profile, page, &attachment.identity, data); err != nil {
				return attachment, err
			}
		}
		if page.GroupID != 0 {
			group, err := c.muxAIPageGroup(ctx, members, profile, page, data)
			if err != nil {
				return attachment, err
			}
			attachment.identity.group = group
		}
		if page.PersonID != 0 {
			owner, err := c.reads.ArchivePersonScope(ctx, page.PersonID)
			if err != nil {
				return attachment, err
			}
			if owner != "" && !c.archiveProfileAllows(ctx, profile, owner) {
				return attachment, errMuxAIPageUnavailable
			}
			person, view, err := c.resolveFollowupLink(ctx, members, profile, store.InboxFollowupLink{Kind: "person", ID: page.PersonID})
			if err != nil {
				return attachment, errMuxAIPageUnavailable
			}
			attachment.identity.person = person.Anchor
			data["person_id"] = idStr(page.PersonID)
			data["person_name"], _ = clip(view.Title, 240)
			if page.Page == "person_chat" && len(page.ConversationIDs) > 0 {
				thread, err := c.muxAIPagePersonChat(ctx, members, profile, page, data)
				if err != nil {
					return attachment, err
				}
				attachment.identity.conversation = thread
			}
		}
		if len(page.RecentMessageIDs) > 0 {
			recent, fingerprint, err := c.muxAIPageRecentMessages(ctx, members, profile, page)
			if err != nil {
				return attachment, err
			}
			if len(recent) > 0 {
				data["recent_messages"] = recent
			}
			attachment.identity.recent = fingerprint
		}
	}
	if page.Page == "map" {
		if page.Viewport != nil {
			if !c.appVisible() {
				return attachment, errMuxAIPageUnavailable
			}
			data["map_viewport"] = page.Viewport
		}
		location := map[string]any{}
		if page.PlaceID != "" {
			if c.graph == nil {
				return attachment, errMuxAIPageUnavailable
			}
			_, places, err := c.graph.FocusMapPerson(ctx, page.PersonID)
			if err != nil {
				return attachment, err
			}
			if len(places) == 0 {
				_, places, err = c.graph.FocusArchiveMapPerson(ctx, page.PersonID, profile)
				if err != nil {
					return attachment, err
				}
			}
			found := false
			for _, place := range places {
				if place.ID == page.PlaceID {
					found = true
					location["place_id"] = page.PlaceID
					break
				}
			}
			if !found {
				return attachment, errMuxAIPageUnavailable
			}
		}
		if page.PlaceLabel != "" {
			location["label"], _ = clip(page.PlaceLabel, 320)
		}
		if page.Latitude != nil {
			location["latitude"], location["longitude"] = *page.Latitude, *page.Longitude
		}
		if len(location) != 0 {
			data["focused_location"] = location
		}
	}
	encoded, err := json.Marshal(data)
	if err == nil {
		attachment.text, err = prompts.Render("muxai/interactive/includes/page-context.mustache", map[string]any{"json": string(encoded)})
	}
	return attachment, err
}

func (c *Core) muxAIPageSource(ctx context.Context, members *store.Membership, profile string, page muxAIPageReference, identity *muxAIPageIdentity, data map[string]any) error {
	convID, itemID := page.ConversationID, page.ItemID
	if page.EventID != 0 {
		itemID = page.EventID
	}
	var item *store.Item
	var err error
	if itemID != 0 {
		item, err = c.reads.AnalyzerUnredactedItem(ctx, itemID)
		if err != nil {
			return err
		}
		if item == nil {
			return errMuxAIPageUnavailable
		}
		if page.EventID != 0 {
			convID = item.ConversationID
		}
	}
	conv, err := c.reads.GetConversation(ctx, convID)
	if err != nil {
		return err
	}
	if conv == nil || !members.In(conv, profile) || conv.Request || muxAIConversation(conv) {
		return errMuxAIPageUnavailable
	}
	if store.IncognitoEligible(conv) {
		hidden, err := c.reads.ShowInIncognito(ctx, conv)
		if err != nil || hidden {
			return errMuxAIPageUnavailable
		}
	}
	identity.conversation = followupSourceFingerprint(conv.AccountID, conv.NativeID)
	data["network_id"], data["source_account_id"] = conv.Network, conv.AccountID
	if page.EventID != 0 {
		payload, ok := eventPayload(item)
		if !ok || !muxAILinkItemMatches(conv, item, "event") {
			return errMuxAIPageUnavailable
		}
		allowed, err := analyzerSourceAllowed(ctx, c.reads, members, profile, conv)
		if err != nil || !allowed {
			return errMuxAIPageUnavailable
		}
		data["calendar_ref"], data["event_ref"] = calendarRef(conv.AccountID, payload.CalendarID), idStr(item.ID)
		data["event_title"], _ = clip(payload.Title, 240)
		data["start_ms"], data["end_ms"], data["all_day"] = payload.Start, payload.End, payload.AllDay
	} else {
		kind, domain := "message", toolbroker.ScopeChats
		if page.Page == "email" {
			kind, domain = "email", toolbroker.ScopeEmail
		}
		if chatDomain(conv) != domain || (item != nil && !muxAILinkItemMatches(conv, item, kind)) {
			return errMuxAIPageUnavailable
		}
		data["chat_id"] = idStr(conv.ID)
		data["title"], _ = clip(conv.Title, 240)
		if item != nil {
			data["item_id"] = idStr(item.ID)
		}
	}
	if item != nil {
		identity.item = item.NativeID
	}
	return nil
}

func (c *Core) muxAIPageGroup(ctx context.Context, members *store.Membership, profile string, page muxAIPageReference, data map[string]any) (string, error) {
	anchor, err := c.reads.GetConversation(ctx, page.GroupID)
	if err != nil {
		return "", err
	}
	if anchor == nil || anchor.ThreadKind != "group" || (anchor.ThreadGroupID != nil && *anchor.ThreadGroupID != page.GroupID) {
		return "", errMuxAIPageUnavailable
	}
	type route struct {
		ID      string `json:"chat_id"`
		Account string `json:"source_account_id"`
		Network string `json:"network_id"`
		Title   string `json:"title"`
	}
	var visible []route
	native := []string{followupSourceFingerprint(anchor.AccountID, anchor.NativeID)}
	for _, id := range page.ConversationIDs {
		conv, err := c.reads.GetConversation(ctx, id)
		if err != nil {
			return "", err
		}
		if conv == nil || conv.ThreadKind != "group" ||
			(id != page.GroupID && (conv.ThreadGroupID == nil || *conv.ThreadGroupID != page.GroupID)) {
			return "", errMuxAIPageUnavailable
		}
		if !members.In(conv, profile) || chatDomain(conv) == "" || conv.Request {
			continue
		}
		if store.IncognitoEligible(conv) {
			hidden, err := c.reads.ShowInIncognito(ctx, conv)
			if err != nil || hidden {
				continue
			}
		}
		title, _ := clip(conv.Title, 120)
		visible = append(visible, route{ID: idStr(id), Account: conv.AccountID, Network: conv.Network, Title: title})
		native = append(native, followupSourceFingerprint(conv.AccountID, conv.NativeID))
	}
	if len(visible) == 0 {
		return "", errMuxAIPageUnavailable
	}
	data["group_id"], data["visible_chats"] = idStr(page.GroupID), visible
	return strings.Join(native, "."), nil
}

func (c *Core) muxAIPagePersonChat(ctx context.Context, members *store.Membership, profile string, page muxAIPageReference, data map[string]any) (string, error) {
	var visible []map[string]string
	var identities []string
	for _, id := range page.ConversationIDs {
		cv, err := c.reads.GetConversation(ctx, id)
		if err != nil {
			return "", err
		}
		if cv == nil || cv.ThreadKind != "person" || cv.ThreadPersonID == nil || *cv.ThreadPersonID != page.PersonID {
			return "", errMuxAIPageUnavailable
		}
		identity, err := muxAIInstructionConversationIdentity(ctx, c.reads, members, profile, cv)
		if err != nil {
			return "", err
		}
		if identity == "" {
			continue
		}
		title, _ := clip(cv.Title, 120)
		visible = append(visible, map[string]string{"chat_id": idStr(id), "title": title,
			"source_account_id": cv.AccountID, "network_id": cv.Network})
		identities = append(identities, identity)
	}
	if len(visible) == 0 {
		return "", errMuxAIPageUnavailable
	}
	data["visible_chats"] = visible
	return strings.Join(identities, "."), nil
}

func (c *Core) handleMuxAIAskFromPage(ctx context.Context, raw json.RawMessage) (any, error) {
	if len(raw) > (muxAIMapImageLimit+2)/3*4+(64<<10) {
		return nil, errors.New("the Mux AI page attachment is too large")
	}
	p, err := parse[struct {
		ProfileID string          `json:"profile_id"`
		Text      string          `json:"text"`
		Context   json.RawMessage `json:"context"`
		MapPNG    []byte          `json:"map_png,omitempty"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.Text) == "" || len(p.Text) > 32768 {
		return nil, errors.New("enter a request of up to 32 KiB for Mux AI")
	}
	page, err := parse[muxAIPageReference](p.Context)
	if err != nil {
		return nil, err
	}
	if err := page.validate(); err != nil {
		return nil, err
	}
	if (page.Viewport != nil) != (len(p.MapPNG) > 0) {
		return nil, errors.New("a map image needs its exact visible viewport")
	}
	var image *muxai.Attachment
	if len(p.MapPNG) > 0 {
		if len(p.MapPNG) > muxAIMapImageLimit {
			return nil, errors.New("the map image is too large for Mux AI")
		}
		config, err := png.DecodeConfig(bytes.NewReader(p.MapPNG))
		if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > muxAIMapImageSide || config.Height > muxAIMapImageSide {
			return nil, errors.New("Mux AI couldn't read the captured map image")
		}
		image = muxai.InlinePageImage("Map view.png", p.MapPNG)
	}
	if page.Page == "generic" {
		fields, err := parse[map[string]json.RawMessage](p.Context)
		if err != nil || len(fields) != 2 || fields["page"] == nil || fields["page_id"] == nil {
			return nil, errors.New("a generic Mux AI page accepts only its page kind and identifier")
		}
	}
	attachment, err := c.resolveMuxAIPage(ctx, p.ProfileID, page)
	if err != nil {
		return nil, err
	}
	history, err := c.muxAIHistory()
	if err != nil {
		return nil, err
	}
	var imageSelection muxAISelection
	if image != nil {
		// Resolving the provider saves a ChatGPT sign-in's default model on its first turn, which
		// renews the selection. The image is bound to the selection as it stands after that.
		if _, _, _, err := c.muxAISelected(); err != nil {
			return nil, err
		}
		_, imageSelection = c.muxAIProviders()
	}
	turnID, itemID, err := c.startMuxAIWithContext(history, p.ProfileID, p.Text, false, image != nil, page.PageID, func(turn *muxai.Turn) {
		turn.ValidateScope = func(ctx context.Context) error {
			current, err := c.resolveMuxAIPage(ctx, p.ProfileID, page)
			if err != nil {
				return err
			}
			if current.identity != attachment.identity {
				return errMuxAIPageUnavailable
			}
			if image != nil {
				_, currentSelection := c.muxAIProviders()
				if currentSelection != imageSelection {
					return errors.New("The selected Mux AI provider changed. Review the map and send again.")
				}
			}
			return nil
		}
		previous := turn.ContextItems
		turn.ContextItems = func(ctx context.Context) ([]muxai.Item, error) {
			var items []muxai.Item
			if previous != nil {
				var err error
				items, err = previous(ctx)
				if err != nil {
					return nil, err
				}
			}
			items = append(items, muxai.Item{ID: turn.Principal.TurnID + "_page", Kind: muxai.KindUser,
				Trust: muxai.TrustQuotedData, Text: attachment.text})
			if image != nil {
				items = append(items, muxai.Item{ID: turn.Principal.TurnID + "_map_image", Kind: muxai.KindUser,
					Trust: muxai.TrustQuotedData, Attachment: image})
			}
			return items, nil
		}
		switch page.Page {
		case "chat", "email":
			c.bindMuxAIConversationInstructions(turn, []int64{page.ConversationID}, muxAIConversationInstructionTarget{}, false)
		case "group_chat", "group_profile":
			c.bindMuxAIConversationInstructions(turn, page.ConversationIDs, muxAIConversationInstructionTarget{GroupID: page.GroupID}, false)
		case "person_chat":
			c.bindMuxAIConversationInstructions(turn, page.ConversationIDs, muxAIConversationInstructionTarget{PersonID: page.PersonID}, false)
		}
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"conversation_id": history.ConvID, "turn_id": turnID, "item_id": itemID}, nil
}
