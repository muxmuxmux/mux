"""Corresponding Source archive fixtures on a throwaway Git repository. No network or credentials."""

from pathlib import Path
import os
import runpy
import stat
import subprocess
import sys
import tempfile
import unittest
import warnings
import zipfile


SCRIPTS = Path(__file__).resolve().parents[1]
COORDINATOR = SCRIPTS / "release-coordinator.py"
EXTRACT_SOURCE = runpy.run_path(str(SCRIPTS / "mux-apk.py"))["extract_source"]
LAYOUT = ("LICENSE", "out/.gitignore", "out/COPYRIGHT", "out/LICENSE", "out/NOTICE", "out/deps.lock",
          "out/app/build.gradle.kts", "out/brand/mark.svg", "out/core/main.go", "out/fastlane/title.txt",
          "out/fdroid/recipe.yml", "out/licenses/extra.json", "out/mac/Host.swift", "out/scripts/build.sh")


class PrepareSourceTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.root = Path(scratch.name).resolve()
        self.repo = self.root / "repo"
        self.repo.mkdir()
        identity = {f"GIT_{role}_{field}": value for role in ("AUTHOR", "COMMITTER")
                    for field, value in (("NAME", "Alice"), ("EMAIL", "alice@example.com"))}
        self.env = dict(os.environ, GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1",
                        MUX_RELEASE_NOTES="Fixture release notes.", **identity)
        self.git("init", "--quiet")
        for name in (*LAYOUT, "README.md", "plan/notes.md", "out/site/index.html", "out/infra/stack.yml"):
            self.write(name, f"fixture {name}\n")
        (self.repo / "out/scripts/build.sh").chmod(0o755)
        self.attempts = 0

    def git(self, *args):
        return subprocess.run(["git", *args], cwd=self.repo, env=self.env, check=True,
                              capture_output=True, text=True).stdout.strip()

    def write(self, name, text):
        path = self.repo / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)

    def commit(self):
        self.git("add", "--all")
        self.git("commit", "--quiet", "--message", "Fixture revision")
        return self.git("rev-parse", "HEAD")

    def prepare(self, revision, *extra):
        self.attempts += 1
        directory = self.root / f"inputs-{self.attempts}"
        result = subprocess.run(
            [sys.executable, "-B", str(COORDINATOR), "prepare", "--version", "1.0.0", "--version-code", "5",
             "--directory", str(directory), "--revision", revision, *extra],
            cwd=self.repo, env=self.env, capture_output=True, text=True)
        return result, directory / "mux-source.zip"

    def test_archive_is_reproducible_and_holds_only_the_application_source(self):
        revision = self.commit()
        first, archive = self.prepare(revision)
        second, repeated = self.prepare(revision)
        self.assertEqual((first.returncode, first.stderr), (0, ""))
        self.assertRegex(first.stdout, r"\A[0-9a-f]{64}\n\Z")
        self.assertEqual(first.stdout, second.stdout)
        self.assertEqual(archive.read_bytes(), repeated.read_bytes())
        with zipfile.ZipFile(archive) as entries:
            self.assertEqual(sorted(entries.namelist()), sorted(LAYOUT))
            modes = {entry.filename: entry.external_attr >> 16 for entry in entries.infolist()}
        self.assertTrue(all(stat.S_ISREG(mode) for mode in modes.values()))
        self.assertEqual({name for name, mode in modes.items() if mode & stat.S_IXUSR}, {"out/scripts/build.sh"})

        accepted, _ = self.prepare(revision, "--reviewed-source-sha256", first.stdout.strip())
        self.assertEqual(accepted.stdout, first.stdout)
        changed, _ = self.prepare(revision, "--reviewed-source-sha256", "0" * 64)
        self.assertEqual((changed.returncode, changed.stdout), (1, ""))
        self.assertEqual(changed.stderr, "Release stopped: reviewed Corresponding Source digest differs\n")

    def test_archive_round_trips_through_the_apk_staging_extraction(self):
        _, archive = self.prepare(self.commit())
        source = EXTRACT_SOURCE(archive, self.root / "extracted")
        self.assertEqual(source, self.root / "extracted/out")
        for name in LAYOUT:
            self.assertEqual((self.root / "extracted" / name).read_text(), f"fixture {name}\n")
        self.assertTrue(os.access(source / "scripts/build.sh", os.X_OK))
        self.assertFalse(os.access(source / "core/main.go", os.X_OK))

    def test_private_generated_or_special_entries_stop_the_release(self):
        for name, link, reason in (
            ("out/app/local.properties", None, "private or generated paths"),
            ("out/core/build/generated.go", None, "private or generated paths"),
            ("out/mac/.env", None, "private or generated paths"),
            ("out/core/alias.go", "main.go", "special filesystem entry"),
        ):
            with self.subTest(name=name):
                if link:
                    (self.repo / name).symlink_to(link)
                else:
                    self.write(name, "fixture private value\n")
                result, _ = self.prepare(self.commit())
                self.assertEqual((result.returncode, result.stdout), (1, ""))
                self.assertEqual(result.stderr, f"Release stopped: {'source' if link else 'Corresponding Source'} contains "
                                                f"{'a ' if link else ''}{reason}\n")
                self.git("rm", "--quiet", "--force", name)

    def test_revision_without_a_required_path_stops_without_a_traceback(self):
        (self.repo / "out/NOTICE").unlink()
        result, _ = self.prepare(self.commit())
        self.assertEqual((result.returncode, result.stdout), (1, ""))
        self.assertTrue(result.stderr.endswith("Release stopped: could not archive the selected source tree\n"),
                        result.stderr)
        self.assertNotIn("Traceback", result.stderr)

    def test_checkout_must_be_the_selected_revision(self):
        revision = self.commit()
        self.write("out/core/main.go", "fixture later change\n")
        self.commit()
        result, archive = self.prepare(revision)
        self.assertEqual(result.stderr, "Release stopped: checkout does not match selected revision\n")
        self.assertFalse(archive.exists())


class ExtractSourceTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.scratch = Path(scratch.name).resolve()
        self.archive = self.scratch / "mux-source.zip"
        self.target = self.scratch / "stage/source"

    def pack(self, *extra, comment=b"", skip=()):
        with zipfile.ZipFile(self.archive, "w") as archive, warnings.catch_warnings():
            warnings.simplefilter("ignore", UserWarning)  # zipfile warns about the duplicate fixture
            for name in ("LICENSE", "out/LICENSE", "out/deps.lock"):
                if name not in skip:
                    archive.writestr(name, "fixture")
            for name, mode in extra:
                entry = zipfile.ZipInfo(name)
                entry.create_system = 3
                entry.external_attr = mode << 16
                archive.writestr(entry, "" if name.endswith("/") else "fixture")
            archive.comment = comment

    def test_unsafe_entries_are_rejected_and_stay_inside_the_stage(self):
        regular = stat.S_IFREG | 0o644
        for name, mode in (
            ("../escaped", regular), ("out/../../escaped", regular), ("/escaped", regular),
            ("out/.git/config", regular), ("out/.GIT/hooks/pre-commit", regular), ("out\\escaped", regular),
            ("out/LICENSE", regular), ("out//LICENSE", regular),
            ("out/link", stat.S_IFLNK | 0o777), ("out/pipe", stat.S_IFIFO | 0o644),
        ):
            with self.subTest(name=name, mode=oct(mode)), tempfile.TemporaryDirectory(dir=self.scratch) as stage:
                self.pack((name, mode))
                with self.assertRaisesRegex(ValueError, "unsafe entry"):
                    EXTRACT_SOURCE(self.archive, Path(stage) / "source")
                self.assertEqual([path.name for path in self.scratch.rglob("*escaped*")], [])
                self.assertFalse(any(path.is_symlink() for path in Path(stage).rglob("*")))

    def test_archive_comment_or_incomplete_layout_is_rejected(self):
        self.pack(comment=b"appended note")
        with self.assertRaisesRegex(ValueError, "no archive comment"):
            EXTRACT_SOURCE(self.archive, self.target)
        for missing in ("LICENSE", "out/LICENSE", "out/deps.lock"):
            with self.subTest(missing=missing), tempfile.TemporaryDirectory(dir=self.scratch) as stage:
                self.pack(skip=(missing,))
                with self.assertRaisesRegex(ValueError, "missing " + missing):
                    EXTRACT_SOURCE(self.archive, Path(stage) / "source")
        with tempfile.TemporaryDirectory(dir=self.scratch) as stage:
            self.pack(("deliverable/LICENSE", stat.S_IFREG | 0o644))
            with self.assertRaisesRegex(ValueError, "exactly one application source layout"):
                EXTRACT_SOURCE(self.archive, Path(stage) / "source")

    def test_executable_bits_never_grant_group_or_other_access(self):
        self.pack(("out/scripts/build.sh", stat.S_IFREG | 0o6777), ("out/core/", stat.S_IFDIR | 0o755))
        source = EXTRACT_SOURCE(self.archive, self.target)
        self.assertTrue((source / "core").is_dir())
        self.assertEqual(stat.S_IMODE((source / "scripts/build.sh").stat().st_mode), 0o700)


if __name__ == "__main__":
    unittest.main()
