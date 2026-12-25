"""Scratch handling of the C ABI smoke script. Go, the C compiler and Java are stand-ins."""

from pathlib import Path
import os
import subprocess
import tempfile
import unittest


SCRIPT = Path(__file__).resolve().parents[1] / "abi-smoke-test.sh"


class ScratchTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.root = Path(scratch.name).resolve()
        self.temporary = self.root / "tmp"
        self.temporary.mkdir()
        tools = {name: "exit 0" for name in ("install_name_tool", "cc", "javac")}
        # The last argument is the data folder inside the work directory.
        tools["java"] = 'for data; do :; done; test -d "$data"; echo "$data" > "$SEEN"; exit "$STATUS"'
        tools["go"] = "exit 0"
        for name, body in tools.items():
            tool = self.root / "bin" / name
            tool.parent.mkdir(exist_ok=True)
            tool.write_text(f"#!/bin/sh\n{body}\n")
            tool.chmod(0o700)
        # mktemp on macOS prefers the user's own temporary folder to TMPDIR.
        mktemp = self.root / "bin/mktemp"
        mktemp.write_text('#!/bin/sh\nmkdir "$TMPDIR/work" && echo "$TMPDIR/work"\n')
        mktemp.chmod(0o700)

    def smoke(self, *work, status=0):
        env = dict(os.environ, PATH=f"{self.root / 'bin'}{os.pathsep}{os.environ['PATH']}", JAVA_HOME=str(self.root),
                   TMPDIR=str(self.temporary), SEEN=str(self.root / "seen"), STATUS=str(status))
        run = subprocess.run(["sh", str(SCRIPT), *map(str, work)], env=env, capture_output=True, text=True)
        self.assertEqual(run.returncode, status, run.stderr)
        return Path((self.root / "seen").read_text().strip()).parent

    def test_own_scratch_is_removed_after_success_and_failure(self):
        for status in (0, 1):
            with self.subTest(status=status):
                self.assertEqual(self.smoke(status=status), self.temporary / "work")
                self.assertEqual(list(self.temporary.iterdir()), [])

    def test_a_named_work_folder_is_kept(self):
        work = self.root / "kept"
        self.assertEqual(self.smoke(work), work)
        self.assertTrue((work / "data").is_dir())


if __name__ == "__main__":
    unittest.main()
