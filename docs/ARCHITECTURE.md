# LLM-Meter architecture — explained step by step

This document starts with the big picture and goes deeper one level at a time.
You can stop reading at any level and still have a correct (just less detailed) picture.

- **Level 1** — What the product does
- **Level 2** — The three paths: write, process, read
- **Level 3** — The moving parts (programs that run)
- **Level 4** — The database tables, one by one
- **Level 5** — Following one event through the whole system
- **Level 6** — The SQL queries, explained line by line
- **Level 7** — Background housekeeping (partitions and retention)
- **Cost alerts** — alert rules, alerts, and when they are evaluated
- **Glossary**
- **Known problems and planned changes**

> This describes the code on `main` as of Nov 2026. Places that tasks 001 and 002 will change are marked
> with **"Planned change"**.

---

## Level 1 — What the product does

Companies use AI models like GPT-4o or Claude in their apps. Every call costs money.
The bill from OpenAI says *how much* they spent, but not *where*:
which feature? which of their customers? which environment?

LLM-Meter answers "where did the money go?".

```mermaid
flowchart LR
    A["Customer's app<br/>calls OpenAI / Anthropic"] -->|"after each AI call:<br/>'I used 1200 tokens of gpt-4o<br/>for feature=chat, customer=acme'"| B["LLM-Meter"]
    B --> C["Dashboard:<br/>cost per day, per feature,<br/>per customer, per model"]
```

Important: the customer's app only sends **numbers and tags** (model name, token counts, labels like
`feature=chat`). It never sends the prompt or the AI's answer. Their API keys for OpenAI stay in their app.

---

## Level 2 — The three paths

Everything in the backend belongs to one of three paths.

```mermaid
flowchart LR
    subgraph W["1 - WRITE path (fast)"]
        direction TB
        W1["App sends an event"] --> W2["We save it as one row"]
    end
    subgraph P["2 - PROCESS path (background)"]
        direction TB
        P1["Every few minutes"] --> P2["Add up new events<br/>into daily totals"]
    end
    subgraph R["3 - READ path (dashboard)"]
        direction TB
        R1["User opens dashboard"] --> R2["We read the daily totals"]
    end
    W --> P --> R
```

**Why split it like this?**

Imagine a customer sends 1 million events a month. If the dashboard had to add up 1 million rows every time someone
opened it, it would be slow. So:

1. **Write path:** just save each event. Don't do any heavy work. This keeps the app's request fast.
2. **Process path:** in the background, add up the new events into a small "daily totals" table.
3. **Read path:** the dashboard only reads that small table. 1 million events become maybe a few thousand total rows.

An everyday analogy:

| Path | Analogy |
|---|---|
| Write | Dropping every receipt into a box |
| Process | Once an evening, writing the day's totals into a notebook |
| Read | Looking at the notebook instead of sorting through the box |

---

## Level 3 — The moving parts

Now let's name the actual programs.

```mermaid
flowchart TB
    subgraph Client["Outside"]
        APP["Customer's app"]
        FE["React dashboard<br/>(frontend repo)"]
    end

    subgraph Go["Go server (one program, several parts)"]
        API["HTTP API<br/>(chi router)"]
        JC["Aggregation fanout<br/>(River periodic job)"]
        WK["Aggregation worker"]
        MS["Partition maintenance<br/>(monthly River periodic job)"]
    end

    subgraph PG["PostgreSQL (one database, schema llm_meter)"]
        T1[("Raw events")]
        T2[("Daily totals")]
        T3[("Job queue<br/>(River tables)")]
        T4[("Everything else")]
    end

    APP -->|"POST /api/v1/usage-events"| API
    FE -->|"GET/POST /api/v1/dashboard/..."| API
    API --> T1
    API --> T2
    API --> T4
    JC -->|"puts jobs in"| T3
    T3 -->|"hands jobs to"| WK
    WK -->|"reads"| T1
    WK -->|"writes"| T2
    MS -->|"creates/drops monthly tables"| T1
    MS --> T2
```

| Part | What it does | Where in code |
|---|---|---|
| **HTTP API** | Receives requests, checks the API key, calls services, returns JSON | `router/`, `handler/`, `middleware/` |
| **Errors** | Services return `apperr` errors (not found, conflict, invalid, ...). `response.Error` picks one response strategy per kind, so handlers never map errors themselves; anything else is logged and answered with a generic 500 | `apperr/`, `response/` |
| **Services** | The business logic (pricing, building dashboard numbers) | `service/` |
| **Repositories** | The only code that talks SQL to the database | `repository/` |
| **River** | A job queue library. It stores jobs **inside Postgres** (no Redis needed) and runs them on workers. Periodic jobs are scheduled only by the elected leader, so running several servers never duplicates them | `jobs/river.go` |
| **Aggregation fanout** | Periodic job. Every N minutes it puts one "aggregate this customer" job per customer into the queue | `jobs/aggregation.go` |
| **Aggregation worker** | Runs one job: adds up one customer's new events into daily totals | `jobs/aggregation.go`, SQL in `repository/aggregation.repository.go` |
| **Partition maintenance** | Monthly periodic job: creates next months' tables and deletes expired ones | `jobs/maintenance.go`, `service/partition_maintenance.service.go` |
| **Alert evaluation** | Queued by the aggregation worker (same transaction) for every customer with new spend; checks that customer's alert rules | `jobs/alerts.go`, `service/alert.service.go` |
| **Alert period rollover** | Daily periodic job (00:05 UTC): closes alerts whose day/week/month has ended | `jobs/alerts.go` |
| **PostgreSQL** | Stores everything, in a schema (folder) called `llm_meter` | `migrations/init_schema.sql` |

All Go parts run inside **one program** (`main.go` starts them all). That keeps deployment simple.

How the code layers talk to each other (for any request):

```mermaid
flowchart LR
    R["router<br/>which URL → which handler"] --> H["handler<br/>read request, validate, write response"]
    H --> S["service<br/>business logic"]
    S --> RP["repository<br/>SQL"]
    RP --> DB[("Postgres")]
```

---

## Level 4 — The database tables

There are 13 tables. Don't try to remember them all — they fall into 7 groups.

```mermaid
flowchart TB
    subgraph G1["Group 1 - Who"]
        customers
    end
    subgraph G2["Group 2 - Price list"]
        llm_model
    end
    subgraph G3["Group 3 - Raw data"]
        usage_events
        aggregators
    end
    subgraph G4["Group 4 - Summaries"]
        daily_cost_aggregations
    end
    subgraph G5["Group 5 - Bookkeeping"]
        aggregation_watermark
        usage_events_processing_state["usage_events_processing_state<br/>(unused)"]
    end
    subgraph G6["Group 6 - Dashboard layout"]
        dashboard_widgets
    end
    subgraph G7["Group 7 - Cost alerts"]
        alert_rules
        alerts
    end
```

How they connect:

