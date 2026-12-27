#!/usr/bin/env python3
"""Exercise the packaged host with disposable data and no provider requests."""
import atexit
import json
import os
import pathlib
import pwd
import signal
import socket
import sqlite3
import stat
import subprocess
import sys
import tempfile
import threading
import time
from contextlib import contextmanager

APP = pathlib.Path(sys.argv[1]).resolve()
HOST = APP / "Contents/MacOS/mux-host"
CHECK_WINDOW = "--window" in sys.argv[2:]
SCREENSHOTS = APP.parent / "smoke-screenshots"


def fixture_directory():
    configured = os.environ.get("MUX_MACOS_FIXTURE_SCRATCH")
    if not configured:
        return tempfile.TemporaryDirectory(prefix="mux-test.", dir="/private/tmp")
    scratch = pathlib.Path(configured)
    home = pathlib.Path(pwd.getpwuid(os.getuid()).pw_dir)
    if (not scratch.is_absolute() or str(scratch.resolve(strict=True)) != configured
            or scratch.parts[-4:] != ("out", "build", "mux-coordinator", "scratch")
            or not scratch.parents[3].is_relative_to(home) or scratch.parents[3] == home):
        raise ValueError("Use canonical Git-ignored coordinator scratch under the primary checkout")
    for folder in (scratch, *scratch.parents):
        info = folder.lstat()
        if not stat.S_ISDIR(info.st_mode) or info.st_uid not in (0, os.getuid()) or info.st_mode & 0o022:
            raise ValueError("An ancestor of the coordinator fixture scratch is not a trusted directory")
    info = scratch.lstat()
    if info.st_uid != os.getuid() or stat.S_IMODE(info.st_mode) != 0o700:
        raise ValueError("The coordinator fixture scratch must be owned by you with mode 0700")
    checkout = scratch.parents[3]
    metadata = checkout / ".git"
    for folder in (metadata, metadata / "objects"):
        info = folder.lstat()
        if not stat.S_ISDIR(info.st_mode) or info.st_uid != os.getuid() or info.st_mode & 0o022:
            raise ValueError("The coordinator fixture scratch must belong to a primary Git checkout")
    head = (metadata / "HEAD").lstat()
    ignore = checkout / "out/.gitignore"
    ignore_info = ignore.lstat()
    if (not stat.S_ISREG(head.st_mode) or head.st_uid != os.getuid() or head.st_mode & 0o022
            or not stat.S_ISREG(ignore_info.st_mode) or ignore_info.st_uid != os.getuid() or ignore_info.st_mode & 0o022
            or not 1 <= ignore_info.st_size <= 4096):
        raise ValueError("The coordinator fixture checkout is missing its Git metadata or build ignore rule")
    with ignore.open(encoding="utf-8") as file:
        rules = [line.strip() for line in file.read(4097).splitlines()]
    if "build/" not in rules or any(rule.startswith("!") for rule in rules):
        raise ValueError("The coordinator fixture scratch must be Git-ignored")
    return tempfile.TemporaryDirectory(prefix="mux-test.", dir=scratch)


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


STARTED = []


def stop_started():
    # A check can fail while its host still runs. The local updater treats any mux-host process
    # as a running app, so none may outlive this script. Each host gets its own attempt: one that
    # cannot be killed or reaped does not leave the others running.
    for process in STARTED:
        try:
            if process.poll() is None:
                process.kill()
                process.wait(timeout=10)
        except Exception as error:
            print(f"smoke: could not stop fixture host {getattr(process, 'pid', '?')}: {error}",
                  file=sys.stderr)


def exit_on_terminate(signum, frame):
    # SIGTERM's default action ends Python without its exit handlers, so the hosts would survive.
    sys.exit(128 + signum)


atexit.register(stop_started)
if (threading.current_thread() is threading.main_thread()
        and signal.getsignal(signal.SIGTERM) is signal.SIG_DFL):
    signal.signal(signal.SIGTERM, exit_on_terminate)


