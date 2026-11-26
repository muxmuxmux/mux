// Package androidsms copies eligible rows of the Android SMS provider into the local inbox.
package androidsms

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"most/core/people"
	"most/core/store"
)

const (
	Network            = "androidsms"
	AccountID          = Network + ":device"
	Standby            = "SMS_STANDBY"
	cursorKey          = "last_id"
	conversationPrefix = Network + "/thread/"
	Inbox              = 1
	Sent               = 2
	BatchSize          = 128
)

// Row is one sent or received plain SMS as Android reports it.
type Row struct {
	ID      int64  `json:"id"`
	Date    int64  `json:"date"`
	Type    int    `json:"type"`
	Address string `json:"address"`
	Body    string `json:"body"`
}

type Status struct {
	Enabled bool   `json:"enabled"`
	Active  bool   `json:"active"`
	AfterID int64  `json:"after_id"`
	State   string `json:"state,omitempty"`
}

func bridgeReady(ctx context.Context, st *store.Store) (bool, error) {
	var ready bool
	err := st.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM most_account
		WHERE network = 'gmessages' AND state IN ('CONNECTED', 'BACKFILLING', 'CONNECTING', 'STARTING'))`).Scan(&ready)
	return ready, err
}

func State(ctx context.Context, st *store.Store) (Status, error) {
	acc, err := st.GetAccount(ctx, AccountID)
	if err != nil || acc == nil {
		return Status{}, err
	}
	ready, err := bridgeReady(ctx, st)
	if err != nil {
		return Status{}, err
	}
	last, err := st.SourceState(ctx, AccountID, cursorKey)
	if err != nil {
		return Status{}, err
	}
	id, _ := strconv.ParseInt(last, 10, 64)
	return Status{Enabled: true, Active: !ready && acc.State == "CONNECTED", AfterID: id, State: acc.State}, nil
}

// RefreshAccess records the platform's actual access and the bridge's current availability.
func RefreshAccess(ctx context.Context, st *store.Store, granted, providerError bool) (Status, bool, error) {
	acc, err := st.GetAccount(ctx, AccountID)
	if err != nil || acc == nil {
		return Status{}, false, err
	}
	ready, err := bridgeReady(ctx, st)
	if err != nil {
		return Status{}, false, err
	}
	state, message := "CONNECTED", ""
	switch {
	case !granted:
		state, message = "ACCESS_OFF", "SMS access off"
	case ready:
		state, message = Standby, "Google Messages is connected or syncing"
	case providerError:
		state, message = "UNKNOWN_ERROR", "Android's SMS provider could not be read"
	}
	changed, err := st.SetAccountState(ctx, AccountID, state, "", message, "")
	if err != nil {
		return Status{}, false, err
	}
	status, err := State(ctx, st)
	return status, changed, err
}

func Enable(ctx context.Context, st *store.Store) error {
	return st.UpsertAccount(ctx, &store.Account{ID: AccountID, Kind: "sms", Network: Network, LoginID: "device", RemoteName: "On this phone"})
}

var senderID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._&-]{0,29}$`)
var dialable = regexp.MustCompile(`^\+[1-9][0-9]{5,14}$`)

func addressOf(raw, region string) (key, phone string) {
	raw = strings.TrimSpace(raw)
	if phone := people.NormalizePhone(raw, region); phone != "" {
		return phone, phone
	}
	if senderID.MatchString(raw) {
		return "sender:" + strings.ToUpper(raw), ""
	}
	return "", ""
}

func ComposeNumber(conv *store.Conversation) string {
	if conv.AccountID != AccountID {
		return ""
	}
	key, ok := strings.CutPrefix(conv.NativeID, conversationPrefix)
	if !ok || !dialable.MatchString(key) {
		return ""
	}
	return key
}

// Sync accepts one provider page after opt-in. Inactive requests cannot advance the cursor.
func Sync(ctx context.Context, st *store.Store, region string, rows []Row) (Status, []*store.Item, error) {
	status, err := State(ctx, st)
	if err != nil || !status.Active {
		return status, nil, err
	}
	if len(rows) > BatchSize {
		return status, nil, errors.New("SMS page is too large")
	}
	var items []*store.Item
	for _, row := range rows {
		if row.ID <= status.AfterID {
			continue
		}
		item, err := insert(ctx, st, row, region)
		if err != nil {
			return status, nil, err
		}
		if item != nil {
			items = append(items, item)
		}
		status.AfterID = row.ID
	}
	if err = st.SetSourceState(ctx, AccountID, cursorKey, strconv.FormatInt(status.AfterID, 10)); err != nil {
		return status, items, err
	}
	status, err = State(ctx, st)
	return status, items, err
}

func insert(ctx context.Context, st *store.Store, row Row, region string) (*store.Item, error) {
	if row.Date <= 0 || strings.TrimSpace(row.Body) == "" || (row.Type != Inbox && row.Type != Sent) {
		return nil, nil
	}
	key, phone := addressOf(row.Address, region)
	if key == "" {
		return nil, nil
	}
	native := Network + "/message/" + strconv.FormatInt(row.ID, 10) + "/" + strconv.FormatInt(row.Date, 10)
	if existing, err := st.ItemByNativeID(ctx, native); err != nil || existing != nil {
		return nil, err
	}
	name := strings.TrimSpace(row.Address)
	if phone != "" {
		name = phone
	}
	identity, _, err := st.EnsureIdentity(ctx, Network, key, "")
	if err != nil {
		return nil, err
	}
	if phone != "" {
		if err = st.AddIdentityKey(ctx, identity, "phone", phone); err != nil {
			return nil, err
		}
	}
	if err = st.SetIdentityName(ctx, identity, name); err != nil {
		return nil, err
	}
	if _, err = people.Resolve(ctx, st, identity); err != nil {
		return nil, err
	}
	conv, _, err := st.EnsureConversation(ctx, conversationPrefix+key, AccountID, "dm")
	if err != nil {
		return nil, err
	}
	if err = st.AddConversationIdentity(ctx, conv, identity); err != nil {
		return nil, err
	}
	if err = st.SetConversationTitle(ctx, conv, name); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(map[string]string{"msgtype": "m.text", "body": row.Body})
	if err != nil {
		return nil, err
	}
	item := &store.Item{AccountID: AccountID, ConversationID: conv, Kind: "message", EventType: "m.room.message",
		NativeID: native, TS: row.Date, FromMe: row.Type == Sent, Summary: row.Body, Payload: payload}
	if !item.FromMe {
		item.SenderIdentityID = &identity
	}
	inserted, err := st.InsertItem(ctx, item, false)
	if !inserted || err != nil {
		return nil, err
	}
	return item, nil
}
