"""Protected retention fixtures use only private scratch and fictional signed-bundle receipts."""

import importlib.util
from pathlib import Path
import shutil
import tempfile
import unittest
from unittest import mock

SCRIPT = Path(__file__).resolve().parents[1] / "update-macos.py"
spec = importlib.util.spec_from_file_location("updater", SCRIPT)
update = importlib.util.module_from_spec(spec)
spec.loader.exec_module(update)


def identity(number):
    return f"{number:040x}", f"{number + 1000:040x}"


def schema(digest="a"):
    return {"databases": {"most.db": {"version": "73", "digest": digest * 64},
                          "graph.db": {"version": "3", "digest": "b" * 64}},
            "sqlite": [["github.com/mattn/go-sqlite3", "v0.0.0", "fixture"]]}


def put_bundle(path, number):
    path.mkdir(mode=0o700, exist_ok=True)
    update.write_json(path / "identity.json", list(identity(number)))


def checked(path, ref):
    verified_ref, cdhash = update.read_json(path / "identity.json")
    if verified_ref != ref:
        raise RuntimeError("Fictional source revision differs")
    return cdhash


class ProtectedRetentionTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.updater = update.Updater(self.root / "state", self.root / "mux.app")
        self.updater.slots.mkdir(mode=0o700)
        put_bundle(self.updater.rollback, 50)
        for key, operation in {
            "verified_release": checked,
            "bundle_hash": lambda path: update.read_json(path / "identity.json")[1],
            "developer_id_profile": lambda path: "fixture signing",
            "require_signing": lambda path, signing: None,
            "signed": lambda ref, repo: "fixture fingerprint",
            "require_bundle_idle": lambda path, device: None,
        }.items():
            patch = mock.patch.object(update, key, side_effect=operation)
            patch.start()
            self.addCleanup(patch.stop)

    def pair(self, candidate, predecessor):
        slot = self.updater.slots / f"protected-{candidate}"
        slot.mkdir(mode=0o700)
        for name, number in (("previous.app", predecessor), ("swap.app", predecessor), ("older-rollback.app", 50)):
            put_bundle(slot / name, number)
        cold = slot / "cold-store"
        cold.mkdir(mode=0o700)
        for file in ("most.db", "most.db-wal", "graph.db", "graph.db-shm"):
            (cold / file).write_text(file)
        (slot / "installed.json.previous").write_text("saved installer metadata")
        ref, cdhash = identity(candidate)
        prior, prior_hash = identity(predecessor)
        update.write_json(slot / "rollback-binding.json", {
            "prior_ref": prior, "prior_cdhash": prior_hash, "candidate_ref": ref, "candidate_cdhash": cdhash,
            "store": 73, "graph": 3, "cold_files_verified": 4,
        })
        receipt = {"ref": ref, "cdhash": cdhash, "store": 73, "graph": 3,
                   "core_ready": True, "account_identity_fingerprint_matched": True, "archive_receipts_preserved": True,
                   "protected_pair": str(slot)}
        return slot, receipt

    def finish(self, candidate, receipt, baseline=None):
        put_bundle(self.updater.app, candidate)
        path = self.root / f"verified-installed-{candidate}.json"
        with self.updater.locked():
            self.updater.finalize_protected_install(self.root, path, receipt, prior_schema=baseline or schema(),
                                                    older_rollback=identity(50))
        return path

    def install(self, candidate, baseline=None):
        slot, receipt = self.pair(candidate, candidate - 1)
        return slot, self.finish(candidate, receipt, baseline)

    def test_success_rotates_two_verified_distinct_bundles_and_preserves_every_cold_pair(self):
        slots = [self.install(number)[0] for number in range(2, 7)]
        self.assertEqual([slot.name for slot in slots if (slot / "previous.app").exists()],
                         ["protected-5", "protected-6"])
        self.assertEqual(checked(self.updater.app, identity(6)[0]), identity(6)[1])
        self.assertEqual(checked(self.updater.rollback, identity(50)[0]), identity(50)[1])
        for slot in slots:
            self.assertFalse((slot / "swap.app").exists())
            self.assertFalse((slot / "older-rollback.app").exists())
            self.assertTrue((slot / update.PROTECTED_RECEIPT).is_file())
            self.assertTrue((slot / "rollback-binding.json").is_file())
            self.assertEqual((slot / "installed.json.previous").read_text(), "saved installer metadata")
            for file in ("most.db", "most.db-wal", "graph.db", "graph.db-shm"):
                self.assertEqual((slot / "cold-store" / file).read_text(), file)
        record = update.private_json(slots[0] / "retirement-previous.app.json")
        self.assertEqual(record["bundle"], list(identity(1)))
        self.assertEqual(len(record["keepers"]), 2)

    def test_unknown_and_incompatible_pairs_keep_their_unique_bundles(self):
        older, _ = self.install(2, schema("c"))
        abandoned, _ = self.pair(66, 65)
        # A pre-swap binding is not terminal verification, even if the files look right.
        self.install(3)
        self.install(4)
        self.install(5)
        self.assertTrue((older / "previous.app").is_dir())
        self.assertTrue((abandoned / "previous.app").is_dir())
        self.assertTrue((abandoned / "swap.app").is_dir())
        self.assertFalse((abandoned / update.PROTECTED_RECEIPT).exists())

    def test_invalid_signature_or_bundle_identity_holds_retirement(self):
        older, _ = self.install(2)
        self.install(3)
        put_bundle(older / "previous.app", 99)
        _, proof = self.install(4)
        self.assertTrue(proof.is_file())
        self.assertTrue((older / "previous.app").is_dir())
        self.assertIn("Fictional source revision differs", self.updater.log.read_text())

    def test_changed_cold_custody_breaks_the_retention_chain(self):
        first, _ = self.install(2)
        second, _ = self.install(3)
        (second / "cold-store" / "most.db-wal").write_text("changed fixture sidecar")
        self.install(4)
        self.assertTrue((second / "previous.app").is_dir())
        self.assertTrue((first / "previous.app").is_dir())

    def test_does_not_follow_substitute_bundle_or_cold_store_symlinks(self):
        slot, receipt = self.pair(2, 1)
        outside = self.root / "external.app"
        put_bundle(outside, 1)
        shutil.rmtree(slot / "swap.app")
        (slot / "swap.app").symlink_to(outside, target_is_directory=True)
        self.finish(2, receipt)
        self.assertTrue((slot / "swap.app").is_symlink())
        self.assertTrue((outside / "identity.json").is_file())

        stale, next_receipt = self.pair(3, 2)
        (stale / "cold-store").rename(self.root / "other-cold")
        (stale / "cold-store").symlink_to(self.root / "other-cold", target_is_directory=True)
        with self.assertRaisesRegex(RuntimeError, "Untrusted protected bundle location"):
            self.finish(3, next_receipt)
        self.assertFalse((stale / update.PROTECTED_RECEIPT).exists())

    def test_requires_idle_lock_terminal_receipt_and_exact_binding(self):
        slot, receipt = self.pair(2, 1)
        proof = self.root / "should-not-exist.json"
        with self.assertRaisesRegex(RuntimeError, "updater lock"):
            self.updater.finalize_protected_install(self.root, proof, receipt, prior_schema=schema())
        with self.assertRaisesRegex(RuntimeError, "terminal verification"):
            self.finish(2, {**receipt, "core_ready": False})
        with self.assertRaisesRegex(RuntimeError, "candidate binding differ"):
            self.finish(2, {**receipt, "cdhash": identity(10)[1]})
        with self.updater.locked():
            another = update.Updater(self.updater.state, self.updater.app)
            with self.assertRaises(BlockingIOError), another.locked():
                self.fail("two owners acquired the updater lock")
        self.updater.transaction.symlink_to(self.root / "missing-transaction")
        with self.assertRaisesRegex(RuntimeError, "swap in progress"):
            self.finish(2, receipt)
        self.assertFalse((slot / update.PROTECTED_RECEIPT).exists())
        self.assertTrue((slot / "previous.app").is_dir())

    def test_partial_removal_resumes_from_exact_directory_on_finalizer_retry(self):
        slot, receipt = self.pair(2, 1)
        original = shutil.rmtree

        def partial(path):
            (path / "identity.json").unlink()
            raise OSError("fixture interrupted removal")

        with mock.patch.object(shutil, "rmtree", side_effect=partial) as remove:
            remove.avoids_symlink_attacks = original.avoids_symlink_attacks
            proof = self.finish(2, receipt)
        self.assertTrue(proof.is_file())
        self.assertFalse((slot / "swap.app").exists())
        self.assertTrue((slot / "retiring-swap.app").is_dir())
        self.assertFalse((slot / "retiring-swap.app" / "identity.json").exists())
        before = proof.read_bytes()
        self.finish(2, receipt)
        self.finish(2, receipt)
        self.assertFalse((slot / "retiring-swap.app").exists())
        self.assertTrue((slot / "previous.app").is_dir())
        self.assertEqual(proof.read_bytes(), before)

    def test_retry_never_deletes_a_replacement_at_the_retiring_name(self):
        slot, receipt = self.pair(2, 1)
        original = shutil.rmtree
        with mock.patch.object(shutil, "rmtree", side_effect=OSError("fixture interruption")) as remove:
            remove.avoids_symlink_attacks = original.avoids_symlink_attacks
            self.finish(2, receipt)
        retiring = slot / "retiring-swap.app"
        retiring.rename(self.root / "retained-original.app")
        put_bundle(retiring, 1)
        self.finish(2, receipt)
        self.assertTrue((retiring / "identity.json").exists())
        self.assertTrue((self.root / "retained-original.app" / "identity.json").exists())


class ProtectedBundleIdleTest(unittest.TestCase):
    def test_real_open_file_probe_distinguishes_an_idle_scratch_bundle(self):
        with tempfile.TemporaryDirectory() as root:
            path = Path(root)
            item = path / "fixture"
            item.write_text("scratch fixture")
            device = path.stat().st_dev
            update.require_bundle_idle(path, device)
            with item.open() as reader:
                self.assertEqual(reader.read(), "scratch fixture")
                with self.assertRaisesRegex(RuntimeError, "protected bundle is idle"):
                    update.require_bundle_idle(path, device)


if __name__ == "__main__":
    unittest.main()
