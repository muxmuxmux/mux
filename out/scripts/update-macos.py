#!/usr/bin/env python3
"""Local Mac releases.

Set up after a verified manual install:
  update-macos.py configure SIGNED_SHA /path/to/the/verified/mux.app
  launchctl bootstrap "gui/$(id -u)" "$HOME/Library/LaunchAgents/io.most.desktop.updater.plist"

From a clean, reviewed integration checkout, promote its signed HEAD:
  update-macos.py request
  update-macos.py request --staged-bundle /path/to/the/verified/mux.app

To switch a configured installation to stable signing, quit mux and pause its helper:
  update-macos.py adopt-developer-id SIGNED_SHA /path/to/the/verified/mux.app

From the primary checkout, record an already verified coordinated protected install:
  update-macos.py reconcile-protected /path/to/verified-installed.json

To unblock a failed revision, fix the problem and promote from the same clean checkout
again. To adopt a migration release, boot out the agent, follow the protected manual
upgrade procedure, then configure against the new installed bundle and bootstrap again.
"""

import argparse
import contextlib
import ctypes
import fcntl
import hashlib
import json
import os
import pathlib
import plistlib
import re
import shutil
import socket
import sqlite3
import stat
import subprocess
import sys
import tempfile
import time
from datetime import datetime

REF = "refs/mux/desktop-release"
LABEL = "io.most.desktop.updater"
IDENTIFIER = "io.most.desktop"
BUNDLE = pathlib.Path("app/desktop/build/compose/binaries/main/app/mux.app")
MIGRATIONS = (
    "core/store/schema.go",
    "core/graph/schema.go",
)
SQLITE_MODULES = {"github.com/mattn/go-sqlite3", "modernc.org/sqlite", "github.com/ncruces/go-sqlite3"}
SHA = re.compile(r"[0-9a-f]{40}")
TEAM = re.compile(r"[A-Z0-9]{10}")
SIGNING_ITEMS = {
    ".": IDENTIFIER,
    "Contents/MacOS/mux-host": "mux-host",
    "Contents/MacOS/mux-auth": "mux-auth",
}
PROTECTED_RECEIPT = "protected-install.json"
PROTECTED_SUCCESS = ("core_ready", "account_identity_fingerprint_matched", "archive_receipts_preserved")
CDHASH = re.compile(r"[0-9a-f]{40}")


def command(*argv, cwd=None, capture=True, check=True, log=None, env=None):
    return subprocess.run(
        argv, cwd=cwd, check=check, text=True, env=env,
        stdout=subprocess.PIPE if capture else log,
        stderr=subprocess.PIPE if capture else subprocess.STDOUT,
    )


def git(repo, *args):
    return command("/usr/bin/git", "-C", repo, *args).stdout.strip()


def signed(revision, repo):
    # An unsigned commit has no fingerprint field.
    status, _, fingerprint = git(repo, "show", "-s", "--format=%G? %GP", revision).partition(" ")
    if status != "G" or not re.fullmatch(r"[0-9A-F]{40,64}", fingerprint):
        raise RuntimeError("Release commit must have a trusted Git signature")
    return fingerprint


def bundle_hash(bundle):
    if not bundle.is_dir() or bundle.is_symlink():
        raise RuntimeError(f"Expected an app bundle directory at {bundle}")
    command("/usr/bin/codesign", "--verify", "--deep", "--strict", bundle)
    output = command("/usr/bin/codesign", "-dvvv", bundle).stderr
    if f"Identifier={IDENTIFIER}" not in output.splitlines():
        raise RuntimeError("Unexpected macOS bundle identifier")
    match = re.search(r"^CDHash=([0-9a-f]+)$", output, re.MULTILINE)
    if not match:
        raise RuntimeError("Bundle signature lacks a CDHash")
    return match[1]


def developer_id_profile(bundle):
    """Record and check the identities of the app and code that uses macOS services."""
    codesign = "/usr/bin/codesign"
    requirements = {}
    team, authority = "", ""
    for relative, identifier in SIGNING_ITEMS.items():
        item = bundle / relative
        details = command(codesign, "--display", "--verbose=4", item).stderr
        fields = details.splitlines()
        if relative == "." and "Signature=adhoc" in fields:
            return None
        item_authority = next((line.partition("=")[2] for line in fields
                               if line.startswith("Authority=Developer ID Application:")), "")
        item_team = next((line.partition("=")[2] for line in fields if line.startswith("TeamIdentifier=")), "")
        if (not item_authority or not TEAM.fullmatch(item_team)
                or f"Identifier={identifier}" not in fields
                or not any(line.startswith("Timestamp=") for line in fields)
                or not re.search(r"^CodeDirectory .*flags=.*\(runtime\)", details, re.MULTILINE)):
            raise RuntimeError(f"Expected hardened, timestamped Developer ID signing for {identifier}")
        if relative == ".":
            team, authority = item_team, item_authority
        if item_team != team or item_authority != authority:
            raise RuntimeError(f"Signing authority differs for {identifier}")
        displayed = command(codesign, "--display", "-r-", item)
        description = displayed.stdout + displayed.stderr
        requirement = re.search(r"^designated => (.+)$", description, re.MULTILINE)
        if requirement is None:
            raise RuntimeError(f"Missing designated code-signing requirement for {identifier}")
        requirements[relative] = requirement[1]
    return {"team": team, "authority": authority, "requirements": requirements}


def require_signing(bundle, expected):
    if developer_id_profile(bundle) != expected:
        raise RuntimeError("Application or helper signer changed from the enrolled identity")
    if expected:
        for relative, requirement in expected["requirements"].items():
            command("/usr/bin/codesign", "--verify", "--strict", "-R", "=" + requirement, bundle / relative)