```mermaid
erDiagram
    customers ||--o{ usage_events : "sends"
    customers ||--o{ aggregators : "uses tag names"
    customers ||--o{ daily_cost_aggregations : "has totals"
    customers ||--|| aggregation_watermark : "has one bookmark"
    customers ||--o{ dashboard_widgets : "saved cards and charts"
    customers ||--o{ alert_rules : "configures"
    alert_rules ||--o{ alerts : "fires (once per period)"
    aggregators ||--o{ daily_cost_aggregations : "describes"
    llm_model ||..o{ usage_events : "prices (looked up, no FK)"
```

Below, each table gets: **what it is**, **why it exists**, **important columns**, and **an example row**.

### Group 1 — `customers` (who is using LLM-Meter)

- **What:** one row per company that signed up.
- **Why:** every other table points at a customer, so each company only ever sees its own data.
- **Important columns:**
  - `id` — the number everything else refers to.
  - `api_key_hash` — a scrambled version of their API key. We never store the real key.
  When a request comes in with `Authorization: Bearer llm_xxx`, we scramble `llm_xxx` the same way and compare.
  - `is_active` — set to false to block an account.
  - `last_used_at` — when they last made a request.

| id | name | email | api_key_hash | is_active |
|---|---|---|---|---|
| 7 | Acme Inc | admin@acme.com | `$2a$10$...` | true |

> **Planned change (002):** the scrambling switches from bcrypt to SHA-256 so lookup is one fast query.

### Group 2 — `llm_model` (the price list)

- **What:** how much each AI model costs per 1 million tokens.
- **Why:** customers send token counts, not dollars. We turn tokens into dollars using this table.
- **Important columns:**
  - `provider`, `model` — e.g. `openai`, `gpt-4o`.
  - `input_cost_per_1m`, `output_cost_per_1m` — price of 1 million input/output tokens.
  - `effective_from`, `effective_to` — **when this price was valid**. Providers change prices. When that happens we
  don't edit the old row; we close it (`effective_to` = the change date) and add a new row. That way an event from
  last month is still priced with last month's price.

| provider | model | input_cost_per_1m | output_cost_per_1m | effective_from | effective_to |
|---|---|---|---|---|---|
| openai | gpt-4o | 5.00 | 15.00 | 2024-05-13 | *(empty = still valid)* |

> **Planned change (001):** extra price columns for cached tokens, cache writes and batch discount, plus an admin
> API to add new prices.

### Group 3a — `usage_events` (the raw data, "the receipts box")

- **What:** one row per AI call the customer made.
- **Why:** this is the source of truth. If a total ever looks wrong, we can always recompute from here.
- **Important columns:**
  - `timestamp` — when the AI call happened.
  - `customer_id` — whose event.
  - `provider_id`, `model` — e.g. `openai`, `gpt-4o`.
  - `input_tokens`, `output_tokens` — how much was used.
  - `cost` — dollars, calculated by us when the event arrives.
  - `aggregators` — the **tags**, stored as JSON. See below.

| id | timestamp | customer_id | model | input_tokens | output_tokens | cost | aggregators |
|---|---|---|---|---|---|---|---|
| 501 | 2026-11-21 10:15 | 7 | gpt-4o | 1200 | 450 | 0.012750 | `{"feature":"chat","customer":"acme","model":"gpt-4o","provider":"openai"}` |

**What are "aggregators" (tags)?**
They are labels the customer attaches to each event so they can later ask "how much did *X* cost?".
The customer picks the names: `feature`, `customer`, `team`, `environment`, anything.
We always add two tags ourselves: `model` and `provider`.
In the code and UI they are also called **dimensions** — same thing.

**Why is it split by month?** This table is **partitioned**: Postgres secretly stores each month as its own
table (`usage_events_2026_11`, `usage_events_2026_12`, ...). You still query `usage_events` normally.
Benefits:

- Deleting old data = dropping one whole month table. Instant, instead of deleting millions of rows one by one.
- Queries for "this month" only look at this month's table.

### Group 3b — `aggregators` (the list of tag names)

- **What:** one row per tag *name* a customer has ever used (not per value).
- **Why:** the dashboard needs to show a dropdown "group by: feature / customer / model / ...".
Reading that list from millions of events would be slow, so we keep it here.
New names are added automatically the first time an event uses them.
- **Important columns:** `name` (e.g. `feature`), `type` (`metric` for customer-defined tags, `model`, `provider`),
`display_name` (pretty label for the UI), `customer_id`.

| id | customer_id | name | type | display_name |
|---|---|---|---|---|
| 31 | 7 | feature | metric | Feature |
| 32 | 7 | model | model | Model |
| 33 | 7 | provider | provider | Provider |

### Group 4 — `daily_cost_aggregations` (the summaries, "the notebook")

- **What:** totals per **customer + day + tag name + tag value**.
- **Why:** this is what the dashboard reads. It's small and already added up.
- **Important columns:** `date`, `aggregator_name` (tag name), `aggregator_value` (tag value), `cost`,
`input_tokens`, `output_tokens`.
- **The one rule:** there is exactly **one row** for each (customer, date, tag name, tag value).
That's its primary key.

Example — Acme on Nov 21, after 3 chat calls and 1 search call:

| customer_id | date | aggregator_name | aggregator_value | cost |
|---|---|---|---|---|
| 7 | 2026-11-21 | feature | chat | 0.30 |
| 7 | 2026-11-21 | feature | search | 0.10 |
| 7 | 2026-11-21 | model | gpt-4o | 0.40 |
| 7 | 2026-11-21 | provider | openai | 0.40 |

Notice: the same $0.40 of spending appears in the `feature` rows (0.30 + 0.10), again in the `model` row,
and again in the `provider` row. **That's on purpose** — it lets us answer "by feature" and "by model" from one table.
But it means: **never add rows across different tag names**, or you count the money several times.
Always filter to one `aggregator_name` first.

Also partitioned by month, like `usage_events`.

**Is this a "materialized view"?** No — it's a normal table that we fill ourselves. A real Postgres materialized
view would have to **recompute everything** on each refresh. Our way only adds the **new** events each time. See Level 5.

### Group 5 — `aggregation_watermark` (the bookmark)

- **What:** one row per customer saying "I've added up all events **up to this time**".
- **Why:** so each background run only processes events it hasn't seen yet. Without it we'd either re-add old
events (double counting) or have to recompute everything.
- **Important columns:** `customer_id`, `aggregation_name` (always `'daily_cost_aggregations'` today),
`last_processed_event_timestamp`.
- Created when a customer registers (empty = "nothing processed yet").
- The job creator also uses this table as **the list of customers to process**.

| customer_id | aggregation_name | last_processed_event_timestamp |
|---|---|---|
| 7 | daily_cost_aggregations | 2026-11-21 10:15:00 |

> **Planned change (001):** the bookmark will track *when we received* events (`ingested_at`) instead of when they
> happened. Explained in Level 5, step 4.

`usage_events_processing_state` — left over from an older design. Created but never used.

> **Planned change (002):** deleted.

### Group 6 — dashboard layout table

