package people

import "testing"

func TestPortableArchiveMailboxRef(t *testing.T) {
	for _, network := range []string{"gmail", "outlook", "imap", "pop3"} {
		for _, address := range []string{"alice@example.com", "alice+work@example.com"} {
			if !portableArchiveReviewRef(Ref{Network: network, NativeID: address}) {
				t.Errorf("%s canonical mailbox rejected", network)
			}
		}
		for _, invalid := range []string{"Alice Example", "Alice <alice@example.com>", "ALICE@example.com", "alice@@example.com"} {
			if portableArchiveReviewRef(Ref{Network: network, NativeID: invalid}) {
				t.Errorf("%s non-canonical identity accepted", network)
			}
		}
	}
	if portableArchiveReviewRef(Ref{Network: "androidcontacts", NativeID: "alice@example.com"}) {
		t.Fatal("a local contact identifier is not a portable mailbox")
	}
}

func TestArchiveReviewKeepsDifferentMailboxAliasesSeparate(t *testing.T) {
	mailbox := Ref{Network: "gmail", NativeID: "alice@example.com"}
	peer := Ref{Network: "telegram", NativeID: "fixture"}
	refs := []Ref{mailbox, peer}
	review := &contactReview{first: refs, second: refs, origin: "source"}
	byRef := map[Ref][]*contactReview{mailbox: {review}, peer: {review}}
	if !archivedReviewHides(&Suggestion{refsA: []Ref{mailbox}, refsB: []Ref{peer}}, byRef) {
		t.Fatal("exact reviewed mailbox pair did not suppress")
	}
	for _, alias := range []Ref{
		{Network: "gmail", NativeID: "alice+work@example.com"},
		{Network: "imap", NativeID: mailbox.NativeID},
	} {
		if archivedReviewHides(&Suggestion{refsA: []Ref{alias}, refsB: []Ref{peer}}, byRef) {
			t.Fatal("archive review suppressed an unreviewed alias")
		}
	}
}
