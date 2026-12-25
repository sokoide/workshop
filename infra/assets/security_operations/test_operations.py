from dataclasses import replace
import unittest

from operations import (ARTIFACT, BACKUPS, BUILD, REQUEST, Backup, Event, Finding,
                        observations, recovery, release, targets, triage)


class ReleaseTests(unittest.TestCase):
    def setUp(self):
        self.before = {("docs", "canary"): "old", ("docs", "prod"): "old"}
        self.state = self.before.copy()

    def refused(self, request, artifact, approved, build, reason):
        self.assertEqual(release(request, artifact, approved, build, self.state), reason)
        self.assertEqual(self.state, self.before)

    def test_canary_only(self):
        self.assertEqual(release(REQUEST, ARTIFACT, REQUEST, BUILD, self.state), "applied")
        self.assertEqual(self.state, {("docs", "canary"): REQUEST.digest, ("docs", "prod"): "old"})

    def test_changed_bytes(self):
        self.refused(REQUEST, ARTIFACT + b"\n", REQUEST, BUILD, "different-bytes")

    def test_untrusted_build(self):
        for claim in (None, replace(BUILD, issuer="other"),
                      replace(BUILD, builder="pr-builder"), replace(BUILD, workflow="pr/check")):
            with self.subTest(claim=claim):
                self.refused(REQUEST, ARTIFACT, REQUEST, claim, "untrusted-build")

    def test_different_subject(self):
        self.refused(REQUEST, ARTIFACT, REQUEST, replace(BUILD, subject="old"), "different-subject")

    def test_no_approval_and_changed_scope(self):
        self.refused(REQUEST, ARTIFACT, None, BUILD, "needs-approval")
        for req in (replace(REQUEST, environment="prod"), replace(REQUEST, service="billing")):
            self.refused(req, ARTIFACT, REQUEST, BUILD, "needs-approval")
        # Simulate a different, correctly built artifact, with the original approval.
        other_artifact = b"hello\n"
        from hashlib import sha256
        digest = sha256(other_artifact).hexdigest()
        self.refused(replace(REQUEST, digest=digest), other_artifact, REQUEST,
                     replace(BUILD, subject=digest), "needs-approval")


class TriageTests(unittest.TestCase):
    def test_high_severity_depends_on_exposure(self):
        f = Finding("runtime", "yes", "high")
        self.assertEqual(triage(f), "expedite")
        self.assertEqual(triage(replace(f, reach="no")), "record-and-recheck")
        self.assertEqual(triage(replace(f, reach="unknown")), "investigate")

    def test_build_scope_is_not_safe_by_definition(self):
        self.assertEqual(triage(Finding("build", "yes", "high")), "expedite")
        self.assertEqual(triage(Finding("dev", "yes", "high")), "expedite")

    def test_moderate_reachable_policy(self):
        f = Finding("runtime", "yes", "moderate")
        self.assertEqual(triage(f), "schedule")
        self.assertEqual(triage(replace(f, known_exploitation=True)), "expedite")

    def test_invalid_inventory(self):
        for f in (Finding("other", "yes", "high"), Finding("runtime", "other", "high"),
                  Finding("runtime", "yes", "other")):
            with self.assertRaises(ValueError):
                triage(f)


class ObservationTests(unittest.TestCase):
    def test_duplicates_and_scope(self):
        e = Event("evt-17", "docs", "canary", REQUEST.digest, 10)
        events = [e, e, replace(e, origin="evt-18", environment="prod"),
                  replace(e, origin="evt-19", digest="old"),
                  replace(e, origin="evt-20", service="billing")]
        self.assertEqual(observations(events, REQUEST, 10, 14), {"evt-17"})

    def test_time_gap_and_half_open_window(self):
        events = [Event("first", "docs", "canary", REQUEST.digest, 8),
                  Event("last", "docs", "canary", REQUEST.digest, 14)]
        self.assertEqual(observations(events, REQUEST, 10, 14), set())
        self.assertEqual(observations(events, REQUEST, 14, 15), {"last"})
        with self.assertRaises(ValueError):
            observations(events, REQUEST, 12, 11)


class RecoveryTests(unittest.TestCase):
    def test_newest_verified_safe_copy(self):
        self.assertEqual(recovery(BACKUPS, 95), Backup("verified", 90, True, True))
        self.assertIsNone(recovery(BACKUPS, 80))

    def test_targets_and_one_minute_over(self):
        chosen = recovery(BACKUPS, 95)
        self.assertEqual(targets(chosen, 100, 130, 10, 30), (True, True))
        self.assertEqual(targets(chosen, 100, 131, 10, 30), (True, False))
        self.assertEqual(targets(chosen, 100, 130, 9, 30), (False, True))

    def test_invalid_times(self):
        with self.assertRaises(ValueError):
            targets(BACKUPS[0], 100, 99, 10, 30)