def start(root, mode="offline"):
    process = subprocess.Popen([HOST, "--synthetic", root, mode])
    STARTED.append(process)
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
    deadline = time.monotonic() + 20
    while True:
        status = call(path, "core.info")
        if status["ready"]:
            break
        if time.monotonic() >= deadline:
            raise RuntimeError("Expanded Mac Core did not become ready")
        time.sleep(0.1)
    assert status["version"]
    for method, params in [
        ("desktop.sources.run", {"source": "maccontacts", "request": True}),
        ("desktop.sources.run", {"source": "maccalendar", "request": True}),
        ("desktop.sources.run", {"source": "imessage", "request": True}),
        ("desktop.sources.run", {"source": "macphotos", "request": True}),
        ("desktop.photos.thumbnail", {"id": "macphotos:Zml4dHVyZQ", "size": 240}),
        ("macphotos.list", {}),
        ("macphotos.ingest", {"assets": []}),
    ]:
        with connect(path, method, **params) as conn, conn.makefile("rb") as incoming:
            assert not json.loads(incoming.readline())["ok"], method
    nets = {info["id"]: info for info in call(path, "networks.list")}
    expected_networks = {
        "telegram", "whatsapp", "signal", "discord", "line", "matrix", "xmpp", "irc",
        "gmail", "imap", "pop3", "outlook", "github", "googlechat", "messenger", "instagram",
        "linkedin", "x", "reddit", "slack", "imessage", "muxai", "applefindmy",
    }
    assert set(nets) == expected_networks, (expected_networks - nets.keys(), nets.keys() - expected_networks)
    start_errors = {key: info["start_error"] for key, info in nets.items() if info.get("start_error")}
    assert not start_errors, start_errors
    assert not nets["imessage"]["flows"] and not nets["imessage"]["capabilities"]["broadcasts"]["supported"]
    assert nets["telegram"].get("needs_config") or {row["id"] for row in nets["telegram"]["flows"]} == {"phone", "qr"}
    assert {row["id"] for row in nets["whatsapp"]["flows"]} == {"phone", "qr"}
    assert {row["id"] for row in nets["signal"]["flows"]} == {"qr"}
    assert {row["id"] for row in nets["matrix"]["flows"]} == {"password", "sso"}
    assert nets["applefindmy"]["running"] and {row["id"] for row in nets["applefindmy"]["flows"]} == {"apple_account"}
    # Provider sign-in remains outside the synthetic host's offline boundary.
    with connect(path, "login.start", network="applefindmy", flow_id="apple_account") as conn, conn.makefile("rb") as incoming:
        rejected = json.loads(incoming.readline())
        assert not rejected["ok"] and "unavailable in the Mac preview" in rejected["error"]
    assert call(path, "graph.status")["state"] == "on"
    assert call(path, "profiles.list") is not None
    for network, flow, step_type in [
        ("gmail", "app_password", "user_input"),
        ("pop3", "incoming_tls", "user_input"),
        ("outlook", "oauth", "user_input"),
        ("github", "token", "user_input"),
        ("github", "device", "user_input"),
        ("whatsapp", "phone", "user_input"),
        ("discord", "DEBUG_USERINPUT_token", "user_input"),
        ("matrix", "sso", "user_input"),
        ("xmpp", "password", "user_input"),
        ("linkedin", "cookies", "cookies"),
        ("linkedin", "password", "user_input"),
        ("googlechat", "paste", "user_input"),
        ("messenger", "messenger", "cookies"),
        ("instagram", "instagram", "cookies"),
        ("x", "cookies", "cookies"),
        ("reddit", "browser", "cookies"),
        ("slack", "token", "cookies"),
        ("slack", "email", "user_input"),
    ]:
        response = call(path, "login.start", network=network, flow_id=flow)
        assert response["step"]["type"] == step_type, (network, response["step"]["type"], step_type)
        response_id = response["login_id"]
        call(path, "login.cancel", login_id=response_id)
        with connect(path, "login.submit", login_id=response_id, step_id=response["step"]["step_id"], input={}) as conn:
            assert not json.loads(conn.makefile("rb").readline())["ok"]
    with connect(path, "login.start", network="matrix", flow_id="unsupported") as conn:
        rejected = json.loads(conn.makefile("rb").readline())
        assert not rejected["ok"] and "unavailable on Mac" in rejected["error"]
    subprocess.run([APP / "Contents/MacOS/mux-auth", "--self-test"], check=True, timeout=10)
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