- `dashboard_widgets` — every card and chart a user added, one row each. `kind` is the section of the
page (`overview_card`, `timeseries_graph`, `top_cost_by_dimension_graph`); `type` picks how its numbers are
built (e.g. `provider`, `dimension`, `by_dimension`, `top_cost_by_dimension`); `settings` holds that type's
inputs (`{"provider": "openai"}` or `{"dimension": "feature"}`); `index` is the position within its kind.
- **Why:** each customer builds their own dashboard; this table remembers it. It stores **settings only**,
never numbers. Numbers are always computed fresh from `daily_cost_aggregations`.
- In Go, each `type` is a `WidgetStrategy` (`service/*_strategy.go`) registered in `main.go`; the strategy
declares which settings it needs and builds the widget's numbers.

| id | customer_id | kind | type | name | settings | index |
|---|---|---|---|---|---|---|
| 1 | 7 | overview_card | provider | OpenAI total spend | {"provider": "openai"} | 0 |
| 2 | 7 | timeseries_graph | by_dimension | Cost by Feature | {"dimension": "feature"} | 0 |

### Group 7 — cost alert tables

- `alert_rules` — one row per condition a customer configured, e.g. "critical when monthly spend reaches 80% of
$1,000". `type` picks the `AlertRuleStrategy` (`budget_percent`, `spend_amount`, `cost_spike`); `settings` holds
that type's inputs plus an optional scope (`{"dimension": "provider", "value": "openai"}`); `period` is `day`,
`week` (Monday–Sunday) or `month`, all UTC. Max 50 per customer.
- `alerts` — one row per firing of a rule. `UNIQUE (rule_id, period_start)` makes a rule fire at most once per
period. `title`, `message` and `severity` are copied from the rule when it fires; `status` goes `open` →
`resolved` (never back) with a `resolved_reason`. Deleting a rule deletes its alerts.

| id | customer_id | name | type | severity | period | settings | enabled |
|---|---|---|---|---|---|---|---|
| 7 | 7 | 80% of monthly budget | budget_percent | critical | month | {"budget_amount": 1000, "percent": 80} | true |

| id | rule_id | message | status | period_start | observed_value | threshold_value | resolved_reason |
|---|---|---|---|---|---|---|---|
| 31 | 7 | Spent $812.40 of $1000.00 monthly budget (81%). | open | 2026-11-01 | 812.4 | 800 | NULL |

### River's own tables

River (the job queue) creates its own tables like `river_job` when the server starts.
You don't need to touch them; they hold the queue of "aggregate customer 7" jobs.

---

## Level 5 — Following one event through the system

Let's follow **one AI call** from Acme's app all the way to the dashboard.

### Step 1 — Acme's app sends the event

```http
POST /api/v1/usage-events
Authorization: Bearer llm_acme_secret

{
  "timestamp": "2026-11-21T10:15:00Z",
  "provider_id": "openai",
  "model": "gpt-4o",
  "input_tokens": 1200,
  "output_tokens": 450,
  "aggregators": {
    "feature":  { "value": "chat" },
    "customer": { "value": "acme-user-42" }
  }
}
```

### Step 2 — The API checks who is calling

```mermaid
sequenceDiagram
    participant App as Acme's app
    participant MW as Auth middleware
    participant DB as Postgres
    App->>MW: request with "Bearer llm_acme_secret"
    MW->>DB: find the customer whose api_key_hash matches
    DB-->>MW: customer 7, active
    MW->>MW: remember "this request is customer 7"
    MW-->>App: (continues to the handler)
```

From here on, every query uses `customer_id = 7`, so Acme can never see another company's data.

### Step 3 — The event is priced and saved

```mermaid
sequenceDiagram
    participant H as Handler
    participant S as UsageEvent service
    participant DB as Postgres
    H->>S: CreateEvent(customer 7, request)
    S->>DB: is gpt-4o in llm_model?
    DB-->>S: yes
    S->>DB: add tag names feature, customer, model, provider to aggregators (skip if they exist)
    S->>DB: INSERT into usage_events, computing cost from llm_model
    DB-->>S: saved, cost = 0.012750
    S-->>H: ok
    H-->>H: respond 201 Created
```

The cost math: `1200 / 1,000,000 × $5.00 + 450 / 1,000,000 × $15.00 = $0.006 + $0.00675 = $0.01275`.

The row now sits in `usage_events`. **Nothing is added up yet.** The request is done and fast.

### Step 4 — The background job adds it up

A few minutes later:

```mermaid
sequenceDiagram
    participant JC as Job creator (timer)
    participant Q as River queue
    participant W as Worker
    participant DB as Postgres

    JC->>DB: which customers exist? (read aggregation_watermark)
    DB-->>JC: 7, 8, 9
    JC->>Q: job {customer 7}, job {customer 8}, job {customer 9}
    Q->>W: here's job {customer 7}
    W->>DB: BEGIN (start an all-or-nothing transaction)
    W->>DB: read & lock customer 7's bookmark
    W->>DB: get customer 7's events newer than the bookmark
    W->>DB: split each event into one row per tag, sum by day, add to daily totals
    W->>DB: move the bookmark to the newest event processed
    W->>DB: COMMIT
```

What "split into one row per tag" means for our event:

```mermaid
flowchart LR
    E["1 event<br/>cost 0.01275<br/>tags: feature=chat, customer=acme-user-42,<br/>model=gpt-4o, provider=openai"]
    E --> R1["feature = chat → +0.01275"]
    E --> R2["customer = acme-user-42 → +0.01275"]
    E --> R3["model = gpt-4o → +0.01275"]
    E --> R4["provider = openai → +0.01275"]
    R1 & R2 & R3 & R4 --> D[("daily_cost_aggregations<br/>2026-11-21")]
```

