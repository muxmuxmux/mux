"""Retire completed local release output around the existing guarded operator."""

from contextlib import contextmanager
import gzip
import hashlib
from itertools import chain
import json
import os
from pathlib import Path
import re
import selectors
import shutil
import signal
import stat
import subprocess
import tarfile
import time


DIRECTORIES = {
    *(Path(f"out/app/{module}/build/{leaf}")
      for module in ("android", "shared", "desktop")
      for leaf in ("intermediates", "classes", "kotlin", "tmp")),
    Path("out/app/desktop/build/compose/tmp"),
    Path("out/build/core-android"),
    Path("out/build/macos"),
}
APK_DIRECTORY = Path("out/build/release-ops/artifacts")
TEMPFAIL = os.EX_TEMPFAIL
RELEASE_ROOT = Path("out/build/mux-coordinator")


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def git(directory, *args):
    return subprocess.check_output(["git", "-C", directory, *args], text=True,
                                   stderr=subprocess.DEVNULL).strip()


def read_json(path):
    if path.resolve(strict=True) != path or not path.is_file():
        raise ValueError("Unrecognized receipt path")
    return json.loads(path.read_text())


def write_receipt(path, record):
    with path.open("x") as stream:
        json.dump(record, stream, indent=2)
        stream.write("\n")
        stream.flush()
        os.fsync(stream.fileno())


def storage_usage(primary):
    """Count allocated blocks for each owner root, separately from physical free space."""
    root = primary / RELEASE_ROOT
    device = primary.stat().st_dev
    sizes = dict.fromkeys(("scratch", "runs", "recovery"), 0)
    paths = []
    for name in sizes:
        path = root / name
        if os.path.lexists(path):
            sizes[name] = None
            try:
                if on_volume(path, device, directory=True):
                    paths.append(path)
            except OSError:
                pass
    if paths:
        try:
            result = subprocess.run(["du", "-k", "-s", "-x", *paths],
                                    capture_output=True, text=True, timeout=10)
            for line in result.stdout.splitlines():
                if "\t" not in line:
                    continue
                blocks, location = line.split("\t", 1)
                path = Path(location)
                if result.returncode == 0 and blocks.isdigit() and path in paths:
                    sizes[path.name] = int(blocks) * 1024
        except (OSError, subprocess.TimeoutExpired):
            pass
    return sizes


def storage_report(args):
    primary = args.primary.resolve(strict=True)
    print(json.dumps(dict(event="local-release-storage", allocated_bytes=storage_usage(primary),
                          physical_free_bytes=shutil.disk_usage(primary).free)), flush=True)


def on_volume(path, device, *, directory=False):
    entry = path.lstat()
    kind = stat.S_ISDIR if directory else stat.S_ISREG
    return (path.resolve(strict=True) == path and entry.st_dev == device and entry.st_uid == os.getuid()
            and kind(entry.st_mode))


def check_tree(path, device):
    # Check nested mount points before recursing or invoking rmtree.
    with os.scandir(path) as entries:
        for entry in entries:
            info = entry.stat(follow_symlinks=False)
            if info.st_dev != device:
                return False
            if stat.S_ISDIR(info.st_mode):
                if not check_tree(entry.path, device):
                    return False
            elif not stat.S_ISREG(info.st_mode):
                return False
    return True


def no_handles(path):
    command = ["lsof", "-nP", "-Fn"]
    if path.is_dir():
        command.append("+D")
    result = subprocess.run([*command, path], capture_output=True, timeout=30)
    return result.returncode == 1 and not result.stdout and not result.stderr


def safe_copy(path, base, device, *, directory=False):
    return path.is_absolute() and path.is_relative_to(base) and path != base and on_volume(
        path, device, directory=directory)


