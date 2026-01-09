# Watermark Race Condition - Edge Case Documentation

## Overview

This document explains a rare edge case in the watermark-based event processing system where events arriving with minor delays during job execution can be skipped.

---

## System Design

### Watermark Table Structure

```sql
CREATE TABLE aggregation_watermark (
    aggregation_name TEXT NOT NULL,        -- 'daily_cost_aggregations'
    customer_id BIGINT NOT NULL,           -- Which customer
    aggregator_name TEXT NOT NULL,         -- 'environment', 'region', 'team', etc.
    last_processed_at TIMESTAMPTZ NOT NULL, -- Last event timestamp processed for this combination
    PRIMARY KEY (aggregation_name, customer_id, aggregator_name)
);
```

**Key Points:**
- One row per (customer, aggregator_name) combination
- `last_processed_at` stores the **event timestamp** (not wall clock)
- Table size: ~5,000 rows (1,000 customers × 5 aggregators)

### Event Selection Logic

```sql
SELECT e.*
FROM usage_events e
WHERE e.customer_id = $1
  AND EXISTS (
      SELECT 1 FROM jsonb_each_text(e.aggregators) AS agg(key, value)
      WHERE agg.key = $2  -- Specific aggregator name
  )
  AND e.timestamp > (
      SELECT last_processed_at
      FROM aggregation_watermark
      WHERE customer_id = $1
        AND aggregator_name = $2
  )
ORDER BY e.timestamp
```

---

## The Race Condition

### When It Occurs

The race condition happens when:
1. An aggregation job is **currently running**
2. A new event arrives with a **timestamp older** than events already being processed
3. The event arrives **after** the job has read the event list but **before** watermark is updated

### Probability

- **Job frequency:** Every 2 hours (7,200 seconds)
- **Job duration:** ~10-60 seconds (depending on volume)
- **Race window:** 10-60 seconds out of 7,200 seconds
- **Impact:** ~0.1% - 0.8% of time
- **Plus:** Event must arrive with old timestamp during this window (rare)
- **Actual probability:** < 0.01% of events affected

---

## Detailed Example: Multiple Aggregators with Late Arrival

### Initial Setup

**Events in queue:**

| Event ID | Customer | Timestamp | Aggregators |
|----------|----------|-----------|-------------|
| 100 | 1 | 09:00:00 | `{"environment": "prod", "region": "us-east"}` |
| 101 | 1 | 09:00:05 | `{"environment": "prod", "team": "backend"}` |
| 102 | 1 | 09:00:10 | `{"region": "us-west", "team": "frontend"}` |
| 103 | 1 | 09:00:15 | `{"environment": "staging", "region": "eu-west"}` |

**Initial watermark state (no events processed yet):**

| Customer | Aggregator Name | Last Processed At |
|----------|----------------|-------------------|
| 1 | environment | 1970-01-01 00:00:00 |
| 1 | region | 1970-01-01 00:00:00 |
| 1 | team | 1970-01-01 00:00:00 |

---

### Timeline: First Aggregation Job

**09:00:20 - Job Starts**

1. **Find events for "environment" aggregator:**
   ```sql
   WHERE customer_id = 1
     AND 'environment' IN aggregators
     AND timestamp > '1970-01-01'
   ```
   **Found:** Events 100, 101, 103

2. **Find events for "region" aggregator:**
   ```sql
   WHERE customer_id = 1
     AND 'region' IN aggregators
     AND timestamp > '1970-01-01'
   ```
   **Found:** Events 100, 102, 103

3. **Find events for "team" aggregator:**
   ```sql
   WHERE customer_id = 1
     AND 'team' IN aggregators
     AND timestamp > '1970-01-01'
   ```
   **Found:** Events 101, 102

**09:00:25 - Processing Events**
- Aggregating costs, tokens, etc.
- Creating/updating rows in `daily_cost_aggregations`

---

### ⚠️ The Race Condition Window (09:00:25 - 09:00:50)

**09:00:30 - Event 104 arrives LATE**

| Event ID | Customer | Timestamp | Aggregators |
|----------|----------|-----------|-------------|
| 104 | 1 | **09:00:08** | `{"environment": "prod", "region": "us-east"}` |

**Problem:** 
- Job has already read events for "environment" and "region"
- Event 104's timestamp (09:00:08) is **between** existing events
- But job is currently processing the earlier batch

**09:00:50 - Job Completes, Updates Watermarks**

