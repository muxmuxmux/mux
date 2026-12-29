"""Exercise the local release CLI with tiny synthetic packages and receipts."""

import errno
import hashlib
import json
import os
from pathlib import Path
import runpy
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest import mock


SCRIPT = Path(__file__).resolve().parents[1] / "release-coordinator.py"
REF = "a" * 40
TREE = "b" * 40


class LocalRetirementTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.primary = Path(temporary.name).resolve()
        self.coordinator = self.primary / "out/build/mux-coordinator"
        self.workspace = self.coordinator / "scratch/signed-work"
        self.checkout = self.workspace / "checkout"
        self.checkout.mkdir(parents=True)
        self.run_dir = self.coordinator / "runs/signed-run"
        self.stage = self.run_dir / "staged"
        self.stage.mkdir(parents=True)
        self.slots = self.primary / "slots"
        self.slots.mkdir()
        self.marker = self.slots / "RELEASE-GATE"
        self.bin = self.primary / "bin"
        self.bin.mkdir()
        self.env = dict(os.environ, PATH=str(self.bin) + os.pathsep + os.environ["PATH"])
        self.tool("git", f"""case "$*" in
    *ls-files*) [ "$TRACK_GENERATED" != yes ] || echo tracked; exit 0 ;;
    *git-common-dir*) echo '{self.primary}/.git'; exit 0 ;;
    *show*)
        case "$*" in *'%H %G?'*) echo '{REF} G';; *) echo '{REF} {TREE} G';; esac
        exit 0 ;;
esac
exit 9
""")
        self.tool("lsof", 'if [ "$HOLD_GENERATED" = yes ]; then echo "p123"; exit 0; fi\nexit 1\n')
        self.classes = self.file(self.checkout, "out/app/shared/build/classes/test.class", b"compiled").parent
        self.leaked = self.file(self.checkout, "out/app/shared/build/test-results/results.xml", b"results")
        self.apk = self.file(self.stage, "delivery.apk", b"verified package")
        self.rollback = self.file(self.coordinator / "runs/older/staged", "rollback.apk", b"previous package")
        self.schema = self.file(self.checkout, "out/build/release-ops/schema.json", b"schema")
        self.native = self.file(self.run_dir, "native.json", b"native")
        self.duplicate = self.file(self.checkout, "out/build/release-ops/artifacts/delivery.apk", self.apk.read_bytes())
        self.apk_sha = hashlib.sha256(self.apk.read_bytes()).hexdigest()
        self.manifest = dict(owner="release", platform="Android development", ref=REF, tree=TREE,
                             filesystem=self.primary.stat().st_dev, workspace=str(self.workspace),
                             checkout=str(self.checkout), disposable=[
                                 str(self.classes.relative_to(self.workspace)),
                                 str(self.duplicate.relative_to(self.workspace)),
                                 str(self.leaked.relative_to(self.workspace)),
                             ])
        self.proof = dict(ref=REF, apk_sha256=self.apk_sha, visible_version="1.1.1", version_code=7)
        self.receipt(self.run_dir, "release-scratch.json", self.manifest)
        self.receipt(self.run_dir, "verified-stage.json", dict(
            ref=REF, version="1.1.1", versionCode=7, sha256=self.apk_sha,
            apk=str(self.apk), rollback_apk=str(self.rollback), schemaProof=str(self.schema),
            rollbackSha256=hashlib.sha256(self.rollback.read_bytes()).hexdigest(), nativeElfProof=str(self.native),
        ))

    def tool(self, name, script):
        path = self.file(self.bin, name, ("#!/bin/sh\n" + script).encode())
        path.chmod(0o700)

    def file(self, root, name, data):
        path = root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data)
        return path

    def receipt(self, root, name, data):
        return self.file(root, name, json.dumps(data).encode())

    def command(self, script="pass", *, minimum=0, preview=False):
        result = subprocess.run([
            sys.executable, "-IB", SCRIPT, "local-run", "--primary", self.primary,
            "--slots", self.slots, "--next-free-bytes", str(minimum),
            *(["--preview"] if preview else []), "--", sys.executable, "-c", script,
        ], capture_output=True, text=True, env=self.env, cwd=self.primary)
        self.assertFalse(result.stderr, result.stderr)
        return result.returncode, [json.loads(line) for line in result.stdout.splitlines()]

    def installed(self):
        return self.receipt(self.run_dir, "verified-installed.json", self.proof)

    def assert_protected(self):
        for path in (self.apk, self.rollback, self.schema, self.native, self.leaked):
            self.assertTrue(path.is_file(), str(path))

    def test_success_records_terminal_retirement_then_retries_idempotently(self):
        proof = self.run_dir / "verified-installed.json"
        stage_proof = self.run_dir / "verified-stage.json"
        ready_stage = stage_proof.read_text()
        stage_proof.unlink()
        status, (before, after) = self.command(
            "from pathlib import Path\n"
            f"assert Path({str(self.classes)!r}).is_dir()\n"
            f"assert not Path({str(self.marker)!r}).exists()\n"
            f"Path({str(stage_proof)!r}).write_text({ready_stage!r})\n"
            f"Path({str(proof)!r}).write_text({json.dumps(self.proof)!r})\n")
        self.assertEqual(status, 0)
        self.assertEqual(before["removed"], [])
        self.assertEqual(len(after["removed"]), 2)
        self.assertFalse(self.classes.exists())
        self.assertFalse(self.duplicate.exists())
        self.assert_protected()
        status, (before, after) = self.command()
        self.assertEqual(status, 0)
        self.assertEqual(before["removed"] + after["removed"], [])

    def test_signed_stage_reclaims_generated_bytes_before_install(self):
        status, (before, after) = self.command()
        self.assertEqual(status, 0)
        self.assertEqual(len(before["removed"]), 1)
        self.assertEqual(after["removed"], [])
        self.assertFalse(self.classes.exists())
        self.assertTrue(self.duplicate.is_file())
        self.installed()
        status, (before, _) = self.command()
        self.assertEqual(status, 0)
        self.assertEqual(len(before["removed"]), 1)
        self.assertFalse(self.duplicate.exists())
        self.assert_protected()

    def test_another_process_holds_shared_lease_until_retry(self):
        self.installed()
        child = subprocess.Popen([sys.executable, "-c", (
            "from pathlib import Path\nimport sys\n"
            f"marker = Path({str(self.marker)!r})\n"
            "marker.open('x').close()\nprint('held', flush=True)\nsys.stdin.read()\nmarker.unlink()\n"
        )], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
        try:
            self.assertEqual(child.stdout.readline().strip(), "held")
            status, (before,) = self.command("raise RuntimeError('operator should wait')")
            self.assertEqual(status, os.EX_TEMPFAIL)
            self.assertEqual(before["held"], ["release lease occupied"])
            self.assertTrue(self.classes.is_dir())
        finally:
            child.communicate(timeout=10)
        self.assertEqual(child.returncode, 0)
        status, (before, after) = self.command()
        self.assertEqual(status, 0)
        self.assertEqual(len(before["removed"]), 2)
        self.assertFalse(after["removed"])

    def test_full_disk_while_taking_the_lease_leaves_no_marker_behind(self):
        lease = runpy.run_path(str(SCRIPT.with_name("release-local.py")))["cleanup_lease"]
        create = Path.open

        def full(path, mode):
            stream = create(path, mode)
            self.addCleanup(stream.close)
            full_disk = mock.MagicMock(wraps=stream)
            full_disk.flush.side_effect = OSError(errno.ENOSPC, "fixture disk is full")
            return full_disk

        with mock.patch.object(Path, "open", full), self.assertRaisesRegex(OSError, "disk is full"):
            with lease(self.slots):
                self.fail("the lease was granted without its marker")
        self.assertFalse(self.marker.exists())
        with lease(self.slots) as granted:
            self.assertTrue(granted)
        self.assertFalse(self.marker.exists())

    def test_shortfall_keeps_operator_held_and_reports_actual_bytes(self):
        self.installed()
        minimum = shutil.disk_usage(self.primary).total + 1
        status, (before,) = self.command("raise RuntimeError('operator should wait')", minimum=minimum)
        self.assertEqual(status, os.EX_TEMPFAIL)
        self.assertGreater(before["shortfall"], 0)
        self.assertEqual(before["shortfall"], minimum + 1 - before["after"])
        self.assertEqual(len(before["removed"]), 2)
        self.assert_protected()

    def test_reference_open_handle_and_changed_duplicate_stay_protected(self):
        self.installed()
        self.env["HOLD_GENERATED"] = "yes"
        status, (before, _) = self.command()
        self.assertEqual(status, 0)
        self.assertEqual(before["removed"], [])
        self.env.pop("HOLD_GENERATED")
        self.manifest["retained_paths"] = [str(self.classes / "test.class")]
        self.receipt(self.run_dir, "release-scratch.json", self.manifest)
        self.duplicate.write_bytes(b"does not match the staged package")
        status, (before, _) = self.command()
        self.assertEqual(status, 0)
        self.assertEqual(before["removed"], [])
        self.assertTrue(self.classes.is_dir())
        self.assertTrue(self.duplicate.is_file())

    def test_preview_and_symlink_keep_files_in_place(self):
        self.installed()
        status, (before,) = self.command("raise RuntimeError('preview only')", preview=True)
        self.assertEqual(status, 0)
        self.assertEqual(len(before["candidates"]), 2)
        self.assertEqual(before["removed"], [])
        (self.classes / "external").symlink_to(self.stage, target_is_directory=True)
        status, (before, _) = self.command()
        self.assertEqual(status, 0)
        self.assertEqual(len(before["removed"]), 1)
        self.assertTrue(self.classes.is_dir())
        self.assert_protected()

    def test_unrecognized_manifest_and_failed_operator_do_not_change_custody(self):
        self.installed()
        self.manifest["tree"] = "c" * 40
        self.receipt(self.run_dir, "release-scratch.json", self.manifest)
        status, (before,) = self.command("raise SystemExit(8)")
        self.assertEqual(status, 8)
        self.assertEqual(before["held"], ["signed-run"])
        self.assertTrue(self.classes.is_dir())
        self.assertTrue(self.duplicate.is_file())

    def test_public_scratch_waits_for_readback_and_preserves_custody(self):
        run = self.coordinator / "runs/production"
        workspace = self.workspace.parent / "production"
        signed = self.file(run, "mux-android-arm64.apk", b"signed bytes")
        working = self.file(workspace, "staging/working-signed.apk", signed.read_bytes())
        unsigned = self.file(workspace, "staging/mux-unsigned.apk", b"unsigned bytes")
        build_receipt = self.file(workspace, "staging/build.json", b"build receipt")
        apk_hash = hashlib.sha256(signed.read_bytes()).hexdigest()
        source_hash = "c" * 64
        self.receipt(run, "release-scratch.json", dict(
            owner="release", platform="Android production direct io.most.app",
            workspace=str(workspace), filesystem_device=self.primary.stat().st_dev,
            signed_apk=str(signed), source_tree=TREE, public_signed_source=REF,
            disposable_generated_leaves=["staging/working-signed.apk", "staging/mux-unsigned.apk"],
        ))
        self.receipt(run, "protected-production-verify.json", dict(
            tree=TREE, public_signed_ref=REF, apk_sha256=apk_hash, version_code=7, version_name="1.1.1",
            unsigned_sha256=hashlib.sha256(unsigned.read_bytes()).hexdigest(), reviewed_source_sha256=source_hash,
        ))
        status, (before, _) = self.command()
        self.assertEqual(status, 0)
        self.assertEqual(before["held"], ["production"])
        self.assertTrue(working.is_file())
        self.receipt(run.parent / "publication", "verified-public-paired-release.json", dict(
            public_main=REF, version="1.1.1", android_version_code=7,
            public_platform_downloads_reachable=True, manifest_and_checksums_byte_readback=True,
            verified_assets={"mux-source.zip": "sha256:" + source_hash, "mux-android-arm64.apk": "sha256:" + apk_hash},
        ))
        status, (before, _) = self.command()
        self.assertEqual(status, 0)
        self.assertEqual(len(before["removed"]), 2)
        self.assertFalse(working.exists())
        self.assertFalse(unsigned.exists())
        self.assertTrue(signed.is_file())
        self.assertTrue(build_receipt.is_file())

    def test_one_verified_run_artifact_is_retained_after_install(self):
        working = self.file(self.run_dir, "working/delivery.apk", self.apk.read_bytes())
        self.manifest["working_duplicates"] = [dict(
            working="working/delivery.apk", retained="staged/delivery.apk", sha256=self.apk_sha,
        )]
        self.receipt(self.run_dir, "release-scratch.json", self.manifest)
        status, _ = self.command()
        self.assertEqual(status, 0)
        self.assertTrue(working.is_file())
        self.installed()
        status, (before, _) = self.command()
        self.assertEqual(status, 0)
        self.assertIn("runs/signed-run/working/delivery.apk", before["removed"])
        self.assertFalse(working.exists())
        self.assert_protected()

    def test_mac_stage_signature_controls_generated_runtime_retirement(self):
        cdhash = "e" * 40
        self.tool("codesign", '[ "$DENY_SIGN" != yes ] || exit 1\n'
                             f'if [ "$1" = -dv ]; then echo "CDHash={cdhash}" >&2; fi\nexit 0\n')
        app = self.file(self.stage, "Mux.app/Contents/Info.plist", b"signed bundle").parents[1]
        runtime = self.file(self.checkout, "out/app/desktop/build/compose/tmp/runtime/bin/java", b"generated")
        self.manifest.update(platform="macOS", disposable=[
            "checkout/out/app/desktop/build/compose/tmp", "checkout/out/build/release-ops/artifacts/delivery.apk",
        ])
        self.receipt(self.run_dir, "release-scratch.json", self.manifest)
        self.receipt(self.run_dir, "verified-stage.json", dict(
            ref=REF, version="1.1.1", buildNumber="1.1.7", cdhash=cdhash, durableApp=str(app),
        ))
        self.receipt(self.run_dir, "verified-installed.json", dict(
            ref=REF, version="1.1.1", buildNumber="1.1.7", cdhash=cdhash, core_ready=True,
        ))
        self.env["DENY_SIGN"] = "yes"
        status, (before, _) = self.command()
        self.assertEqual(status, 0)
        self.assertEqual(before["held"], ["signed-run"])
        self.assertTrue(runtime.is_file())
        self.env.pop("DENY_SIGN")
        status, (before, _) = self.command()
        self.assertEqual(status, 0)
        self.assertEqual(len(before["removed"]), 1)
        self.assertFalse(runtime.exists())
        self.assertTrue(app.is_dir())
        self.assertTrue(self.duplicate.is_file())

    def failed_operator(self):
        (self.run_dir / "verified-stage.json").unlink()
        log = self.file(self.run_dir, "first-failure.log", b"test failed: actual exit 1\n")
        self.assertTrue(self.leaked.is_file())
        return log

    def close_failure(self, log, *, exit_status=1):
        return subprocess.run([
            sys.executable, "-IB", SCRIPT, "local-close-failure", "--primary", self.primary,
            "--slots", self.slots, "--run-id", self.run_dir.name, "--exit-status", str(exit_status),
            "--evidence", log, "--evidence", self.leaked,
            "--disposable", "checkout/out/app/shared/build/classes",
            "--disposable", "checkout/out/app/android/build/kotlin",
        ], capture_output=True, text=True, env=self.env, cwd=self.primary)

    def test_closed_package_failure_retires_only_proven_generated_leaves(self):
        log = self.failed_operator()
        kotlin = self.file(self.checkout, "out/app/android/build/kotlin/kotlin.bin", b"compiled cache")
        prior = self.file(self.checkout, "out/app/android/build/intermediates/fixture", b"unchecked output")
        self.manifest["disposable"].append("checkout/out/app/android/build/intermediates")
        self.receipt(self.run_dir, "release-scratch.json", self.manifest)
        status, (before, _) = self.command()
        self.assertEqual(status, 0)
        self.assertEqual(before["removed"], [])
        self.assertEqual(self.close_failure(log).returncode, 0)
        self.assertTrue(self.classes.exists())
        self.assertTrue(kotlin.is_file())
        status, (before, _) = self.command()
        self.assertEqual(status, 0)
        self.assertEqual(len(before["removed"]), 2)
        self.assertFalse(self.classes.exists())
        self.assertFalse(kotlin.exists())
        self.assertTrue(self.duplicate.is_file())
        self.assertTrue(prior.is_file())
        self.assertTrue(log.is_file())
        self.assert_protected()
        self.assertEqual(self.close_failure(log).returncode, 0)

    def test_temporary_hold_or_changed_failure_evidence_prevents_retirement(self):
        log = self.failed_operator()
        held = self.close_failure(log, exit_status=os.EX_TEMPFAIL)
        self.assertEqual(held.returncode, 1)
        self.assertFalse((self.run_dir / "closed-failure.json").exists())
        self.assertEqual(self.close_failure(log).returncode, 0)
        hold = self.receipt(self.run_dir, "failed-hold.json", dict(reason="retry owns workspace"))
        status, (before, _) = self.command()
        self.assertEqual(status, 0)
        self.assertEqual(before["held"], ["signed-run"])
        self.assertTrue(self.classes.is_dir())
        hold.unlink()
        log.write_bytes(b"changed original log")
        status, (before, _) = self.command()
        self.assertEqual(status, 0)
        self.assertEqual(before["held"], ["signed-run"])
        self.assertTrue(self.classes.is_dir())


if __name__ == "__main__":
    unittest.main()
