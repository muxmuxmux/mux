//go:build !no_telegram

package networks

import (
	"testing"
	"time"

	"go.mau.fi/mautrix-telegram/pkg/gotd/tg"
)

func TestTelegramPresenceIsOnlineOnlyForOnlineStatus(t *testing.T) {
	expires := int(time.Unix(1_800_000_300, 0).Unix())
	evt, ok := telegramPresence(&tg.Updates{Updates: []tg.UpdateClass{
		&tg.UpdateUserStatus{UserID: 101, Status: &tg.UserStatusOnline{Expires: expires}},
		&tg.UpdateUserStatus{UserID: 102, Status: &tg.UserStatusOffline{WasOnline: expires}},
		&tg.UpdateUserStatus{UserID: 103, Status: &tg.UserStatusRecently{}},
		&tg.UpdateUserStatus{UserID: 104, Status: &tg.UserStatusEmpty{}},
		&tg.UpdateNewMessage{},
	}})
	if !ok || evt.Network != "telegram" || len(evt.Contacts) != 4 {
		t.Fatalf("event = %+v", evt)
	}
	if c := evt.Contacts[0]; c.NativeID != "101" || !c.Online || c.Expires.Unix() != int64(expires) {
		t.Fatalf("online contact = %+v", c)
	}
	for _, c := range evt.Contacts[1:] {
		if c.Online {
			t.Fatalf("%s counted as online", c.NativeID)
		}
	}
	if _, ok := telegramPresence(&tg.UpdateShort{Update: &tg.UpdateNewMessage{}}); ok {
		t.Fatal("a batch without status updates produced presence")
	}
}
