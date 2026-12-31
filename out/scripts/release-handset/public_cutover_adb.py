"""Opt-in Android SDK adapter for public_cutover's ordinary update.

The enclosing release operator supplies its verified compatibility receipt, exclusive lease,
explicit paired serial and user, expected route fingerprint, and the independently enrolled
signer. This module does not discover or pair devices, acquire a lease, or install at import.
"""

from dataclasses import dataclass
import hashlib
import os
from pathlib import Path, PurePosixPath
import re
import selectors
import stat
import subprocess
import time

from public_cutover import (
    COMMAND, MAX_DUMP, PACKAGE, SERVICE, Compatibility, CutoverError, DumpTransportLost, Observation, PublicCutover,
    Roles, Session, Superseded, hex_id, positive, require,
)


SHELL_WORD = re.compile(r"[A-Za-z0-9._/+:=~@-]+")
SERIAL = re.compile(r"[A-Za-z0-9._:\[\]-]{1,128}")
HARDWARE_SERIAL = re.compile(r"[A-Za-z0-9._-]{1,128}")
PACKAGE_NAME = re.compile(r"[A-Za-z0-9_]+(?:\.[A-Za-z0-9_]+)+")
JOB_IDS = (117824, 117825, 117826, 117827, 117828)
JOB_STATES = {"waiting", "ready", "pending", "active", "user-stopped", "source-user-stopped", "backing-up", "no-component"}
ADB_DUMP_LOSS = {
    b"adb: error: closed", b"error: closed", b"adb: device offline", b"adb: error: device offline",
    b"adb: error: failed to read response from device", b"adb: error: transport error",
}
SESSION_HEADER = re.compile(r"(?m)^\s*Session #?([1-9][0-9]*):[ \t]*$")


@dataclass(frozen=True)
class Result:
    stdout: bytes
    stderr: bytes
    returncode: int


def bounded_run(argv, *, timeout, limit, stream=None, pass_fds=()):
    """Capture complete, capped stdout and stderr without a shell or device-side temp files."""
    env = {key: value for key, value in os.environ.items()
           if not key.startswith(("ADB_", "GIT_")) and key not in {"ANDROID_SERIAL", "ANDROID_ADB_SERVER_ADDRESS",
                                                         "ANDROID_ADB_SERVER_PORT"}}
    expires = time.monotonic() + timeout
    with subprocess.Popen(argv, stdin=stream if stream is not None else subprocess.DEVNULL,
                          stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=env, pass_fds=pass_fds) as process:
        output = [bytearray(), bytearray()]
        try:
            with selectors.DefaultSelector() as pipes:
                pipes.register(process.stdout, selectors.EVENT_READ, 0)
                pipes.register(process.stderr, selectors.EVENT_READ, 1)
                while pipes.get_map():
                    left = expires - time.monotonic()
                    if left <= 0:
                        raise TimeoutError("Android SDK command timed out")
                    for key, _ in pipes.select(left):
                        block = os.read(key.fd, 8192)
                        if block:
                            output[key.data].extend(block)
                            require(len(output[0]) + len(output[1]) <= limit, "Android SDK output exceeded its limit")
                        else:
                            pipes.unregister(key.fileobj)
            left = expires - time.monotonic()
            if left <= 0:
                raise TimeoutError("Android SDK command timed out")
            return Result(bytes(output[0]), bytes(output[1]), process.wait(timeout=left))
        finally:
            if process.poll() is None:
                process.kill()


def route_fingerprint(serial, hardware_serial, user):
    """Match independently recorded paired transport and hardware identity without storing them in receipts."""
    require(type(serial) is str and SERIAL.fullmatch(serial) and not serial.startswith("-")
            and type(hardware_serial) is str and HARDWARE_SERIAL.fullmatch(hardware_serial)
            and hardware_serial.lower() not in ("unknown", "null", "none")
            and type(user) is int and 0 <= user < 2**31, "Invalid explicit Android owner route")
    return hashlib.sha256(f"mux-managed-adb-route-v1\n{serial}\n{hardware_serial}\n{user}\n".encode("ascii")).hexdigest()


