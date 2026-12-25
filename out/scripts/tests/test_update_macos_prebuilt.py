"""Exercise prebuilt promotion and ordinary rollback with fictional bundles."""

import contextlib
import importlib.util
import os
from pathlib import Path
import shutil
import signal
import subprocess
import sys
import tempfile
import textwrap
import unittest
from unittest import mock


SCRIPT = Path(__file__).resolve().parents[1] / "update-macos.py"
SPEC = importlib.util.spec_from_file_location("mac_updater", SCRIPT)
update = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(update)


class PrebuiltUpdateTest(unittest.TestCase):
    prior_ref = "a" * 40
    next_ref = "b" * 40

    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.root = Path(scratch.name).resolve()
        self.updater = update.Updater(self.root / "state", self.root / "mux.app")
        self.updater.state.mkdir(mode=0o700)
        self.artifact = self.root / "prebuilt.app"
        self.schema = {"databases": {"most.db": {"version": "77", "digest": "1" * 64},
                                     "graph.db": {"version": "3", "digest": "2" * 64}},
                       "sqlite": [["github.com/mattn/go-sqlite3", "fixture version"]]}
        self.prior = self.put_bundle(self.updater.app, self.prior_ref, "c" * 40)
        self.candidate = self.put_bundle(self.artifact, self.next_ref, "d" * 40)
        self.target = self.updater.stage_path(self.next_ref)
        self.release_ref = self.prior_ref
        update.write_json(self.updater.receipt, self.prior)
        update.write_json(self.updater.config, {"repo": str(self.root), "fingerprint": "fixture signing key"})

        for name, operation in {
            "git": self.git,
            "command": self.command,
            "signed": lambda ref, repo: "fixture signing key",
            "bundle_hash": lambda path: self.bundle(path)["digest"],
            "verified_release": self.verify,
            "require_signing": self.require_signing,
            "stored_schemas": lambda path: self.bundle(path)["schema"],
            "exchange": self.exchange,
        }.items():
            patch = mock.patch.object(update, name, side_effect=operation)
            patch.start()
            self.addCleanup(patch.stop)
        compatibility = mock.patch.object(self.updater, "require_compatible_source")
        self.compatibility = compatibility.start()
        self.addCleanup(compatibility.stop)

    def put_bundle(self, path, ref, digest):
        path.mkdir(mode=0o700, exist_ok=True)
        binding = {"ref": ref, "digest": digest, "schema": self.schema, "signing": "fixture signer"}
        update.write_json(path / "binding.json", binding)
        return binding

    def bundle(self, path):
        return update.read_json(path / "binding.json")

    def git(self, repo, *args):
        if args[-1] == "--git-common-dir":
            return str(self.root / ".git")
        if args == ("status", "--porcelain"):
            return ""
        if args == ("rev-parse", "--verify", "HEAD"):
            return self.next_ref
        if args == ("rev-parse", "--verify", update.REF):
            return self.release_ref
        if args == ("update-ref", update.REF, self.next_ref, self.release_ref):
            self.release_ref = self.next_ref
            return ""
        self.fail(f"unexpected Git request {args}")

    def command(self, *args, **kwargs):
        if args[0] == "/usr/bin/ditto":
            shutil.copytree(args[1], args[2])
        else:
            self.assertEqual(tuple(map(str, args[:4])), ("/usr/bin/git", "-C", str(self.root), "merge-base"))
        return subprocess.CompletedProcess(args, 0, "", "")

    def verify(self, bundle, ref):
        record = self.bundle(bundle)
        if record["ref"] != ref:
            raise RuntimeError("fixture packaged revision differs")
        return record["digest"]

    def require_signing(self, bundle, signer):
        if self.bundle(bundle)["signing"] != signer:
            raise RuntimeError("fixture signer differs")

    def exchange(self, first, second):
        temp = self.root / "exchange"
        first.rename(temp)
        second.rename(first)
        temp.rename(second)

    def request(self):
        with self.updater.locked():
            self.updater.request(self.root, self.artifact)

    def test_prebuilt_is_reused_and_rotates_ordinary_rollback(self):
        self.updater.slots.mkdir(mode=0o700)
        self.put_bundle(self.updater.rollback, "e" * 40, "f" * 40)
        self.request()
        self.assertEqual(update.read_json(self.updater.staged), self.candidate)
        self.assertEqual(self.bundle(self.updater.app), self.prior)
        self.compatibility.assert_called_once_with(str(self.root), self.prior_ref, self.next_ref)
        self.request()
        self.assertEqual(update.command.call_count, 3)  # Two ancestry checks and one copy.
        with mock.patch.object(update, "running", side_effect=[True, False, False, False]), \
                mock.patch.object(self.updater, "build") as build, self.updater.locked():
            self.updater.run()
            self.assertEqual(self.bundle(self.updater.app), self.prior)
            self.updater.run()
        build.assert_not_called()
        self.assertEqual(update.read_json(self.updater.receipt), self.candidate)
        self.assertEqual(self.bundle(self.updater.app), self.candidate)
        self.assertEqual(self.bundle(self.updater.rollback), self.prior)
        self.assertEqual(self.bundle(self.artifact), self.candidate)
        self.assertFalse(self.target.exists())
        self.assertFalse(self.updater.staged.exists())
        self.request()
        self.assertFalse(self.updater.staged.exists())

    def test_waiting_for_an_open_app_verifies_nothing_until_it_exits(self):
        self.request()
        with mock.patch.object(update, "running", return_value=True), self.updater.locked():
            for check in (update.bundle_hash, update.signed, update.require_signing, self.compatibility):
                check.reset_mock()
            self.updater.run()
            self.updater.run()
            for check in (update.bundle_hash, update.signed, update.require_signing, self.compatibility):
                check.assert_not_called()
        self.assertEqual(update.read_json(self.updater.staged), self.candidate)
        self.assertFalse(self.updater.failed.exists())

    def test_a_bundle_changed_while_waiting_is_held_once_the_app_exits(self):
        for path in (self.updater.app, self.target):
            with self.subTest(path=path.name):
                self.release_ref = self.prior_ref
                self.request()
                original = self.bundle(path)
                update.write_json(path / "binding.json", {**original, "digest": "9" * 40})
                with mock.patch.object(update, "running", return_value=False), self.updater.locked():
                    self.updater.run()
                update.exchange.assert_not_called()
                self.assertEqual(update.read_json(self.updater.failed), {"ref": self.next_ref})
                self.assertFalse(self.updater.transaction.exists())
                update.write_json(path / "binding.json", original)

    def test_schema_or_sqlite_difference_never_promotes(self):
        for change in ({"sqlite": []}, {"databases": {"most.db": "different store"}}):
            with self.subTest(change=change):
                changed = {**self.candidate, "schema": {**self.schema, **change}}
                update.write_json(self.artifact / "binding.json", changed)
                with self.assertRaisesRegex(RuntimeError, "protected manual release required"):
                    self.request()
                self.assertEqual(self.release_ref, self.prior_ref)
                self.assertFalse(self.target.exists())
                self.assertFalse(self.updater.staged.exists())
                self.assertEqual(self.bundle(self.updater.app), self.prior)

    def test_wrong_revision_or_signer_never_promotes(self):
        for change, reason in (({"ref": self.prior_ref}, "packaged revision"),
                               ({"signing": "other"}, "signer")):
            with self.subTest(change=change):
                update.write_json(self.artifact / "binding.json", {**self.candidate, **change})
                with self.assertRaisesRegex(RuntimeError, reason):
                    self.request()
                self.assertEqual(self.release_ref, self.prior_ref)
                self.assertFalse(self.target.exists())

    def test_staging_requires_lock_and_preserves_an_existing_swap(self):
        with self.assertRaisesRegex(RuntimeError, "updater lock"):
            self.updater.request(self.root, self.artifact)
        update.write_json(self.updater.transaction, {"fixture": "swap in progress"})
        with self.assertRaisesRegex(RuntimeError, "bundle swap"):
            self.request()
        self.assertEqual(self.release_ref, self.prior_ref)
        self.assertFalse(self.target.exists())
        self.assertTrue(self.updater.transaction.is_file())

    def test_failed_promotion_clears_only_the_new_stage(self):
        def failed_update(repo, *args):
            if args[0] == "update-ref":
                raise subprocess.CalledProcessError(1, args)
            return self.git(repo, *args)

        with mock.patch.object(update, "git", side_effect=failed_update), \
                self.assertRaises(subprocess.CalledProcessError):
            self.request()
        self.assertEqual(self.release_ref, self.prior_ref)
        self.assertFalse(self.target.exists())
        self.assertFalse(self.updater.staged.exists())
        self.assertEqual(self.bundle(self.artifact), self.candidate)

    def completed_install(self):
        coordinator = self.root / "coordinator"
        self.updater.protected_slots = coordinator / "recovery/macos-protected"
        self.updater.protected_slots.mkdir(mode=0o700, parents=True)
        slot = self.updater.protected_slots / "protected-fixture"
        slot.mkdir(mode=0o700)
        cold = slot / "cold-store"
        cold.mkdir(mode=0o700)
        for name in ("most.db", "most.db-wal", "graph.db"):
            (cold / name).write_text("synthetic recovery bytes")
        older = slot / "previous.app"
        predecessor = self.put_bundle(older, "e" * 40, "f" * 40)
        predecessor["schema"] = {
            "databases": {**self.schema["databases"], "most.db": {"version": "76", "digest": "3" * 64}},
            "sqlite": [["github.com/mattn/go-sqlite3", "older fixture version"]],
        }
        update.write_json(older / "binding.json", predecessor)
        update.write_json(slot / "rollback-binding.json", {
            "candidate_ref": self.next_ref, "candidate_cdhash": self.candidate["digest"],
            "prior_ref": predecessor["ref"], "prior_cdhash": predecessor["digest"],
            "store": 76, "graph": 3, "cold_files_verified": 3,
        })
        binding, custody = self.updater.protected_slot(slot)
        update.write_json(slot / update.PROTECTED_RECEIPT, {"version": 1, "binding": binding,
                          "cold_custody": custody, "prior_schema": predecessor["schema"]})
        run = coordinator / "runs/verified-fixture"
        run.mkdir(mode=0o700, parents=True)
        terminal = run / "verified-installed.json"
        update.write_json(terminal, {"ref": self.next_ref, "cdhash": self.candidate["digest"],
                          "protected_pair": str(slot), "store": 77, "graph": 3,
                          **dict.fromkeys(update.PROTECTED_SUCCESS, True)})
        update.write_json(self.updater.app / "binding.json", self.candidate)
        return terminal, slot

    def test_reconciles_a_verified_protected_install_without_an_app_swap(self):
        terminal, slot = self.completed_install()
        self.updater.slots.mkdir(mode=0o700)
        rollback = self.put_bundle(self.updater.rollback, "7" * 40, "8" * 40)
        intact = {file: file.read_bytes() for file in slot.rglob("*") if file.is_file()}
        with self.updater.locked():
            self.updater.reconcile_protected_install(self.root, terminal)
            self.updater.reconcile_protected_install(self.root, terminal)
        self.assertEqual(self.release_ref, self.next_ref)
        self.assertEqual(update.read_json(self.updater.receipt), self.candidate)
        self.assertEqual(self.bundle(self.updater.app), self.candidate)
        self.assertEqual(self.bundle(self.updater.rollback), rollback)
        self.assertEqual({file: file.read_bytes() for file in intact}, intact)
        update.exchange.assert_not_called()

    def test_reconciliation_can_resume_after_the_ref_advanced(self):
        terminal, _ = self.completed_install()
        with self.updater.locked(), mock.patch.object(update, "write_json", side_effect=OSError("interrupted")):
            with self.assertRaisesRegex(OSError, "interrupted"):
                self.updater.reconcile_protected_install(self.root, terminal)
        self.assertEqual(self.release_ref, self.next_ref)
        self.assertEqual(update.read_json(self.updater.receipt), self.prior)
        with self.updater.locked():
            self.updater.reconcile_protected_install(self.root, terminal)
        self.assertEqual(update.read_json(self.updater.receipt), self.candidate)

    def test_reconciliation_rejects_an_unfinished_or_changed_pair(self):
        terminal, slot = self.completed_install()
        original = update.read_json(terminal)
        update.write_json(terminal, {**original, "core_ready": False})
        with self.updater.locked(), self.assertRaisesRegex(RuntimeError, "successful terminal receipt"):
            self.updater.reconcile_protected_install(self.root, terminal)
        update.write_json(terminal, original)
        (slot / "cold-store/most.db-wal").write_text("changed synthetic cold file")
        with self.updater.locked(), self.assertRaisesRegex(RuntimeError, "completed protected pair"):
            self.updater.reconcile_protected_install(self.root, terminal)
        self.assertEqual(self.release_ref, self.prior_ref)
        self.assertEqual(update.read_json(self.updater.receipt), self.prior)

    def test_reconciliation_rejects_changed_sqlite_and_another_ordinary_request(self):
        terminal, slot = self.completed_install()
        previous = slot / "previous.app"
        original = self.bundle(previous)
        update.write_json(previous / "binding.json", {**original, "schema": self.schema})
        with self.updater.locked(), self.assertRaisesRegex(RuntimeError, "predecessor schema or SQLite"):
            self.updater.reconcile_protected_install(self.root, terminal)
        update.write_json(previous / "binding.json", original)
        self.release_ref = "9" * 40
        with self.updater.locked(), self.assertRaisesRegex(RuntimeError, "pending ordinary Mac release"):
            self.updater.reconcile_protected_install(self.root, terminal)
        self.assertEqual(self.release_ref, "9" * 40)
        self.assertEqual(update.read_json(self.updater.receipt), self.prior)


