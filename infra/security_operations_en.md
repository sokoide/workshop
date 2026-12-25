# Software Security 4: Release, investigate, recover

> **⏱️ Estimated Time**: Approx. 45 minutes
> **🎯 Level**: Intermediate
> **💻 Environment**: macOS or Linux, Python 3.10+, Make
>
> **💡 Glossary**: [Security and Zero Trust](glossary_en.md#security)

## Goal

A team has fixed its document service. Tests pass, and an AI assistant recommends deploying it. Is that enough? Decide which artifact can be deployed where, which dependency findings need action, and whether a later incident can be safely resolved. Write a brief handoff with the owner, evidence, and unanswered questions.

```mermaid
flowchart LR
    B[Build / dependencies] --> P[Verified provenance]
    P --> G[Release decision]
    A[Scoped approval] --> G
    G --> C[Canary]
    C --> E[Observation records]
    E --> R[Incident decision / restoration]
```

## Prerequisites

- Start at the repository root on macOS or Linux. Python 3.10+ and Make; no containers, credentials, sudo, or Internet access needed for the exercises.
- This chapter assumes basic programming and unit tests, but does not require a running service from previous chapters. All records, identities, and data are fictional.
- [Complete model](assets/security_operations/operations.py), [unit tests](assets/security_operations/test_operations.py), [Makefile](assets/security_operations/Makefile).
- For an actual dependency scanner, container image scanner, SBOM (Software Bill of Materials), and signature verification workflow, see [Supply Chain Security](supply_chain_security_en.md). That lab has its own environment requirements. Here we practice the decisions around the tools.

## Steps

### STEP 1: Separate bytes, build provenance, and permission

```sh
cd infra/assets/security_operations
make demo
# Expected output (first three result lines):
# prod request: needs-approval
# canary request: applied
# canary changed: True prod changed: False
make test
# Expected output: Ran 14 tests ... OK
```

The deployed artifact begins at version A in both environments. Version B is represented by the bytes `hello`. Its SHA-256 digest is checked against a fixed expected value. A separate trusted record describes B's build. The human approval allows only the service `docs`, environment `canary` (limited exposure), and B's exact digest.

| Evidence                                        | Answers                                                   | Does not answer                                                 |
| ----------------------------------------------- | --------------------------------------------------------- | --------------------------------------------------------------- |
| Digest checked against independent expectation  | Are the bytes the ones expected?                          | Who created them?                                               |
| Verified provenance and expected build identity | Was the artifact described by a trusted builder's record? | Is the software free of defects?                                |
| Scoped deployment approval                      | May this artifact change this environment?                | Is it approved for a different service, environment, or digest? |

Read `release`: digest check, trusted build identity, subject check, scope-bound approval, state change. A self-reported claim from the uploader could not establish any trust: `VerifiedBuild` represents the output of an already trusted verifier, and `approved` represents a record from a separate authorizer. Students do not verify an actual signature in this lab.

When a build process can execute untrusted PR content, isolate that job and withhold deployment credentials. Real signature/provenance verification needs a separately managed trust root, expected issuer/builder/workflow and input parameters, and the exact artifact identity. A successful check is not an audit of every source or dependency. Never execute a downloaded artifact merely to test its identity.

### ✅ Checkpoint

- [ ] Predict what changing a byte to `b"hello\n"` does. See `test_changed_bytes`: both deployment states remain unchanged.
- [ ] A different artifact can also have valid provenance. Does that carry over a previous approval? No: `test_no_approval_and_changed_scope` checks both independent conditions.
- [ ] The AI can propose a change; it cannot grant itself new permission. A real authorization layer also checks the approver, expiry, replay, execution-time scope and atomicity; the model lacks these features.

### STEP 2: Prioritize dependency findings using exposure

The SBOM can tell you what components were identified. SCA (Software Composition Analysis) can flag matches with known vulnerabilities. Neither proves that an affected path runs under the deployed configuration. "0 findings" is not "safe"; the inventory or scanner database could be incomplete.

```sh
python3 -B -m unittest -v test_operations.TriageTests
# Expected output: Ran 4 tests ... OK
```

| Version-matched finding                              | Exposure | Queue              |
| ---------------------------------------------------- | -------- | ------------------ |
| High severity, runtime dependency                    | Yes      | expedite           |
| High severity, build dependency                      | Yes      | expedite           |
| High severity, runtime dependency                    | Unknown  | investigate        |
| High severity, documented no reachable affected path | No       | record-and-recheck |
| Moderate severity, reachable, no known exploitation  | Yes      | schedule           |

A build/development dependency is not automatically safe. The CI environment has its own input paths and credentials. "Investigate" may itself require urgent action. Real triage includes vulnerability details, asset impact, known exploitation, mitigation, owner, due date, and evidence. This small table is not a severity standard or a production policy.

**Change an independently reviewed requirement.** Suppose the team decides that reachable moderate findings also go to `expedite`. Change the expectation first, in a disposable copy. Keep the same terminal and work only in the scratch directory.

```sh
origin=$PWD
work=$(mktemp -d)
cp operations.py test_operations.py "$work/"
cd "$work"
python3 -B - <<'PY'
from pathlib import Path
p = Path("test_operations.py")
s = p.read_text()
p.write_text(s.replace('triage(f), "schedule"', 'triage(f), "expedite"'))
PY
python3 -B -m unittest -v test_operations.TriageTests.test_moderate_reachable_policy
# Expected output: FAIL (schedule != expedite); exit 1
```

Now change the implementation, not the new expectation. In your scratch copy of `operations.py`, change the final `return "schedule"` in `triage` to `return "expedite"`.

```sh
python3 -B -m unittest -v test_operations
# Expected output: Ran 14 tests ... OK
```

### ✅ Checkpoint

- [ ] Before changing production policy, which other observations must be retained? Owner, scope, rationale, conditions for reassessment, and independent review.
- [ ] Does the stricter policy make a previously unknown finding known? No; the investigation remains necessary.
- [ ] Return to the original directory using `cd "$origin"`. The repository files should still have their original contents.

### STEP 3: Count evidence rather than dashboards and choose a recovery point

**Predict** whether a copy from minute 98 that passed a restore drill is eligible when the last known good point is 95. Filter the table below before running the tests.

```sh
cd "$origin"
python3 -B -m unittest -v test_operations.ObservationTests test_operations.RecoveryTests
# Expected output: Ran 5 tests ... OK
make demo
# Expected output (last three lines):
# matching original events: evt-17
# restore: verified loss: 10
# RPO/RTO met: True True
```

After the B canary release, two dashboards display the same event `evt-17`. Another event comes from production. Only one distinct original event matches the target environment, service, B's digest, and the time interval [10, 14). Different IDs are not necessarily independent observations. A graph of topology can narrow investigation candidates; an edge from minute 8 to minute 14 could summarize just two events outside [10, 14). Check original records. Missing telemetry does not prove nothing happened.

Write three separate lines: **observed** (one matching origin ID), **hypothesis** (B may be involved), and **next action** (compare B/A failure rates with request counts; check configuration, sampling, and missing records). A temporary rollout pause does not require a definitive diagnosis.

The outage begins at minute 100; the last known good data point is minute 95. Available backup metadata:

| Data recoverable through | Trusted source | Tested restore |
| ------------------------ | -------------- | -------------- |
| 98                       | yes            | yes            |
| 95                       | no             | yes            |
| 94                       | yes            | no             |
| 90                       | yes            | yes            |

Choose 90, not the newest copy. The model assesses recovery point objective (RPO: tolerated loss of data measured in time) and recovery time objective (RTO: tolerated time to resume service). With the exercise's outage start and resumption at minute 130, loss is 10 minutes and downtime 30 minutes. Both meet 10/30-minute objectives exactly. A real recovery includes independent verification of restored business data, access controls, deletion obligations, secrets, monitoring and dependent systems. No actual backups are restored here.

### ✅ Checkpoint

- [ ] Would minute 94 be eligible if its isolated restore drill passed? Yes, provided the trusted and last-known-good conditions still held.
- [ ] If reopening at minute 131 misses the RTO, is recovery forbidden? No; escalate the missed objective while safely recovering.
- [ ] If no copy qualifies, stop choosing automatically and escalate. Do not select an untrusted copy just to meet a deadline.

### STEP 4: Make a release decision on paper

A support feature would send diagnostics from the document service to an outside maintenance provider. The useful fields are ticket ID, application version, and error category. The proposed message also carries document text and device ID. Users cannot review it before sending, secondary use by the provider is unknown, and an on/off switch affects new transfers only. A library vendor has announced that support for its version will end in two months. The AI recommends proceeding.

Choose release, narrow, or hold for each change. Fill a paper decision record before reading the sample.

| Question                     | Sample decision and evidence                                                                                                                                                                                                                     |
| ---------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Privacy and users            | Hold automatic transfer; make fields and recipients visible, minimize to needed fields, and test that normal support still works without sharing. A ticket ID may still be personal data.                                                        |
| Third party                  | Confirm permitted purpose, retention, copies/deletion, incident contact and subcontractors before transfer. Turning off new transfers cannot recall old copies.                                                                                  |
| End of life                  | Record the dependency version, support deadline, product owner, migration and verified replacement or time-limited exception plan; assess affected shipped versions, not just today's source tree.                                               |
| Product vulnerability report | Route a synthetic report to the Product Security Incident Response Team (PSIRT) or equivalent; record receipt, affected versions and evidence, workaround, fix, coordinated user notice, and closure criteria. No real contact in this exercise. |
| AI agent                     | Separate proposal, approval, execution, and independent verification. Instructions in logs or documents cannot grant tool permissions. Bind approval to the specific effect and check the observed result.                                       |

For each decision add an accountable owner, a due date, verification evidence, any remaining unknowns, and the condition for reopening. An urgent deadline is not an excuse to suppress unknowns. This is practice in engineering governance, not legal or compliance advice.

### ✅ Checkpoint

- [ ] The user who declines sharing must still be able to contact support.
- [ ] A signed notice from a vendor is not the same thing as verified deletion by a third party.
- [ ] A removed diagnostic field does not prove it disappeared from already shipped versions or historical copies.
- [ ] An AI recommendation has no authority unless an independent policy and authorizer permit the exact effect.

## What you learned

- Artifact integrity, provenance, and permission answer different questions.
- Dependency triage depends on verified exposure, not just a scanner score or runtime/development labels.
- Deduplication, comparable denominators, and explicit uncertainty help incident response.
- Restore evidence matters more than newness. RPO and RTO are objectives, not permission to take unsafe shortcuts.
- Product security continues after release: privacy, supplier lifecycle, vulnerability reports, and controlled automation are part of engineering.

Continue with the tool-based [Supply Chain Security](supply_chain_security_en.md) and [Web Security Defense](web_security_defense_en.md) labs.

## Troubleshooting

| Symptom                                                           | Cause and fix                                                                                                                      |
| ----------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| Python cannot import operations                                   | Run in the specified asset directory.                                                                                              |
| The changed expectation passes before changing the implementation | Check whether you are in the scratch copy with the original policy. The source policy and the new expectation must differ for RED. |
| More than one matching event                                      | Check original IDs, target environment, digest, and half-open time window.                                                         |
| No recovery candidate                                             | Expected when all copies are too new, untrusted, or untested; obtain a valid independent restore candidate before resuming.        |

## Cleanup

The supplied demo and tests operate only in memory. If you created the isolated copy in STEP 2, verify its location and remove only that disposable copy's two files.

```sh
printf '%s\n' "$work"
# Expected output: the temporary path stored in work in STEP 2
rm "$work/operations.py" "$work/test_operations.py"
rmdir "$work"
```

No containers, cloud resources, or services to stop. No production claims or data were used.

## References

- [NIST Secure Software Development Framework (SSDF), SP 800-218](https://csrc.nist.gov/pubs/sp/800/218/final)
- [SLSA v1.2: Verifying artifacts](https://slsa.dev/spec/v1.2/verifying-artifacts)
- [Sigstore: Verifying signatures](https://docs.sigstore.dev/cosign/verifying/verify/)
- [NIST SP 800-61 Rev.3: Incident response](https://csrc.nist.gov/pubs/sp/800/61/r3/final)
- [NIST SP 800-34 Rev.1: Contingency planning](https://csrc.nist.gov/pubs/sp/800/34/r1/upd1/final)