def one(pattern, text, message):
    values = re.findall(pattern, text)
    require(len(values) == 1, message)
    return values[0]


def roles_from(holders, services):
    result = []
    for output in holders:
        names = output.split()
        require(len(set(names)) == len(names) and all(PACKAGE_NAME.fullmatch(name) for name in names),
                "Unknown Android role output")
        result.append(PACKAGE in names)
    components = services.strip().splitlines()
    valid = {PACKAGE + "/.MuxInCallService", PACKAGE + "/" + PACKAGE + ".MuxInCallService"}
    if components == ["No services found"]:
        incall = False
    else:
        require(len(components) == 1 and components[0].strip() in valid, "Unknown Android in-call service output")
        incall = True
    return Roles(*result, incall)


def quiet_calls(telephony, telecom):
    states = re.findall(r"\bmCallState=([0-9]+)\b", telephony)
    calls = one(r"(?ms)^  mCalls:[ \t]*\n(.*?)^  mCallAudioManager:", telecom, "Unknown Android Telecom call state")
    require(bool(states), "Android radio call state unavailable")
    return all(state == "0" for state in states) and not calls.strip()


def quiet_recording(audio):
    block = one(r"(?ms)^[ \t]*RecordActivityMonitor dump time:[^\n]*\n(.*?)^AudioDeviceBroker:",
                audio, "Unknown Android recording state")
    states = [line.strip() for line in block.splitlines() if line.lstrip().startswith("riid ")]
    require(all(re.fullmatch(r"riid -?[0-9]+; active\? (true|false)", line) for line in states),
            "Malformed Android recording state")
    return not any(line.endswith(" true") for line in states)


def quiet_archives(activities):
    require(re.search(r"(?m)^ACTIVITY MANAGER ACTIVITIES\b", activities), "Unknown Android activity state")
    current = "\n".join(line for line in activities.splitlines()
                        if not re.match(r"^\s*mLastWakeLockObscuringWindow\s*[:=]", line))
    return not re.search(r"\bio\.most\.app/(?:io\.most\.app)?\.(?:TakeoutBrowserActivity|AccountExportBrowserActivity)\b", current)


def job_idle(state):
    states = state.split()
    require(states == ["unknown"] or (states and set(states) <= JOB_STATES), "Unknown Android job state")
    return not ({"active", "backing-up"} & set(states))


def apk_path(paths):
    raw = one(r"(?m)^package:(/data/app/[A-Za-z0-9_~+=./-]+/base\.apk)$", paths, "Unknown installed APK path")
    require(paths.strip() == "package:" + raw and ".." not in PurePosixPath(raw).parts,
            "The installed app does not have one exact base APK")
    return raw


def package_fields(report, user):
    name = one(r"(?m)^\s*Package \[([^]]+)\]", report, "Unknown installed package scope")
    require(name == PACKAGE, "Package Manager returned a different package")
    code = int(one(r"(?m)^\s*versionCode=([0-9]+)\b", report, "Unknown installed version code"))
    version = one(r"(?m)^\s*versionName=([^\s]+)[ \t]*$", report, "Unknown installed version")
    flags = one(r"(?m)^\s*pkgFlags=\[([^\]\n]*)\]", report, "Unknown installed package flags").split()
    user_states = {}
    for raw_user, row in re.findall(r"(?m)^[ \t]*User ([0-9]+):[ \t]*([^\n]*)$", report):
        android_user = int(raw_user)
        fields = row.split()
        installed = [field for field in fields if field.startswith("installed=")]
        require(android_user not in user_states and installed in (["installed=true"], ["installed=false"]),
                "Unknown or duplicate Android user install state")
        require(android_user == user or installed == ["installed=false"],
                "The same package is installed for another Android user")
        user_states[android_user] = set(fields)
    require(positive(code) and {"installed=true", "hidden=false", "suspended=false"} <= user_states.get(user, set()),
            "Installed package is not available to the exact Android user")
    return code, version, "DEBUGGABLE" in flags


