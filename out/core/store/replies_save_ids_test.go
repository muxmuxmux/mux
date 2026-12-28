package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"most/core/replies"
)

func replyGroupsFixture(prefix string, n int, firstID int64) []*replies.BankGroup {
	var out []*replies.BankGroup
	for i := range n {
		g := &replies.BankGroup{Dirty: true}
		g.Norm = fmt.Sprintf("%s %02d", prefix, i)
		g.Uses, g.LastTS, g.ScoreTS = 1, time.UnixMilli(1000), time.UnixMilli(1000)
		if firstID != 0 {
			g.ID = firstID + int64(i)
		}
		out = append(out, g)
	}
	return out
}

// A rebuild writes groups that keep their IDs next to new ones, in any order: no new group takes an
// ID a kept one still has to claim.
func TestReplaceReplyBankKeepsIDsBesideNewGroups(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	bank := replies.NewBank(time.Hour, append(replyGroupsFixture("kept", 20, 1), replyGroupsFixture("new", 20, 0)...))
	if err := s.ReplaceReplyBank(ctx, bank); err != nil {
		t.Fatal(err)
	}
	seen := map[int64]string{}
	for i := range 20 {
		if g := bank.Groups[fmt.Sprintf("kept %02d", i)]; g.ID != int64(i+1) {
			t.Fatalf("%q moved to ID %d", g.Norm, g.ID)
		}
	}
	for norm, g := range bank.Groups {
		if other, taken := seen[g.ID]; g.ID == 0 || taken {
			t.Fatalf("%q has ID %d, as %q", norm, g.ID, other)
		}
		seen[g.ID] = norm
	}
}

// A save that failed leaves its new groups with IDs the store never kept. The next save writes them
// beside groups learned since, without a clash.
func TestSaveReplyGroupsAfterAFailedSave(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	bank := replies.NewBank(time.Hour, replyGroupsFixture("first", 20, 0))
	bank.Turns, bank.ContextDirty = 1, map[string]bool{"": true}
	if _, err := s.DB.Exec(`CREATE TRIGGER baseline_fails BEFORE INSERT ON most_reply_context
		BEGIN SELECT RAISE(ABORT, 'no space'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveReplyGroups(ctx, bank, nil, nil); err == nil {
		t.Fatal("the failed write was not reported")
	}
	if _, err := s.DB.Exec(`DROP TRIGGER baseline_fails`); err != nil {
		t.Fatal(err)
	}
	for _, g := range replyGroupsFixture("later", 20, 0) {
		bank.Groups[g.Norm] = g
	}
	if err := s.SaveReplyGroups(ctx, bank, nil, nil); err != nil {
		t.Fatal(err)
	}
	var stored int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM most_reply_group`).Scan(&stored); err != nil || stored != 40 {
		t.Fatalf("stored %d groups, %v; want 40", stored, err)
	}
}
