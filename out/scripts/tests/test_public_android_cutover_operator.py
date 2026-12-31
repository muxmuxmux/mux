"""Operator selection tests with synthetic receipts, key, APK bytes and leases only."""

import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "release-handset"))

from public_cutover import CutoverError, DIRECT_SIGNER
from public_cutover_adb import Result
from public_cutover_operator import OpenSSLKey, apply_selection, verify_selection


OLD_REF, NEW_REF = "a" * 40, "b" * 40
OLD_TREE, NEW_TREE = "c" * 40, "d" * 40
SOURCE_SIGNER = "E" * 40
SPKI = bytes.fromhex("3059301306072a8648ce3d020106082a8648ce3d03010703420004") + b"p" * 64
APKS = (b"fixture previous release APK", b"fixture new release APK")


def digest(data):
    return hashlib.sha256(data).hexdigest()


class OperatorSelection(unittest.TestCase):
    def setUp(self):
        self.scratch = tempfile.TemporaryDirectory()
        self.addCleanup(self.scratch.cleanup)
        self.root = Path(self.scratch.name).resolve()
        self.slots = self.root / "gradle-slots"
        self.slots.mkdir()
        (self.slots / "README.md").write_text("fixture\n")
        self.slot = self.slots / "fixture.android.slot"
        self.handset = self.root / "mux-handset-readonly-sole.lock"
        for lock in (self.slot, self.handset):
            lock.write_text(f"fixture PID={os.getpid()}\n")
            lock.chmod(0o600)
        self.stages = []
        for index, (ref, tree, apk) in enumerate(zip((OLD_REF, NEW_REF), (OLD_TREE, NEW_TREE), APKS)):
            path = self.root / f"build{index}.apk"
            path.write_bytes(apk)
            self.stages.append(dict(
                signed_ref=ref, tree=tree, android_signed_apk=str(path), apk_bytes=len(apk), apk_sha256=digest(apk),
                public_signed_ref="e"*40, reviewed_source_sha256="f"*64,
                android_signing_cert_sha256=DIRECT_SIGNER, non_debuggable=True, verify_payload_identity=True,
                verified_16k_zip_alignment=True, version_name=f"1.0.{100+index}", version_code=300+index))
        self.schema = {
            "ref": NEW_REF, "tree": NEW_TREE, "predecessor": OLD_REF, "same_schema_and_sqlite": True,
            "synthetic_only": True, "connectors_started": False, "live_snapshots": False, "sqlite_fts5_verified": True,
            "sqlite_version": "3.55.0", "store_path": [79, 79, 79], "graph_path": [4, 4, 4],
            "store_schema": {"rows": 315, "sha256": "4" * 64},
            "graph_schema": {"rows": 16, "sha256": "5" * 64},
            "current_driver_sha256": "1" * 64, "driver_source_sha256": "1" * 64,
            "predecessor_driver_sha256": "2" * 64, "predecessor_proof_sha256": "3" * 64,
            "current_driver_buildinfo_sha256": "4" * 64,
        }
        self.target = dict(serial="fixture:1000", hardware_serial="fictional-phone", user=0, enrollment="c"*64,
                           public_key_sha256=digest(SPKI))
        self.calls = []
        self.changed_inputs = b""
        self.signature = "G"

    def save(self, name, record):
        path = self.root / name
        data = json.dumps(record).encode()
        path.write_bytes(data)
        return {"path": str(path), "sha256": digest(data)}

    def select(self):
        manifest = self.save("selection.json", dict(
            repository=str(self.root), source_signer=SOURCE_SIGNER,
            incumbent=self.save("old.json", self.stages[0]), candidate=self.save("new.json", self.stages[1]),
            schema=self.save("schema.json", self.schema), target=self.target,
            tools={"adb": "/fixture/adb", "aapt2": "/fixture/aapt2", "apksigner": "/fixture/apksigner"},
            lease={"slots": str(self.slots), "pid": os.getpid(), **{
                field: {"path": str(path), "sha256": digest(path.read_bytes())}
                for field, path in (("slot", self.slot), ("handset", self.handset))
            }}))
        return verify_selection(Path(manifest["path"]), manifest["sha256"], run=self.git)

    def git(self, argv, **options):
        self.calls.append(argv)
        self.assertEqual(("/usr/bin/git", "--no-replace-objects", "-C", str(self.root)), argv[:4])
        command = argv[4]
        if command == "show":
            ref = argv[-1]
            tree = {OLD_REF: OLD_TREE, NEW_REF: NEW_TREE}[ref]
            return Result(f"{ref} {tree} {self.signature} {SOURCE_SIGNER}\n".encode(), b"", 0)
        if command == "merge-base":
            self.assertEqual("--is-ancestor", argv[5])
            self.assertIn(argv[-2:], ((OLD_REF, NEW_REF), (NEW_REF, "refs/heads/main")))
            return Result(b"", b"", 0)
        self.assertEqual("diff", command)
        self.assertIn("out/deps.lock", argv)
        self.assertIn("out/core/localmx", argv)
        return Result(self.changed_inputs, b"", 0)

    def test_local_verification_has_no_lease_device_or_signer_dependency(self):
        selection = self.select()
        self.assertEqual([79, 4], [selection.plan.store, selection.plan.graph])
        self.assertEqual((300, 301), (selection.plan.incumbent.code, selection.plan.candidate.code))
        self.assertEqual(["show", "show", "merge-base", "merge-base", "diff"], [call[4] for call in self.calls])
        self.slot.unlink()
        with self.assertRaisesRegex(CutoverError, "only packaging lease"):
            selection.lease.verify()

    def test_bad_source_signature_and_changed_connector_inputs_are_held(self):
        self.signature = "U"
        with self.assertRaisesRegex(CutoverError, "good release signature"):
            self.select()
        self.signature = "G"
        self.changed_inputs = b"out/core/localmx/bridge.go\n"
        with self.assertRaisesRegex(CutoverError, "unchanged Store, Graph, SQLite and connector"):
            self.select()

    def test_wrong_public_signer_and_older_code_are_held(self):
        self.stages[1]["android_signing_cert_sha256"] = "0" * 64
        with self.assertRaisesRegex(CutoverError, "public Direct stage"):
            self.select()
        self.stages[1]["android_signing_cert_sha256"] = DIRECT_SIGNER
        self.stages[1]["version_code"] = 299
        with self.assertRaisesRegex(CutoverError, "strictly newer"):
            self.select()

    def test_modified_apk_and_incompatible_offline_proof_are_held(self):
        path = Path(self.stages[1]["android_signed_apk"])
        path.write_bytes(APKS[1] + b"tampered")
        with self.assertRaisesRegex(CutoverError, "bytes changed"):
            self.select()
        path.write_bytes(APKS[1])
        self.schema["store_path"] = [79, 80, 80]
        with self.assertRaisesRegex(CutoverError, "unchanged first and repeat"):
            self.select()
        self.schema["store_path"] = [79, 79, 79]
        self.schema["predecessor"] = "a" * 39 + "b"
        with self.assertRaisesRegex(CutoverError, "predecessor-bound"):
            self.select()

    def test_exact_admitted_owner_and_post_preflight_notice_reach_cutover(self):
        selection = self.select()
        events = []

        def factory(plan, **options):
            self.assertEqual(selection.plan, plan)
            self.assertEqual("fixture:1000", options["serial"])
            self.assertEqual(selection.incumbent.path, options["rollback"])
            self.assertEqual(selection.candidate.path, options["candidate"])
            self.assertTrue(options["lease"](plan.target))
            self.assertTrue(options["compatibility"](plan).rollback_verified)

            def preflight():
                events.append("preflight")
                return SimpleNamespace(operation="f" * 64)

            def apply(prepared, notice):
                events.append("apply")
                self.assertEqual((prepared.operation, plan.candidate.code, plan.candidate.sha256, 1000),
                                 (notice.operation, notice.candidate_code, notice.candidate_sha256, notice.delivered_at))
                return "verified"

            return SimpleNamespace(preflight=preflight, apply=apply)

        def acknowledge(candidate, token):
            events.append("notice")
            self.assertEqual(selection.plan.candidate, candidate)
            return token

        result = apply_selection(selection, sign=lambda data: data, public_der=SPKI, acknowledge=acknowledge,
                                 factory=factory, wall=lambda: 1000)
        self.assertEqual("verified", result)
        self.assertEqual(["preflight", "notice", "apply"], events)
        events.clear()
        with self.assertRaisesRegex(CutoverError, "notice was not acknowledged"):
            apply_selection(selection, sign=lambda data: data, public_der=SPKI, acknowledge=lambda *_: "",
                            factory=factory)
        self.assertEqual(["preflight"], events)

    def test_key_and_lease_rejections_do_not_open_a_transport(self):
        selection = self.select()
        options = dict(sign=lambda _: b"", acknowledge=self.fail, factory=self.fail)
        with self.assertRaisesRegex(CutoverError, "enrolled P-256"):
            apply_selection(selection, public_der=b"wrong", **options)
        (self.slots / "unrelated.slot").touch()
        with self.assertRaisesRegex(CutoverError, "only packaging lease"):
            apply_selection(selection, public_der=SPKI, **options)
        (self.slots / "unrelated.slot").unlink()
        self.handset.chmod(0o644)
        with self.assertRaisesRegex(CutoverError, "owner-only"):
            apply_selection(selection, public_der=SPKI, **options)

    @unittest.skipUnless(Path("/usr/bin/openssl").is_file(), "system OpenSSL is unavailable")
    def test_system_signer_uses_only_disposable_owner_key(self):
        private_key = self.root / "fixture-private.pem"
        self.assertEqual(0, subprocess.run(("/usr/bin/openssl", "ecparam", "-name", "prime256v1",
                                           "-genkey", "-noout", "-out", str(private_key)),
                                          capture_output=True, timeout=5).returncode)
        private_key.chmod(0o600)
        key = OpenSSLKey(private_key)
        public_key = self.root / "fixture-public.der"
        public_key.write_bytes(key.public_der())
        message = b"fixture canonical signed request"
        signature = self.root / "fixture-signature.der"
        signature.write_bytes(key.sign(message))
        verified = subprocess.run(("/usr/bin/openssl", "dgst", "-sha256", "-verify", str(public_key),
                                   "-keyform", "DER", "-signature", str(signature)), input=message,
                                  capture_output=True, timeout=5)
        self.assertEqual(0, verified.returncode, verified.stderr)
        private_key.chmod(0o644)
        with self.assertRaisesRegex(CutoverError, "owner-only"):
            key.public_der()