def active_sessions(report):
    headings = list(re.finditer(r"(?m)^\s*(Active|Orphaned|Finalized|Historical) install sessions:[ \t]*$", report))
    names = [heading[1] for heading in headings]
    allowed = ("Active", "Orphaned", "Finalized", "Historical")
    require(len(set(names)) == len(names) and names and names[0] == "Active" and names[-1] == "Historical"
            and names == [name for name in allowed if name in names], "Unknown Android install inventory")
    result = {}
    for heading, following in zip(headings, headings[1:]):
        if heading[1] == "Finalized":
            continue
        block = report[heading.end():following.start()]
        entries = list(SESSION_HEADER.finditer(block))
        prefix = block[:entries[0].start()] if entries else block
        require(not prefix.strip(), "Unexpected content in active Android install inventory")
        for idx, entry in enumerate(entries):
            ident = int(entry[1])
            require(positive(ident, 2**31 - 1) and ident not in result, "Duplicate or invalid Android install session")
            end = entries[idx+1].start() if idx+1 < len(entries) else len(block)
            result[ident] = block[entry.end():end]
    return result


def owned_session_fields(block, target, size):
    expected = {
        "userId": str(target.user),
        "mOriginalInstallerUid": "2000",
        "mInstallerUid": "2000",
        "mOriginalInstallerPackageName": "com.android.shell",
        "appPackageName": PACKAGE,
        "sizeBytes": str(size),
        "mCommitted": "false",
        "mSealed": "false",
        "mDestroyed": "false",
        "params.isMultiPackage": "false",
        "params.isStaged": "false",
        "mParentSessionId": "-1",
    }
    for field, value in expected.items():
        actual = one(rf"(?<!\S){re.escape(field)}=([^\s]+)", block, "Incomplete Android install session ownership")
        require(actual == value, "Android install session no longer matches its original owner and package")
    created = one(r"(?<!\S)createdMillis=([1-9][0-9]*)", block, "Unknown Android install session generation")
    return int(created)


def checked_file(path, expected_sha, operation):
    """Use one verified local file descriptor and detect replacement or writes during use."""
    def identity(info):
        return info.st_dev, info.st_ino, info.st_size, info.st_mtime_ns, info.st_ctime_ns
    require(path.is_absolute() and path.resolve() == path, "Evidence path is not an exact absolute path")
    with os.fdopen(os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK), "rb") as source:
        info = os.fstat(source.fileno())
        require(stat.S_ISREG(info.st_mode) and positive(info.st_size), "Evidence is not a regular file")
        require(hashlib.file_digest(source, "sha256").hexdigest() == expected_sha, "Verified file bytes changed")
        source.seek(0)
        result = operation(source, info.st_size)
        require(identity(os.fstat(source.fileno())) == identity(info)
                and identity(path.lstat()) == identity(info), "Evidence file changed while it was used")
        return result


@dataclass(frozen=True)
class SealedCompatibility:
    """Exact release-operator proof bytes. The trusted decoder verifies the evidence's plan and source policy.

    Take the digest from the existing verified handoff. Do not select a proof by hashing a file
    named in an untrusted request. The release-specific decoder stays with the operator that
    verifies signed sources and connector migrations.
    """
    path: Path
    sha256: str
    decode: object

    def __call__(self, plan):
        require(hex_id(self.sha256) and callable(self.decode), "An independently sealed compatibility receipt is required")

        def parse(source, size):
            require(size <= 256*1024, "Ordinary compatibility receipt is too large")
            evidence = source.read(size+1)
            require(len(evidence) == size and hashlib.sha256(evidence).hexdigest() == self.sha256,
                    "Sealed compatibility bytes changed")
            return self.decode(plan, evidence)

        return checked_file(self.path, self.sha256, parse)


@dataclass
class Owned:
    id: int
    created: int
    size: int
    written_sha256: str | None = None
    commit_attempted: bool = False


