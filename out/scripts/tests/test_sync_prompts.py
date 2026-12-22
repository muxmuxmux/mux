"""Fixture for the docs-to-embed copy and historical archive compatibility."""

import io
from pathlib import Path
import runpy
import shutil
import subprocess
import sys
import tempfile
import unittest
import zipfile

SCRIPT = Path(__file__).resolve().parents[1] / "sync-prompts.py"
SCRIPT_API = runpy.run_path(str(SCRIPT))
CHECK_ARCHIVE = SCRIPT_API["check_archive"]
VALIDATE_LAYOUT = SCRIPT_API["validate_layout"]


class PromptMirrorTest(unittest.TestCase):
    def test_partial_changes_fail_check_and_explicit_write_restores_exact_bytes(self):
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            cli = root / "out/scripts" / SCRIPT.name
            cli.parent.mkdir(parents=True)
            shutil.copyfile(SCRIPT, cli)
            sources = root / "prompts"
            templates = root / "out/core/prompts/templates"
            partial = sources / "includes/context.mustache"
            partial.parent.mkdir(parents=True)
            partial.write_bytes(b"\xe2\x80\x94 {{value}}\r\n")
            request = sources / "tools/main/request.mustache"
            request.parent.mkdir(parents=True)
            request.write_bytes(b"{{> includes/context.mustache}}")

            def run(mode):
                return subprocess.run([sys.executable, str(cli), mode], cwd=root.parent,
                                      capture_output=True, text=True)

            self.assertNotEqual(0, run("--check").returncode)
            self.assertEqual(0, run("--write").returncode)
            generated = templates / "includes/context.mustache"
            self.assertEqual(partial.read_bytes(), generated.read_bytes())
            self.assertEqual(0, run("--check").returncode)
            old = generated.read_bytes()
            partial.write_bytes(b"New {{value}}")
            rejected = run("--check")
            self.assertNotEqual(0, rejected.returncode)
            self.assertIn("changed: includes/context.mustache", rejected.stderr)
            self.assertEqual(old, generated.read_bytes())
            (templates / "orphan.mustache").write_bytes(b"old")
            (templates / "note.txt").write_bytes(b"unrelated")
            self.assertEqual(0, run("--write").returncode)
            self.assertEqual(partial.read_bytes(), generated.read_bytes())
            self.assertFalse((templates / "orphan.mustache").exists())
            self.assertTrue((templates / "note.txt").exists())
            self.assertEqual(0, run("--check").returncode)

    def test_prompt_layout_rejects_missing_partial_or_entry_point_as_include(self):
        for authority, bad_path in (
            ({"main.mustache": b"old"}, "main.mustache"),
            ({"tools/main/request.mustache": b"{{> includes/missing.mustache}}"}, "includes/missing.mustache"),
            ({"tools/main/request.mustache": b"{{> tools/other/request.mustache}}",
              "tools/other/request.mustache": b"other"}, "tools/other/request.mustache"),
            ({"tools/main/responses/success.mustache": b"saved"}, "tools/main/responses/success.mustache"),
        ):
            with self.subTest(authority=authority):
                with self.assertRaisesRegex(ValueError, bad_path):
                    VALIDATE_LAYOUT(authority)

    def test_prompt_layout_accepts_owned_and_shared_includes(self):
        VALIDATE_LAYOUT({
            "tools/main/request.mustache": b"{{> tools/main/includes/request-context.mustache}}",
            "tools/main/responses/result.mustache": b"{{> includes/response.mustache}}",
            "tools/main/includes/request-context.mustache": b"context",
            "includes/response.mustache": b"response",
            "tool-runtime/responses/common.mustache": b"{{> tool-runtime/includes/context.mustache}}",
            "tool-runtime/includes/context.mustache": b"common",
        })

    def test_prompt_layout_rejects_another_requests_private_include(self):
        authority = {
            "tools/main/request.mustache": b"{{> tools/other/includes/context.mustache}}",
            "tools/other/request.mustache": b"other",
            "tools/other/includes/context.mustache": b"context",
        }
        with self.assertRaisesRegex(ValueError, "tools/other/includes/context.mustache"):
            VALIDATE_LAYOUT(authority)

    def test_archived_authority_and_embed_are_identical_or_both_absent(self):
        for authority, mirror, valid in (
            (None, None, True),
            (b"{{> partial.mustache}}", b"{{> partial.mustache}}", True),
            (b"new", b"old", False),
            (None, b"same", False),
            (b"same", None, False),
        ):
            with self.subTest(authority=authority, mirror=mirror), zipfile.ZipFile(io.BytesIO(), "w") as archive:
                if authority is not None:
                    archive.writestr("prompts/shared/main.mustache", authority)
                if mirror is not None:
                    archive.writestr("out/core/prompts/templates/shared/main.mustache", mirror)
                if valid:
                    CHECK_ARCHIVE(archive)
                else:
                    with self.assertRaisesRegex(ValueError, "Archived prompt mirror is out of date"):
                        CHECK_ARCHIVE(archive)

    def test_archived_grouped_and_legacy_layouts_are_checked(self):
        for entry in ("tools/main/request.mustache", "requests/main.mustache"):
            for has_include in (True, False):
                with self.subTest(entry=entry, has_include=has_include), zipfile.ZipFile(io.BytesIO(), "w") as archive:
                    for root in ("prompts", "out/core/prompts/templates"):
                        archive.writestr(f"{root}/{entry}", b"{{> includes/context.mustache}}")
                        if has_include:
                            archive.writestr(f"{root}/includes/context.mustache", b"shared")
                    if has_include:
                        CHECK_ARCHIVE(archive)
                    else:
                        with self.assertRaisesRegex(ValueError, "Invalid prompt include"):
                            CHECK_ARCHIVE(archive)
