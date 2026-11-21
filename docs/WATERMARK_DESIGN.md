# Watermarking Design: Why `(customer_id, aggregator)` Was Rejected

## Status
Accepted

## Decision
Use **per-customer watermarks** for aggregation jobs:

```
(customer_id, aggregation_name) → last_processed_at
```

Explicitly **do not** use:

```
(customer_id, aggregator) → last_processed_at
```

This document explains **why the `(customer_id, aggregator)` watermark model is incorrect**, using concrete edge cases and ASCII sequence diagrams.

---

## Background

We ingest high-volume LLM usage events and compute multiple derived aggregates such as:

- cost by feature
- cost by model
- cost by user
- cost by provider

Each event can contribute to **multiple aggregators**.

Aggregation is performed asynchronously using batch jobs and watermarks to ensure correctness and idempotency.

---

## Core Correctness Invariant

> **For a given customer, an event must be either fully processed across _all_ aggregators, or not processed at all.**

Any design that allows partial processing across aggregators is incorrect.

---

## Rejected Design: `(customer_id, aggregator)` Watermarks

### Schema

```
(customer_id, aggregator) → last_processed_at
```

Example checkpoint state:

| customer_id | aggregator | last_processed_at |
|------------|------------|-------------------|
| cust1 | feature | 08:30 |
| cust1 | model | 08:00 |

Parallel aggregation jobs are run per `(customer_id, aggregator)` pair.

---

## Root Cause of Failure

> **Aggregators are derived dimensions, not ownership boundaries.**

A single event contributes to multiple aggregators.  
No aggregator can safely "own" event progress.

---

## Edge Case 1: Partial Event Processing (Silent Corruption)

### Event

```json
E1:
customer_id = cust1
timestamp = 08:10
dims = { feature=chat, model=gpt-4o }
```

### ASCII Sequence Diagram

```
Time →
┌────────────┐        ┌────────────┐        ┌────────────┐
│ Feature Job│        │ Model Job  │        │ Checkpoint │
└─────┬──────┘        └─────┬──────┘        └─────┬──────┘
      │  read watermark=08:00│                     │
      │────────────────────>│                     │
      │                      │ read watermark=08:00│
      │                      │────────────────────>│
      │ process E1           │                     │
      │────────────────────>│                     │
      │ COMMIT               │                     │
      │ update → 08:30       │                     │
      │──────────────────────────────────────────>│
      │                      │ process E1          │
      │                      │────X (crash)        │
```

### Resulting State

| Aggregator | E1 Processed |
|------------|--------------|
| feature    | ✅           |
| model      | ❌           |

🚨 **Invariant violated**: The event is partially applied with no error surfaced.

---

## Edge Case 2: Retry Produces Inconsistent Dashboards

### ASCII Sequence Diagram

```
Feature Watermark = 08:30
Model   Watermark = 08:00

User Dashboard Reads:
┌────────────┐        ┌────────────┐
│ Feature UI │        │ Model UI   │
└─────┬──────┘        └─────┬──────┘
      │ read aggregates     │ read aggregates
      │ (includes E1)      │ (missing E1)
      │─────────────────── │───────────────────
```

### Result:

- Feature totals include E1
- Model totals do not

🚨 **System presents contradictory views of the same data**

---

## Edge Case 3: Late Event Is Permanently Lost

### Late Event

```json
E2:
timestamp = 08:05
dims = { feature=search, model=gpt-4o }
```

### ASCII Sequence Diagram

```
Watermarks:
feature = 08:30
model   = 08:10

┌────────────┐        ┌────────────┐
│ Feature Job│        │ Model Job  │
└─────┬──────┘        └─────┬──────┘
      │ WHERE ts > 08:30    │ WHERE ts > 08:10
      │ skip E2             │ skip E2
      │─────────────────── │───────────────────
```

🚨 **Event E2 is lost forever**: No retry can recover it.

---

## Edge Case 4: Lookback Windows Do Not Fix the Problem

### Attempted mitigation:

```sql
WHERE event_timestamp > last_processed_at - INTERVAL '10 minutes'
```

### ASCII Sequence Diagram

```
┌────────────┐        ┌────────────┐
│ Feature Job│        │ Model Job  │
└─────┬──────┘        └─────┬──────┘
      │ DELETE+RECOMPUTE    │ UPSERT+INCREMENT
      │─────────────────── │───────────────────
```

### Results:

