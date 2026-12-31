package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"most/core/replies"
)

// A read that stops partway through the bank's variants, counts or baseline reports its error: a
// bank loaded short would be saved back over the stored rows.
func TestLoadReplyBankReportsInterruptedRead(t *testing.T) {
	ctx := context.Background()
	hl := 60 * 24 * time.Hour
	// last names the row whose read fails. It is stored after the others, so the read fails on a
	// step after the first; uses stands for the column that fails there.
	cases := []struct{ name, table, last, view string }{
		{"variants", "most_reply_variant", `text = 'On my way'`, `SELECT group_id, text, uses, last_ts FROM reply_rows`},
		{"counts", "most_reply_stat", `kind = 'pair'`, `SELECT group_id, kind, key, uses FROM reply_rows`},
		{"baseline", "most_reply_context", `key = ''`, `SELECT key, uses FROM reply_rows`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := openTest(t)
			b := replies.NewBank(hl, nil)
			at := time.Date(2026, 2, 1, 9, 0, 0, 0, time.UTC)
			feats := []string{replies.FQuestion, replies.ContactFeature("conv:!alice")}
			b.Add(replies.Sent{NativeID: "$1", Text: "Sure", TS: at, Contact: "conv:!alice", Answered: feats, AnsweredText: "lunch tomorrow?"})
			b.Add(replies.Sent{NativeID: "$2", Text: "On my way", TS: at.Add(time.Hour), Contact: "conv:!alice", Answered: feats,
				AnsweredText: "are you coming?"})
			if err := s.ReplaceReplyBank(ctx, b); err != nil {
				t.Fatal(err)
			}
			if got, err := s.LoadReplyBank(ctx, hl, nil); err != nil || len(got.Groups) != 2 {
				t.Fatalf("intact bank: %v, %v", got, err)
			}
			var rows int
			if err := s.DB.QueryRow(`SELECT COUNT(*) FROM ` + c.table).Scan(&rows); err != nil || rows < 2 {
				t.Fatalf("%s holds %d rows, %v; the failing row must follow a good one", c.table, rows, err)
			}
			for _, q := range []string{
				`CREATE TABLE reply_rows AS SELECT * FROM ` + c.table + ` ORDER BY ` + c.last,
				`DROP TABLE ` + c.table,
				`CREATE VIEW ` + c.table + ` AS ` + strings.Replace(c.view, "uses",
					`CASE WHEN `+c.last+` THEN abs(-9223372036854775807 - 1) ELSE uses END AS uses`, 1),
			} {
				if _, err := s.DB.Exec(q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
			if got, err := s.LoadReplyBank(ctx, hl, nil); err == nil {
				t.Fatalf("a read that stopped early loaded a bank of %d groups with no error", len(got.Groups))
			}
		})
	}
}
