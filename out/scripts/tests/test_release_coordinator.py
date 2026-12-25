"""Release order and recovery fixtures. No external commands, credentials, or network."""

from pathlib import Path
from types import SimpleNamespace
import hashlib
import http.client
import json
import os
import re
import runpy
import shlex
import stat
import subprocess
import sys
import tempfile
import textwrap
import unittest
import zipfile
from unittest.mock import patch
from urllib.error import URLError


SCRIPT = Path(__file__).resolve().parents[1] / "release-coordinator.py"
ANDROID_PROOF = "mux-android-verification.json"
ANDROID_CERT = "a3" * 32


def write_android_proof(directory, version, code, source=None):
    if source is None:
        source = directory / "mux-source.zip"
    record = {
        "version": version,
        "androidVersionCode": code,
        "androidPackage": "io.most.app",
        "androidVariant": "release",
        "androidSigningCertSha256": ANDROID_CERT,
        "apkSha256": hashlib.sha256((directory / "mux-android-arm64.apk").read_bytes()).hexdigest(),
        "sourceSha256": hashlib.sha256(source.read_bytes()).hexdigest(),
    }
    (directory / ANDROID_PROOF).write_text(json.dumps(record))
    return record


class PublishTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.module = runpy.run_path(str(SCRIPT))
        self.args = SimpleNamespace(version="1.0.0", version_code=4, directory=Path(scratch.name))
        for name in (*self.module["PUBLIC_ASSETS"], "mux-play.aab"):
            (self.args.directory / name).write_text(name)
        self.source = "a" * 40
        self.repository_id = 1468176263
        self.source_parents = []
        self.source_verified = True
        self.expect_play = True
        self.tree_truncated = False
        self.tree_mode = "100755"
        self.release_ref = None
        self.source_blob = b"fixture source"
        entry = zipfile.ZipInfo("out/scripts/fixture.sh")
        entry.create_system = 3
        entry.external_attr = (stat.S_IFREG | 0o755) << 16
        with zipfile.ZipFile(self.args.directory / "mux-source.zip", "w") as archive:
            archive.writestr(entry, self.source_blob)
        (self.args.directory / "release-notes.md").write_text("Make release publication recoverable.")
        self.android_record = write_android_proof(self.args.directory, self.args.version, self.args.version_code)
        self.module["assemble"](self.args)
        self.expected = self.module["verify_assets"](self.args)
        self.play_digest = self.module["sha256"](self.args.directory / "mux-play.aab")
        self.release = None
        self.events = []
        self.github_patches = []
        self.allow_draft_edit = True
        self.play_published = False
        self.commit_response_lost = False
        self.commit_accepted = True
        self.interrupt_upload = False
        self.play_reads = 0
        namespace = self.module["publish"].__globals__
        tokens = patch.dict(namespace, {
            "output": self.cli_read,
            "subprocess": SimpleNamespace(run=self.cli_write, SubprocessError=subprocess.SubprocessError),
            "Play": lambda track: self,
            "time": SimpleNamespace(sleep=lambda seconds: None),
        })
        tokens.start()
        self.addCleanup(tokens.stop)
        token = patch.dict("os.environ", {"MUX_PLAY_INTERNAL_TRACK": "internal"})
        token.start()
        self.addCleanup(token.stop)
        self.track = "internal"

    def draft(self, names=(), *, public=False):
        return {
            "tag_name": "v1.0.0", "id": 125, "name": "Mux 1.0.0", "draft": not public, "prerelease": False,
            "body": "Make release publication recoverable.", "target_commitish": self.source,
            "assets": [{"name": name, "digest": self.expected[name], "state": "uploaded"} for name in names],
        }

    def cli_read(self, *cmd):
        if cmd[:2] == ("git", "ls-remote"):
            self.assertEqual(cmd[-2], "https://github.com/muxmuxmux/mux.git")
            if self.release_ref is not None:
                return f"{self.release_ref}\t{cmd[-1]}"
            return f"{self.source}\t{cmd[-1]}" if self.release and not self.release["draft"] else ""
        if cmd == ("gh", "api", "repos/muxmuxmux/mux"):
            return json.dumps({"full_name": "muxmuxmux/mux", "id": self.repository_id, "private": False})
        self.assertTrue(any(arg.startswith("repos/muxmuxmux/mux/") for arg in cmd))
        if "git/ref/tags/source-v1.0.0" in str(cmd):
            return json.dumps({"object": {"sha": self.source, "type": "commit"}})
        if "git/commits/" in str(cmd):
            return json.dumps({"sha": self.source, "tree": {"sha": "b" * 40}, "parents": self.source_parents,
                               "verification": {"verified": self.source_verified}})
        if "git/trees/" in str(cmd):
            digest = hashlib.sha1(f"blob {len(self.source_blob)}\0".encode() + self.source_blob).hexdigest()
            return json.dumps({"truncated": self.tree_truncated, "tree": [
                {"mode": self.tree_mode, "type": "blob", "path": "out/scripts/fixture.sh", "sha": digest},
            ]})
        if "--paginate" in cmd:
            return json.dumps([[self.release] if self.release else []])
        if "PATCH" not in cmd:
            return json.dumps(self.release)
        self.github_patches.append(cmd[5:])
        if "draft=false" in cmd:
            self.assertEqual(self.play_published, self.expect_play)
            self.release["draft"] = False
            self.events.append("github-published")
        else:
            if not self.allow_draft_edit:
                raise subprocess.CalledProcessError(1, "github fixture")
            self.events.append("github-write-proved")
        return json.dumps(self.release)

    def cli_write(self, cmd, **kwargs):
        del kwargs
        self.assertEqual(cmd[cmd.index("--repo") + 1], "muxmuxmux/mux")
        if "create" in cmd:
            self.assertIn("--draft", cmd)
            self.assertEqual(cmd[cmd.index("--target") + 1], self.source)
            self.release = self.draft()
            self.events.append("github-draft-created")
        elif "upload" in cmd:
            self.assertNotIn("--clobber", cmd)
            for path in cmd[cmd.index(self.module["PUBLIC_REPO"]) + 1:]:
                name = Path(path).name
                self.assertTrue(Path(path).is_file())
                self.assertNotIn(name, [x["name"] for x in self.release["assets"]])
                self.release["assets"].append({"name": name, "digest": self.expected[name], "state": "uploaded"})
                self.events.append(("github-asset", name))
                if self.interrupt_upload:
                    raise subprocess.CalledProcessError(1, "upload fixture")
        else:
            raise AssertionError(cmd)

    def edit(self):
        return "/edits/fixture"

    def validate(self, edit, code, digest):
        self.assertEqual((code, digest), (4, self.play_digest))
        self.play_reads += 1
        if self.play_published:
            return {
                "name": "Mux 1.0.0", "versionCodes": ["4"], "status": "completed",
                "releaseNotes": [{"language": "en-US", "text": "Make release publication recoverable."}],
            }
        return None

    def call(self, method, path, data=None, bundle=None):
        del data, bundle
        if method == "POST" and path.endswith("/bundles"):
            self.assertIn("github-write-proved", self.events)
            self.assertTrue(self.release["draft"])
            self.assertEqual({a["name"] for a in self.release["assets"]}, set(self.expected))
            self.events.append("play-upload")
            return {"versionCode": 4, "sha256": self.play_digest}
        if path.endswith(":commit"):
            self.play_published = self.commit_accepted
            self.events.append("play-commit")
            if self.commit_response_lost:
                raise OSError("fixture response lost")
        return {}

    def run_publish(self):
        self.module["publish"](self.args)

    def test_one_run_orders_all_writes(self):
        self.run_publish()
        names = [e for e in self.events if isinstance(e, str)]
        self.assertEqual(names, ["github-draft-created", "github-write-proved", "play-upload", "play-commit", "github-published"])
        self.run_publish()
        self.assertEqual(self.events.count("play-upload"), 1)
        self.assertEqual(self.events.count("github-published"), 1)

    def test_complete_draft_still_needs_current_write_permission(self):
        self.release = self.draft(self.expected)
        self.allow_draft_edit = False
        with self.assertRaises(subprocess.CalledProcessError):
            self.run_publish()
        self.assertNotIn("play-upload", self.events)

    def test_github_edits_carry_the_verified_tag_and_frozen_source(self):
        self.release = self.draft(self.expected)
        self.run_publish()
        binding = ("-f", "tag_name=v1.0.0", "-f", f"target_commitish={self.source}")
        self.assertEqual(self.github_patches, [
            ("-F", "draft=true", "-f", "name=Mux 1.0.0", *binding),
            ("-F", "draft=false", "-f", "make_latest=true", *binding),
        ])

    def test_partial_upload_resumes_without_overwriting(self):
        self.interrupt_upload = True
        with self.assertRaises(subprocess.CalledProcessError):
            self.run_publish()
        self.assertEqual(len(self.release["assets"]), 1)
        self.assertNotIn("play-upload", self.events)
        self.interrupt_upload = False
        self.run_publish()
        self.assertEqual(len([e for e in self.events if isinstance(e, tuple)]), len(self.expected))

    def test_wrong_draft_asset_stops_before_upload(self):
        self.release = self.draft(self.expected)
        self.release["assets"][0]["digest"] = "wrong"
        with self.assertRaisesRegex(ValueError, "asset differs"):
            self.run_publish()
        self.assertNotIn("play-upload", self.events)

    def test_lost_commit_response_is_verified_without_repeating_upload(self):
        self.commit_response_lost = True
        self.run_publish()
        self.assertEqual(self.events.count("play-upload"), 1)
        self.assertEqual(self.events.count("play-commit"), 1)
        self.assertIn("github-published", self.events)

    def test_unconfirmed_commit_stops_after_bounded_reads(self):
        self.commit_response_lost = True
        self.commit_accepted = False
        with self.assertRaisesRegex(ValueError, "Play commit is unconfirmed"):
            self.run_publish()
        self.assertEqual(self.events.count("play-upload"), 1)
        self.assertEqual(self.events.count("play-commit"), 1)
        self.assertEqual(self.play_reads, 5)
        self.assertNotIn("github-published", self.events)

    def test_existing_public_github_requires_exact_play_readback(self):
        self.release = self.draft(self.expected, public=True)
        with self.assertRaisesRegex(ValueError, "exact Play release is missing"):
            self.run_publish()
        self.assertNotIn("play-upload", self.events)

    def test_wrong_repo_id_stops_before_any_writes(self):
        self.repository_id = 1474714593
        with self.assertRaisesRegex(ValueError, "transfer destination"):
            self.run_publish()
        self.assertEqual(self.events, [])

    def test_source_tag_must_be_a_complete_standalone_match(self):
        for attr, value, message in (
            ("source_parents", ["b" * 40], "no parents"),
            ("source_verified", False, "not GitHub-verified"),
            ("tree_truncated", True, "listing is incomplete"),
            ("tree_mode", "100644", "executable modes differ"),
            ("source_blob", b"altered data", "contents or executable modes differ"),
        ):
            with self.subTest(attr=attr), patch.object(self, attr, value):
                with self.assertRaisesRegex(ValueError, message):
                    self.run_publish()
        self.assertEqual(self.events, [])

    def test_wrong_release_tag_stops_before_any_writes(self):
        self.release_ref = "b" * 40
        with self.assertRaisesRegex(ValueError, "release tag does not point"):
            self.run_publish()
        self.assertEqual(self.events, [])

    def test_github_only_publishes_and_reads_back_without_play(self):
        self.expect_play = False
        self.args.platforms = "android"
        (self.args.directory / "mux-play.aab").unlink()
        (self.args.directory / "mux-macos-arm64.zip").unlink()
        self.module["assemble"](self.args)
        self.expected = self.module["verify_assets"](self.args)
        namespace = self.module["publish_github_only"].__globals__
        with patch.dict(namespace, {"Play": lambda track: self.fail("GitHub release accessed Play")}):
            self.module["publish_github_only"](self.args)
            self.module["publish_github_only"](self.args)
        self.assertFalse(self.release["draft"])
        self.assertEqual(self.events.count("github-published"), 1)
        self.assertEqual(self.play_reads, 0)
        self.assertNotIn("mux-macos-arm64.zip", {asset["name"] for asset in self.release["assets"]})

    def test_wrong_draft_target_stops_before_upload(self):
        self.release = self.draft()
        self.release["target_commitish"] = "main"
        with self.assertRaisesRegex(ValueError, "draft must target"):
            self.run_publish()
        self.assertEqual(self.events, [])

    def test_record_must_bind_package_release_variant_code_apk_and_source(self):
        proof = self.args.directory / ANDROID_PROOF
        for field, value in (
            ("androidPackage", "app.getmux"), ("androidVariant", "debug"), ("androidVersionCode", "4"),
            ("version", "1.0.1"), ("apkSha256", "a" * 64), ("sourceSha256", "b" * 64),
            ("androidSigningCertSha256", "malformed"),
        ):
            with self.subTest(field=field):
                proof.write_text(json.dumps({**self.android_record, field: value}))
                with self.assertRaisesRegex(ValueError, "Android APK verification record"):
                    self.run_publish()
        proof.write_text('{"androidPackage":"other",' + json.dumps(self.android_record)[1:])
        with self.assertRaisesRegex(ValueError, "duplicate fields"):
            self.run_publish()
        proof.unlink()
        with self.assertRaisesRegex(ValueError, "verification record is missing"):
            self.run_publish()
        self.assertEqual(self.events, [])

    def test_manifest_identity_must_match_the_verified_apk_record(self):
        manifest = self.args.directory / "release-manifest.json"
        expected = json.loads(manifest.read_text())
        self.assertEqual(expected["androidSigningCertSha256"], ANDROID_CERT)
        for field in ("androidPackage", "androidVariant", "androidSigningCertSha256"):
            with self.subTest(field=field):
                manifest.write_text(json.dumps({k: v for k, v in expected.items() if k != field}))
                with self.assertRaisesRegex(ValueError, "do not match the coordinated manifest"):
                    self.run_publish()
        manifest.write_text(json.dumps({**expected, "androidSigningCertSha256": "b" * 64}))
        with self.assertRaisesRegex(ValueError, "do not match the coordinated manifest"):
            self.run_publish()
        manifest.write_text(json.dumps({**expected, "androidVersionCode": 4.0}))
        with self.assertRaisesRegex(ValueError, "do not match the coordinated manifest"):
            self.run_publish()
        self.assertNotIn(ANDROID_PROOF, self.expected)
        self.assertEqual(self.events, [])


