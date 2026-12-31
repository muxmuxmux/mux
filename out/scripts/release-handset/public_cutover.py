"""Host protocol for ordinary public Direct updates. Importing this module takes no actions.

An explicitly selected operator supplies the paired transport, enrolled P-256 signer, offline
verification and Package Manager operations. The operator must qualify those operations on the
target Android build before enabling the route. This module provides no ADB or signer defaults.
"""

import base64
from dataclasses import dataclass
import json
import math
import re
import secrets
import time
from typing import Protocol


PACKAGE = "io.most.app"
SERVICE = PACKAGE + "/.MostService"
DIRECT_SIGNER = "2a03a6b9b0db31d7cbbc2d384ae7643d63c03f1be34635d322de0298b2176db3"
FRAME = b"MUX_CUTOVER_V1 "
COMMAND = "mux-cutover-v1"
HEX = re.compile(r"[0-9a-f]{64}")
MAX_CODE = 2**63 - 1
MAX_DUMP = 64 * 1024
MAX_FRAME = 4096
SUCCESS = {"preflight": "ready", "grant": "granted", "postflight": "verified", "cancel": "cancelled"}
REASONS = {"busy", "unready", "binding", "conflict", "identity", "expired"}


class CutoverError(RuntimeError):
    pass


class MissingFrame(CutoverError):
    pass


class DumpTransportLost(CutoverError):
    pass


class CutoverHeld(CutoverError):
    def __init__(self, status, reason):
        self.status = status
        self.reason = reason
        super().__init__(f"Managed update {status}" + (f" ({reason})" if reason else ""))


class Superseded(CutoverError):
    pass


class CommitUnverified(CutoverError):
    """Package Manager was invoked. A fresh readback is required before any retry."""


def require(condition, message):
    if not condition:
        raise CutoverError(message)


def hex_id(value):
    return isinstance(value, str) and HEX.fullmatch(value) is not None


def positive(value, maximum=MAX_CODE):
    return type(value) is int and 1 <= value <= maximum


def base64url(data):
    return base64.urlsafe_b64encode(data).rstrip(b"=").decode("ascii")


def unique_fields(fields):
    record = dict(fields)
    require(len(fields) == len(record), "Duplicate fields in managed update response")
    return record


def invalid_constant(_):
    raise CutoverError("Invalid JSON number in managed update response")


def frame(output):
    require(type(output) is bytes and len(output) <= MAX_DUMP, "Invalid managed update dump size")
    lines = [line.lstrip(b" \t").rstrip(b"\r") for line in output.split(b"\n")]
    matches = [line[len(FRAME):] for line in lines if line.startswith(FRAME)]
    if not matches:
        raise MissingFrame("Managed update service response is absent")
    require(len(matches) == 1 and 0 < len(matches[0]) <= MAX_FRAME, "Expected one managed update response")
    try:
        record = json.loads(matches[0].decode("utf-8"), object_pairs_hook=unique_fields,
                            parse_constant=invalid_constant)
    except (ValueError, RecursionError) as error:
        raise CutoverError("Malformed managed update response") from error
    require(type(record) is dict, "Managed update response must be an object")
    return record


@dataclass(frozen=True)
class Artifact:
    package: str
    version: str
    code: int
    sha256: str
    signer: str
    debuggable: bool


@dataclass(frozen=True)
class Target:
    """An independently checked owner route, Android user, and local app enrollment."""
    route: str
    user: int
    enrollment: str


@dataclass(frozen=True)
class Plan:
    target: Target
    incumbent: Artifact
    candidate: Artifact
    store: int
    graph: int


@dataclass(frozen=True)
class Compatibility:
    """Returned by the operator after verifying exact artifacts and offline source/rehearsal evidence."""
    plan: Plan
    unchanged_store_graph: bool
    unchanged_sqlite: bool
    unchanged_bridge_migrations: bool
    rollback_verified: bool