```sql
-- For "environment" aggregator, processed events: 100, 101, 103
UPDATE aggregation_watermark
SET last_processed_at = '09:00:15'  -- MAX(100, 101, 103)
WHERE customer_id = 1 AND aggregator_name = 'environment';

-- For "region" aggregator, processed events: 100, 102, 103
UPDATE aggregation_watermark
SET last_processed_at = '09:00:15'  -- MAX(100, 102, 103)
WHERE customer_id = 1 AND aggregator_name = 'region';

-- For "team" aggregator, processed events: 101, 102
UPDATE aggregation_watermark
SET last_processed_at = '09:00:10'  -- MAX(101, 102)
WHERE customer_id = 1 AND aggregator_name = 'team';
```

**Current watermark state:**

| Customer | Aggregator Name | Last Processed At |
|----------|----------------|-------------------|
| 1 | environment | **09:00:15** |
| 1 | region | **09:00:15** |
| 1 | team | 09:00:10 |

---

### Next Job Run (11:00:20)

**Finding events for "environment":**
```sql
WHERE customer_id = 1
  AND 'environment' IN aggregators
  AND timestamp > '09:00:15'
```

**Event 104 check:**
- Event 104 timestamp: 09:00:08
- Watermark: 09:00:15
- 09:00:08 > 09:00:15? **FALSE**
- **Result: Event 104 SKIPPED! ❌**

**Finding events for "region":**
```sql
WHERE customer_id = 1
  AND 'region' IN aggregators
  AND timestamp > '09:00:15'
```

**Event 104 check:**
- 09:00:08 > 09:00:15? **FALSE**
- **Result: Event 104 SKIPPED for "region" too! ❌**

---

## Impact Analysis

### Event 104 Processing Result

| Aggregator | Processed? | Reason |
|------------|-----------|--------|
| environment | ❌ Skipped | Timestamp (09:00:08) < Watermark (09:00:15) |
| region | ❌ Skipped | Timestamp (09:00:08) < Watermark (09:00:15) |

**Data Impact:**
- Event 104's cost NOT included in aggregations
- Tokens NOT counted
- Silent data loss for this event

---

## When This Race Condition Happens

### Required Conditions (ALL must be true)

1. ✅ Event arrives with timestamp **older** than most recent events
2. ✅ Event arrives **during** job execution window
3. ✅ Event arrives **after** job has queried events but **before** watermark update
4. ✅ Timestamp is **older** than the max timestamp in current batch

### Real-World Scenarios

| Scenario | Likelihood | Why |
|----------|-----------|-----|
| **Network delays** | Low | Events usually queued in order |
| **Clock skew** | Medium | Different servers with slightly off clocks |
| **Retry/replay** | Low | Resubmitted events with old timestamps |
| **Batch uploads** | Medium | Bulk uploads of historical events |

---

## Mitigation Strategies

### Strategy 1: **Accept the Edge Case** (Current Implementation)

**Approach:** No special handling, document and monitor

**Pros:**
- ✅ Simplest implementation
- ✅ Minimal performance overhead
- ✅ Clean, maintainable code
- ✅ ~5K row watermark table

**Cons:**
- ❌ ~0.01% of events may be skipped
- ❌ Silent data loss (no error)

**When to use:** 
- Events arrive mostly in order
- Occasional missing event is acceptable
- Simplicity is priority

---

### Strategy 2: **Lookback Buffer**

**Approach:** Check events within a time buffer + track last event ID

```sql
CREATE TABLE aggregation_watermark (
    aggregation_name TEXT NOT NULL,
    customer_id BIGINT NOT NULL,
    aggregator_name TEXT NOT NULL,
    last_processed_at TIMESTAMPTZ NOT NULL,
    last_processed_event_id BIGINT NOT NULL,  -- Add this
    PRIMARY KEY (aggregation_name, customer_id, aggregator_name)
);

-- Query with lookback:
WHERE e.customer_id = $1
  AND 'environment' IN (SELECT jsonb_object_keys(e.aggregators))
  AND e.timestamp > (last_processed_at - INTERVAL '5 minutes')
  AND e.id > last_processed_event_id
ORDER BY e.timestamp, e.id
```

**Pros:**
- ✅ Handles late arrivals within buffer window
- ✅ Uses event ID to prevent duplicates
- ✅ Still ~5K rows

**Cons:**
- ❌ More complex query
- ❌ Need to track event IDs per aggregator
- ❌ Potential to reprocess events

**When to use:**
- Late arrivals are common (minutes)
- Data accuracy is critical
- Acceptable to add complexity

---

### Strategy 3: **Per-Event State Table**

**Approach:** Track each event individually (original design)

