"""Document-service release and incident exercise; all data is fictional.

No executable files, network, credentials, cloud calls, or signature parser.
"""
from dataclasses import dataclass, replace
from hashlib import sha256


ARTIFACT = b"hello"
# An independent trusted manifest for this fixture, not supplied by the upload.
EXPECTED_DIGEST = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"


@dataclass(frozen=True)
class Effect:
    service: str
    environment: str
    digest: str


@dataclass(frozen=True)
class VerifiedBuild:
    subject: str
    issuer: str
    builder: str
    workflow: str


REQUEST = Effect("docs", "canary", EXPECTED_DIGEST)
BUILD = VerifiedBuild(EXPECTED_DIGEST, "ci-issuer", "release-builder", "release/v3")


def release(request, artifact, approved, build, deployed):
    """approved and build stand for records from independent trusted components."""
    if sha256(artifact).hexdigest() != request.digest:
        return "different-bytes"
    if build is None or (build.issuer, build.builder, build.workflow) != (
            "ci-issuer", "release-builder", "release/v3"):
        return "untrusted-build"
    if build.subject != request.digest:
        return "different-subject"
    if approved is None or request != approved:
        return "needs-approval"
    deployed[request.service, request.environment] = request.digest
    return "applied"


@dataclass(frozen=True)
class Finding:
    scope: str  # runtime, build, dev
    reach: str  # yes, no, unknown: assessed in the relevant environment
    severity: str  # high or moderate in this example
    known_exploitation: bool = False


def triage(finding):
    """Prioritize already version-matched findings; not a vulnerability scanner."""
    if finding.scope not in {"runtime", "build", "dev"}:
        raise ValueError("unknown scope")
    if finding.reach not in {"yes", "no", "unknown"}:
        raise ValueError("unknown reach")
    if finding.severity not in {"high", "moderate"}:
        raise ValueError("unknown severity")
    if finding.reach == "unknown":
        return "investigate"
    if finding.reach == "no":
        return "record-and-recheck"
    if finding.severity == "high" or finding.known_exploitation:
        return "expedite"
    return "schedule"


@dataclass(frozen=True)
class Event:
    origin: str  # original event ID retained by downstream copies
    service: str
    environment: str
    digest: str
    minute: int


def observations(events, effect, start, end):
    """Filter original samples, not aggregate edge intervals; half-open window."""
    if start >= end:
        raise ValueError("invalid window")
    return {
        e.origin for e in events
        if (e.service, e.environment, e.digest) ==
        (effect.service, effect.environment, effect.digest)
        and start <= e.minute < end
    }


@dataclass(frozen=True)
class Backup:
    name: str
    data_through: int
    trusted: bool
    drill_ok: bool


def recovery(backups, last_good):
    return max((b for b in backups if b.data_through <= last_good
                and b.trusted and b.drill_ok),
               key=lambda b: b.data_through, default=None)


def targets(backup, outage, ready, rpo, rto):
    if min(rpo, rto) < 0 or not backup.data_through <= outage <= ready:
        raise ValueError("invalid time or objective")
    return outage - backup.data_through <= rpo, ready - outage <= rto


BACKUPS = (Backup("verified", 90, True, True), Backup("untested", 94, True, False),
           Backup("untrusted", 95, False, True), Backup("too-recent", 98, True, True))


def demo():
    state = {("docs", "prod"): "previous-approved-release",
             ("docs", "canary"): "previous-approved-release"}
    print("prod request:", release(replace(REQUEST, environment="prod"), ARTIFACT,
                                   REQUEST, BUILD, state))
    print("canary request:", release(REQUEST, ARTIFACT, REQUEST, BUILD, state))
    print("canary changed:", state["docs", "canary"] == EXPECTED_DIGEST,
          "prod changed:", state["docs", "prod"] == EXPECTED_DIGEST)
    f = Finding("runtime", "yes", "high")
    print("triage reachable/unknown/build:",
          triage(f), triage(replace(f, reach="unknown")), triage(replace(f, scope="build")))
    evt = Event("evt-17", "docs", "canary", EXPECTED_DIGEST, 10)
    events = [evt, evt, replace(evt, origin="evt-18", environment="prod")]
    print("matching original events:", ",".join(sorted(observations(events, REQUEST, 10, 14))))
    chosen = recovery(BACKUPS, 95)
    assert chosen is not None
    print("restore:", chosen.name, "loss:", 100 - chosen.data_through)
    print("RPO/RTO met:", *targets(chosen, 100, 130, 10, 30))


if __name__ == "__main__":
    demo()
