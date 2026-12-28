package store

import (
	"context"
	"testing"
)

// A failed read of an identity's extras is an error, not an identity without the field: callers
// compare the saved value with the new one and would rewrite or drop what the card holds.
func TestIdentityExtraReportsFailedRead(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	alice, _, err := s.EnsureIdentity(ctx, "androidcontacts", "1", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetIdentityPhoneHints(ctx, alice, map[string]string{"+16135550101": "address"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetIdentityRawPhones(ctx, alice, []string{"ext 12"}); err != nil {
		t.Fatal(err)
	}
	if hints, err := s.IdentityPhoneHints(ctx, alice); err != nil || hints["+16135550101"] != "address" {
		t.Fatalf("saved hints = %v, %v", hints, err)
	}
	if phones, err := s.IdentityRawPhones(ctx, alice); err != nil || len(phones) != 1 || phones[0] != "ext 12" {
		t.Fatalf("saved numbers = %v, %v", phones, err)
	}
	if hints, err := s.IdentityPhoneHints(ctx, alice+1000); err != nil || hints != nil {
		t.Fatalf("hints of an unknown identity = %v, %v", hints, err)
	}

	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if hints, err := s.IdentityPhoneHints(stopped, alice); err == nil {
		t.Errorf("a failed read answered hints %v with no error", hints)
	}
	if phones, err := s.IdentityRawPhones(stopped, alice); err == nil {
		t.Errorf("a failed read answered numbers %v with no error", phones)
	}
}