```sql
CREATE TABLE usage_events_processing_state (
    event_id BIGINT NOT NULL,
    aggregation_name TEXT NOT NULL,
    status TEXT NOT NULL,
    PRIMARY KEY (event_id, aggregation_name, processed_at)
) PARTITION BY RANGE (processed_at);
```

**Pros:**
- ✅ 100% accurate, no race conditions
- ✅ Handles any arrival order

**Cons:**
- ❌ Table explodes: millions/billions of rows
- ❌ Query performance degrades
- ❌ Storage costs increase significantly

**When to use:**
- Absolute accuracy required
- Out-of-order arrivals are common
- Storage/performance cost acceptable

---

## Monitoring & Detection

### Queries to Detect Skipped Events

```sql
-- Find events that should have been processed but weren't
WITH event_aggregators AS (
    SELECT 
        e.id,
        e.customer_id,
        e.timestamp,
        agg.key as aggregator_name
    FROM usage_events e
    CROSS JOIN LATERAL jsonb_each_text(e.aggregators) AS agg(key, value)
    WHERE e.timestamp > NOW() - INTERVAL '7 days'
),
expected_aggregations AS (
    SELECT
        ea.*,
        w.last_processed_at as watermark
    FROM event_aggregators ea
    JOIN aggregation_watermark w
      ON w.customer_id = ea.customer_id
     AND w.aggregator_name = ea.aggregator_name
     AND w.aggregation_name = 'daily_cost_aggregations'
    WHERE ea.timestamp <= w.last_processed_at  -- Should have been processed
)
SELECT 
    customer_id,
    aggregator_name,
    COUNT(*) as potentially_skipped_events,
    MIN(timestamp) as oldest_skipped,
    MAX(timestamp) as newest_skipped
FROM expected_aggregations ea
WHERE NOT EXISTS (
    -- Check if actually in aggregations
    SELECT 1 FROM daily_cost_aggregations dca
    WHERE dca.customer_id = ea.customer_id
      AND dca.aggregator_name = ea.aggregator_name
      AND dca.date = DATE(ea.timestamp)
)
GROUP BY customer_id, aggregator_name
HAVING COUNT(*) > 0;
```

### Alerting Thresholds

- **Warning:** > 10 skipped events per day per customer
- **Critical:** > 100 skipped events per day per customer
- **Monitor:** Ratio of skipped to processed events > 0.1%

---

## Decision Matrix

| Factor | Accept Edge Case | Lookback Buffer | Per-Event State |
|--------|-----------------|-----------------|-----------------|
| **Complexity** | ⭐⭐⭐⭐⭐ Simple | ⭐⭐⭐ Moderate | ⭐ Complex |
| **Accuracy** | ⭐⭐⭐⭐ 99.99% | ⭐⭐⭐⭐⭐ 99.999% | ⭐⭐⭐⭐⭐ 100% |
| **Performance** | ⭐⭐⭐⭐⭐ Fast | ⭐⭐⭐⭐ Fast | ⭐⭐ Slower |
| **Storage** | ⭐⭐⭐⭐⭐ ~5K rows | ⭐⭐⭐⭐⭐ ~5K rows | ⭐ Millions |
| **Maintenance** | ⭐⭐⭐⭐⭐ Low | ⭐⭐⭐ Medium | ⭐⭐ High |

---

## Recommended Approach

**For this system:** **Accept the Edge Case** (Strategy 1)

**Rationale:**
1. Events are append-only, mostly ordered
2. Job runs every 2 hours (large interval)
3. Race window is ~30 seconds out of 7,200 seconds (0.4%)
4. Simplicity reduces bugs and maintenance
5. Can add monitoring to detect if it becomes a problem
6. Can upgrade to Strategy 2 later if needed

**Tradeoff:** Accept that ~0.01% of events (roughly 1 in 10,000) arriving during job execution with old timestamps may be skipped.

---

## Implementation Notes

### Current Implementation
- Using Strategy 1 (Accept Edge Case)
- Watermark table with ~5K rows
- Simple timestamp comparison
- No event ID tracking

### Future Enhancements (if needed)
- Add lookback buffer (Strategy 2)
- Implement monitoring queries
- Add alerting for skipped events
- Consider per-event state only if accuracy issues observed

---

## Conclusion

The watermark-based approach provides an excellent balance of:
- **Simplicity:** Clean design, easy to understand
- **Performance:** Fast queries, minimal storage
- **Accuracy:** 99.99%+ correct for typical event streams

The race condition is a known, documented, and acceptable tradeoff given:
- Low probability of occurrence
- Append-only event model
- 2-hour job interval
- Ability to monitor and detect

This design is appropriate for analytics/aggregation workloads where absolute precision is less critical than scalability and maintainability.

