package api

import (
	"encoding/json"
	"testing"
	"time"

	"most/core/people"
	"most/core/store"
)

func TestGmailHistoryAliasPeopleRecoverWhenEvidenceArrives(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const account = "gmail:fixture"
	must(c.Store.UpsertAccount(ctx, &store.Account{ID: account, Network: "gmail", Kind: "mail"}))
	add := func(address string) int64 {
		t.Helper()
		id, _, err := c.Store.EnsureIdentity(ctx, "gmail", address, "")
		must(err)
		must(c.Store.AddIdentityKey(ctx, id, "email", address))
		_, err = c.Store.RecordMailHistory(ctx, account, []store.MailHeader{{
			Key: "fixture:" + address, TS: time.Now().UnixMilli(), Sender: id,
		}})
		must(err)
		return id
	}
	const stubAddress = "+16135550101@unknown.email"
	const retainedAddress = "+16135550102@unknown.email"
	const pinnedAddress = "12345@unknown.email"
	const namedAddress = "label@unknown.email"
	stub := add(stubAddress)
	retained := add(retainedAddress)
	add(pinnedAddress)
	add(namedAddress)
	must(c.Store.SetPin(ctx, store.PersonPinKey("gmail", pinnedAddress), true, 1))
	retain := func(identity int64, native string) {
		t.Helper()
		thread, _, err := c.Store.EnsureConversation(ctx, native, account, "email_thread")
		must(err)
		item := &store.Item{AccountID: account, ConversationID: thread, Kind: "email",
			NativeID: native + "/item", SenderIdentityID: &identity, TS: time.Now().UnixMilli()}
		_, err = c.Store.InsertItem(ctx, item, false)
		must(err)
		must(c.Store.AddItemIdentity(ctx, item.ID, identity, "from"))
	}
	retain(retained, "fixture-retained")
	sms, smsConv := netPerson(t, c, "gmessages", "Synthetic Phone", "opaque-participant", "Fixture SMS")
	var smsIdentity int64
	must(c.Store.DB.QueryRowContext(ctx, `SELECT identity_id FROM most_person_identity WHERE person_id=?`, sms).Scan(&smsIdentity))
	for _, k := range people.KeysFromIdentifiers([]string{"tel:+16135550101"}) {
		must(c.Store.AddIdentityKey(ctx, smsIdentity, k[0], k[1]))
	}
	recompute := func() { _, err := c.people.Recompute(ctx); must(err) }
	recompute()

	assertSearch := func(query string, shown bool) {
		t.Helper()
		for _, merge := range []bool{false, true} {
			rows, err := c.peopleReads.SearchFiltered(ctx, query, 50, merge, nil)
			must(err)
			if (len(rows) > 0) != shown {
				t.Fatalf("unexpected search visibility for fixture %q (merge=%t)", query, merge)
			}
		}
	}
	assertSearch(stubAddress, false)
	assertSearch(retainedAddress, true)
	assertSearch(pinnedAddress, true)
	assertSearch(namedAddress, true)
	assertSearch("Synthetic Phone", true)
	stubPerson, _, _, err := c.Store.PersonOfIdentity(ctx, stub)
	must(err)
	smsPerson, _, _, err := c.Store.PersonOfIdentity(ctx, smsIdentity)
	must(err)
	if stubPerson == 0 || smsPerson == 0 || stubPerson == smsPerson {
		t.Fatal("history alias was deleted or inferred to be the SMS participant")
	}
	var rows []DirectoryRow
	must(json.Unmarshal(call(t, c, "people.directory", map[string]any{"everyone": true}), &rows))
	for _, row := range rows {
		if row.ID == stubPerson {
			t.Fatal("header-only alias is in Contacts")
		}
	}
	thread, err := c.Store.GetConversation(ctx, smsConv)
	must(err)
	if thread == nil || thread.Kind != "dm" || thread.Network != "gmessages" {
		t.Fatal("SMS history route is unavailable")
	}
	retain(stub, "fixture-recovered")
	recompute()
	assertSearch(stubAddress, true)
}
