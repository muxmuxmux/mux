package api

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"most/core/devicesync"
	"most/core/people"
	"most/core/store"
)

const macMessagesAccount = "imessage:device"
const macMessageCaptionState = "caption-backfill-v1"

type macMessage struct {
	Row     int64    `json:"row"`
	GUID    string   `json:"guid"`
	Chat    string   `json:"chat"`
	Title   string   `json:"title"`
	Group   bool     `json:"group"`
	Sender  string   `json:"sender"`
	Members []string `json:"members"`
	FromMe  bool     `json:"from_me"`
	Time    int64    `json:"ts"`
	Body    string   `json:"body"`
	Files   []string `json:"files"`
}

func (c *Core) handleMacMessages(method string, raw json.RawMessage) (any, error) {
	ctx := c.ctx
	cursor, err := c.Store.SourceState(ctx, macMessagesAccount, "cursor")
	if err != nil {
		return nil, err
	}
	after, _ := strconv.ParseInt(cursor, 10, 64)
	if method == "imessage.cursor" {
		return after, nil
	}
	if method == "imessage.caption_plan" || method == "imessage.caption_page" {
		plan, err := c.macMessageCaptionPlan(after)
		if err != nil || method == "imessage.caption_plan" {
			return plan, err
		}
		return c.repairMacMessageCaptions(plan, raw)
	}
	p, err := parse[struct {
		After   int64        `json:"after"`
		Through int64        `json:"through"`
		Region  string       `json:"region"`
		Rows    []macMessage `json:"rows"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if p.After != after || p.Through < after || len(p.Rows) > 512 {
		return nil, errors.New("invalid Messages page")
	}
	for _, row := range p.Rows {
		if row.Row <= after || row.Row > p.Through || len(row.Members) > 128 || len(row.Files) > 32 {
			return nil, errors.New("invalid Messages row")
		}
	}
	if err := c.Store.UpsertAccount(ctx, &store.Account{
		ID: macMessagesAccount, Network: "imessage", Kind: "chat", RemoteName: "On this Mac",
		State: "CONNECTED",
	}); err != nil {
		return nil, err
	}
	account, err := c.reads.GetAccount(ctx, macMessagesAccount)
	if err != nil {
		return nil, err
	}
	changed := false
	members := map[macMessageMember]int64{}
	for _, row := range p.Rows {
		item, err := c.ingestMacMessage(row, p.Region, members)
		if err != nil {
			return nil, err
		}
		if item != nil {
			changed = true
			(*sink)(c).ItemAdded(ctx, item, false)
			if account != nil && account.CreatedTS > 0 && item.TS >= account.CreatedTS {
				(*sink)(c).QuietIncoming(ctx, item)
			}
		}
	}
	if err := c.Store.SetSourceState(ctx, macMessagesAccount, "cursor", strconv.FormatInt(p.Through, 10)); err != nil {
		return nil, err
	}
	if changed {
		c.markPeopleDirty()
		c.publishHubChanged()
	}
	c.publishAccount(macMessagesAccount)
	return p.Through, nil
}

type macMessageCaptionPlan struct {
	After int64 `json:"after"`
	Until int64 `json:"until"`
}

func (c *Core) macMessageCaptionPlan(imported int64) (macMessageCaptionPlan, error) {
	if imported <= 0 || c.deviceSync == nil || c.receiptPolicy().Incognito {
		return macMessageCaptionPlan{}, nil
	}
	hasHistoryPeer := false
	for _, peer := range c.deviceSync.Status().Peers {
		if peer.Purpose != devicesync.PurposeMessages {
			hasHistoryPeer = true
			break
		}
	}
	if !hasHistoryPeer {
		return macMessageCaptionPlan{}, nil
	}
	var plan macMessageCaptionPlan
	found, err := c.Store.SourceStateJSON(c.ctx, macMessagesAccount, macMessageCaptionState, &plan)
	if err != nil {
		return macMessageCaptionPlan{}, err
	}
	if !found {
		return macMessageCaptionPlan{Until: imported}, nil
	}
	if plan.After < 0 || plan.After > plan.Until || plan.Until > imported {
		return macMessageCaptionPlan{}, errors.New("invalid saved Messages caption cursor")
	}
	return plan, nil
}

func (c *Core) repairMacMessageCaptions(plan macMessageCaptionPlan, raw json.RawMessage) (int64, error) {
	page, err := parse[struct {
		After   int64        `json:"after"`
		Until   int64        `json:"until"`
		Through int64        `json:"through"`
		Rows    []macMessage `json:"rows"`
	}](raw)
	if err != nil {
		return 0, err
	}
	if plan.After >= plan.Until || page.After != plan.After || page.Until != plan.Until ||
		page.Through < plan.After || page.Through > plan.Until || len(page.Rows) > 512 {
		return 0, errors.New("invalid Messages caption page")
	}
	for _, row := range page.Rows {
		if row.Row <= plan.After || row.Row > page.Through || len(row.Files) > 32 {
			return 0, errors.New("invalid Messages caption row")
		}
	}
	for _, row := range page.Rows {
		if row.Chat == "" || row.GUID == "" || len(row.Files) == 0 {
			continue
		}
		chat := "imessage/chat/" + row.Chat
		message := "imessage/message/" + row.Chat + "/" + row.GUID
		if err := c.Store.RepairIMessageCaption(c.ctx, chat, message, row.Time, row.FromMe, row.renderedBody(), row.Body); err != nil {
			return 0, err
		}
	}
	if page.Through == plan.After {
		// The native page found no remaining rows before the recorded bound.
		page.Through = plan.Until
	}
	plan.After = page.Through
	return plan.After, c.Store.SetSourceStateJSON(c.ctx, macMessagesAccount, macMessageCaptionState, plan)
}

// macMessageMember is one address in one chat. A page records each once, with its identity.
type macMessageMember struct {
	conv    int64
	address string
}

func (c *Core) ingestMacMessage(row macMessage, region string, members map[macMessageMember]int64) (*store.Item, error) {
	ctx, st := c.ctx, c.Store
	if row.Chat == "" || row.GUID == "" || row.Time <= 0 || (strings.TrimSpace(row.Body) == "" && len(row.Files) == 0) {
		return nil, nil
	}
	native := "imessage/message/" + row.Chat + "/" + row.GUID
	if found, err := st.ItemByNativeID(ctx, native); found != nil || err != nil {
		return nil, err
	}
	kind := "dm"
	title := row.Title
	if row.Group {
		kind = "group"
		if title == "" {
			title = "iMessage group"
		}
	} else if title == "" && len(row.Members) == 1 {
		title = row.Members[0]
	}
	conv, _, err := st.EnsureConversation(ctx, "imessage/chat/"+row.Chat, macMessagesAccount, kind)
	if err != nil {
		return nil, err
	}
	if err = st.SetConversationTitle(ctx, conv, title); err != nil {
		return nil, err
	}
	var sender *int64
	for _, address := range append(row.Members, row.Sender) {
		member := macMessageMember{conv, address}
		if id, recorded := members[member]; recorded {
			if !row.FromMe && address == row.Sender {
				sender = &id
			}
			continue
		}
		// A number written without its country code is read in the Mac's region.
		value, key := people.NormalizePhoneValid(address, region), "phone"
		if people.HasCountryCode(address) {
			value = people.NormalizePhone(address, region)
		}
		if strings.Contains(address, "@") {
			value, key = people.NormalizeEmail(address), "email"
		}
		if value == "" {
			continue
		}
		id, _, err := st.EnsureIdentity(ctx, "imessage", key+"/"+value, "")
		if err != nil {
			return nil, err
		}
		if err = st.AddIdentityKey(ctx, id, key, value); err != nil {
			return nil, err
		}
		if err = st.SetIdentityName(ctx, id, value); err != nil {
			return nil, err
		}
		if _, err = people.Resolve(ctx, st, id); err != nil {
			return nil, err
		}
		if err = st.AddConversationIdentity(ctx, conv, id); err != nil {
			return nil, err
		}
		members[member] = id
		if !row.FromMe && address == row.Sender {
			sender = &id
		}
	}
	body := row.renderedBody()
	payload, err := json.Marshal(map[string]string{"msgtype": "m.text", "body": body, "imessage_original_text": row.Body})
	if err != nil {
		return nil, err
	}
	item := &store.Item{AccountID: macMessagesAccount, ConversationID: conv, Kind: "message", EventType: "m.room.message",
		NativeID: native, TS: row.Time, FromMe: row.FromMe, SenderIdentityID: sender, Summary: body, Payload: payload}
	saved, err := st.InsertItem(ctx, item, false)
	if !saved {
		return nil, err
	}
	return item, err
}

func (row macMessage) renderedBody() string {
	body := row.Body
	if len(row.Files) != 0 {
		if body != "" {
			body += "\n"
		}
		body += "Attachments: " + strings.Join(row.Files, ", ")
	}
	return body
}