# Rejects the readiness call and ignores the request to stop.
STUBBORN_HOST = textwrap.dedent("""\
    import json, os, pathlib, signal, socket, sys, time
    signal.signal(signal.SIGTERM, signal.SIG_IGN)
    pathlib.Path(sys.argv[0]).with_name("pid").write_text(str(os.getpid()))
    server = socket.socket(socket.AF_UNIX)
    server.bind(str(pathlib.Path(sys.argv[2]) / "core.sock"))
    server.listen()
    while True:
        conn, _ = server.accept()
        with conn, conn.makefile("rwb") as stream:
            stream.readline()
            stream.write(json.dumps({"ok": False}).encode() + b"\\n")
    """)


class SignatureTest(unittest.TestCase):
    def test_only_a_trusted_signature_yields_a_fingerprint(self):
        fingerprint = "AB" * 20
        with mock.patch.object(update, "git", return_value=f"G {fingerprint}"):
            self.assertEqual(update.signed("a" * 40, "repo"), fingerprint)
        for shown in ("N", f"U {fingerprint}", f"B {fingerprint}", "E", "G"):
            with self.subTest(shown=shown), mock.patch.object(update, "git", return_value=shown):
                with self.assertRaisesRegex(RuntimeError, "must have a trusted Git signature"):
                    update.signed("a" * 40, "repo")


