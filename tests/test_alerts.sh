#!/bin/bash
#
# End-to-end checks for cost alerts: alert rule CRUD and validation, alerts fired by real
# usage events (ingest → aggregation → alert_evaluation job), listing and resolving
# alerts, the summary, and disabling/deleting rules.
#
# Prerequisites:
#   make migrate                 # alert_rules / alerts tables
#   make dev-docker              # or any running server with this code
#   ./tests/test_alerts.sh
#
# Step 6 waits for the aggregation job, so run the server with a short interval
# (JOB_CREATOR_INTERVAL_MINUTES=1, the docker-compose.dev.yml default). Events are only
# aggregated once they are 30 seconds old, so expect a wait of about 30-90 seconds.
#
# Env overrides: BASE_URL, DB_CONTAINER, ALERT_WAIT_SECONDS (default 180).
# Requires: curl, jq; docker access to DB_CONTAINER for the optional river_job check.

set -u

BASE_URL="${BASE_URL:-http://localhost:8080}"
API="$BASE_URL/api/v1"
DB_CONTAINER="${DB_CONTAINER:-llm-meter-db-dev}"
ALERT_WAIT_SECONDS="${ALERT_WAIT_SECONDS:-180}"

GREEN='\033[0;32m'
RED='\033[0;31m'
BLUE='\033[0;34m'
NC='\033[0m'

PASS=0
FAIL=0

step() { echo -e "\n${BLUE}== $1${NC}"; }
pass() { echo -e "${GREEN}PASS${NC} $1"; PASS=$((PASS + 1)); }
fail() { echo -e "${RED}FAIL${NC} $1"; FAIL=$((FAIL + 1)); }

# expect <description> <actual> <expected>
expect() {
  if [ "$2" == "$3" ]; then pass "$1 ($2)"; else fail "$1: got '$2', want '$3'"; fi
}

sql() {
  docker exec -i "$DB_CONTAINER" psql -U postgres -d llm_meter -At -c "$1"
}

# request <method> <url> <body> [extra curl args...] → sets STATUS and BODY
request() {
  local method=$1 url=$2 body=$3
  shift 3
  local out
  out=$(curl -s -w '\n%{http_code}' -X "$method" "$url" -H "Content-Type: application/json" "$@" ${body:+-d "$body"})
  STATUS=$(echo "$out" | tail -n1)
  BODY=$(echo "$out" | sed '$d')
}

RUN=$(date +%s)

step "1. Register a customer and send one usage event (registers provider/model/feature dimensions)"
request POST "$API/auth/register" "{\"name\": \"Alerts Test $RUN\", \"email\": \"alerts-$RUN@example.com\", \"password\": \"alerts-test-password\"}"
expect "register status" "$STATUS" "201"
SESSION_TOKEN=$(echo "$BODY" | jq -r '.data.token')
CUSTOMER_ID=$(echo "$BODY" | jq -r '.data.customer.id')
SESSION=(-H "Authorization: Bearer $SESSION_TOKEN")
echo "customer_id=$CUSTOMER_ID"
request POST "$API/customers/me/api-key" "" "${SESSION[@]}"
expect "create api key status" "$STATUS" "201"
API_KEY=$(echo "$BODY" | jq -r '.data.api_key')
request POST "$API/usage-events" "{
  \"event_id\": \"evt_alerts_$RUN\", \"provider\": \"openai\", \"model\": \"gpt-4o\",
  \"usage\": { \"prompt_tokens\": 100, \"completion_tokens\": 20 },
  \"aggregators\": { \"feature\": { \"value\": \"search\" } }
}" -H "Authorization: Bearer $API_KEY"
expect "usage event status" "$STATUS" "202"

request GET "$API/alerts/rules" ""
expect "no session → 401" "$STATUS" "401"

step "2. Empty state"
request GET "$API/alerts/rules" "" "${SESSION[@]}"
expect "list rules status" "$STATUS" "200"
expect "rules is an empty array" "$(echo "$BODY" | jq -c '.data.rules')" "[]"
request GET "$API/alerts" "" "${SESSION[@]}"
expect "list alerts status" "$STATUS" "200"
expect "alerts is an empty array" "$(echo "$BODY" | jq -c '.data.alerts')" "[]"
expect "next_cursor is null" "$(echo "$BODY" | jq -c '.data.next_cursor')" "null"

