#!/bin/bash
#
# End-to-end checks for cost alerts: alert rule CRUD and validation, firing on create,
# listing and resolving alerts, the summary, and disabling/deleting rules.
#
# Prerequisites:
#   make migrate                 # alert_rules / alerts tables
#   make dev                     # or any running server
#   ./tests/test_alerts.sh
#
# Rules are evaluated synchronously on create/update, so no aggregation wait is needed:
# the script seeds today's spend straight into daily_cost_aggregations via psql.
# Without docker access to the DB, the firing/resolving checks (step 6) are skipped.
#
# Env overrides: BASE_URL, DB_CONTAINER.
# Requires: curl, jq, docker (for seeding spend).

set -u

BASE_URL="${BASE_URL:-http://localhost:8080}"
API="$BASE_URL/api/v1"
DB_CONTAINER="${DB_CONTAINER:-llm-meter-db-dev}"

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

TODAY=$(date -u +%Y-%m-%d)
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
expect "spike settings normalized" "$(echo "$BODY" | jq -c '.data.rule.settings')" '{"percent":35,"min_daily_cost":1,"dimension":"provider","value":"openai"}'

request GET "$API/alerts/rules" "" "${SESSION[@]}"
expect "list rules count" "$(echo "$BODY" | jq '.data.rules | length')" "3"
expect "list ordered by id" "$(echo "$BODY" | jq -c '[.data.rules[].id]')" "[$BUDGET_ID,$SPEND_ID,$SPIKE_ID]"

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

step "6. A low limit fires on create; resolve it"
if sql "SELECT 1" >/dev/null 2>&1; then
  sql "INSERT INTO llm_meter.daily_cost_aggregations (customer_id, date, aggregator_name, aggregator_value, cost)
       VALUES ($CUSTOMER_ID, '$TODAY', 'provider', 'openai', 5)
       ON CONFLICT (customer_id, date, aggregator_name, aggregator_value) DO UPDATE SET cost = 5" >/dev/null
  request POST "$API/alerts/rules" '{"name": "Monthly spend over $1", "type": "spend_amount", "severity": "critical", "period": "month",
    "settings": {"amount": 1}}' "${SESSION[@]}"
  expect "low limit → 201" "$STATUS" "201"
  LOW_ID=$(echo "$BODY" | jq -r '.data.rule.id')
  expect "fired on create" "$(echo "$BODY" | jq -r '.data.rule.has_open_alert')" "true"

  request GET "$API/alerts?status=open" "" "${SESSION[@]}"
  expect "open alerts" "$(echo "$BODY" | jq '.data.alerts | length')" "1"
  ALERT_ID=$(echo "$BODY" | jq -r '.data.alerts[0].id')
  expect "alert rule_id" "$(echo "$BODY" | jq -r '.data.alerts[0].rule_id')" "$LOW_ID"
  expect "alert message" "$(echo "$BODY" | jq -r '.data.alerts[0].message')" "Spent \$5.00 this month, over the \$1.00 limit."
  expect "alert period_start" "$(echo "$BODY" | jq -r '.data.alerts[0].period_start')" "$(date -u +%Y-%m-01)"
  expect "alert severity" "$(echo "$BODY" | jq -r '.data.alerts[0].severity')" "critical"

  request GET "$API/alerts/summary" "" "${SESSION[@]}"
  expect "summary open_count" "$(echo "$BODY" | jq -r '.data.open_count')" "1"
  expect "summary open_critical_count" "$(echo "$BODY" | jq -r '.data.open_critical_count')" "1"

  request POST "$API/alerts/$ALERT_ID/resolve" "" "${SESSION[@]}"
  expect "resolve → 200" "$STATUS" "200"
  expect "resolved status" "$(echo "$BODY" | jq -r '.data.alert.status')" "resolved"
  expect "resolved reason" "$(echo "$BODY" | jq -r '.data.alert.resolved_reason')" "manual"
  request POST "$API/alerts/$ALERT_ID/resolve" "" "${SESSION[@]}"
  expect "resolve again → 409" "$STATUS" "409"
  expect "resolve again message" "$(echo "$BODY" | jq -r '.error')" "Alert is already resolved"

  request PUT "$API/alerts/rules/$LOW_ID" '{"name": "Monthly spend over $1", "type": "spend_amount", "severity": "critical", "period": "month",
    "settings": {"amount": 1}}' "${SESSION[@]}"
  expect "still over after edit, but quiet until next month" "$(echo "$BODY" | jq -r '.data.rule.has_open_alert')" "false"

  request GET "$API/alerts?status=resolved&limit=1" "" "${SESSION[@]}"
  expect "resolved page size" "$(echo "$BODY" | jq '.data.alerts | length')" "1"
  expect "full page has a cursor" "$(echo "$BODY" | jq -r '.data.next_cursor')" "$ALERT_ID"
  request GET "$API/alerts?status=resolved&limit=1&before_id=$ALERT_ID" "" "${SESSION[@]}"
  expect "next page empty" "$(echo "$BODY" | jq -c '.data')" '{"alerts":[],"next_cursor":null}'
else
  echo "cannot reach $DB_CONTAINER: skipping the firing checks"
fi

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
