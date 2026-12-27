package store

import "testing"

func TestRawPhoneSearchUpgradeResumesWithoutRestoringStaleCardNumbers(t *testing.T) {
	ctx := t.Context()
	s := openTestAt(t, 74)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const old = "(020) 7946-0109"
	const digits = "02079460109"
	const replacement = "020 7946 0110"
	for _, network := range []string{"androidcontacts", "maccontacts"} {
		must(s.UpsertAccount(ctx, &Account{ID: network + ":device", Kind: "contacts", Network: network, State: "CONNECTED"}))
	}
	first, _, err := s.EnsureIdentity(ctx, "androidcontacts", "device/first", "")
	must(err)
	must(s.SetIdentityExtraField(ctx, first, "raw_phones", []string{old}))
	_, err = s.DB.ExecContext(ctx, `WITH RECURSIVE page(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM page WHERE n <= ?)
		INSERT INTO most_identity (network, native_id) SELECT 'telegram', 'placeholder-'||n FROM page`, rawPhoneSearchPage)
	must(err)
	second, _, err := s.EnsureIdentity(ctx, "maccontacts", "device/second", "")
	must(err)
	must(s.SetIdentityExtraField(ctx, second, "raw_phones", []string{old}))
	removed, _, err := s.EnsureIdentity(ctx, "maccontacts", "device/deleted", "")
	must(err)
	must(s.SetIdentityExtraField(ctx, removed, "raw_phones", []string{old}))
	for range 2 {
		must(s.Upgrade(ctx))
	}
	lookup := func(st *Store, number string, ids ...int64) {
		t.Helper()
		got, err := st.RawPhoneSearchIdentities(ctx, number, EverythingProfile, HubFilter{}, 50)
		must(err)
		if len(got) != len(ids) {
			t.Fatalf("raw results = %v, want identities %v", got, ids)
		}
		for _, id := range ids {
			if !got[id] {
				t.Fatalf("raw results omit identity %d", id)
			}
		}
	}
	lookup(s, digits)
	ready, err := s.RepairRawPhoneSearchBatch(ctx)
	must(err)
	if ready {
		t.Fatal("first backfill read past the page bound")
	}
	lookup(s, digits, first)
	_, err = s.SetIdentityRawPhones(ctx, first, []string{replacement})
	must(err)
	must(s.DeleteIdentity(ctx, removed))
	resumed := New(s.DB)
	must(resumed.Upgrade(ctx))
	ready, err = resumed.RepairRawPhoneSearchBatch(ctx)
	must(err)
	if !ready {
		t.Fatal("checkpoint did not finish the remaining page after reopening")
	}
	lookup(resumed, digits, second)
	lookup(resumed, "02079460110", first)
	_, err = resumed.SetIdentityRawPhones(ctx, second, nil)
	must(err)
	_, err = resumed.RepairRawPhoneSearchBatch(ctx)
	must(err)
	lookup(resumed, digits)
	must(resumed.DeleteIdentity(ctx, first))
	lookup(resumed, "02079460110")
	var keys int
	must(s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM most_identity_key WHERE type = 'phone'`).Scan(&keys))
	if keys != 0 {
		t.Fatal("literal phone search generated linking keys")
	}
}