@dataclass(frozen=True)
class Roles:
    dialer: bool
    sms: bool
    assistant: bool
    in_call_service: bool


@dataclass(frozen=True)
class Session:
    id: int
    user: int
    package: str
    operator_owned: bool
    written_sha256: str | None


@dataclass(frozen=True)
class Observation:
    route: str
    user: int
    authenticated: bool
    installed: Artifact
    roles: Roles
    calls_idle: bool
    recording_idle: bool
    archives_idle: bool
    jobs_idle: bool
    sessions: tuple[Session, ...]


@dataclass(frozen=True)
class Readiness:
    store: int
    graph: int
    connected_bridges: int
    connected_mail: int


@dataclass(frozen=True)
class Reply:
    status: str
    readiness: Readiness | None = None
    commit_before: int | None = None


def request_bytes(plan, verb, epoch, operation, nonce, issued):
    require(verb in SUCCESS and all(map(hex_id, (epoch, operation, nonce, plan.target.enrollment))),
            "Invalid managed update request identifiers")
    require(positive(issued), "Invalid managed update issue time")
    old, new = plan.incumbent, plan.candidate
    require(positive(old.code) and positive(new.code) and new.code > old.code
            and hex_id(old.sha256) and hex_id(new.sha256) and old.sha256 != new.sha256,
            "Invalid managed update artifact binding")
    return ("\n".join((COMMAND, verb, epoch, plan.target.enrollment, operation, nonce, str(issued),
                       str(old.code), old.sha256, str(new.code), new.sha256)) + "\n").encode("ascii")


def reply_frame(output, nonce, verb):
    record = frame(output)
    status = record.get("status")
    basic = {"status", "nonce"}
    require(record.get("nonce") == nonce, "Managed update response nonce does not match")
    if status == "pending":
        require(record.keys() == basic, "Unexpected pending response fields")
        return Reply(status)
    if status in ("held", "unavailable"):
        reason = record.get("reason")
        require(record.keys() <= basic | {"reason"}
                and ("reason" not in record or (type(reason) is str and reason in REASONS)),
                "Invalid managed update hold reason")
        raise CutoverHeld(status, reason)
    require(status == SUCCESS[verb], "Unexpected managed update response status")
    if status == "cancelled":
        require(record.keys() == basic, "Unexpected cancel response fields")
        return Reply(status)
    fields = ("store", "graph", "connected_bridges", "connected_mail")
    expected = basic | set(fields) | ({"commit_before"} if status == "granted" else set())
    require(record.keys() == expected and all(positive(record[field]) for field in fields),
            "Invalid managed update readiness receipt")
    deadline = record.get("commit_before")
    require(status != "granted" or positive(deadline), "Invalid managed update grant deadline")
    return Reply(status, Readiness(*(record[field] for field in fields)), deadline)


class Wire:
    """One authenticated dump channel and an externally managed enrolled P-256 signer."""

    def __init__(self, plan, dump, sign, *, wall=time.time, monotonic=time.monotonic, sleep=time.sleep):
        self.plan = plan
        self.dump = dump
        self.sign = sign
        self.wall = wall
        self.monotonic = monotonic
        self.sleep = sleep

    def hello(self):
        record = frame(self.dump((COMMAND, "hello"), 8.0))
        require(record.keys() == {"status", "epoch", "enrollment"} and record["status"] == "hello"
                and hex_id(record["epoch"]) and record["enrollment"] == self.plan.target.enrollment,
                "Managed update enrollment or service epoch is unavailable")
        return record["epoch"]

    def request(self, verb, epoch, operation, *, until=None):
        expires = self.monotonic() + 40
        if until is not None:
            expires = min(expires, until)
        nonce = secrets.token_hex(32)
        payload = request_bytes(self.plan, verb, epoch, operation, nonce, int(self.wall()))
        signature = self.sign(payload)
        require(type(signature) is bytes and 64 <= len(signature) <= 80 and signature[:1] == b"\x30",
                "The enrolled signer did not return a DER ECDSA signature")
        args = (COMMAND, "request", base64url(payload), base64url(signature))
        while True:
            remaining = expires - self.monotonic()
            require(remaining > 0, "Managed update readiness request expired")
            try:
                output = self.dump(args, min(remaining, 8.0))
                require(self.monotonic() < expires, "Managed update readiness response arrived too late")
                reply = reply_frame(output, nonce, verb)
            except (MissingFrame, DumpTransportLost):
                if verb != "postflight":
                    raise
                # The app can replay the verified response for these exact signed bytes.
                # Do not ask it to execute another postflight if the first result was lost.
            else:
                if reply.status != "pending":
                    return reply
            self.sleep(min(0.25, max(0, expires - self.monotonic())))


