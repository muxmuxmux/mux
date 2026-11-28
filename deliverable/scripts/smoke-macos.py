#!/usr/bin/env python3
"""Exercise the packaged host with disposable data and no provider requests."""
import json
import pathlib
import socket
import sqlite3
import subprocess
import sys
import tempfile
import time

APP = pathlib.Path(sys.argv[1]).resolve()
HOST = APP / "Contents/MacOS/mux-host"
CHECK_WINDOW = "--window" in sys.argv[2:]
SCREENSHOTS = APP.parent / "smoke-screenshots"


def connect(path, method, **params):
    conn = socket.socket(socket.AF_UNIX)
    conn.settimeout(8)
    try:
        conn.connect(str(path))
        conn.sendall(json.dumps({"method": method, "params": params}).encode() + b"\n")
        return conn
    except OSError:
        conn.close()
        raise


def call(path, method, **params):
    with connect(path, method, **params) as conn, conn.makefile("rb") as incoming:
        frame = json.loads(incoming.readline())
    assert frame["ok"], (method, frame)
    return frame.get("result")


def start(root):
    process = subprocess.Popen([HOST, "--synthetic", root, "offline"])
    deadline = time.monotonic() + 20
    while time.monotonic() < deadline:
        if process.poll() is not None:
            raise RuntimeError(f"Core host exited with {process.returncode}")
        try:
            if call(root / "core.sock", "desktop.ping") == 1:
                return process
        except OSError:
            time.sleep(0.1)
    process.terminate()
    process.wait(timeout=10)
    raise RuntimeError("Core host did not become ready")


def seed(database):
    with sqlite3.connect(database) as db:
        db.executescript("""
            INSERT INTO most_account (id, kind, network, remote_name, created_ts, updated_ts)
            VALUES ('imap:alice', 'email', 'imap', 'alice@example.com', 1, 1),
                   ('imap:bob', 'email', 'imap', 'bob@example.com', 1, 1);
            INSERT INTO most_conversation (id, account_id, native_id, kind, title, last_activity_ts)
            VALUES (1, 'imap:alice', 'fixture-a', 'email_thread', 'Alice', 1760000000000),
                   (2, 'imap:bob', 'fixture-b', 'email_thread', 'Bob', 1760000000001);
            INSERT INTO most_item (account_id, conversation_id, kind, native_id, ts, summary, payload)
            VALUES ('imap:alice', 1, 'email', 'item-a', 1760000000000, 'Agenda for Alice',
                    '{"subject":"Agenda","text":"Agenda for Alice","from":{"name":"Alice","addr":"alice@example.com"}}'),
                   ('imap:bob', 2, 'email', 'item-b', 1760000000001, 'Agenda for Bob',
                    '{"subject":"Agenda","text":"Agenda for Bob","from":{"name":"Bob","addr":"bob@example.com"}}');
        """)


def verify(root):
    path = root / "core.sock"
    assert call(path, "core.info")["version"]
    nets = {info["id"]: info for info in call(path, "networks.list")}
    assert {"imap", "telegram"} <= nets.keys()
    imap = call(path, "login.start", network="imap", flow_id=nets["imap"]["flows"][0]["id"])
    assert {row["id"] for row in imap["step"]["user_input"]["fields"]} >= {"password", "smtp_mode"}
    assert len(call(path, "hub.threads", limit=10)) == 2
    scoped = call(path, "hub.threads", account_ids=["imap:alice"])
    assert [row["title"] for row in scoped] == ["Alice"]
    search = call(path, "search.query", scope="hub", query="Agenda", rail={"account_ids": ["imap:alice"]})
    assert [hit["item"]["conversation_id"] for hit in search["messages"]] == [1]
    assert call(path, "channel.items", conversation_id=1)[0]["summary"] == "Agenda for Alice"

    second = subprocess.run([HOST, "--synthetic", root, "offline"], capture_output=True, timeout=5)
    assert second.returncode != 0 and b"Core host lock" in second.stderr
    assert call(path, "desktop.ping") == 1

    with connect(path, "desktop.subscribe") as stream, stream.makefile("rb") as incoming:
        assert json.loads(incoming.readline())["ok"]
        call(path, "draft.set", conversation_id=1, text="Hello Alice")
        while json.loads(incoming.readline())["type"] != "hub.changed":
            pass
        assert call(path, "draft.get", conversation_id=1)["text"] == "Hello Alice"
        assert call(path, "draft.get", conversation_id=2)["text"] == ""

    with connect(path, "channel.send", conversation_id=1, text="Forbidden in synthetic mode") as conn:
        with conn.makefile("rb") as incoming:
            assert not json.loads(incoming.readline())["ok"]


def verify_window(root):
    # Capture only the window belonging to this disposable app instance.
    script = """
        import CoreGraphics
        import Foundation
        let pid = Int(CommandLine.arguments[1])!
        let windows = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], 0)
            as? [[String: Any]] ?? []
        if let window = windows.first(where: {
            $0[kCGWindowOwnerPID as String] as? Int == pid &&
            $0[kCGWindowLayer as String] as? Int == 0
        }), let id = window[kCGWindowNumber as String] as? Int { print(id) }
    """
    SCREENSHOTS.mkdir(exist_ok=True)
    for name, width, height in [("desktop", 1160, 760), ("phone-landscape", 780, 370), ("phone-portrait", 390, 740)]:
        log_path = root / f"{name}.log"
        with log_path.open("w") as log:
            app = subprocess.Popen(
                [APP / "Contents/MacOS/mux", root / "core.sock", str(width), str(height)], stdout=log, stderr=log
            )
            try:
                deadline = time.monotonic() + 30
                while time.monotonic() < deadline and app.poll() is None:
                    output = log_path.read_text()
                    expected = ("accounts.list", "hub.threads", "conversation.get", "channel.items")
                    if all(f"Shared Core call: {method}" in output for method in expected):
                        break
                    time.sleep(0.25)
                else:
                    raise RuntimeError(f"Shared App did not load the synthetic Hub and channel: {log_path.read_text()}")
                time.sleep(1.0)
                check = subprocess.run(
                    ["xcrun", "swift", "-e", script, str(app.pid)], capture_output=True, text=True, timeout=12, check=True
                )
                window_id = check.stdout.strip()
                if not window_id.isdecimal():
                    raise RuntimeError("Shared App window is unavailable for capture")
                target = SCREENSHOTS / f"{name}.png"
                subprocess.run(["/usr/sbin/screencapture", "-x", "-l", window_id, target], timeout=12, check=True)
                assert target.stat().st_size > 1000
                print(f"Shared App rendered from packaged Core at {width} × {height}: {target}")
            finally:
                if app.poll() is None:
                    app.terminate()
                    app.wait(timeout=10)


with tempfile.TemporaryDirectory(prefix="mux-test.", dir="/private/tmp") as directory:
    root = pathlib.Path(directory)
    host = start(root)
    call(root / "core.sock", "desktop.stop")
    assert host.wait(timeout=10) == 0
    seed(root / "data/most.db")
    host = start(root)
    try:
        verify(root)
        if CHECK_WINDOW:
            verify_window(root)
        call(root / "core.sock", "desktop.stop")
        assert host.wait(timeout=10) == 0
        host = start(root)
        assert call(root / "core.sock", "draft.get", conversation_id=1)["text"] == "Hello Alice"
    finally:
        if host.poll() is None:
            host.terminate()
            host.wait(timeout=10)

print("macOS smoke passed: real Core, account scope, login form, timeline, draft event and restart, writer lock, offline send gate")
