"""Handset release idle-gate query fixtures. No device, credentials, or network."""

from pathlib import Path
import re
import sqlite3
import time
import unittest

PROBE = Path(__file__).resolve().parents[1] / "release-handset" / "MuxReleaseState.java"
SQL = re.search(r'UNSETTLED_SENDS = """\n(.*?)"""', PROBE.read_text(), re.S).group(1)
REPLAY = PROBE.with_name("MuxReplayQueue.java").read_text()
REPLAY_FIELDS = re.search(r'FIELDS = "([^\"]+)"', REPLAY).group(1)
REPLAY_RELATION = re.search(r'RELATION = """\n(.*?)"""', REPLAY, re.S).group(1)
REPLAY_SNAPSHOT = re.search(r'SNAPSHOT = String.format\(Locale.ROOT, """\n(.*?)"""', REPLAY, re.S).group(1)
REPLAY_SQL = REPLAY_SNAPSHOT % (REPLAY_FIELDS, REPLAY_RELATION, SQL)


class UnsettledSendsTest(unittest.TestCase):
    def setUp(self):
        self.db = sqlite3.connect(":memory:")
        self.addCleanup(self.db.close)
        self.db.executescript("""
            CREATE TABLE most_blast_recipient (id INTEGER PRIMARY KEY, conversation_id INTEGER NOT NULL,
                network TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, item_native_id TEXT NOT NULL DEFAULT '');
            CREATE TABLE most_blast_route (recipient_id INTEGER NOT NULL, account_id TEXT NOT NULL);
            CREATE TABLE most_account (id TEXT PRIMARY KEY, network TEXT NOT NULL);
            CREATE TABLE most_conversation (id INTEGER PRIMARY KEY, account_id TEXT NOT NULL,
                native_id TEXT NOT NULL, kind TEXT NOT NULL);
            CREATE TABLE most_item (id INTEGER PRIMARY KEY, native_id TEXT, conversation_id INTEGER, account_id TEXT,
                send_status TEXT, kind TEXT DEFAULT 'message', relation_type TEXT DEFAULT '', from_me INTEGER DEFAULT 1,
                ts INTEGER DEFAULT 1, payload TEXT DEFAULT '{"body":"Fixture"}', blob_ref TEXT DEFAULT '');
            CREATE TABLE most_request_chat (conversation_id INTEGER);
            CREATE TABLE most_chat_send (item_id INTEGER);
            CREATE TABLE most_scheduled_send (status TEXT NOT NULL, error TEXT, due_ts INTEGER NOT NULL);
        """)
        self.next_id = 0

    def unsettled(self):
        return self.db.execute(SQL).fetchone()[0]

    def recipient(self, status, items=(), network="localsend"):
        self.next_id += 1
        rid, native = self.next_id, f"n{self.next_id}" if items else ""
        self.db.execute("INSERT INTO most_blast_recipient VALUES (?,?,?,?,?)", (rid, 7, network, status, native))
        self.db.execute("INSERT INTO most_blast_route VALUES (?, 'acct')", (rid,))
        for send_status in items:
            self.db.execute("""INSERT INTO most_item (native_id, conversation_id, account_id, send_status)
                VALUES (?,?,?,?)""", (native, 7, "acct", send_status))

    def direct_message(self, peer, *, network="muxchat", kind="dm", status="pending", blob=""):
        account = "muxchat:" + peer * 64
        native = account + "/out/" + "a" * 32
        self.db.execute("INSERT INTO most_account VALUES (?,?)", (account, network))
        cid = self.db.execute("INSERT INTO most_conversation (account_id,native_id,kind) VALUES (?,?,?)",
                              (account, account + "/dm", kind)).lastrowid
        item = self.db.execute("""INSERT INTO most_item (native_id, conversation_id, account_id, send_status, blob_ref)
            VALUES (?,?,?,?,?)""", (native, cid, account, status, blob)).lastrowid
        return item, cid, native

    def test_active_blast_rows_hold_the_gate(self):
        for status in ("queued", "waiting", "sending"):
            self.recipient(status)
        self.assertEqual(self.unsettled(), 3)

    def test_terminal_uncertain_route_does_not_hold_the_gate(self):
        self.recipient("accepted", ["uncertain"])
        self.recipient("accepted", ["uncertain"], network="whatsapp")
        self.assertEqual(self.unsettled(), 0)

    def test_settled_route_does_not_hold_the_gate(self):
        for status in ("sent", "delivered", "read", "failed"):
            self.recipient("accepted", [status])
        self.assertEqual(self.unsettled(), 0)

    def test_unconfirmed_routes_still_hold_the_gate(self):
        self.recipient("accepted", ["pending"])
        self.recipient("accepted", [])
        self.recipient("accepted", ["uncertain", "uncertain"])
        self.assertEqual(self.unsettled(), 3)

    def test_still_sending_uncertain_row_holds_the_gate(self):
        self.recipient("sending", ["uncertain"])
        self.assertEqual(self.unsettled(), 1)

    def test_due_scheduled_send_holds_the_gate(self):
        now_ms = int(time.time() * 1000)
        self.db.executemany("INSERT INTO most_scheduled_send VALUES (?,?,?)", [
            ("pending", "", now_ms), ("sending", "", now_ms + 10**9),
            ("pending", "", now_ms + 10**9), ("uncertain", "", now_ms)])
        self.assertEqual(self.unsettled(), 2)

    def test_protected_replay_lists_direct_rows_without_relaxing_other_guards(self):
        _, _, eligible = self.direct_message("1")
        attempt, _, _ = self.direct_message("2")
        _, request, _ = self.direct_message("3")
        self.direct_message("4", kind="group")
        self.direct_message("5", status="sending")
        self.direct_message("6", network="signal")
        _, _, attachment = self.direct_message("7", blob="needs-cold-custody")
        self.db.execute("INSERT INTO most_chat_send VALUES (?)", (attempt,))
        self.db.execute("INSERT INTO most_request_chat VALUES (?)", (request,))
        self.recipient("sending")
        self.assertEqual(self.unsettled(), 7)
        rows = self.db.execute(REPLAY_SQL).fetchall()
        self.assertCountEqual([(row[0], row[1], row[6]) for row in rows], [
            (7, eligible, ""), (7, attachment, "needs-cold-custody"),
        ])


if __name__ == "__main__":
    unittest.main()
