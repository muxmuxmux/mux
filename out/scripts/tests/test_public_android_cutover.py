"""Host-side fixtures. No ADB binary, release files, private keys, or device are used."""

import base64
from dataclasses import replace
import json
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "release-handset"))

from public_cutover import (  # noqa: E402
    Artifact, COMMAND, CommitUnverified, Compatibility, CutoverError, CutoverHeld, DIRECT_SIGNER, DumpTransportLost,
    FRAME, Notice, Observation, PACKAGE, Plan, PublicCutover, Roles, SERVICE, Session, Superseded,
    Target, Wire, frame, reply_frame, request_bytes,
)


OLD = Artifact(PACKAGE, "1.0.200", 2027010100, "a" * 64, DIRECT_SIGNER, False)
NEW = Artifact(PACKAGE, "1.0.201", 2027010101, "b" * 64, DIRECT_SIGNER, False)
OWNER = Target("c" * 64, 0, "d" * 64)
PLAN = Plan(OWNER, OLD, NEW, 79, 4)
EPOCH = "e" * 64
NEW_EPOCH = "f" * 64
ID = "1" * 64
NONCE = "2" * 64
WALL = 1_800_000_000
DER = b"\x30\x44" + b"sample" * 11
ROLES = Roles(True, False, False, True)


def output(record):
    return b"Remote service diagnostic\r\n    " + FRAME + json.dumps(record).encode() + b"\r\n"


def decode(argument):
    return base64.urlsafe_b64decode(argument + "=" * (-len(argument) % 4))


def ready(status, nonce, **values):
    return {"status": status, "nonce": nonce, "store": 79, "graph": 4,
            "connected_bridges": 2, "connected_mail": 1, **values}


class Clock:
    def __init__(self):
        self.seconds = 0.0

    def wall(self):
        return WALL + self.seconds

    def monotonic(self):
        return self.seconds

    def sleep(self, seconds):
        self.seconds += seconds


class FakePlatform:
    def __init__(self, clock):
        self.clock = clock
        self.events = []
        self.signed = []
        self.requests = []
        self.epoch = EPOCH
        self.state = Observation(OWNER.route, OWNER.user, True, OLD, ROLES, True, True, True, True, ())
        self.proof = Compatibility(PLAN, True, True, True, True)
        self.after_grant = None
        self.after_commit = None
        self.after_create = None
        self.after_write = None
        self.grant_hold = None
        self.grant_unavailable = False
        self.hello_missing = 0
        self.postflight = []
        self.commit_error = False
        self.commit_result = True
        self.grant_ttl = 25
        self.lease = True

    def require_lease(self, target):
        if not self.lease or target != OWNER:
            raise CutoverError("Fixture owner lease inactive")

    def sign(self, payload):
        self.signed.append(payload)
        return DER

    def verify(self, plan):
        self.events.append("verify")
        return self.proof

    def observe(self, _target):
        return self.state

    def dump(self, target, service, args, timeout):
        assert target == OWNER and service == SERVICE and 0 < timeout <= 8
        if args == (COMMAND, "hello"):
            if self.hello_missing:
                self.hello_missing -= 1
                return b"Service not registered"
            return output({"status": "hello", "epoch": self.epoch, "enrollment": OWNER.enrollment})
        assert args[:2] == (COMMAND, "request") and len(args) == 4
        decoded = decode(args[2])
        assert decode(args[3]) == DER and decoded in self.signed
        _, verb, epoch, enrollment, operation, nonce, issued, old_code, old_sha, new_code, new_sha = decoded.decode().splitlines()
        assert (epoch, enrollment) == (self.epoch, OWNER.enrollment) and int(issued) == int(self.clock.wall())
        assert (old_code, old_sha, new_code, new_sha) == (str(OLD.code), OLD.sha256, str(NEW.code), NEW.sha256)
        self.events.append(verb)
        self.requests.append((verb, operation, nonce))
        if verb == "preflight":
            return output(ready("ready", nonce))
        if verb == "grant":
            if self.grant_unavailable:
                return output({"status": "unavailable", "nonce": nonce, "reason": "expired"})
            if self.grant_hold:
                return output({"status": "held", "nonce": nonce, "reason": self.grant_hold})
            if self.after_grant:
                self.after_grant()
            return output(ready("granted", nonce, commit_before=int(self.clock.wall() + self.grant_ttl)))
        if verb == "postflight":
            if self.postflight:
                reason = self.postflight.pop(0)
                return output({"status": "held", "nonce": nonce, "reason": reason})
            return output(ready("verified", nonce, connected_bridges=3))
        return output({"status": "cancelled", "nonce": nonce})

    def create_session(self, _target, candidate):
        assert candidate == NEW and not self.state.sessions
        self.events.append("create")
        self.state = replace(self.state, sessions=(Session(7, OWNER.user, PACKAGE, True, None),))
        if self.after_create:
            self.after_create()
        return 7

    def write_session(self, _target, session, candidate):
        assert session == 7 and candidate == NEW
        self.events.append("write")
        self.state = replace(self.state, sessions=(replace(self.state.sessions[0], written_sha256=NEW.sha256),))
        if self.after_write:
            self.after_write()

    def commit_session(self, _target, session, timeout):
        assert session == 7 and 0 < timeout <= 30
        self.events.append("commit")
        if self.commit_error:
            raise TimeoutError("Fixture Package Manager result unknown")
        if not self.commit_result:
            return False
        self.state = replace(self.state, installed=NEW, sessions=())
        self.epoch = NEW_EPOCH
        if self.after_commit:
            self.after_commit()
        return True

    def abandon_session(self, _target, session):
        assert session == 7
        self.events.append("abandon")
        self.state = replace(self.state, sessions=tuple(active for active in self.state.sessions if active.id != session))


