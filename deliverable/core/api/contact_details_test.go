package api

import (
	"encoding/json"
	"slices"
	"testing"

	"most/core/store"
)

func TestContactDetailsUnionAndLocalEdits(t *testing.T) {
	c, _ := newBareCore(t)
	const email = "fixture@example.com"
	const localPhone = "(613) 555-0103"
	const fullPhone = "+16135550103"
	call(t, c, "contacts.device_sync", map[string]any{"network": "androidcontacts", "region": "CA", "contacts": []map[string]any{{
		"key": "fixture-card", "name": "Fixture Contact", "phones": []string{localPhone}, "emails": []string{email},
		"details": []store.ContactDetailValue{{Kind: "phone", Label: "Mobile", Value: localPhone},
			{Kind: "email", Value: email}, {Kind: "postal", Value: "123 Example Street"}},
	}}})
	if _, err := c.people.Recompute(c.ctx); err != nil {
		t.Fatal(err)
	}
	var personID int64
	if err := c.Store.DB.QueryRow(`SELECT pi.person_id FROM most_person_identity pi JOIN most_identity i ON i.id=pi.identity_id
		WHERE i.network='androidcontacts' AND i.native_id='device/fixture-card'`).Scan(&personID); err != nil {
		t.Fatal(err)
	}
	params := contactDetailParams{PersonID: personID, ProfileID: store.EverythingProfile}
	read := func(method string, p contactDetailParams) contactDetails {
		t.Helper()
		var result contactDetails
		if err := json.Unmarshal(call(t, c, method, p), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	p := params
	p.ContactDetailValue = store.ContactDetailValue{Kind: "phone", Label: "Preferred", Value: fullPhone}
	added := read("person.detail_save", p)
	if len(added.Rows) != 3 || len(added.PhoneCards) != 1 {
		t.Fatalf("typed rows: %+v", added)
	}
	phone := added.Rows[0]
	if phone.Kind != "phone" || len(phone.Sources) != 2 || phone.Sources[0].Network != "androidcontacts" ||
		phone.Sources[1].Network != "most" || phone.Sources[1].Value != fullPhone {
		t.Fatalf("equal phones or source attribution lost: %+v", phone)
	}
	p.DetailID, p.IdentityID = phone.Sources[1].DetailID, phone.Sources[1].IdentityID
	p.ContactDetailValue = store.ContactDetailValue{Kind: "custom", Label: "Preferred time", Value: "Afternoon"}
	edited := read("person.detail_save", p)
	if !slices.ContainsFunc(edited.Rows, func(row contactDetailRow) bool {
		return row.Kind == "custom" && row.Value == "Afternoon"
	}) {
		t.Fatalf("local edit missing: %+v", edited)
	}
	stale := p
	stale.IdentityID++
	if failure := callErr(c, "person.detail_remove", stale); failure == "" {
		t.Fatal("a different identity was allowed to remove a detail")
	}
	removed := read("person.detail_remove", p)
	if len(removed.Rows) != 3 || len(removed.Rows[0].Sources) != 1 {
		t.Fatalf("removing the Most value removed a phone detail: %+v", removed)
	}
	params.ProfileID = "unknown"
	if failure := callErr(c, "person.details", params); failure == "" {
		t.Fatal("an unknown profile could read contact details")
	}
}