step "3. Create one rule of each type"
request POST "$API/alerts/rules" '{"name": "80% of monthly budget", "type": "budget_percent", "severity": "critical", "period": "month",
  "settings": {"budget_amount": 1000, "percent": 80}}' "${SESSION[@]}"
expect "budget_percent → 201" "$STATUS" "201"
BUDGET_ID=$(echo "$BODY" | jq -r '.data.rule.id')
expect "budget settings" "$(echo "$BODY" | jq -c '.data.rule.settings')" '{"budget_amount":1000,"percent":80}'
expect "budget enabled by default" "$(echo "$BODY" | jq -r '.data.rule.enabled')" "true"
expect "budget not triggered" "$(echo "$BODY" | jq -r '.data.rule.has_open_alert')" "false"
expect "budget last_triggered_at" "$(echo "$BODY" | jq -r '.data.rule.last_triggered_at')" "null"

request POST "$API/alerts/rules" '{"name": "Weekly spend over $500", "type": "spend_amount", "severity": "warning", "period": "week",
  "settings": {"amount": 500}}' "${SESSION[@]}"
expect "spend_amount → 201" "$STATUS" "201"
SPEND_ID=$(echo "$BODY" | jq -r '.data.rule.id')
expect "spend period" "$(echo "$BODY" | jq -r '.data.rule.period')" "week"

request POST "$API/alerts/rules" '{"name": "OpenAI daily spike over 35%", "type": "cost_spike", "severity": "warning",
  "settings": {"percent": 35, "dimension": "provider", "value": "OpenAI"}}' "${SESSION[@]}"
expect "cost_spike → 201" "$STATUS" "201"
SPIKE_ID=$(echo "$BODY" | jq -r '.data.rule.id')
expect "spike period defaults to day" "$(echo "$BODY" | jq -r '.data.rule.period')" "day"
expect "spike settings normalized" "$(echo "$BODY" | jq -c '.data.rule.settings')" '{"percent":35,"min_daily_cost":1,"baseline":"week","dimension":"provider","value":"openai"}'

request POST "$API/alerts/rules" '{"name": "Daily spike over 50% vs yesterday", "type": "cost_spike", "severity": "warning",
  "settings": {"percent": 50, "baseline": "day"}}' "${SESSION[@]}"
expect "cost_spike baseline day → 201" "$STATUS" "201"
SPIKE_DAY_ID=$(echo "$BODY" | jq -r '.data.rule.id')
expect "spike baseline day kept" "$(echo "$BODY" | jq -c '.data.rule.settings')" '{"percent":50,"min_daily_cost":1,"baseline":"day"}'

request GET "$API/alerts/rules" "" "${SESSION[@]}"
expect "list rules count" "$(echo "$BODY" | jq '.data.rules | length')" "4"
expect "list ordered by id" "$(echo "$BODY" | jq -c '[.data.rules[].id]')" "[$BUDGET_ID,$SPEND_ID,$SPIKE_ID,$SPIKE_DAY_ID]"

step "4. Validation"
request POST "$API/alerts/rules" '{"name": " ", "type": "spend_amount", "severity": "high", "settings": {"percent": 5}}' "${SESSION[@]}"
expect "struct tags first → 400" "$STATUS" "400"
expect "severity message" "$(echo "$BODY" | jq -c '.errors')" '[{"field":"Severity","message":"Severity must be one of: warning critical"}]'

request POST "$API/alerts/rules" '{"name": " ", "type": "spend_amount", "severity": "warning", "settings": {"percent": 5}}' "${SESSION[@]}"
expect "service checks → 400" "$STATUS" "400"
expect "all service errors at once" "$(echo "$BODY" | jq -c '[.errors[].message]')" \
  '["Name is required","Period is required for spend_amount rules","settings.amount is required for spend_amount rules","settings.percent must be empty for spend_amount rules"]'

request POST "$API/alerts/rules" '{"name": "x", "type": "forecast", "severity": "warning"}' "${SESSION[@]}"
expect "unknown type" "$(echo "$BODY" | jq -r '.errors[0].message')" "Type must be one of: budget_percent spend_amount cost_spike"

request POST "$API/alerts/rules" '{"name": "x", "type": "spend_amount", "severity": "warning", "period": "month",
  "settings": {"amount": 5, "dimension": "team", "value": "a"}}' "${SESSION[@]}"