def local_signing_environment(profile):
    identities = command("/usr/bin/security", "find-identity", "-v", "-p", "codesigning").stdout
    candidates = [fingerprint for fingerprint, authority in
                  re.findall(r'^\s*\d+\) ([A-Fa-f0-9]{40}) "([^"]+)"\s*$', identities, re.MULTILINE)
                  if authority == profile["authority"]]
    if len(candidates) != 1:
        raise RuntimeError("Expected one available enrolled Developer ID identity in the Keychain")
    env = dict(os.environ, APPLE_SIGNING_IDENTITY=candidates[0], APPLE_TEAM_ID=profile["team"])
    env.pop("MUX_MACOS_SIGNING_KEYCHAIN", None)
    return env


def verified_release(bundle, ref):
    digest = bundle_hash(bundle)
    info = core_build_info(bundle)
    fields = {line.strip().removeprefix("build\t") for line in info.splitlines()}
    if {f"vcs.revision={ref}", "vcs.modified=false"} - fields:
        raise RuntimeError("The packaged Core does not match the exact clean Git release")
    tags = next((line.partition("=")[2].split(",") for line in fields if line.startswith("-tags=")), ())
    if "sqlite_fts5" not in tags:
        raise RuntimeError("The packaged Core is missing SQLite FTS5")
    return digest


def core_build_info(bundle):
    return command("go", "version", "-m", bundle / "Contents/MacOS/libmost.dylib").stdout


def stored_schemas(bundle):
    """Fingerprint fresh offline databases. The host never opens the user's data for this."""
    with tempfile.TemporaryDirectory(prefix="mux-test.", dir="/private/tmp") as directory:
        root = pathlib.Path(directory)
        host = subprocess.Popen(
            [bundle / "Contents/MacOS/mux-host", "--synthetic", root, "offline"],
            stdout=subprocess.DEVNULL,
        )
        try:
            def call(method):
                with socket.socket(socket.AF_UNIX) as client:
                    client.settimeout(5)
                    client.connect(str(root / "core.sock"))
                    client.sendall(json.dumps({"method": method}).encode() + b"\n")
                    with client.makefile("rb") as response:
                        frame = json.loads(response.readline())
                    if not frame["ok"]:
                        raise RuntimeError(f"Offline Core rejected {method} during schema verification")
                    return frame.get("result")

            deadline = time.monotonic() + 30
            while True:
                try:
                    if call("core.info")["ready"]:
                        break
                except (FileNotFoundError, ConnectionRefusedError):
                    pass
                if time.monotonic() >= deadline or host.poll() is not None:
                    raise RuntimeError("Offline Core would not become ready for schema verification")
                time.sleep(0.1)
            call("desktop.stop")
            if host.wait(timeout=15) != 0:
                raise RuntimeError("Offline Core exited during schema verification")
            fingerprints = {}
            for name, version_sql in (
                ("most.db", "SELECT version FROM most_version"),
                ("graph.db", "SELECT value FROM g_meta WHERE key='version'"),
            ):
                path = root / "data" / name
                if not path.is_file():
                    fingerprints[name] = None
                    continue
                # Only the stopped disposable host ever writes this fixture. Fold its WAL
                # into the snapshot before immutable inspection; immutable mode ignores WAL.
                uri = path.as_uri()
                wal = path.with_name(f"{name}-wal")
                if wal.exists() and wal.stat().st_size:
                    with contextlib.closing(sqlite3.connect(f"{uri}?mode=rw", uri=True)) as writable:
                        checkpoint = writable.execute("PRAGMA wal_checkpoint(TRUNCATE)").fetchone()
                    if checkpoint is None or checkpoint[0] or (wal.exists() and wal.stat().st_size):
                        raise RuntimeError(f"Offline {name} could not checkpoint its WAL")
                uri += "?mode=ro&immutable=1"
                with contextlib.closing(sqlite3.connect(uri, uri=True)) as db:
                    if db.execute("PRAGMA quick_check").fetchall() != [("ok",)]:
                        raise RuntimeError(f"Offline {name} failed integrity verification")
                    version = str(db.execute(version_sql).fetchone()[0])
                    rows = db.execute(
                        "SELECT type,name,tbl_name,sql FROM sqlite_schema ORDER BY type,name"
                    ).fetchall()
                digest = hashlib.sha256(json.dumps(rows).encode()).hexdigest()
                fingerprints[name] = {"version": version, "digest": digest}
        finally:
            if host.poll() is None:
                host.terminate()
                try:
                    host.wait(timeout=15)
                except subprocess.TimeoutExpired:
                    # A leftover mux-host would look like an open app and hold every later update.
                    host.kill()
                    host.wait(timeout=15)
    dependencies = []
    for line in core_build_info(bundle).splitlines():
        fields = line.strip().split("\t")
        if fields[0] == "dep" and len(fields) > 1 and fields[1] in SQLITE_MODULES:
            dependencies.append(fields[1:])
    return {"databases": fingerprints, "sqlite": sorted(dependencies)}


def exchange(left, right):
    # Darwin RENAME_SWAP exchanges two directory entries atomically on the same volume.
    renameatx = ctypes.CDLL(None, use_errno=True).renameatx_np
    renameatx.argtypes = (ctypes.c_int, ctypes.c_char_p, ctypes.c_int, ctypes.c_char_p, ctypes.c_uint)
    if renameatx(-2, os.fsencode(left), -2, os.fsencode(right), 0x00000002):
        error = ctypes.get_errno()
        raise OSError(error, os.strerror(error))


def atomic_file(path, data):
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as temp:
        staging = pathlib.Path(temp.name)
        try:
            temp.write(data)
            temp.flush()
            os.fsync(temp.fileno())
            os.replace(staging, path)
        finally:
            staging.unlink(missing_ok=True)


def write_json(path, data):
    atomic_file(path, (json.dumps(data, sort_keys=True) + "\n").encode())


def read_json(path):
    return json.loads(path.read_text()) if path.exists() else None