class WireTest(unittest.TestCase):
    def test_signed_payload_is_exact_ascii_with_one_final_newline(self):
        expected = "\n".join((COMMAND, "grant", EPOCH, OWNER.enrollment, ID, NONCE, str(WALL),
                              str(OLD.code), OLD.sha256, str(NEW.code), NEW.sha256)) + "\n"
        self.assertEqual(request_bytes(PLAN, "grant", EPOCH, ID, NONCE, WALL), expected.encode("ascii"))

    def test_rejects_invalid_envelopes_and_duplicate_object_fields(self):
        for raw in (b"no live service", output({}) + output({}), b"x" * 65537, FRAME + b"{]",
                    FRAME + b'{"status":"hello","status":"other"}', FRAME + b'{"test":NaN}', FRAME + b"[]"):
            with self.subTest(raw=raw[:48]), self.assertRaises(CutoverError):
                frame(raw)

    def test_correlated_results_are_strict_about_shape_types_and_status(self):
        for record in (
            ready("ready", "3" * 64),
            ready("ready", NONCE, store=True),
            ready("ready", NONCE, connected_mail=0),
            ready("ready", NONCE, irrelevant="field"),
            ready("verified", NONCE),
            {"status": "held", "nonce": NONCE, "reason": "raw provider string"},
            {"status": "held", "nonce": NONCE, "reason": None},
        ):
            with self.subTest(record=record), self.assertRaises(CutoverError):
                reply_frame(output(record), NONCE, "preflight")
        with self.assertRaises(CutoverHeld):
            reply_frame(output({"status": "held", "nonce": NONCE, "reason": "busy"}), NONCE, "preflight")

    def test_poll_reuses_the_signed_tuple_and_new_invocation_uses_fresh_nonce(self):
        clock, arguments, signatures = Clock(), [], []

        def sign(payload):
            signatures.append(payload)
            return DER

        def dump(args, timeout):
            arguments.append(args)
            nonce = decode(args[2]).decode().splitlines()[5]
            if len(arguments) == 1:
                return output({"status": "pending", "nonce": nonce})
            return output(ready("ready", nonce))

        wire = Wire(PLAN, dump, sign, wall=clock.wall, monotonic=clock.monotonic, sleep=clock.sleep)
        wire.request("preflight", EPOCH, ID)
        wire.request("preflight", EPOCH, ID)
        self.assertEqual(len(signatures), 2)
        self.assertEqual(arguments[0], arguments[1])
        self.assertNotEqual(arguments[1], arguments[2])
        self.assertFalse(any("=" in part for part in arguments[0][2:]))

    def test_postflight_repeats_exact_signed_request_after_result_loss(self):
        clock, sent, signed = Clock(), [], []

        def sign(payload):
            signed.append(payload)
            return DER

        def dump(args, _timeout):
            sent.append(args)
            if len(sent) == 1:
                raise DumpTransportLost("fixture dropped result")
            if len(sent) == 2:
                return b"missing frame"
            nonce = decode(args[2]).decode().splitlines()[5]
            return output(ready("verified", nonce))

        wire = Wire(PLAN, dump, sign, wall=clock.wall, monotonic=clock.monotonic, sleep=clock.sleep)
        self.assertEqual(wire.request("postflight", NEW_EPOCH, ID).status, "verified")
        self.assertEqual(len(signed), 1)
        self.assertEqual(sent, [sent[0]] * 3)

    def test_postflight_does_not_recover_a_wrong_nonce_or_retry_a_lost_grant(self):
        clock, calls = Clock(), []
        def bad_nonce(args, _timeout):
            calls.append(args)
            return output(ready("verified", "0" * 64))
        wire = Wire(PLAN, bad_nonce, lambda _: DER, wall=clock.wall, monotonic=clock.monotonic, sleep=clock.sleep)
        with self.assertRaisesRegex(CutoverError, "nonce"):
            wire.request("postflight", NEW_EPOCH, ID)
        self.assertEqual(len(calls), 1)

        def missing(args, _timeout):
            calls.append(args)
            raise DumpTransportLost("fixture dropped grant response")

        wire = Wire(PLAN, missing, lambda _: DER, wall=clock.wall, monotonic=clock.monotonic, sleep=clock.sleep)
        with self.assertRaises(DumpTransportLost):
            wire.request("grant", EPOCH, ID)
        self.assertEqual(len(calls), 2)

    def test_mismatched_enrollment_and_late_reply_are_rejected(self):
        clock = Clock()
        wrong = Wire(PLAN, lambda *_: output({"status": "hello", "epoch": EPOCH, "enrollment": "0" * 64}),
                     lambda _: DER, wall=clock.wall, monotonic=clock.monotonic, sleep=clock.sleep)
        with self.assertRaisesRegex(CutoverError, "enrollment"):
            wrong.hello()

        def late(args, _timeout):
            nonce = decode(args[2]).decode().splitlines()[5]
            clock.sleep(41)
            return output(ready("ready", nonce))

        wire = Wire(PLAN, late, lambda _: DER, wall=clock.wall, monotonic=clock.monotonic, sleep=clock.sleep)
        with self.assertRaisesRegex(CutoverError, "too late"):
            wire.request("preflight", EPOCH, ID)


