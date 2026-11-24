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

// TestOTPRules: Not a code rules leave a message's code out, the recent detections keep a masked
// code, the explanation says why, and mail older than 10 minutes never offers one (views.md
// "One-time codes").
func TestOTPRules(t *testing.T) {
	ctx := context.Background()
	c, events := newBareCore(t)
	st := c.Store
	_ = st.UpsertAccount(ctx, &store.Account{ID: "gmessages:1", Kind: "chat", Network: "gmessages"})
	convID, _, err := st.EnsureConversation(ctx, "!shop:most.local", "gmessages:1", "dm")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	const text = "Your Example login code: 120934. Valid for 5 minutes."
	body, _ := json.Marshal(map[string]string{"msgtype": "m.text", "body": text})
	var n int64
	seq := 0
	add := func(ts int64) map[string]any {
		seq++
		it := &store.Item{ConversationID: convID, NativeID: "$otp" + jsonInt(int64(seq)), Kind: "message", TS: ts, Summary: text, Payload: body}
		if _, err := st.InsertItem(ctx, it, true); err != nil {
			t.Fatal(err)
		}
		n = it.ID
		(*sink)(c).ItemAdded(ctx, it, true)
		all := events()
		for i := len(all) - 1; i >= 0; i-- {
			if all[i]["type"] == "item.added" {
				return all[i]
			}
		}
		t.Fatal("no item.added")
		return nil
	}
	if e := add(now - 11*60*1000); e["otp"] != nil {
		t.Fatalf("an 11-minute-old message offered a code: %v", e["otp"])
	}
	e := add(now)
	code, _ := e["otp"].(map[string]any)
	if code == nil || code["code"] != "120934" || code["why"] == "" {
		t.Fatalf("otp = %v", e["otp"])
	}
	choices, _ := code["choices"].([]any)
	if len(choices) == 0 {
		t.Fatalf("no choices: %v", code)
	}
	res, err := c.handle("otp.recent", nil)
	if err != nil {
		t.Fatal(err)
	}
	ds := res.(map[string]any)["detections"].([]store.OTPDetection)
	if len(ds) != 1 || ds[0].Masked != "•••• 34" || ds[0].Why == "" || ds[0].ItemID != n {
		t.Fatalf("detections = %+v", ds)
	}
	exp, err := c.explainOTP(ctx, n)
	if err != nil || exp.Code == nil || exp.Code.Value != "120934" || exp.Why == "" || exp.Ruled != nil {
		t.Fatalf("explain = %+v, %v", exp, err)
	}

	if _, err := c.handle("otp.rule_add", json.RawMessage(`{"kind":"chat","item_id":`+jsonInt(n)+`}`)); err != nil {
		t.Fatal(err)
	}
	if e := add(now); e["otp"] != nil {
		t.Fatalf("a ruled-out chat offered a code: %v", e["otp"])
	}
	res, _ = c.handle("otp.rules", nil)
	rules := res.(map[string]any)["rules"].([]store.OTPRule)
	if len(rules) != 1 || rules[0].Kind != "chat" || rules[0].Value != "!shop:most.local" {
		t.Fatalf("rules = %+v", rules)
	}
	if exp, _ := c.explainOTP(ctx, n); exp.Ruled == nil {
		t.Error("explain does not name the rule")
	}
	if _, err := c.handle("otp.rule_delete", json.RawMessage(`{"id":`+jsonInt(rules[0].ID)+`}`)); err != nil {
		t.Fatal(err)
	}
	if e := add(now); e["otp"] == nil {
		t.Fatal("no code after the rule was deleted")
	}
	if _, err := c.handle("otp.rule_add", json.RawMessage(`{"kind":"bogus","value":"x"}`)); err == nil {
		t.Error("a bogus rule kind was accepted")
	}
}

func jsonInt(n int64) string { b, _ := json.Marshal(n); return string(b) }

// TestOTPRuleMatch: sender, domain and subject rules match emails as data-model.md says.
func TestOTPRuleMatch(t *testing.T) {
	src := &otpSource{email: true, sender: "calendar@mail.example.com", domain: "example.com", subject: "updated invitation", chat: "!x"}
	for _, tc := range []struct {
		rule store.OTPRule
		want bool
	}{
		{store.OTPRule{Kind: "sender", Value: "calendar@mail.example.com"}, true},
		{store.OTPRule{Kind: "sender", Value: "other@example.com"}, false},
		{store.OTPRule{Kind: "domain", Value: "example.com"}, true},
		{store.OTPRule{Kind: "domain", Value: "example.org"}, false},
		{store.OTPRule{Kind: "subject", Value: "updated invitation"}, true},
		{store.OTPRule{Kind: "subject", Value: "updated"}, true},
		{store.OTPRule{Kind: "subject", Value: "invitation"}, false},
		{store.OTPRule{Kind: "chat", Value: "!x"}, true},
	} {
		if got := src.ruled([]store.OTPRule{tc.rule}) != nil; got != tc.want {
			t.Errorf("%+v: got %v", tc.rule, got)
		}
	}
}

// TestOTPNeverLogged:the item.added event carries the code under "otp", which the log redactor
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