expect "unknown dimension" "$(echo "$BODY" | jq -r '.errors[0].message')" "settings.dimension must be one of: feature model provider"

request POST "$API/alerts/rules" '{"name": "x", "type": "cost_spike", "severity": "warning", "period": "week", "settings": {"percent": 5}}' "${SESSION[@]}"
expect "spike period" "$(echo "$BODY" | jq -r '.errors[0].message')" "Period must be empty or day for cost_spike rules"

request POST "$API/alerts/rules" '{"name": "x", "type": "cost_spike", "severity": "warning", "settings": {"percent": 5, "baseline": "year"}}' "${SESSION[@]}"
expect "spike baseline" "$(echo "$BODY" | jq -c '.errors')" '[{"field":"settings.baseline","message":"settings.baseline must be one of: day week month"}]'

request POST "$API/alerts/rules" '{"name": "x", "type": "spend_amount", "severity": "warning", "period": "day", "settings": {"amount": 5, "baseline": "week"}}' "${SESSION[@]}"
expect "baseline on spend_amount" "$(echo "$BODY" | jq -r '.errors[0].message')" "settings.baseline must be empty for spend_amount rules"

request POST "$API/alerts/rules" '{"name": ' "${SESSION[@]}"
expect "malformed JSON → 400" "$STATUS" "400"
expect "malformed JSON message" "$(echo "$BODY" | jq -r '.error')" "Invalid request body"

request PUT "$API/alerts/rules/$BUDGET_ID" '{"name": "x", "type": "spend_amount", "severity": "warning", "period": "month", "settings": {"amount": 1}}' "${SESSION[@]}"
expect "type change → 400" "$(echo "$BODY" | jq -r '.errors[0].message')" "Type cannot be changed; create a new rule instead"

request PUT "$API/alerts/rules/abc" '{}' "${SESSION[@]}"
expect "bad id → 400" "$STATUS" "400"
expect "bad id message" "$(echo "$BODY" | jq -r '.error')" "Invalid ID"

request PUT "$API/alerts/rules/999999999" '{"name": "x", "type": "spend_amount", "severity": "warning", "period": "month", "settings": {"amount": 1}}' "${SESSION[@]}"
expect "update unknown rule → 404" "$STATUS" "404"
expect "update unknown message" "$(echo "$BODY" | jq -r '.error')" "Alert rule not found"

step "5. Update: rename, then disable"
request PUT "$API/alerts/rules/$SPEND_ID" '{"name": "Weekly spend over $600", "type": "spend_amount", "severity": "critical", "period": "week",
  "settings": {"amount": 600}}' "${SESSION[@]}"
expect "update → 200" "$STATUS" "200"
expect "updated name" "$(echo "$BODY" | jq -r '.data.rule.name')" "Weekly spend over \$600"
expect "updated amount" "$(echo "$BODY" | jq -r '.data.rule.settings.amount')" "600"

request PUT "$API/alerts/rules/$SPEND_ID" '{"name": "Weekly spend over $600", "type": "spend_amount", "severity": "critical", "period": "week",
  "enabled": false, "settings": {"amount": 600}}' "${SESSION[@]}"
expect "disable → 200" "$STATUS" "200"
expect "disabled" "$(echo "$BODY" | jq -r '.data.rule.enabled')" "false"

step "6. Usage events → aggregation → alert_evaluation job → alerts"
# Both rules exist before the spend does, and are not edited while waiting, so any alert
# that appears was created by the alert_evaluation job queued by the aggregation worker.
request POST "$API/alerts/rules" '{"name": "Monthly spend over $2", "type": "spend_amount", "severity": "critical", "period": "month",
  "settings": {"amount": 2}}' "${SESSION[@]}"
expect "limit rule → 201" "$STATUS" "201"
LIMIT_ID=$(echo "$BODY" | jq -r '.data.rule.id')
expect "limit rule quiet before spend" "$(echo "$BODY" | jq -r '.data.rule.has_open_alert')" "false"

request POST "$API/alerts/rules" '{"name": "Search over 50% of $4", "type": "budget_percent", "severity": "warning", "period": "month",
  "settings": {"budget_amount": 4, "percent": 50, "dimension": "feature", "value": "search"}}' "${SESSION[@]}"