class PlayTransportTest(unittest.TestCase):
    """The real Play client on a fake HTTP transport."""

    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.module = runpy.run_path(str(SCRIPT))
        self.bundle = Path(scratch.name) / "mux-play.aab"
        self.bundle.write_bytes(b"fixture bundle")
        self.digest = hashlib.sha256(self.bundle.read_bytes()).hexdigest()
        self.wanted = {"name": "Mux 1.0.0", "versionCodes": ["4"], "status": "completed",
                       "releaseNotes": [{"language": "en-US", "text": "Fixture notes."}]}
        self.service = object.__new__(self.module["Play"])
        self.service.track, self.service.token = "internal", "fixture token"
        self.published = False
        self.requests = []
        self.outage = 0
        self.delays = []
        transport = patch.dict(self.module["Play"].call.__globals__, {
            "urlopen": self.urlopen, "time": SimpleNamespace(sleep=self.delays.append)})
        transport.start()
        self.addCleanup(transport.stop)

    def urlopen(self, request, timeout):
        del timeout
        test = self
        method, path = request.get_method(), request.full_url.split("/applications/app.getmux", 1)[1]
        self.requests.append((method, path))
        if self.published and self.outage:
            self.outage -= 1
            raise URLError("fixture network is unreachable")
        track = {"track": "internal", "releases": [self.wanted] if self.published else []}
        body = {}
        if (method, path) == ("POST", "/edits"):
            body = {"id": "fixture"}
        elif path == "/edits/fixture/tracks/internal":
            body = track
        elif path == "/edits/fixture/tracks":
            body = {"tracks": [track]}
        elif method == "GET" and path == "/edits/fixture/bundles":
            body = {"bundles": [{"versionCode": 4, "sha256": self.digest}] if self.published else []}
        elif path == "/edits/fixture/bundles?uploadType=media":
            body = {"versionCode": 4, "sha256": self.digest}
        elif path == "/edits/fixture:commit":
            self.published = True

        class Reply:
            def __enter__(self):
                return self

            def __exit__(self, *error):
                return False

            def read(self):
                if path == "/edits/fixture:commit":
                    raise http.client.IncompleteRead(b"")
                test.assertTrue(method != "GET" or body)
                return json.dumps(body).encode()

        return Reply()

    def test_commit_reply_cut_short_is_reconciled_on_the_track_without_a_second_upload(self):
        self.module["publish_play"](self.service, 4, self.bundle, self.digest, self.wanted)
        self.assertEqual(self.requests.count(("POST", "/edits/fixture/bundles?uploadType=media")), 1)
        self.assertEqual(self.requests.count(("POST", "/edits/fixture:commit")), 1)
        self.assertEqual(self.requests[-1], ("DELETE", "/edits/fixture"))

    def test_outage_after_the_commit_is_reconciled_by_a_later_read(self):
        self.outage = 2
        self.module["publish_play"](self.service, 4, self.bundle, self.digest, self.wanted)
        self.assertEqual(self.delays, [1, 2])
        self.assertEqual(self.requests.count(("POST", "/edits/fixture/bundles?uploadType=media")), 1)
        self.assertEqual(self.requests.count(("POST", "/edits/fixture:commit")), 1)

    def test_lasting_outage_reports_the_commit_as_unconfirmed(self):
        self.outage = 100
        with self.assertRaisesRegex(ValueError, "Play commit is unconfirmed"):
            self.module["publish_play"](self.service, 4, self.bundle, self.digest, self.wanted)
        self.assertEqual(self.requests.count(("POST", "/edits/fixture/bundles?uploadType=media")), 1)
        self.assertEqual(self.requests.count(("POST", "/edits/fixture:commit")), 1)

    def test_broken_reply_is_reported_as_a_play_failure(self):
        with self.assertRaisesRegex(ValueError, "Play API POST"):
            self.service.call("POST", "/edits/fixture:commit", data={})