def protected_stage(run, manifest, runs, device):
    stage = read_json(run / "verified-stage.json")
    installed_path = run / "verified-installed.json"
    installed = read_json(installed_path) if os.path.lexists(installed_path) else None
    if stage["ref"] != manifest["ref"] or (installed is not None and installed["ref"] != manifest["ref"]):
        raise ValueError("Stage or installation refers to a different revision")
    if manifest["platform"] == "Android development":
        apk = Path(stage["apk"])
        rollback = Path(stage["rollback_apk"])
        proofs = (Path(stage["schemaProof"]), Path(stage["nativeElfProof"]))
        if (not safe_copy(apk, run / "staged", device)
                or not safe_copy(rollback, runs, device)
                or not all(safe_copy(proof, runs.parent, device) for proof in proofs)
                or apk == rollback or digest(apk) != stage["sha256"]
                or digest(rollback) != stage["rollbackSha256"]):
            raise ValueError("Retained Android package custody differs")
        if installed is not None and (
                installed["apk_sha256"] != stage["sha256"]
                or installed["visible_version"] != stage["version"]
                or installed["version_code"] != stage["versionCode"]):
            raise ValueError("Installed Android package custody differs")
        return stage["sha256"] if installed is not None else None, (apk, rollback, *proofs)
    if manifest["platform"] == "macOS":
        app = Path(stage["durableApp"])
        if not safe_copy(app, run / "staged", device, directory=True):
            raise ValueError("Retained macOS package custody differs")
        if installed is not None and (
                installed["cdhash"] != stage["cdhash"]
                or installed["version"] != stage["version"]
                or installed["buildNumber"] != stage["buildNumber"]
                or installed["core_ready"] is not True):
            raise ValueError("Installed macOS package custody differs")
        subprocess.run(["codesign", "--verify", "--deep", "--strict", app],
                       check=True, capture_output=True)
        result = subprocess.run(["codesign", "-dv", "--verbose=4", app],
                                check=True, capture_output=True, text=True)
        if f"CDHash={stage['cdhash']}" not in result.stderr.splitlines():
            raise ValueError("Retained macOS signature differs")
        return None, (app,)
    raise ValueError("Unrecognized local release platform")


def release_checkout(manifest, scratch, device):
    workspace = Path(manifest["workspace"])
    checkout = Path(manifest["checkout"])
    if (manifest["owner"] != "release" or manifest["filesystem"] != device
            or workspace.parent != scratch or checkout != workspace / "checkout"
            or not on_volume(workspace, device, directory=True)
            or not on_volume(checkout, device, directory=True)
            or not re.fullmatch(r"[0-9a-f]{40}", manifest["ref"])):
        raise ValueError("Scratch checkout does not match its signed release manifest")
    return workspace, checkout


def verify_checkout(checkout, manifest, repository):
    if (git(checkout, "rev-parse", "--path-format=absolute", "--git-common-dir") != repository
            or git(checkout, "show", "-s", "--format=%H %T %G?", "HEAD")
            != f"{manifest['ref']} {manifest['tree']} G"):
        raise ValueError("Scratch checkout does not match its signed release manifest")


def closing_evidence(run, workspace, device, evidence):
    if not isinstance(evidence, dict) or not evidence:
        raise ValueError("Failed release needs retained first-failure evidence")
    files = []
    for name, sha in evidence.items():
        path = Path(name)
        if (not any(safe_copy(path, base, device) for base in (run.parent, workspace))
                or digest(path) != sha):
            raise ValueError("Retained first-failure evidence differs")
        files.append(path)
    return tuple(files)


def generated_failure_leaf(path):
    return path.parts[:1] == ("checkout",) and Path(*path.parts[1:]) in DIRECTORIES


def terminal_failure(status):
    return type(status) is int and 0 < status < 256 and status != TEMPFAIL


def closed_failure(run, manifest):
    record = read_json(run / "closed-failure.json")
    if (not terminal_failure(record["exit"]) or os.path.lexists(run / "failed-hold.json")
            or record["manifest_sha256"] != digest(run / "release-scratch.json")
            or record["ref"] != manifest["ref"] or record["tree"] != manifest["tree"]):
        raise ValueError("Failed release custody is open or has changed")
    if not record["disposable"] or not all(generated_failure_leaf(Path(path)) for path in record["disposable"]):
        raise ValueError("Failed release marks an unrecognized generated output")
    return record


