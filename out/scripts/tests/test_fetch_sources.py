"""Pinned source fetch against the committed deps.lock. Git is a recording fake; no network."""

from pathlib import Path
import os
import re
import shutil
import subprocess
import tempfile
import unittest


SCRIPTS = Path(__file__).resolve().parents[1]
LOCK = SCRIPTS.parent / "deps.lock"

# Records each call and, like Git, rejects an empty revision or remote.
FAKE_GIT = """#!/bin/sh
printf '%s\\n' "$*" >> "$GIT_LOG"
for arg; do
  [ -n "$arg" ] || exit 128
done
"""


class FetchSourcesTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        root = Path(scratch.name)
        script = root / "out/scripts/fetch-sources.sh"
        script.parent.mkdir(parents=True)
        shutil.copyfile(SCRIPTS / script.name, script)
        shutil.copyfile(LOCK, root / "out/deps.lock")
        git = root / "bin/git"
        git.parent.mkdir()
        git.write_text(FAKE_GIT)
        git.chmod(0o700)
        log = root / "git.log"
        env = dict(os.environ, PATH=str(git.parent) + os.pathsep + os.environ["PATH"], GIT_LOG=str(log))
        self.result = subprocess.run(["sh", str(script)], env=env, capture_output=True, text=True)
        self.calls = [line.split() for line in log.read_text().splitlines()]
        self.pins = [line.split() for line in LOCK.read_text().split("# ---- native")[0].splitlines()
                     if line.strip() and not line.startswith("#")]

    def cloned(self):
        return {call[2] for call in self.calls if call[:2] == ["clone", "-q"]}

    def checkouts(self):
        return {call[-1] for call in self.calls if "checkout" in call}

    def test_every_checkout_is_the_release_set_or_a_recorded_commit(self):
        self.assertEqual(self.result.returncode, 0, self.result.stderr)
        release_set = re.search(r"^# release_set: (\S+)$", LOCK.read_text(), re.M).group(1)
        recorded = {pin[-2] for pin in self.pins}
        self.assertTrue(self.checkouts())
        self.assertLessEqual(self.checkouts(), recorded | {release_set})

    def test_a_connector_replaced_by_a_mux_fork_is_read_from_the_fork(self):
        forked = [pin for pin in self.pins if pin[0].startswith("go.mau.fi/mautrix-")
                  and pin[-1].startswith("https://github.com/muxmuxmux/")]
        self.assertTrue(forked)
        for pin in forked:
            connector = pin[0].removeprefix("go.mau.fi/mautrix-")
            with self.subTest(connector=connector):
                self.assertIn(pin[-1], self.cloned())
                self.assertIn(pin[-2], self.checkouts())
                self.assertNotIn(f"https://github.com/mautrix/{connector}", self.cloned())


if __name__ == "__main__":
    unittest.main()