class DailyPlanTest(unittest.TestCase):
    def setUp(self):
        self.scratch = tempfile.TemporaryDirectory()
        self.addCleanup(self.scratch.cleanup)
        self.dir = Path(self.scratch.name)
        self.module = runpy.run_path(str(SCRIPT))
        self.ns = self.module["plan_ci"].__globals__
        self.revision, self.digest, self.source = "a" * 40, "b" * 64, "c" * 40
        self.approval = {"revision": self.revision, "source_sha256": self.digest, "release_notes": "Fixture public notes"}
        env = patch.dict("os.environ", {
            "GITHUB_EVENT_NAME": "schedule", "GITHUB_SHA": self.revision,
            "GITHUB_OUTPUT": str(self.dir / "outputs"), "GITHUB_STEP_SUMMARY": str(self.dir / "summary"),
            "PUBLICATION_ENABLED": "true", "DAILY_ENABLED": "true", "DAILY_APPROVAL": json.dumps(self.approval),
            # Even if copied from a combined dispatch, these values cannot select Play on schedule.
            "PUBLISH_PLAY": "true", "SELECTED_VERSION": "5.0.0", "SELECTED_VERSION_CODE": "8",
        }, clear=True)
        env.start()
        self.addCleanup(env.stop)
        self.steps = []
        self.releases = []
        stubs = patch.dict(self.ns, {
            "tracked_release_version": lambda: ("1.0.42", 2026121301),
            "signed_public_main": lambda sha: self.steps.append(("main", sha)),
            "prepare": self.prepare,
            "github_releases": lambda: self.releases,
            "github_check": self.check_versions,
            "verified_source_commit": lambda args: self.steps.append(("source", args.reviewed_source_sha256)) or self.source,
            "require_release_environments": lambda platforms: self.steps.append(("environments", platforms)),
            "check_release_tag": lambda *args, **kwargs: self.steps.append("tag"),
        })
        stubs.start()
        self.addCleanup(stubs.stop)

    def prepare(self, candidate):
        self.assertEqual(candidate.revision, self.revision)
        self.assertEqual((candidate.version, candidate.version_code), ("1.0.42", 2026121301))
        self.assertEqual(candidate.reviewed_source_sha256, self.digest)
        self.assertEqual(candidate.release_notes, self.approval["release_notes"])
        self.steps.append("archive")
        return self.digest

    def check_versions(self, candidate, tag, releases):
        self.assertEqual((candidate.version_code, tag, releases), (2026121301, "v1.0.42", self.releases))
        self.steps.append("versions")
        return None

    def run_plan(self):
        self.module["plan_ci"](SimpleNamespace(directory=self.dir / "inputs"))
        return (self.dir / "outputs").read_text()

    def test_daily_uses_signed_version_and_never_selects_play(self):
        result = self.run_plan()
        self.assertIn("build=true", result)
        self.assertIn("daily=true", result)
        self.assertIn("play=false", result)
        self.assertIn("sign=true", result)
        self.assertEqual(self.steps, [
            ("main", self.revision), "archive", "versions", ("source", self.digest), "tag", ("environments", "android-macos"),
        ])
        self.assertIn("platforms=android-macos", result)

    def test_android_only_requires_explicit_review_scope_and_does_not_select_play(self):
        android = dict(self.approval, platforms="android")
        with patch.dict("os.environ", {"DAILY_APPROVAL": json.dumps(android)}):
            result = self.run_plan()
        self.assertIn("platforms=android", result)
        self.assertIn("play=false", result)
        self.assertIn("sign=true", result)
        self.assertEqual(self.steps[-1], ("environments", "android"))
        for invalid in ("macos", "both", ["android"]):
            with patch.dict("os.environ", {"DAILY_APPROVAL": json.dumps(dict(self.approval, platforms=invalid))}):
                with self.assertRaises(ValueError):
                    self.run_plan()

    def test_daily_rechecks_approved_platforms_at_publication(self):
        source = self.dir / "mux-source.zip"
        source.write_bytes(b"source fixture")
        (self.dir / "release-notes.md").write_text(self.approval["release_notes"])
        digest = hashlib.sha256(source.read_bytes()).hexdigest()
        approval = dict(self.approval, source_sha256=digest, platforms="android")
        args = SimpleNamespace(command="publish-github", directory=self.dir, version="1.0.42", version_code=2026121301,
                               reviewed_source_sha256=digest, platforms="android")
        with patch.dict("os.environ", {"DAILY_APPROVAL": json.dumps(approval)}), \
                patch.dict(self.ns, {"output": lambda *command: self.revision}):
            self.module["check_ci_publication"](args)
            self.assertEqual(self.steps[-1], ("environments", "android"))
            args.platforms = "android-macos"
            with self.assertRaisesRegex(ValueError, "approval changed"):
                self.module["check_ci_publication"](args)

    def test_missing_or_stale_approval_and_disabled_lane_do_not_build(self):
        for key, value in (
            ("DAILY_APPROVAL", ""),
            ("DAILY_APPROVAL", json.dumps(dict(self.approval, revision="d" * 40))),
            ("DAILY_ENABLED", "false"),
            ("PUBLICATION_ENABLED", ""),
        ):
            with self.subTest(key=key, value=value), patch.dict("os.environ", {key: value}):
                self.assertNotIn("build=true", self.run_plan())
        self.assertEqual(self.steps, [])

    def test_already_public_source_never_builds_again(self):
        self.releases = [{"draft": False, "prerelease": False, "assets": [
            {"name": "mux-source.zip", "digest": "sha256:" + self.digest, "state": "uploaded"},
            {"name": "release-manifest.json", "state": "uploaded"},
        ]}]
        self.assertIn("build=false", self.run_plan())
        self.assertEqual(self.steps, [("main", self.revision), "archive"])

    def test_unavailable_review_gate_never_requests_signing(self):
        def no_environment(platforms):
            self.assertEqual(platforms, "android-macos")
            raise ValueError("Configure required reviewers for fixture")

        with patch.dict(self.ns, {"require_release_environments": no_environment}):
            with self.assertRaisesRegex(ValueError, "Configure required reviewers"):
                self.run_plan()
        self.assertFalse((self.dir / "outputs").exists())

    def test_scheduled_command_rejects_even_explicit_play_flag(self):
        with self.assertRaisesRegex(ValueError, "explicit manual dispatch"):
            self.module["check_ci_publication"](SimpleNamespace(command="publish"))


