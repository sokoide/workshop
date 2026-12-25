# Software Security Part 3: Platform, Isolation, and Resilience

> **⏱️ Estimated Time**: Approx. 40 minutes
> **🎯 Level**: Intermediate
> **💻 Environment**: Linux or macOS (Python 3.10+)
>
> **💡 Glossary**: [Networking](glossary_en.md#network), [Container](glossary_en.md#container), [Security](glossary_en.md#security), [Rate limiting](glossary_en.md#rate-limiting)

## Goal

The document service needs a preview worker. It reads an authorized document, creates a temporary preview, and returns a result. What happens if the worker has a bug, if requests pile up, or if a backup contains expired documents?

```mermaid
flowchart LR
  U["User"] --> G["Gateway: admission"]
  G --> A["Document API: object authorization"]
  A --> Q["Bounded queue"]
  Q --> W["Worker: service identity, OS limits"]
  W -->|"allowed connection"| A
  W --> F["Temporary output"]
  A --> B["Backup: preserve expiry"]
```

Distinguish independent protections and use negative as well as positive checks:

- Connection policy is not authentication or authorization.
- Process permissions are not resource budgets.
- Queue capacity is not a request-rate limit; retries must respect tenant-scoped idempotency.
- Retention means deciding when records stop being usable, not promising physical erasure.

## Prerequisites

- [ ] Python 3.10+ (standard library only)
- [ ] Linux or macOS for the real file-size-limit check; the policy and service models also run on Windows
- [ ] Read the [container runtime](container_runtime_en.md) and [Zero Trust](zero_trust_en.md) introductions if unfamiliar with isolation and identity. No installations from those chapters are required.

No network, platform credentials, cloud costs, elevated privileges, or real documents. Start in the repository root. The [complete source files](assets/security_platform/) are intentionally small educational models, not production-ready implementations.

## Steps

### STEP 1: Separate network reachability from identity

Ask what each layer actually proves:

| Layer                | Purpose                                                                | What it cannot establish alone                  |
| -------------------- | ---------------------------------------------------------------------- | ----------------------------------------------- |
| DNS and routing      | Locate and reach a destination; VLAN separates L2 domains              | Server identity or object permission            |
| Connection filtering | Allow traffic by direction, protocol and port                          | User access to a document                       |
| TLS/mTLS             | Authenticate the intended communication peer when configured correctly | Permission to read a particular document        |
| Document API         | Check principal, resource and operation                                | Restrict a compromised process's OS permissions |

For two distinct Pods, a new connection under Kubernetes NetworkPolicy needs permission in both directions: source egress and destination ingress. Each direction is independent. Policies selecting a Pod for a direction combine their allowed traffic as a **union**, not by order. If no policy selects a Pod for that direction, NetworkPolicy does not restrict it. A selected Pod with an empty allowed set is different.

Predict the answer for each line before running the [policy model](assets/security_platform/test_platform_layers.py):

```sh
cd infra/assets/security_platform
python3 -B -m unittest -v test_platform_layers.NetworkContract
# Expected output:
# Ran 5 tests ...
# OK
```

Try a review of a configuration change: the API owner allows TCP 8443 at the receiving side. Does the worker now have permission to reach it?

```sh
python3 -B - <<'PY'
from test_platform_layers import Direction, net_decision
src = Direction("preview", "out", frozenset({("docs", "TCP", 443)}))
dst = Direction("docs", "in", frozenset({("preview", "TCP", 8443)}))
extra = Direction("preview", "out", frozenset({("docs", "TCP", 8443)}))
for policies in ([src, dst], [src, dst, extra]):
    print(net_decision(policies, "preview", "docs", "TCP", 8443))
PY
# Expected output:
# (False, True)
# (True, True)
```

The second line permits a connection in the model; it does not establish that a listener exists, a certificate is valid, or a user has access. The model does not implement CNI enforcement, Pod selectors, node/self-traffic exceptions, reply traffic, DNS dependencies, NAT, or existing connections. In a real cluster, verify that the CNI supports enforcement and observe intended traffic rather than treating the existence of a manifest as proof. Track the rejecting component and policy version with a correlation ID, not document contents or credentials.

### ✅ Checkpoint

- [ ] The two output values differ only in source egress; I can explain why.
- [ ] A successful TLS connection from the correct worker does not authorize reading every tenant's documents.

### STEP 2: Ask the OS to enforce an output budget

A namespace changes the resources a process can see; it is not a separate kernel. A seccomp filter limits exposed system calls but does not authorize document access. Landlock can add access restrictions on supported Linux ABIs; cgroups limit resources for groups of processes. Choose independent controls: none of these is a complete isolation boundary on its own.

Run a real local check, restricted to a disposable child process and temporary file. It uses `resource.RLIMIT_FSIZE` to limit the file to 1024 bytes, writes exactly 1024 bytes, and asks the OS to reject one more byte.

```sh
python3 -B -m unittest -v test_platform_layers.OutputContract
# Expected output:
# Ran 1 test ...
# OK
```

The child ignores `SIGXFSZ` in this experiment so it can check the write error (`EFBIG`); the parent confirms the file remained 1024 bytes and its own limit remained unchanged. No shell limits or system settings are changed. The temporary file is automatically removed. On Windows the OS test is skipped.

The limit is per file. It does not cap the total number of files, total storage, CPU or memory usage. In a real preview service, also use a private work directory, explicit input and descriptor handling, and independent group budgets. A partial output is not a successful preview: only publish after successful completion.

### ✅ Checkpoint

- [ ] The OS prevented growth, not just a Python length check.
- [ ] I can explain why this does not prove that the worker cannot read another tenant's document.

### STEP 3: Admit work without losing retry semantics

The queue has one pending slot. A separate receipt budget covers pending and completed requests. The caller supplies a previously authorized tenant and a request key. We compare the request's document identity and decide whether to accept, repeat an observation, reject a changed request, or report busy. Pending jobs do not expire simply because a completed receipt's retention window elapsed.

```sh
python3 -B -m unittest -v test_service_contracts.QueueContract
# Expected output:
# Ran 5 tests ...
# OK
```

Look at [the model](assets/security_platform/service_contracts.py) and predict what the second request to the same tenant and key returns when the queue and receipt budget are full. Compare with a request using the same key for a different document.

```sh
python3 -B - <<'PY'
from service_contracts import Job, Queue
q = Queue(capacity=1, receipt_capacity=1, retention=10)
a = Job("blue", "r1", "doc1")
b = Job("blue", "r2", "doc2")
print(q.submit(a, 0), q.submit(a, 0), q.submit(b, 0))
print(q.submit(Job("blue", "r1", "doc2"), 1))
q.complete("blue", "r1", 1)
print(q.submit(b, 10), q.submit(b, 11))
PY
# Expected output:
# accepted repeat busy
# conflict
# busy accepted
```

At time 11 the receipt expires (completion 1 + retention 10). A queue slot is not a receipt slot. Reserving both before accepting prevents silent loss of deduplication records; after expiry a repeated key may be accepted as new work. In production the retention contract must match the retry window and business consequences. For an HTTP API, distinguish per-caller quotas (429) from system overload (often 503) and communicate retry guidance. Backoff, timeouts, load shedding, bounded concurrent work and per-tenant fairness are separate requirements.

The model does not verify identity, execute jobs, use durable storage, handle concurrent replicas, enforce per-tenant quotas, or guarantee exactly-once effects. The artificial clock is supplied by tests.

### ✅ Checkpoint

- [ ] Duplicates do not consume additional slots, even when full; conflicting parameters are rejected.
- [ ] I can calculate the completed receipt expiry and explain the tradeoff of retention versus storage.

### STEP 4: Prevent expired data from reappearing after restore

**Predict** whether a green user can read a live blue row just after restore. Print the restored count, visibility for blue and green, then visibility for blue at expiry.

```sh
python3 -B - <<'PY'
from service_contracts import Row, restore, visible
rows = restore((Row("blue", "doc2", 20),), 10)
print(len(rows), visible(rows[0], "blue", 10), visible(rows[0], "green", 10),
      visible(rows[0], "blue", 20))
PY
# Expected output: 1 True False False
```

An absolute expiry is part of the record, not the time at which a backup was restored. Run the local model's retention tests.

```sh
python3 -B -m unittest -v test_service_contracts.RestoreContract
# Expected output:
# Ran 2 tests ...
# OK
```

A record expiring at 10 must not be readable at 10, even if it still exists physically. A backup containing records expiring at 10 and 20, restored at time 10, must produce only the second record without resetting its expiry. The original snapshot stays unchanged. This exercise does not erase backups or certify data deletion, retention-law compliance, or recovery time. In a real service, protect snapshots, reconcile deletion/retention decisions, restrict access while restoring and verify integrity before reopening. See [the idempotency workshop](../software/idempotency_en.md) for a separate storage-level exercise.

### ✅ Checkpoint

- [ ] Logical access, background deletion, and physical backup retention are separate.
- [ ] Restoring a snapshot does not restart a record's TTL.

### STEP 5: Prove the policy test detects a specification regression

From the same lab directory, run an isolated red/green experiment. It changes the policy-model composition rule from a union to an intersection in a disposable copy, runs the targeted test, then runs the original. It never changes actual network policies or tracked files.

```sh
python3 -B - <<'PY'
from pathlib import Path
import subprocess, sys, tempfile
name = "test_platform_layers.py"
original = Path(name).read_text()
bad = original.replace("or any(flow in p.allow", "or all(flow in p.allow")
assert bad != original
with tempfile.TemporaryDirectory() as tmp:
    Path(tmp, name).write_text(bad)
    result = subprocess.run([sys.executable, "-B", "-m", "unittest",
        "test_platform_layers.NetworkContract.test_policy_union_is_independent_of_order"],
        cwd=tmp, capture_output=True, text=True)
    assert result.returncode == 1 and "FAIL:" in result.stderr, result.stderr
    print("RED: composition regression detected", flush=True)
subprocess.run([sys.executable, "-B", "-m", "unittest",
    "test_platform_layers", "test_service_contracts"], check=True)
print("GREEN: reference contracts passed")
PY
# Expected output (timing varies):
# RED: composition regression detected
# Ran 13 tests ...
# OK
# GREEN: reference contracts passed
```

The supplied tests and models are a starting point. Ask what production component and observations would be needed for an equivalent test with a real network plugin, multiple worker processes or a backup service.

### ✅ Checkpoint

- [ ] A deliberate model regression was caught and the original contracts remained green.
- [ ] I can identify which single real OS behavior was tested and which results are only model predictions.

## What you learned

- Investigate network, identity, OS enforcement and resource usage separately.
- Compose allow policies using the right semantics and test both sides.
- Defend availability with admission, bounded work, and bounded retry state.
- Verify visibility and restore behavior without confusing it with physical data erasure.
- For deeper infrastructure practice: [VLAN](vlan_en.md), [Container runtime](container_runtime_en.md), [Zero Trust](zero_trust_en.md), [Rate limiting](rate_limiting_en.md).

## Troubleshooting

| Symptom                                              | Cause and fix                                                                                                                           |
| ---------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| Module not found                                     | Change into `infra/assets/security_platform` as in STEP 1.                                                                              |
| OS test skipped                                      | Run on Linux or macOS to observe the actual limit; model results alone do not verify it.                                                |
| OS test returns an unexpected error                  | Check Python version and environment support; do not raise host resource limits to force success. Record the environment as unverified. |
| A test passes but a real cluster behaves differently | Inspect the actual CNI, selection, connection state, and routing separately. This is not an emulator.                                   |

## Cleanup

All experiments are synchronous; temporary child files and mutation copies are automatically removed. No network services, background processes, containers or external resources are created.

```sh
cd ../../..
# Back at repository root.
```

## References

- [Kubernetes NetworkPolicy](https://kubernetes.io/docs/concepts/services-networking/network-policies/)
- [NIST SP 800-207: Zero Trust Architecture](https://csrc.nist.gov/pubs/sp/800/207/final)
- [Linux kernel: seccomp](https://docs.kernel.org/userspace-api/seccomp_filter.html)
- [Linux kernel: Landlock](https://docs.kernel.org/userspace-api/landlock.html)
- [Python resource limits](https://docs.python.org/3/library/resource.html)