- double counting OR
- delete/insert races OR
- need cross-aggregator locking

🚨 **Parallelism advantage is eliminated, correctness still not guaranteed.**

---

## Edge Case 5: Watermark Lies About Reality

### ASCII Sequence Diagram

```
Checkpoint Table:
(cust1, feature) → 08:30
(cust1, model)   → 08:00

Question:
"Are all events ≤ 08:10 processed?"

Answer:
Feature: YES
Model:   NO
```

🚨 **There is no single checkpoint that represents a consistent system state.**

---

## Summary of Failure Modes

| Failure Mode              | Occurs |
|---------------------------|--------|
| Partial event processing  | ✅     |
| Silent data corruption    | ✅     |
| Late event loss           | ✅     |
| Inconsistent dashboards   | ✅     |
| Unsafe retries            | ✅     |
| No safe recovery point    | ✅     |

---

## Accepted Design: Per-Customer Watermarks

### Schema

```
(customer_id, aggregation_name) → last_processed_at
```

### ASCII Sequence Diagram (Correct Model)

```
┌───────────────┐        ┌───────────────┐
│ Customer A Job│        │ Customer B Job│
└─────┬─────────┘        └─────┬─────────┘
      │ lock A watermark       │ lock B watermark
      │ process all aggs       │ process all aggs
      │ commit                 │ commit
      │─────────────────────── │───────────────────────
```

### Properties:

- One watermark per customer
- All aggregators processed together
- Parallelism across customers
- Serialization within a customer

---

## Restored Invariant

> **For a given customer, an event is either fully processed across all aggregators, or not processed at all.**

This invariant holds at all times.

---

## Design Principle (Key Takeaway)

> **Watermarks must align with natural data ownership boundaries.**  
> Aggregators are derived dimensions and must never own progress.

---

## Final Decision

We explicitly reject `(customer_id, aggregator)` watermarks due to unresolvable correctness and recovery issues.

We use per-customer watermarks to achieve:

- ✅ correctness
- ✅ safe parallelism
- ✅ deterministic retries
- ✅ operational sanity at high volume

---

## v2: Ingestion-Time Watermark

### Problem

v1 stored `last_processed_event_timestamp` and selected events with `timestamp > watermark`.
`timestamp` is set by the client (when the LLM call happened). With SDK buffering, retries, batch
ingestion and clock skew, an event can arrive **after** the watermark has already moved past its
`timestamp`. Such an event is never selected and is silently missing from every rollup.

```
08:00  event E3 happens (timestamp = 08:00), SDK buffers it
08:05  job runs, processes events up to timestamp 08:04, watermark = 08:04
08:06  SDK flushes E3 (timestamp 08:00 < watermark 08:04)
08:10  job runs: WHERE timestamp > 08:04  → E3 skipped forever
```

### Design

- `usage_events.ingested_at TIMESTAMPTZ NOT NULL DEFAULT NOW()` records when the server stored the row.
  It is set by the column default (the inserting transaction's start time), never by the client.
- The watermark column is `aggregation_watermark.last_processed_ingested_at`.
- The worker selects:

```sql
ingested_at >  COALESCE(last_processed_ingested_at, '1970-01-01')
AND ingested_at <= NOW() - INTERVAL '30 seconds'
```

  and advances the watermark to `MAX(ingested_at)` of the selected events.
- Rollup rows are still keyed by the event's own UTC day: `(timestamp AT TIME ZONE 'UTC')::date`.
  An event with last week's `timestamp` ingested today increments last week's daily row.

### Why the 30-second lag

`NOW()` in Postgres is the transaction start time, so a row's `ingested_at` can be slightly older
than its commit time. Without a lag, the worker could advance the watermark past an `ingested_at`
whose transaction had not committed yet; when it commits, its rows would be behind the watermark.
Only processing rows older than 30 seconds leaves room for in-flight ingestion transactions
(single inserts and 500-event batches finish well within that) to commit first.

### Properties

- Late events are always aggregated exactly once (the per-customer `FOR UPDATE` lock from v1 still
  serializes jobs for a customer).
- Rollups lag ingestion by at least 30 seconds plus one job interval.
- `ingested_at` is not the partition key, so the selection uses the parent-level
  `(customer_id, ingested_at)` index on every partition; fine at our retention.
- Events with no user aggregators still roll up under the `provider` and `model` aggregators,
  which the ingestion service always adds.