class ReleaseProtectionTest(unittest.TestCase):
    def test_daily_requires_reviewers_and_main_only_environment(self):
        script = runpy.run_path(str(SCRIPT))
        published = script["require_release_environments"]
        branch = "main"
        reviewers = [{"type": "required_reviewers", "reviewers": [{"type": "User"}]}]

        def cli(*command):
            resource = command[-1].split("/")
            if resource[-1] == "deployment-branch-policies":
                return json.dumps({"total_count": 1, "branch_policies": [{"name": branch, "type": "branch"}]})
            return json.dumps({"name": resource[-1], "protection_rules": reviewers,
                               "deployment_branch_policy": {"custom_branch_policies": True}})

        with patch.dict(published.__globals__, {"output": cli}):
            published()
            branch = "*"
            with self.assertRaisesRegex(ValueError, "Restrict macos-release"):
                published()
            reviewers.clear()
            with self.assertRaisesRegex(ValueError, "Configure required reviewers"):
                published()

    def test_android_only_environments_never_query_the_macos_gate(self):
        protected = runpy.run_path(str(SCRIPT))["require_release_environments"]
        names = []

        def cli(*command):
            resource = command[-1].split("/")
            if resource[-1] == "deployment-branch-policies":
                return json.dumps({"total_count": 1, "branch_policies": [{"name": "main", "type": "branch"}]})
            names.append(resource[-1])
            return json.dumps({"name": resource[-1],
                               "protection_rules": [{"type": "required_reviewers", "reviewers": [{"type": "User"}]}],
                               "deployment_branch_policy": {"custom_branch_policies": True}})

        with patch.dict(protected.__globals__, {"output": cli}):
            protected("android")
        self.assertEqual(names, ["android-release-signing", "release-publish"])

    def test_stable_github_version_and_android_code_must_both_advance(self):
        script = runpy.run_path(str(SCRIPT))
        check = script["github_check"]
        previous = [{
            "tag_name": "v1.0.41", "draft": False, "prerelease": False,
        }]

        def fetch(command, **kwargs):
            self.assertEqual(command[:4], ["gh", "release", "download", "v1.0.41"])
            self.assertEqual(kwargs, {"check": True})
            command[-1].write_text(json.dumps({"androidVersionCode": 2026120803}))

        with patch.dict(check.__globals__, {"subprocess": SimpleNamespace(run=fetch)}):
            with self.assertRaisesRegex(ValueError, "version would go backwards"):
                check(SimpleNamespace(version="1.0.40", version_code=2026121301), "v1.0.40", previous)
            with self.assertRaisesRegex(ValueError, "Android version code must advance"):
                check(SimpleNamespace(version="1.0.42", version_code=2026120803), "v1.0.42", previous)
            self.assertIsNone(check(SimpleNamespace(version="1.0.42", version_code=2026121301), "v1.0.42", previous))

    def test_direct_signing_never_calls_play_signer_or_consumes_play_credentials(self):
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            sdk, stage, artifacts, tools = (
                root / "sdk/build-tools/36.0.0", root / "stage", root / "artifacts", root / "bin")
            for path in (sdk, stage, artifacts, tools):
                path.mkdir(parents=True)
            (stage / "mux-unsigned.apk").write_bytes(b"fixture")
            (artifacts / "mux-direct-unsigned.apk").write_bytes(b"fixture")
            source = root / "source.zip"
            source.write_bytes(b"fixture source")
            fixtures = {
                sdk / "zipalign": 'cp "$5" "$6"',
                sdk / "apksigner": """while [[ "$1" != --out ]]; do shift; done
cp "$3" "$2" """,
                tools / "python3": 'printf "%s\n" "$1" >> "$TEST_PROOF"',
                tools / "jarsigner": "exit 91",
                tools / "keytool": "exit 92",
            }
            for path, command in fixtures.items():
                path.write_text("#!/bin/bash\n" + command + "\n")
                path.chmod(0o700)
            env = {
                "PATH": str(tools) + os.pathsep + os.environ["PATH"],
                "ANDROID_HOME": str(root / "sdk"),
                "RUNNER_TEMP": str(root),
                "TEST_PROOF": str(root / "proof"),
                "MUX_DIRECT_KEYSTORE": "ZmljdHVyZQ==",
                "MUX_DIRECT_KEYSTORE_PASSWORD": "fixture",
                "MUX_DIRECT_KEY_ALIAS": "fixture",
                "MUX_DIRECT_CERT_SHA256": "a" * 64,
            }
            signer = SCRIPT.with_name("sign-release-android.sh")
            subprocess.run(["bash", str(signer), str(stage), str(artifacts), str(source),
                            "b" * 64, "1.0.42", "2026121301", "direct"],
                           env=env, stdin=subprocess.DEVNULL, check=True)
            self.assertEqual((artifacts / "mux-android-arm64.apk").read_bytes(), b"fixture")
            self.assertFalse((artifacts / "mux-direct-unsigned.apk").exists())
            self.assertFalse((artifacts / "mux-play.aab").exists())
            self.assertEqual([Path(row).name for row in (root / "proof").read_text().splitlines()],
                             ["mux-apk.py", "check-release-android.py"])
            self.assertEqual(list(root.glob("mux-signing.*")), [])


class AndroidVerificationRecordTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        directory = Path(scratch.name)
        self.args = SimpleNamespace(
            stage=directory, build_tools=directory, apk=directory / "mux-android-arm64.apk",
            source=directory / "mux-source.zip", source_sha256="b" * 64, version_code="4",
            version_name="1.0.0", cert_sha256=ANDROID_CERT, verification_record=directory / ANDROID_PROOF,
        )
        unsigned = directory / "mux-unsigned.apk"
        with zipfile.ZipFile(unsigned, "w") as archive:
            archive.writestr("AndroidManifest.xml", b"fixture manifest")
        self.args.apk.write_bytes(unsigned.read_bytes())
        with zipfile.ZipFile(self.args.apk, "a") as archive:
            archive.writestr("META-INF/fixture.RSA", b"fixture signature")
        self.record = {"package": "io.most.app", "versionCode": "4", "versionName": "1.0.0",
                       "sourceSha256": self.args.source_sha256,
                       "unsignedSha256": hashlib.sha256(unsigned.read_bytes()).hexdigest()}
        (directory / "build.json").write_text(json.dumps(self.record))
        self.badging = "package: name='io.most.app' versionCode='4' versionName='1.0.0'\napplication-label:'mux'"
        self.certificates = f"Signer #1 certificate SHA-256 digest: {ANDROID_CERT.upper()}\n"
        self.verify = runpy.run_path(str(SCRIPT.with_name("mux-apk.py")))["verify"]

    def sdk(self, tool, *args, capture=False):
        self.assertTrue(capture)
        if tool.name == "aapt":
            self.assertEqual(args, ("dump", "badging", self.args.apk))
            return self.badging
        self.assertEqual(tool.name, "apksigner")
        self.assertEqual(args, ("verify", "--print-certs", self.args.apk))
        return self.certificates

    def test_receipt_records_actual_apk_metadata_and_signer(self):
        with patch.dict(self.verify.__globals__, {"run": self.sdk}):
            self.verify(self.args, self.record)
        self.assertEqual(json.loads(self.args.verification_record.read_text()), {
            "androidPackage": "io.most.app", "androidVariant": "release", "androidSigningCertSha256": ANDROID_CERT,
            "version": "1.0.0", "androidVersionCode": 4, "sourceSha256": self.args.source_sha256,
            "apkSha256": hashlib.sha256(self.args.apk.read_bytes()).hexdigest(),
        })

    def test_unverified_or_ambiguous_apk_never_produces_a_receipt(self):
        for attr, value, message in (
            ("certificates", "", "APK signer differs"),
            ("certificates", f"Signer #1 certificate SHA-256 digest: {'1' * 64}\n", "APK signer differs"),
            ("certificates", self.certificates + "Signer #2 certificate SHA-256 digest: invalid\n", "APK signer differs"),
            ("badging", self.badging.replace("name='io.most.app'", "name='other' name='io.most.app'"), "duplicate fields"),
            ("badging", self.badging + "\napplication-debuggable", "debuggable APK rejected"),
        ):
            with self.subTest(attr=attr, message=message), patch.object(self, attr, value), \
                    patch.dict(self.verify.__globals__, {"run": self.sdk}):
                with self.assertRaisesRegex(ValueError, message):
                    self.verify(self.args, self.record)
                self.assertFalse(self.args.verification_record.exists())


