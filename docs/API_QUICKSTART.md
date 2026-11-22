# LLM Meter API Quick Start Guide

This guide shows you how to start using the LLM Meter API to track your LLM usage and costs.

## Prerequisites

- LLM Meter service running at `http://localhost:8080`
- `curl` or any HTTP client

## Two kinds of credentials

| Credential | Get it from | Send it to |
|---|---|---|
| **Session token** (JWT, valid 7 days) | `POST /api/v1/auth/register` or `POST /api/v1/auth/login` | `/api/v1/customers/*` and `/api/v1/dashboard/*` |
| **API key** (`llm_...`) | `POST /api/v1/customers/me/api-key` (needs a session token) | `/api/v1/usage-events*` only |

Both go in the same header: `Authorization: Bearer <credential>`. Using one where the other is
expected returns `401`.

## Demo account (dev only)

A fresh dev database (`docker compose -f docker-compose.dev.yml down -v && make dev-docker`) is seeded by
`scripts/seed.sql` with a customer **Demo Co** and 30 days of usage events (the charts fill in within
~2 minutes of startup, once the aggregation job has run):

- Dashboard login: `demo@llm-meter.dev` / `demo-password`
- API key: `llm_demo_key_0001`

These are for local development only.

## Step 1: Create an account and an API key

### Register — `POST /api/v1/auth/register`

```bash
curl -X POST http://localhost:8080/api/v1/auth/register \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Acme Corporation",
    "email": "api@acme.com",
    "password": "a-long-password"
  }'
```

`password` must be 8–72 characters. Emails are case-insensitive. Optional contact fields (`phone`,
`address`, `city`, `state`, `zip`, `country`) are accepted too. Response `201 Created`:

```json
{
  "success": true,
  "data": {
    "token": "eyJhbGciOiJIUzI1NiIs...",
    "expires_at": "2026-11-29T10:00:00Z",
    "customer": {
      "id": 1,
      "name": "Acme Corporation",
      "email": "api@acme.com",
      "is_active": true,
      "api_key": null,
      "created_at": "2026-11-22T10:00:00Z",
      "updated_at": "2026-11-22T10:00:00Z"
    }
  }
}
```

An email that is already registered returns `409`.

### Log in — `POST /api/v1/auth/login`

```bash
curl -X POST http://localhost:8080/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{ "email": "api@acme.com", "password": "a-long-password" }'
```

Returns `200` with the same body as register. A wrong password or unknown email returns `401`
`Invalid email or password`; a deactivated account returns `403`.

### Create the API key — `POST /api/v1/customers/me/api-key`

New accounts have no API key. Create one with the session token:

```bash
curl -X POST http://localhost:8080/api/v1/customers/me/api-key \
  -H "Authorization: Bearer YOUR_SESSION_TOKEN"
```

Response `201 Created`:

```json
{
  "success": true,
  "data": {
    "api_key": "llm_rOI91MCOVhfvOC5-6eLj7d_ON62Y3TZnWM4Ffo4Jvjo=",
    "prefix": "llm_rOI91MCO",
    "created_at": "2026-11-22T10:01:00Z"
  }
}
```

**⚠️ Important:** the full key is shown only here. The server stores a SHA-256 digest, so it can't be
retrieved later. Calling this again when a key exists returns `409`.

### Rotate the API key — `POST /api/v1/customers/me/api-key/rotate`

Replaces the key and returns the new one in the same shape (`200`). The old key stops working
immediately. Returns `404` if there is no key yet.

`GET /api/v1/customers/me` shows the current key's `prefix`, `created_at` and `last_used_at` under
`api_key` (or `null`), never the key itself.

---

## Step 2: Track LLM Usage Events

Post one event per LLM API call. Send the provider's **raw `usage` object exactly as the provider
returned it**; the backend converts it into billing buckets (uncached input, cache reads, cache writes,
output) and prices it.

### Single event — `POST /api/v1/usage-events`