@contextmanager
def disposable_window(root, log, *args):
    # LaunchServices registers GUI bundles even when launched by executable path.
    # Only the private copy belongs to this fixture. APP can be installed or a rollback.
    lsregister = (
        "/System/Library/Frameworks/CoreServices.framework/Frameworks/"
        "LaunchServices.framework/Support/lsregister"
    )
    with tempfile.TemporaryDirectory(prefix="window.", dir=root) as directory:
        stage = pathlib.Path(directory)
        (stage / ".metadata_never_index").touch()
        app = stage / "mux.app"
        subprocess.run(["/usr/bin/ditto", APP, app], check=True)
        process = subprocess.Popen(
            [app / "Contents/MacOS/mux", root / "core.sock", *args], stdout=log, stderr=log
        )
        try:
            yield process
        finally:
            if process.poll() is None:
                process.terminate()
                try:
                    process.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait(timeout=10)
            records = subprocess.check_output([lsregister, "-dump"], text=True, errors="replace")
            registered = any(
                line.startswith("path:") and line[5:].split(" (0x", 1)[0].strip() == str(app)
                for line in records.splitlines()
            )
            if registered:
                subprocess.run([lsregister, "-u", app], check=True, capture_output=True)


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
        with log_path.open("w") as log, disposable_window(root, log, str(width), str(height)) as app:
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


def verify_notification_startup():
    for mode, expected in (("notifications", True), ("notifications-unavailable", False)):
        with fixture_directory() as directory:
            root = pathlib.Path(directory)
            host = start(root, mode)
            try:
                path = root / "core.sock"
                assert call(path, "desktop.notifications.status") is expected, mode
                assert call(path, "core.info")["version"]
                with connect(path, "desktop.notifications") as conn, conn.makefile("rb") as incoming:
                    assert not json.loads(incoming.readline())["ok"]
            finally:
                host.terminate()
                host.wait(timeout=10)


def verify_fixture_root_rejections(root):
    session = "d764ab8b-6557-43cb-9a7e-222cf542a556"
    for mode, argument in (("--synthetic", "offline"), ("--archive-fixture", session), ("--archive-review-fixture", session)):
        alias = root.with_name(root.name + "-alias")
        alias.symlink_to(root, target_is_directory=True)
        try:
            missing = root.with_name(root.name + "-missing")
            for path in (alias, root / ".." / root.name, root / "mux-test.outside1", missing):
                rejected = subprocess.run([HOST, mode, path, argument], input="", capture_output=True, text=True, timeout=5)
                assert rejected.returncode != 0 and "fixture directory" in rejected.stderr, rejected.stderr
            assert not missing.exists()
            root.chmod(0o755)
            try:
                rejected = subprocess.run([HOST, mode, root, argument], input="", capture_output=True, text=True, timeout=5)
                assert rejected.returncode != 0 and "fixture directory" in rejected.stderr, rejected.stderr
            finally:
                root.chmod(0o700)
        finally:
            alias.unlink()
    assert not any(root.iterdir())


if __name__ == "__main__":
    verify_notification_startup()
    with fixture_directory() as directory:
        root = pathlib.Path(directory)
        if os.environ.get("MUX_MACOS_FIXTURE_SCRATCH"):
            verify_fixture_root_rejections(root)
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
            before = {account["id"] for account in call(root / "core.sock", "accounts.list")}
            assert {"imap:alice", "imap:bob"} <= before
            call(root / "core.sock", "account.remove", account_id="imap:alice")
            after = {account["id"] for account in call(root / "core.sock", "accounts.list")}
            assert after == before - {"imap:alice"}, (before, after)
        finally:
            if host.poll() is None:
                host.terminate()
                host.wait(timeout=10)

    print("macOS smoke passed: account discovery and offline login/cancel and removal fixtures, browser cookie scope, Graph/profiles, draft restart, writer lock, send gate")