def close_failure(args):
    primary = args.primary.resolve(strict=True)
    slots = args.slots.absolute()
    coordinator = primary / RELEASE_ROOT
    device = primary.stat().st_dev
    if (not re.fullmatch(r"[0-9a-zA-Z][0-9a-zA-Z_-]*", args.run_id)
            or not terminal_failure(args.exit_status) or not args.disposable
            or any(not generated_failure_leaf(path) for path in args.disposable)):
        raise ValueError("Specify a closed run, its non-temporary exit and known generated paths")
    run = coordinator / "runs" / args.run_id
    if not on_volume(run, device, directory=True):
        raise ValueError("Failed release run is outside its owned volume")
    with cleanup_lease(slots) as lease:
        if not lease:
            return TEMPFAIL
        if os.path.lexists(run / "verified-stage.json") or os.path.lexists(run / "failed-hold.json"):
            raise ValueError("The release is staged or still held for review")
        manifest_path = run / "release-scratch.json"
        manifest = read_json(manifest_path)
        if manifest["platform"] not in ("Android development", "macOS"):
            raise ValueError("Unrecognized failed local package platform")
        workspace, checkout = release_checkout(manifest, coordinator / "scratch", device)
        verify_checkout(checkout, manifest, git(primary, "rev-parse", "--path-format=absolute", "--git-common-dir"))
        if not no_handles(workspace):
            raise ValueError("Failed release workspace is still in use")
        paths = [path.absolute() for path in args.evidence]
        for path in paths:
            if not any(safe_copy(path, base, device) for base in (run.parent, workspace)):
                raise ValueError("First-failure evidence must come from the retained records or closed workspace")
        evidence = {str(path): digest(path) for path in paths}
        closing_evidence(run, workspace, device, evidence)
        path = run / "closed-failure.json"
        record = dict(exit=args.exit_status, ref=manifest["ref"], tree=manifest["tree"],
                      manifest_sha256=digest(manifest_path), evidence=evidence,
                      disposable=list(map(str, args.disposable)))
        if os.path.lexists(path):
            if read_json(path) != record:
                raise ValueError("Failed release already has a different closure receipt")
        else:
            write_receipt(path, record)
    print(json.dumps(dict(event="local-release-closed-failure", run=args.run_id, ref=manifest["ref"])), flush=True)
    return 0


def retiring_paths(run, manifest, scratch, device, repository, *, failed=False):
    workspace, checkout = release_checkout(manifest, scratch, device)

    if failed:
        failure = closed_failure(run, manifest)
        declared = failure["disposable"]
    else:
        declared = manifest["disposable"]
    if not isinstance(declared, list) or not all(isinstance(entry, str) for entry in declared):
        raise ValueError("Invalid disposable paths")
    paths = []
    for entry in dict.fromkeys(declared):
        leaf = Path(entry)
        if leaf.parts[:1] != ("checkout",) or ".." in leaf.parts:
            continue
        relative = Path(*leaf.parts[1:])
        duplicate = (not failed and relative.parent == APK_DIRECTORY and relative.suffix == ".apk")
        if (relative in DIRECTORIES or duplicate) and os.path.lexists(workspace / leaf):
            paths.append((relative, duplicate))
    if not paths:
        return
    verify_checkout(checkout, manifest, repository)

    if failed:
        retained = closing_evidence(run, workspace, device, failure["evidence"])
        apk_sha = None
    else:
        apk_sha, retained = protected_stage(run, manifest, run.parent, device)
    # The manifest can additionally pin an output for a retry or a later phase.
    pins = manifest.get("retained_paths", [])
    if (not isinstance(pins, list)
            or not all(isinstance(pin, str) and Path(pin).is_absolute() for pin in pins)):
        raise ValueError("Invalid retained paths")
    retained += tuple(Path(pin) for pin in pins)
    for relative, duplicate in paths:
        path = checkout / relative
        if (any(pin.is_relative_to(path) or path.is_relative_to(pin) for pin in retained)
                or not on_volume(path, device, directory=not duplicate)
                or git(checkout, "ls-files", "--", relative)
                or not no_handles(path)):
            continue
        if duplicate and (apk_sha is None or digest(path) != apk_sha):
            continue
        if not duplicate and not check_tree(path, device):
            continue
        yield path, duplicate


