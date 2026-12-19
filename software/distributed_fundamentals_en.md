# When a reply disappears: retries, logical clocks, and Raft

> **⏱️ Estimated Time**: 50 minutes (10 reading/setup + 40 experiments)
> **🎯 Level**: Intermediate
> **💻 Environment**: Linux or macOS; Go 1.22.0+
>
> **💡 Glossary**: [Idempotency and retries](../infra/glossary_en.md#software)

## Goal

A shop has ten items. You reserve two, but the server never replies. Do you know how many are left? Work outward from one server to three replicas. Each experiment answers a different question; a clock cannot deduplicate a request or decide which replica may commit.

```mermaid
flowchart LR
    A["One server: did the reservation happen twice?"] --> B["Two processes: could event X have influenced Y?"]
    B --> C["Three replicas: which history may be acknowledged?"]
```

## Prerequisites

- Go 1.22.0 or newer; a terminal at the repository root. No network, containers, cloud account or fees.
- Know how to read a Go slice and a map. No previous distributed-systems lab required.
- Use one terminal throughout. All three runs are deterministic, use in-memory data and exit immediately. No files to reset. If you pause, reopen the module directory and repeat any step.

## Steps

### STEP 1: Lose the reply after the stock changes

Before running the experiment, write down **two** possible explanations for a client timeout. In [retry.go](assets/distributed_fundamentals/retry.go), the injected fault is after the update. A fresh server object then receives the same key and quantity. The program models an atomic durable image using one assignment in memory; it does not test a database, disk flush or process crash. The calls are sequential; that assignment is not synchronization between goroutines. Compare the real file sync and process-exit tests in the [KV transaction workshop](tiny_transactions_en.md).

```bash
cd software/assets/distributed_fundamentals
go run . retry
# Expected output:
# dedup=false first=timeout stock_at_timeout=8 retry_result=6 final_stock=6
# dedup=true first=timeout stock_at_timeout=8 retry_result=8 final_stock=8
go run . retry before
# Expected output: stock_at_timeout=10 and final_stock=8 in both rows.
go test -run 'TestRetryFaultBoundaries|TestReplayReturnsOriginalReceipt' -v
# Expected output: both tests PASS.
```

Without deduplication, both attempts reserve two items. With deduplication, the key, payload and original result are recorded with the stock change. A retry returns the original result, even if a different customer has since reserved another item. Reusing the same key for a different quantity is an error, not a retry.

### ✅ Checkpoint

- [ ] Predict the **first** stock count if the failure moves to just before commit. Answer: 10, no receipt. The client still sees a timeout; the server must handle both outcomes.

### STEP 2: Delay a message and compare the clocks

In [clocks.go](assets/distributed_fundamentals/clocks.go), A sends a message. B does two local events before it receives that message. Although the simulator calls the methods in a fixed order, the two participants share no clock or messages until delivery. Does A's send cause B's second local event?

```bash
go run . clocks
# Expected output:
# A.send L=1 V=[1 0]; B.local L=2 V=[0 2]; B.receive L=3 V=[1 3]
# send vs local: concurrent; send vs receive: before
```

Now keep the same send and two local events but deliver the message **before** B works. Predict whether `send vs local` changes.

```bash
go run . clocks early
# Expected output:
# A.send L=1 V=[1 0]; B.receive L=2 V=[1 1]; B.local L=4 V=[1 3]
# send vs local: before; send vs receive: before
```

The sender has a smaller Lamport counter in **both** schedules; only in the second is there a send → receive → local path.

A Lamport clock increments locally; on receipt it takes the larger of the local and received counters, then adds one. A vector clock does that merge **component by component** and then increments only the receiver's component. In this fixed group, [1,0] and [0,2] are incomparable; [1,0] precedes [1,3] because no component decreases and at least one increases. These numbers measure neither seconds nor network latency.

### ✅ Checkpoint

- [ ] Return to the delayed-delivery run. If B now sends a reply (one new event) and A receives it, predict A's new timestamp. Answer: B sends at L=4, V=[1,4]; A receives at L=5, V=[2,4]. Why does 1 < 2 alone not establish causality? B had not received anything from A.

### STEP 3: Isolate the leader and replace an uncommitted suffix

Now three replicas agree on command labels in a log. They do not apply reservations or calculate stock; `acknowledged=true` means the proposal was committed by this model. In [raft.go](assets/distributed_fundamentals/raft.go), index 1 (base) is already committed. Cut off A before the next proposal. A still thinks it is leader; B and C can exchange messages. Predict which requests may receive a success reply.

```bash
go run . raft
# Expected output:
# healthy: leader=A term=1 commit=1
# split A | BC: A.local=minority A.commit=1 acknowledged=false
# split A | BC: leader=B term=2 B.commit=2 acknowledged=true
# heal: A term=2 leader=false commit=2 log=base,majority
# heal: B term=2 leader=true commit=2 log=base,majority
# heal: C term=2 leader=false commit=2 log=base,majority
go test ./...
# Expected output: ok  workshop/distributed_fundamentals
```

Two of three votes elect B in term 2. To advance its commit index by counting replicas, B needs a majority storing an entry from **its current term**. Its new entry at index 2 qualifies. After the link returns, A observes term 2, steps down and rejects a mismatched previous term at index 2. B tries the matching prefix at index 1, replaces A's conflicting entry, and announces the commit. The committed prefix is never discarded. An old-term entry can become committed indirectly as part of the prefix of a current-term entry.

**Model boundary:** fixed three-member cluster, explicit election timeouts, synchronous exchanges over allowed links and no crashes, snapshots, disk, client API or membership changes. Each round sends the entire missing suffix; it does not model pipelining. The retry ledger is a separate experiment: Raft alone does not suppress duplicate client commands. Passing these tests is not a proof of consensus safety or liveness.

### ✅ Checkpoint

- [ ] Which line shows that a local append is not a successful reservation? Look for `A.local=minority` with `A.commit=1`. Inspect [lab_test.go](assets/distributed_fundamentals/lab_test.go): the tests assert the committed prefix, reject stale votes and check the current-term commit rule.

## What you learned

- A timeout leaves the caller uncertain; an atomic receipt makes a retry safe within the modeled key lifetime.
- A scalar timestamp consistent with causality does not prove causality. Vector comparison can distinguish concurrent events when all relevant events are tracked.
- Quorum agreement decides which prefix can be acknowledged, not which machine has the longest log.
- Next: compare the model with the [Redis idempotency lab](idempotency_en.md).

## Troubleshooting

| Symptom                                                       | Cause → fix                                                                                               |
| ------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------- |
| “cannot find main module”                                     | Wrong working directory. From the repository root, run the STEP 1 cd command.                             |
| Seeing 8 after a timed-out call looks like a successful reply | stock_at_timeout comes from the simulator's internal view, not the client. The client received no result. |
| A and B both appear to be leaders                             | Their terms differ while partitioned. Only B has a majority for its new entry. Check the heal lines.      |

## Cleanup

No services or files were created in the repository. To return to the repository root:

```bash
cd ../../..
# Expected output: none.
```

## References

- [AWS Builders' Library: Making retries safe with idempotent APIs](https://aws.amazon.com/builders-library/making-retries-safe-with-idempotent-APIs/)
- [Lamport: Time, Clocks and the Ordering of Events in a Distributed System](https://www.microsoft.com/en-us/research/publication/time-clocks-ordering-events-distributed-system/)
- [Ongaro and Ousterhout: In Search of an Understandable Consensus Algorithm, Figure 2 and §5](https://raft.github.io/raft.pdf)
