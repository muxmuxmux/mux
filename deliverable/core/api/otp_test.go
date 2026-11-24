package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"most/core/store"
)

// TestSinkOTP: a code in a new incoming message rides on its item.added event (views.md "One-time
// codes"); an old message, a muted chat, the user's own message and the setting turned off get none,
// and automatic copying follows its setting.
func TestSinkOTP(t *testing.T) {
	ctx := context.Background()
	c, events := newBareCore(t)
	st := c.Store
	_ = st.UpsertAccount(ctx, &store.Account{ID: "gmessages:1", Kind: "chat", Network: "gmessages"})
	conv := func(native string) int64 {
		id, _, err := st.EnsureConversation(ctx, native, "gmessages:1", "dm")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	bank, muted := conv("!bank:most.local"), conv("!muted:most.local")
	_ = st.SetConversationMuted(ctx, muted, true)
	now := time.Now().UnixMilli()
	body := func(s string) json.RawMessage {
		b, _ := json.Marshal(map[string]string{"msgtype": "m.text", "body": s})
		return b
	}
	const text = "Your Revolut code is 123456. Don't share it with anyone."
	add := func(convID int64, native string, ts int64, fromMe bool) map[string]any {
		(*sink)(c).ItemAdded(ctx, &store.Item{ID: int64(len(native)), ConversationID: convID, NativeID: native, Kind: "message",
			TS: ts, FromMe: fromMe, Summary: text, Payload: body(text)}, true)
		all := events()
		for i := len(all) - 1; i >= 0; i-- {
			if all[i]["type"] == "item.added" {
				return all[i]
			}
		}
		t.Fatal("no item.added")
		return nil
	}

	evt := add(bank, "$fresh", now, false)
	code, _ := evt["otp"].(map[string]any)
	if code == nil || code["code"] != "123456" || code["display"] != "123 456" || code["issuer"] != "Revolut" || code["confidence"] != "high" {
		t.Fatalf("otp = %v", evt["otp"])
	}
	if code["auto_copy"] == true {
		t.Error("auto_copy is on without the setting")
	}
	if exp, _ := code["expires_at"].(float64); int64(exp) < now+9*60*1000 {
		t.Errorf("expires_at = %v, want about 10 minutes", exp)
	}
	for name, e := range map[string]map[string]any{
		"old":   add(bank, "$old", now-20*60*1000, false),
		"muted": add(muted, "$muted", now, false),
		"mine":  add(bank, "$mine", now, true),
	} {
		if e["otp"] != nil {
			t.Errorf("%s: otp = %v, want none", name, e["otp"])
		}
	}

	on, off := true, false
	if err := c.setPrivacy(privacyParams{OTPAutoCopy: &on}); err != nil {
		t.Fatal(err)
	}
	if code, _ := add(bank, "$auto", now, false)["otp"].(map[string]any); code == nil || code["auto_copy"] != true {
		t.Errorf("auto_copy not set with the setting on: %v", code)
	}
	if err := c.setPrivacy(privacyParams{OTPCodes: &off}); err != nil {
		t.Fatal(err)
	}
	if e := add(bank, "$offf", now, false); e["otp"] != nil {
		t.Errorf("otp with detection off: %v", e["otp"])
	}
	if v := c.settingsView(); v["otp_codes"] != false || v["otp_auto_copy"] != true {
		t.Errorf("settings view: %v", v)
	}
}

// TestOTPNeverLogged: the item.added event carries the code under "otp", which the log redactor
// masks, so an event that reached the log would not show it (safety.md).
func TestOTPNeverLogged(t *testing.T) {
	line, _ := json.Marshal(map[string]any{"level": "info", "evt": map[string]any{"otp": &otpEvent{Code: "482913", Display: "482 913"}}})
	out, err := redactLine(line)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "482913") || strings.Contains(string(out), "482 913") {
		t.Fatalf("code in the log: %s", out)
	}
}