```bash
curl -X POST http://localhost:8080/api/v1/usage-events \
  -H "Authorization: Bearer YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "event_id": "evt_01JDXYZ",
    "timestamp": "2026-11-21T10:15:00Z",
    "provider": "anthropic",
    "model": "claude-sonnet-4-5-20250929",
    "usage": {
      "input_tokens": 1200,
      "cache_creation_input_tokens": 2000,
      "cache_read_input_tokens": 8000,
      "output_tokens": 450
    },
    "aggregators": {
      "feature":  { "value": "chat" },
      "customer": { "value": "acme", "metric_type": "customer" }
    }
  }'
```

Response `202 Accepted`:

```json
{
  "success": true,
  "data": {
    "event_id": "evt_01JDXYZ",
    "status": "accepted",
    "cost": 0.02025,
    "cost_source": "computed",
    "priced_model": "claude-sonnet-4-5"
  }
}
```

### Request fields

| Field | Required | Notes |
|---|---|---|
| `event_id` | no | 1–128 chars, `^[A-Za-z0-9_\-:.]+$`. Used for idempotency. If absent the server generates a UUID (no dedupe possible). |
| `timestamp` | no | RFC3339. Defaults to server time. Must be within the last 30 days and at most 5 minutes in the future. |
| `provider` | **yes** | `openai`, `anthropic`, `google`, or any other string (unpriced unless it has a price row). `provider_id` is accepted as a deprecated alias. |
| `model` | **yes** | Exactly what the provider returned; dated snapshots such as `gpt-4o-2024-08-06` are priced as `gpt-4o`. |
| `usage_format` | no | `openai_chat`, `openai_responses`, `anthropic`, `gemini`, `normalized`. Auto-detected when absent (see below). |
| `usage` | **yes** | The provider's raw usage object (or the normalized object below). |
| `service_tier` | no | `standard` (default), `batch`, `flex`, `priority`. Unknown values are treated as `standard`. For Anthropic, `usage.service_tier` is used when this is absent. |
| `cost` | no | USD. If sent (not `null`) it is stored as-is (`cost_source = "client"`), rounded to 6 decimals. |
| `aggregators` | no | Up to 20 keys matching `^[a-z0-9_]{1,64}$`; `model` and `provider` are reserved (added by the server). Each needs a `value` (1–256 chars) and optional `metric_type`. |

Response fields:

