"""Fixture host cleanup in the Mac smoke scripts. The host is a local stand-in; no app is started."""

from pathlib import Path
import os
import signal
import subprocess
import sys
import tempfile
import textwrap
import time
import unittest


SCRIPT = Path(__file__).resolve().parents[1] / "smoke-macos.py"

# Answers the readiness ping and then never exits, like a host that ignores its stop request.
HOST = textwrap.dedent("""\
    import json, pathlib, socket, sys, time
    server = socket.socket(socket.AF_UNIX)
    server.bind(str(pathlib.Path(sys.argv[2]) / "core.sock"))
    server.listen()
    while True:
        conn, _ = server.accept()
        with conn, conn.makefile("rwb") as stream:
            method = json.loads(stream.readline())["method"]
            stream.write(json.dumps({"ok": method == "desktop.ping", "result": 1}).encode() + b"\\n")
    """)

# Loads the smoke script as the archive smoke scripts do, starts a host and fails a later check.
DRIVER = textwrap.dedent("""\
    import importlib.util, pathlib, sys
    script, app, root = sys.argv[1:]
    sys.argv = [script, app]
    spec = importlib.util.spec_from_file_location("mux_fixture", script)
    fixture = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(fixture)
    host = fixture.start(pathlib.Path(root))
    print(host.pid, flush=True)
    fixture.call(pathlib.Path(root) / "core.sock", "desktop.stop")
    """)

# Starts two hosts and then waits, like a smoke run that is terminated in the middle of a check.
TERMINATED_DRIVER = textwrap.dedent("""\
    import importlib.util, pathlib, sys, time
    script, app, first, second = sys.argv[1:]
    sys.argv = [script, app]
    spec = importlib.util.spec_from_file_location("mux_fixture", script)
    fixture = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(fixture)
    for root in (first, second):
        print(fixture.start(pathlib.Path(root)).pid, flush=True)
    time.sleep(120)
    """)

# Tracks a child that cannot be killed ahead of a running host, then fails a later check.
UNSTOPPABLE_DRIVER = textwrap.dedent("""\
    import importlib.util, pathlib, sys
    script, app, root = sys.argv[1:]
    sys.argv = [script, app]
    spec = importlib.util.spec_from_file_location("mux_fixture", script)
    fixture = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(fixture)

    class Unstoppable:
        pid = 0
        def poll(self):
            return None
        def kill(self):
            raise PermissionError("cannot stop this one")

    fixture.STARTED.append(Unstoppable())
    host = fixture.start(pathlib.Path(root))
    print(host.pid, flush=True)
    fixture.call(pathlib.Path(root) / "core.sock", "desktop.stop")
    """)


class FixtureHostCleanupTest(unittest.TestCase):
    def fixture(self, driver, *data):
        # A short path keeps the fixture socket within the Unix socket name limit.
        scratch = tempfile.TemporaryDirectory(dir="/tmp")
        self.addCleanup(scratch.cleanup)
        root = Path(scratch.name).resolve()
        binary = root / "mux.app/Contents/MacOS/mux-host"
        binary.parent.mkdir(parents=True)
        (root / "host.py").write_text(HOST)
        binary.write_text(f'#!/bin/sh\nexec "{sys.executable}" -B "{root / "host.py"}" "$@"\n')
        binary.chmod(0o700)
        (root / "driver.py").write_text(driver)
        for name in data:
            (root / name).mkdir()
        return root

    def assert_gone(self, pid):
        with self.assertRaises(ProcessLookupError):
            os.kill(pid, 0)

    def test_failed_check_leaves_no_fixture_host_running(self):
        root = self.fixture(DRIVER, "data")

        # The host inherits the driver's output, so files stand in for pipes that it would hold open.
        with (root / "stdout").open("w") as stdout, (root / "stderr").open("w") as stderr:
            status = subprocess.run(
                [sys.executable, "-B", root / "driver.py", SCRIPT, root / "mux.app", root / "data"],
                stdout=stdout, stderr=stderr, timeout=120).returncode
        pid = int((root / "stdout").read_text())
        self.addCleanup(self.kill, pid)
        self.assertNotEqual(status, 0)
        self.assertIn("desktop.stop", (root / "stderr").read_text())
        self.assert_gone(pid)

    def test_terminated_run_leaves_no_fixture_host_running(self):
        root = self.fixture(TERMINATED_DRIVER, "a", "b")
        with (root / "stdout").open("w") as stdout, (root / "stderr").open("w") as stderr:
            driver = subprocess.Popen(
                [sys.executable, "-B", root / "driver.py", SCRIPT, root / "mux.app", root / "a", root / "b"],
                stdout=stdout, stderr=stderr)
            self.addCleanup(self.kill, driver.pid)
            deadline = time.monotonic() + 60
            pids = []
            while len(pids) < 2 and driver.poll() is None and time.monotonic() < deadline:
                time.sleep(0.05)
                pids = [int(line) for line in (root / "stdout").read_text().split()]
            for pid in pids:
                self.addCleanup(self.kill, pid)
            self.assertEqual(len(pids), 2, (root / "stderr").read_text())
            driver.send_signal(signal.SIGTERM)
            status = driver.wait(timeout=60)
        self.assertEqual(status, 128 + signal.SIGTERM)
        for pid in pids:
            self.assert_gone(pid)

    def test_child_that_cannot_be_stopped_does_not_keep_the_others_running(self):
        root = self.fixture(UNSTOPPABLE_DRIVER, "data")
        with (root / "stdout").open("w") as stdout, (root / "stderr").open("w") as stderr:
            status = subprocess.run(
                [sys.executable, "-B", root / "driver.py", SCRIPT, root / "mux.app", root / "data"],
                stdout=stdout, stderr=stderr, timeout=120).returncode
        pid = int((root / "stdout").read_text())
        self.addCleanup(self.kill, pid)
        self.assertNotEqual(status, 0)
        self.assertIn("cannot stop this one", (root / "stderr").read_text())
        self.assert_gone(pid)

    @staticmethod
    def kill(pid):
        try:
            os.kill(pid, signal.SIGKILL)
        except ProcessLookupError:
            pass


if __name__ == "__main__":
    unittest.main()