expect "scoped budget rule → 201" "$STATUS" "201"
SCOPED_ID=$(echo "$BODY" | jq -r '.data.rule.id')
expect "scoped rule quiet before spend" "$(echo "$BODY" | jq -r '.data.rule.has_open_alert')" "false"

for i in 1 2; do
  request POST "$API/usage-events" "{
    \"event_id\": \"evt_alerts_${RUN}_spend_$i\", \"provider\": \"openai\", \"model\": \"gpt-4o\", \"cost\": 1.5,
    \"usage\": { \"prompt_tokens\": 1000, \"completion_tokens\": 200 },
    \"aggregators\": { \"feature\": { \"value\": \"search\" } }
  }" -H "Authorization: Bearer $API_KEY"
  expect "spend event $i → 202" "$STATUS" "202"
done

echo "waiting up to ${ALERT_WAIT_SECONDS}s for aggregation and alert evaluation..."
OPEN=0
WAITED=0
while [ "$WAITED" -lt "$ALERT_WAIT_SECONDS" ]; do
  request GET "$API/alerts?status=open" "" "${SESSION[@]}"
  OPEN=$(echo "$BODY" | jq '.data.alerts | length')
  [ "$OPEN" -ge 2 ] && break
  sleep 5
  WAITED=$((WAITED + 5))
done
echo "waited ${WAITED}s"
expect "both rules fired from real events" "$OPEN" "2"

LIMIT_ALERT=$(echo "$BODY" | jq -c --argjson r "$LIMIT_ID" '.data.alerts[] | select(.rule_id == $r)')
SCOPED_ALERT=$(echo "$BODY" | jq -c --argjson r "$SCOPED_ID" '.data.alerts[] | select(.rule_id == $r)')
LIMIT_ALERT_ID=$(echo "$LIMIT_ALERT" | jq -r '.id')
SCOPED_ALERT_ID=$(echo "$SCOPED_ALERT" | jq -r '.id')
expect "limit alert message" "$(echo "$LIMIT_ALERT" | jq -r '.message')" "Spent \$3.00 this month, over the \$2.00 limit."
expect "limit alert severity" "$(echo "$LIMIT_ALERT" | jq -r '.severity')" "critical"
expect "limit alert period_start" "$(echo "$LIMIT_ALERT" | jq -r '.period_start')" "$(date -u +%Y-%m-01)"
expect "scoped alert message" "$(echo "$SCOPED_ALERT" | jq -r '.message')" "Spent \$3.00 of \$4.00 monthly budget (75%). Scope: feature = search."
expect "scoped alert threshold" "$(echo "$SCOPED_ALERT" | jq -r '.threshold_value')" "2"

request GET "$API/dashboard/aggregators/feature/values" "" "${SESSION[@]}"
expect "dimension values → 200" "$STATUS" "200"
expect "feature values from aggregated events" "$(echo "$BODY" | jq -c '.data.values')" '["search"]'
request GET "$API/dashboard/aggregators/nope/values" "" "${SESSION[@]}"
expect "unknown dimension values → 404" "$STATUS" "404"
expect "unknown dimension message" "$(echo "$BODY" | jq -r '.error')" "Dimension not found"

if sql "SELECT 1" >/dev/null 2>&1; then
  expect "alert_evaluation job completed for this customer" \
    "$(sql "SELECT count(*) > 0 FROM river_job WHERE kind = 'alert_evaluation' AND state = 'completed' AND (args->>'customer_id')::bigint = $CUSTOMER_ID")" "t"
else
  echo "cannot reach $DB_CONTAINER: skipping the river_job check"
fi

request GET "$API/alerts/summary" "" "${SESSION[@]}"
expect "summary open_count" "$(echo "$BODY" | jq -r '.data.open_count')" "2"
expect "summary open_critical_count" "$(echo "$BODY" | jq -r '.data.open_critical_count')" "1"
expect "summary triggered_this_month" "$(echo "$BODY" | jq -r '.data.triggered_this_month')" "2"

step "6b. Raising the budget clears the scoped alert"
request PUT "$API/alerts/rules/$SCOPED_ID" '{"name": "Search over 50% of $1000", "type": "budget_percent", "severity": "warning", "period": "month",
  "settings": {"budget_amount": 1000, "percent": 50, "dimension": "feature", "value": "search"}}' "${SESSION[@]}"
