# Idempotency Pattern Workshop: Designing for Safe Retries

> **⏱️ Estimated Time**: Approx. 45 minutes
> **🎯 Level**: Intermediate
> **💻 Environment**: Linux (Podman), Go 1.23+

In this workshop, you will learn the "Idempotency" pattern to safely retry operations when network failures or timeouts occur in distributed systems.

> **💡 Glossary**: For technical terms such as [Idempotency](../infra/glossary_en.md#software), [Retry](../infra/glossary_en.md#software), and [Dead Letter Queue](../infra/glossary_en.md#software), please refer to the [Glossary](../infra/glossary_en.md).

## Implementation Code

An executable minimal sample is available in [`software/assets/idempotency/`](assets/idempotency/). It is a CLI that stores balances and idempotency keys in Redis.

```bash
cd software/assets/idempotency
ls -la
# domain/  usecase/  infra/  main.go
```

## Goal

Design and implement an idempotent API and build a system where retries can be performed safely.

```mermaid
sequenceDiagram
    participant Client
    participant API
    participant DB

    Note over Client,DB: ❌ Non-idempotent Operation
    Client->>API: POST /charge (retry)
    API->>DB: INSERT charge
    Client->>API: POST /charge (retry!)
    API->>DB: INSERT charge (Duplicate!)
    Note over DB: Double charging occurs!

    Note over Client,DB: ✅ Idempotent Operation
    Client->>API: POST /charge (idempotency-key: abc123)
    API->>DB: Check key → INSERT charge
    Client->>API: POST /charge (idempotency-key: abc123)
    API->>DB: Check key → Found (skip)
    Note over DB: Return the same result as before
```

**What you will learn:**

1. **Definition of Idempotency**: Repeating an operation has the same intended effect on state as performing it once.
2. **Idempotency Key**: A pattern using client-generated unique identifiers.
3. **Designing for Idempotency**: Relationship between HTTP methods and idempotency.

---

## Challenges of Idempotency

In distributed systems, network failures and timeouts occur daily.

### ❌ Challenges

- **Double Processing**: Retrying before receiving a response can lead to the same process running twice.
- **Inconsistency**: Duplicates in balance updates, inventory reduction, or billing can corrupt data.
- **Ambiguous State**: It becomes unclear whether a request was actually processed.

### ✅ Idempotency Solutions

- **Safe Retries**: Clients can resend requests with peace of mind.
- **Accuracy**: Prevent double processing, overbilling, and data inconsistency.
- **Clarity**: Traceability of request status.

---

## HTTP Methods and Idempotency

HTTP idempotency describes the intended server-side effect of a request. A retry can return a different status code and produce another access log entry. The charge sample below runs as a CLI. The diagrams illustrate a possible HTTP API. [RFC 9110 §9.2.2](https://www.rfc-editor.org/rfc/rfc9110.html#section-9.2.2)

| Method | Idempotent | Description                                                                                                   |
| :----- | :--------- | :------------------------------------------------------------------------------------------------------------ |
| GET    | ✅ Yes     | Read a representation of the resource                                                                         |
| HEAD   | ✅ Yes     | Read headers corresponding to GET                                                                             |
| PUT    | ✅ Yes     | Full replacement (same data results in same state)                                                            |
| DELETE | ✅ Yes     | Resource deletion (The first call may return 204 and the retry 404. The resource is absent after either call) |
| POST   | ❌ No      | Resource creation (each call creates a new resource)                                                          |
| PATCH  | ⚠️ Depends | Content dependent (absolute values are idempotent, relative are not)                                          |

**Important**: POST is non-idempotent by default. Without special duplicate detection mechanisms, sending the same request twice may result in two different resources being created. If idempotency is needed, implement server-side duplicate detection (e.g., Idempotency Key) or design for idempotent behavior.

---

## Architecture

The CLI stores balances in Redis under `balance:<user>` and completed results under `idemp:<key>`. The CLI label `DB (Freshly Processed)` identifies the path that updated the balance.

### Idempotency Key Pattern

```mermaid
flowchart TD
    A[Request] --> B{Has key?}
    B -- No --> C[Update balance]
    C --> R[Return result]
    B -- Yes --> D{Stored result?}
    D -- Yes --> E[Validate original request and return result]
    D -- No --> F{Acquire lock?}
    F -- No --> G[Return in-progress error]
    F -- Yes --> H{Recheck result}
    H -- Found --> E
    H -- Missing --> I[Update balance]
    I --> J[Save request and result]
    J --> R
```

---

## Sample Directory Structure

```text
software/assets/idempotency/
├── domain/                  # Entities and ports
│   └── repository.go        # Repository and idempotency-store interfaces
├── usecase/                 # Business Logic
│   └── charge_usecase.go    # Charge Usecase
├── infra/                   # Infrastructure
│   └── idempotency_store.go # Redis idempotency-store implementation
└── main.go                  # Dependency Injection
```

---

## Setup

### 1. Start Redis

```bash
# For Podman
podman run -d --name idempotency-redis \
  -p 6379:6379 \
  docker.io/library/redis:alpine

# For Docker (alternative)
docker run -d --name idempotency-redis \
  -p 6379:6379 \
  redis:alpine
```

### 2. Project Setup

```bash
cd software/assets/idempotency
go mod tidy
```

### ✅ Checkpoint

- [ ] Confirmed Redis is running

---

## Hands-on Steps

### STEP 1: Observe Issues with Non-idempotent API

First, reproduce the problem using an implementation without idempotency.

```bash
# Execute charge (Balance: 1000, Charge: 100)
go run main.go -user user1 -amount 100
# Result: &{Status:success Balance:900 Source:DB (Freshly Processed)}

# Retry assuming a timeout
go run main.go -user user1 -amount 100
# Result: &{Status:success Balance:800 Source:DB (Freshly Processed)}
```

**Issue**: The same transaction was processed twice, and the balance decreased twice.

### ✅ Checkpoint

- [ ] Confirmed double processing occurs in the non-idempotent implementation

### STEP 2: Implement Idempotency Key

Use a client-generated unique key to achieve idempotency.

```bash
# Generate the key once in the same shell.
key=$(uuidgen)

# Charge with Idempotency Key
go run main.go -user user2 -amount 100 -idempotency-key "$key"
# Result: &{Status:success Balance:900 Source:DB (Freshly Processed)}

# Retry with the same key
go run main.go -user user2 -amount 100 -idempotency-key "$key"
# Result: &{Status:success Balance:900 Source:Cache (Idempotent)}
```

### ✅ Checkpoint

- [ ] Confirmed processing is not duplicated when retrying with the same Idempotency Key
- [ ] Confirmed new processing occurs for a different Key

### STEP 3: Inspect the Idempotency Store

The sample stores processing results in Redis for 24 hours, using the `idemp:` key prefix.

In the same shell as STEP 2, inspect the stored request and response and the remaining lifetime in seconds. If you started Redis with Docker, replace `podman` with `docker`.

```bash
podman exec idempotency-redis redis-cli GET "idemp:$key"
podman exec idempotency-redis redis-cli TTL "idemp:$key"
```

`GET` returns JSON with `request` and `response`. Right after the request, `TTL` returns a positive value up to 86400. `-1` means the key has no expiry, and `-2` means the key is absent. See the [Redis adapter](assets/idempotency/infra/idempotency_store.go) for the storage implementation.

### ✅ Checkpoint

- [ ] Confirmed processing results are saved in Redis
- [ ] Confirmed the result key has a positive remaining TTL

### STEP 4: Read the Idempotent Charge Processing

The sample's `ChargeUsecase.Execute` retrieves a result, obtains a Redis `SETNX` lock, updates the balance, and saves the result in that order.

Read the [usecase](assets/idempotency/usecase/charge_usecase.go) and [Redis lock adapter](assets/idempotency/infra/idempotency_store.go). The executable sample validates the user and positive amount, checks the result, acquires an ownership token, rechecks the result, updates the balance, and saves both request and response. Reusing a key for a different request is rejected. Redis and decoding errors stop processing.

The stored result now includes the original request. Results saved by older versions are rejected rather than treated as successful responses; use a fresh key for a new exercise.

If saving the result fails immediately after the balance update, the next attempt can miss the stored result and charge again. On this error, reconcile the balance with the operation record before retrying. In production, commit the balance change and the result record in one transaction and control concurrent updates to the same account.

### ✅ Checkpoint

- [ ] Confirmed Clean Architecture layers are separated

---

## Advanced Patterns

### 1. Handling Concurrent Requests

When multiple requests with the same Idempotency Key arrive simultaneously:

```mermaid
sequenceDiagram
    participant C1 as Client 1
    participant C2 as Client 2
    participant API
    participant Store
    participant DB

    C1->>API: POST (key: abc)
    API->>Store: Check key
    Store-->>API: Not found

    Note over API: Lock key: abc (processing)

    C2->>API: POST (key: abc)
    API->>Store: Check key
    Store-->>API: Lock exists
    API-->>C2: 409 Conflict (try again later)

    API->>DB: Process charge
    DB-->>API: Success
    API->>Store: Save result
    Store-->>API: Saved
    API-->>C1: 200 OK
```

The Redis adapter uses `SetNX` to set an ownership token with a 30-second expiry only when the lock key is absent. The CLI returns an in-progress error if it cannot acquire the lock. On release, a Lua script compares the token and deletes the lock atomically. `Execute` tries to release the lock even after request cancellation and gives cleanup its own two-second timeout. Work can continue after the lock expires and overlap with another attempt.

### 2. Key Expiration Strategy

The sample retains completed results for 24 hours. Retrying with an expired key can start a new operation because the stored result is gone. Choose retention based on the longest client retry window and the time needed to reconcile after a failure. For payments that need longer protection against duplicate processing, reconcile operation IDs and outcomes against a durable transaction record.

### 3. Partial Idempotency

When a charge API is retried, the same operation should debit the balance once. The service can still log every received request. If a notification or receipt also needs to be sent once, define that effect explicitly and use the transaction ID to detect duplicates.

---

## What you learned

- Why retries without idempotency keys double-charge, double-create, or corrupt state
- How to use an idempotency key to reuse a stored result when retrying the same request
- How to balance trade-offs: which operations are naturally idempotent, which need explicit keys
- How to run and clean up the Redis-backed sample CLI end to end

---

## Cleanup

```bash
podman stop idempotency-redis
podman rm idempotency-redis
```

---

## References

- [Stripe API: Idempotency Keys](https://stripe.com/docs/api/idempotent_requests)
- [AWS: Designing Idempotent APIs](https://docs.aws.amazon.com/appsync/latest/devguide/designing-idempotent-apis.html)
- [RFC 9110: HTTP Semantics](https://httpwg.org/specs/rfc9110.html)

---

## 🔧 Troubleshooting

### Idempotency Key Collision

**Symptoms**: Different requests result in the same Key being generated.

**Causes and Solutions:**

- **Use UUID v4**: Use a cryptographically strong random number generator.
- **Client-side Generation**: Letting the client generate the Key is the safest.

### Processing Request Hangs

**Symptoms**: Lock remains, blocking subsequent requests.

**Causes and Solutions:**

- **Lock TTL**: Always set a TTL (typically 30s) on locks.
- **Deadlock Detection**: Implement backoff and retry if processing time exceeds TTL.

### Redis and Persistent-DB Inconsistency

**Symptoms**: Redis has a result but the persistent DB does not reflect it.

**Causes and Solutions:**

- **Transaction Boundaries**: In production, save the balance change and idempotency result in one transaction or atomic operation. This sample updates them separately, so it demonstrates the normal retry path, not failure-atomic charging.
  - ❌ Cache save → DB commit (risk of cache-only success)
  - ⚠️ DB commit → Cache save (if the result save fails, a retry can double-charge)

---

## Environment-specific Notes

### macOS

You can also install Redis directly via Homebrew.

```bash
brew install redis
brew services start redis
```

### Windows

Recommended to run on Ubuntu via WSL2.

**Sample limits**: Balance updates and result storage are separate operations. A result-save failure is reported as an uncertain outcome; reconcile the balance before retrying. An ownership token prevents an expired owner from deleting a newer lock, but does not stop stale writes after lock expiry. Different keys for the same account can also race. Production charging needs an atomic balance/result transaction, account-level concurrency control, and durable request records.
