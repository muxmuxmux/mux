"""Release order and recovery fixtures. No external commands, credentials, or network."""

from pathlib import Path
from types import SimpleNamespace
import hashlib
import json
import runpy
import stat
import subprocess
import tempfile
import unittest
import zipfile
from unittest.mock import patch


SCRIPT = Path(__file__).resolve().parents[1] / "release-coordinator.py"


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
        self.module["assemble"](self.args)
        self.expected = self.module["verify_assets"](self.args)
        self.play_digest = self.module["sha256"](self.args.directory / "mux-play.aab")
        self.release = None
        self.events = []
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
            return json.dumps({"sha": self.source, "tree": {"sha": "b" * 40}, "parents": self.source_parents})
        if "git/trees/" in str(cmd):
            digest = hashlib.sha1(f"blob {len(self.source_blob)}\0".encode() + self.source_blob).hexdigest()
            return json.dumps({"truncated": self.tree_truncated, "tree": [
                {"mode": self.tree_mode, "type": "blob", "path": "out/scripts/fixture.sh", "sha": digest},
            ]})
        if "--paginate" in cmd:
            return json.dumps([[self.release] if self.release else []])
        if "PATCH" not in cmd:
            return json.dumps(self.release)
        if "draft=false" in cmd:
            self.assertTrue(self.play_published)
            self.release["draft"] = False
            self.events.append("github-published")
        else:
            self.assertNotIn("draft=true", cmd)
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

    def test_wrong_draft_target_stops_before_upload(self):
        self.release = self.draft()
        self.release["target_commitish"] = "main"
        with self.assertRaisesRegex(ValueError, "draft must target"):
            self.run_publish()
        self.assertEqual(self.events, [])


if __name__ == "__main__":
    unittest.main()