def private_json(path):
    try:
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    except FileNotFoundError:
        return None
    with os.fdopen(fd, "rb") as stream:
        info = os.fstat(stream.fileno())
        if (not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_mode & 0o077
                or info.st_nlink != 1 or info.st_size > 64 * 1024):
            raise RuntimeError(f"Untrusted protected release record: {path.name}")
        record = json.loads(stream.read())
    if not isinstance(record, dict):
        raise RuntimeError(f"Unrecognized protected release record: {path.name}")
    return record


def protected_identity(ref, cdhash):
    if not isinstance(ref, str) or not SHA.fullmatch(ref) or not isinstance(cdhash, str) or not CDHASH.fullmatch(cdhash):
        raise RuntimeError("Protected bundle needs an exact Git revision and CDHash")
    return ref, cdhash


def protected_schema(schema, binding):
    if not isinstance(schema, dict) or not isinstance(schema.get("databases"), dict):
        raise RuntimeError("Missing verified rollback schema")
    for file, version in (("most.db", "store"), ("graph.db", "graph")):
        db = schema["databases"].get(file)
        if (not isinstance(db, dict) or db.get("version") != str(binding[version])
                or not isinstance(db.get("digest"), str) or not re.fullmatch(r"[0-9a-f]{64}", db["digest"])):
            raise RuntimeError("Rollback schema fingerprint differs from its protected baseline")
    if not isinstance(schema.get("sqlite"), list) or not schema["sqlite"]:
        raise RuntimeError("Missing verified rollback SQLite dependencies")
    return schema


def checked_bundle(path, identity, repo, signing):
    ref, expected = identity
    signed(ref, repo)
    if verified_release(path, ref) != expected:
        raise RuntimeError(f"Protected bundle differs from its verified receipt: {path.name}")
    require_signing(path, signing)


def path_exists(path):
    return os.path.lexists(path)


def bundle_location(path, device):
    info = path.lstat()
    if not stat.S_ISDIR(info.st_mode) or info.st_uid != os.getuid() or info.st_dev != device:
        raise RuntimeError(f"Untrusted protected bundle location: {path.name}")
    return [info.st_dev, info.st_ino]


def require_bundle_idle(path, device):
    def invalid_walk(error):
        raise error

    for directory, children, files in os.walk(path, followlinks=False, onerror=invalid_walk):
        for name in children + files:
            info = (pathlib.Path(directory) / name).lstat()
            if info.st_dev != device or not (stat.S_ISDIR(info.st_mode) or stat.S_ISREG(info.st_mode)
                                              or stat.S_ISLNK(info.st_mode)):
                raise RuntimeError("Protected bundle contains an unexpected mount or special file")
    probe = subprocess.run(["/usr/sbin/lsof", "-Fp", "+D", path], check=False, capture_output=True, text=True, timeout=20)
    if probe.returncode != 1 or probe.stdout or probe.stderr:
        raise RuntimeError("Could not confirm the protected bundle is idle")


def running():
    for name in ("mux", "mux-host"):
        result = command("/usr/bin/pgrep", "-x", name, check=False)
        if result.returncode == 0:
            return True
        if result.returncode != 1:
            raise RuntimeError(f"Could not check whether {name} is running")
    return False


