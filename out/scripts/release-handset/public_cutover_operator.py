"""Verify exact release evidence and opt in to an enrolled public Android cutover."""

import argparse
from dataclasses import dataclass
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import sys
import time

from public_cutover import (
    DIRECT_SIGNER, PACKAGE, Artifact, Compatibility, CutoverError, Notice, Plan, Target,
    hex_id, invalid_constant, positive, require, unique_fields,
)
from public_cutover_adb import SealedCompatibility, bounded_run, checked_file, make_public_cutover, route_fingerprint


REVISION = re.compile(r"[0-9a-f]{40}")
FINGERPRINT = re.compile(r"[0-9A-F]{40}|[0-9A-F]{64}")
VERSION = re.compile(r"[0-9]+\.[0-9]+\.[0-9]+")
P256_SPKI = bytes.fromhex("3059301306072a8648ce3d020106082a8648ce3d03010703420004")
MIGRATION_INPUTS = (
    "out/core/store/schema.go", "out/core/graph/schema.go", "out/core/go.mod", "out/core/go.sum",
    "out/deps.lock", "out/core/localmx", "out/core/networks", "out/scripts/build-core-android.sh",
    "out/scripts/build-all.sh",
)


def matches(pattern, value):
    return isinstance(value, str) and pattern.fullmatch(value) is not None


def fields(value, expected):
    require(type(value) is dict and value.keys() == set(expected.split()), "Invalid selection fields")
    return value


def value_path(value):
    require(isinstance(value, str) and "\0" not in value, "Expected an absolute local path")
    path = Path(value)
    require(path.is_absolute() and path.resolve() == path, "Expected a canonical absolute local path")
    return path


def decode_json(data):
    try:
        record = json.loads(data.decode("utf-8"), object_pairs_hook=unique_fields, parse_constant=invalid_constant)
    except (UnicodeError, ValueError, RecursionError) as error:
        raise CutoverError("Invalid selection or release receipt JSON") from error
    require(type(record) is dict, "Expected a selection or release receipt object")
    return record


@dataclass(frozen=True)
class Seal:
    path: Path
    digest: str

    @classmethod
    def parse(cls, entry):
        fields(entry, "path sha256")
        require(hex_id(entry["sha256"]), "An independent evidence SHA-256 is required")
        return cls(value_path(entry["path"]), entry["sha256"])

    def read(self, maximum, *, owner_only=False):
        def read(source, size):
            require(size <= maximum, "Release evidence exceeded its size limit")
            if owner_only:
                info = os.fstat(source.fileno())
                require(info.st_uid == os.getuid() and info.st_mode & 0o077 == 0 and info.st_nlink == 1,
                        "Release lease is not an owner-only file")
            data = source.read(size+1)
            require(len(data) == size and hashlib.sha256(data).hexdigest() == self.digest, "Release evidence changed")
            return data
        return checked_file(self.path, self.digest, read)

    def record(self):
        return decode_json(self.read(256*1024))


@dataclass(frozen=True)
class PackageProof:
    artifact: Artifact
    path: Path
    ref: str
    tree: str

    @classmethod
    def checked(cls, receipt):
        require(matches(REVISION, receipt.get("signed_ref")) and matches(REVISION, receipt.get("tree"))
                and matches(REVISION, receipt.get("public_signed_ref"))
                and hex_id(receipt.get("reviewed_source_sha256"))
                and matches(VERSION, receipt.get("version_name")) and positive(receipt.get("version_code"))
                and hex_id(receipt.get("apk_sha256")) and receipt.get("android_signing_cert_sha256") == DIRECT_SIGNER
                and receipt.get("non_debuggable") is True and receipt.get("verify_payload_identity") is True
                and receipt.get("verified_16k_zip_alignment") is True and positive(receipt.get("apk_bytes")),
                "Exact verified public Direct stage receipt is required")
        path = value_path(receipt.get("android_signed_apk"))
        artifact = Artifact(PACKAGE, receipt["version_name"], receipt["version_code"], receipt["apk_sha256"],
                            DIRECT_SIGNER, False)
        require(checked_file(path, artifact.sha256, lambda _source, size: size) == receipt["apk_bytes"],
                "Public Direct APK size does not match the verified stage")
        return cls(artifact, path, receipt["signed_ref"], receipt["tree"])


def verify_git(repository, signer, incumbent, candidate, run):
    def git(*args):
        result = run(("/usr/bin/git", "--no-replace-objects", "-C", str(repository), *args), timeout=20, limit=128*1024)
        require(result.returncode == 0, "Exact signed release lineage or migration inputs failed verification")
        return result.stdout.strip()
    for stage in (incumbent, candidate):
        expected = f"{stage.ref} {stage.tree} G {signer}".encode("ascii")
        require(git("show", "-s", "--format=%H %T %G? %GF", stage.ref) == expected,
                "Source revision, tree or good release signature differs from the sealed stage")
    git("merge-base", "--is-ancestor", incumbent.ref, candidate.ref)
    git("merge-base", "--is-ancestor", candidate.ref, "refs/heads/main")
    require(git("diff", "--name-only", incumbent.ref, candidate.ref, "--", *MIGRATION_INPUTS) == b"",
            "Managed update requires unchanged Store, Graph, SQLite and connector migration inputs")


