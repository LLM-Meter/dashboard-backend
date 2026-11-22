# 003 — Cost alerts (alert rules, fired alerts, evaluation after aggregation, Alerts page)

Status: READY TO IMPLEMENT
Repos: `dashboard-backend` (Go 1.23, chi, pgx v5, River v0.14.2, Postgres 15, schema `llm_meter`) and `frontend`
(Vite, React 18, TypeScript, TanStack Query, shadcn, recharts)
Local paths: `/Users/souravdas/Desktop/LLM-Meter/dashboard-backend`, `/Users/souravdas/Desktop/LLM-Meter/frontend`

This file is the single source of truth for the feature. Every decision below was agreed with the product owner;
do not re-ask them. If something is genuinely not covered, pick the simplest option consistent with this file and
write it down in the PR description under "Decisions not in spec".

---

## 0. Preconditions, branching, PRs

- Backend: `origin/main` must contain PR #6 (`dashboard_widgets` table, `WidgetStrategyRegistry`). Branch
  `feat/cost-alerts` from `origin/main`. One PR.
- Frontend: the widget registry code (frontend PR #4: `src/widgets/*`, `src/hooks/useWidgets.ts`) was merged into
  `origin/refactor/query-keys`, not `main`. Branch `feat/cost-alerts` from `origin/refactor/query-keys` (= `main` +
  PR #4) and open the PR against `main`; say in the description that it also carries PR #4's commit. One PR. It
  depends on the backend PR; say so in both descriptions.
- Do not run `go get ...@latest` (it bumps the `go` directive in `go.mod`). No new Go modules are needed.
- No production data exists. Schema changes go into `migrations/init_schema.sql`, which must stay idempotent
  (it is re-run by `make migrate` against existing dev DBs).
- Never print `.env*` files or dump process environments (`ps eww`, `env`).

---

## 1. Concepts and vocabulary (use these exact words in code, API and UI)

| Term | Meaning | Example |
|---|---|---|
| **Alert rule** | A condition the customer configures. Table `alert_rules`. | "Critical when monthly spend reaches 80% of $1,000" |
| **Alert** | One firing of a rule. Table `alerts`. | "80% of monthly budget — Spent $812.40 of $1,000.00 monthly budget (81%)." |
| **Severity** | Picked by the user on the rule: `warning` or `critical`. Copied onto each alert when it fires. | |
| **Status** | Of an alert: `open` → `resolved`. Never goes back to open. | |
| **Resolved reason** | `manual` (user clicked Resolve), `period_ended` (day/week/month rolled over), `condition_cleared` (re-check no longer matches, e.g. budget raised), `rule_disabled` (user disabled the rule). | |
| **Period** | `day`, `week` (Monday–Sunday), `month` (calendar). All UTC. | |
| **Scope** | Optional filter of a rule to one dimension value, e.g. `provider = openai`, `feature = search`. Empty = all spend. | |

Both rules and alerts are stored in Postgres. Rules are rows the user creates/edits/deletes; alerts are rows the
system creates when a rule fires and updates when they resolve.

### 1.1 Rule types (v1)

| `type` | Required settings | Period | Fires when | observed_value | threshold_value |
|---|---|---|---|---|---|
| `budget_percent` | `budget_amount` (USD), `percent` | `day`/`week`/`month` (required) | spend in current period ≥ `budget_amount × percent / 100` | spend in period | `budget_amount × percent / 100` |
| `spend_amount` | `amount` (USD) | `day`/`week`/`month` (required) | spend in current period ≥ `amount` | spend in period | `amount` |
| `cost_spike` | `percent`, `min_daily_cost` (USD, optional, default `1`), `baseline` (`day`/`week`/`month`, optional, default `week`) | always `day` (request may omit it or send `"day"`) | `baseline > 0` AND `today ≥ min_daily_cost` AND `today ≥ baseline × (1 + percent/100)` | today's cost | `baseline × (1 + percent/100)` |

- `baseline` (the value) depends on the `baseline` setting (§8.1): `day` = yesterday's cost; `week` = (sum of cost
  over the 7 UTC days before today) / 7; `month` = (sum over the 30 UTC days before today) / 30. Days without data
  count as 0. Rules stored without the setting behave as `week`.
- "today" is the UTC date at evaluation time; today's cost is partial (only what has been aggregated so far). That is
  intended: the rule fires as soon as the partial day already exceeds the threshold.
- Every type also accepts the optional scope settings `dimension` + `value` (both or neither).

### 1.2 How spend is computed (important — avoids double counting)

`daily_cost_aggregations` has one row per (customer, date, aggregator_name, aggregator_value). Every usage event is
counted once **per tag**, so summing all rows over-counts. Rules:

- Unscoped rule (no `dimension`): sum rows where `aggregator_name = 'provider'` (every event has exactly one
  provider tag; same trick as `totalCostAggregatorName` in `service/total_cost_timeseries_strategy.go`).
- Scoped rule: sum rows where `aggregator_name = <dimension> AND aggregator_value = <value>`.

### 1.3 Period boundaries (UTC), given evaluation time `now`

- `day`: start = `now`'s date.
- `week`: start = Monday of `now`'s ISO week. Go: `d := date(now); start := d.AddDate(0, 0, -((int(d.Weekday())+6)%7))`.
  Postgres equivalent: `date_trunc('week', ts)::date` (Postgres weeks start on Monday).
- `month`: start = first day of `now`'s month.
- The period's spend range is `[start, today]` inclusive (dates as `YYYY-MM-DD`).

Example, `now = 2026-11-22T13:40:00Z` (a Sunday): day start `2026-11-22`, week start `2026-11-16`, month start
`2026-11-01`.

### 1.4 Firing and resolving rules (the state machine)

- A rule fires **at most once per period**: `UNIQUE (rule_id, period_start)` on `alerts`. If the user manually
  resolves the 80% alert in November, that rule stays quiet until December, even if it is still over.
- On every evaluation of a rule, for each of its `open` alerts:
  - `alert.period_start < current period_start` → resolve with `period_ended`.
  - same period and the rule's condition is now false → resolve with `condition_cleared`.
- Then, if the condition is true: insert an alert for the current period (`ON CONFLICT (rule_id, period_start) DO
  NOTHING`).
- Disabling a rule (update with `enabled: false`) resolves its open alerts with `rule_disabled`. Disabled rules are
  not evaluated.
- Deleting a rule deletes its alerts (`ON DELETE CASCADE`). The UI warns about this.
- Editing a rule re-evaluates it immediately (see §4.6). Its `type` cannot change.
- Max 50 rules per customer (bounds evaluation cost).

---

## 2. When rules are evaluated (observer on aggregation + River jobs)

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

Why this design (do not replace it): goroutines lose work on crash and have no retry; Postgres LISTEN/NOTIFY is not
durable and fans out to every instance; a broker is extra infrastructure. River jobs are durable and retried, and
`InsertTx` makes the "aggregation finished" event transactional. Aggregation does not import or know about alerts;
it only knows the `AggregationListener` interface. A failing alert evaluation retries only the alert job.

Latency note for the PR description: alerts fire up to one aggregation interval after the spend is ingested
(default 120 minutes, env `JOB_CREATOR_INTERVAL_MINUTES`), plus the aggregation's 30-second safety lag.

The rollover job exists because a customer with no new spend after midnight never triggers an evaluation, so last
period's alerts would stay open forever.

---

## 3. Database (`migrations/init_schema.sql`)

Insert two new sections **after** section "7. DASHBOARD WIDGETS TABLE" (after its `DO $$ ... END $$;` block) and
renumber the following sections: "8. CREATE INITIAL PARTITIONS" → 10, "9. TRIGGERS" → 11.

```sql
-- ============================================================================
-- 8. ALERT RULES TABLE
-- ============================================================================
-- One row per customer-defined alert rule. type picks the AlertRuleStrategy; settings
-- holds that type's inputs (e.g. {"budget_amount": 1000, "percent": 80}) plus an optional
-- scope {"dimension": "provider", "value": "openai"}. The application validates settings.
CREATE TABLE IF NOT EXISTS llm_meter.alert_rules (
    id BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES llm_meter.customers(id) ON DELETE CASCADE,
    name VARCHAR(255) NOT NULL,
    type VARCHAR(32) NOT NULL CHECK (type IN ('budget_percent', 'spend_amount', 'cost_spike')),
    severity VARCHAR(16) NOT NULL CHECK (severity IN ('warning', 'critical')),
    period VARCHAR(16) NOT NULL CHECK (period IN ('day', 'week', 'month')),
    settings JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(settings) = 'object'),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_alert_rules_customer_id ON llm_meter.alert_rules(customer_id);

-- ============================================================================
-- 9. ALERTS TABLE
-- ============================================================================
-- One row per firing of a rule. A rule fires at most once per period (UNIQUE below).
-- title, message and severity are copied from the rule when it fires.
CREATE TABLE IF NOT EXISTS llm_meter.alerts (
    id BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES llm_meter.customers(id) ON DELETE CASCADE,
    rule_id BIGINT NOT NULL REFERENCES llm_meter.alert_rules(id) ON DELETE CASCADE,
    title VARCHAR(255) NOT NULL,
    message TEXT NOT NULL,
    severity VARCHAR(16) NOT NULL CHECK (severity IN ('warning', 'critical')),
    status VARCHAR(16) NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved')),
    period_start DATE NOT NULL,
    observed_value DOUBLE PRECISION NOT NULL,
    threshold_value DOUBLE PRECISION NOT NULL,
    triggered_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    resolved_at TIMESTAMP WITH TIME ZONE,
    resolved_reason VARCHAR(32) CHECK (resolved_reason IN ('manual', 'period_ended', 'condition_cleared', 'rule_disabled')),
    UNIQUE (rule_id, period_start),
    CHECK ((status = 'open') = (resolved_at IS NULL)),
    CHECK ((status = 'open') = (resolved_reason IS NULL))
);

CREATE INDEX IF NOT EXISTS idx_alerts_customer_status ON llm_meter.alerts(customer_id, status, id DESC);
CREATE INDEX IF NOT EXISTS idx_alerts_rule_status ON llm_meter.alerts(rule_id, status);
```

In section 11 (triggers) add, in the same style as the others:

```sql
DROP TRIGGER IF EXISTS update_alert_rules_updated_at ON llm_meter.alert_rules;
CREATE TRIGGER update_alert_rules_updated_at
BEFORE UPDATE ON llm_meter.alert_rules
FOR EACH ROW
EXECUTE FUNCTION llm_meter.update_updated_at_column();
```

Also add both tables to the schema/ER description in `docs/ARCHITECTURE.md` (§9).

---

## 4. Backend

Follow existing patterns exactly: `apperr` errors from services, `response.OK/Created/NoContent/Error` in handlers,
`decodeJSON` + `validateStruct` + `pathID` from `handler/request.go`, `middleware.CustomerID(ctx)`,
repository sentinel errors `repository.ErrNotFound` / `repository.ErrConflict`, comments only for constraints the code
cannot show.

### 4.1 Models — `models/alert.model.go` (new)

```go
package models

import "time"

type (
	AlertRuleType       string
	AlertSeverity       string
	AlertPeriod         string
	AlertStatus         string
	AlertResolvedReason string
	AlertBaseline       string
)

const (
	AlertRuleTypeBudgetPercent AlertRuleType = "budget_percent"
	AlertRuleTypeSpendAmount   AlertRuleType = "spend_amount"
	AlertRuleTypeCostSpike     AlertRuleType = "cost_spike"

	AlertSeverityWarning  AlertSeverity = "warning"
	AlertSeverityCritical AlertSeverity = "critical"

	AlertPeriodDay   AlertPeriod = "day"
	AlertPeriodWeek  AlertPeriod = "week"
	AlertPeriodMonth AlertPeriod = "month"

	AlertStatusOpen     AlertStatus = "open"
	AlertStatusResolved AlertStatus = "resolved"

	AlertResolvedManual           AlertResolvedReason = "manual"
	AlertResolvedPeriodEnded      AlertResolvedReason = "period_ended"
	AlertResolvedConditionCleared AlertResolvedReason = "condition_cleared"
	AlertResolvedRuleDisabled     AlertResolvedReason = "rule_disabled"

	AlertBaselineDay   AlertBaseline = "day"
	AlertBaselineWeek  AlertBaseline = "week"
	AlertBaselineMonth AlertBaseline = "month"
)

// AlertRuleSettings are a rule's inputs. Which fields apply depends on the rule type.
type AlertRuleSettings struct {
	BudgetAmount *float64      `json:"budget_amount,omitempty"`
	Percent      *float64      `json:"percent,omitempty"`
	Amount       *float64      `json:"amount,omitempty"`
	MinDailyCost *float64      `json:"min_daily_cost,omitempty"`
	Baseline     AlertBaseline `json:"baseline,omitempty"`
	Dimension    string        `json:"dimension,omitempty"`
	Value        string        `json:"value,omitempty"`
}

type AlertRule struct {
	ID         int64             `json:"id"`
	CustomerID int64             `json:"-"`
	Name       string            `json:"name"`
	Type       AlertRuleType     `json:"type"`
	Severity   AlertSeverity     `json:"severity"`
	Period     AlertPeriod       `json:"period"`
	Settings   AlertRuleSettings `json:"settings"`
	Enabled    bool              `json:"enabled"`
	CreatedAt  time.Time         `json:"created_at"`
	UpdatedAt  time.Time         `json:"updated_at"`
	// Read-only, computed by the repository from alerts.
	HasOpenAlert    bool       `json:"has_open_alert"`
	LastTriggeredAt *time.Time `json:"last_triggered_at"`
}

type Alert struct {
	ID             int64                `json:"id"`
	CustomerID     int64                `json:"-"`
	RuleID         int64                `json:"rule_id"`
	Title          string               `json:"title"`
	Message        string               `json:"message"`
	Severity       AlertSeverity        `json:"severity"`
	Status         AlertStatus          `json:"status"`
	PeriodStart    string               `json:"period_start"` // YYYY-MM-DD
	ObservedValue  float64              `json:"observed_value"`
	ThresholdValue float64              `json:"threshold_value"`
	TriggeredAt    time.Time            `json:"triggered_at"`
	ResolvedAt     *time.Time           `json:"resolved_at"`
	ResolvedReason *AlertResolvedReason `json:"resolved_reason"`
}
```

`period_start` is selected as `period_start::text` and inserted as `$n::date` so it stays a `YYYY-MM-DD` string.
`settings` JSONB scans straight into `AlertRuleSettings` (pgx v5 JSON-decodes, as `WidgetSettings` already does).

### 4.2 Cost query — add to `repository/cost_query.repository.go`

Add to the `CostQueryRepository` interface and implement:

```go
// SumCost returns the cost summed over aggregatorName's rows in [startDate, endDate],
// restricted to aggregatorValue when it is non-nil.
SumCost(ctx context.Context, customerID int64, startDate, endDate, aggregatorName string, aggregatorValue *string) (float64, error)
```

```sql
SELECT COALESCE(SUM(ca.cost), 0)::float8
FROM llm_meter.daily_cost_aggregations ca
WHERE ca.customer_id = $1::bigint
  AND ca.aggregator_name = $2::text
  AND ($3::text IS NULL OR ca.aggregator_value = $3::text)
  AND ca.date BETWEEN $4::date AND $5::date
```

Error wrap: `fmt.Errorf("failed to sum cost: %w", err)`. Update every fake `CostQueryRepository` in tests so they
still compile.

### 4.3 Repositories

#### `repository/alert_rule.repository.go` (new)

```go
type AlertRuleRepository interface {
	Create(ctx context.Context, r *models.AlertRule) error             // fills ID, CreatedAt, UpdatedAt
	List(ctx context.Context, customerID int64) ([]*models.AlertRule, error)        // ORDER BY id
	ListEnabled(ctx context.Context, customerID int64) ([]*models.AlertRule, error) // enabled only, ORDER BY id
	Get(ctx context.Context, id, customerID int64) (*models.AlertRule, error)       // ErrNotFound
	Update(ctx context.Context, r *models.AlertRule) error             // name, severity, period, settings, enabled; ErrNotFound; fills UpdatedAt
	Delete(ctx context.Context, id, customerID int64) error            // ErrNotFound
	Count(ctx context.Context, customerID int64) (int, error)
}
```

- Every SELECT returns the computed columns:
  ```sql
  EXISTS (SELECT 1 FROM llm_meter.alerts a WHERE a.rule_id = r.id AND a.status = 'open') AS has_open_alert,
  (SELECT MAX(a.triggered_at) FROM llm_meter.alerts a WHERE a.rule_id = r.id) AS last_triggered_at
  ```
- All queries filter `customer_id = $n` (tenant isolation). `Update` never changes `type` or `customer_id`.
- Use a `scanAlertRule(row pgx.Row)` helper and a column-list constant like `dashboard_widget.repository.go`.

#### `repository/alert.repository.go` (new)

```go
type AlertListFilter struct {
	Status   *models.AlertStatus // nil = all
	Limit    int
	BeforeID *int64              // keyset cursor: only ids < BeforeID
}

type AlertSummary struct {
	OpenCount          int
	OpenCriticalCount  int
	TriggeredThisMonth int
}

type AlertRepository interface {
	// CreateIfAbsent inserts a, unless the rule already has an alert for a.PeriodStart.
	CreateIfAbsent(ctx context.Context, a *models.Alert) (bool, error)
	ListOpenForRule(ctx context.Context, ruleID int64) ([]*models.Alert, error)
	List(ctx context.Context, customerID int64, f AlertListFilter) ([]*models.Alert, error) // ORDER BY id DESC LIMIT f.Limit
	// Resolve resolves the customer's open alert. ErrNotFound if absent, ErrConflict if already resolved.
	Resolve(ctx context.Context, id, customerID int64, reason models.AlertResolvedReason) (*models.Alert, error)
	// ResolveOpenForRule resolves every open alert of the rule; returns how many.
	ResolveOpenForRule(ctx context.Context, ruleID int64, reason models.AlertResolvedReason) (int64, error)
	// ResolveEndedPeriods resolves open alerts whose period_start is before their rule's current period at now.
	ResolveEndedPeriods(ctx context.Context, now time.Time) (int64, error)
	Summary(ctx context.Context, customerID int64, now time.Time) (AlertSummary, error)
}
```

SQL details:

- `CreateIfAbsent`:
  ```sql
  INSERT INTO llm_meter.alerts (customer_id, rule_id, title, message, severity, period_start, observed_value, threshold_value)
  VALUES ($1, $2, $3, $4, $5, $6::date, $7, $8)
  ON CONFLICT (rule_id, period_start) DO NOTHING
  RETURNING id, status, triggered_at
  ```
  `pgx.ErrNoRows` → `(false, nil)`. Otherwise fill the fields and return `true`.
- `Resolve`: `UPDATE ... SET status='resolved', resolved_at=NOW(), resolved_reason=$3 WHERE id=$1 AND customer_id=$2
  AND status='open' RETURNING <cols>`. On `pgx.ErrNoRows`, run `SELECT 1 FROM llm_meter.alerts WHERE id=$1 AND
  customer_id=$2`: no row → `ErrNotFound`, row → `ErrConflict`.
- `ResolveEndedPeriods` (single statement, `$1 = now` as timestamptz):
  ```sql
  UPDATE llm_meter.alerts a
  SET status = 'resolved', resolved_at = NOW(), resolved_reason = 'period_ended'
  FROM llm_meter.alert_rules r
  WHERE a.rule_id = r.id AND a.status = 'open'
    AND a.period_start < CASE r.period
          WHEN 'day'   THEN ($1::timestamptz AT TIME ZONE 'UTC')::date
          WHEN 'week'  THEN date_trunc('week',  $1::timestamptz AT TIME ZONE 'UTC')::date
          WHEN 'month' THEN date_trunc('month', $1::timestamptz AT TIME ZONE 'UTC')::date
        END
  ```
- `Summary`:
  ```sql
  SELECT COUNT(*) FILTER (WHERE status = 'open'),
         COUNT(*) FILTER (WHERE status = 'open' AND severity = 'critical'),
         COUNT(*) FILTER (WHERE triggered_at >= date_trunc('month', $2::timestamptz AT TIME ZONE 'UTC') AT TIME ZONE 'UTC')
  FROM llm_meter.alerts WHERE customer_id = $1
  ```

#### `repository/aggregation.repository.go` (change)

- Signature becomes:
  ```go
  // AggregateCustomer folds the customer's events ingested since its watermark into the
  // daily totals and advances the watermark, atomically. When at least one event was
  // aggregated, onAggregated runs inside the same transaction before commit; its error
  // rolls everything back.
  AggregateCustomer(ctx context.Context, customerID int64, onAggregated func(tx pgx.Tx) error) error
  ```
- Make the final `UPDATE llm_meter.aggregation_watermark ...` statement end with
  `RETURNING (SELECT COUNT(*) FROM selected_events)`. Scan into `var aggregated int64` with `tx.QueryRow(...)`.
  `pgx.ErrNoRows` (no watermark row) → `aggregated = 0`.
- If `aggregated > 0 && onAggregated != nil`, call `onAggregated(tx)`; return its error unwrapped (`fmt.Errorf("after
  aggregating customer %d: %w", id, err)`).
- Update callers: integration tests pass `nil`.

### 4.4 Rule strategies — Strategy + Registry, mirrors `service/widget_strategy.go`

#### `service/alert_rule_strategy.go` (new)

```go
// alertCostReader is the part of repository.CostQueryRepository alert rules need.
type alertCostReader interface {
	SumCost(ctx context.Context, customerID int64, startDate, endDate, aggregatorName string, aggregatorValue *string) (float64, error)
}

// AlertEvaluation is the result of checking one rule at one moment.
type AlertEvaluation struct {
	PeriodStart string // YYYY-MM-DD
	Triggered   bool
	Observed    float64
	Threshold   float64
	Message     string // set when Triggered
}

// AlertRuleStrategy implements one rule type. Adding a rule type means writing one
// AlertRuleStrategy, registering it in main.go and adding it to the alert_rules type CHECK.
type AlertRuleStrategy interface {
	Type() models.AlertRuleType
	// Validate checks the type-specific period and settings and returns them normalized
	// (defaults filled). Scope (dimension/value) is validated by the service, not here.
	Validate(period models.AlertPeriod, s models.AlertRuleSettings) (models.AlertPeriod, models.AlertRuleSettings, []apperr.FieldError)
	Evaluate(ctx context.Context, rule *models.AlertRule, now time.Time) (AlertEvaluation, error)
}

type AlertRuleStrategyRegistry struct { /* map[models.AlertRuleType]AlertRuleStrategy + ordered type names */ }

func NewAlertRuleStrategyRegistry(strategies ...AlertRuleStrategy) *AlertRuleStrategyRegistry // panics on duplicate type
func (r *AlertRuleStrategyRegistry) Get(t models.AlertRuleType) (AlertRuleStrategy, bool)
func (r *AlertRuleStrategyRegistry) TypeNames() []string // registration order
```

Shared helpers in the same file:

```go
const (
	maxAlertAmount       = 1_000_000_000.0
	defaultMinDailyCost  = 1.0
	maxAlertRules        = 50
	maxScopeDimensionLen = 64
	maxScopeValueLen     = 256
)

func periodStart(p models.AlertPeriod, now time.Time) time.Time // §1.3, returns UTC midnight
func dateString(t time.Time) string                               // t.Format(time.DateOnly)
func spendScope(s models.AlertRuleSettings) (aggregatorName string, value *string) // §1.2: ("provider", nil) or (dimension, &value)
func formatUSD(v float64) string                                  // fmt.Sprintf("$%.2f", v)
func scopeSuffix(s models.AlertRuleSettings) string               // "" or " Scope: provider = openai."
func periodAdjective(p models.AlertPeriod) string                 // day→"daily", week→"weekly", month→"monthly"
func periodPhrase(p models.AlertPeriod) string                    // day→"today", week→"this week", month→"this month"
```

Validation helpers (messages are part of the API contract, use them verbatim; `<type>` is the rule type string):

- required pointer missing: `settings.<field> is required for <type> rules`
- `<= 0` for amounts/percent: `settings.<field> must be greater than 0`
- `min_daily_cost < 0`: `settings.min_daily_cost must be at least 0`
- amount above `maxAlertAmount` (applies to `budget_amount`, `amount`, `min_daily_cost`):
  `settings.<field> must be at most 1000000000`
- unused setting set (strict, like widgets; includes a non-empty `baseline` on budget_percent/spend_amount):
  `settings.<field> must be empty for <type> rules`
- All errors for one request are collected and returned together; field names are `settings.budget_amount`,
  `settings.percent`, `settings.amount`, `settings.min_daily_cost`, `settings.baseline`, `Period`.

#### `service/budget_percent_alert_strategy.go`

- `NewBudgetPercentAlertStrategy(costs alertCostReader)`
- Validate: period required, one of day/week/month → errors `Period is required for budget_percent rules`,
  `Period must be one of: day week month`. `budget_amount` required, > 0, ≤ 1e9. `percent` required, > 0, ≤ 1000
  (`settings.percent must be at most 1000`). `amount`, `min_daily_cost` must be empty.
- Evaluate: `start := periodStart(rule.Period, now)`, `today := date(now)`, `name, val := spendScope(rule.Settings)`,
  `spent := SumCost(customer, start, today, name, val)`, `threshold := budget * percent / 100`,
  `Triggered = spent >= threshold`, `Observed = spent`, `Threshold = threshold`, `PeriodStart = dateString(start)`.
- Message: `fmt.Sprintf("Spent %s of %s %s budget (%.0f%%).", formatUSD(spent), formatUSD(budget), periodAdjective(period), spent/budget*100) + scopeSuffix(settings)`
  → `Spent $812.40 of $1000.00 monthly budget (81%).`

#### `service/spend_amount_alert_strategy.go`

- Validate: period as above (`... for spend_amount rules`). `amount` required, > 0, ≤ 1e9. `budget_amount`,
  `percent`, `min_daily_cost` must be empty.
- Evaluate: same spend as above; `threshold = amount`.
- Message: `fmt.Sprintf("Spent %s %s, over the %s limit.", formatUSD(spent), periodPhrase(period), formatUSD(amount)) + scopeSuffix(settings)`
  → `Spent $512.10 this week, over the $500.00 limit.`

#### `service/cost_spike_alert_strategy.go`

- Validate: period `""` or `"day"` → normalized to `day`; anything else → `Period must be empty or day for cost_spike
  rules`. `percent` required, > 0, ≤ 10000 (`settings.percent must be at most 10000`). `min_daily_cost` optional,
  ≥ 0, ≤ 1e9, default `1` when nil (store the default in settings). `baseline` trimmed; empty → `week` (stored, so
  responses always include it); else one of day/week/month → `settings.baseline must be one of: day week month`.
  `budget_amount`, `amount` must be empty.
- Evaluate: `days` = 1 / 7 / 30 for baseline day / week / month (empty, from rules stored before §8.1, = week);
  `today := date(now)`; `todayCost := SumCost(today, today)`;
  `baseline := SumCost(today-days, today-1) / days`; `threshold := baseline * (1 + percent/100)`;
  `Triggered = baseline > 0 && todayCost >= minDailyCost && todayCost >= threshold`;
  `Observed = todayCost`, `Threshold = threshold`, `PeriodStart = dateString(today)`.
- Message (when baseline > 0): `fmt.Sprintf("Today's cost %s is %.0f%% %s.", formatUSD(todayCost), (todayCost/baseline-1)*100, phrase) + scopeSuffix(settings)`
  with `phrase` = `above yesterday's cost of $X` (day), `above the 7-day daily average of $X` (week),
  `above the 30-day daily average of $X` (month), `$X = formatUSD(baseline)`
  → `Today's cost $85.20 is 42% above the 7-day daily average of $60.00.`

### 4.5 DTOs — `dtos/alert.dto.go` (new)

```go
type AlertRuleRequest struct {
	Name     string                   `json:"name" validate:"required,max=255"`
	Type     string                   `json:"type" validate:"required"`
	Severity string                   `json:"severity" validate:"required,oneof=warning critical"`
	Period   string                   `json:"period"`
	Enabled  *bool                    `json:"enabled"` // nil = true
	Settings models.AlertRuleSettings `json:"settings"`
}

type GetAlertRulesResponse struct {
	Rules []*models.AlertRule `json:"rules"` // never null: use make(..., 0)
}

type AlertRuleResponse struct {
	Rule *models.AlertRule `json:"rule"`
}

type GetAlertsResponse struct {
	Alerts     []*models.Alert `json:"alerts"` // never null
	NextCursor *int64          `json:"next_cursor"` // id of the last alert when len == limit, else null
}

type AlertResponse struct {
	Alert *models.Alert `json:"alert"`
}

type AlertSummaryResponse struct {
	OpenCount          int `json:"open_count"`
	OpenCriticalCount  int `json:"open_critical_count"`
	EnabledRuleCount   int `json:"enabled_rule_count"`
	RuleCount          int `json:"rule_count"`
	TriggeredThisMonth int `json:"triggered_this_month"`
}
```

### 4.6 Service — `service/alert.service.go` (new)

```go
type AlertService interface {
	ListRules(ctx context.Context, customerID int64) (*dtos.GetAlertRulesResponse, error)
	CreateRule(ctx context.Context, customerID int64, req *dtos.AlertRuleRequest) (*dtos.AlertRuleResponse, error)
	UpdateRule(ctx context.Context, customerID, id int64, req *dtos.AlertRuleRequest) (*dtos.AlertRuleResponse, error)
	DeleteRule(ctx context.Context, customerID, id int64) error
	ListAlerts(ctx context.Context, customerID int64, f repository.AlertListFilter) (*dtos.GetAlertsResponse, error)
	ResolveAlert(ctx context.Context, customerID, id int64) (*dtos.AlertResponse, error)
	Summary(ctx context.Context, customerID int64) (*dtos.AlertSummaryResponse, error)
	EvaluateCustomer(ctx context.Context, customerID int64, now time.Time) error
	ResolveEndedPeriods(ctx context.Context, now time.Time) error
}

func NewAlertService(rules *AlertRuleStrategyRegistry, ruleRepo repository.AlertRuleRepository,
	alertRepo repository.AlertRepository, aggregatorRepo repository.AggregatorRepository) AlertService
```

Sentinel errors (package level):

```go
var (
	errAlertRuleNotFound   = apperr.NotFound("Alert rule not found")
	errAlertNotFound       = apperr.NotFound("Alert not found")
	errAlertResolved       = apperr.Conflict("Alert is already resolved")
	errTooManyAlertRules   = apperr.Conflict("You can have at most 50 alert rules")
)
```

`validateRule(ctx, customerID, req, existing *models.AlertRule) (*models.AlertRule, error)` — shared by create/update:

1. `name := strings.TrimSpace(req.Name)`; empty → field `Name`, `Name is required`.
2. Strategy lookup by `req.Type`; unknown → field `Type`, `Type must be one of: budget_percent spend_amount cost_spike`
   (from `TypeNames()`). On update, `req.Type != existing.Type` → field `Type`,
   `Type cannot be changed; create a new rule instead`.
3. `strategy.Validate(models.AlertPeriod(strings.TrimSpace(req.Period)), req.Settings)`.
4. Scope: trim `dimension` and `value`. Only one set → `settings.value is required when settings.dimension is set` /
   `settings.dimension is required when settings.value is set`. Length checks →
   `settings.dimension must be at most 64 characters`, `settings.value must be at most 256 characters`.
   If set, `dimension` must be the `Name` of one of `aggregatorRepo.GetAll(ctx, customerID)` (this includes `provider`
   and `model`) → else `settings.dimension must be one of: <names sorted, space separated>`. If
   `dimension == "provider"`, lowercase `value`. The value itself is not checked against existing data.
5. Any field errors → `apperr.Validation(errs)` (all at once, in the order: Name, Type, Period, settings.*).
6. Return a `*models.AlertRule` with normalized fields, `Enabled = req.Enabled == nil || *req.Enabled`.

Behavior:

- `CreateRule`: `Count` ≥ 50 → `errTooManyAlertRules`. Validate, `ruleRepo.Create`, then `s.evaluateRule(ctx, rule,
  time.Now().UTC())`. Evaluation errors are logged with `slog.WarnContext(ctx, "alert rule evaluation failed",
  "rule_id", id, "error", err)` and **not** returned. Re-read with `ruleRepo.Get` (so `has_open_alert` is fresh) and
  return it. Handler answers 201.
- `UpdateRule`: `ruleRepo.Get` (`ErrNotFound` → `errAlertRuleNotFound`), validate against it, `ruleRepo.Update`.
  If the rule is now disabled → `alertRepo.ResolveOpenForRule(id, rule_disabled)`; else `evaluateRule` (log, don't
  fail). Re-read and return. Handler answers 200.
- `DeleteRule`: `ErrNotFound` → `errAlertRuleNotFound`. 204.
- `ListAlerts`: pass filter through; `NextCursor = &alerts[len-1].ID` when `len(alerts) == f.Limit`.
- `ResolveAlert`: `ErrNotFound` → `errAlertNotFound`, `ErrConflict` → `errAlertResolved`.
- `Summary`: `alertRepo.Summary(now)` + rule counts from `ruleRepo.List` (count all, count enabled).
- `evaluateRule(ctx, rule, now)` (unexported, the core):
  1. `ev, err := strategy.Evaluate(ctx, rule, now)`.
  2. For each `alertRepo.ListOpenForRule(rule.ID)`: `a.PeriodStart < ev.PeriodStart` (string compare works for
     `YYYY-MM-DD`) → `Resolve(a.ID, customerID, period_ended)`; same period and `!ev.Triggered` →
     `Resolve(..., condition_cleared)`. Ignore `ErrConflict` from these (a concurrent run resolved it first).
  3. If `ev.Triggered` → `CreateIfAbsent(&models.Alert{CustomerID, RuleID, Title: rule.Name, Message: ev.Message,
     Severity: rule.Severity, PeriodStart: ev.PeriodStart, ObservedValue: ev.Observed, ThresholdValue: ev.Threshold})`.
  4. Returns `(fired bool, resolved int, err error)` for logging.
- `EvaluateCustomer`: `ListEnabled`, run `evaluateRule` for each, keep going on errors, `errors.Join` them. Log once:
  `slog.InfoContext(ctx, "alert evaluation", "customer_id", id, "rules", n, "fired", f, "resolved", r, "failed", len(errs))`.
- `ResolveEndedPeriods`: call repo, log `"alert period rollover", "resolved", n`.

Concurrency is safe without locks: inserts are `ON CONFLICT DO NOTHING`, resolves are `WHERE status = 'open'`.

### 4.7 Jobs

#### `jobs/aggregation.go` (change)

```go
// AggregationListener is notified, inside the aggregation transaction, after a customer's
// new events were aggregated. Returning an error rolls the aggregation back.
type AggregationListener interface {
	OnCustomerAggregated(ctx context.Context, tx pgx.Tx, customerID int64) error
}

type AggregationWorker struct {
	river.WorkerDefaults[AggregationArgs]
	repo      repository.AggregationRepository
	listeners []AggregationListener
}

func NewAggregationWorker(repo repository.AggregationRepository, listeners ...AggregationListener) *AggregationWorker

func (w *AggregationWorker) Work(ctx context.Context, job *river.Job[AggregationArgs]) error {
	id := job.Args.CustomerID
	return w.repo.AggregateCustomer(ctx, id, func(tx pgx.Tx) error {
		for _, l := range w.listeners {
			if err := l.OnCustomerAggregated(ctx, tx, id); err != nil {
				return err
			}
		}
		return nil
	})
}
```

#### `jobs/alerts.go` (new)

```go
type AlertEvaluationArgs struct {
	CustomerID int64 `json:"customer_id"`
}

func (AlertEvaluationArgs) Kind() string { return "alert_evaluation" }

// AlertEvaluationListener queues an alert evaluation for every aggregated customer.
type AlertEvaluationListener struct{ interval time.Duration }

func NewAlertEvaluationListener(interval time.Duration) *AlertEvaluationListener

func (l *AlertEvaluationListener) OnCustomerAggregated(ctx context.Context, tx pgx.Tx, customerID int64) error {
	// River's default ByState is kept: customizing it falls back to a slow deprecated unique path in v0.14.
	_, err := river.ClientFromContext[pgx.Tx](ctx).InsertTx(ctx, tx, AlertEvaluationArgs{CustomerID: customerID},
		&river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: l.interval}})
	return err
}

type AlertEvaluationWorker struct {
	river.WorkerDefaults[AlertEvaluationArgs]
	service service.AlertService
}
func NewAlertEvaluationWorker(s service.AlertService) *AlertEvaluationWorker
func (w *AlertEvaluationWorker) Work(ctx context.Context, job *river.Job[AlertEvaluationArgs]) error {
	return w.service.EvaluateCustomer(ctx, job.Args.CustomerID, time.Now().UTC())
}

type AlertPeriodRolloverArgs struct{}
func (AlertPeriodRolloverArgs) Kind() string { return "alert_period_rollover" }

type AlertPeriodRolloverWorker struct {
	river.WorkerDefaults[AlertPeriodRolloverArgs]
	service service.AlertService
}
func NewAlertPeriodRolloverWorker(s service.AlertService) *AlertPeriodRolloverWorker
func (w *AlertPeriodRolloverWorker) Work(ctx context.Context, _ *river.Job[AlertPeriodRolloverArgs]) error {
	return w.service.ResolveEndedPeriods(ctx, time.Now().UTC())
}

// DailySchedule fires every day at Hour:Minute UTC.
type DailySchedule struct{ Hour, Minute int }
func (s DailySchedule) Next(current time.Time) time.Time // next Hour:Minute UTC strictly after current
```

`ByArgs` without `ByPeriod` is wrong here: River's default unique states include `completed`, so a finished job would
block every later one. `ByPeriod = aggregation interval` matches how the fanout de-duplicates.

#### `jobs/river.go` (change)

- `Workers` gets `AlertEvaluation *AlertEvaluationWorker` and `AlertPeriodRollover *AlertPeriodRolloverWorker`;
  register both with `river.AddWorker`.
- Add periodic job: `river.NewPeriodicJob(DailySchedule{Hour: 0, Minute: 5}, func() (river.JobArgs, *river.InsertOpts)
  { return AlertPeriodRolloverArgs{}, nil }, &river.PeriodicJobOpts{RunOnStart: true})` (idempotent, safe on start).

### 4.8 HTTP — handler, router, wiring

#### `handler/alert.handler.go` (new) — `NewAlertHandler(service service.AlertService)`

| Method | Handler | Notes |
|---|---|---|
| `ListRules` | `GET /alerts/rules` | 200 `GetAlertRulesResponse` |
| `CreateRule` | `POST /alerts/rules` | `decodeJSON`, `validateStruct`, 201 `AlertRuleResponse` |
| `UpdateRule` | `PUT /alerts/rules/{id}` | `pathID`, `decodeJSON`, `validateStruct`, 200 `AlertRuleResponse` |
| `DeleteRule` | `DELETE /alerts/rules/{id}` | `pathID`, 204 |
| `ListAlerts` | `GET /alerts?status=&limit=&before_id=` | 200 `GetAlertsResponse` |
| `Summary` | `GET /alerts/summary` | 200 `AlertSummaryResponse` |
| `ResolveAlert` | `POST /alerts/{id}/resolve` | `pathID`, no body, 200 `AlertResponse` |

`PUT` (full replace) is used instead of `PATCH` because the CORS config in `router/router.go` already allows `PUT`
and not `PATCH`. Do not change CORS.

`ListAlerts` query parsing (collect all errors, then `apperr.Validation`):
- `status`: empty or `all` → nil; `open`/`resolved` → set; else field `status`, `status must be one of: open resolved all`.
- `limit`: empty → 50; integer 1..200 else field `limit`, `limit must be between 1 and 200`.
- `before_id`: empty → nil; positive int64 else field `before_id`, `before_id must be a positive integer`.

#### `router/alert.router.go` (new) — same shape as `router/dashboard.router.go`

```go
r.Use(ar.authMiddleware.RequireSession)
r.Get("/", ar.handler.ListAlerts)
r.Get("/summary", ar.handler.Summary)
r.Post("/{id}/resolve", ar.handler.ResolveAlert)
r.Get("/rules", ar.handler.ListRules)
r.Post("/rules", ar.handler.CreateRule)
r.Put("/rules/{id}", ar.handler.UpdateRule)
r.Delete("/rules/{id}", ar.handler.DeleteRule)
```

`router/router.go`: add `alertRouter *AlertRouter` to `Router` and `NewRouter` (after `dashboardRouter`), mount
`r.Mount("/alerts", router.alertRouter.Routes())` inside the `LimitBody` group.

#### `main.go`

```go
alertRuleRepo := repository.NewAlertRuleRepository(pool)
alertRepo := repository.NewAlertRepository(pool)
alertRuleStrategies := service.NewAlertRuleStrategyRegistry(
	service.NewBudgetPercentAlertStrategy(costQueryRepo),
	service.NewSpendAmountAlertStrategy(costQueryRepo),
	service.NewCostSpikeAlertStrategy(costQueryRepo),
)
alertService := service.NewAlertService(alertRuleStrategies, alertRuleRepo, alertRepo, aggregatorRepo)

// in jobs.Workers{...}
Aggregation:         jobs.NewAggregationWorker(aggregationRepo, jobs.NewAlertEvaluationListener(aggregationInterval)),
AlertEvaluation:     jobs.NewAlertEvaluationWorker(alertService),
AlertPeriodRollover: jobs.NewAlertPeriodRolloverWorker(alertService),

// in router.NewRouter(...)
router.NewAlertRouter(handler.NewAlertHandler(alertService), authMiddleware),
```

### 4.9 API reference (the contract between backend and frontend)

Base URL `/api/v1`. Every endpoint below requires `Authorization: Bearer <session token>` (`RequireSession`).
All bodies are JSON; request bodies are capped by `LimitBody(DefaultMaxBodyBytes)` (over the cap → 413).

**Envelopes** (from package `response`, unchanged):

| Case | Status | Body |
|---|---|---|
| Success with data | 200 / 201 | `{"success": true, "data": <payload>}` |
| Success, no data | 204 | empty |
| Field validation | 400 | `{"success": false, "errors": [{"field": "...", "message": "..."}]}` |
| Other client error | 400 / 401 / 404 / 409 / 413 | `{"success": false, "error": "<message>"}` |
| Server error | 500 | `{"success": false, "error": "Internal server error"}` |

The frontend `apiClient` already unwraps `data` and turns errors into `ApiError(message, status)` using `error` or
the first `errors[].message`.

**Validation order:** `decodeJSON` (malformed JSON → 400 `Invalid request body`), then `validateStruct` (struct tags,
returns only those errors), then the service (§4.6 `validateRule`, returns all its errors at once). Path ids that are
not positive integers → 400 `Invalid ID`.

#### Objects

`AlertRule`
| Field | Type | Notes |
|---|---|---|
| `id` | int | |
| `name` | string | 1–255 chars, trimmed |
| `type` | `"budget_percent"` \| `"spend_amount"` \| `"cost_spike"` | immutable after create |
| `severity` | `"warning"` \| `"critical"` | |
| `period` | `"day"` \| `"week"` \| `"month"` | always `"day"` for `cost_spike` |
| `settings` | object | only the keys that apply to the type are present (see table below) |
| `enabled` | bool | |
| `created_at`, `updated_at` | RFC 3339 string | |
| `has_open_alert` | bool | read-only |
| `last_triggered_at` | RFC 3339 string \| null | read-only |

`settings` keys per type (any key not listed for a type is rejected with `must be empty for <type> rules`):
| Type | Required | Optional |
|---|---|---|
| `budget_percent` | `budget_amount` (0 < x ≤ 1e9), `percent` (0 < x ≤ 1000) | `dimension` + `value` |
| `spend_amount` | `amount` (0 < x ≤ 1e9) | `dimension` + `value` |
| `cost_spike` | `percent` (0 < x ≤ 10000) | `min_daily_cost` (0 ≤ x ≤ 1e9, default 1), `baseline` (`day` \| `week` \| `month`, default `week`, always present in responses), `dimension` + `value` |

`dimension` must be one of the customer's aggregator names (same list as `GET /dashboard/aggregators`, which includes
`provider` and `model`); `value` is free text ≤ 256 chars (lowercased when `dimension` is `provider`). The UI offers
values from `GET /dashboard/aggregators/{name}/values` (§8.2): 200 `{"values": string[]}` sorted ascending (values
seen in the last 90 UTC days plus the aggregator's `possible_values`, max 500, `[]` when none); 404
`Dimension not found` when `name` is not one of the customer's aggregators.

`Alert`
| Field | Type | Notes |
|---|---|---|
| `id`, `rule_id` | int | |
| `title` | string | rule name when it fired |
| `message` | string | human sentence built by the backend (§4.4) |
| `severity` | `"warning"` \| `"critical"` | copied from the rule when it fired |
| `status` | `"open"` \| `"resolved"` | |
| `period_start` | `"YYYY-MM-DD"` | first day of the period it fired for |
| `observed_value`, `threshold_value` | number (USD) | at firing time |
| `triggered_at` | RFC 3339 string | |
| `resolved_at` | RFC 3339 string \| null | null while open |
| `resolved_reason` | `"manual"` \| `"period_ended"` \| `"condition_cleared"` \| `"rule_disabled"` \| null | null while open |

`AlertSummary`: `open_count`, `open_critical_count`, `enabled_rule_count`, `rule_count`, `triggered_this_month` (all
ints; "this month" = since the 1st of the current UTC month).

#### Endpoints

| # | Method & path | Body | Success | Errors |
|---|---|---|---|---|
| 1 | `GET /alerts/rules` | — | 200 `{"rules": AlertRule[]}` ordered by id, `[]` when none | — |
| 2 | `POST /alerts/rules` | `AlertRuleRequest` | 201 `{"rule": AlertRule}` | 400 validation; 409 `You can have at most 50 alert rules` |
| 3 | `PUT /alerts/rules/{id}` | `AlertRuleRequest` (full replace) | 200 `{"rule": AlertRule}` | 400 validation / `Invalid ID`; 404 `Alert rule not found` |
| 4 | `DELETE /alerts/rules/{id}` | — | 204 (also deletes the rule's alerts) | 400 `Invalid ID`; 404 `Alert rule not found` |
| 5 | `GET /alerts?status=&limit=&before_id=` | — | 200 `{"alerts": Alert[], "next_cursor": int \| null}` newest first | 400 validation on query params |
| 6 | `GET /alerts/summary` | — | 200 `AlertSummary` | — |
| 7 | `POST /alerts/{id}/resolve` | — (no body) | 200 `{"alert": Alert}` with `status: "resolved"`, `resolved_reason: "manual"` | 400 `Invalid ID`; 404 `Alert not found`; 409 `Alert is already resolved` |

`AlertRuleRequest` (create and update):
```json
{
  "name": "string, required, ≤255",
  "type": "budget_percent | spend_amount | cost_spike, required",
  "severity": "warning | critical, required",
  "period": "day | week | month (required for budget_percent/spend_amount; omit or \"day\" for cost_spike)",
  "enabled": "bool, optional, default true",
  "settings": { "...": "per the table above" }
}
```

Query params of #5:
| Param | Default | Allowed | Error (field / message) |
|---|---|---|---|
| `status` | `all` | `open`, `resolved`, `all` | `status` / `status must be one of: open resolved all` |
| `limit` | `50` | 1–200 | `limit` / `limit must be between 1 and 200` |
| `before_id` | none | positive int (pass the previous page's `next_cursor`) | `before_id` / `before_id must be a positive integer` |

Side effects the frontend must account for (invalidate rules, summary and alerts after every mutation):
- #2 and #3 (when enabled) evaluate the rule immediately, so they can create an alert or resolve one
  (`condition_cleared`, `period_ended`).
- #3 with `"enabled": false` resolves the rule's open alerts (`rule_disabled`).
- #4 deletes the rule's alerts.

Complete list of validation messages (field → message), verbatim:

| Field | Message |
|---|---|
| `Name` | `Name is required` · `Name must be at most 255` |
| `Type` | `Type is required` · `Type must be one of: budget_percent spend_amount cost_spike` · `Type cannot be changed; create a new rule instead` |
| `Severity` | `Severity is required` · `Severity must be one of: warning critical` |
| `Period` | `Period is required for <type> rules` · `Period must be one of: day week month` · `Period must be empty or day for cost_spike rules` |
| `settings.<budget_amount\|percent\|amount>` | `settings.<f> is required for <type> rules` · `settings.<f> must be greater than 0` |
| `settings.<budget_amount\|amount\|min_daily_cost>` | `settings.<f> must be at most 1000000000` |
| `settings.percent` | `settings.percent must be at most 1000` (budget_percent) · `settings.percent must be at most 10000` (cost_spike) |
| `settings.min_daily_cost` | `settings.min_daily_cost must be at least 0` |
| `settings.baseline` | `settings.baseline must be one of: day week month` (cost_spike) |
| any unused `settings.<f>` | `settings.<f> must be empty for <type> rules` |
| `settings.dimension` | `settings.dimension is required when settings.value is set` · `settings.dimension must be at most 64 characters` · `settings.dimension must be one of: <sorted names>` |
| `settings.value` | `settings.value is required when settings.dimension is set` · `settings.value must be at most 256 characters` |

#### Examples

Create (budget):
```http
POST /api/v1/alerts/rules
{"name": "80% of monthly budget", "type": "budget_percent", "severity": "critical", "period": "month",
 "settings": {"budget_amount": 1000, "percent": 80}}
```
```json
201 {"success": true, "data": {"rule": {"id": 7, "name": "80% of monthly budget", "type": "budget_percent",
  "severity": "critical", "period": "month", "settings": {"budget_amount": 1000, "percent": 80}, "enabled": true,
  "created_at": "2026-11-22T13:40:00Z", "updated_at": "2026-11-22T13:40:00Z",
  "has_open_alert": true, "last_triggered_at": "2026-11-22T13:40:00Z"}}}
```

Create (scoped spike, period omitted → stored as `day`, `min_daily_cost` and `baseline` defaulted, provider lowercased):
```http
POST /api/v1/alerts/rules
{"name": "OpenAI daily spike over 35%", "type": "cost_spike", "severity": "warning",
 "settings": {"percent": 35, "dimension": "provider", "value": "OpenAI"}}
```
```json
201 {"success": true, "data": {"rule": {"id": 8, "name": "OpenAI daily spike over 35%", "type": "cost_spike",
  "severity": "warning", "period": "day",
  "settings": {"percent": 35, "min_daily_cost": 1, "baseline": "week", "dimension": "provider", "value": "openai"},
  "enabled": true, "created_at": "...", "updated_at": "...", "has_open_alert": false, "last_triggered_at": null}}}
```

Create (spike against yesterday): `"settings": {"percent": 50, "baseline": "day"}` → stored as
`{"percent": 50, "min_daily_cost": 1, "baseline": "day"}`; when it fires the message reads
`Today's cost $90.00 is 50% above yesterday's cost of $60.00.`

Validation errors (struct tags first, service checks once tags pass):
```http
POST /api/v1/alerts/rules
{"name": " ", "type": "spend_amount", "severity": "high", "settings": {"percent": 5}}
```
```json
400 {"success": false, "errors": [{"field": "Severity", "message": "Severity must be one of: warning critical"}]}
```
Same body with `"severity": "warning"`:
```json
400 {"success": false, "errors": [
  {"field": "Name", "message": "Name is required"},
  {"field": "Period", "message": "Period is required for spend_amount rules"},
  {"field": "settings.amount", "message": "settings.amount is required for spend_amount rules"},
  {"field": "settings.percent", "message": "settings.percent must be empty for spend_amount rules"}]}
```

Disable a rule (full body, `enabled: false`):
```http
PUT /api/v1/alerts/rules/7
{"name": "80% of monthly budget", "type": "budget_percent", "severity": "critical", "period": "month",
 "enabled": false, "settings": {"budget_amount": 1000, "percent": 80}}
```
→ 200 `{"rule": {..., "enabled": false, "has_open_alert": false}}`; its open alert is now `resolved` /
`rule_disabled`.

List alerts, paged:
```http
GET /api/v1/alerts?status=open&limit=2
```
```json
200 {"success": true, "data": {"alerts": [
  {"id": 31, "rule_id": 7, "title": "80% of monthly budget",
   "message": "Spent $812.40 of $1000.00 monthly budget (81%).", "severity": "critical", "status": "open",
   "period_start": "2026-11-01", "observed_value": 812.4, "threshold_value": 800,
   "triggered_at": "2026-11-22T05:12:00Z", "resolved_at": null, "resolved_reason": null},
  {"id": 29, "rule_id": 6, "title": "60% of monthly budget",
   "message": "Spent $612.00 of $1000.00 monthly budget (61%).", "severity": "warning", "status": "open",
   "period_start": "2026-11-01", "observed_value": 612, "threshold_value": 600,
   "triggered_at": "2026-11-21T12:45:00Z", "resolved_at": null, "resolved_reason": null}],
 "next_cursor": 29}}
```
Next page: `GET /api/v1/alerts?status=open&limit=2&before_id=29` → `{"alerts": [], "next_cursor": null}`.

Summary:
```json
GET /api/v1/alerts/summary
200 {"success": true, "data": {"open_count": 2, "open_critical_count": 1, "enabled_rule_count": 4,
  "rule_count": 5, "triggered_this_month": 3}}
```

Resolve:
```http
POST /api/v1/alerts/31/resolve
```
```json
200 {"success": true, "data": {"alert": {"id": 31, "...": "...", "status": "resolved",
  "resolved_at": "2026-11-22T14:02:11Z", "resolved_reason": "manual"}}}
```
Again → `409 {"success": false, "error": "Alert is already resolved"}`. Another customer's id →
`404 {"success": false, "error": "Alert not found"}`.

### 4.10 Backend tests (all must pass: `go vet ./...`, `go test ./...`, `make test-integration`)

Unit — `service/alert_rule_strategy_test.go` (fake `alertCostReader` that records calls and returns canned sums):
- Validation table per type, asserting exact field/message lists: missing required, `<= 0`, above max, unused
  setting, bad period, spike period `""`→`day`, spike `"week"` → error, `min_daily_cost` default 1, spike `baseline`
  default `week` / trimmed / invalid value, `baseline` on budget_percent/spend_amount → `must be empty`.
- `periodStart`: `2026-11-22T13:40Z` → day `2026-11-22`, week `2026-11-16`, month `2026-11-01`; Monday
  `2026-11-16T00:00Z` → week `2026-11-16`.
- budget_percent: spent 799.99 of 1000@80 → not triggered; 800 → triggered; message exact string; scoped rule
  calls `SumCost` with `("feature", &"search")`, unscoped with `("provider", nil)`.
- spend_amount: threshold equality fires; message exact.
- cost_spike: baseline 0 → not triggered; today below `min_daily_cost` → not triggered; today ≥ threshold →
  triggered with exact message; baseline query range is `today-7 .. today-1`. Per baseline (day/week/month/empty):
  range `today-1|7|30 .. today-1`, divisor 1/7/30 and exact message.

Unit — `service/dashboard.service_test.go`: `GetAggregatorValues` unknown name → `Dimension not found` (404) without
querying values; known name passes `limit = 500` through.

Unit — `service/alert.service_test.go` (in-memory fakes for both repos, aggregator repo, stub strategy):
- First evaluation creates one alert; second evaluation same period creates none.
- Open alert from an earlier period → resolved `period_ended`; new one created for current period if still triggered.
- Same period, condition false → `condition_cleared`.
- Create rule over limit → `errTooManyAlertRules`. Unknown dimension → validation message lists sorted names.
- Update with `enabled: false` → `ResolveOpenForRule(rule_disabled)` called, no evaluation.
- Update changing type → validation error.
- Resolve: not found → 404 sentinel; already resolved → 409 sentinel.

Unit — `jobs/alerts_test.go`: `DailySchedule{0,5}.Next` for 00:04 → same day 00:05, 00:05 → next day 00:05,
23:59 → next day. `jobs/aggregation_test.go` (fake `AggregationRepository` that invokes the hook with a nil tx):
listeners are called in order and an error from the first stops the second and is returned.

Integration (`//go:build integration`, reuse `pool`, `newCustomer`, `insertEvents` from
`repository/integration_test.go`) — `repository/alert_integration_test.go`:
- `SumCost` unscoped equals provider total; scoped by `feature=chat` equals chat only.
- `AggregateCustomer` with a hook: hook called once when events exist; not called on the second run (nothing new);
  hook returning an error leaves the watermark unchanged (re-run aggregates the same events).
- Rule CRUD incl. tenant isolation (other customer's `Get`/`Update`/`Delete` → `ErrNotFound`), `has_open_alert` and
  `last_triggered_at` computed.
- `CreateIfAbsent` twice same period → `true`, then `false`.
- `Resolve` → resolved; again → `ErrConflict`; other customer → `ErrNotFound`.
- `ResolveEndedPeriods`: alerts with `period_start` last month (month rule), last week (week rule), yesterday (day
  rule) resolve; current-period ones stay open.
- `Summary` counts.
- Migration: running `init_schema.sql` twice on the same DB succeeds (extend the existing idempotency test if present).

Integration — `repository/aggregator_integration_test.go`: `DimensionValues` unions aggregated values (day 89 back
included, day 90 excluded) with `possible_values` (empty strings dropped), sorted, de-duplicated, other customer
excluded, `limit` applied, unknown name → `[]`.

E2E — `tests/test_alerts.sh` (same style as `tests/test_pricing.sh`): register/login, create each rule type (spike
settings include `"baseline":"week"`; plus one `baseline: "day"` spike), list, update (disable), invalid body → 400
with expected messages (incl. bad `baseline`, `baseline` on spend_amount), list alerts (`status=open`), summary keys
present, `GET /dashboard/aggregators/feature/values` → `["search"]` once aggregated and `.../nope/values` → 404,
resolve unknown id → 404, delete rule → 204, delete again → 404.

### 4.11 Docs

- `docs/ARCHITECTURE.md`: new "Cost alerts" section with the §2 diagram, the two tables, the state machine (§1.4).
- `docs/API_QUICKSTART.md`: "Alerts" section with the §4.9 examples.
- `api-contracts/alerts.js`: request/response examples for every endpoint, same style as `api-contracts/widgets.js`.

---

## 5. Frontend

### 5.1 Types — `src/lib/api/types/alerts.types.ts` (new; export from `types/index.ts`)

```ts
export type AlertRuleType = "budget_percent" | "spend_amount" | "cost_spike";
export type AlertSeverity = "warning" | "critical";
export type AlertPeriod = "day" | "week" | "month";
export type AlertStatus = "open" | "resolved";
export type AlertResolvedReason = "manual" | "period_ended" | "condition_cleared" | "rule_disabled";

export interface AlertRuleSettings {
  budget_amount?: number;
  percent?: number;
  amount?: number;
  min_daily_cost?: number;
  dimension?: string;
  value?: string;
}

export interface AlertRule {
  id: number;
  name: string;
  type: AlertRuleType;
  severity: AlertSeverity;
  period: AlertPeriod;
  settings: AlertRuleSettings;
  enabled: boolean;
  created_at: string;
  updated_at: string;
  has_open_alert: boolean;
  last_triggered_at: string | null;
}

export interface AlertRuleRequest {
  name: string;
  type: AlertRuleType;
  severity: AlertSeverity;
  period?: AlertPeriod;
  enabled?: boolean;
  settings: AlertRuleSettings;
}

export interface Alert {
  id: number;
  rule_id: number;
  title: string;
  message: string;
  severity: AlertSeverity;
  status: AlertStatus;
  period_start: string;
  observed_value: number;
  threshold_value: number;
  triggered_at: string;
  resolved_at: string | null;
  resolved_reason: AlertResolvedReason | null;
}

export interface GetAlertRulesResponse { rules: AlertRule[] }
export interface AlertRuleResponse { rule: AlertRule }
export interface GetAlertsResponse { alerts: Alert[]; next_cursor: number | null }
export interface AlertResponse { alert: Alert }
export interface AlertSummary {
  open_count: number;
  open_critical_count: number;
  enabled_rule_count: number;
  rule_count: number;
  triggered_this_month: number;
}
export type AlertStatusFilter = AlertStatus | "all";
```

### 5.2 Query keys — `src/lib/api/queryKeys.ts` (add)

```ts
alertRules: ["alertRules"] as const,
alertSummary: ["alertSummary"] as const,
alertsAll: ["alerts"] as const,
alerts: (status: AlertStatusFilter) => ["alerts", status] as const,
```

### 5.3 Hooks — `src/hooks/useAlerts.ts` (new)

- `useAlertRules()` → `GET /alerts/rules`.
- `useAlertSummary()` → `GET /alerts/summary`, `refetchInterval: 60_000`.
- `useAlerts(status)` → `useInfiniteQuery`, `queryKey: queryKeys.alerts(status)`, page fn calls
  `GET /alerts` with `{status, limit: "20", before_id: pageParam}` (`pageParam` undefined on first page),
  `getNextPageParam: (last) => last.next_cursor ?? undefined`, `refetchInterval: 60_000`.
- `useCreateAlertRule()` (`POST /alerts/rules`), `useUpdateAlertRule()` (`PUT /alerts/rules/{id}`, variables
  `{id, req}`), `useDeleteAlertRule()` (`DELETE`), `useResolveAlert()` (`POST /alerts/{id}/resolve`).
- Every mutation `onSuccess` invalidates `queryKeys.alertRules`, `queryKeys.alertSummary`, `queryKeys.alertsAll`
  (rule changes can fire or resolve alerts immediately).

### 5.4 Rule type registry — `src/alerts/ruleTypes.ts` (new; mirrors backend strategies like `src/widgets/registry.ts`)

```ts
export interface RuleFormValues {
  type: AlertRuleType;
  name: string;
  nameTouched: boolean;     // false → name auto-follows defaultName
  severity: AlertSeverity;
  period: AlertPeriod;
  budgetAmount: string;     // inputs are strings; parsed on submit
  percent: string;
  amount: string;
  minDailyCost: string;
  scoped: boolean;
  dimension: string;
  value: string;
}

export interface RuleTypeDefinition {
  type: AlertRuleType;
  label: string;            // radio card title
  description: string;      // radio card subtitle
  hasPeriod: boolean;
  defaults: Partial<RuleFormValues>;
  defaultName(v: RuleFormValues, dimensionLabel?: string): string;
  preview(v: RuleFormValues): string | null;  // null while inputs are incomplete/invalid
  toSettings(v: RuleFormValues): AlertRuleSettings;  // without scope
  fromRule(rule: AlertRule): Partial<RuleFormValues>;
  summary(rule: AlertRule): string;  // one-line condition for the rules table
}
export const ruleTypes: Record<AlertRuleType, RuleTypeDefinition>;
export const ruleTypeOrder: AlertRuleType[] = ["budget_percent", "spend_amount", "cost_spike"];
export function toRuleRequest(v: RuleFormValues, enabled: boolean): AlertRuleRequest; // adds scope + period
```

Exact copy (use `formatUSD` from `src/lib/format.ts`; adjective map day→Daily/daily, week→Weekly/weekly,
month→Monthly/monthly; phrase map today/this week/this month):

| type | label | description | defaults | defaultName | preview | summary |
|---|---|---|---|---|---|---|
| budget_percent | Budget threshold | Alert when spend reaches a percentage of a budget | period month, percent "80", severity warning | `80% of monthly budget` | `Fires when monthly spend reaches $800.00 (80% of $1,000.00).` | `80% of $1,000.00 monthly budget` |
| spend_amount | Spend limit | Alert when spend passes a fixed amount | period month | `Monthly spend over $500.00` | `Fires when spend this month reaches $500.00.` | `Monthly spend ≥ $500.00` |
| cost_spike | Cost spike | Alert when today's cost jumps above the 7-day average | percent "50", minDailyCost "1" | `Daily cost spike over 50%` | `Fires when today's cost is 50% above the 7-day daily average (ignored below $1.00/day).` | `Today ≥ 7-day avg + 50% (min $1.00/day)` |

When scoped, append ` · {dimensionLabel}: {value}` to `defaultName` and `summary`, and ` Only {dimensionLabel} = {value}.`
to `preview`.

### 5.5 Components — `src/alerts/` (new folder)

- `AlertSummaryCards.tsx` — 3 cards, reuse the existing `AlertSummaryCard` markup from `Alerts.tsx` (move it here):
  1. **Open alerts** — value `open_count`, subtext `{open_critical_count} critical` (red text when > 0, muted when 0),
     icon `Bell`.
  2. **Alert rules** — value `enabled_rule_count`, subtext `of {rule_count} enabled`, icon `ListChecks`.
  3. **Triggered this month** — value `triggered_this_month`, subtext `since {Month 1}`, icon `Activity`.
  Loading: `Skeleton` in place of the value.
- `AlertList.tsx` — props `status: AlertStatusFilter`. Uses `useAlerts`. Renders `AlertItem`s, a "Load more" button
  when `hasNextPage`, skeletons while loading, error text on error. Empty states:
  - no rules at all (`rule_count === 0`): "No alert rules yet" + text "Create a rule to get alerted when spend
    crosses a budget, a limit, or spikes." + primary button "Create your first rule" (opens `RuleDialog`).
  - `status === "open"` and no alerts: "All clear" + "No open alerts right now." (icon `CheckCircle`, success color).
  - otherwise: "No alerts yet."
- `AlertItem.tsx` — keep the existing visual (severity icon tile, title, message, badges). Changes:
  - Triggered line: `Triggered {formatDistanceToNow(..., {addSuffix: true})} · {format(..., "MMM d, h:mm a")}` (local time,
    `date-fns` v3 is already in `package.json`). Never compare strings like "Today".
  - Status badge: `Open` (primary) / `Resolved` (success).
  - Open: ghost button "Resolve" (calls `useResolveAlert`, shows spinner while pending, toast "Alert resolved").
  - Resolved: muted line `Resolved {relative time} · {reason label}` where labels are manual → "by you",
    period_ended → "period ended", condition_cleared → "condition cleared", rule_disabled → "rule disabled".
- `RuleList.tsx` — shadcn `Table`, columns: **Name** | **Condition** (`ruleTypes[type].summary(rule)`) |
  **Severity** (badge) | **Status** (`Triggered` red dot when `has_open_alert`, else `OK`; tooltip
  `Last triggered {relative}` or `Never triggered`) | **Enabled** (`Switch`; toggling calls update with the rule's
  current values and `enabled` flipped; optimistic is not needed, disable the switch while pending) | actions menu
  (`DropdownMenu`: Edit, Delete). Delete opens `AlertDialog`: title "Delete rule?", text "This also deletes the
  rule's alert history.", buttons Cancel / Delete (destructive). Empty: same "No alert rules yet" state as above.
- `RuleDialog.tsx` — shadcn `Dialog`, props `{open, onOpenChange, rule?: AlertRule}` (edit when `rule` is set).
  Layout top to bottom:
  1. **Type** — 3 radio cards (`RadioGroup`) from `ruleTypeOrder` (label + description). Disabled in edit mode with
     helper text "Type can't be changed".
  2. **Type fields**:
     - budget_percent: "Budget" (`$` prefix number input), "Period" (`Select`: Daily / Weekly / Monthly),
       "Alert at" (number input with `%` suffix).
     - spend_amount: "Amount" (`$`), "Period".
     - cost_spike: "Increase over 7-day average" (`%`), "Ignore days below" (`$`, helper "Avoids alerts on tiny spend").
  3. **Scope** — `RadioGroup` "All spend" (default) / "Only part of it". When "Only part of it": `Select` of
     dimensions from `useWidgetOptions().allDimensions` + text `Input` "Value" with a `<datalist>` of known values
     when the aggregator has `possible_values`; for `provider`, offer `useWidgetOptions().providers`.
  4. **Severity** — `ToggleGroup` Warning / Critical.
  5. **Name** — `Input`, auto-filled from `defaultName` until the user types in it (`nameTouched`).
  6. **Preview** — muted box with `preview(values)`; hidden when `null`.
  Footer: Cancel / "Create rule" (or "Save changes"). Submit disabled until required numbers parse to > 0 (≥ 0 for
  min daily cost) and name is non-empty. On API error show `toast({variant: "destructive", title: "Couldn't save
  rule", description: error.message})` and keep the dialog open. On success: close, toast "Rule created" /
  "Rule updated". In edit mode, the request keeps the rule's `enabled` value.

### 5.6 Page — `src/pages/Alerts.tsx` (rewrite; delete the mock `alertsData`)

```
┌──────────────────────────────────────────────────────────────────────────────┐
│ Cost Alerts                                                    [+ New rule]  │
│ Get notified when AI spend crosses important thresholds                      │
├────────────────────────┬────────────────────────┬────────────────────────────┤
│ 🔔 Open alerts          │ ☑ Alert rules           │ 📈 Triggered this month     │
│ 2                      │ 4                      │ 3                          │
│ 1 critical             │ of 5 enabled           │ since Nov 1                │
├────────────────────────┴────────────────────────┴────────────────────────────┤
│ [ Alerts ] [ Rules (5) ]                                                     │
│                                                                              │
│ Alerts tab:   ( Open ) ( Resolved ) ( All )                                  │
│ ┌──────────────────────────────────────────────────────────────────────────┐ │
│ │ ⛔ 80% of monthly budget                          [Critical] [Open]        │ │
│ │ Spent $812.40 of $1000.00 monthly budget (81%).            [Resolve]     │ │
│ │ Triggered 3 hours ago · Nov 22, 10:42 AM                                 │ │
│ └──────────────────────────────────────────────────────────────────────────┘ │
│ ┌──────────────────────────────────────────────────────────────────────────┐ │
│ │ ⚠ OpenAI daily spike over 35%                    [Warning] [Resolved]     │ │
│ │ Today's cost $85.20 is 42% above the 7-day daily average of $60.00.      │ │
│ │ Triggered 2 days ago · Resolved yesterday · period ended                 │ │
│ └──────────────────────────────────────────────────────────────────────────┘ │
│                               [ Load more ]                                  │
│                                                                              │
│ Rules tab:                                                                   │
│ Name                  Condition                         Severity  Status  On │
│ 80% of monthly budget 80% of $1,000.00 monthly budget   Critical  ● Trig. ◉ ⋯│
│ Weekly spend over $500 Weekly spend ≥ $500.00            Warning   OK      ◉ ⋯│
└──────────────────────────────────────────────────────────────────────────────┘
```

- `Tabs` with values `alerts` (default) and `rules`; label `Rules ({rule_count})` once the summary loaded. Persist
  the active tab and the status filter in the URL (`?tab=rules`, `?status=resolved`) with `useSearchParams` so
  reload/back keep them. Default status filter: `open`.
- Status filter: `ToggleGroup` single, values open/resolved/all.
- "+ New rule" button opens `RuleDialog` in create mode, from any tab.

### 5.7 Sidebar badge — `src/components/Sidebar.tsx`

Show `open_count` from `useAlertSummary()` as a small pill next to "Alerts" when `> 0` (destructive color when
`open_critical_count > 0`, warning color otherwise). Hidden while loading or when 0.

### 5.8 Frontend checks

- `npx tsc --noEmit -p tsconfig.app.json` (`vite build` does not type check), `npm run build` and `npm run lint` pass.
- Manual browser check against the local backend (`:8080`, demo account `demo@llm-meter.dev` / `demo-password`):
  create one rule of each type (including a scoped one), see it in Rules, toggle enabled, edit name, delete with
  confirm; a low `spend_amount` rule (e.g. `$0.01`, period month) fires immediately on create because creation
  evaluates synchronously → Open alerts card shows 1, sidebar badge shows 1, Resolve moves it to Resolved with
  "by you".

---

## 6. Out of scope (v1)

Email/Slack/webhook notifications, per-customer timezones, editing alert history, snoozing, rule types beyond the
three above, forecasts ("on track to exceed"). Keep the `AlertRuleStrategy` / `AggregationListener` seams so these
can be added without touching aggregation.

## 7. Definition of done

- Backend PR: schema, models, repos, strategies, service, jobs, handler/router/wiring, unit + integration + e2e
  tests, docs and api-contracts; `go vet ./...`, `go test ./...`, `make test-integration`, `tests/test_alerts.sh` pass
  against a migrated dev DB (`make migrate`).
- Frontend PR: §5 complete, build + lint pass, manual check in §5.8 done; screenshots of the Alerts tab, Rules tab
  and Rule dialog in the PR description.

---

## 8. Revision 1 — fixes after the UI end-to-end test (overrides §1–§5 where they conflict)

Same branches and PRs as before (backend `feat/cost-alerts` → PR #7, frontend `feat/cost-alerts` → PR #5). Add new
commits; do not rewrite history. Update the earlier sections of this file that §8 changes (tables, examples,
messages) so the file stays consistent, and keep this section as the changelog.

### 8.1 Cost spike baseline is configurable (backend + frontend)

New `cost_spike` setting `baseline`: `"day"` | `"week"` | `"month"`, default `"week"` (the old behaviour).

| `baseline` | Baseline value | Days summed | Message phrase |
|---|---|---|---|
| `day` | yesterday's cost | `today-1 .. today-1`, ÷ 1 | `above yesterday's cost of $60.00` |
| `week` | average daily cost of the previous 7 days | `today-7 .. today-1`, ÷ 7 | `above the 7-day daily average of $60.00` |
| `month` | average daily cost of the previous 30 days | `today-30 .. today-1`, ÷ 30 | `above the 30-day daily average of $60.00` |

Days without data count as 0. Everything else in §1.1 is unchanged (fires when `baseline > 0 && today ≥ min_daily_cost
&& today ≥ baseline × (1 + percent/100)`; period stays `day`).

Backend:
- `models.AlertRuleSettings` gets `Baseline string \`json:"baseline,omitempty"\``. Add `models.AlertBaseline` type
  with constants `AlertBaselineDay/Week/Month` if it reads better; the JSON value is the string.
- `CostSpikeAlertStrategy.Validate`: trim; empty → `"week"` (stored, so responses always include it for spike rules);
  else must be one of day/week/month → field `settings.baseline`, message
  `settings.baseline must be one of: day week month`.
- Other types: non-empty `baseline` → `settings.baseline must be empty for <type> rules`.
- `Evaluate`: days := 1/7/30; `baseline := SumCost(today-days, today-1) / days`. Rules stored before this change have
  no `baseline` key → treat empty as `week`.
- Message: `fmt.Sprintf("Today's cost %s is %.0f%% %s.", formatUSD(todayCost), (todayCost/baseline-1)*100, phrase) + scopeSuffix(settings)`
  where `phrase` is the table's phrase with `formatUSD(baseline)`.
- Tests: validation (default week, invalid value, unused on other types), each baseline's SumCost range and divisor,
  each message. Update `tests/test_alerts.sh` (spike settings now include `"baseline":"week"`) and add one
  `baseline: "day"` create assertion. Update §4.9 and `api-contracts/alerts.js` and `docs/API_QUICKSTART.md`.

Frontend:
- `AlertRuleSettings.baseline?: "day" | "week" | "month"`; `RuleFormValues.baseline` (default `"week"`).
- Rule dialog, cost_spike fields: add a `Select` labelled **"Compare with"**, options `Yesterday` (day),
  `Last 7 days average` (week, default), `Last 30 days average` (month). Rename the percent field label to
  **"Increase over baseline"**.
- Copy per baseline (replace the cost_spike row of §5.4):

| baseline | description (radio card, unchanged) | preview | summary |
|---|---|---|---|
| day | Alert when today's cost jumps above a baseline | `Fires when today's cost is 50% above yesterday's cost (ignored below $1.00/day).` | `Today ≥ yesterday + 50% (min $1.00/day)` |
| week | 〃 | `… 50% above the 7-day daily average …` | `Today ≥ 7-day avg + 50% (min $1.00/day)` |
| month | 〃 | `… 50% above the 30-day daily average …` | `Today ≥ 30-day avg + 50% (min $1.00/day)` |

  The radio card description changes to `Alert when today's cost jumps above a baseline`. `defaultName` stays
  `Daily cost spike over 50%`. `fromRule` reads `baseline ?? "week"`.

### 8.2 Dimension values endpoint (backend)

`GET /api/v1/dashboard/aggregators/{name}/values` (session auth, in `router/dashboard.router.go`, handler
`GetAggregatorValues` in `handler/dashboard.handler.go`, service method `GetAggregatorValues(ctx, customerID, name)`
on `DashboardService`).

- `{name}` must be one of the customer's aggregator names (`aggregatorRepository.GetAll`), else 404
  `{"success": false, "error": "Dimension not found"}` (`apperr.NotFound("Dimension not found")`).
- Response 200: `{"success": true, "data": {"values": ["chat", "search"]}}`. Never null (`[]` when none).
- Values = union of (a) distinct `aggregator_value` in `llm_meter.daily_cost_aggregations` for the customer and
  `aggregator_name = name` over the last 90 days (UTC, `date >= CURRENT_DATE - 89`), and (b) the aggregator's
  `possible_values` array (may be NULL). Sorted ascending, de-duplicated, max 500 values. New repository method on
  `CostQueryRepository` or `AggregatorRepository` (pick one and say which in the PR): `DimensionValues(ctx,
  customerID, name string, limit int) ([]string, error)` doing both in one SQL:
  ```sql
  SELECT v FROM (
    SELECT ca.aggregator_value AS v FROM llm_meter.daily_cost_aggregations ca
    WHERE ca.customer_id = $1 AND ca.aggregator_name = $2 AND ca.date >= CURRENT_DATE - 89
    UNION
    SELECT unnest(a.possible_values) FROM llm_meter.aggregators a WHERE a.customer_id = $1 AND a.name = $2
  ) s WHERE v IS NOT NULL AND v <> '' ORDER BY v LIMIT $3
  ```
- Tests: integration test for the repo method (values from aggregations + possible_values, other customer excluded,
  sorted); service/handler test for unknown name → 404; e2e script: after step 1's event,
  `GET /dashboard/aggregators/feature/values` → `["search"]`, `GET /dashboard/aggregators/nope/values` → 404.
- Docs: add to `docs/API_QUICKSTART.md` and a new `api-contracts/get-aggregator-values.js` (same style as
  `get-aggregators.js`).
- Implemented: `DimensionValues` lives on `AggregatorRepository` (the dashboard service already depends on it). The
  90-day cutoff is `(NOW() AT TIME ZONE 'UTC')::date - 89` rather than `CURRENT_DATE - 89`, because `CURRENT_DATE`
  follows the session time zone. Ingestion never writes `possible_values`, so the e2e check for `["search"]` runs
  after step 6's wait for aggregation, not right after step 1.

### 8.3 Scope dimension list = what the backend accepts (frontend)

- The Rule dialog's dimension `Select` lists **only** `GET /dashboard/aggregators` results (via `useAggregators`), never
  the hard-coded `BUILT_IN_DIMENSIONS` from `useWidgetOptions` (that fallback stays for widgets; do not change widget
  behaviour). Order: `provider`, `model`, then the rest alphabetically by label.
- When the customer has no aggregators yet: the "Only part of it" radio is disabled with helper text
  `Send your first usage event to filter by provider, model or your own dimensions.`
- Refetch aggregators when the dialog opens (it already does; keep it).

### 8.4 Human labels for dimensions (frontend)

- New helper `dimensionLabel(aggregator | name)` in `src/lib/format.ts` (or `src/alerts/`): use `display_name` when
  set; else `provider` → `Provider`, `model` → `Model`; else the name with `_`/`-` replaced by spaces and the first
  letter upper-cased (`feature` → `Feature`, `cost_center` → `Cost center`).
- Use it everywhere the alerts UI shows a dimension: dropdown items, `defaultName` / `preview` / `summary`
  (`· Feature: search`, `Only Feature = search.`). Rule names already saved are not rewritten.
- Backend alert messages keep the raw key (`Scope: feature = search.`); no backend change.

### 8.5 Value picker is a dropdown backed by the API (frontend)

- New hook `useAggregatorValues(name: string | undefined)` in `src/hooks/useDashboardData.ts`:
  `GET /dashboard/aggregators/{name}/values`, `enabled: !!name`, query key `queryKeys.aggregatorValues(name)` (add
  to `queryKeys.ts`: `aggregatorValues: (name: string) => ["aggregatorValues", name] as const`).
- Replace the Value `Input` + `<datalist>` with a combobox (shadcn `Popover` + `Command`, both already in
  `src/components/ui/`): trigger button shows the selected value or placeholder `Select value`; popover has a search
  box (`Search or type a value…`), the API values as items, loading row `Loading values…`, empty row
  `No values seen in the last 90 days`. When the typed text is non-empty and not an exact match, show a last item
  `Use "<text>"` so users can alert on a value that hasn't appeared yet. Changing the dimension clears the value.
- For `provider`, the API values are used too (drop the special `providers` source in the dialog).

### 8.6 Alert list refreshes immediately after rule changes (frontend)

Cause: mutations call `invalidateQueries` on `queryKeys.alertsAll`, but while the Rules tab is shown the alert list
query is inactive, so it only refetches when the Alerts tab mounts and shows cached data first.

- In `useInvalidateAlerts` (`src/hooks/useAlerts.ts`), invalidate the alert list with
  `{ queryKey: queryKeys.alertsAll, refetchType: "all" }` so inactive cached lists refetch right away, and return the
  `Promise.all` of the three invalidations from `onSuccess` so the mutation stays pending until fresh data is in
  (the dialog's submit spinner covers it).
- Verify in the browser that switching Rules → Alerts right after an edit never shows the cleared alert.

### 8.7 Verification for revision 1

- Backend: `go build ./...`, `go vet ./...`, `go test ./...`, `go vet -tags integration ./...`,
  `make test-integration`, `tests/test_alerts.sh` against the dev stack on :8080 (it runs this branch; the server is
  started from `/Users/souravdas/Desktop/LLM-Meter/dashboard-backend` with air inside docker, so saved changes reload
  automatically — do not restart containers).
- Frontend: `npx tsc --noEmit -p tsconfig.app.json`, `npm run build`, `npm run lint` (no new findings). The Vite
  dev server on :5173 runs this checkout and hot-reloads; do not restart it.
