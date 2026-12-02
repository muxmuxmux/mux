package api

import (
	"context"
	"testing"

	"most/core/store"
)

// An opened LinkedIn result's public profile slug is read once per member and account, saved as
// its handle, and never requested again (data-exports.md "File imports").
func TestOpenedResultPublicHandleIsReadOnce(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	target := &bridgeTarget{network: "linkedin", accountID: "linkedin:work-fixture"}
	ids, err := c.Store.ImportIdentities(ctx, target.accountID, store.OriginLookup, 0, []store.DirectoryEntry{
		{Network: "linkedin", NativeID: "ACoAAErin1", Name: "Erin Example"},
		{Network: "linkedin", NativeID: "ACoAAFrank1", Name: "Frank Example", Extra: map[string]string{"handle": "frank-example"}},
		{Network: "linkedin", NativeID: "ACoAAGrace1", Name: "Grace Example"},
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	fetch := func(slug string) func(context.Context) (string, error) {
		return func(context.Context) (string, error) { calls++; return slug, nil }
	}

	c.recordPublicHandle(target, ids[0], "ACoAAErin1", fetch("erin-example"))
	if handle, _ := c.Store.IdentityHandle(ctx, ids[0]); handle != "erin-example" || calls != 1 {
		t.Fatalf("handle = %q after %d requests", handle, calls)
	}
	c.recordPublicHandle(target, ids[0], "ACoAAErin1", fetch("erin-example"))
	if calls != 1 {
		t.Error("an opened result's slug was requested twice")
	}
	// A member with a public handle already needs no request.
	c.recordPublicHandle(target, ids[1], "ACoAAFrank1", fetch("frank-example"))
	if calls != 1 {
		t.Error("a member with a public handle was requested")
	}
	// A member without a public slug is remembered too, and not asked again.
	c.recordPublicHandle(target, ids[2], "ACoAAGrace1", fetch(""))
	c.recordPublicHandle(target, ids[2], "ACoAAGrace1", fetch(""))
	if handle, _ := c.Store.IdentityHandle(ctx, ids[2]); handle != "" || calls != 2 {
		t.Errorf("handle = %q after %d requests", handle, calls)
	}
}