- `status`: `accepted`, or `duplicate` when an event with the same `event_id` **and** `timestamp`
  was already stored (nothing is written; the stored row's `cost`/`cost_source`/`priced_model` are returned).
  Retries must resend the same `timestamp`; the same `event_id` with a different `timestamp` is stored again.
- `cost_source`: `computed` (priced from the pricing table), `client` (you sent `cost`), or
  `unpriced` (no price for the model; stored with `cost = 0` and never rejected).
- `priced_model`: the pricing-table model used, or `null`.

Errors: `400` with an `errors` array for validation failures, `413` if the body exceeds 64 KB.

### Batch — `POST /api/v1/usage-events/batch`

Send 1 to 500 events (body limit 2 MB). Each event is validated independently; the response is
always `200` when the envelope parses, with one result per input event, in order.

```bash
curl -X POST http://localhost:8080/api/v1/usage-events/batch \
  -H "Authorization: Bearer YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "events": [
      { "event_id": "evt_a", "provider": "openai", "model": "gpt-4o-mini",
        "usage": { "prompt_tokens": 1200, "completion_tokens": 300 } },
      { "event_id": "evt_b", "provider": "openai", "model": "gpt-4o",
        "usage": { "prompt_tokens": 100, "prompt_tokens_details": { "cached_tokens": 200 } } }
    ]
  }'
```

```json
{
  "success": true,
  "data": {
    "accepted": 1, "duplicates": 0, "rejected": 1,
    "results": [
      { "index": 0, "event_id": "evt_a", "status": "accepted", "cost": 0.00036, "cost_source": "computed", "priced_model": "gpt-4o-mini" },
      { "index": 1, "event_id": "evt_b", "status": "rejected", "priced_model": null,
        "errors": [ { "field": "usage", "message": "cached tokens exceed prompt tokens" } ] }
    ]
  }
}
```

`0` or more than `500` events returns `400`. A database failure returns `500` for the whole request;
retrying is safe because of `event_id` idempotency.

### Usage formats

When `usage_format` is absent it is detected in this order (first match wins):

1. `provider = openai` and `usage` has `prompt_tokens` → `openai_chat`
2. `provider = openai` and `usage` has `input_tokens` → `openai_responses`
3. `provider = anthropic` → `anthropic`
4. `provider = google` or `usage` has `promptTokenCount` → `gemini`
5. otherwise → `normalized`

| Format | Send | Mapping |
|---|---|---|
| `openai_chat` | Chat Completions `usage` | input = `prompt_tokens − prompt_tokens_details.cached_tokens`; cached = `cached_tokens`; output = `completion_tokens` (includes reasoning) |
| `openai_responses` | Responses API `usage` | input = `input_tokens − input_tokens_details.cached_tokens`; output = `output_tokens` |
| `anthropic` | Messages `usage` | input = `input_tokens` (already excludes cache); cached = `cache_read_input_tokens`; cache writes from `cache_creation.ephemeral_5m/1h_input_tokens`, else `cache_creation_input_tokens` (5-minute rate) |
| `gemini` | `usageMetadata` | input = `promptTokenCount + toolUsePromptTokenCount − cachedContentTokenCount`; output = `candidatesTokenCount + thoughtsTokenCount` |
| `normalized` | our own object | taken as-is (see below) |

Missing keys count as 0; negative or non-integer counts are rejected; unknown keys are ignored.

### Normalized usage (other providers or pre-computed counts)

```json
{
  "input_tokens": 1000,
  "cached_input_tokens": 0,
  "cache_write_tokens": 0,
  "cache_write_1h_tokens": 0,
  "output_tokens": 200,
  "reasoning_tokens": 0
}
```

**`input_tokens` here means uncached input only** (billed at the full input price). Put cache reads in
`cached_input_tokens` and cache writes in `cache_write_tokens` (5-minute / unknown TTL) or
`cache_write_1h_tokens`. `output_tokens` must already include reasoning tokens; `reasoning_tokens` is
informational and not billed again.

### How cost is computed

```
cost = ( input × input_price + cached × cached_price + cache_write_5m × write_price
       + cache_write_1h × write_1h_price + output × output_price ) / 1,000,000
       × (batch_multiplier if service_tier = "batch" else 1)
```

Missing cache prices fall back to the input price (1-hour writes fall back to the 5-minute write
price first). `flex` and `priority` tiers are billed at standard rates for now. Prices are versioned,
so each event is priced with the version valid at its `timestamp`.

### Models without pricing

Events for models with no price row are stored with `cost = 0` and `cost_source = "unpriced"`.
List them with:

```bash
curl "http://localhost:8080/api/v1/dashboard/unpriced-models?start_date=2026-11-01&end_date=2026-11-21" \
  -H "Authorization: Bearer YOUR_SESSION_TOKEN"
```

---

## Step 3: Query Cost Aggregations

Events are rolled up into daily costs by a background job (every minute in dev, with a 30-second lag),
so new events show up on the dashboard within about 1–2 minutes.

Dates are inclusive **UTC days** in `YYYY-MM-DD` format; `start_date` must be on or before `end_date`
and the range can be at most 366 days. Response shapes are in `api-contracts/`.

### Total cost per day — `GET /api/v1/dashboard/total-cost-timeseries`

```bash
curl "http://localhost:8080/api/v1/dashboard/total-cost-timeseries?start_date=2026-11-01&end_date=2026-11-21" \
  -H "Authorization: Bearer YOUR_SESSION_TOKEN"
```

### Dashboard widgets — `/api/v1/dashboard/widgets`

Every card and chart on the dashboard is a saved widget. `kind` is the section, `type` how its numbers
are built, and `settings` the type's inputs:

| kind | type | settings |
|---|---|---|
| `overview_card` | `provider` | `{"provider": "openai"}` |
| `overview_card` | `dimension` | `{"dimension": "feature"}` |
| `timeseries_graph` | `by_dimension` | `{"dimension": "feature"}` |
| `top_cost_by_dimension_graph` | `top_cost_by_dimension` | `{"dimension": "model"}` |

```bash
# Save a widget (index is optional: defaults to after the last widget of its kind)
curl -X POST http://localhost:8080/api/v1/dashboard/widgets \
  -H "Authorization: Bearer YOUR_SESSION_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"kind": "overview_card", "type": "provider", "name": "OpenAI Total Spend", "settings": {"provider": "openai"}}'

# List saved widgets (ordered by kind, then index)
curl http://localhost:8080/api/v1/dashboard/widgets -H "Authorization: Bearer YOUR_SESSION_TOKEN"

# Numbers for one widget
curl "http://localhost:8080/api/v1/dashboard/widgets/1/data?start_date=2026-11-01&end_date=2026-11-21" \
  -H "Authorization: Bearer YOUR_SESSION_TOKEN"

# Remove a widget
curl -X DELETE http://localhost:8080/api/v1/dashboard/widgets/1 -H "Authorization: Bearer YOUR_SESSION_TOKEN"
```

The data response depends on the type; see `api-contracts/widgets.js`. Timeseries days are ascending and
every day lists the same values in the same order (highest total spend first). On cards,
`delta_from_last_period` compares with the period of the same length immediately before and is `null`
when that period had no spend.

---

## Step 4: Cost Alerts

An **alert rule** is a condition on spend; an **alert** is one firing of a rule. A rule fires at most once
per period (`day`, `week` Monday–Sunday, or `month`, all UTC). Rules are checked after every aggregation
that found new spend (so up to one aggregation interval after ingestion) and immediately when created or
edited. All endpoints need a session token; full request/response examples are in `api-contracts/alerts.js`.

| Method & path | Success | Errors |
|---|---|---|
| `GET /api/v1/alerts/rules` | 200 `{"rules": [...]}` ordered by id | — |
| `POST /api/v1/alerts/rules` | 201 `{"rule": {...}}` | 400 validation; 409 `You can have at most 50 alert rules` |
| `PUT /api/v1/alerts/rules/{id}` (full replace) | 200 `{"rule": {...}}` | 400 validation / `Invalid ID`; 404 `Alert rule not found` |
| `DELETE /api/v1/alerts/rules/{id}` (also deletes its alerts) | 204 | 400 `Invalid ID`; 404 `Alert rule not found` |
| `GET /api/v1/alerts?status=&limit=&before_id=` | 200 `{"alerts": [...], "next_cursor": id \| null}` newest first | 400 on bad query params |
| `GET /api/v1/alerts/summary` | 200 counts | — |
| `POST /api/v1/alerts/{id}/resolve` | 200 `{"alert": {...}}` | 400 `Invalid ID`; 404 `Alert not found`; 409 `Alert is already resolved` |

Rule types and their `settings` (unlisted settings must be empty):

| type | required | optional | period |
|---|---|---|---|
| `budget_percent` | `budget_amount` (0 < x ≤ 1e9), `percent` (0 < x ≤ 1000) | `dimension` + `value` | `day`/`week`/`month` |
| `spend_amount` | `amount` (0 < x ≤ 1e9) | `dimension` + `value` | `day`/`week`/`month` |
| `cost_spike` | `percent` (0 < x ≤ 10000) | `min_daily_cost` (default 1), `baseline` (default `week`), `dimension` + `value` | omit or `day` |

`cost_spike` compares today's cost with its `baseline`: `day` = yesterday's cost, `week` = average daily cost of
the previous 7 days, `month` = of the previous 30 days.

`dimension` must be one of your aggregator names (see `GET /api/v1/dashboard/aggregators`); without it, a rule
watches all spend. `GET /api/v1/dashboard/aggregators/{name}/values` lists a dimension's values seen in the last
90 days (sorted, at most 500; 404 `Dimension not found` for an unknown name):

```bash
curl http://localhost:8080/api/v1/dashboard/aggregators/feature/values -H "Authorization: Bearer YOUR_SESSION_TOKEN"
# {"success": true, "data": {"values": ["chat", "search"]}}
```

```bash
# 80% of a $1,000 monthly budget
curl -X POST http://localhost:8080/api/v1/alerts/rules \
  -H "Authorization: Bearer YOUR_SESSION_TOKEN" -H "Content-Type: application/json" \
  -d '{"name": "80% of monthly budget", "type": "budget_percent", "severity": "critical", "period": "month",
       "settings": {"budget_amount": 1000, "percent": 80}}'

# OpenAI daily spike over 35% (period defaults to day, min_daily_cost to 1, baseline to week,
# provider is lowercased)
curl -X POST http://localhost:8080/api/v1/alerts/rules \
  -H "Authorization: Bearer YOUR_SESSION_TOKEN" -H "Content-Type: application/json" \
  -d '{"name": "OpenAI daily spike over 35%", "type": "cost_spike", "severity": "warning",
       "settings": {"percent": 35, "dimension": "provider", "value": "OpenAI"}}'

# Spike of 50% over yesterday's cost
curl -X POST http://localhost:8080/api/v1/alerts/rules \
  -H "Authorization: Bearer YOUR_SESSION_TOKEN" -H "Content-Type: application/json" \
  -d '{"name": "Daily spike over 50% vs yesterday", "type": "cost_spike", "severity": "warning",
       "settings": {"percent": 50, "baseline": "day"}}'

# Disable a rule (PUT is a full replace; this also resolves its open alerts with reason rule_disabled)
curl -X PUT http://localhost:8080/api/v1/alerts/rules/7 \
  -H "Authorization: Bearer YOUR_SESSION_TOKEN" -H "Content-Type: application/json" \
  -d '{"name": "80% of monthly budget", "type": "budget_percent", "severity": "critical", "period": "month",
       "enabled": false, "settings": {"budget_amount": 1000, "percent": 80}}'

# Open alerts, two per page; pass next_cursor as before_id for the next page
curl "http://localhost:8080/api/v1/alerts?status=open&limit=2" -H "Authorization: Bearer YOUR_SESSION_TOKEN"
curl "http://localhost:8080/api/v1/alerts?status=open&limit=2&before_id=29" -H "Authorization: Bearer YOUR_SESSION_TOKEN"

# Counts for the summary cards
curl http://localhost:8080/api/v1/alerts/summary -H "Authorization: Bearer YOUR_SESSION_TOKEN"

# Resolve an alert (no body). Resolving again is 409; another customer's alert is 404.
curl -X POST http://localhost:8080/api/v1/alerts/31/resolve -H "Authorization: Bearer YOUR_SESSION_TOKEN"
```

An open alert also resolves by itself when its period ends (`period_ended`), when a re-check no longer
matches, e.g. after raising the budget (`condition_cleared`), or when its rule is disabled (`rule_disabled`).

---

## Supported Models

Prices (USD per 1M tokens) are seeded from `migrations/seed_data.sql` and managed through the admin
API (`/api/v1/admin/llm-models`, requires `ADMIN_API_KEY`). `GET /api/v1/dashboard/models` lists the
current prices.

| Provider | Model | Input | Cached input | Cache write 5m / 1h | Output |
|---|---|---|---|---|---|
| openai | `gpt-4o` | 2.50 | 1.25 | – | 10.00 |
| openai | `gpt-4o-mini` | 0.15 | 0.075 | – | 0.60 |
| openai | `gpt-4.1` | 2.00 | 0.50 | – | 8.00 |
| openai | `gpt-4.1-mini` | 0.40 | 0.10 | – | 1.60 |
| openai | `gpt-4.1-nano` | 0.10 | 0.025 | – | 0.40 |
| openai | `o3` | 2.00 | 0.50 | – | 8.00 |
| openai | `o4-mini` | 1.10 | 0.275 | – | 4.40 |
| openai | `text-embedding-3-small` | 0.02 | – | – | 0.00 |
| anthropic | `claude-opus-4-1` | 15.00 | 1.50 | 18.75 / 30.00 | 75.00 |
| anthropic | `claude-sonnet-4-5` | 3.00 | 0.30 | 3.75 / 6.00 | 15.00 |
| anthropic | `claude-sonnet-4` | 3.00 | 0.30 | 3.75 / 6.00 | 15.00 |
| anthropic | `claude-haiku-4-5` | 1.00 | 0.10 | 1.25 / 2.00 | 5.00 |
| anthropic | `claude-3-5-haiku` | 0.80 | 0.08 | 1.00 / 1.60 | 4.00 |
| google | `gemini-2.5-pro` | 1.25 | 0.125 | – | 10.00 |
| google | `gemini-2.5-flash` | 0.30 | 0.03 | – | 2.50 |
| google | `gemini-2.5-flash-lite` | 0.10 | 0.01 | – | 0.40 |

All models use a batch multiplier of 0.5. Dated snapshot names (e.g. `claude-sonnet-4-5-20250929`)
resolve to the longest matching model above.

---

## Aggregators

Aggregators are custom dimensions you can use to slice and analyze your costs. Common examples:

- **team** - Which team is using the LLM (e.g., "engineering", "support", "sales")
- **project** - Which project (e.g., "chatbot", "analytics", "summarizer")
- **environment** - Which environment (e.g., "production", "staging", "development")
- **service** - Which service (e.g., "api", "web", "mobile")
- **user** - Which user or customer
- **feature** - Which feature (e.g., "autocomplete", "translation", "sentiment")

You can use any aggregator names and values that make sense for your use case. The server always adds a `provider` aggregator and a `model` aggregator (the priced model, e.g. `gpt-4o` for `gpt-4o-2024-08-06`, or the lower-cased raw model when unpriced), so those two keys are reserved.

---

## Error Handling

### 401 Unauthorized

```json
{
  "success": false,
  "error": "Invalid API key"
}
```

**Solution:** Check that your API key is correct and included in the Authorization header as `Bearer YOUR_API_KEY`.

### 400 Bad Request

```json
{
  "success": false,
  "errors": [
    { "field": "usage", "message": "usage is required" },
    { "field": "aggregators.model", "message": "aggregator key \"model\" is reserved" }
  ]
}
```

**Solution:** Check the validation errors and fix your request body. Common issues:
- Missing required fields: `provider`, `model`, `usage`
- `timestamp` older than 30 days or more than 5 minutes in the future
- Cached tokens larger than prompt tokens in `usage`

### 413 Request Entity Too Large

The body exceeded 64 KB (single event) or 2 MB (batch). Split the batch.

### Unknown models

Events for models without pricing are **not** rejected; they are stored with `cost_source = "unpriced"`.
Use `GET /api/v1/dashboard/unpriced-models` to find them.

---

## Best Practices

1. **Save your API key securely** - Store it in environment variables or a secrets manager
2. **Use meaningful aggregators** - Choose aggregators that help you understand your costs
3. **Track all LLM calls** - Post an event for every LLM API call in your application
4. **Use accurate timestamps and stable event IDs** - Send the time the LLM call occurred and a unique `event_id`, and resend both unchanged on retries so duplicates are detected
5. **Monitor regularly** - Check the dashboard frequently to identify expensive operations

---

## Next Steps

- View aggregated costs in the dashboard
- Set up cost alerts (Step 4) for budgets, spend limits and spikes
- Analyze usage patterns by team, project, or model
- Optimize your LLM usage based on cost insights