def production_duplicates(run, manifest, scratch, device, primary):
    workspace = Path(manifest["workspace"])
    if (manifest["owner"] != "release" or workspace.parent != scratch
            or not on_volume(workspace, device, directory=True)):
        raise ValueError("Public package scratch is outside its owned volume")
    declared = manifest["disposable_generated_leaves"]
    candidates = [workspace / name for name in ("staging/working-signed.apk", "staging/mux-unsigned.apk")
                  if name in declared and os.path.lexists(workspace / name)]
    if not candidates:
        return
    proof = read_json(run / "protected-production-verify.json")
    apk = Path(manifest["signed_apk"])
    source = manifest["public_signed_source"]
    if (manifest["filesystem_device"] != device or apk != run / "mux-android-arm64.apk"
            or not safe_copy(apk, run, device)
            or proof["tree"] != manifest["source_tree"] or proof["public_signed_ref"] != source
            or not re.fullmatch(r"[0-9a-f]{40}", source)
            or git(primary, "show", "-s", "--format=%H %G?", source) != f"{source} G"
            or digest(apk) != proof["apk_sha256"]):
        raise ValueError("Retained public Android package custody differs")
    acknowledged = False
    for marker in run.parent.glob("*/verified-public-paired-release.json"):
        try:
            release = read_json(marker)
            assets = release["verified_assets"]
            if (release["public_main"] == source and release["version"] == proof["version_name"]
                    and release["android_version_code"] == proof["version_code"]
                    and release["public_platform_downloads_reachable"] is True
                    and release["manifest_and_checksums_byte_readback"] is True
                    and assets["mux-source.zip"] == "sha256:" + proof["reviewed_source_sha256"]
                    and assets["mux-android-arm64.apk"] == "sha256:" + proof["apk_sha256"]):
                acknowledged = True
                break
        except (OSError, KeyError, TypeError, ValueError):
            continue
    if not acknowledged:
        raise ValueError("Public package handoff has not finished")
    for path in candidates:
        expected = proof["apk_sha256"] if path.name == "working-signed.apk" else proof["unsigned_sha256"]
        if (on_volume(path, device) and not git(primary, "ls-files", "--", path.relative_to(primary))
                and no_handles(path) and digest(path) == expected):
            yield path, True


def run_duplicates(run, manifest, device, primary):
    declared = manifest.get("working_duplicates", [])
    if not declared or not (run / "verified-installed.json").is_file():
        return
    # Require a completed install and the same independently verified staging custody.
    if (manifest["owner"] != "release" or not re.fullmatch(r"[0-9a-f]{40}", manifest["ref"])
            or git(primary, "show", "-s", "--format=%H %T %G?", manifest["ref"])
            != f"{manifest['ref']} {manifest['tree']} G"):
        raise ValueError("Working copy lacks signed release ownership")
    protected_stage(run, manifest, run.parent, device)
    pinned = tuple(Path(name) for name in manifest.get("retained_paths", []))
    for item in declared:
        path = run / item["working"]
        keep = run / item["retained"]
        if not os.path.lexists(path):
            continue
        if (not any(path.is_relative_to(pin) for pin in pinned)
                and safe_copy(path, run / "working", device) and safe_copy(keep, run / "staged", device)
                and not git(primary, "ls-files", "--", path.relative_to(primary))
                and no_handles(path) and digest(path) == item["sha256"] == digest(keep)):
            yield path, True


def focus_paths(run, scratch):
    workspace = scratch / f"focus-{run.name}"
    return workspace, workspace / "checkout", workspace / "tmp"


def evidence_files(checkout, paths, device, *, failed=False):
    files = set()
    missing = []
    for relative in paths:
        path = checkout / relative
        if not os.path.lexists(path) and failed:
            missing.append(str(relative))
            continue
        if path.is_dir():
            if not safe_copy(path, checkout, device, directory=True) or not check_tree(path, device):
                raise ValueError("Focus evidence directory is outside its owned checkout")
            files.update(p for p in path.rglob("*") if p.is_file())
        elif safe_copy(path, checkout, device):
            files.add(path)
        else:
            raise ValueError("Focus evidence file is outside its owned checkout")
    return sorted(files), missing


def archive_evidence(run, checkout, paths, device, *, failed):
    files, missing = evidence_files(checkout, paths, device, failed=failed)
    archive = run / "evidence.tar.gz"
    expected = {str(p.relative_to(checkout)): digest(p) for p in files}
    with tarfile.open(archive, "x:gz") as output:
        for path in files:
            output.add(path, str(path.relative_to(checkout)), recursive=False)
    with tarfile.open(archive, "r:gz") as inputs:
        actual = {}
        for entry in inputs:
            if not entry.isreg() or entry.name in actual:
                raise ValueError("Focus evidence archive has an unexpected entry")
            with inputs.extractfile(entry) as source:
                actual[entry.name] = hashlib.file_digest(source, "sha256").hexdigest()
    if actual != expected:
        raise ValueError("Focus evidence archive failed readback")
    return expected, missing


