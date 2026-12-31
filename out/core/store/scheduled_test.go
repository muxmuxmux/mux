package store

import (
	"context"
	"testing"
)

func scheduledFixture(t *testing.T) (*Store, int64) {
	t.Helper()
	ctx := context.Background()
	s := openTest(t)
	if err := s.UpsertAccount(ctx, &Account{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"}); err != nil {
		t.Fatal(err)
	}
	dm, _, err := s.EnsureConversation(ctx, "!dm:most.local", "whatsapp:1", "dm")
	if err != nil {
		t.Fatal(err)
	}
	return s, dm
}

func scheduledWithStatus(t *testing.T, s *Store, status string) int {
	t.Helper()
	var n int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM most_scheduled_send WHERE status = ?`, status).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A message whose scheduling failed is not queued: the user was told so and may schedule it again,
// and both would go out.
func TestAddScheduledQueuesNothingOnError(t *testing.T) {
	ctx := context.Background()
	s, dm := scheduledFixture(t)
	m, err := s.AddScheduled(ctx, dm, "Bonjour", "$quoted", "Hello", 5000)
	if err != nil || m == nil || m.Text != "Bonjour" || m.Original != "Hello" || m.ReplyTo != "$quoted" || m.Status != "pending" || m.DueTS != 5000 {
		t.Fatalf("scheduled = %+v, %v", m, err)
	}
	if _, err = s.DB.Exec(`CREATE TRIGGER original_fails BEFORE INSERT ON most_scheduled_original
		BEGIN SELECT RAISE(ABORT, 'no space'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddScheduled(ctx, dm, "Merci", "", "Thanks", 5000); err == nil {
		t.Fatal("the failed write was not reported")
	}
	if n := scheduledWithStatus(t, s, "pending"); n != 1 {
		t.Fatalf("%d messages are queued, want only the first", n)
	}
}

// A read of the due messages that stops partway claims none of them: they stay pending for the
// next wake-up, and the caller hears of the error.
func TestClaimDueScheduledReportsInterruptedRead(t *testing.T) {
	ctx := context.Background()
	s, dm := scheduledFixture(t)
	for i, text := range []string{"Bonjour", "Merci"} {
		if _, err := s.AddScheduled(ctx, dm, text, "", "draft", int64(1000+i)); err != nil {
			t.Fatal(err)
		}
	}
	// The second message's read fails as it is stepped, after the first was returned.
	for _, q := range []string{
		`CREATE TABLE original_rows AS SELECT * FROM most_scheduled_original`,
		`DROP TABLE most_scheduled_original`,
		`CREATE VIEW most_scheduled_original AS SELECT scheduled_id,
			CASE WHEN scheduled_id = 2 THEN abs(-9223372036854775807 - 1) ELSE original END AS original FROM original_rows`,
	} {
		if _, err := s.DB.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if due, err := s.ClaimDueScheduled(ctx, 2000, true); err == nil {
		t.Errorf("a read that stopped early claimed %d messages with no error", len(due))
	}
	if pending, sending := scheduledWithStatus(t, s, "pending"), scheduledWithStatus(t, s, "sending"); pending != 2 || sending != 0 {
		t.Fatalf("%d pending and %d sending, want both still pending", pending, sending)
	}
}
