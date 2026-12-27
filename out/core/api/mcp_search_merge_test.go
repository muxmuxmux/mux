package api

import (
	"context"
	"strings"
	"testing"

	"most/core/store"
	tb "most/core/toolbroker"
)

// mux.search says that nothing matched only when no domain matched.
func TestMCPSearchHintsOnlyWhenNoDomainMatched(t *testing.T) {
	f := newMCPFixture(t)
	mcpPagingEmailThread(t, f)
	p := f.open(t, tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true, Scopes: append([]tb.Scope{tb.ScopeEmail}, allRead...)})
	r := f.call(t, p, "mux.search", map[string]any{"profile_id": store.GlobalProfile, "query": "crag"})
	if r.Error != nil || len(r.Records) != 1 || strings.Contains(string(r.Data), "hint") {
		t.Fatalf("a search with a message = %d records %s %v", len(r.Records), r.Data, r.Error)
	}
	r = f.call(t, p, "mux.search", map[string]any{"profile_id": store.GlobalProfile, "query": "zeppelin"})
	if r.Error != nil || len(r.Records) != 0 || !strings.Contains(string(r.Data), "hint") {
		t.Fatalf("a search with no match = %d records %s %v", len(r.Records), r.Data, r.Error)
	}
}

// mux.search reports a message scan that stopped at its bound, as mux.search_messages does.
func TestMCPSearchReportsAMessageScanThatStoppedAtItsBound(t *testing.T) {
	f := newMCPFixture(t)
	for i := range mcpSearchCap {
		if _, err := f.s.InsertItem(context.Background(), &store.Item{AccountID: "signal:me", ConversationID: f.signal, Kind: "message",
			NativeID: "$scan-bound" + itoa(i), SenderName: "Alice", TS: int64(3000 + i), Summary: "zeppelin"}, false); err != nil {
			t.Fatal(err)
		}
	}
	p := f.open(t, tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true, Scopes: allRead})
	args := map[string]any{"profile_id": store.GlobalProfile, "query": "zeppelin", "account_ids": []string{"telegram:me"}}
	for _, tool := range []string{"mux.search_messages", "mux.search"} {
		if r := f.call(t, p, tool, args); r.Error != nil || len(r.Records) != 0 || !r.Truncated {
			t.Fatalf("%s = %d records, truncated %t, %v", tool, len(r.Records), r.Truncated, r.Error)
		}
	}
}