def schema_pair(receipt, incumbent, candidate):
    require(receipt.get("ref") == candidate.ref and receipt.get("tree") == candidate.tree
            and receipt.get("predecessor") == incumbent.ref and receipt.get("same_schema_and_sqlite") is True
            and receipt.get("synthetic_only") is True and receipt.get("connectors_started") is False
            and receipt.get("live_snapshots") is False and receipt.get("sqlite_fts5_verified") is True
            and matches(VERSION, receipt.get("sqlite_version"))
            and all(hex_id(receipt.get(field)) for field in (
                "current_driver_sha256", "current_driver_buildinfo_sha256", "driver_source_sha256",
                "predecessor_driver_sha256", "predecessor_proof_sha256")),
            "Exact predecessor-bound offline equivalence proof is required")
    versions = []
    for component in ("store", "graph"):
        fingerprint = receipt.get(component + "_schema")
        require(type(fingerprint) is dict and positive(fingerprint.get("rows")) and hex_id(fingerprint.get("sha256")),
                "Offline schema fingerprints are missing")
        sequence = receipt.get(component + "_path")
        require(type(sequence) is list and len(sequence) == 3 and all(positive(value) for value in sequence)
                and sequence == [sequence[0]] * 3, "Ordinary schema proof requires unchanged first and repeat runs")
        versions.append(sequence[0])
    return tuple(versions)


@dataclass(frozen=True)
class Lease:
    slots: Path
    slot: Seal
    handset: Seal
    pid: int

    @classmethod
    def parse(cls, record):
        fields(record, "slots slot handset pid")
        slots = value_path(record["slots"])
        slot, handset = Seal.parse(record["slot"]), Seal.parse(record["handset"])
        require(slots.name == "gradle-slots" and slot.path.parent == slots and slot.path.name.endswith(".android.slot")
                and handset.path.name == "mux-handset-readonly-sole.lock" and positive(record["pid"], 2**31-1),
                "Expected the existing Android packaging and handset leases")
        return cls(slots, slot, handset, record["pid"])

    def verify(self):
        require(self.pid in (os.getpid(), os.getppid()), "Run from the live release lease owner")
        owner = os.getuid()
        require(self.slots.is_dir() and self.slots.stat().st_uid == owner and self.slots.stat().st_mode & 0o022 == 0
                and {path.name for path in self.slots.iterdir()} == {"README.md", self.slot.path.name},
                "The exact Android owner must hold the only packaging lease")
        for seal in (self.slot, self.handset):
            data = seal.read(4096, owner_only=True)
            require(re.findall(rb"(?<!\S)PID=([0-9]+)(?!\S)", data) == [str(self.pid).encode("ascii")],
                    "Release lease holder changed")
        return True


@dataclass(frozen=True)
class Selection:
    plan: Plan
    serial: str
    enrolled_key_sha256: str
    incumbent: PackageProof
    candidate: PackageProof
    schema: Seal
    tools: dict
    lease: Lease

    def compatibility(self, plan, evidence):
        require(plan == self.plan and schema_pair(decode_json(evidence), self.incumbent, self.candidate)
                == (plan.store, plan.graph), "Offline equivalence does not match the exact release selection")
        return Compatibility(plan, True, True, True, True)


def verify_selection(path, digest, *, run=bounded_run):
    selection = Seal.parse({"path": str(path), "sha256": digest}).record()
    fields(selection, "repository source_signer incumbent candidate schema target tools lease")
    repository, signer = value_path(selection["repository"]), selection["source_signer"]
    require(matches(FINGERPRINT, signer), "An independently approved source signing fingerprint is required")
    incumbent = PackageProof.checked(Seal.parse(selection["incumbent"]).record())
    candidate = PackageProof.checked(Seal.parse(selection["candidate"]).record())
    require(candidate.artifact.code > incumbent.artifact.code and candidate.artifact.sha256 != incumbent.artifact.sha256,
            "Managed update requires a distinct, strictly newer public APK")
    verify_git(repository, signer, incumbent, candidate, run)
    schema = Seal.parse(selection["schema"])
    store, graph = schema_pair(schema.record(), incumbent, candidate)
    target = fields(selection["target"], "serial hardware_serial user enrollment public_key_sha256")
    require(hex_id(target["enrollment"]) and hex_id(target["public_key_sha256"]),
            "The device enrollment and enrolled key fingerprint must be recorded independently")
    route = route_fingerprint(target["serial"], target["hardware_serial"], target["user"])
    plan = Plan(Target(route, target["user"], target["enrollment"]), incumbent.artifact, candidate.artifact, store, graph)
    sdk = fields(selection["tools"], "adb aapt2 apksigner")
    return Selection(plan, target["serial"], target["public_key_sha256"], incumbent, candidate, schema,
                     {name: value_path(path) for name, path in sdk.items()}, Lease.parse(selection["lease"]))


