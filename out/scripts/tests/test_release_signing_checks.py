"""Refusals of the Android and Mac signing scripts. Signing tools are stand-ins; no key is used."""

from pathlib import Path
import os
import plistlib
import shutil
import subprocess
import sys
import tempfile
import unittest


SCRIPTS = Path(__file__).resolve().parents[1]
DEBUG_CERT = "313ba133c565062a4151a30a03c074a3f78d95b3ea11a4ce1148579db288badc"
# On a Mac this is Bash 3.2, which ignores a failed [[ ]] under `set -e`.
BASH = "/bin/bash"


def tool(path, script):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text("#!/bin/bash\n" + script)
    path.chmod(0o700)


class AndroidSigningInputsTest(unittest.TestCase):
    def sign(self, *edition, **changes):
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            for name in ("zipalign", "apksigner"):
                tool(root / "sdk/build-tools/36.0.0" / name, f'echo {name} >> "$REACHED"\nexit 1\n')
            env = {"PATH": os.environ["PATH"], "ANDROID_HOME": str(root / "sdk"), "RUNNER_TEMP": scratch,
                   "REACHED": str(root / "reached"),
                   **{f"MUX_DIRECT_{name}": "Zml4dHVyZQ==" for name in ("KEYSTORE", "KEYSTORE_PASSWORD", "KEY_ALIAS")},
                   **{f"MUX_PLAY_UPLOAD_{name}": "Zml4dHVyZQ==" for name in ("KEYSTORE", "PASSWORD", "ALIAS")},
                   "MUX_DIRECT_CERT_SHA256": "a" * 64, "MUX_PLAY_UPLOAD_CERT_SHA256": "b" * 64, **changes}
            run = subprocess.run([BASH, str(SCRIPTS / "sign-release-android.sh"), scratch, scratch, "source.zip",
                                  "c" * 64, "1.0.42", "2026121301", *edition],
                                 env=env, stdin=subprocess.DEVNULL, capture_output=True, text=True)
            return run, (root / "reached").exists()

    def test_wrong_certificate_or_edition_stops_before_any_signing_tool(self):
        for edition, changes, reason in (
            (("direct",), {"MUX_DIRECT_CERT_SHA256": DEBUG_CERT}, "direct signing certificate"),
            (("direct",), {"MUX_DIRECT_CERT_SHA256": "AB:CD"}, "direct signing certificate"),
            ((), {"MUX_PLAY_UPLOAD_CERT_SHA256": DEBUG_CERT}, "Play upload certificate"),
            (("fdroid",), {}, "Unknown Android edition fdroid"),
        ):
            with self.subTest(edition=edition, changes=changes):
                run, reached = self.sign(*edition, **changes)
                self.assertNotEqual(run.returncode, 0)
                self.assertFalse(reached)
                self.assertIn(reason, run.stderr)

    def test_valid_inputs_reach_the_signing_tools(self):
        _, reached = self.sign("direct")
        self.assertTrue(reached)


@unittest.skipUnless(sys.platform == "darwin", "uses the Mac property list tools")
class MacEntitlementReadbackTest(unittest.TestCase):
    """The script calls codesign by its absolute path, so a scratch copy points that path at a stand-in."""

    TEAM = "ABCDEF1234"
    CODESIGN = """
for item; do :; done
if [[ "$*" == *--entitlements\\ -* ]]; then
    if [[ "$item" == */mux-host ]]; then cat "$FIXTURE/host.plist"; else cat "$FIXTURE/app.plist"; fi
elif [[ "$*" == *--display* ]]; then
    printf '%s\\n' Identifier=io.most.desktop 'Authority=Developer ID Application: Fixture' \\
        "TeamIdentifier=$APPLE_TEAM_ID" 'CodeDirectory v=20500 flags=0x10000(runtime)' >&2
fi
"""

    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.root = Path(scratch.name).resolve()
        for name in ("scripts/macos-mustache-license.sh", "mac/JvmSigningEntitlements.plist",
                     "mac/HostSigningEntitlements.plist", "licenses/texts/cbroglie-mustache-v1.4.2-LICENSE.txt"):
            target = self.root / name
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(SCRIPTS.parent / name, target)
        codesign = self.root / "codesign"
        tool(codesign, self.CODESIGN)
        self.script = self.root / "scripts/sign-macos-developer-id.sh"
        source = (SCRIPTS / self.script.name).read_text()
        self.assertIn("/usr/bin/codesign", source)
        self.script.write_text(source.replace("/usr/bin/codesign", str(codesign)))
        self.app = self.root / "mux.app"
        (self.app / "Contents/runtime").mkdir(parents=True)
        (self.app / "Contents/MacOS").mkdir()
        for name in ("mux", "mux-host", "mux-auth", "libmost.dylib", "libmux-email-webkit.dylib"):
            (self.app / "Contents/MacOS" / name).write_bytes(b"fixture")
        (self.app / "Contents/Info.plist").write_bytes(plistlib.dumps({"CFBundleExecutable": "mux"}))
        subprocess.run(["sh", self.root / "scripts/macos-mustache-license.sh", "stage", self.app],
                       check=True, capture_output=True)

    def sign(self, **changes):
        for name, source in (("app", "Jvm"), ("host", "Host")):
            signed = plistlib.loads((self.root / f"mac/{source}SigningEntitlements.plist").read_bytes())
            signed.update(changes.get(name, {}))
            (self.root / f"{name}.plist").write_bytes(plistlib.dumps(signed))
        env = {"PATH": os.environ["PATH"], "TMPDIR": str(self.root), "FIXTURE": str(self.root),
               "APPLE_SIGNING_IDENTITY": "fixture", "APPLE_TEAM_ID": self.TEAM}
        return subprocess.run([BASH, str(self.script), str(self.app)], env=env, stdin=subprocess.DEVNULL,
                              capture_output=True, text=True)

    def test_expected_entitlements_pass(self):
        run = self.sign()
        self.assertEqual(run.returncode, 0, run.stderr)

    def test_a_disabled_entitlement_in_the_signed_app_or_host_is_refused(self):
        photos = "com.apple.security.personal-information.photos-library"
        for changes in ({"app": {photos: False}}, {"host": {photos: False}},
                        {"app": {"com.apple.security.device.camera": False}}):
            with self.subTest(changes=changes):
                run = self.sign(**changes)
                self.assertNotEqual(run.returncode, 0)
                self.assertIn("lacks the com.apple.security", run.stderr)


if __name__ == "__main__":
    unittest.main()