expect "raise budget → 200" "$STATUS" "200"
expect "scoped rule no longer open" "$(echo "$BODY" | jq -r '.data.rule.has_open_alert')" "false"
request GET "$API/alerts?status=resolved" "" "${SESSION[@]}"
expect "scoped alert resolved as condition_cleared" \
  "$(echo "$BODY" | jq -r --argjson a "$SCOPED_ALERT_ID" '.data.alerts[] | select(.id == $a) | .resolved_reason')" "condition_cleared"

step "6c. Resolve the limit alert by hand"
request POST "$API/alerts/$LIMIT_ALERT_ID/resolve" "" "${SESSION[@]}"
expect "resolve → 200" "$STATUS" "200"
expect "resolved status" "$(echo "$BODY" | jq -r '.data.alert.status')" "resolved"
expect "resolved reason" "$(echo "$BODY" | jq -r '.data.alert.resolved_reason')" "manual"
request POST "$API/alerts/$LIMIT_ALERT_ID/resolve" "" "${SESSION[@]}"
expect "resolve again → 409" "$STATUS" "409"
expect "resolve again message" "$(echo "$BODY" | jq -r '.error')" "Alert is already resolved"

request PUT "$API/alerts/rules/$LIMIT_ID" '{"name": "Monthly spend over $2", "type": "spend_amount", "severity": "critical", "period": "month",
  "settings": {"amount": 2}}' "${SESSION[@]}"
expect "still over after edit, but quiet until next month" "$(echo "$BODY" | jq -r '.data.rule.has_open_alert')" "false"

request GET "$API/alerts?status=resolved&limit=1" "" "${SESSION[@]}"
expect "resolved page size" "$(echo "$BODY" | jq '.data.alerts | length')" "1"
expect "newest first, full page has a cursor" "$(echo "$BODY" | jq -r '.data.next_cursor')" "$SCOPED_ALERT_ID"
request GET "$API/alerts?status=resolved&limit=1&before_id=$SCOPED_ALERT_ID" "" "${SESSION[@]}"
expect "second page is the limit alert" "$(echo "$BODY" | jq -r '.data.alerts[0].id')" "$LIMIT_ALERT_ID"
request GET "$API/alerts?status=resolved&limit=1&before_id=$LIMIT_ALERT_ID" "" "${SESSION[@]}"
expect "last page empty" "$(echo "$BODY" | jq -c '.data')" '{"alerts":[],"next_cursor":null}'

step "7. Alerts list, summary and resolve errors"
request GET "$API/alerts?status=open" "" "${SESSION[@]}"
expect "list open → 200" "$STATUS" "200"
request GET "$API/alerts?status=closed&limit=0&before_id=-1" "" "${SESSION[@]}"
expect "bad query → 400" "$STATUS" "400"
expect "query errors" "$(echo "$BODY" | jq -c '[.errors[].field]')" '["status","limit","before_id"]'

request GET "$API/alerts/summary" "" "${SESSION[@]}"
expect "summary → 200" "$STATUS" "200"
expect "summary keys" "$(echo "$BODY" | jq -c '.data | keys')" '["enabled_rule_count","open_count","open_critical_count","rule_count","triggered_this_month"]'
expect "summary disabled rule not counted as enabled" \
  "$(echo "$BODY" | jq -r '.data.rule_count - .data.enabled_rule_count')" "1"

request POST "$API/alerts/999999999/resolve" "" "${SESSION[@]}"
expect "resolve unknown → 404" "$STATUS" "404"
expect "resolve unknown message" "$(echo "$BODY" | jq -r '.error')" "Alert not found"
request POST "$API/alerts/0/resolve" "" "${SESSION[@]}"
expect "resolve id 0 → 400" "$STATUS" "400"

step "8. Delete"
request DELETE "$API/alerts/rules/$BUDGET_ID" "" "${SESSION[@]}"
expect "delete → 204" "$STATUS" "204"
request DELETE "$API/alerts/rules/$BUDGET_ID" "" "${SESSION[@]}"
expect "delete again → 404" "$STATUS" "404"
expect "delete again message" "$(echo "$BODY" | jq -r '.error')" "Alert rule not found"

echo ""
echo "=========================================="
echo -e "  ${GREEN}passed: $PASS${NC}  ${RED}failed: $FAIL${NC}"
echo "=========================================="
[ "$FAIL" -eq 0 ]
