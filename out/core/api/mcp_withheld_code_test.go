package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"most/core/store"
	tb "most/core/toolbroker"
)

// A one-time code never leaves through an email's subject either (mcp-server.md "Boundaries"). A
// subject that does not carry the code stays, so the email can still be recognised.
func TestMCPEmailSubjectNeverCarriesAOneTimeCode(t *testing.T) {
	f := newMCPFixture(t)
	thread := mcpPagingEmailThread(t, f)
	add := func(native, subject, text string, ts int64) int64 {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{"subject": subject, "text": text,
			"from": map[string]string{"name": "Example", "addr": "no-reply@example.com"}})
		item := &store.Item{AccountID: "gmail:me", ConversationID: thread, Kind: "email", NativeID: native, TS: ts, Summary: subject, Payload: payload}
		if _, err := f.s.InsertItem(context.Background(), item, false); err != nil {
			t.Fatal(err)
		}
		return item.ID
	}
	want := map[int64]string{
		add("<code1@example.com>", "Your verification code is 482913", "Your verification code is 482913. Do not share it.", 9001): "",
		add("<code2@example.com>", "482-913 is your code", "Your verification code is 482 913. Do not share it.", 9002):            "",
		add("<code3@example.com>", "Finish signing in", "Your verification code is 482913. Do not share it.", 9003):                "Finish signing in",
	}
	p := f.open(t, tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true, Scopes: []tb.Scope{tb.ScopeEmail}})
	search := f.call(t, p, "mux.search_email", map[string]any{"profile_id": store.GlobalProfile})
	if search.Error != nil || len(search.Records) != len(want) {
		t.Fatalf("search = %d records %v", len(search.Records), search.Error)
	}
	for id, subject := range want {
		r := f.call(t, p, "mux.get_email", map[string]any{"profile_id": store.GlobalProfile, "account_id": "gmail:me", "item_id": idStr(id)})
		if r.Error != nil || len(r.Records) != 1 {
			t.Fatalf("get_email = %+v", r.Error)
		}
		if rec := r.Records[0]; rec.Subject != subject || rec.Body != "" || !strings.Contains(string(rec.Fields), "one_time_code") {
			t.Fatalf("email %d = subject %q body %q %s, want subject %q", id, rec.Subject, rec.Body, rec.Fields, subject)
		}
	}
	for _, rec := range search.Records {
		if strings.Contains(codeCharacters(rec.Subject+rec.Body), "482913") {
			t.Fatalf("search exposed the code: %q %q", rec.Subject, rec.Body)
		}
	}
}
