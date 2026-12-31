"""Prepared APK session and Android status fixtures. No SDK binary or device is run."""

import base64
from dataclasses import replace
import hashlib
import json
from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "release-handset"))

from public_cutover import (  # noqa: E402
    Artifact, COMMAND, Compatibility, CutoverError, DIRECT_SIGNER, FRAME, Notice, PACKAGE,
    Plan, SERVICE, Target,
)
from public_cutover_adb import (  # noqa: E402
    AdbPlatform, Result, SealedCompatibility, active_sessions, apk_path, bounded_run, make_public_cutover, route_fingerprint,
)


ADB = "/sdk/adb"
AAPT = "/sdk/aapt2"
SIGN = "/sdk/apksigner"
SERIAL = "fixture:1234"
HARDWARE = "fixture-hardware"
USER = 0
EPOCH = "a" * 64
ENROLLMENT = "e" * 64
BASE_PATH = "/data/app/~~example==/io.most.app-fixture/base.apk"
WALL = 1_800_000_000
PREFIX = (ADB, "-H", "127.0.0.1", "-P", "5037", "-s", SERIAL)


def result(text, code=0, error=b""):
    return Result(text.encode(), error, code)


class AndroidFixture:
    def __init__(self, directory):
        self.root = Path(directory).resolve()
        self.rollback = self.root / "rollback.apk"
        self.candidate = self.root / "candidate.apk"
        self.rollback.write_bytes(b"fixture OLD APK")
        self.candidate.write_bytes(b"fixture NEW APK")
        old = Artifact(PACKAGE, "1.0.200", 2027010100, hashlib.sha256(self.rollback.read_bytes()).hexdigest(),
                       DIRECT_SIGNER, False)
        new = Artifact(PACKAGE, "1.0.201", 2027010101, hashlib.sha256(self.candidate.read_bytes()).hexdigest(),
                       DIRECT_SIGNER, False)
        self.plan = Plan(Target(route_fingerprint(SERIAL, HARDWARE, USER), USER, ENROLLMENT), old, new, 79, 4)
        self.installed = old
        self.commands = []
        self.elapsed = 0.0
        self.epoch = EPOCH
        self.created = False
        self.written = False
        self.generation = 100
        self.competing = False
        self.connected = True
        self.current_user = USER
        self.sdk = "35"
        self.other_package_states = ""
        self.hardware = HARDWARE
        self.call = False
        self.recording = False
        self.archive = False
        self.job = "unknown"
        self.dump_shape = True
        self.active_lease = True
        self.evidence = Compatibility(self.plan, True, True, True, True)
        receipt = self.root / "compatibility.json"
        self.sealed_bytes = b'{"fixture":"ordinary-verified"}'
        receipt.write_bytes(self.sealed_bytes)
        self.seal = SealedCompatibility(receipt, hashlib.sha256(self.sealed_bytes).hexdigest(), self.decode_receipt)
        self.commit_reply = "Success"
        self.session_slow = 0.0
        self.lose_verified_reply = False
        self.postflight_args = []

    def wall(self):
        return WALL + self.elapsed

    def monotonic(self):
        return self.elapsed

    def sleep(self, seconds):
        self.elapsed += seconds

    def decode_receipt(self, plan, evidence):
        assert plan == self.plan and evidence == self.sealed_bytes
        return self.evidence

    def options(self):
        return dict(opted_in=True, serial=SERIAL, adb=ADB, aapt2=AAPT, apksigner=SIGN,
                    rollback=self.rollback, candidate=self.candidate,
                    lease=lambda target: self.active_lease and target == self.plan.target,
                    compatibility=self.seal, run=self.run, monotonic=self.monotonic)

    def platform(self):
        return AdbPlatform(self.plan, **self.options())

    def operator(self):
        return make_public_cutover(self.plan, sign=lambda _: b"\x30\x44" + b"x" * 68,
                                   wall=self.wall, sleep=self.sleep, **self.options())

    def session_dump(self):
        if not self.dump_shape:
            return "Unknown inventory:\n"
        text = "Active install sessions:\n"
        if self.created:
            text += (
                "  Session 7:\n"
                f"    userId=0 mOriginalInstallerUid=2000 mInstallerUid=2000 createdMillis={self.generation}\n"
                "    mOriginalInstallerPackageName=com.android.shell installerPackageName=com.android.shell\n"
                f"    appPackageName={PACKAGE} sizeBytes={self.candidate.stat().st_size} installerPackageName=null\n"
                "    mCommitted=false mSealed=false mDestroyed=false\n"
                "    params.isMultiPackage=false params.isStaged=false mParentSessionId=-1\n"
            )
        if self.competing:
            text += "  Session 8:\n    userId=0 appPackageName=example.other\n"
        return text + "Historical install sessions:\n  Session 6:\n"

    def wire(self, args):
        if args == (COMMAND, "hello"):
            record = {"status": "hello", "epoch": self.epoch, "enrollment": ENROLLMENT}
        else:
            assert args[:2] == (COMMAND, "request") and len(args) == 4
            payload = base64.urlsafe_b64decode(args[2] + "=" * (-len(args[2]) % 4))
            fields = payload.decode().splitlines()
            verb = fields[1]
            assert fields[2:4] == [self.epoch, ENROLLMENT]
            assert fields[7:11] == [str(self.plan.incumbent.code), self.plan.incumbent.sha256,
                                    str(self.plan.candidate.code), self.plan.candidate.sha256]
            status = {"preflight":"ready", "grant":"granted", "postflight":"verified", "cancel":"cancelled"}[verb]
            record = {"status": status, "nonce": fields[5]}
            if verb != "cancel":
                record.update(store=79, graph=4, connected_bridges=2, connected_mail=1)
            if verb == "grant":
                assert self.written
                record["commit_before"] = int(self.wall()) + 25
            if verb == "postflight":
                self.postflight_args.append(args)
                if self.lose_verified_reply and len(self.postflight_args) == 1:
                    return result("", code=1, error=b"adb: error: closed")
        return Result(b"Service state\r\n    " + FRAME + json.dumps(record).encode() + b"\r\n", b"", 0)

    def run(self, command, *, timeout, limit, stream=None):
        assert isinstance(command, tuple) and timeout > 0 and limit > 0
        self.commands.append(command)
        if command[0] == AAPT:
            assert command[1:3] == ("dump", "badging")
            artifact = self.plan.incumbent if command[3] == str(self.rollback) else self.plan.candidate
            return result(f"package: name='{PACKAGE}' versionCode='{artifact.code}' versionName='{artifact.version}'\n")
        if command[0] == SIGN:
            assert command[1:3] == ("verify", "--print-certs")
            return result(f"Signer #1 certificate SHA-256 digest: {DIRECT_SIGNER}\n")
        assert command[:len(PREFIX)] == PREFIX, command
        args = command[len(PREFIX):]
        if args == ("get-state",):
            return result("device\n" if self.connected else "unauthorized\n")
        assert args[0] == "shell", args
        cmd = args[1:]
        if cmd == ("am", "get-current-user"):
            return result(f"{self.current_user}\n")
        if cmd == ("getprop", "ro.serialno"):
            return result(self.hardware + "\n")
        if cmd == ("dumpsys", "package", PACKAGE):
            return result(f"Packages:\n Package [{PACKAGE}] (123):\n"
                          f"  versionCode={self.installed.code} minSdk=30 targetSdk=35\n"
                          f"  versionName={self.installed.version}\n  pkgFlags=[ HAS_CODE ]\n"
                          "  User 0: installed=true hidden=false suspended=false\n" + self.other_package_states)
        if cmd == ("pm", "path", "--user", "0", PACKAGE):
            return result(f"package:{BASE_PATH}\n")
        if cmd == ("sha256sum", BASE_PATH):
            return result(f"{self.installed.sha256}  {BASE_PATH}\n")
        if cmd[:4] == ("cmd", "role", "get-role-holders", "--user"):
            assert cmd[4] == "0"
            return result(PACKAGE + "\n" if cmd[5] == "android.app.role.DIALER" else "")
        if cmd == ("pm", "query-services", "--components", "--user", "0",
                   "-a", "android.telecom.InCallService", "-p", PACKAGE):
            return result(PACKAGE + "/.MuxInCallService\n")
        if cmd == ("dumpsys", "telephony.registry"):
            return result(f"  mCallState={1 if self.call else 0}\n")
        if cmd == ("dumpsys", "telecom"):
            return result("  mCalls:\n  mCallAudioManager:\n")
        if cmd == ("dumpsys", "audio"):
            return result(f"RecordActivityMonitor dump time: fixture\nriid 5; active? {str(self.recording).lower()}\n"
                          "AudioDeviceBroker:\n")
        if cmd == ("dumpsys", "activity", "activities"):
            activity = f"topResumedActivity: {PACKAGE}/.AccountExportBrowserActivity\n" if self.archive else ""
            return result("ACTIVITY MANAGER ACTIVITIES (dumpsys activity activities)\n"+activity)
        if cmd[:6] == ("cmd", "jobscheduler", "get-job-state", "-u", "0", PACKAGE):
            if self.job == "unknown":
                return result(f"unknown(u0a123/jid{cmd[6]})\n", code=22)
            return result(self.job+"\n")
        if cmd == ("dumpsys", "package", "installs"):
            self.elapsed += self.session_slow
            return result(self.session_dump())
        if cmd == ("getprop", "ro.build.version.sdk"):
            return result(f"{self.sdk}\n")
        if cmd[:6] == ("dumpsys", "activity", "--user", str(USER), "service", SERVICE):
            return self.wire(cmd[6:])
        if cmd[:4] == ("cmd", "package", "install-create", "-r"):
            assert not self.created and cmd[4:] == ("--user", "0", "--pkg", PACKAGE, "-S",
                                                     str(self.candidate.stat().st_size)), cmd
            self.created = True
            return result("Success: created install session [7]\n")
        if cmd[:5] == ("-T", "cmd", "package", "install-write", "-S"):
            assert self.created and not self.written and cmd[6:] == ("7", "base.apk", "-"), cmd
            payload = stream.read()
            assert payload == self.candidate.read_bytes() and cmd[5] == str(len(payload))
            self.written = True
            return result(f"Success: streamed {len(payload)} bytes\n")
        if cmd == ("cmd", "package", "install-abandon", "7"):
            assert self.created
            self.created = False
            return result("Success\n")
        if cmd == ("cmd", "package", "install-commit", "7"):
            assert self.created and self.written and timeout <= 30
            if self.commit_reply == "Success":
                self.created = False
                self.installed = self.plan.candidate
                self.epoch = "b" * 64
            return result(self.commit_reply+"\n")
        raise AssertionError(command)


class AndroidAdapterTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.device = AndroidFixture(directory.name)

    def apply(self):
        operator = self.device.operator()
        ready = operator.preflight()
        candidate = self.device.plan.candidate
        return operator.apply(ready, Notice(ready.operation, candidate.code, candidate.sha256, self.device.wall()))

    def test_full_owner_cutover_uses_normal_prepared_session_commands(self):
        self.assertEqual(self.apply().connected_bridges, 2)
        apk_size = str(self.device.candidate.stat().st_size)
        mutations = [argv[len(PREFIX):] for argv in self.device.commands if argv[:len(PREFIX)] == PREFIX
                     and any("install-" in item for item in argv)]
        self.assertEqual(mutations, [
            ("shell", "cmd", "package", "install-create", "-r", "--user", "0", "--pkg", PACKAGE, "-S", apk_size),
            ("shell", "-T", "cmd", "package", "install-write", "-S", apk_size, "7", "base.apk", "-"),
            ("shell", "cmd", "package", "install-commit", "7"),
        ])
        self.assertFalse(any(part in ("--staged", "-d", "-g", "connect", "pair", "start-server")
                             for argv in self.device.commands for part in argv))

    def test_adb_result_loss_reuses_signed_postflight_without_another_commit(self):
        self.device.lose_verified_reply = True
        self.apply()
        self.assertEqual(len(self.device.postflight_args), 2)
        self.assertEqual(*self.device.postflight_args)
        self.assertEqual(sum("install-commit" in command for command in self.device.commands), 1)

    def test_local_artifact_hash_and_signed_compatibility_are_mandatory(self):
        platform = self.device.platform()
        self.device.evidence = replace(self.device.evidence, rollback_verified=False)
        with self.assertRaisesRegex(CutoverError, "compatibility"):
            platform.verify(self.device.plan)
        self.device.evidence = replace(self.device.evidence, rollback_verified=True)
        self.device.candidate.write_bytes(b"unverified changed APK")
        with self.assertRaisesRegex(CutoverError, "bytes changed"):
            platform.verify(self.device.plan)
        self.assertTrue(all(command[0] != ADB for command in self.device.commands))

    def test_changed_sealed_compatibility_does_not_touch_sdk_or_device(self):
        self.device.seal.path.write_bytes(b'{"fixture":"different evidence"}')
        with self.assertRaisesRegex(CutoverError, "bytes changed"):
            self.device.platform().verify(self.device.plan)
        self.assertEqual(self.device.commands, [])

    def test_wrong_explicit_user_hardware_and_inactive_lease_block_before_dump(self):
        for name, value in (("current_user", 10), ("hardware", "another-device"), ("active_lease", False),
                            ("connected", False)):
            with self.subTest(check=name):
                original = getattr(self.device, name)
                setattr(self.device, name, value)
                with self.assertRaises(CutoverError):
                    self.device.platform().observe(self.device.plan.target)
                setattr(self.device, name, original)
        self.assertFalse(any("service" in command for command in self.device.commands))
        with self.assertRaises(CutoverError):
            AdbPlatform(self.device.plan, **(self.device.options() | {"opted_in":False}))

    def test_service_dump_targets_the_exact_user_and_legacy_android_fails_closed(self):
        with tempfile.TemporaryDirectory() as work:
            fixture = AndroidFixture(work)
            platform = fixture.platform()
            fixture.sdk = "32"
            with self.assertRaisesRegex(CutoverError, "user-scoped service dump"):
                platform.dump(fixture.plan.target, SERVICE, (COMMAND, "hello"), 8)
            dump = PREFIX + ("shell", "dumpsys", "activity")
            self.assertFalse(any(command[:len(dump)] == dump for command in fixture.commands))
            fixture.sdk = "33"
            self.assertIn(FRAME, platform.dump(fixture.plan.target, SERVICE, (COMMAND, "hello"), 8))
            self.assertEqual(fixture.commands[-1], dump + ("--user", str(USER), "service", SERVICE, COMMAND, "hello"))

    def test_separate_installed_or_unknown_android_users_hold_before_dump(self):
        with tempfile.TemporaryDirectory() as work:
            fixture = AndroidFixture(work)
            fixture.other_package_states = "  User 10: installed=false pending=true hidden=false suspended=false\n"
            self.assertEqual(fixture.platform().observe(fixture.plan.target).installed, fixture.plan.incumbent)
            for row in ("  User 10: installed=true hidden=true suspended=true\n",
                        "  User 10: pending=true\n", "  User 10: installed=maybe\n",
                        "  User 10: installed=false installed=true\n",
                        "  User 10: installed=false\n  User 10: installed=false\n"):
                with self.subTest(row=row):
                    fixture.commands.clear()
                    fixture.other_package_states = row
                    with self.assertRaisesRegex(CutoverError, "Android user"):
                        fixture.operator().preflight()
                    self.assertFalse(any("service" in command or "install-create" in command for command in fixture.commands))

    def test_unsupported_dump_arguments_never_reach_adb(self):
        platform = self.device.platform()
        for service, args in (
            ("example.other/.Service", (COMMAND, "hello")),
            (SERVICE, (COMMAND, "request", "payload;status", "signature")),
            (SERVICE, (COMMAND, "request", "payload", "signature", "extra")),
        ):
            with self.assertRaisesRegex(CutoverError, "Unsupported managed Android dump"):
                platform.dump(self.device.plan.target, service, args, 8)
        self.assertEqual(self.device.commands, [])

    def test_busy_jobs_calls_recordings_or_archive_blocks_before_install_session(self):
        for name, value in (("job", "active"), ("call", True), ("recording", True), ("archive", True),
                            ("competing", True), ("dump_shape", False)):
            with self.subTest(check=name):
                original = getattr(self.device, name)
                setattr(self.device, name, value)
                with self.assertRaises(CutoverError):
                    self.device.operator().preflight()
                setattr(self.device, name, original)
        self.assertFalse(any("install-create" in command for command in self.device.commands))

    def test_replaced_owned_session_generation_cannot_be_written_or_abandoned(self):
        platform = self.device.platform()
        target = self.device.plan.target
        platform.verify(self.device.plan)
        session = platform.create_session(target, self.device.plan.candidate)
        self.device.generation += 1
        with self.assertRaisesRegex(CutoverError, "session"):
            platform.write_session(target, session, self.device.plan.candidate)
        with self.assertRaisesRegex(CutoverError, "session"):
            platform.abandon_session(target, session)
        self.assertFalse(any("install-write" in command or "install-abandon" in command for command in self.device.commands))

    def test_expired_or_unconfirmed_commit_does_not_replay(self):
        platform = self.device.platform()
        target = self.device.plan.target
        platform.verify(self.device.plan)
        session = platform.create_session(target, self.device.plan.candidate)
        platform.write_session(target, session, self.device.plan.candidate)
        self.device.session_slow = 1
        with self.assertRaisesRegex(CutoverError, "deadline"):
            platform.commit_session(target, session, 0.25)
        self.assertFalse(any("install-commit" in command for command in self.device.commands))
        self.device.session_slow = 0
        self.device.commit_reply = "Pending user action"
        self.assertFalse(platform.commit_session(target, session, 10))
        for action in (lambda: platform.commit_session(target, session, 10),
                       lambda: platform.abandon_session(target, session)):
            with self.assertRaisesRegex(CutoverError, "uncommitted session"):
                action()
        self.assertEqual(sum("install-commit" in command for command in self.device.commands), 1)

    def test_exact_session_can_be_abandoned_before_commit(self):
        platform = self.device.platform()
        platform.verify(self.device.plan)
        session = platform.create_session(self.device.plan.target, self.device.plan.candidate)
        self.device.competing = True
        platform.abandon_session(self.device.plan.target, session)
        self.assertFalse(self.device.created)
        self.assertTrue(self.device.competing)

    def test_unknown_inventory_and_non_single_or_unsafe_apk_paths_fail_closed(self):
        for output in ("Active install sessions:\n  Unknown records\nHistorical install sessions:\n",
                       "Active install sessions:\n  Session 2:\n  Session 2:\nHistorical install sessions:\n"):
            with self.assertRaises(CutoverError):
                active_sessions(output)
        for path in ("package:/sdcard/base.apk", "package:/data/app/a/../base.apk",
                     f"package:{BASE_PATH}\npackage:/data/app/a/base.apk"):
            with self.assertRaises(CutoverError):
                apk_path(path)

    def test_bounded_runner_rejects_excess_output_without_device_process(self):
        with self.assertRaisesRegex(CutoverError, "output exceeded"):
            bounded_run((sys.executable, "-c", "print('fixture' * 1000)"), timeout=2, limit=100)


if __name__ == "__main__":
    unittest.main()
