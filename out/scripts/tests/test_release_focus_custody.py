"""Run the supported CLI on tiny, synthetic focus subprocesses and evidence."""

import gzip
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tarfile
import tempfile
import time
import unittest


SCRIPT = Path(__file__).resolve().parents[1] / "release-coordinator.py"
REF = "a" * 40
TREE = "b" * 40
EVIDENCE = "out/app/shared/build/test-results/junit.xml"
OUTPUT = "out/app/shared/build/classes"


class FocusCustodyTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.repo = Path(temporary.name).resolve()
        self.coordinator = self.repo / "out/build/mux-coordinator"
        self.run_dir = self.coordinator / "runs/focused"
        self.workspace = self.coordinator / "scratch/focus-focused"
        self.slots = self.repo / "slots"
        self.slots.mkdir()
        self.bin = self.repo / "bin"
        self.bin.mkdir()
        self.env = dict(os.environ, PATH=str(self.bin) + os.pathsep + os.environ["PATH"])
        self.tool("lsof", "raise SystemExit(1)\n")
        self.tool("git", f"""
from pathlib import Path
import shutil, sys
cwd = Path(sys.argv[2])
args = sys.argv[3:]
assert cwd.is_relative_to({str(self.repo)!r}), cwd
match args:
    case ['show', *_]:
        print('{REF} {TREE} G')
    case ['rev-parse', *_]:
        print({str(self.repo / '.git')!r})
    case ['for-each-ref', *_]:
        print('refs/heads/fixture')
    case ['symbolic-ref', *_]:
        raise SystemExit(1)
    case ['worktree', 'add', '--detach', path, '{REF}']:
        assert path == {str(self.workspace / 'checkout')!r}
        Path(path).mkdir()
    case ['worktree', 'remove', '--', path]:
        assert path == {str(self.workspace / 'checkout')!r}
        shutil.rmtree(path)
    case ['status', *_]:
        if (cwd / 'local-change').exists():
            print('?? local-change')
    case ['ls-files', '-z', '--others', '--ignored', '--exclude-standard']:
        for path in (cwd / 'out').rglob('*'):
            if path.is_file():
                print(path.relative_to(cwd), end='\\0')
    case _:
        raise AssertionError(args)
""")

    def tool(self, name, source):
        path = self.bin / name
        path.write_text(f"#!{sys.executable}\n" + source)
        path.chmod(0o700)

    def arguments(self, operator, extra=(), *, focus=True):
        command = "focus-run" if focus else "local-run"
        args = [sys.executable, "-IB", SCRIPT, command, "--primary", self.repo,
                "--slots", self.slots, "--next-free-bytes", "0"]
        if focus:
            args.extend(["--ref", REF, "--run-id", "focused", "--evidence", EVIDENCE,
                         "--disposable", OUTPUT, *extra])
        args.extend(["--", sys.executable, "-c", operator])
        return args

    def invoke(self, operator="pass", extra=(), *, focus=True, status=0):
        result = subprocess.run(self.arguments(operator, extra, focus=focus), env=self.env,
                                cwd=self.repo, capture_output=True, text=True, timeout=60)
        self.assertEqual(result.returncode, status, result.stdout + result.stderr)
        return [json.loads(line) for line in result.stdout.splitlines()]

    def operator(self, *, unknown=False, evidence=True):
        output = """
from pathlib import Path
import os
assert Path(os.environ['TMPDIR']).is_dir()
def record(name, data):
    path = Path(name)
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(data)
"""
        output += f"record({(OUTPUT + '/fixture.class')!r}, b'compiled')\n"
        if evidence:
            output += f"record({EVIDENCE!r}, b'<testsuite tests=12/>')\n"
        if unknown:
            output += "record('out/build/unique-proof.txt', b'new proof to preserve')\n"
        return output + "print('focus command proof', flush=True)\n"

    def verify_evidence(self, *, status=0, missing=()):
        self.assertIn(b"focus command proof", gzip.decompress((self.run_dir / "operator.log.gz").read_bytes()))
        terminal = json.loads((self.run_dir / "focus-terminal.json").read_bytes())
        self.assertEqual((terminal["ref"], terminal["tree"], terminal["exit"]), (REF, TREE, status))
        self.assertEqual(terminal["missing"], list(missing))
        if EVIDENCE not in missing:
            with tarfile.open(self.run_dir / "evidence.tar.gz", "r:gz") as archive:
                self.assertEqual(archive.extractfile(EVIDENCE).read(), b"<testsuite tests=12/>")

    def test_normal_command_preserves_evidence_then_removes_owned_workspace(self):
        before, start, after = self.invoke(self.operator())
        self.assertEqual(start["ref"], REF)
        self.assertEqual(after["removed"], ["scratch/focus-focused"])
        self.assertTrue(all(key in before["allocated_before"] for key in ("scratch", "runs", "recovery")))
        self.assertGreater(after["allocated_after"]["runs"], 0)
        self.assertFalse(self.workspace.exists())
        self.verify_evidence()

    def test_failed_command_retains_first_log_and_retires_known_outputs(self):
        *_, after = self.invoke(self.operator(evidence=False) + "raise SystemExit(19)\n", status=19)
        self.assertEqual(after["removed"], ["scratch/focus-focused"])
        self.verify_evidence(status=19, missing=(EVIDENCE,))

    def refuse_to_start(self, command, status):
        args = self.arguments("")
        args[args.index("--") + 1:] = [command]
        result = subprocess.run(args, env=self.env, cwd=self.repo, capture_output=True, text=True, timeout=60)
        self.assertEqual(result.returncode, status, result.stdout + result.stderr)
        after = json.loads(result.stdout.splitlines()[-1])
        self.assertEqual((after["removed"], after["held"]), (["scratch/focus-focused"], []))
        self.assertFalse(self.workspace.exists())
        terminal = json.loads((self.run_dir / "focus-terminal.json").read_bytes())
        self.assertEqual((terminal["exit"], terminal["missing"]), (status, [EVIDENCE]))
        self.assertIn(b"could not start", gzip.decompress((self.run_dir / "operator.log.gz").read_bytes()))

    def test_missing_command_is_recorded_and_retires_its_workspace(self):
        self.refuse_to_start(self.repo / "no-such-command", 127)

    def test_command_without_permission_is_recorded_and_retires_its_workspace(self):
        plain = self.repo / "plain-file"
        plain.write_text("not a program")
        self.refuse_to_start(plain, 126)

    def test_explicit_retry_hold_is_revisited_by_normal_local_run(self):
        *_, after = self.invoke(self.operator() + "raise SystemExit(9)\n", ("--hold-for", "test retry owner"), status=9)
        self.assertEqual(after["held"], ["focused"])
        self.assertTrue(self.workspace.is_dir())
        self.verify_evidence(status=9)
        (self.run_dir / "focus-hold.json").unlink()
        before, after = self.invoke(focus=False)
        self.assertEqual(before["removed"], ["scratch/focus-focused"])
        self.assertEqual(after["removed"], [])
        self.verify_evidence(status=9)

    def test_unknown_ignored_output_keeps_workspace_and_terminal_proof(self):
        *_, after = self.invoke(self.operator(unknown=True))
        self.assertEqual(after["held"], ["focused"])
        self.assertTrue((self.workspace / "checkout/out/build/unique-proof.txt").is_file())
        self.verify_evidence()

    def test_interruption_retains_output_in_terminal_custody(self):
        # Queue an interruption while flushed command output is waiting in the pipe.
        args = self.arguments("import os, signal\nos.kill(os.getppid(), signal.SIGSTOP)\n" + self.operator() + (
            "import time\n"
            "Path(os.environ['TMPDIR'], 'ready').touch()\n"
            "time.sleep(30)\n"
        ))
        process = subprocess.Popen(args, cwd=self.repo, env=self.env,
                                   stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        try:
            ready = self.workspace / "tmp/ready"
            deadline = time.monotonic() + 60
            while not ready.exists() and process.poll() is None and time.monotonic() < deadline:
                time.sleep(0.01)
            self.assertTrue(ready.exists())
            os.kill(process.pid, signal.SIGTERM)
            os.kill(process.pid, signal.SIGCONT)
            public, errors = process.communicate(timeout=60)
            self.assertEqual(process.returncode, 130, public + errors)
        finally:
            if process.poll() is None:
                process.terminate()
                os.kill(process.pid, signal.SIGCONT)
                process.communicate(timeout=60)
        self.assertFalse(self.workspace.exists())
        self.verify_evidence(status=130)


if __name__ == "__main__":
    unittest.main()