class SchemaProbeTest(unittest.TestCase):
    @staticmethod
    def stop_leftover(record):
        with contextlib.suppress(FileNotFoundError, ProcessLookupError):
            os.kill(int(record.read_text()), signal.SIGKILL)

    def test_probe_host_that_ignores_termination_is_killed_and_the_cause_reported(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        root = Path(scratch.name).resolve()
        host = root / "mux.app/Contents/MacOS/mux-host"
        host.parent.mkdir(parents=True)
        (root / "host.py").write_text(STUBBORN_HOST)
        host.write_text(f'#!/bin/sh\nexec "{sys.executable}" -B "{root / "host.py"}" "$@"\n')
        host.chmod(0o700)
        self.addCleanup(self.stop_leftover, root / "pid")
        wait = subprocess.Popen.wait

        def impatient(process, timeout=None):
            # SIGTERM never ends this host, so its grace period need not be spent for real.
            return wait(process, timeout=0.2 if process.poll() is None and timeout == 15 and not killed else timeout)

        killed = []
        kill = subprocess.Popen.kill
        with mock.patch.object(subprocess.Popen, "wait", impatient), \
                mock.patch.object(subprocess.Popen, "kill", lambda process: (killed.append(process), kill(process))):
            with self.assertRaisesRegex(RuntimeError, "Offline Core rejected core.info"):
                update.stored_schemas(root / "mux.app")
        self.assertEqual(len(killed), 1)
        with self.assertRaises(ProcessLookupError):
            os.kill(int((root / "pid").read_text()), 0)


if __name__ == "__main__":
    unittest.main()
