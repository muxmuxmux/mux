package store

import "testing"

// v56 adds the mux assistant's follow-ups table to a v55 store without touching existing rows,
// and repeating it changes nothing.
func TestMuxAIFollowupsUpgradeFromV55(t *testing.T) {
	ctx := t.Context()
	db, err := SchemaTemplate(ctx, 55)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := New(db)
	if err = s.UpsertAccount(ctx, &Account{ID: "muxai:assistant", Kind: "muxai", Network: "muxai"}); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO most_muxai_rule (id, profile, revision, state, spec, policy_version, created_ts, updated_ts)
		VALUES ('rule_1', 'everything', 1, 'enabled', '{}', 1, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = s.Upgrade(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.ExecContext(ctx, upgrades[55]); err != nil {
		t.Fatalf("repeat v56 migration SQL: %v", err)
	}
	var v int
	if err = db.QueryRowContext(ctx, `SELECT version FROM most_version`).Scan(&v); err != nil || v != 56 {
		t.Fatalf("version %d, %v", v, err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO most_muxai_followup (id, profile, instruction, due_ts, zone, local_time, anchor,
		created_ts, updated_ts, state) VALUES ('fu_1', 'everything', 'check my mail', 2, 'America/Toronto', '2026-12-03T09:00', 'wall', 1, 1, 'active')`); err != nil {
		t.Fatal(err)
	}
	var rules, accounts int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM most_muxai_rule`).Scan(&rules)
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM most_account WHERE id = 'muxai:assistant'`).Scan(&accounts)
	if rules != 1 || accounts != 1 {
		t.Fatalf("existing rows changed: rules %d accounts %d", rules, accounts)
	}
	var integrity string
	if err = db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity check = %q, %v", integrity, err)
	}
}