class Platform(Protocol):
    """OS and artifact evidence from the same explicitly leased paired owner route.

    The concrete operator checks Package Manager, signed files and source proofs. Its write method
    stages the exact verified bytes and subsequently attests them on the owned session. Commit
    returns true only on a confirmed Package Manager success. Abandon rechecks exact uncommitted
    session ownership even after a newer package is installed. Missing evidence fails closed.
    """

    def require_lease(self, target: Target) -> None: ...
    def verify(self, plan: Plan) -> Compatibility: ...
    def observe(self, target: Target) -> Observation: ...
    def dump(self, target: Target, service: str, args: tuple[str, ...], timeout: float) -> bytes: ...
    def create_session(self, target: Target, candidate: Artifact) -> int: ...
    def write_session(self, target: Target, session: int, candidate: Artifact) -> None: ...
    def commit_session(self, target: Target, session: int, timeout: float) -> bool: ...
    def abandon_session(self, target: Target, session: int) -> None: ...


@dataclass(frozen=True)
class Preflight:
    operation: str
    epoch: str
    roles: Roles
    readiness: Readiness
    issued: float


@dataclass(frozen=True)
class Notice:
    """Created by the operator after it gives the actual restart notice."""
    operation: str
    candidate_code: int
    candidate_sha256: str
    delivered_at: float


