#!/usr/bin/env python3
"""Check or explicitly refresh the embedded copy of the docs-owned prompts."""

import argparse
from pathlib import Path
import re
import sys

AUTHORITY = "prompts"
MIRROR = "out/core/prompts/templates"
SUFFIX = ".mustache"
LEGACY_ENTRY_GROUPS = ("requests/", "responses/", "includes/")
REQUEST = re.compile(r"request(?:-[a-z0-9-]+)?\.mustache")
INCLUDE = re.compile(rb"{{>\s*([^\s}]+)\s*}}")


def files(directory):
    if directory.is_symlink():
        raise ValueError(f"Prompt directory is a symlink: {directory}")
    result = {}
    for path in sorted(directory.rglob("*")):
        if path.is_symlink():
            raise ValueError(f"Prompt path is a symlink: {path}")
        if path.is_file() and path.suffix == SUFFIX:
            result[path.relative_to(directory).as_posix()] = path.read_bytes()
    return result


def validate_layout(authority):
    partials = {}
    owners = {}
    for name in authority:
        if name.startswith("includes/"):
            owners[name] = None
            partials[name] = None
            continue
        if name.startswith("tool-runtime/"):
            owner, entry = name.split("/", 1)
        else:
            parts = name.split("/", 2)
            if len(parts) != 3 or parts[0] in ("requests", "responses"):
                raise ValueError(f"Prompt must be in a request folder: {name}")
            owner, entry = "/".join(parts[:2]), parts[2]
            if owner + "/request.mustache" not in authority:
                raise ValueError(f"Prompt folder needs a request.mustache: {name}")
        owners[name] = owner
        if entry.startswith("includes/"):
            partials[name] = owner
        elif not entry.startswith("responses/") and not (
            owner != "tool-runtime" and REQUEST.fullmatch(entry)
        ):
            raise ValueError(f"Prompt must be a request, include or response: {name}")

    for name, content in authority.items():
        for match in INCLUDE.finditer(content):
            partial = match[1].decode("utf-8")
            if partial not in partials or partials[partial] not in (None, owners[name]):
                raise ValueError(f"Invalid prompt include in {name}: {partial}")


def validate_legacy_layout(authority):
    for name, content in authority.items():
        if not name.startswith(LEGACY_ENTRY_GROUPS):
            raise ValueError(f"Prompt must be under requests/, responses/, or includes/: {name}")
        for match in INCLUDE.finditer(content):
            partial = match[1].decode("utf-8")
            if not partial.startswith("includes/") or partial not in authority:
                raise ValueError(f"Invalid prompt include in {name}: {partial}")


def differences(authority, mirror):
    return [
        *(f"missing from mirror: {name}" for name in sorted(authority.keys() - mirror.keys())),
        *(f"extra in mirror: {name}" for name in sorted(mirror.keys() - authority.keys())),
        *(f"changed: {name}" for name in sorted(authority.keys() & mirror.keys()) if authority[name] != mirror[name]),
    ]


def check_archive(archive):
    def archived(directory):
        prefix = directory + "/"
        return {
            name[len(prefix):]: archive.read(name)
            for name in archive.namelist()
            if name.startswith(prefix) and name.endswith(SUFFIX)
        }

    # Historical source snapshots predate both trees.
    authority, mirror = archived(AUTHORITY), archived(MIRROR)
    if authority or mirror:
        changes = differences(authority, mirror)
        if changes:
            raise ValueError("Archived prompt mirror is out of date:\n" + "\n".join(changes))
        if any(name.startswith(("requests/", "responses/")) for name in authority):
            validate_legacy_layout(authority)
        elif any(name.endswith("/request.mustache") or name.startswith("tool-runtime/") for name in authority):
            validate_layout(authority)


def sync(root, write=False):
    authority = files(root / AUTHORITY)
    if not authority:
        raise ValueError(f"No {SUFFIX} sources under {AUTHORITY}/")
    validate_layout(authority)
    destination = root / MIRROR
    mirror = files(destination)
    if not write:
        changes = differences(authority, mirror)
        if changes:
            raise ValueError("Prompt mirror is out of date:\n" + "\n".join(changes)
                             + "\nRun python3 out/scripts/sync-prompts.py --write")
        return
    for name, data in authority.items():
        if mirror.get(name) != data:
            target = destination / name
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(data)
    for name in mirror.keys() - authority.keys():
        (destination / name).unlink()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--check", action="store_true", help="fail on drift without changing files")
    mode.add_argument("--write", action="store_true", help="update only generated .mustache copies")
    args = parser.parse_args()
    try:
        sync(Path(__file__).resolve().parents[2], write=args.write)
    except (ValueError, OSError) as error:
        print(error, file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
