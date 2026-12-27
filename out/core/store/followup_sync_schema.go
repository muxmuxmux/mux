package store

const followupSyncSchema = `
CREATE TABLE most_followup_sync_group (
 id INTEGER PRIMARY KEY CHECK(id=1), device TEXT NOT NULL, coordinator TEXT NOT NULL,
 generation TEXT NOT NULL, bootstrap_after INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE most_followup_sync_peer (
 peer TEXT PRIMARY KEY, enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),
 generation TEXT NOT NULL DEFAULT '', cursor INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE most_followup_sync_record (
 record TEXT PRIMARY KEY, followup_id INTEGER UNIQUE REFERENCES most_inbox_followup(id) ON DELETE SET NULL,
 state TEXT NOT NULL
);
CREATE TABLE most_followup_sync_edit (
 seq INTEGER PRIMARY KEY AUTOINCREMENT, writer TEXT NOT NULL, writer_seq INTEGER NOT NULL,
 record TEXT NOT NULL REFERENCES most_followup_sync_record(record), operation TEXT NOT NULL,
 UNIQUE(writer,writer_seq)
);
CREATE INDEX most_followup_sync_edit_record ON most_followup_sync_edit(record);
CREATE TABLE most_followup_sync_review (
 id TEXT PRIMARY KEY, record TEXT NOT NULL REFERENCES most_followup_sync_record(record),
 field TEXT NOT NULL, outcome TEXT NOT NULL CHECK(outcome IN ('queued','attempted','needs_review','proposed','auto_applied')),
 proposal TEXT NOT NULL DEFAULT ''
);
CREATE INDEX most_followup_sync_pending_review ON most_followup_sync_review(record) WHERE outcome='queued';
`