def validate_public_key(public_der, expected_sha):
    require(type(public_der) is bytes and len(public_der) == 91 and public_der.startswith(P256_SPKI)
            and hashlib.sha256(public_der).hexdigest() == expected_sha,
            "Host signer does not match the enrolled P-256 public key")


class OpenSSLKey:
    """Explicit PKCS#8/EC PEM under the release operator's custody."""

    def __init__(self, path):
        self.path = value_path(str(path))

    def _run(self, args, *, stream=None):
        parent = self.path.parent.stat()
        require(parent.st_uid == os.getuid() and parent.st_mode & 0o022 == 0,
                "Managed signing key directory must be owner-controlled")
        with os.fdopen(os.open(self.path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK), "rb") as key:
            info = os.fstat(key.fileno())
            require(stat.S_ISREG(info.st_mode) and info.st_uid == os.getuid() and info.st_nlink == 1
                    and info.st_mode & 0o077 == 0 and 0 < info.st_size <= 16384,
                    "Managed signing key must be an owner-only regular file")
            path = f"/dev/fd/{key.fileno()}"
            argv = ("/usr/bin/openssl", *(path if arg is None else arg for arg in args))
            result = bounded_run(argv, timeout=5, limit=16*1024, stream=stream, pass_fds=(key.fileno(),))
            require(result.returncode == 0 and not result.stderr.strip(), "Managed host signing failed")
            current = self.path.lstat()
            require(os.path.samestat(current, info) and current.st_ctime_ns == info.st_ctime_ns,
                    "Managed signing key changed")
            return result.stdout

    def public_der(self):
        return self._run(("pkey", "-in", None, "-passin", "pass:", "-pubout", "-outform", "DER"))

    def sign(self, payload):
        # The payload contains only request bindings. The pipe never carries the private key.
        require(type(payload) is bytes and 0 < len(payload) <= 1024, "Managed signing payload is invalid")
        read_fd, write_fd = os.pipe()
        with os.fdopen(read_fd, "rb") as source:
            with os.fdopen(write_fd, "wb") as sink:
                sink.write(payload)
            return self._run(("dgst", "-sha256", "-sign", None, "-passin", "pass:"), stream=source)


def apply_selection(selection, *, sign, public_der, acknowledge, wall=time.time, factory=make_public_cutover):
    validate_public_key(public_der, selection.enrolled_key_sha256)
    selection.lease.verify()
    cutover = factory(selection.plan, sign=sign, wall=wall, opted_in=True, serial=selection.serial,
                      rollback=selection.incumbent.path, candidate=selection.candidate.path,
                      lease=lambda target: target == selection.plan.target and selection.lease.verify(),
                      compatibility=SealedCompatibility(selection.schema.path, selection.schema.digest,
                                                        selection.compatibility),
                      **selection.tools)
    prepared = cutover.preflight()
    candidate = selection.plan.candidate
    token = f"notified {candidate.code} {candidate.sha256} {prepared.operation}"
    require(acknowledge(candidate, token) == token, "Exact owner restart notice was not acknowledged")
    return cutover.apply(prepared, Notice(prepared.operation, candidate.code, candidate.sha256, wall()))


def terminal_acknowledgment(candidate, token):
    print(f"Tell the owner that Mux {candidate.version}, code {candidate.code}, will restart on Android.")
    return input(f"After delivering the notice, enter: {token}\n> ")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("selection", type=Path)
    parser.add_argument("sha256")
    parser.add_argument("--apply", action="store_true")
    parser.add_argument("--private-key", type=Path)
    args = parser.parse_args()
    require(args.apply == (args.private_key is not None), "An explicit --apply and --private-key are required together")
    selection = verify_selection(args.selection, args.sha256)
    candidate = selection.plan.candidate
    if args.apply:
        require(sys.stdin.isatty() and sys.stdout.isatty(), "Interactive owner restart notice is required")
        selection.lease.verify()
        key = OpenSSLKey(args.private_key)
        ready = apply_selection(selection, sign=key.sign, public_der=key.public_der(),
                                acknowledge=terminal_acknowledgment)
        print(json.dumps({"status": "verified", "version": candidate.version, "version_code": candidate.code,
                          "apk_sha256": candidate.sha256, "signed_ref": selection.candidate.ref,
                          "store": ready.store, "graph": ready.graph, "connected_bridges": ready.connected_bridges,
                          "connected_mail": ready.connected_mail}, sort_keys=True))
    else:
        print(f"Local release evidence verified for Mux {candidate.version}, code {candidate.code}, APK {candidate.sha256}")


if __name__ == "__main__":
    try:
        main()
    except (CutoverError, OSError, EOFError, TimeoutError) as error:
        message = str(error) if isinstance(error, CutoverError) else "Required local evidence or command unavailable"
        sys.exit(message)