def output_digest(path):
    with gzip.open(path, "rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def focus_candidate(run, scratch, device, repository):
    workspace, checkout, temporary = focus_paths(run, scratch)
    if not os.path.lexists(workspace):
        return None
    if os.path.lexists(run / "focus-hold.json"):
        raise ValueError("Focus workspace has an explicit review or retry hold")
    manifest = read_json(run / "focus-workspace.json")
    terminal = read_json(run / "focus-terminal.json")
    if (manifest["owner"] != "release" or manifest["workspace"] != str(workspace)
            or manifest["filesystem"] != device or not on_volume(workspace, device, directory=True)
            or type(terminal["exit"]) is not int or terminal["ref"] != manifest["ref"]
            or terminal["tree"] != manifest["tree"]
            or not all(safe_copy(run / name, run, device) and digest(run / name) == terminal[key]
                       for name, key in (("operator.log.gz", "log_sha256"),
                                         ("evidence.tar.gz", "archive_sha256")))
            or not {p.name for p in workspace.iterdir()} <= {checkout.name, temporary.name}
            or not check_tree(workspace, device) or not no_handles(workspace)):
        raise ValueError("Focus workspace or terminal proof needs review")

    if checkout.exists():
        branch = subprocess.run(["git", "-C", checkout, "symbolic-ref", "-q", "HEAD"], capture_output=True)
        if (not on_volume(checkout, device, directory=True)
                or branch.returncode != 1
                or git(checkout, "rev-parse", "--path-format=absolute", "--git-common-dir") != repository
                or git(checkout, "show", "-s", "--format=%H %T %G?", "HEAD")
                != f"{manifest['ref']} {manifest['tree']} G"
                or not git(checkout, "for-each-ref", "--format=%(refname)",
                           "--contains", manifest["ref"], "refs/heads", "refs/tags")
                or git(checkout, "status", "--porcelain", "--untracked-files=all")):
            raise ValueError("Focus checkout is changed or has no retained source ref")
        disposable = tuple(Path(path) for path in manifest["disposable"])
        if any(path not in DIRECTORIES for path in disposable):
            raise ValueError("Focus workspace marks an unrecognized output for retirement")
        files = git(checkout, "ls-files", "-z", "--others", "--ignored", "--exclude-standard")
        for name in filter(None, files.split("\0")):
            relative = Path(name)
            if name in terminal["evidence"]:
                if digest(checkout / relative) != terminal["evidence"][name]:
                    raise ValueError("Focus evidence changed after archiving")
            elif not any(relative.is_relative_to(path) for path in disposable):
                raise ValueError("Focus checkout has unarchived output")
    return workspace


def remove_focus(primary, workspace):
    checkout = workspace / "checkout"
    temporary = workspace / "tmp"
    if checkout.exists():
        git(primary, "worktree", "remove", "--", checkout)
    if temporary.exists():
        shutil.rmtree(temporary)
    workspace.rmdir()


@contextmanager
def cleanup_lease(slots):
    marker = slots / "RELEASE-GATE"
    if not slots.is_dir() or slots.resolve(strict=True) != slots or not slot_idle(slots):
        yield False
        return
    try:
        stream = marker.open("x")
    except FileExistsError:
        yield False
        return
    with stream:
        token = f"mux release scratch retirement supervisor={os.getpid()}\n"
        try:
            stream.write(token)
            stream.flush()
        except BaseException:
            # A marker without its owner's token, such as on a full disk, would block every later release.
            marker.unlink()
            raise
        try:
            yield slot_idle(slots, owned=True)
        finally:
            if marker.read_text() == token:
                marker.unlink()


def slot_idle(slots, *, owned=False):
    names = {entry.name for entry in slots.iterdir()}
    allowed = {"README.md", "RELEASE-GATE"} if owned else {"README.md"}
    return names <= allowed


def retire(primary, slots, target, phase, *, preview=False):
    coordinator = primary / RELEASE_ROOT
    runs = coordinator / "runs"
    scratch = coordinator / "scratch"
    removed = []
    candidates = []
    held = []
    holds = {}
    initial_usage = storage_usage(primary)
    before = shutil.disk_usage(primary).free
    device = primary.stat().st_dev
    with cleanup_lease(slots) as lease:
        if not lease:
            held.append("release lease occupied")
        elif (runs.is_dir() and scratch.is_dir() and on_volume(runs, device, directory=True)
              and on_volume(scratch, device, directory=True)):
            repository = git(primary, "rev-parse", "--path-format=absolute", "--git-common-dir")
            for run in sorted(runs.iterdir()):
                if run.is_symlink() or not run.is_dir():
                    continue
                try:
                    if (run / "focus-workspace.json").is_file():
                        workspace = focus_candidate(run, scratch, device, repository)
                        if workspace is not None:
                            label = str(workspace.relative_to(coordinator))
                            candidates.append(label)
                            if not preview and slot_idle(slots, owned=True):
                                remove_focus(primary, workspace)
                                removed.append(label)
                        continue
                    if not (run / "release-scratch.json").is_file():
                        continue
                    manifest = read_json(run / "release-scratch.json")
                    if (run / "verified-stage.json").is_file():
                        paths = chain(retiring_paths(run, manifest, scratch, device, repository),
                                      run_duplicates(run, manifest, device, primary))
                    elif (run / "closed-failure.json").is_file():
                        paths = retiring_paths(run, manifest, scratch, device, repository, failed=True)
                    elif manifest.get("platform") == "Android production direct io.most.app":
                        paths = production_duplicates(run, manifest, scratch, device, primary)
                    else:
                        continue
                    for path, duplicate in paths:
                        label = str(path.relative_to(coordinator))
                        candidates.append(label)
                        if preview:
                            continue
                        # Another scope can have won its own slot before seeing the release marker.
                        if not slot_idle(slots, owned=True):
                            raise ValueError("Release slot became occupied")
                        if duplicate:
                            path.unlink()
                        else:
                            shutil.rmtree(path)
                        removed.append(label)
                except (OSError, KeyError, TypeError, ValueError, subprocess.SubprocessError) as error:
                    held.append(run.name)
                    holds[run.name] = str(error) if type(error) is ValueError else type(error).__name__
    final_usage = storage_usage(primary)
    after = shutil.disk_usage(primary).free
    print(json.dumps(dict(event="local-release-scratch", phase=phase, before=before, after=after,
                          admission_bytes=target, shortfall=max(0, target + 1 - after) if target else 0,
                          allocated_before=initial_usage, allocated_after=final_usage,
                          candidates=candidates, removed=removed, held=held, hold_reasons=holds)), flush=True)
    return after, lease


def operator_inputs(args):
    primary = args.primary.resolve(strict=True)
    slots = args.slots.absolute()
    if args.next_free_bytes < 0:
        raise ValueError("Invalid next-phase admission target")
    operator = args.operator[1:] if args.operator[:1] == ["--"] else args.operator
    if not operator and not getattr(args, "preview", False):
        raise ValueError("Supply the existing local release operator after --")
    return primary, slots, operator


def run(args):
    primary, slots, operator = operator_inputs(args)
    available, lease = retire(primary, slots, args.next_free_bytes, "before", preview=args.preview)
    if args.preview:
        return 0
    if not lease or (args.next_free_bytes and available <= args.next_free_bytes):
        return TEMPFAIL
    status = subprocess.call(operator, cwd=primary)
    if status == 0:
        retire(primary, slots, args.next_free_bytes, "after")
    return status if status >= 0 else 128 - status


def focus_output(operator, checkout, temporary, output_path):
    env = dict(os.environ, TMPDIR=str(temporary), GOTMPDIR=str(temporary))
    child = None
    stop_after = None
    stop_forwarded = False

    def signal_worker(signum):
        if child is not None and child.returncode is None:
            try:
                os.killpg(child.pid, signum)
            except ProcessLookupError:
                pass

    def request_stop():
        nonlocal stop_forwarded
        if child is not None and not stop_forwarded:
            stop_forwarded = True
            signal_worker(signal.SIGTERM)

    def interrupted(signum, frame):
        nonlocal stop_after
        if stop_after is None:
            stop_after = time.monotonic() + 15
            request_stop()

    def check_deadline():
        if stop_after is not None and time.monotonic() >= stop_after:
            signal_worker(signal.SIGKILL)
            raise subprocess.TimeoutExpired(operator, 15)

    previous_signals = {sig: signal.signal(sig, interrupted) for sig in (signal.SIGTERM, signal.SIGINT)}
    try:
        with gzip.open(output_path, "xb") as output:
            try:
                child = subprocess.Popen(operator, cwd=checkout, env=env, start_new_session=True,
                                         stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
            except OSError as error:
                # Nothing ran, so this is a terminal result. Without one the workspace stays held for good.
                output.write(f"The focus command could not start: {error}\n".encode(errors="replace"))
                return 127 if isinstance(error, FileNotFoundError) else 126
            with child:
                if stop_after is not None:
                    request_stop()
                # Keep draining the pipe after termination so queued diagnostics reach the receipt.
                with selectors.DefaultSelector() as ready:
                    ready.register(child.stdout, selectors.EVENT_READ)
                    while True:
                        check_deadline()
                        if not ready.select(0.25):
                            continue
                        chunk = os.read(child.stdout.fileno(), 64 * 1024)
                        if not chunk:
                            break
                        output.write(chunk)
                while child.poll() is None:
                    check_deadline()
                    try:
                        child.wait(timeout=0.25)
                    except subprocess.TimeoutExpired:
                        pass
                return 130 if stop_after is not None else child.returncode
    finally:
        for sig, previous in previous_signals.items():
            signal.signal(sig, previous)


def focus_run(args):
    primary, slots, operator = operator_inputs(args)
    device = primary.stat().st_dev
    if (not re.fullmatch(r"[0-9a-z][0-9a-z-]*", args.run_id)
            or not re.fullmatch(r"[0-9a-f]{40}", args.ref)
            or any(path not in DIRECTORIES for path in args.disposable)
            or any(path.is_absolute() or not path.parts or ".git" in path.parts or ".." in path.parts
                   for path in args.evidence)):
        raise ValueError("Use an exact focus revision, a private run name and known output paths")
    ref, tree, signature = git(primary, "show", "-s", "--format=%H %T %G?", args.ref).split()
    if ref != args.ref or signature != "G" or not git(primary, "for-each-ref", "--format=%(refname)",
                                                      "--contains", ref, "refs/heads", "refs/tags"):
        raise ValueError("Focus source is unsigned or has no retained ref")

    available, admitted = retire(primary, slots, args.next_free_bytes, "focus-before")
    if not admitted or (args.next_free_bytes and available <= args.next_free_bytes):
        return TEMPFAIL
    with cleanup_lease(slots) as lease:
        if not lease or (args.next_free_bytes and shutil.disk_usage(primary).free <= args.next_free_bytes):
            return TEMPFAIL
        coordinator = primary / RELEASE_ROOT
        runs, scratch = coordinator / "runs", coordinator / "scratch"
        for path in (runs, scratch):
            if path.resolve() != path:
                raise ValueError("Focus storage root contains a redirect")
            path.mkdir(mode=0o700, parents=True, exist_ok=True)
            if not on_volume(path, device, directory=True):
                raise ValueError("Focus storage root uses a different volume")
        run = runs / args.run_id
        workspace, checkout, temporary = focus_paths(run, scratch)
        if os.path.lexists(workspace):
            raise ValueError("Focus workspace is already registered")
        run.mkdir(mode=0o700)
        workspace.mkdir(mode=0o700)
        temporary.mkdir(mode=0o700)
        write_receipt(run / "focus-workspace.json", dict(owner="release", workspace=str(workspace),
                      filesystem=device, ref=ref, tree=tree, disposable=list(map(str, args.disposable))))
        git(primary, "worktree", "add", "--detach", checkout, ref)
        if args.hold_for:
            write_receipt(run / "focus-hold.json", dict(reason=args.hold_for, ref=ref))
        print(json.dumps(dict(event="local-focus-start", run=args.run_id, ref=ref)), flush=True)
        log = run / "operator.log.gz"
        status = focus_output(operator, checkout, temporary, log)
        status = status if status >= 0 else 128 - status
        evidence, missing = archive_evidence(run, checkout, args.evidence, device, failed=bool(status))
        write_receipt(run / "focus-terminal.json", dict(ref=ref, tree=tree, exit=status, evidence=evidence,
                      missing=missing, log_sha256=digest(log), output_sha256=output_digest(log),
                      archive_sha256=digest(run / "evidence.tar.gz")))
    retire(primary, slots, args.next_free_bytes, "focus-after")
    return status