class OperatorTest(unittest.TestCase):
    def setUp(self):
        self.clock = Clock()
        self.host = FakePlatform(self.clock)
        self.operator = self.make_operator(PLAN)

    def make_operator(self, plan):
        return PublicCutover(plan, self.host, self.host.sign, wall=self.clock.wall,
                             monotonic=self.clock.monotonic, sleep=self.clock.sleep)

    def notice(self, preflight, **fields):
        n = Notice(preflight.operation, NEW.code, NEW.sha256, self.clock.wall())
        return replace(n, **fields)

    def apply(self):
        prepared = self.operator.preflight()
        return self.operator.apply(prepared, self.notice(prepared))

    def test_verified_cutover_has_one_commit_and_a_new_epoch(self):
        result = self.apply()
        self.assertEqual(result.connected_bridges, 3)
        self.assertEqual(self.host.events, ["verify", "preflight", "verify", "create", "write", "grant", "commit", "postflight"])
        self.assertEqual(len({operation for _, operation, _ in self.host.requests}), 1)
        self.assertEqual(len({nonce for _, _, nonce in self.host.requests}), 3)
        with self.assertRaisesRegex(CutoverError, "already"):
            self.operator.preflight()

    def test_rejects_wrong_build_and_scope_before_any_install_operation(self):
        for plan in (
            replace(PLAN, candidate=replace(NEW, code=OLD.code)),
            replace(PLAN, candidate=replace(NEW, debuggable=True)),
            replace(PLAN, candidate=replace(NEW, package="example.invalid")),
            replace(PLAN, candidate=replace(NEW, signer="0" * 64)),
            replace(PLAN, target=replace(OWNER, enrollment="")),
        ):
            with self.subTest(plan=plan), self.assertRaises(CutoverError):
                self.make_operator(plan).preflight()
        self.host.proof = replace(self.host.proof, unchanged_bridge_migrations=False)
        with self.assertRaisesRegex(CutoverError, "ordinary compatibility"):
            self.operator.preflight()
        self.assertNotIn("create", self.host.events)

    def test_rejects_nonempty_or_unknown_session_inventory_and_wrong_user(self):
        for state in (
            replace(self.host.state, sessions=(Session(9, 0, "example.invalid", False, None),)),
            replace(self.host.state, sessions=None),
            replace(self.host.state, user=True),
            replace(self.host.state, authenticated=False),
            replace(self.host.state, jobs_idle=None),
        ):
            old = self.host.state
            self.host.state = state
            with self.assertRaises(CutoverError):
                self.operator.preflight()
            self.host.state = old
        self.assertNotIn("preflight", self.host.events)

    def test_missing_stale_or_misbound_notice_does_not_stage(self):
        prepared = self.operator.preflight()
        for notice in (
            None,
            self.notice(prepared, operation=ID),
            self.notice(prepared, candidate_sha256=OLD.sha256),
            self.notice(prepared, delivered_at=WALL - 1),
        ):
            with self.assertRaisesRegex(CutoverError, "restart notice"):
                self.operator.apply(prepared, notice)
        self.clock.sleep(121)
        with self.assertRaisesRegex(CutoverError, "restart notice"):
            self.operator.apply(prepared, Notice(prepared.operation, NEW.code, NEW.sha256, WALL))
        self.assertNotIn("create", self.host.events)

    def test_competing_sessions_after_grant_only_abandon_owned_session(self):
        other = Session(9, 0, "example.invalid", False, None)
        self.host.after_grant = lambda: setattr(self.host, "state", replace(
            self.host.state, sessions=self.host.state.sessions + (other,)))
        with self.assertRaisesRegex(CutoverError, "session"):
            self.apply()
        self.assertEqual(self.host.events[-2:], ["abandon", "cancel"])
        self.assertEqual(self.host.state.sessions, (other,))
        self.assertNotIn("commit", self.host.events)

    def test_unowned_session_is_never_written_or_abandoned(self):
        self.host.after_create = lambda: setattr(self.host, "state", replace(
            self.host.state, sessions=(replace(self.host.state.sessions[0], operator_owned=False),)))
        with self.assertRaisesRegex(CutoverError, "cleanup could not be verified"):
            self.apply()
        self.assertNotIn("write", self.host.events)
        self.assertNotIn("abandon", self.host.events)

    def test_different_written_payload_abandons_before_grant(self):
        self.host.after_write = lambda: setattr(self.host, "state", replace(
            self.host.state, sessions=(replace(self.host.state.sessions[0], written_sha256=OLD.sha256),)))
        with self.assertRaisesRegex(CutoverError, "staged session"):
            self.apply()
        self.assertEqual(self.host.events[-1], "abandon")
        self.assertNotIn("grant", self.host.events)

    def test_explicit_grant_hold_abandons_without_cancelling_a_nonexistent_grant(self):
        self.host.grant_hold = "busy"
        with self.assertRaises(CutoverHeld):
            self.apply()
        self.assertEqual(self.host.events[-2:], ["grant", "abandon"])
        self.assertNotIn("cancel", self.host.events)

    def test_unavailable_grant_abandons_and_attempts_exact_cancel(self):
        self.host.grant_unavailable = True
        with self.assertRaises(CutoverHeld):
            self.apply()
        self.assertEqual(self.host.events[-2:], ["abandon", "cancel"])
        self.assertNotIn("commit", self.host.events)

    def test_expired_grant_abandons_and_cancels_before_commit(self):
        self.host.grant_ttl = 0
        with self.assertRaisesRegex(CutoverError, "deadline"):
            self.apply()
        self.assertEqual(self.host.events[-2:], ["abandon", "cancel"])
        self.assertNotIn("commit", self.host.events)

    def test_host_fails_closed_when_a_newer_apk_appears(self):
        after = replace(NEW, code=NEW.code + 1, version="1.0.202", sha256="6" * 64)
        self.host.after_grant = lambda: setattr(self.host, "state", replace(self.host.state, installed=after))
        with self.assertRaisesRegex(Superseded, str(after.code)):
            self.apply()
        self.assertNotIn("commit", self.host.events)
        self.assertNotIn("cancel", self.host.events)
        self.assertEqual(self.host.events[-1], "abandon")

    def test_interrupt_before_commit_releases_only_own_session_and_grant(self):
        def interrupt():
            raise KeyboardInterrupt()
        self.host.after_grant = interrupt
        with self.assertRaises(KeyboardInterrupt):
            self.apply()
        self.assertEqual(self.host.events[-2:], ["abandon", "cancel"])
        self.assertNotIn("commit", self.host.events)

    def test_uncertain_commit_never_abandons_cancels_or_retries(self):
        self.host.commit_error = True
        with self.assertRaises(CommitUnverified):
            self.apply()
        self.assertEqual(self.host.events[-1], "commit")
        with self.assertRaisesRegex(CutoverError, "already"):
            self.operator.preflight()
        self.assertEqual(self.host.events.count("commit"), 1)

    def test_unconfirmed_commit_result_fails_closed_even_without_exception(self):
        self.host.commit_result = False
        with self.assertRaises(CommitUnverified):
            self.apply()
        self.assertEqual(self.host.events[-1], "commit")

    def test_postflight_waits_only_on_transient_holds_using_fresh_nonces(self):
        self.host.postflight = ["unready", "busy"]
        self.apply()
        nonces = [nonce for verb, _, nonce in self.host.requests if verb == "postflight"]
        self.assertEqual(len(nonces), 3)
        self.assertEqual(len(set(nonces)), 3)

    def test_postflight_requires_exact_new_package_service_epoch_and_roles(self):
        cases = (
            lambda: setattr(self.host, "epoch", EPOCH),
            lambda: setattr(self.host, "state", replace(self.host.state, installed=replace(NEW, sha256="3" * 64))),
            lambda: setattr(self.host, "state", replace(self.host.state, roles=replace(ROLES, dialer=False))),
        )
        for after in cases:
            with self.subTest(after=after):
                self.setUp()
                self.host.after_commit = after
                with self.assertRaises(CommitUnverified):
                    self.apply()
                self.assertNotIn("postflight", self.host.events)
                self.assertNotIn("cancel", self.host.events)

    def test_postflight_can_wait_for_the_new_service_to_register(self):
        self.host.after_commit = lambda: setattr(self.host, "hello_missing", 2)
        result = self.apply()
        self.assertEqual(self.clock.seconds, 4)
        self.assertEqual(result.store, 79)
        self.assertEqual(self.host.events.count("commit"), 1)
        self.assertEqual(self.host.events.count("postflight"), 1)

    def test_terminal_postflight_identity_error_does_not_retry_or_clear_grant(self):
        self.host.postflight = ["identity", "unready"]
        with self.assertRaisesRegex(CommitUnverified, "Exact candidate is installed"):
            self.apply()
        self.assertEqual(self.host.events.count("postflight"), 1)
        self.assertNotIn("cancel", self.host.events)


if __name__ == "__main__":
    unittest.main()
