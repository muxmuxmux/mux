package store

import (
	"fmt"
	"reflect"
	"testing"
)

func dialPadFixtureAccount(t *testing.T, s *Store, id, network string) {
	t.Helper()
	if err := s.UpsertAccount(t.Context(), &Account{ID: id, Network: network, State: "CONNECTED"}); err != nil {
		t.Fatal(err)
	}
}

func dialPadFixtureContact(t *testing.T, s *Store, network, key, account, name, phone string, personID int64) int64 {
	t.Helper()
	ctx := t.Context()
	id, _, err := s.EnsureIdentity(ctx, network, key, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetIdentityName(ctx, id, name); err != nil {
		t.Fatal(err)
	}
	if phone != "" {
		if err := s.AddIdentityKey(ctx, id, "phone", phone); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddIdentitySource(ctx, id, account, OriginDirectory, "contact", 0); err != nil {
		t.Fatal(err)
	}
	if personID == 0 {
		res, err := s.DB.ExecContext(ctx, `INSERT INTO most_person(display_name) VALUES (?)`, name)
		if err != nil {
			t.Fatal(err)
		}
		personID, err = res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO most_person_identity(person_id,identity_id,source) VALUES (?,?,'auto')`, personID, id); err != nil {
		t.Fatal(err)
	}
	return personID
}

func TestDialPadContactNumbersScopeAndPermissions(t *testing.T) {
	ctx := t.Context()
	s := openTest(t)
	const (
		work   = "signal:work"
		home   = "signal:home"
		device = "androidcontacts:device"
	)
	dialPadFixtureAccount(t, s, work, "signal")
	dialPadFixtureAccount(t, s, home, "signal")
	dialPadFixtureAccount(t, s, device, "androidcontacts")
	dialPadFixtureAccount(t, s, PhoneHistoryAccount, PhoneHistoryNetwork)
	alice := dialPadFixtureContact(t, s, "signal", "alice-work", work, "Work Alice", "+16135550101", 0)
	dialPadFixtureContact(t, s, "signal", "alice-home", home, "Home Alice", "+16135550102", alice)
	dialPadFixtureContact(t, s, "signal", "no-number", work, "No Number", "", 0)
	hidden := dialPadFixtureContact(t, s, "signal", "hidden", work, "Hidden", "+16135550103", 0)
	if err := s.MarkPerson(ctx, hidden, MarkHidden); err != nil {
		t.Fatal(err)
	}
	bob := dialPadFixtureContact(t, s, "androidcontacts", "device/bob", device, "Bob", "", 0)
	bobIdentity, _, err := s.EnsureIdentity(ctx, "androidcontacts", "device/bob", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetIdentityRawPhones(ctx, bobIdentity, []string{"*99", "Unknown caller", "-2"}); err != nil {
		t.Fatal(err)
	}
	dialPadFixtureContact(t, s, PhoneHistoryNetwork, "recents-only", PhoneHistoryAccount, "Unknown Caller", "+16135550104", 0)

	profile, err := s.CreateProfile(ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetAccountMember(ctx, profile.ID, work, true); err != nil {
		t.Fatal(err)
	}
	assertRows := func(scope string, access bool, want []DialNumber) {
		t.Helper()
		rows, err := s.DialContactNumbers(ctx, scope, access)
		if err != nil || !reflect.DeepEqual(rows, want) {
			t.Fatalf("dial contacts: %+v, %v; want %+v", rows, err, want)
		}
	}
	assertRows(profile.ID, true, []DialNumber{{alice, "Work Alice", "+16135550101"}})
	assertRows(GlobalProfile, true, []DialNumber{{bob, "Bob", "*99"}, {alice, "Home Alice", "+16135550102"}})
	assertRows(GlobalProfile, false, []DialNumber{{alice, "Home Alice", "+16135550102"}})
	if _, err := s.SetAccountState(ctx, device, "CONTACTS_OFF", "", "", ""); err != nil {
		t.Fatal(err)
	}
	assertRows(GlobalProfile, true, []DialNumber{{alice, "Home Alice", "+16135550102"}})
}

func TestDialPadRecentNumbersUseLatestRetainedCalls(t *testing.T) {
	ctx := t.Context()
	s := openTest(t)
	dialPadFixtureAccount(t, s, PhoneHistoryAccount, PhoneHistoryNetwork)
	call := func(number string, ts int64, presentation int) (int64, int64) {
		t.Helper()
		c, _, err := s.EnsureConversation(ctx, PhoneHistoryNetwork+"/"+number, PhoneHistoryAccount, "dm")
		if err != nil {
			t.Fatal(err)
		}
		it := &Item{AccountID: PhoneHistoryAccount, ConversationID: c, Kind: "call", NativeID: fmt.Sprint(ts), TS: ts,
			Payload: []byte(fmt.Sprintf(`{"most.call_android_presentation":%d}`, presentation))}
		if _, err := s.InsertItem(ctx, it, false); err != nil {
			t.Fatal(err)
		}
		return c, it.ID
	}
	work, _ := call("+16135550101", 20, 1)
	_, latest := call("+16135550101", 50, 1)
	call("16135550101", 5, 1)
	call("+16135550102", 30, 1)
	call("private", 60, 2)
	call("-1", 70, 0)
	call("+16135550103", 80, 2)

	assertNumbers := func(scope string, limit int, want []string) {
		t.Helper()
		rows, err := s.RecentDialNumbers(ctx, scope, limit)
		numbers := make([]string, 0, len(rows))
		for _, row := range rows {
			numbers = append(numbers, row.Number)
		}
		if err != nil || !reflect.DeepEqual(numbers, want) {
			t.Fatalf("recent numbers: %q, %v; want %q", numbers, err, want)
		}
	}
	assertNumbers(EverythingProfile, 2, []string{"+16135550101", "+16135550102"})
	assertNumbers(EverythingProfile, 1, []string{"+16135550101"})
	if err := s.DeleteItem(ctx, latest); err != nil {
		t.Fatal(err)
	}
	assertNumbers(EverythingProfile, 2, []string{"+16135550102", "+16135550101"})

	profile, err := s.CreateProfile(ctx, "Work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AssignThread(ctx, ConversationThreadID(work), profile.ID); err != nil {
		t.Fatal(err)
	}
	assertNumbers(profile.ID, 2, []string{"+16135550101"})
	if _, err := s.SetAccountState(ctx, PhoneHistoryAccount, "ACCESS_OFF", "", "", ""); err != nil {
		t.Fatal(err)
	}
	assertNumbers(EverythingProfile, 2, []string{})
}
