"""Synthetic Skiko release archives. Apple signing tools are mocked."""

import hashlib
from pathlib import Path
import runpy
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo


SCRIPT = Path(__file__).resolve().parents[1] / "sign-macos-skiko.py"
SIGNING = ["/usr/bin/codesign", "--force", "--sign", "fixture", "--options", "runtime", "--timestamp",
           "--keychain", "fixture-keychain"]
TEAM = "ABCDEF1234"
LIBRARY = "libskiko-macos-x64.dylib"
CHECKSUM = LIBRARY + ".sha256"
MANIFEST = "META-INF/MANIFEST.MF"


class SkikoSigningTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.directory = Path(scratch.name)
        self.jar = self.directory / "skiko-awt-runtime-macos-arm64-fixture.jar"
        self.sign_runtime = runpy.run_path(str(SCRIPT))["sign_runtime"]
        self.details = ("Authority=Developer ID Application: Fixture\n"
                        f"TeamIdentifier={TEAM}\n"
                        "CodeDirectory v=20500 flags=0x10000(runtime)\nTimestamp=fixture\n")
        self.entries = {MANIFEST: b"Manifest-Version: 1.0\n", LIBRARY: b"Compose ad hoc library",
                        CHECKSUM: b"1" * 64, "META-INF/other": b"other entry"}
        self.apple = Mock(side_effect=self.apple_tool)

    def write_jar(self, entries):
        with ZipFile(self.jar, "w") as archive:
            archive.comment = b"runtime fixture"
            for name, data in entries.items():
                entry = ZipInfo(name, (2026, 12, 15, 12, 0, 0))
                entry.compress_type = ZIP_DEFLATED
                entry.external_attr = 0o100644 << 16
                archive.writestr(entry, data)
        self.jar.chmod(0o640)

    def apple_tool(self, command, **kwargs):
        library = command[-1]
        self.assertEqual(library.name, LIBRARY)
        if command[:2] == ["/usr/bin/lipo", "-archs"]:
            return "x86_64\n"
        if command[:-1] == SIGNING:
            self.assertEqual(library.read_bytes(), self.entries[LIBRARY])
            library.write_bytes(b"Developer ID library")
        elif command[1:3] == ["--display", "--verbose=4"]:
            return self.details
        else:
            self.assertEqual(command[:-1], ["/usr/bin/codesign", "--verify", "--strict"])
            self.assertTrue(kwargs["check"])

    def run_signing(self):
        with patch.dict(self.sign_runtime.__globals__, {
            "subprocess": SimpleNamespace(run=self.apple, check_output=self.apple, STDOUT=-2),
        }):
            self.sign_runtime(self.directory, TEAM, SIGNING)

    def test_replaces_the_intel_library_and_its_checksum_only(self):
        self.write_jar(self.entries)
        self.run_signing()
        self.assertEqual(self.apple.call_count, 4)
        self.assertEqual(self.jar.stat().st_mode & 0o777, 0o640)
        self.assertEqual(list(self.directory.iterdir()), [self.jar])
        with ZipFile(self.jar) as archive:
            self.assertEqual(archive.namelist(), list(self.entries))
            self.assertEqual(archive.comment, b"runtime fixture")
            changed = {name for name in self.entries if archive.read(name) != self.entries[name]}
            self.assertEqual(changed, {LIBRARY, CHECKSUM})
            self.assertEqual(archive.read(LIBRARY), b"Developer ID library")
            self.assertEqual(archive.read(CHECKSUM), hashlib.sha256(archive.read(LIBRARY)).hexdigest().encode())
            self.assertEqual(archive.getinfo(MANIFEST).date_time, (2026, 12, 15, 12, 0, 0))

    def test_missing_secure_timestamp_keeps_the_original_jar(self):
        self.write_jar(self.entries)
        before = self.jar.read_bytes()
        self.details = self.details.replace("Timestamp=fixture", "Signed Time=fixture")
        with self.assertRaisesRegex(ValueError, "timestamped Developer ID"):
            self.run_signing()
        self.assertEqual(self.jar.read_bytes(), before)

    def test_signed_jar_or_missing_sidecar_is_rejected_before_signing(self):
        for entries in ({**self.entries, "META-INF/FIXTURE.RSA": b"signed"},
                        {name: data for name, data in self.entries.items() if name != CHECKSUM}):
            with self.subTest(entries=list(entries)):
                self.write_jar(entries)
                before = self.jar.read_bytes()
                with self.assertRaises(ValueError):
                    self.run_signing()
                self.assertEqual(self.jar.read_bytes(), before)
        self.apple.assert_not_called()

    def test_jar_without_an_intel_library_is_left_untouched(self):
        self.write_jar({MANIFEST: self.entries[MANIFEST]})
        before = self.jar.read_bytes()
        self.run_signing()
        self.assertEqual(self.jar.read_bytes(), before)
        self.apple.assert_not_called()


if __name__ == "__main__":
    unittest.main()
