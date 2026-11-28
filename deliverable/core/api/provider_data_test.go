package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"most/core/store"
)

func TestProviderDataRemainsAvailableWithGraphOff(t *testing.T) {
	c, _ := newBareCore(t)
	const account = "linkedin:provider-fixture"
	if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: account, Network: "linkedin", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "Connections.csv")
	if err := os.WriteFile(path, []byte("First Name,Last Name,URL,Connected On\n"+
		"Alice,Example,https://www.linkedin.com/in/alice-example,11 Feb 2024\n"), 0600); err != nil {
		t.Fatal(err)
	}
	call(t, c, "graph.set_state", map[string]any{"state": "off"})
	call(t, c, "directory.import", map[string]any{"account_id": account, "path": path})
	if _, err := c.people.Recompute(c.ctx); err != nil {
		t.Fatal(err)
	}
	var sources []store.ProviderCoverage
	if err := json.Unmarshal(call(t, c, "data.source_coverage", map[string]any{"account_id": account}), &sources); err != nil ||
		len(sources) != 1 || sources[0].Accepted != 1 || sources[0].Records != 1 || sources[0].Identities != 1 || sources[0].People != 1 {
		t.Fatalf("coverage: %+v %v", sources, err)
	}
	var page store.ProviderRecordPage
	if err := json.Unmarshal(call(t, c, "data.source_records", map[string]any{"account_id": account,
		"collection": store.LinkedInConnectionCollection}), &page); err != nil || len(page.Records) != 1 || page.Records[0].IdentityID == nil {
		t.Fatalf("record page: %+v %v", page, err)
	}
}