class ScheduledWorkflowHandoffTest(unittest.TestCase):
    def test_scheduled_publisher_binds_the_planned_artifact_names_without_dispatch_inputs(self):
        self.check_scheduled_artifacts("android-macos")

    def test_android_only_publisher_assembles_without_a_mac_or_play_artifact(self):
        self.check_scheduled_artifacts("android")

    def check_scheduled_artifacts(self, platforms):
        root = SCRIPT.parents[2]
        workflow = (root / ".github/workflows/release.yml").read_text()
        _, publish = workflow.split("\n  publish:\n", 1)
        after_plan = workflow.split("\n  macos:\n", 1)[1]
        self.assertNotIn("inputs.", after_plan)
        self.assertIn("needs.plan.outputs.sign == 'true'", publish)
        self.assertIn("needs.plan.result == 'success'", publish)
        self.assertIn("needs.android.result == 'success'", publish)
        self.assertIn("needs.plan.outputs.platforms == 'android' && needs.macos.result == 'skipped'", publish)
        self.assertIn("needs.plan.outputs.platforms == 'android-macos' && needs.macos.result == 'success'", publish)
        self.assertIn("!cancelled()", publish)
        self.assertIn("if: needs.plan.outputs.build == 'true' && needs.plan.outputs.platforms == 'android-macos'", after_plan)
        self.assertIn("environment: release-publish", publish)
        _, github_step = publish.split("      - name: Publish and verify the GitHub release\n", 1)
        github_step, play_step = github_step.split("      - name: Verify the GitHub draft, publish to Play and publish GitHub\n", 1)
        self.assertIn("if: needs.plan.outputs.play != 'true'", github_step)
        self.assertIn("release-coordinator.py publish-github", github_step)
        self.assertNotIn("MUX_PLAY_", github_step)
        self.assertIn("if: github.event_name == 'workflow_dispatch' && needs.plan.outputs.play == 'true'", play_step)

        revision, version, code = "a" * 40, "1.0.42", "2026121301"
        source = b"reviewed corresponding source fixture"
        raw = {"revision": revision, "version": version, "code": code, "platforms": platforms,
               "digest": hashlib.sha256(source).hexdigest()}
        bindings = dict(re.findall(
            r"^      ([A-Z_]+): \$\{\{ needs\.plan\.outputs\.([a-z]+) \}\}$", publish, re.MULTILINE))
        self.assertEqual(bindings, {
            "REVISION": "revision", "VERSION": "version", "VERSION_CODE": "code", "SOURCE_DIGEST": "digest",
            "PLATFORMS": "platforms",
        })
        bind = publish.split("      - name: Bind the fully verified staged artifacts\n", 1)[1]
        bind = textwrap.dedent(bind.split("        run: |\n", 1)[1].split("      - name: ", 1)[0])
        with tempfile.TemporaryDirectory() as temp:
            runner = Path(temp)
            bin_dir = runner / "bin"
            bin_dir.mkdir()
            git = bin_dir / "git"
            git.write_text("#!/bin/bash\n[[ \"$*\" == 'rev-parse HEAD' ]] || exit 99\nprintf '%s\\n' \"$GITHUB_SHA\"\n")
            git.chmod(0o700)
            # Run the real assembly with the same Python as the test suite.
            python = bin_dir / "python3"
            python.write_text(f'#!/bin/sh\nexec {shlex.quote(sys.executable)} "$@"\n')
            python.chmod(0o700)
            mac_slug = f"mux-{version}-macos-arm64"
            mac = runner / "staged" / mac_slug
            android = runner / "staged/mux-android-stage"
            inputs = runner / "staged/mux-release-inputs"
            for path in (android, inputs):
                path.mkdir(parents=True)
            if platforms == "android-macos":
                mac.mkdir(parents=True)
                package = mac / f"{mac_slug}.zip"
                package.write_bytes(b"Mac fixture")
                package.with_suffix(".zip.source-revision").write_text(revision)
                package.with_suffix(".zip.sha256").write_text(f"{hashlib.sha256(package.read_bytes()).hexdigest()}  {package.name}\n")
            (android / "mux-android-arm64.apk").write_bytes(b"Android fixture")
            (inputs / "mux-source.zip").write_bytes(source)
            write_android_proof(android, version, int(code), inputs / "mux-source.zip")
            (inputs / "release-notes.md").write_text("Reviewed fixture release.")
            env = {
                "PATH": str(bin_dir) + os.pathsep + os.environ["PATH"],
                "RUNNER_TEMP": temp, "GITHUB_EVENT_NAME": "schedule", "GITHUB_SHA": revision,
                **{name: raw[key] for name, key in bindings.items()},
            }
            # Bash reads ~/.bashrc when its input is a socket, which can put another Python first on PATH.
            bound = subprocess.run(["bash", "-c", bind], cwd=root, env=env, stdin=subprocess.DEVNULL,
                                   capture_output=True, text=True)
            self.assertEqual(bound.returncode, 0, f"{bound.stdout}\n{bound.stderr}")
            public = runner / "publish"
            self.assertFalse((public / "mux-play.aab").exists())
            files = {"mux-android-arm64.apk", "mux-source.zip", "release-notes.md", "release-manifest.json",
                     "SHA256SUMS", ANDROID_PROOF}
            if platforms == "android-macos":
                files.add("mux-macos-arm64.zip")
            self.assertEqual({p.name for p in public.iterdir()}, files)
            manifest = json.loads((public / "release-manifest.json").read_text())
            self.assertEqual((manifest["version"], manifest["androidVersionCode"]), (version, int(code)))
            self.assertEqual((manifest["androidPackage"], manifest["androidVariant"], manifest["androidSigningCertSha256"]),
                             ("io.most.app", "release", ANDROID_CERT))
            self.assertEqual(manifest["assets"]["mux-source.zip"], raw["digest"])
            self.assertNotIn(ANDROID_PROOF, manifest["assets"])
            self.assertEqual("mux-macos-arm64.zip" in manifest["assets"], platforms == "android-macos")

            public.rename(runner / "verified-public")
            (inputs / "mux-source.zip").write_bytes(b"modified source fixture")
            wrong = subprocess.run(["bash", "-c", bind], cwd=root, env=env, stdin=subprocess.DEVNULL,
                                   capture_output=True, text=True)
            self.assertNotEqual(wrong.returncode, 0)
            self.assertIn("FAILED", wrong.stdout)
            self.assertFalse((public / "release-manifest.json").exists())


if __name__ == "__main__":
    unittest.main()