class AdbPlatform:
    def __init__(self, plan, *, opted_in, serial, adb, aapt2, apksigner, rollback, candidate,
                 lease, compatibility, run=bounded_run, monotonic=time.monotonic):
        require(opted_in is True, "Public ADB management must be explicitly enabled")
        require(type(serial) is str and SERIAL.fullmatch(serial) and not serial.startswith("-"),
                "An exact paired ADB serial is required")
        paths = tuple(map(Path, (adb, aapt2, apksigner, rollback, candidate)))
        require(all(path.is_absolute() for path in paths), "Android tools and sealed artifact paths must be absolute")
        self.adb, self.aapt2, self.apksigner, self.rollback, self.candidate = paths
        self.plan = plan
        self.serial = serial
        require(isinstance(compatibility, SealedCompatibility) and callable(lease),
                "An explicit owner lease and sealed compatibility check are required")
        self.lease = lease
        self.compatibility = compatibility
        self.run = run
        self.monotonic = monotonic
        self.owned = None
        self.sizes = None

    def require_lease(self, target):
        require(target == self.plan.target and self.lease(target) is True, "The exact Android owner lease is inactive")

    def _command(self, argv, *, timeout, limit=512*1024, stream=None, absent_job=None, follows_dump=False):
        try:
            result = self.run(tuple(map(str, argv)), timeout=timeout, limit=limit, stream=stream)
        except (TimeoutError, ConnectionError, subprocess.TimeoutExpired) as error:
            if follows_dump:
                raise DumpTransportLost("Managed Android dump transport did not return") from error
            raise
        require(isinstance(result, Result) and type(result.returncode) is int and type(result.stdout) is bytes
                and type(result.stderr) is bytes and len(result.stdout)+len(result.stderr) <= limit,
                "Invalid Android SDK transport result")
        if absent_job is not None and result.returncode != 0 and not result.stderr.strip():
            user, job = absent_job
            if re.fullmatch(rb"unknown\(u" + str(user).encode() + rb"a[0-9]+/jid"
                            + str(job).encode() + rb"\)", result.stdout.strip()):
                return "unknown"
        if follows_dump and result.returncode != 0 and not result.stdout.strip() and result.stderr.strip() in ADB_DUMP_LOSS:
            raise DumpTransportLost("Managed Android dump transport was lost")
        require(result.returncode == 0 and not result.stderr.strip(), "Android SDK command failed or reported a warning")
        try:
            return result.stdout.decode("utf-8").replace("\r\n", "\n")
        except UnicodeError as error:
            raise CutoverError("Android SDK returned malformed UTF-8") from error

    def _adb(self, target, *args, timeout=10, limit=512*1024, stream=None, absent_job=None, follows_dump=False):
        self.require_lease(target)
        require(all(SHELL_WORD.fullmatch(arg) for arg in args), "Unsafe argument in managed Android command")
        return self._command((self.adb, "-H", "127.0.0.1", "-P", "5037", "-s", self.serial, *args),
                             timeout=timeout, limit=limit, stream=stream, absent_job=absent_job,
                             follows_dump=follows_dump)

    def _route(self, target, *, follows_dump=False):
        state = self._adb(target, "get-state", follows_dump=follows_dump).strip()
        if follows_dump and state == "offline":
            raise DumpTransportLost("Managed Android dump route went offline")
        require(state == "device", "Authenticated ADB route is unavailable")
        active = self._adb(target, "shell", "am", "get-current-user", follows_dump=follows_dump).strip()
        require(active == str(target.user), "Current Android user is not the explicitly selected owner")
        hardware = self._adb(target, "shell", "getprop", "ro.serialno", follows_dump=follows_dump).strip()
        require(route_fingerprint(self.serial, hardware, target.user) == target.route, "Paired Android device identity changed")

    def verify(self, plan):
        self.require_lease(plan.target)
        require(plan == self.plan, "A different plan cannot reuse this Android operator")
        proof = self.compatibility(plan)
        require(isinstance(proof, Compatibility) and proof.plan == plan
                and all(flag is True for flag in (proof.unchanged_store_graph, proof.unchanged_sqlite,
                                                  proof.unchanged_bridge_migrations, proof.rollback_verified)),
                "Ordinary compatibility and rollback evidence is missing or invalid")
        sizes = []
        for path, artifact in ((self.rollback, plan.incumbent), (self.candidate, plan.candidate)):
            def inspect(_source, size):
                badging = self._command((self.aapt2, "dump", "badging", path), timeout=20)
                package = one(r"(?m)^package: name='([^']+)' versionCode='([0-9]+)' versionName='([^']+)'(?:[^\n]*)$",
                              badging, "Unknown APK archive metadata")
                require(package == (PACKAGE, str(artifact.code), artifact.version) and
                        not re.search(r"(?m)^application-debuggable\b", badging), "APK is not the exact public package")
                signature = self._command((self.apksigner, "verify", "--print-certs", path), timeout=30)
                signer = one(r"(?m)^Signer #[0-9]+ certificate SHA-256 digest: ([0-9a-f]{64})[ \t]*$",
                             signature, "APK must have one verified signing identity")
                require(signer == artifact.signer, "Public APK signing identity changed")
                return size
            sizes.append(checked_file(path, artifact.sha256, inspect))
        self.sizes = tuple(sizes)
        return proof

    def _sessions(self, target):
        return active_sessions(self._adb(target, "shell", "dumpsys", "package", "installs"))

    def _session(self, target, ident):
        require(self.owned is not None and ident == self.owned.id and not self.owned.commit_attempted,
                "No uncommitted session owned by this Android operation")
        sessions = self._sessions(target)
        require(ident in sessions and owned_session_fields(sessions[ident], target, self.owned.size) == self.owned.created,
                "Owned Android session was replaced or removed")
        return sessions

    def observe(self, target):
        self._route(target)
        report = self._adb(target, "shell", "dumpsys", "package", PACKAGE)
        code, version, debuggable = package_fields(report, target.user)
        if code > self.plan.candidate.code:
            raise Superseded(f"Android already reports newer version code {code}")
        allowed = {artifact.code: artifact for artifact in (self.plan.incumbent, self.plan.candidate)}
        artifact = allowed.get(code)
        require(artifact is not None and artifact.version == version and artifact.debuggable == debuggable,
                "Android package is outside the two exact verified releases")
        user = str(target.user)
        path_args = ("shell", "pm", "path", "--user", user, PACKAGE)
        path = apk_path(self._adb(target, *path_args))
        reported = self._adb(target, "shell", "sha256sum", path)
        digest = one(r"(?m)^([0-9a-f]{64})[ \t]+" + re.escape(path) + r"[ \t]*$", reported,
                     "Installed APK digest could not be verified")
        require(digest == artifact.sha256 and apk_path(self._adb(target, *path_args)) == path,
                "Android installed APK bytes or path changed")

        holders = [self._adb(target, "shell", "cmd", "role", "get-role-holders", "--user", user, "android.app.role."+role)
                   for role in ("DIALER", "SMS", "ASSISTANT")]
        services = self._adb(target, "shell", "pm", "query-services", "--components", "--user", user,
                             "-a", "android.telecom.InCallService", "-p", PACKAGE)
        roles = roles_from(holders, services)

        sessions = []
        for ident, block in self._sessions(target).items():
            local = self.owned
            if local is not None and ident == local.id and not local.commit_attempted:
                require(owned_session_fields(block, target, local.size) == local.created, "Owned session generation changed")
                sessions.append(Session(ident, target.user, PACKAGE, True, local.written_sha256))
            else:
                sessions.append(Session(ident, -1, "", False, None))

        # Once the target is installed, ongoing ordinary app use does not prevent readback.
        calls = recording = archives = jobs = True
        if artifact == self.plan.incumbent:
            calls = quiet_calls(self._adb(target, "shell", "dumpsys", "telephony.registry"),
                                self._adb(target, "shell", "dumpsys", "telecom"))
            recording = quiet_recording(self._adb(target, "shell", "dumpsys", "audio"))
            archives = quiet_archives(self._adb(target, "shell", "dumpsys", "activity", "activities"))
            jobs = all(job_idle(self._adb(target, "shell", "cmd", "jobscheduler", "get-job-state",
                                          "-u", user, PACKAGE, str(job), absent_job=(target.user, job))) for job in JOB_IDS)
        return Observation(target.route, target.user, True, artifact, roles, calls, recording, archives, jobs, tuple(sessions))

    def dump(self, target, service, args, timeout):
        require(service == SERVICE and (args == (COMMAND, "hello") or
                (len(args) == 4 and args[:2] == (COMMAND, "request")
                 and all(re.fullmatch(r"[A-Za-z0-9_-]{1,1024}", word) for word in args[2:]))),
                "Unsupported managed Android dump command")
        end = self.monotonic() + timeout
        self._route(target, follows_dump=True)
        budget = end - self.monotonic()
        require(budget > 0, "Authenticated route check exhausted dump deadline")
        sdk = self._adb(target, "shell", "getprop", "ro.build.version.sdk", timeout=budget,
                        limit=1024, follows_dump=True).strip()
        require(re.fullmatch(r"[1-9][0-9]{0,2}", sdk) and int(sdk) >= 33,
                "Android does not provide a supported user-scoped service dump")
        budget = end - self.monotonic()
        require(budget > 0, "Scoped dump checks exhausted deadline")
        return self._adb(target, "shell", "dumpsys", "activity", "--user", str(target.user), "service", SERVICE,
                         *args, timeout=budget, limit=MAX_DUMP, follows_dump=True).encode("utf-8")

    def create_session(self, target, candidate):
        self._route(target)
        require(candidate == self.plan.candidate and self.sizes is not None
                and self.owned is None and not self._sessions(target), "Android install lane is not ready")
        size = self.sizes[1]
        result = self._adb(target, "shell", "cmd", "package", "install-create", "-r",
                           "--user", str(target.user), "--pkg", PACKAGE, "-S", str(size))
        match = re.fullmatch(r"Success: created install session \[([1-9][0-9]*)\]", result.strip())
        require(match is not None, "Package Manager did not confirm a created session")
        ident = int(match[1])
        sessions = self._sessions(target)
        require(ident in sessions, "Created session cannot be independently verified")
        self.owned = Owned(ident, owned_session_fields(sessions[ident], target, size), size)
        return ident

    def write_session(self, target, session, candidate):
        self._route(target)
        require(candidate == self.plan.candidate and set(self._session(target, session)) == {session}
                and self.owned.written_sha256 is None, "Android install write is outside the owned empty session")

        def stream(source, size):
            require(size == self.owned.size, "Verified candidate size changed")
            result = self._adb(target, "shell", "-T", "cmd", "package", "install-write", "-S", str(size),
                               str(session), "base.apk", "-", timeout=840, stream=source)
            require(result.strip() == f"Success: streamed {size} bytes", "Android did not confirm all staged bytes")

        checked_file(self.candidate, candidate.sha256, stream)
        require(set(self._session(target, session)) == {session}, "Another installer appeared during staging")
        self.owned.written_sha256 = candidate.sha256

    def commit_session(self, target, session, timeout):
        require(0 < timeout <= 30, "Invalid managed Android commit budget")
        deadline = self.monotonic() + timeout
        self._route(target)
        require(set(self._session(target, session)) == {session}
                and self.owned.written_sha256 == self.plan.candidate.sha256, "Staged Android candidate changed")
        budget = deadline - self.monotonic()
        require(budget > 0, "Managed Android commit deadline elapsed")
        self.owned.commit_attempted = True
        result = self._adb(target, "shell", "cmd", "package", "install-commit", str(session), timeout=budget)
        return result.strip() == "Success"

    def abandon_session(self, target, session):
        self._route(target)
        self._session(target, session)
        result = self._adb(target, "shell", "cmd", "package", "install-abandon", str(session))
        require(result.strip() == "Success" and session not in self._sessions(target),
                "Android did not confirm the owned session was abandoned")
        self.owned = None


def make_public_cutover(plan, *, sign, wall=time.time, monotonic=time.monotonic, sleep=time.sleep, **platform_options):
    """Construct the fully guarded host operator. Only explicit preflight/apply calls act."""
    platform = AdbPlatform(plan, monotonic=monotonic, **platform_options)
    return PublicCutover(plan, platform, sign, wall=wall, monotonic=monotonic, sleep=sleep)
