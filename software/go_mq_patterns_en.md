# Message Queue Patterns in Go

> **⏱️ Estimated Time**: Approx. 45 minutes (all patterns; each pattern can also be read on its own)
> **🎯 Level**: Intermediate
> **💻 Environment**: Go 1.22+, any OS
>
> **📖 Reference catalog**: This document is a reference catalog, not a step-by-step hands-on guide. Each pattern is self-contained — jump straight to the pattern you need. Every pattern section pairs a core-code excerpt (quoted verbatim from the companion asset) with the path of its runnable reference implementation.

[English](go_mq_patterns_en.md) | [日本語](go_mq_patterns_ja.md)

## Table of Contents

- [How to Use This Catalog](#how-to-use-this-catalog)
- [Understanding Message Queues](#understanding-message-queues)
- [Pattern 1: Simple Channel-Based Queue](#pattern-1-simple-channel-based-queue)
- [Pattern 2: Fan-out Message Queue](#pattern-2-fan-out-message-queue)
- [Pattern 3: Worker Pool Pattern](#pattern-3-worker-pool-pattern)
- [Pattern 4: Distributed Kafka Queue](#pattern-4-distributed-kafka-queue)
- [Pattern 5: Retry with Dead Letter Queue](#pattern-5-retry-with-dead-letter-queue)

---

## How to Use This Catalog

This document is a **reference catalog**, not a hands-on tutorial: there is no environment to set up and nothing to build here. Each pattern section explains the concept, then shows the core code excerpted verbatim from the companion asset, followed by the full implementation path.

For a hands-on exercise with a real broker, see [RabbitMQ Workshop](../infra/rabbitmq_en.md). The sibling catalog [Caching Patterns in Go](go_cache_patterns_en.md) covers the caching side.

### Companion Assets

| Pattern                         | Reference implementation                                                                 |
| :------------------------------ | :--------------------------------------------------------------------------------------- |
| 1. Simple Channel-Based Queue   | [pattern1_simple_channel/main.go](assets/go_mq_patterns/pattern1_simple_channel/main.go) |
| 2. Fan-out Message Queue        | [pattern2_fanout/main.go](assets/go_mq_patterns/pattern2_fanout/main.go)                 |
| 3. Worker Pool Pattern          | [pattern3_worker_pool/main.go](assets/go_mq_patterns/pattern3_worker_pool/main.go)       |
| 4. Distributed Kafka Queue      | [pattern4_kafka/main.go](assets/go_mq_patterns/pattern4_kafka/main.go)                   |
| 5. Retry with Dead Letter Queue | [pattern5_retry_dlq/main.go](assets/go_mq_patterns/pattern5_retry_dlq/main.go)           |

---

## Choose a Pattern by Need

| Need                         | Candidate   | Property                                        | Not guaranteed                                           |
| ---------------------------- | ----------- | ----------------------------------------------- | -------------------------------------------------------- |
| Pass work within one process | Channel     | Go synchronization and handoff                  | Persistence across restart                               |
| Distribute to subscribers    | Fan-out     | Delivery to each subscriber                     | Persistence or unlimited retention for slow subscribers  |
| Bound parallel work          | Worker Pool | Fixed concurrent worker count                   | Completion order or restart recovery                     |
| Deliver between services     | Kafka       | Configured retention and per-partition ordering | Global ordering or exactly-once business processing      |
| Retry and isolate failures   | Retry / DLQ | Limited retries and failure isolation           | Idempotent effects or restart durability in this example |

Durability, acknowledgements and delivery guarantees depend on broker configuration and consumer behavior. Channel and this Retry example are in-memory implementations; the general background below does not apply to every pattern.

## Understanding Message Queues

### Fundamentals

#### What Is a Message Queue?

A message queue is a communication mechanism that enables asynchronous data exchange between services or components.
Its primary purpose is to **decouple producers from consumers** and **ensure reliable message delivery**.

**Analogy**
Like a mailbox where you drop letters without waiting for the recipient to open them immediately.

---

#### Why Message Queues Matter: System Benefits

##### Decoupled Architecture

- Services can evolve independently
- Failures don't cascade between components
- Easier to scale individual services

##### Load Leveling

- Absorbs traffic spikes
- Prevents backend overload
- Smooths out processing rates

##### Reliability

- Messages persist until processed
- Guaranteed delivery semantics
- Retry mechanisms for failures

**Real-world example**
E-commerce platforms use message queues to process orders asynchronously, ensuring no order is lost during peak traffic.

---

#### Message Queue Architecture: Components

##### Producer

- Creates and sends messages
- Fire-and-forget publishing
- Can batch messages for efficiency

##### Queue / Topic

- Stores messages temporarily
- Maintains ordering (FIFO or partitioned)
- Provides durability guarantees

##### Consumer

- Receives and processes messages
- Acknowledges successful processing
- Can be scaled horizontally

---

#### Messaging Patterns: How Messages Flow

##### 1. Point-to-Point (Queue)

- One producer, one consumer per message
- Each delivery goes to one worker. An unacknowledged message can be redelivered.
- Work distribution across workers

##### 2. Publish-Subscribe (Topic)

- One producer, multiple consumers
- Each subscriber receives all messages
- Event broadcasting and notifications

##### 3. Request-Reply

- Synchronous-like communication over async transport
- Correlation IDs link requests to responses
- Useful for RPC-style interactions

---

#### Delivery Guarantees: The Reliability Spectrum

Distinguish delivery attempts from business effects such as database updates. Even after processing succeeds, a worker can stop before acknowledging the message, causing redelivery.

##### At-Most-Once

- Delivery occurs at most once. A failure can lose the message.

##### At-Least-Once

- Redelivery recovers unprocessed messages. The handler can run multiple times for the same message, so prevent duplicate business effects, for example by recording the event ID.

##### Exactly-Once

- Specify which effect must happen once. Kafka can commit writes to an output topic and input offsets in one transaction. Writing to an external database requires coordination with that database, for example by recording the event ID and applying the business update in one database transaction. [Apache Kafka design](https://kafka.apache.org/design/#message-delivery-semantics)

---

#### Featured Tool: Apache Kafka

Kafka is a distributed event streaming platform commonly used as:

- Message queue
- Event store
- Stream processor

It is widely adopted in high-throughput systems.

##### Key Features

- High throughput (millions of messages/second)
- Distributed and fault-tolerant
- Persistent message storage
- Consumer groups for parallel processing
- Configurable retention policies

##### Common Use Cases

###### Event Sourcing

- Capture all changes as events
- Rebuild state from event log

###### Log Aggregation

- Collect logs from multiple services
- Central processing and analysis

###### Stream Processing

- Real-time data transformation
- Windowed aggregations
- Complex event processing

---

#### Decision Guide: When to Use Message Queues

##### Ideal Use Cases

- Asynchronous workflows
- Microservices communication
- Background job processing
- Event-driven architectures

##### Not Suitable For

- Real-time, low-latency requirements
- Simple request-response APIs
- Small-scale, monolithic applications

##### Trade-offs to Consider

- Added infrastructure complexity
- Message ordering challenges
- Debugging distributed flows

---

#### Summary: Message Queues as Integration Backbone

1. **Queues enable decoupling**
   Services communicate without tight dependencies.

2. **Choose the right pattern**
   Point-to-point, pub-sub, or request-reply based on needs.

3. **Kafka provides scale**
   Production-ready for high-throughput distributed systems.

4. **Handle failures gracefully**
   Implement retries, dead letter queues, and monitoring.

---

## Pattern 1: Simple Channel-Based Queue

### Core Concept

A foundational messaging pattern using Go's native channels for in-memory message passing.
Thread-safe by design, leveraging Go's concurrency primitives.

### Channel Queue Flow Diagram

```mermaid
flowchart TD
    P[Producer] --> Q[Channel Queue]
    Q --> C[Consumer]
    P -->|Publish| Q
    Q -->|Subscribe| C
    C -->|Process| R[Result]
```

### Key Implementation Details

- Buffered channels for async publishing
- Non-blocking publishing that returns an error when the buffer is full
- Clean shutdown via channel close
- Zero external dependencies

### When to Use

Best for **single-process applications** that need simple async communication.

Typical use cases:

- Internal goroutine coordination
- Pipeline processing
- Event dispatching within a service

### Trade-offs

- No persistence across restarts
- Limited to single process
- Buffer size requires tuning

### Core Code (Excerpt)

Excerpt from [pattern1_simple_channel/main.go](assets/go_mq_patterns/pattern1_simple_channel/main.go) — non-blocking publish that reports a full buffer instead of blocking:

```go
func (q *ChannelQueue) Publish(msg Message) error {
	q.mu.RLock()
	defer q.mu.RUnlock()

	if q.closed {
		return fmt.Errorf("queue is closed")
	}

	select {
	case q.ch <- msg:
		return nil
	default:
		return fmt.Errorf("queue is full")
	}
}
```

### Reference Implementation

`software/assets/go_mq_patterns/pattern1_simple_channel/main.go`

---

## Pattern 2: Fan-out Message Queue

### Fan-out Overview

A broadcast pattern that delivers each message to all registered subscribers.
Useful for event notification and real-time updates.

### Fan-out Flow Diagram

```mermaid
flowchart TD
    P[Producer] --> Q[Fan-out Queue]
    Q --> S1[Subscriber 1]
    Q --> S2[Subscriber 2]
    Q --> S3[Subscriber 3]
    S1 --> R1[Process]
    S2 --> R2[Process]
    S3 --> R3[Process]
```

### Implementation Steps

1. **Subscriber Registry**
   - Map of subscriber IDs to channels
   - Thread-safe registration/deregistration

2. **Broadcast on Publish**
   - Iterate all subscribers
   - Send message to each channel

3. **Handle Slow Subscribers**
   - Non-blocking send with select
   - Drop messages if buffer full

4. **Clean Shutdown**
   - Close all subscriber channels
   - Remove from registry

### Why This Works

Fan-out enables:

- Multiple consumers processing same events
- Real-time notifications
- Cache invalidation broadcasts

### Core Code (Excerpt)

Excerpt from [pattern2_fanout/main.go](assets/go_mq_patterns/pattern2_fanout/main.go) — broadcast with a non-blocking send that drops messages for slow subscribers:

```go
func (q *FanoutQueue) Publish(msg Message) {
	q.mu.RLock()
	defer q.mu.RUnlock()

	for _, sub := range q.subscribers {
		select {
		case sub.ch <- msg:
		default:
			fmt.Printf("Subscriber %s buffer full, dropping message\n", sub.id)
		}
	}
}
```

### Fan-out Reference Implementation

`software/assets/go_mq_patterns/pattern2_fanout/main.go`

---

## Pattern 3: Worker Pool Pattern

### Overview

Distributes work across a fixed pool of workers for parallel processing.
Controls resource usage while maximizing throughput.

### Worker Pool Flow Diagram

```mermaid
flowchart TD
    J1[Job 1] --> Q[Job Queue]
    J2[Job 2] --> Q
    J3[Job 3] --> Q
    Q --> W1[Worker 1]
    Q --> W2[Worker 2]
    Q --> W3[Worker 3]
    W1 --> R[Results Queue]
    W2 --> R
    W3 --> R
```

### Request Flow

1. **Submit Jobs**
   - Push work items to job channel

2. **Worker Processing**
   - Fixed number of goroutines pull from channel
   - Each worker processes independently

3. **Collect Results**
   - Workers push results to output channel
   - Aggregator collects and processes

4. **Graceful Shutdown**
   - Close job channel
   - Wait for workers to complete

### Why Worker Pools Matter

#### Without Pool

- Unbounded goroutine creation
- Memory exhaustion risk
- No backpressure

#### With Pool

- Controlled concurrency
- Predictable resource usage
- Built-in backpressure via channel blocking

### Core Code (Excerpt)

Excerpt from [pattern3_worker_pool/main.go](assets/go_mq_patterns/pattern3_worker_pool/main.go) — a fixed set of workers pulls from the job channel, and `Close` drains them gracefully:

```go
func (p *WorkerPool) Start(processor func(Job) Result) {
	for i := 0; i < p.numWorkers; i++ {
		p.wg.Add(1)
		go func(workerID int) {
			defer p.wg.Done()
			for job := range p.jobs {
				fmt.Printf("Worker %d processing job %s\n", workerID, job.ID)
				result := processor(job)
				p.results <- result
			}
		}(i)
	}
}

func (p *WorkerPool) Submit(job Job) {
	p.jobs <- job
}

func (p *WorkerPool) Results() <-chan Result {
	return p.results
}

func (p *WorkerPool) Close() {
	close(p.jobs)
	p.wg.Wait()
	close(p.results)
}
```

### Worker Pool Reference Implementation

`software/assets/go_mq_patterns/pattern3_worker_pool/main.go`

---

## Pattern 4: Distributed Kafka Queue

### Kafka Overview

Kafka is the industry-standard distributed messaging solution.
Multiple services can produce and consume from shared topics, enabling event-driven architectures.

### Kafka Flow Diagram

```mermaid
flowchart TD
    subgraph Producers
        P1[Service A]
        P2[Service B]
    end
    subgraph Kafka Cluster
        T[Topic: orders]
    end
    subgraph Consumer Group
        C1[Consumer 1]
        C2[Consumer 2]
    end
    P1 -->|produce| T
    P2 -->|produce| T
    T -->|partition 0| C1
    T -->|partition 1| C2
```

### Key Characteristics

#### Partitioned Topics

- Messages distributed across partitions
- Parallel consumption per partition
- Ordering guaranteed within partition

#### Consumer Groups

- Multiple consumers share workload
- Automatic partition assignment
- Rebalancing on consumer changes

#### Durable Storage

- Messages persisted to disk
- Configurable retention period
- Replay capability

### Client Library

`segmentio/kafka-go` provides:

- Idiomatic Go APIs
- Automatic partition balancing
- Consumer group management
- Batch operations

### Core Code (Excerpt)

Excerpt from [pattern4_kafka/main.go](assets/go_mq_patterns/pattern4_kafka/main.go) — producer configuration (balancer, acks) and a single `WriteMessages` call:

```go
func NewKafkaProducer(brokers []string, topic string) *KafkaProducer {
	return &KafkaProducer{
		writer: &kafka.Writer{
			Addr:         kafka.TCP(brokers...),
			Topic:        topic,
			Balancer:     &kafka.LeastBytes{},
			BatchTimeout: 10 * time.Millisecond,
			RequiredAcks: kafka.RequireAll,
		},
	}
}

func (p *KafkaProducer) Publish(ctx context.Context, key, value string) error {
	return p.writer.WriteMessages(ctx, kafka.Message{
		Key:   []byte(key),
		Value: []byte(value),
		Time:  time.Now(),
	})
}
```

### Kafka Reference Implementation

`software/assets/go_mq_patterns/pattern4_kafka/main.go`

---

## Pattern 5: Retry with Dead Letter Queue

### DLQ Overview

Handles message processing failures with retry logic and a dead letter queue for poison messages.
This pattern prioritizes **reliability over speed**.

### Retry Flow Diagram

```mermaid
flowchart TD
    M[Message] --> Q[Main Queue]
    Q --> W[Worker]
    W --> D{Success?}
    D -- yes --> Done[Completed]
    D -- no --> R{Retries left?}
    R -- yes --> RQ[Retry Queue]
    RQ -->|backoff delay| W
    R -- no --> DLQ[Dead Letter Queue]
    DLQ --> Manual[Manual Review]
```

### Processing Flow

1. **Receive Message**
   - Pull from main queue

2. **Process with Handler**
   - Execute business logic
   - Track attempt count

3. **Handle Failure**
   - Check retry count against max
   - Apply exponential backoff (the base delay for the first retry, then multiply by the factor)
   - Requeue or move to DLQ

4. **Dead Letter Queue**
   - Store permanently failed messages
   - Enable manual inspection
   - Support reprocessing

### Advantages

- No message loss on transient failures
- Automatic retry with backoff
- Isolation of poison messages
- Observable failure patterns

### DLQ Trade-offs

- Slower overall processing
- Requires DLQ monitoring
- May need manual intervention

### Core Code (Excerpt)

Excerpt from [pattern5_retry_dlq/main.go](assets/go_mq_patterns/pattern5_retry_dlq/main.go) — the retry-or-DLQ decision, with a non-blocking requeue so `Stop()` cannot deadlock:

```go
func (q *RetryableQueue) handleMessage(workerID int, msg Message) {
	msg.Attempts++

	if err := q.handler(msg); err != nil {
		if msg.Attempts >= q.config.MaxRetries {
			fmt.Printf("Message %s exceeded max retries, moving to DLQ\n", msg.ID)
			q.dlq.Add(msg)
		} else {
			fmt.Printf("Message %s failed (attempt %d/%d), scheduling retry\n",
				msg.ID, msg.Attempts, q.config.MaxRetries)
			// Never block forever here: if Stop() is running, drop the retry
			// instead of waiting on a queue nobody will drain anymore.
			select {
			case q.retryQueue <- msg:
			case <-q.stopCh:
			}
		}
	} else {
		fmt.Printf("Message %s processed successfully\n", msg.ID)
	}
}
```

### DLQ Reference Implementation

`software/assets/go_mq_patterns/pattern5_retry_dlq/main.go`

---

## What you learned

- When a channel-based in-process queue is enough, and when you need a real message broker
- How to scale message consumption horizontally with fan-out and worker pools
- How to move from in-process queues to a distributed Kafka queue without changing the producer/consumer contract
- How to handle permanent failures safely with retries, backoff, and a dead letter queue

**Next step**: build a containerized broker end to end in [RabbitMQ Workshop](../infra/rabbitmq_en.md).

---

## References

- [Go Concurrency patterns (channel basics)](https://go.dev/tour/concurrency)
- [Apache Kafka documentation](https://kafka.apache.org/documentation/)
- [segmentio/kafka-go client](https://github.com/segmentio/kafka-go)
- [RabbitMQ tutorials](https://www.rabbitmq.com/tutorials)