class PublicCutover:
    """Explicit, single-owner ordinary update. No command runs until the operator calls it."""

    def __init__(self, plan, platform: Platform, sign, *, wall=time.time, monotonic=time.monotonic, sleep=time.sleep):
        self.plan = plan
        self.platform = platform
        self.wall = wall
        self.monotonic = monotonic
        self.sleep = sleep
        self.wire = Wire(plan, self._dump, sign, wall=wall, monotonic=monotonic, sleep=sleep)
        self.prepared = None
        self.commit_invoked = False
        self.candidate_observed = False

    def _dump(self, args, timeout):
        self.platform.require_lease(self.plan.target)
        return self.platform.dump(self.plan.target, SERVICE, args, timeout)

    def _verify(self):
        self.platform.require_lease(self.plan.target)
        plan = self.plan
        require(hex_id(plan.target.route) and type(plan.target.user) is int and plan.target.user >= 0
                and hex_id(plan.target.enrollment), "No verified owner route and opted-in enrollment")
        for artifact in (plan.incumbent, plan.candidate):
            require(artifact.package == PACKAGE and artifact.debuggable is False and artifact.signer == DIRECT_SIGNER
                    and hex_id(artifact.sha256) and positive(artifact.code) and type(artifact.version) is str
                    and re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", artifact.version),
                    "Managed cutover requires verified public Direct packages")
        require(plan.candidate.code > plan.incumbent.code and plan.candidate.sha256 != plan.incumbent.sha256,
                "Managed cutover requires a different, strictly newer APK")
        proof = self.platform.verify(plan)
        require(isinstance(proof, Compatibility) and proof.plan == plan and positive(plan.store) and positive(plan.graph)
                and all(flag is True for flag in (proof.unchanged_store_graph, proof.unchanged_sqlite,
                                                  proof.unchanged_bridge_migrations, proof.rollback_verified)),
                "Exact ordinary compatibility and rollback custody are required")

    def _observe(self, expected):
        target = self.plan.target
        self.platform.require_lease(target)
        state = self.platform.observe(target)
        require(isinstance(state, Observation) and state.authenticated is True and state.route == target.route
                and type(state.user) is int and state.user == target.user, "Android owner transport or user changed")
        require(isinstance(state.installed, Artifact) and positive(state.installed.code)
                and type(state.installed.debuggable) is bool, "Android installed package evidence is incomplete")
        if state.installed.code > expected.code:
            raise Superseded(f"Android already reports newer version code {state.installed.code}")
        require(state.installed == expected, "Android installed APK or signing identity changed")
        role = state.roles
        require(isinstance(role, Roles)
                and all(type(flag) is bool for flag in (role.dialer, role.sms, role.assistant, role.in_call_service)),
                "Android package roles could not be verified")
        require(type(state.sessions) is tuple and all(isinstance(session, Session) and positive(session.id)
                for session in state.sessions), "Android active install sessions could not be verified")
        return state

    def _owned(self, session, session_id):
        return (session.id == session_id and type(session.user) is int and session.user == self.plan.target.user
                and session.package == PACKAGE and session.operator_owned is True)

    def _before(self, roles=None, session_id=None, written=True):
        state = self._observe(self.plan.incumbent)
        require(roles is None or state.roles == roles, "Android package roles changed")
        require(all(flag is True for flag in (state.calls_idle, state.recording_idle, state.archives_idle,
                                              state.jobs_idle)), "Android has active or unverified work")
        if session_id is None:
            require(not state.sessions, "Another Android install session is active")
        else:
            require(len(state.sessions) == 1 and self._owned(state.sessions[0], session_id)
                    and state.sessions[0].written_sha256 == (self.plan.candidate.sha256 if written else None),
                    "Owned exact staged session is missing or competing")
        return state.roles

    def _readiness(self, reply, previous=None):
        ready = reply.readiness
        require(ready is not None and (ready.store, ready.graph) == (self.plan.store, self.plan.graph),
                "Live Store or Graph schema does not match ordinary compatibility proof")
        if previous is not None:
            require(ready.connected_bridges >= previous.connected_bridges
                    and ready.connected_mail >= previous.connected_mail, "Previously ready connections are missing")
        return ready

    def preflight(self):
        require(not self.commit_invoked, "An Android commit already needs readback or has finished")
        self.prepared = None
        self._verify()
        roles = self._before()
        epoch = self.wire.hello()
        operation = secrets.token_hex(32)
        result = self.wire.request("preflight", epoch, operation)
        ready = self._readiness(result)
        self._before(roles)
        require(self.wire.hello() == epoch, "Incumbent service restarted during readiness checks")
        self.prepared = Preflight(operation, epoch, roles, ready, self.wall())
        return self.prepared

    def _abort(self, prepared, session, requested_grant):
        state = self._observe(self.plan.incumbent)
        if session is not None:
            matches = [active for active in state.sessions if active.id == session]
            require(not matches or len(matches) == 1 and self._owned(matches[0], session),
                    "Cannot prove ownership of the Android session to abandon")
            if matches:
                self.platform.require_lease(self.plan.target)
                self.platform.abandon_session(self.plan.target, session)
                state = self._observe(self.plan.incumbent)
                require(all(active.id != session for active in state.sessions), "Owned session did not abandon")
        if requested_grant:
            require(self.wire.hello() == prepared.epoch, "Cannot cancel a grant from a different service epoch")
            self.wire.request("cancel", prepared.epoch, prepared.operation)

    def apply(self, prepared, notice):
        require(prepared is not None and prepared is self.prepared and not self.commit_invoked,
                "No live prepared managed update")
        now = self.wall()
        require(isinstance(notice, Notice) and notice.operation == prepared.operation
                and notice.candidate_code == self.plan.candidate.code
                and notice.candidate_sha256 == self.plan.candidate.sha256
                and type(notice.delivered_at) in (int, float) and math.isfinite(notice.delivered_at)
                and prepared.issued <= notice.delivered_at <= now
                and now - notice.delivered_at <= 120 and now - prepared.issued <= 150,
                "Actual restart notice is absent, stale or for another update")
        self.prepared = None
        target, candidate = self.plan.target, self.plan.candidate
        session, requested_grant = None, False
        self._verify()
        self._before(prepared.roles)
        try:
            self.platform.require_lease(target)
            session = self.platform.create_session(target, candidate)
            require(positive(session), "Package Manager did not return an owned session ID")
            self._before(prepared.roles, session, written=False)
            self.platform.require_lease(target)
            self.platform.write_session(target, session, candidate)
            self._before(prepared.roles, session)
            require(self.wire.hello() == prepared.epoch, "Incumbent service restarted before grant")
            requested_grant = True
            start = self.monotonic()
            try:
                grant = self.wire.request("grant", prepared.epoch, prepared.operation)
            except CutoverHeld as error:
                if error.status == "held":
                    requested_grant = False
                raise
            baseline = self._readiness(grant, prepared.readiness)
            remaining = grant.commit_before - self.wall()
            require(0 < remaining <= 35, "Managed update commit deadline is expired or invalid")
            deadline = min(self.monotonic() + remaining, start + 30)
            self._before(prepared.roles, session)
            require(self.wire.hello() == prepared.epoch, "Incumbent service restarted after grant")
            self.platform.require_lease(target)
            remaining = min(deadline - self.monotonic(), grant.commit_before - self.wall())
            require(remaining > 0, "Managed update grant expired before commit")
            self.commit_invoked = True
            require(self.platform.commit_session(target, session, remaining) is True,
                    "Android did not confirm the Package Manager commit")
            return self._postflight(prepared, baseline, start + 600)
        except (Exception, KeyboardInterrupt) as error:
            if isinstance(error, Superseded):
                if not self.commit_invoked and positive(session):
                    try:
                        self.platform.require_lease(target)
                        self.platform.abandon_session(target, session)
                    except Exception as abort_error:
                        raise Superseded(f"{error}; owned session cleanup could not be verified") from abort_error
                raise
            if self.commit_invoked:
                message = ("Exact candidate is installed; managed update postflight could not be verified"
                           if self.candidate_observed else
                           "Package Manager was invoked; require exact readback before further action")
                raise CommitUnverified(message) from error
            if positive(session) or requested_grant:
                try:
                    self._abort(prepared, session if positive(session) else None, requested_grant)
                except Exception as abort_error:
                    raise CutoverError("Managed update stopped and its cleanup could not be verified") from abort_error
            raise

    def _postflight(self, prepared, baseline, expires):
        while self.monotonic() < expires:
            state = self._observe(self.plan.candidate)
            self.candidate_observed = True
            require(state.roles == prepared.roles and not state.sessions,
                    "Android roles changed or an install session still owns custody")
            try:
                epoch = self.wire.hello()
            except (MissingFrame, DumpTransportLost):
                self.sleep(min(2, max(0, expires - self.monotonic())))
                continue
            require(epoch != prepared.epoch, "Managed update still reports the incumbent service epoch")
            try:
                reply = self.wire.request("postflight", epoch, prepared.operation, until=expires)
            except CutoverHeld as error:
                if error.status != "held" or error.reason not in ("busy", "unready"):
                    raise
                self.sleep(min(2, max(0, expires - self.monotonic())))
                continue
            ready = self._readiness(reply, baseline)
            state = self._observe(self.plan.candidate)
            require(state.roles == prepared.roles and not state.sessions,
                    "Android roles or Package Manager session changed during readback")
            return ready
        raise CutoverError("Managed update postflight deadline elapsed")