class Updater:
    def __init__(self, state, app):
        self.state = state
        self.app = app
        self.slots = app.parent / ".mux-local-update"
        self.protected_slots = self.slots
        self.rollback = self.slots / "rollback.app"
        self.receipt = state / "installed.json"
        self.pending = state / "request"
        self.config = state / "config.json"
        self.failed = state / "failed.json"
        self.transaction = state / "transaction.json"
        self.staged = state / "staged.json"
        self.log = state / "update.log"
        self._update_lock = None

    @classmethod
    def for_coordinated_install(cls, state, app, primary_repo):
        if (not primary_repo.is_absolute() or primary_repo.resolve() != primary_repo or
                not (primary_repo / ".git").is_dir() or (primary_repo / ".git").is_symlink() or
                pathlib.Path(command("git", "-C", primary_repo, "rev-parse", "--show-toplevel").stdout.strip()) != primary_repo):
            raise RuntimeError("Protected storage requires the canonical primary Git checkout")
        coordinator = primary_repo / "out/build/mux-coordinator"
        root = coordinator / "recovery/macos-protected"
        if root.resolve() != root:
            raise RuntimeError("Protected storage cannot pass through a symlink")
        ignored = command("git", "-C", primary_repo, "check-ignore", "--quiet", "--", root, check=False)
        if ignored.returncode != 0:
            raise RuntimeError("Protected storage must be ignored by Git")
        ancestor = next(path for path in (root, *root.parents) if path.exists())
        if ancestor.stat().st_dev != app.parent.stat().st_dev:
            raise RuntimeError("Protected storage must share the application volume")
        for path in (coordinator, root.parent, root):
            path.mkdir(mode=0o700, parents=True, exist_ok=True)
            cls.require_private(path)
        updater = cls(state, app)
        updater.protected_slots = root
        updater.protected_device()
        return updater

    def protected_device(self):
        root = self.protected_slots
        self.require_private(root)
        info = root.stat()
        if not stat.S_ISDIR(info.st_mode):
            raise RuntimeError("Protected storage must be a directory")
        if root != self.slots and (root.resolve() != root or info.st_dev != self.app.parent.stat().st_dev):
            raise RuntimeError("Protected storage changed location or volume")
        return info.st_dev

    @contextlib.contextmanager
    def locked(self):
        self.state.mkdir(mode=0o700, parents=True, exist_ok=True)
        self.require_private(self.state)
        with (self.state / "update.lock").open("a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            self._update_lock = lock.fileno()
            try:
                yield
            finally:
                self._update_lock = None

    @staticmethod
    def require_private(path):
        info = path.stat()
        if path.is_symlink() or info.st_uid != os.getuid() or info.st_mode & 0o077:
            raise RuntimeError(f"Expected a private user-owned directory: {path}")

    def record(self, message):
        with self.log.open("a") as log:
            print(datetime.now().astimezone().isoformat(timespec="seconds"), message, file=log)

    def protected_slot(self, slot):
        if slot.parent != self.protected_slots or not slot.name.startswith("protected-"):
            raise RuntimeError("Protected pair must be a direct child of the protected storage root")
        self.require_private(slot)
        device = self.protected_device()
        bundle_location(slot, device)
        cold = slot / "cold-store"
        custody = {"cold-store": bundle_location(cold, device)}
        for name in ("most.db", "graph.db"):
            for suffix in ("", "-wal", "-shm", "-journal"):
                path = cold / (name + suffix)
                if suffix and not path_exists(path):
                    continue
                info = path.lstat()
                if not stat.S_ISREG(info.st_mode) or info.st_dev != device or (not suffix and not info.st_size):
                    raise RuntimeError("Protected pair is missing a regular cold database")
                custody[path.name] = [info.st_ino, info.st_size, info.st_mtime_ns]
        binding = private_json(slot / "rollback-binding.json")
        if not binding or type(binding.get("cold_files_verified")) is not int or binding["cold_files_verified"] < 2:
            raise RuntimeError("Protected pair has no cold snapshot verification")
        return binding, custody

    def finalize_protected_install(self, repo, receipt_path, receipt, *, prior_schema, older_rollback=None):
        """Publish proof after a successful coordinated cutover, with its release lease still held."""
        if self._update_lock is None or any(path_exists(path) for path in (self.transaction, self.staged)):
            raise RuntimeError("Protected finalization needs the updater lock and no ordinary swap in progress")
        lock = (self.state / "update.lock").lstat()
        if not stat.S_ISREG(lock.st_mode) or not os.path.samestat(lock, os.fstat(self._update_lock)):
            raise RuntimeError("Protected finalization requires the actual updater lock")
        if not all(receipt.get(key) is True for key in PROTECTED_SUCCESS):
            raise RuntimeError("Protected cutover has not passed its terminal verification")
        slot = pathlib.Path(receipt["protected_pair"])
        binding, custody = self.protected_slot(slot)
        candidate = protected_identity(receipt.get("ref"), receipt.get("cdhash"))
        prior = protected_identity(binding.get("prior_ref"), binding.get("prior_cdhash"))
        if candidate != (binding.get("candidate_ref"), binding.get("candidate_cdhash")):
            raise RuntimeError("Protected cutover receipt and candidate binding differ")
        if not all(type(values.get(key)) is int and values[key] > 0 for values in (binding, receipt)
                   for key in ("store", "graph")):
            raise RuntimeError("Protected cutover requires the verified Store and Graph versions")
        schema = protected_schema(prior_schema, binding)
        signing = developer_id_profile(self.app)
        checked_bundle(self.app, candidate, repo, signing)
        bundle_location(slot / "previous.app", self.protected_device())
        checked_bundle(slot / "previous.app", prior, repo, signing)
        if older_rollback is not None:
            older_rollback = list(protected_identity(*older_rollback))
        previous_receipt = private_json(receipt_path)
        if previous_receipt is not None and previous_receipt != receipt:
            raise RuntimeError("Protected cutover would replace a different terminal receipt")
        if previous_receipt is None:
            write_json(receipt_path, receipt)

        record = {"version": 1, "binding": binding, "cold_custody": custody,
                  "prior_schema": schema, "older_rollback": older_rollback}
        try:
            completion = slot / PROTECTED_RECEIPT
            previous_record = private_json(completion)
            if previous_record is not None and previous_record != record:
                raise RuntimeError("Protected pair already has a different completion record")
            if previous_record is None:
                write_json(completion, record)
            before = shutil.disk_usage(self.protected_slots).free
            self.retain_protected_bundles(repo, slot, record, signing)
            self.record(f"Protected retention free-byte samples: {before} before, {shutil.disk_usage(self.protected_slots).free} after")
        except (OSError, RuntimeError, subprocess.SubprocessError, ValueError) as error:
            self.record(f"Protected retention held: {error}")

    def retain_protected_bundles(self, repo, current, current_record, signing):
        # Follow the exact verified predecessor chain. A directory's name and time carry no authority.
        device = self.protected_device()
        by_candidate = {}
        for slot in self.protected_slots.glob("protected-*"):
            if slot == current:
                continue
            try:
                self.require_private(slot)
                record = private_json(slot / PROTECTED_RECEIPT)
                if not record or type(record.get("version")) is not int or record["version"] != 1:
                    continue
                binding, custody = self.protected_slot(slot)
                if binding != record.get("binding") or custody != record.get("cold_custody"):
                    continue
                candidate = protected_identity(binding.get("candidate_ref"), binding.get("candidate_cdhash"))
                by_candidate.setdefault(candidate, []).append((slot, record))
            except (OSError, RuntimeError, ValueError):
                continue
        entry = (current, current_record)
        seen = set()
        keep = {}
        baseline = current_record["prior_schema"]
        installed = tuple(current_record["binding"][key] for key in ("candidate_ref", "candidate_cdhash"))
        while entry is not None:
            slot, record = entry
            if slot in seen:
                break
            seen.add(slot)
            binding = record["binding"]
            prior = protected_identity(binding.get("prior_ref"), binding.get("prior_cdhash"))
            candidates = by_candidate.get(prior, [])
            entry = candidates[0] if len(candidates) == 1 else None
            previous = slot / "previous.app"
            same_baseline = baseline == record.get("prior_schema")
            try:
                if slot == current or (len(keep) < 2 and same_baseline and path_exists(previous)):
                    bundle_location(previous, device)
                    checked_bundle(previous, prior, repo, signing)
                    if prior != installed:
                        keep[prior] = str(previous.relative_to(self.protected_slots))
                    self.retire_protected_bundle(slot, "swap.app", prior, repo, signing, device,
                                                 [str(previous.relative_to(self.protected_slots))])
                elif len(keep) == 2 and same_baseline:
                    for leaf in ("swap.app", "previous.app"):
                        self.retire_protected_bundle(slot, leaf, prior, repo, signing, device, list(keep.values()))
                older = record.get("older_rollback")
                if (isinstance(older, list) and len(older) == 2 and path_exists(self.rollback)
                        and (path_exists(slot / "older-rollback.app") or path_exists(slot / "retiring-older-rollback.app"))):
                    canonical = protected_identity(*older)
                    if bundle_hash(self.rollback) == canonical[1]:
                        checked_bundle(self.rollback, canonical, repo, signing)
                        self.retire_protected_bundle(slot, "older-rollback.app", canonical, repo, signing, device,
                                                     [self.rollback.name])
            except (OSError, RuntimeError, subprocess.SubprocessError, ValueError) as error:
                self.record(f"Protected retention held for {slot.name}: {error}")

    def retire_protected_bundle(self, slot, leaf, identity, repo, signing, device, keepers):
        bundle = slot / leaf
        retiring = slot / f"retiring-{leaf}"
        marker = slot / f"retirement-{leaf}.json"
        prior = private_json(marker)
        if path_exists(retiring):
            location = bundle_location(retiring, device)
            if path_exists(bundle):
                raise RuntimeError(f"Cannot resume retirement of unrecognized bundle: {leaf}")
            require_bundle_idle(retiring, device)
        elif path_exists(bundle):
            location = bundle_location(bundle, device)
            checked_bundle(bundle, identity, repo, signing)
            require_bundle_idle(bundle, device)
        else:
            return
        pinned = {"bundle": list(identity), "location": location}
        if prior is not None and any(prior.get(key) != value for key, value in pinned.items()):
            raise RuntimeError(f"Unable to retire a replaced bundle: {leaf}")
        if not shutil.rmtree.avoids_symlink_attacks:
            raise RuntimeError("Safe protected directory removal is unavailable")
        if path_exists(bundle):
            if prior is None:
                write_json(marker, {**pinned, "keepers": keepers})
            bundle.rename(retiring)
        elif prior is None:
            raise RuntimeError(f"Missing retirement record for {leaf}")
        if location != bundle_location(retiring, device):
            raise RuntimeError(f"Cannot safely remove protected bundle: {leaf}")
        shutil.rmtree(retiring)
        self.record(f"Retired protected bundle {slot.name}/{leaf}")

    def stage_path(self, ref):
        if not SHA.fullmatch(ref):
            raise RuntimeError("Invalid release revision")
        return self.slots / f"candidate-{ref}.app"

    def configure(self, repo, ref, artifact, agents):
        if self.transaction.exists():
            raise RuntimeError("Resolve the current bundle swap before reconfiguring")
        ref = git(repo, "rev-parse", "--verify", f"{ref}^{{commit}}")
        fingerprint = signed(ref, repo)
        digest = verified_release(artifact, ref)
        if verified_release(self.app, ref) != digest:
            raise RuntimeError("The installed app does not match the verified baseline artifact")
        signing = developer_id_profile(artifact)
        previous = read_json(self.receipt) or {}
        if previous.get("signing") and previous["signing"] != signing:
            raise RuntimeError("Configuration would change the enrolled Developer ID identity")
        require_signing(self.app, signing)
        if read_json(self.staged):
            self.discard_stage()
        schema = stored_schemas(artifact)
        git(repo, "update-ref", REF, ref)
        write_json(self.config, {"repo": str(repo), "fingerprint": fingerprint})
        write_json(self.receipt, {"ref": ref, "digest": digest, "schema": schema, "signing": signing})
        atomic_file(self.pending, (ref + "\n").encode())
        self.failed.unlink(missing_ok=True)
        script = self.state / "update-macos.py"
        atomic_file(script, pathlib.Path(__file__).read_bytes())
        agents.mkdir(parents=True, exist_ok=True)
        job = {
            "Label": LABEL,
            "ProgramArguments": ["/usr/bin/python3", str(script), "run"],
            "EnvironmentVariables": {"PATH": "/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"},
            "RunAtLoad": True,
            "WatchPaths": [str(self.pending)],
            "StartInterval": 300,
            "StandardOutPath": str(self.log),
            "StandardErrorPath": str(self.log),
        }
        atomic_file(agents / f"{LABEL}.plist", plistlib.dumps(job))
        self.record(f"Configured baseline {ref}")

    def adopt_developer_id(self, repo, ref, artifact):
        settings, prior = read_json(self.config), read_json(self.receipt)
        if not settings or not prior:
            raise RuntimeError("Configure the installed baseline before adopting Developer ID")
        configured_repo = settings["repo"]
        if git(repo, "rev-parse", "--path-format=absolute", "--git-common-dir") != git(
            configured_repo, "rev-parse", "--path-format=absolute", "--git-common-dir"
        ):
            raise RuntimeError("Use a checkout of the configured repository")
        if running():
            raise RuntimeError("Quit mux and pause its helper before adopting Developer ID")
        journal = read_json(self.transaction)
        if journal:
            self.require_private(self.slots)
            self.reconcile(journal)
            prior = read_json(self.receipt)
        ref = git(repo, "rev-parse", "--verify", "--end-of-options", f"{ref}^{{commit}}")
        if signed(ref, repo) != settings["fingerprint"]:
            raise RuntimeError("Release signer differs from the installed baseline")
        digest = verified_release(artifact, ref)
        signing = developer_id_profile(artifact)
        if not signing:
            raise RuntimeError("Choose a verified Developer ID–signed app")
        if prior.get("signing"):
            if prior["ref"] == ref and prior["digest"] == digest and prior["signing"] == signing:
                if verified_release(self.app, ref) != digest:
                    raise RuntimeError("The installed bundle no longer matches the configured receipt")
                require_signing(self.app, signing)
                atomic_file(self.state / "update-macos.py", pathlib.Path(__file__).read_bytes())
                return
            raise RuntimeError("The updater already has an enrolled Developer ID identity")
        local_signing_environment(signing)
        require_signing(artifact, signing)
        if verified_release(self.app, prior["ref"]) != prior["digest"]:
            raise RuntimeError("The installed bundle no longer matches the configured receipt")
        require_signing(self.app, prior.get("signing"))
        current = git(configured_repo, "rev-parse", "--verify", REF)
        if current != prior["ref"] and current != ref:
            raise RuntimeError("Finish the pending update before adopting Developer ID")
        self.require_compatible_source(repo, prior["ref"], ref)
        self.slots.mkdir(mode=0o700, exist_ok=True)
        self.require_private(self.slots)
        self.discard_stage()
        target = self.stage_path(ref)
        if target.exists():
            raise RuntimeError("An unrecognized candidate occupies the enrollment staging path")
        try:
            command("/usr/bin/ditto", artifact, target)
            if verified_release(target, ref) != digest:
                raise RuntimeError("The copied bundle differs from the verified release")
            require_signing(target, signing)
            schema = stored_schemas(target)
            if schema != prior["schema"]:
                raise RuntimeError("Schema or SQLite dependency change needs the protected manual release")
            if self.rollback.exists():
                bundle_hash(self.rollback)
            if running() or bundle_hash(self.app) != prior["digest"]:
                raise RuntimeError("Quit mux and pause its helper before adopting Developer ID")
            candidate = {"ref": ref, "digest": digest, "schema": schema, "signing": signing}
            write_json(self.staged, candidate)
            atomic_file(self.state / "update-macos.py", pathlib.Path(__file__).read_bytes())
            journal = {"prior": prior, "new": candidate, "enrollment_from": current}
            write_json(self.transaction, journal)
        except BaseException:
            if not self.transaction.exists():
                self.staged.unlink(missing_ok=True)
                if target.exists():
                    shutil.rmtree(target)
            raise
        if running():
            raise RuntimeError("Quit mux and pause its helper before adopting Developer ID")
        exchange(self.app, target)
        self.reconcile(journal)

    def discard_stage(self):
        candidate = read_json(self.staged)
        if candidate:
            self.require_private(self.slots)
            stale = self.stage_path(candidate["ref"])
            if stale.exists():
                if bundle_hash(stale) != candidate["digest"]:
                    raise RuntimeError("Cannot discard an unrecognized staged bundle")
                shutil.rmtree(stale)
            self.staged.unlink()

    def request(self, source, artifact=None):
        settings = read_json(self.config)
        if not settings:
            raise RuntimeError("Configure the installed baseline first")
        repo = settings["repo"]
        if git(source, "rev-parse", "--path-format=absolute", "--git-common-dir") != git(
            repo, "rev-parse", "--path-format=absolute", "--git-common-dir"
        ):
            raise RuntimeError("Promotion must use a checkout of the configured repository")
        if git(source, "status", "--porcelain"):
            raise RuntimeError("Promotion requires a clean reviewed checkout")
        ref = git(source, "rev-parse", "--verify", "HEAD")
        if signed(ref, repo) != settings["fingerprint"]:
            raise RuntimeError("Release signer differs from the installed baseline")
        old = git(repo, "rev-parse", "--verify", REF)
        if command("/usr/bin/git", "-C", repo, "merge-base", "--is-ancestor", old, ref, check=False).returncode:
            raise RuntimeError("The reviewed release must descend from the current release ref")
        created_stage = artifact is not None and self.stage_reviewed_bundle(repo, ref, artifact)
        try:
            git(repo, "update-ref", REF, ref, old)
        except subprocess.CalledProcessError:
            if created_stage and git(repo, "rev-parse", "--verify", REF) != ref:
                self.discard_stage()
            raise
        self.failed.unlink(missing_ok=True)
        atomic_file(self.pending, (ref + "\n").encode())
        self.record(f"Requested reviewed release {ref}")

    def stage_reviewed_bundle(self, repo, ref, artifact):
        if self._update_lock is None or path_exists(self.transaction):
            raise RuntimeError("Staging needs the updater lock and no bundle swap in progress")
        installed = private_json(self.receipt)
        if installed is None:
            raise RuntimeError("Staging needs a verified installed baseline")
        self.require_compatible_source(repo, installed["ref"], ref)
        if verified_release(self.app, installed["ref"]) != installed["digest"]:
            raise RuntimeError("The installed app differs from its verified baseline")
        signing = installed.get("signing")
        require_signing(self.app, signing)
        digest = verified_release(artifact, ref)
        require_signing(artifact, signing)
        if installed["ref"] == ref:
            if installed["digest"] != digest:
                raise RuntimeError("The installed revision already has a different verified bundle")
            return False

        self.slots.mkdir(mode=0o700, exist_ok=True)
        self.require_private(self.slots)
        target = self.stage_path(ref)
        candidate = {"ref": ref, "digest": digest, "schema": installed["schema"], "signing": signing}
        staged = private_json(self.staged)
        if staged is not None:
            if staged != candidate or verified_release(target, ref) != digest:
                raise RuntimeError("A different verified bundle is already staged")
            require_signing(target, signing)
            return False
        if path_exists(target):
            raise RuntimeError("An unrecognized bundle occupies the staging path")
        try:
            command("/usr/bin/ditto", artifact, target)
            if verified_release(target, ref) != digest:
                raise RuntimeError("The copied bundle differs from the verified release")
            require_signing(target, signing)
            if stored_schemas(target) != candidate["schema"]:
                raise RuntimeError("SQLite dependency or probed database schema changed; protected manual release required")
            write_json(self.staged, candidate)
        except BaseException:
            if path_exists(target):
                shutil.rmtree(target)
            raise
        return True

    def reconcile_protected_install(self, repo, receipt_path):
        if (self._update_lock is None or self.protected_slots == self.slots or
                any(path_exists(path) for path in (self.transaction, self.staged))):
            raise RuntimeError("Protected reconciliation needs the updater lock and an idle ordinary swap")
        settings = private_json(self.config)
        installed = private_json(self.receipt)
        if settings is None or installed is None or pathlib.Path(settings["repo"]).resolve() != repo:
            raise RuntimeError("Protected reconciliation needs the configured primary checkout and baseline")
        runs = self.protected_slots.parent.parent / "runs"
        if (receipt_path.name != "verified-installed.json" or receipt_path.parent.parent != runs or
                receipt_path.resolve() != receipt_path):
            raise RuntimeError("Use the verified terminal receipt from the coordinated run")
        self.require_private(receipt_path.parent)
        terminal = private_json(receipt_path)
        if terminal is None or not all(terminal.get(key) is True for key in PROTECTED_SUCCESS):
            raise RuntimeError("The protected install has no successful terminal receipt")
        ref, digest = protected_identity(terminal.get("ref"), terminal.get("cdhash"))
        slot = pathlib.Path(terminal["protected_pair"])
        binding, custody = self.protected_slot(slot)
        completed = private_json(slot / PROTECTED_RECEIPT)
        if (completed is None or type(completed.get("version")) is not int or completed["version"] != 1 or
                completed.get("binding") != binding or completed.get("cold_custody") != custody or
                (ref, digest) != (binding.get("candidate_ref"), binding.get("candidate_cdhash"))):
            raise RuntimeError("The terminal receipt does not match the completed protected pair")
        if not all(type(record.get(key)) is int and record[key] > 0
                   for record in (binding, terminal) for key in ("store", "graph")):
            raise RuntimeError("Protected reconciliation requires verified Store and Graph versions")
        prior_ref, prior_digest = protected_identity(binding.get("prior_ref"), binding.get("prior_cdhash"))
        for revision in {installed["ref"], prior_ref, ref}:
            if signed(revision, repo) != settings["fingerprint"]:
                raise RuntimeError("The completed Mac release has a different Git signer")
        requested = git(repo, "rev-parse", "--verify", REF)
        if requested not in (installed["ref"], ref):
            raise RuntimeError("Finish the pending ordinary Mac release before reconciling")
        ancestry = [(prior_ref, ref)]
        if installed["ref"] != ref:
            ancestry.append((installed["ref"], prior_ref))
        for before, after in ancestry:
            if command("/usr/bin/git", "-C", repo, "merge-base", "--is-ancestor", before, after,
                       check=False).returncode:
                raise RuntimeError("The completed install does not descend from the enrolled release")

        signing = installed.get("signing")
        previous = slot / "previous.app"
        bundle_location(previous, self.protected_device())
        for app, revision, expected in ((previous, prior_ref, prior_digest), (self.app, ref, digest)):
            if verified_release(app, revision) != expected:
                raise RuntimeError("The installed app or protected predecessor changed")
            require_signing(app, signing)
        if stored_schemas(previous) != protected_schema(completed.get("prior_schema"), binding):
            raise RuntimeError("The protected predecessor schema or SQLite dependencies changed")
        schema = protected_schema(stored_schemas(self.app), terminal)
        baseline = {"ref": ref, "digest": digest, "schema": schema, "signing": signing}
        if (installed["ref"] == ref and installed != baseline) or bundle_hash(self.app) != digest:
            raise RuntimeError("The installed app differs from the verified protected baseline")

        if requested != ref:
            git(repo, "update-ref", REF, ref, requested)
        write_json(self.receipt, baseline)
        atomic_file(self.pending, (ref + "\n").encode())
        self.failed.unlink(missing_ok=True)
        self.record(f"Reconciled completed protected release {ref}")

    @staticmethod
    def require_compatible_source(repo, prior, ref):
        ancestry = command("/usr/bin/git", "-C", repo, "merge-base", "--is-ancestor", prior, ref, check=False)
        if ancestry.returncode != 0:
            raise RuntimeError("The local release must descend from the installed release")
        def schema_objects(revision):
            for root in ("out", "deliverable"):
                probe = command("/usr/bin/git", "-C", repo, "cat-file", "-e",
                                f"{revision}:{root}/scripts/build-macos.sh", check=False)
                if probe.returncode == 0:
                    return [git(repo, "rev-parse", "--verify", f"{revision}:{root}/{path}") for path in MIGRATIONS]
            raise RuntimeError("Cannot identify source layout for migration checks")

        if schema_objects(prior) != schema_objects(ref):
            raise RuntimeError("Migration definition change requires protected manual release and rebaseline")

    def build(self, repo, ref, target, signing):
        self.record(f"Building {ref}")
        with tempfile.TemporaryDirectory(prefix="mux-desktop-build-") as directory, self.log.open("a") as log:
            checkout = pathlib.Path(directory) / "source"
            git(repo, "worktree", "add", "--detach", str(checkout), ref)
            try:
                source = next((checkout / root for root in ("out", "deliverable")
                               if (checkout / root / "scripts/build-macos.sh").is_file()), None)
                if source is None:
                    raise RuntimeError("Cannot identify source layout for the local build")
                command(source / "scripts/build-macos.sh", cwd=checkout, capture=False, log=log)
                app = source / BUNDLE
                if signing:
                    signer = source / "scripts/sign-macos-developer-id.sh"
                    if not signer.is_file():
                        raise RuntimeError("This release lacks the Developer ID signing script")
                    command(signer, app, cwd=checkout, capture=False, log=log, env=local_signing_environment(signing))
                require_signing(app, signing)
                command("/usr/bin/python3", source / "scripts/smoke-macos.py", app, capture=False, log=log)
                digest = verified_release(app, ref)
                command("/usr/bin/ditto", app, target)
                if bundle_hash(target) != digest:
                    raise RuntimeError("Staged bundle differs from the verified build")
                return digest
            finally:
                # This worktree is private scratch. Generated files are ignored.
                git(repo, "worktree", "remove", "--force", str(checkout))

    def reconcile(self, journal):
        prior, new = journal["prior"], journal["new"]
        target = self.stage_path(new["ref"])
        installed = bundle_hash(self.app)
        if installed == prior["digest"] and target.exists() and bundle_hash(target) == new["digest"]:
            # Enrollment is explicit. A regular update may retry its verified stage.
            if "enrollment_from" in journal:
                self.discard_stage()
            self.transaction.unlink()
            return
        if installed != new["digest"]:
            raise RuntimeError("An unfinished update needs operator review before another swap")
        if not self.rollback.exists() or bundle_hash(self.rollback) != prior["digest"]:
            if not target.exists() or bundle_hash(target) != prior["digest"]:
                raise RuntimeError("Cannot locate the previous verified app after the swap")
            if self.rollback.exists():
                exchange(target, self.rollback)
            else:
                target.rename(self.rollback)
        if "enrollment_from" in journal:
            repo = read_json(self.config)["repo"]
            current = git(repo, "rev-parse", "--verify", REF)
            if current != new["ref"]:
                if current != journal["enrollment_from"]:
                    raise RuntimeError("Release ref changed during Developer ID enrollment")
                git(repo, "update-ref", REF, new["ref"], current)
            atomic_file(self.pending, (new["ref"] + "\n").encode())
            self.failed.unlink(missing_ok=True)
        write_json(self.receipt, new)
        self.staged.unlink(missing_ok=True)
        if target.exists():
            shutil.rmtree(target)
        self.transaction.unlink()
        self.record(f"Installed {new['ref']}; previous bundle retained at {self.rollback}")

    def run(self):
        settings, installed = read_json(self.config), read_json(self.receipt)
        if not settings or not installed or not self.pending.exists():
            return
        journal = read_json(self.transaction)
        if journal:
            self.require_private(self.slots)
            self.reconcile(journal)
            installed = read_json(self.receipt)
        repo = settings["repo"]
        # The ref is authoritative. The request file only wakes launchd, so a crash
        # between updating the ref and touching the file doesn't lose a promotion.
        ref = git(repo, "rev-parse", "--verify", REF)
        if ref == installed["ref"] or (read_json(self.failed) or {}).get("ref") == ref:
            return
        try:
            target = self.stage_path(ref)
            candidate = read_json(self.staged)
            if candidate and candidate["ref"] == ref and running():
                # The staged release waits for mux to exit. Everything below runs again before the swap.
                return
            if signed(ref, repo) != settings["fingerprint"]:
                raise RuntimeError("The local release ref does not match the approved signer")
            self.require_compatible_source(repo, installed["ref"], ref)
            if bundle_hash(self.app) != installed["digest"]:
                raise RuntimeError("The installed bundle changed outside the updater")
            signing = installed.get("signing")
            require_signing(self.app, signing)
            self.slots.mkdir(mode=0o700, exist_ok=True)
            self.require_private(self.slots)
            if candidate and candidate["ref"] != ref:
                self.discard_stage()
                candidate = None
            if not candidate:
                # A partial copy from a failed attempt is private updater scratch.
                if target.exists():
                    shutil.rmtree(target)
                digest = self.build(repo, ref, target, signing)
                candidate = {"ref": ref, "digest": digest, "schema": stored_schemas(target), "signing": signing}
                write_json(self.staged, candidate)
            if candidate.get("signing") != signing:
                raise RuntimeError("The staged signing identity differs from the installed baseline")
            if candidate["schema"] != installed["schema"]:
                raise RuntimeError("SQLite dependency or probed database schema changed; protected manual release required")
            if running():
                return
            if bundle_hash(target) != candidate["digest"]:
                raise RuntimeError("The staged bundle changed after verification")
            require_signing(target, signing)
            if bundle_hash(self.app) != installed["digest"]:
                raise RuntimeError("The installed bundle changed while the candidate was building")
            if self.rollback.exists():
                bundle_hash(self.rollback)
            journal = {"prior": installed, "new": candidate}
            write_json(self.transaction, journal)
            if running():
                self.transaction.unlink()
                return
            exchange(self.app, target)
            self.reconcile(journal)
        except (OSError, RuntimeError, subprocess.SubprocessError, sqlite3.Error, ValueError) as error:
            if not self.transaction.exists():
                write_json(self.failed, {"ref": ref})
            self.record(f"Release {ref} held: {error}")


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="action", required=True)
    setup = sub.add_parser("configure")
    setup.add_argument("revision")
    setup.add_argument("artifact", type=pathlib.Path)
    adopt = sub.add_parser("adopt-developer-id")
    adopt.add_argument("revision")
    adopt.add_argument("artifact", type=pathlib.Path)
    request = sub.add_parser("request")
    request.add_argument("--staged-bundle", type=pathlib.Path)
    reconcile = sub.add_parser("reconcile-protected")
    reconcile.add_argument("receipt", type=pathlib.Path)
    sub.add_parser("run")
    args = parser.parse_args()
    os.umask(0o077)
    home = pathlib.Path.home()
    state = home / "Library/Application Support/mux-desktop-updater"
    app = pathlib.Path("/Applications/mux.app")
    updater = Updater(state, app)
    try:
        if args.action == "reconcile-protected":
            repo = pathlib.Path(git(pathlib.Path.cwd(), "rev-parse", "--show-toplevel"))
            updater = Updater.for_coordinated_install(state, app, repo)
        with updater.locked():
            if args.action == "run":
                updater.run()
            elif args.action == "reconcile-protected":
                updater.reconcile_protected_install(repo, args.receipt.absolute())
            else:
                repo = pathlib.Path(git(pathlib.Path.cwd(), "rev-parse", "--show-toplevel"))
                if args.action == "configure":
                    updater.configure(repo, args.revision, args.artifact.resolve(), home / "Library/LaunchAgents")
                elif args.action == "adopt-developer-id":
                    updater.adopt_developer_id(repo, args.revision, args.artifact.resolve())
                else:
                    updater.request(repo, args.staged_bundle)
    except BlockingIOError:
        if args.action != "run":
            parser.exit(1, "A local update is in progress. Retry after it finishes.\n")
    except (OSError, RuntimeError, subprocess.SubprocessError, sqlite3.Error, ValueError) as error:
        parser.exit(1, f"mux update: {error}\n")


if __name__ == "__main__":
    main()