Each of the 4 rows is **added to** the existing row for that day (or created if it's the first event of the day).

**Why all-or-nothing (a transaction)?** The totals and the bookmark must move together.

- If we updated totals but crashed before moving the bookmark → next run adds the same events again (double count).
- If we moved the bookmark but crashed before updating totals → those events are skipped forever.
A transaction makes both happen, or neither.

**Why lock the bookmark?** If two jobs for customer 7 ever run at the same time, the second one waits until the first
finishes. Otherwise both could add the same events.

**Why "newest event processed" and not "now"?** If an event is still being saved while the job runs, "now" would
jump past it and it would be skipped. Using the newest event we actually saw is safer.

> **Known gap / planned change (001):** the bookmark uses the event's *own* timestamp. If an event stamped 10:14
> arrives *after* the bookmark already reached 10:15 (e.g. the app buffered it), it is behind the bookmark and never
> counted. Task 001 switches the bookmark to "time we received it" (`ingested_at`) with a 30-second safety gap.

### Step 5 — The user opens the dashboard

```mermaid
sequenceDiagram
    participant U as Browser (React)
    participant API as Go API
    participant DB as Postgres

    U->>API: GET /dashboard/widgets (which cards and charts did I add?)
    API->>DB: SELECT from dashboard_widgets
    DB-->>U: [OpenAI total spend, Top feature, Cost by feature, Top drivers by customer]

    par one request per widget
        U->>API: GET /dashboard/widgets/{id}/data (for each widget)
        U->>API: total-cost-timeseries (the fixed total cost chart)
    end
    API->>DB: each reads only daily_cost_aggregations
    DB-->>U: numbers → cards and charts render
```

Two kinds of requests:

1. **"What's on my dashboard?"** — read the layout table (Group 6).
2. **"What are the numbers?"** — read `daily_cost_aggregations` (Group 4) for the chosen date range.

The raw `usage_events` table is **never** read by the dashboard.


### The whole journey on one page

```mermaid
flowchart TB
    A["1. App: POST /usage-events"] --> B["2. Auth: which customer?"]
    B --> C["3. Price it with llm_model,<br/>register tag names in aggregators,<br/>save row in usage_events"]
    C --> D["4a. Job creator: queue a job per customer"]
    D --> E["4b. Worker: events after bookmark →<br/>one row per tag → add to daily_cost_aggregations →<br/>move bookmark"]
    E --> F["5. Dashboard reads dashboard_widgets +<br/>daily_cost_aggregations"]
```

---

## Level 6 — The SQL queries, line by line

Two terms first:

- **CTE** (`WITH name AS (...)`) — a named temporary result inside one query. Think of it as
"step 1, step 2, step 3", where each step can use the previous ones.
- **Upsert** (`INSERT ... ON CONFLICT ... DO UPDATE`) — "insert this row; if it already exists, update it instead".

### 6.1 Saving an event (write path)

File: `repository/usage_event.repository.go`

```sql
WITH pricing AS (                                  -- step 1: find today's price for this model
    SELECT input_cost_per_1m, output_cost_per_1m
    FROM llm_meter.llm_model
    WHERE provider = $3 AND model = $2
      AND $1 >= effective_from                     --   price had started when the event happened
      AND (effective_to IS NULL OR $1 < effective_to)  -- and had not ended yet
    LIMIT 1
)
INSERT INTO llm_meter.usage_events                 -- step 2: save the event
       (timestamp, model, provider_id, customer_id, input_tokens, output_tokens, cost, currency, aggregators)
SELECT $1, $2, $3, $4, $5, $6,
       ($5 / 1000000.0) * p.input_cost_per_1m      --   input tokens × price
     + ($6 / 1000000.0) * p.output_cost_per_1m,    -- + output tokens × price = cost
       $7, $8
FROM pricing p
RETURNING id, timestamp, cost;
```

(`$1`, `$2`, ... are the values the Go code passes in: `$1` = timestamp, `$2` = model, and so on.)

In words: *look up the price that was valid at the event's time, multiply, and save.*

#### Example

**Input** — the values Go passes in:

| $1 timestamp | $2 model | $3 provider | $4 customer_id | $5 input_tokens | $6 output_tokens |
|---|---|---|---|---|---|
| 2026-11-21 10:15 | gpt-4o | openai | 7 | 1200 | 450 |

**Input** — the `llm_model` table (two price versions of gpt-4o):

| provider | model | input_cost_per_1m | output_cost_per_1m | effective_from | effective_to |
|---|---|---|---|---|---|
| openai | gpt-4o | 10.00 | 30.00 | 2024-01-01 | 2024-05-13 |
| openai | gpt-4o | 5.00 | 15.00 | 2024-05-13 | *(empty)* |

**After step 1** — `pricing` keeps only the version valid on 2026-11-21 (the second one):

| input_cost_per_1m | output_cost_per_1m |
|---|---|
| 5.00 | 15.00 |

**After step 2** — the new row in `usage_events`:

| id | timestamp | model | customer_id | input_tokens | output_tokens | cost |
|---|---|---|---|---|---|---|
| 501 | 2026-11-21 10:15 | gpt-4o | 7 | 1200 | 450 | **0.012750** |

The cost math: `1200 ÷ 1,000,000 × 5.00 = 0.006` plus `450 ÷ 1,000,000 × 15.00 = 0.00675` → `0.01275`.

If the model were `gpt-9` (not in the table), `pricing` would have **zero rows**, so step 2 would insert
**zero rows** — that's the "event is lost" weak spot below.

Weak spot: if the model isn't in the price list, step 1 finds nothing, so step 2 inserts nothing and the event is lost.

> **Planned change (001):** unknown models are saved with cost 0 and marked "unpriced".

### 6.2 Adding up new events (process path)

File: `repository/aggregation.repository.go`. It's **one** SQL statement with 4 steps and a final update.

#### The example we'll follow through every step

To keep the tables small, events here only have three tags (`feature`, `model`, `provider`) and costs are rounded.
Tokens are added up exactly the same way as cost, so the examples only show cost.

**Starting state — `usage_events` for customer 7:**

| id | timestamp | cost | aggregators (the JSON tags) |
|---|---|---|---|
| 101 | 2026-11-21 09:50 | 0.05 | `{"feature":"chat", "model":"gpt-4o", "provider":"openai"}` |
| 102 | 2026-11-21 10:05 | 0.02 | `{"feature":"chat", "model":"gpt-4o", "provider":"openai"}` |
| 103 | 2026-11-21 10:20 | 0.01 | `{"feature":"search", "model":"gpt-4o-mini", "provider":"openai"}` |
| 104 | 2026-11-21 10:30 | 0.03 | `{"feature":"chat", "model":"gpt-4o", "provider":"openai"}` |

**Starting state — `aggregation_watermark`** (the last run stopped at 10:00, so event 101 was already counted):

| customer_id | aggregation_name | last_processed_event_timestamp |
|---|---|---|
| 7 | daily_cost_aggregations | 2026-11-21 10:00 |

**Starting state — `aggregators`** (tag names customer 7 uses):

| id | customer_id | name | type |
|---|---|---|---|
| 31 | 7 | feature | metric |
| 32 | 7 | model | model |
| 33 | 7 | provider | provider |

**Starting state — `daily_cost_aggregations`** (totals from earlier runs today):

| date | aggregator_name | aggregator_value | cost |
|---|---|---|---|
| 2026-11-21 | feature | chat | 0.30 |
| 2026-11-21 | feature | search | 0.10 |
| 2026-11-21 | model | gpt-4o | 0.40 |
| 2026-11-21 | provider | openai | 0.40 |

Notice each tag name adds up to the same 0.40 (feature: 0.30 + 0.10, model: 0.40, provider: 0.40).
That stays true after every run.

Now the job runs for customer 7 (`$1 = 7`).

**Step A — read and lock the bookmark**

```sql
WITH watermark AS (
    SELECT last_processed_event_timestamp
    FROM llm_meter.aggregation_watermark
    WHERE customer_id = $1 AND aggregation_name = 'daily_cost_aggregations'
    FOR UPDATE          -- lock: another job for this customer must wait
),
```

**Output of step A — `watermark`** (one row, one column):

| last_processed_event_timestamp |
|---|
| 2026-11-21 10:00 |

The row is now locked until the transaction ends. If a second job for customer 7 starts, it waits here.

**Step B — pick only events after the bookmark**

```sql
selected_events AS (
    SELECT *
    FROM llm_meter.usage_events
    WHERE customer_id = $1
      AND timestamp > COALESCE(
            (SELECT last_processed_event_timestamp FROM watermark),
            TIMESTAMP '1970-01-01')   -- no bookmark yet (new customer) → start from the beginning
),
```

`COALESCE(a, b)` = "use `a`; if `a` is empty, use `b`".

**Output of step B — `selected_events`** (only events after 10:00; event 101 at 09:50 is left out):

| id | timestamp | cost | aggregators |
|---|---|---|---|
| 102 | 2026-11-21 10:05 | 0.02 | `{"feature":"chat", "model":"gpt-4o", "provider":"openai"}` |
| 103 | 2026-11-21 10:20 | 0.01 | `{"feature":"search", "model":"gpt-4o-mini", "provider":"openai"}` |
| 104 | 2026-11-21 10:30 | 0.03 | `{"feature":"chat", "model":"gpt-4o", "provider":"openai"}` |

For a brand-new customer, `watermark` would be empty, `COALESCE` would give `1970-01-01`, and all four events
would be selected.

**Step C — one row per tag**

```sql
expanded AS (
    SELECT e.customer_id,
           DATE(e.timestamp) AS date,           -- 2026-11-21 10:15 → 2026-11-21
           d.key   AS aggregator_name,          -- e.g. 'feature'
           d.value AS aggregator_value,         -- e.g. 'chat'
           a.type  AS aggregator_type,
           a.id    AS aggregator_id,
           e.cost, e.input_tokens, e.output_tokens, e.timestamp
    FROM selected_events e
    CROSS JOIN LATERAL jsonb_each_text(e.aggregators) d   -- unpack the JSON tags into rows
    JOIN llm_meter.aggregators a
      ON d.key = a.name AND e.customer_id = a.customer_id
),
```

This step has three small pieces. Let's look at each one separately.

**Piece 1 — `jsonb_each_text` on one event.** It takes a JSON object and returns one row per key.

Input (event 102's `aggregators`):

```json
{"feature": "chat", "model": "gpt-4o", "provider": "openai"}
```

Output (`d`):

| key | value |
|---|---|
| feature | chat |
| model | gpt-4o |
| provider | openai |

**Piece 2 — `CROSS JOIN LATERAL`.** "For **each** event, run `jsonb_each_text` on **that** event's JSON, and glue the
event's columns onto every row it returns." So 3 events × 3 tags = 9 rows:

| e.id | e.timestamp | e.cost | d.key | d.value |
|---|---|---|---|---|
| 102 | 10:05 | 0.02 | feature | chat |
| 102 | 10:05 | 0.02 | model | gpt-4o |
| 102 | 10:05 | 0.02 | provider | openai |
| 103 | 10:20 | 0.01 | feature | search |
| 103 | 10:20 | 0.01 | model | gpt-4o-mini |
| 103 | 10:20 | 0.01 | provider | openai |
| 104 | 10:30 | 0.03 | feature | chat |
| 104 | 10:30 | 0.03 | model | gpt-4o |
| 104 | 10:30 | 0.03 | provider | openai |

The cost repeats on each of an event's rows. That's intended (see "the one rule" in Level 4, Group 4).

**Piece 3 — `JOIN llm_meter.aggregators`.** Looks up each tag name in the `aggregators` table to get its `id` and
`type`. `feature` → (31, metric), `model` → (32, model), `provider` → (33, provider).
(A tag name that isn't in `aggregators` would be dropped here — that's why ingestion registers new names first.)

**Output of step C — `expanded`** (`DATE(...)` also turned the timestamp into a day):

| customer_id | date | aggregator_name | aggregator_value | aggregator_type | aggregator_id | cost |
|---|---|---|---|---|---|---|
| 7 | 2026-11-21 | feature | chat | metric | 31 | 0.02 |
| 7 | 2026-11-21 | model | gpt-4o | model | 32 | 0.02 |
| 7 | 2026-11-21 | provider | openai | provider | 33 | 0.02 |
| 7 | 2026-11-21 | feature | search | metric | 31 | 0.01 |
| 7 | 2026-11-21 | model | gpt-4o-mini | model | 32 | 0.01 |
| 7 | 2026-11-21 | provider | openai | provider | 33 | 0.01 |
| 7 | 2026-11-21 | feature | chat | metric | 31 | 0.03 |
| 7 | 2026-11-21 | model | gpt-4o | model | 32 | 0.03 |
| 7 | 2026-11-21 | provider | openai | provider | 33 | 0.03 |

**Step D — add to the daily totals (upsert)**

```sql
inserted AS (
    INSERT INTO llm_meter.daily_cost_aggregations
           (customer_id, date, aggregator_name, aggregator_value, aggregator_id, aggregator_type,
            cost, input_tokens, output_tokens, currency, created_at, updated_at)
    SELECT customer_id, date, aggregator_name, aggregator_value, aggregator_id, aggregator_type,
           SUM(cost), SUM(input_tokens), SUM(output_tokens), 'USD', NOW(), NOW()
    FROM expanded
    GROUP BY customer_id, date, aggregator_name, aggregator_value, aggregator_id, aggregator_type
    ON CONFLICT (customer_id, date, aggregator_name, aggregator_value)    -- row for this day+tag exists?
    DO UPDATE SET
        cost          = daily_cost_aggregations.cost + EXCLUDED.cost,     -- then ADD to it
        input_tokens  = daily_cost_aggregations.input_tokens + EXCLUDED.input_tokens,
        output_tokens = daily_cost_aggregations.output_tokens + EXCLUDED.output_tokens,
        updated_at    = NOW()
    RETURNING 1
)
```

- `GROUP BY` + `SUM` first combines new events: 50 new chat events today → one line "feature=chat, today, $X".
- `ON CONFLICT ... DO UPDATE` adds that to what's already stored. `EXCLUDED` = "the values we tried to insert".

**Step D, part 1 — `GROUP BY` + `SUM` on `expanded`.** Rows with the same (date, name, value) are squashed into one:

| date | aggregator_name | aggregator_value | SUM(cost) | came from |
|---|---|---|---|---|
| 2026-11-21 | feature | chat | 0.05 | 0.02 + 0.03 |
| 2026-11-21 | feature | search | 0.01 | 0.01 |
| 2026-11-21 | model | gpt-4o | 0.05 | 0.02 + 0.03 |
| 2026-11-21 | model | gpt-4o-mini | 0.01 | 0.01 |
| 2026-11-21 | provider | openai | 0.06 | 0.02 + 0.01 + 0.03 |

**Step D, part 2 — the upsert.** For each of those 5 rows, Postgres checks: does a row with the same
(customer, date, name, value) already exist in `daily_cost_aggregations`?

| new row | already stored? | what happens | stored cost after |
|---|---|---|---|
| feature / chat, 0.05 | yes, 0.30 | `0.30 + 0.05` | **0.35** |
| feature / search, 0.01 | yes, 0.10 | `0.10 + 0.01` | **0.11** |
| model / gpt-4o, 0.05 | yes, 0.40 | `0.40 + 0.05` | **0.45** |
| model / gpt-4o-mini, 0.01 | no | inserted as a new row | **0.01** |
| provider / openai, 0.06 | yes, 0.40 | `0.40 + 0.06` | **0.46** |

In the SQL, `daily_cost_aggregations.cost` is the "already stored" value and `EXCLUDED.cost` is the "new row" value.

**Output of step D — `daily_cost_aggregations` after the run:**

| date | aggregator_name | aggregator_value | cost |
|---|---|---|---|
| 2026-11-21 | feature | chat | 0.35 |
| 2026-11-21 | feature | search | 0.11 |
| 2026-11-21 | model | gpt-4o | 0.45 |
| 2026-11-21 | model | gpt-4o-mini | 0.01 |
| 2026-11-21 | provider | openai | 0.46 |

Check: every tag name still adds up to the same total — feature 0.35 + 0.11 = 0.46, model 0.45 + 0.01 = 0.46,
provider 0.46. ✔ (And 0.46 = old 0.40 + new events 0.02 + 0.01 + 0.03.)

`RETURNING 1` just gives the next step something to wait on; its output isn't used.

**Final — move the bookmark**

```sql
UPDATE llm_meter.aggregation_watermark
SET last_processed_event_timestamp = COALESCE(
        (SELECT MAX(timestamp) FROM selected_events),   -- newest event just processed
        last_processed_event_timestamp,                 -- nothing new → keep the old bookmark
        TIMESTAMP '1970-01-01')
WHERE customer_id = $1 AND aggregation_name = 'daily_cost_aggregations';
```

**Output — `aggregation_watermark` after the run:**

| customer_id | aggregation_name | last_processed_event_timestamp |
|---|---|---|
| 7 | daily_cost_aggregations | **2026-11-21 10:30** ← MAX of 10:05, 10:20, 10:30 |

Next run, step B will only pick events after 10:30. If no new events arrived, `MAX(...)` is empty, so `COALESCE`
keeps 10:30.

The Go code wraps this in `BEGIN ... COMMIT`, so it all happens or none of it does.

### 6.3 Dashboard: total cost per day (line chart)

File: `service/dashboard.service.go` → `GetTotalCostTimeseries`

```sql
SELECT COALESCE(SUM(ca.cost), 0) AS total_cost,
       d.day_series::date AS date
FROM generate_series($1::date, $2::date, '1 day'::interval) AS d(day_series)  -- every day in the range
LEFT JOIN llm_meter.daily_cost_aggregations ca
       ON ca.date = d.day_series::date AND customer_id = $3
GROUP BY d.day_series::date
ORDER BY d.day_series::date;
```

- `generate_series` makes a list of all days (Nov 1, Nov 2, ...), even days with zero usage.
- `LEFT JOIN` attaches totals to each day; days with no rows get empty → `COALESCE(..., 0)` → `0`.
So the chart never has gaps.

#### Example

**Input:** `$1 = 2026-11-20`, `$2 = 2026-11-22`, `$3 = 7`, and `daily_cost_aggregations` contains:

| date | aggregator_name | aggregator_value | cost |
|---|---|---|---|
| 2026-11-20 | feature | chat | 0.20 |
| 2026-11-20 | model | gpt-4o | 0.20 |
| 2026-11-20 | provider | openai | 0.20 |
| 2026-11-21 | feature | chat | 0.35 |
| 2026-11-21 | feature | search | 0.11 |
| 2026-11-21 | model | gpt-4o | 0.45 |
| 2026-11-21 | model | gpt-4o-mini | 0.01 |
| 2026-11-21 | provider | openai | 0.46 |

*(nothing on 2026-11-22)*

`**generate_series` output** — one row per day, even empty ones:

| day_series |
|---|
| 2026-11-20 |
| 2026-11-21 |
| 2026-11-22 |

**After `LEFT JOIN`** — each day gets all its rows; a day with no rows still appears once, with empty (NULL) cost:

| day_series | ca.aggregator_name | ca.cost |
|---|---|---|
| 2026-11-20 | feature | 0.20 |
| 2026-11-20 | model | 0.20 |
| 2026-11-20 | provider | 0.20 |
| 2026-11-21 | feature | 0.35 |
| 2026-11-21 | feature | 0.11 |
| 2026-11-21 | model | 0.45 |
| 2026-11-21 | model | 0.01 |
| 2026-11-21 | provider | 0.46 |
| 2026-11-22 | *NULL* | *NULL* |

**Final output** (after `GROUP BY` day + `SUM` + `COALESCE`):

| date | total_cost (current code) | total_cost (with the 002 fix) |
|---|---|---|
| 2026-11-20 | 0.60 ❌ | 0.20 ✔ |
| 2026-11-21 | 1.38 ❌ | 0.46 ✔ |
| 2026-11-22 | 0 | 0 |

The current code adds **all** rows for a day, so each event is counted once per tag (3× here).
The fix keeps only `provider` rows, which add up to the real spend.

> **Bug / planned change (002):** this sums rows of **every** tag name, so money is counted once per tag.
> The fix adds `AND ca.aggregator_name = 'provider'` — every event has exactly one provider tag, so that sum is the
> true total.

### 6.4 Dashboard: cost per day split by one tag (stacked chart)

`GetAICostTimeseriesByDimension` — same as 6.3, but:

- adds `AND ca.aggregator_name = $4` (e.g. `'feature'`), and
- groups by day **and** `aggregator_value`, giving rows like (Nov 21, chat, $3), (Nov 21, search, $1).

Go then makes sure every day lists every value (missing → 0) so each line in the chart is complete.

#### Example

**Input:** same data as 6.3, range Nov 20–22, `$4 = 'feature'`.

**SQL output** (only `feature` rows, grouped by day and value):

| date | dimension_value | total_cost |
|---|---|---|
| 2026-11-20 | chat | 0.20 |
| 2026-11-21 | chat | 0.35 |
| 2026-11-21 | search | 0.11 |
| 2026-11-22 | *NULL* | 0 |

Nov 20 has no `search` row and Nov 22 has no rows at all. A chart line with missing points would break, so Go
fills them in.

**What the API returns** (after Go fills missing values with 0):

```json
{
  "cost_timeseries": [
    { "date": "2026-11-20", "dimension_values": [ {"dimension_value": "chat", "cost": 0.20}, {"dimension_value": "search", "cost": 0} ] },
    { "date": "2026-11-21", "dimension_values": [ {"dimension_value": "chat", "cost": 0.35}, {"dimension_value": "search", "cost": 0.11} ] },
    { "date": "2026-11-22", "dimension_values": [ {"dimension_value": "chat", "cost": 0},    {"dimension_value": "search", "cost": 0} ] }
  ]
}
```

The chart draws one line for `chat` (0.20 → 0.35 → 0) and one for `search` (0 → 0.11 → 0).

### 6.5 Dashboard: total per tag value (bar chart)

`GetTotalAICostByDimension`

```sql
SELECT ca.aggregator_value AS dimension_value,
       COALESCE(SUM(ca.cost), 0) AS total_cost
FROM llm_meter.daily_cost_aggregations ca
WHERE ca.customer_id = $1
  AND ca.aggregator_name = $2          -- e.g. 'customer'
  AND ca.date BETWEEN $3 AND $4
GROUP BY ca.aggregator_value;
```

In words: *for tag* `customer`*, add up each value's cost over the date range.*

#### Example

**Input:** same data as 6.3, `$2 = 'feature'`, range Nov 20–22.

The `WHERE` keeps only `feature` rows:

| date | aggregator_value | cost |
|---|---|---|
| 2026-11-20 | chat | 0.20 |
| 2026-11-21 | chat | 0.35 |
| 2026-11-21 | search | 0.11 |

**Output** (`GROUP BY aggregator_value` + `SUM`, the days are added together):

| dimension_value | total_cost |
|---|---|
| chat | 0.55 |
| search | 0.11 |

The bar chart shows two bars: chat $0.55, search $0.11.

### 6.6 Dashboard: summary cards with "vs last period"

Every card compares the chosen period with **the same number of days right before it**.

```mermaid
gantt
    dateFormat YYYY-MM-DD
    axisFormat %b %d
    section Periods
    Previous period (10 days) :p, 2026-11-01, 10d
    Current period (10 days)  :c, 2026-11-11, 10d
```

The SQL for that previous range:
`start_date - (end_date - start_date) - 1 day` **to** `start_date - 1 day`.
For Nov 11–20: `Nov 11 - 9 - 1 = Nov 1` to `Nov 10`. ✔

**Dimension card ("Top features")** — `getCostSummaryDimensionCard`:

```sql
WITH vars AS (                         -- step 1: name the inputs so the rest reads nicely
    SELECT $1::date AS start_date, $2::date AS end_date,
           $3::bigint AS customer_id, $4::text AS dimension_name
),
cost_aggregations_current_period  AS (... rows in the chosen range ...),       -- step 2
cost_aggregations_previous_period AS (... rows in the range just before ...),  -- step 3
dimension_cost_breakdown_current  AS (                                         -- step 4: sum per value, now
    SELECT aggregator_value AS dimension, SUM(cost) AS cost
    FROM cost_aggregations_current_period, vars
    WHERE aggregator_name = vars.dimension_name
    GROUP BY aggregator_value
),
dimension_cost_breakdown_previous AS (... same for the previous period ...),   -- step 5
dimension_cost_breakdown_and_delta AS (                                        -- step 6: % change
    SELECT cur.dimension, cur.cost,
           CASE WHEN prev.cost IS NULL OR prev.cost = 0 THEN NULL              --   no data before → unknown
                ELSE (cur.cost - prev.cost) / prev.cost END                    --   0.25 means +25%
             AS dimension_cost_delta
    FROM dimension_cost_breakdown_current cur
    LEFT JOIN dimension_cost_breakdown_previous prev ON cur.dimension = prev.dimension
)
SELECT dimension, cost, dimension_cost_delta
FROM dimension_cost_breakdown_and_delta
ORDER BY cost DESC
LIMIT 5;                                                                       -- step 7: top 5
```

The `CASE` avoids dividing by zero when there was no spend in the previous period.

#### Example

A separate small example. The user picks **Nov 21–22** (2 days), so the previous period is **Nov 19–20**.
Card = "Top feature" (`$4 = 'feature'`).

**Input — `feature` rows in `daily_cost_aggregations`:**

| date | aggregator_value | cost | which period |
|---|---|---|---|
| 2026-11-19 | chat | 0.10 | previous |
| 2026-11-19 | search | 0.20 | previous |
| 2026-11-20 | chat | 0.20 | previous |
| 2026-11-21 | chat | 0.35 | current |
| 2026-11-21 | search | 0.11 | current |
| 2026-11-22 | agent | 0.04 | current |

**Step 1 — `vars`** (one row holding the inputs):

| start_date | end_date | customer_id | dimension_name |
|---|---|---|---|
| 2026-11-21 | 2026-11-22 | 7 | feature |

**Steps 2–3** split the rows into the two periods (the "which period" column above).

**Step 4 — `dimension_cost_breakdown_current`** (sum per value, current period):

| dimension | cost |
|---|---|
| chat | 0.35 |
| search | 0.11 |
| agent | 0.04 |

**Step 5 — `dimension_cost_breakdown_previous`:**

| dimension | cost |
|---|---|
| chat | 0.30 (0.10 + 0.20) |
| search | 0.20 |

**Step 6 — `dimension_cost_breakdown_and_delta`** (`LEFT JOIN` current with previous by value):

| dimension | cur.cost | prev.cost | dimension_cost_delta | meaning |
|---|---|---|---|---|
| chat | 0.35 | 0.30 | (0.35 − 0.30) ÷ 0.30 = **0.167** | up 16.7% |
| search | 0.11 | 0.20 | (0.11 − 0.20) ÷ 0.20 = **−0.45** | down 45% |
| agent | 0.04 | *NULL* | **NULL** | new — nothing to compare with |

`LEFT JOIN` keeps `agent` even though it has no previous row; its `prev.cost` is empty, so the `CASE` returns NULL
instead of dividing by nothing.

**Step 7 — final output** (sorted by cost, top 5):

| dimension | cost | dimension_cost_delta |
|---|---|---|
| chat | 0.35 | 0.167 |
| search | 0.11 | −0.45 |
| agent | 0.04 | NULL |

The card shows: **Top feature: chat — $0.35, ↑ 17% vs last period**, with search and agent as runners-up.

**Provider card ("OpenAI total spend")** — `getCostSummaryProviderCard`: the same idea done twice in one query:

1. From the `provider` rows where value = `openai`: **total** now, total before, % change.
2. From the `model` rows, keeping only models that belong to OpenAI (by joining `llm_model`):

   **per-model** cost now, before, % change.
3. Combine into one result: the total + a list of models.

> **Bugs / planned changes:** (001) once a model has two price versions in `llm_model`, the join matches twice and
> doubles the model cost. (002) if no model rows match, the query returns nothing and the total shows $0;
> also "no previous data" will be returned as `null` instead of `0`.

The Go service runs **one query per card at the same time** (goroutines), so 5 cards take about as long as 1.

---

## Level 7 — Background housekeeping

### Monthly partitions

`usage_events` and `daily_cost_aggregations` are stored as one hidden table per month.

```mermaid
flowchart LR
    P["usage_events (what you query)"] --> A["usage_events_2026_10"]
    P --> B["usage_events_2026_11"]
    P --> C["usage_events_2026_12"]
    P --> D["usage_events_2027_01"]
    P --> E["usage_events_2027_02"]
```

A month's table must exist **before** data for that month arrives (otherwise the insert fails). So:

- `init_schema.sql` creates last month, this month, and the next 2 months when the DB is first set up.
- The **partition maintenance** job runs once a month (day and hour in UTC, from config) and:
  1. creates tables for the next `MAINTENANCE_PARTITIONS_AHEAD` months (default 3),
  2. drops month tables older than the retention setting

     (`MAINTENANCE_USAGE_EVENTS_RETENTION_MONTHS`, default 6; `MAINTENANCE_DAILY_COST_RETENTION_MONTHS`, default 12).

Raw events are kept for less time than summaries because they're much bigger, and the dashboard only needs summaries.

### Timers at a glance

| What | How often | Config |
|---|---|---|
| Fanout job queues aggregation jobs | every 120 min (1 min in Docker dev), and once at startup | `JOB_CREATOR_INTERVAL_MINUTES` |
| Workers run jobs | as soon as jobs exist, up to 10 at once | `jobs/river.go` (`MaxWorkers: 10`) |
| Maintenance (partitions) | monthly | `MAINTENANCE_SCHEDULE_DAY`, `MAINTENANCE_SCHEDULE_HOUR` |
| Alert evaluation | after each aggregation that found new events (at most once per customer per interval) | `JOB_CREATOR_INTERVAL_MINUTES` |
| Alert period rollover | daily at 00:05 UTC, and once at startup | `jobs/river.go` |

So with default settings the dashboard can be **up to ~2 hours behind**. In dev it's about a minute.

---

## Cost alerts

Customers configure **alert rules** ("critical when monthly spend reaches 80% of $1,000"). When a rule's condition
is true, the system creates an **alert** for the current period. Rules and alerts live in `alert_rules` and
`alerts` (Group 7 above). Notifications (email, Slack) are not part of v1; alerts are shown in the dashboard.

### Rule types

| `type` | Settings | Period | Fires when |
|---|---|---|---|
| `budget_percent` | `budget_amount`, `percent` | day / week / month | spend in the period ≥ `budget_amount × percent / 100` |
| `spend_amount` | `amount` | day / week / month | spend in the period ≥ `amount` |
| `cost_spike` | `percent`, `min_daily_cost` (default 1), `baseline` (default week) | always day | baseline > 0, today ≥ `min_daily_cost` and today ≥ baseline × (1 + percent/100); baseline = yesterday's cost (`day`) or the average daily cost of the previous 7 (`week`) or 30 (`month`) days |

Spend comes from `daily_cost_aggregations`. Each event is counted once per tag there, so unscoped rules sum the
`provider` rows only (every event has exactly one provider); scoped rules sum the rows of their
`dimension = value`. Each type is one `AlertRuleStrategy` (`service/*_alert_strategy.go`) registered in `main.go`.

### When rules are evaluated

```
River periodic fanout (every JOB_CREATOR_INTERVAL_MINUTES, default 120)
  └─ AggregationArgs{customer} ─► AggregationWorker.Work
        repo.AggregateCustomer(ctx, id, onAggregated)       (one REPEATABLE READ transaction)
          1. roll up new events, advance watermark
          2. if ≥1 event was aggregated → onAggregated(tx) → for each AggregationListener:
               AlertEvaluationListener.OnCustomerAggregated(ctx, tx, id)
                 └─ river InsertTx(tx, AlertEvaluationArgs{id})   (same transaction)
          3. COMMIT  (aggregation + queued alert job commit together, or neither)
  └─ AlertEvaluationArgs{customer} ─► AlertEvaluationWorker.Work ─► AlertService.EvaluateCustomer(ctx, id, now)

River periodic, daily 00:05 UTC (and on start)
  └─ AlertPeriodRolloverArgs ─► AlertPeriodRolloverWorker ─► AlertService.ResolveEndedPeriods(ctx, now)
```

- **Why River jobs:** goroutines lose work on a crash and have no retry; Postgres LISTEN/NOTIFY is not durable and
  reaches every server; a message broker is extra infrastructure. River jobs are durable and retried, and
  `InsertTx` makes "aggregation finished" part of the aggregation's own transaction.
- **Decoupled:** aggregation only knows the `AggregationListener` interface, not alerts. A failing evaluation
  retries only the alert job, never the aggregation.
- **Latency:** an alert fires up to one aggregation interval after the spend is ingested (default 120 minutes),
  plus the aggregation's 30-second safety lag. Creating or editing a rule evaluates it immediately.
- **Rollover:** a customer with no new spend after midnight is never evaluated, so the daily rollover job closes
  last period's alerts.

### State machine

```mermaid
stateDiagram-v2
    [*] --> open: condition true, no alert yet for this period
    open --> resolved: manual (user clicked Resolve)
    open --> resolved: period_ended (day/week/month rolled over)
    open --> resolved: condition_cleared (re-check no longer matches, e.g. budget raised)
    open --> resolved: rule_disabled (user disabled the rule)
    resolved --> [*]
```

On every evaluation of a rule, for each of its open alerts: an alert from another period is resolved with
`period_ended`; an alert of the current period whose condition is now false is resolved with `condition_cleared`.
Then, if the condition is true, an alert is inserted for the current period (`ON CONFLICT DO NOTHING`), so a rule
fires at most once per period: a manually resolved November alert stays quiet until December. No locks are
needed: inserts are idempotent and resolves only touch `status = 'open'` rows.

---

## Glossary

| Word | Meaning here |
|---|---|
| **Event / usage event** | One AI call reported by a customer's app |
| **Token** | The unit AI providers bill by (roughly ¾ of a word) |
| **Aggregator / dimension / tag** | A label on an event, like `feature=chat`. "Name" = `feature`, "value" = `chat` |
| **Aggregation** | Adding many events up into totals |
| **Watermark / bookmark** | "We've processed everything up to here" |
| **Partition** | A hidden per-month table behind a normal-looking table |
| **CTE** | A named step inside one SQL query (`WITH x AS (...)`) |
| **Upsert** | Insert, or update if the row already exists |
| **Transaction** | A group of DB changes that all succeed or all fail (`BEGIN ... COMMIT`) |
| **River** | The job-queue library; keeps jobs in Postgres |
| **Delta** | % change versus the previous period |
| **Alert rule / alert** | A condition a customer configured / one firing of it for one period |

---

## Known problems and planned changes

Full details live in `requirements/001-*.md` and `requirements/002-*.md` (local, not committed).

| Problem | Effect | Fixed in |
|---|---|---|
| Cached tokens and batch discounts aren't priced | Costs shown too high for apps using caching | 001 |
| Unknown models are dropped | Data silently lost | 001 |
| Late events are behind the bookmark | Never counted | 001 |
| Model cost doubles after a price change | Wrong provider card breakdown | 001 |
| Total cost chart counts each event once per tag | Total shown several times too high | 002 |
| Provider card shows $0 when no model matches | Wrong card | 002 |
| Frontend sends GET with a body | Dashboard can't load in a browser | 002 |
| API key check runs bcrypt against every customer | Gets slow as customers grow | 002 |
| Seed data never appears on the dashboard | Dev demo is empty | 002 |
