#!/bin/bash
#
# End-to-end checks for accurate pricing, batch ingestion, unpriced models,
# the ingestion-time aggregation watermark and the admin pricing API.
#
# Prerequisites:
#   docker compose -f docker-compose.dev.yml down -v      # fresh DB (drops postgres_data_dev)
#   ADMIN_API_KEY=dev-admin-key make dev-docker           # or leave ADMIN_API_KEY unset, see below
#   ./tests/test_pricing.sh
#
# The admin checks depend on how the server was started:
#   - ADMIN_API_KEY unset on the server and here → only verifies the admin API answers 404.
#   - ADMIN_API_KEY set on the server and exported here with the same value → full admin checks.
#
# Env overrides: BASE_URL, DB_CONTAINER, ADMIN_API_KEY, AGG_WAIT_SECONDS.
# Requires: curl, jq, docker (for DB assertions).

set -u

BASE_URL="${BASE_URL:-http://localhost:8080}"
API="$BASE_URL/api/v1"
DB_CONTAINER="${DB_CONTAINER:-llm-meter-db-dev}"
ADMIN_API_KEY="${ADMIN_API_KEY:-}"
# Events are aggregated once they are >30s old, on the next job run (JOB_CREATOR_INTERVAL_MINUTES=1 in dev).
AGG_WAIT_SECONDS="${AGG_WAIT_SECONDS:-100}"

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

iso_utc() { date -u -v"$1" +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || date -u -d "$2" +%Y-%m-%dT%H:%M:%SZ; }
day_utc() { date -u -v"$1" +%Y-%m-%d 2>/dev/null || date -u -d "$2" +%Y-%m-%d; }

NOW_TS=$(date -u +%Y-%m-%dT%H:%M:%SZ)
TODAY=$(date -u +%Y-%m-%d)
TWO_DAYS_AGO_TS=$(iso_utc -2d "2 days ago")
TWO_DAYS_AGO=$(day_utc -2d "2 days ago")
TOMORROW_TS=$(date -u -v+1d +%Y-%m-%dT00:00:00Z 2>/dev/null || date -u -d "tomorrow" +%Y-%m-%dT00:00:00Z)
RUN=$(date +%s)

step "1. Register a customer and create its API key"
request POST "$API/auth/register" "{\"name\": \"Pricing Test $RUN\", \"email\": \"pricing-$RUN@example.com\", \"password\": \"pricing-test-password\"}"
expect "register status" "$STATUS" "201"
SESSION_TOKEN=$(echo "$BODY" | jq -r '.data.token')
CUSTOMER_ID=$(echo "$BODY" | jq -r '.data.customer.id')
SESSION=(-H "Authorization: Bearer $SESSION_TOKEN")
request POST "$API/customers/me/api-key" "" "${SESSION[@]}"
expect "create api key status" "$STATUS" "201"
API_KEY=$(echo "$BODY" | jq -r '.data.api_key')
AUTH=(-H "Authorization: Bearer $API_KEY")
echo "customer_id=$CUSTOMER_ID"

ANTHROPIC_EVENT=$(cat <<EOF
{
  "event_id": "evt_anthropic_$RUN",
  "timestamp": "$NOW_TS",
  "provider": "anthropic",
  "model": "claude-sonnet-4-5-20250929",
  "usage": {
    "input_tokens": 1200,
    "cache_creation_input_tokens": 2000,
    "cache_read_input_tokens": 8000,
    "output_tokens": 450
  },
  "aggregators": { "feature": { "value": "chat" } }
}
EOF
)

step "2. Anthropic event with prompt caching is priced with cache rates"
request POST "$API/usage-events" "$ANTHROPIC_EVENT" "${AUTH[@]}"
expect "status code" "$STATUS" "202"
expect "status" "$(echo "$BODY" | jq -r '.data.status')" "accepted"
expect "cost" "$(echo "$BODY" | jq -r '.data.cost')" "0.02025"
expect "cost_source" "$(echo "$BODY" | jq -r '.data.cost_source')" "computed"
expect "priced_model" "$(echo "$BODY" | jq -r '.data.priced_model')" "claude-sonnet-4-5"

step "3. Same event again is a duplicate"
request POST "$API/usage-events" "$ANTHROPIC_EVENT" "${AUTH[@]}"
expect "status code" "$STATUS" "202"
expect "status" "$(echo "$BODY" | jq -r '.data.status')" "duplicate"
expect "cost" "$(echo "$BODY" | jq -r '.data.cost')" "0.02025"
expect "rows stored" "$(sql "SELECT COUNT(*) FROM llm_meter.usage_events WHERE customer_id = $CUSTOMER_ID AND event_id = 'evt_anthropic_$RUN'")" "1"

step "4. Unknown model is stored unpriced"
request POST "$API/usage-events" "{
  \"event_id\": \"evt_unpriced_$RUN\",
  \"provider\": \"openai\",
  \"model\": \"brand-new-model\",
  \"usage\": { \"prompt_tokens\": 100, \"completion_tokens\": 20 }
}" "${AUTH[@]}"
expect "status code" "$STATUS" "202"
expect "cost" "$(echo "$BODY" | jq -r '.data.cost')" "0"
expect "cost_source" "$(echo "$BODY" | jq -r '.data.cost_source')" "unpriced"
expect "priced_model" "$(echo "$BODY" | jq -r '.data.priced_model')" "null"

step "5. Batch with one invalid event"
request POST "$API/usage-events/batch" "{
  \"events\": [
    { \"event_id\": \"evt_batch_a_$RUN\", \"provider\": \"openai\", \"model\": \"gpt-4o-2024-08-06\",
      \"usage\": { \"prompt_tokens\": 10000, \"completion_tokens\": 500,
                   \"prompt_tokens_details\": { \"cached_tokens\": 8000 } },
      \"aggregators\": { \"feature\": { \"value\": \"search\" } } },
    { \"event_id\": \"evt_batch_b_$RUN\", \"provider\": \"openai\", \"model\": \"gpt-4o\",
      \"usage\": { \"prompt_tokens\": 100, \"prompt_tokens_details\": { \"cached_tokens\": 200 } } },
    { \"event_id\": \"evt_batch_c_$RUN\", \"provider\": \"google\", \"model\": \"gemini-2.5-flash\",
      \"usage\": { \"promptTokenCount\": 5000, \"cachedContentTokenCount\": 4000,
                   \"candidatesTokenCount\": 300, \"thoughtsTokenCount\": 200 } }
  ]
}" "${AUTH[@]}"
expect "status code" "$STATUS" "200"
expect "accepted" "$(echo "$BODY" | jq -r '.data.accepted')" "2"
expect "rejected" "$(echo "$BODY" | jq -r '.data.rejected')" "1"
expect "results length" "$(echo "$BODY" | jq -r '.data.results | length')" "3"
expect "gpt-4o snapshot cost" "$(echo "$BODY" | jq -r '.data.results[0].cost')" "0.02"
expect "gpt-4o snapshot priced_model" "$(echo "$BODY" | jq -r '.data.results[0].priced_model')" "gpt-4o"
expect "invalid event error" "$(echo "$BODY" | jq -r '.data.results[1].errors[0].message')" "cached tokens exceed prompt tokens"
# (1000*0.30 + 4000*0.03 + 500*2.50) / 1e6
expect "gemini cost" "$(echo "$BODY" | jq -r '.data.results[2].cost')" "0.00167"

request POST "$API/usage-events/batch" '{"events": []}' "${AUTH[@]}"
expect "empty batch status" "$STATUS" "400"

step "6. Unpriced models endpoint"
request GET "$API/dashboard/unpriced-models?start_date=$TODAY&end_date=$TODAY" "" "${SESSION[@]}"
expect "status code" "$STATUS" "200"
expect "unpriced model" "$(echo "$BODY" | jq -r '.data.unpriced_models[0].model')" "brand-new-model"
expect "unpriced count" "$(echo "$BODY" | jq -r '.data.unpriced_models[0].event_count')" "1"

step "7. Aggregation (waiting ${AGG_WAIT_SECONDS}s)"
sleep "$AGG_WAIT_SECONDS"
agg() {
  sql "SELECT COALESCE(SUM(cost), 0)::float8 || '|' || COALESCE(SUM(cached_input_tokens), 0) || '|' || COALESCE(SUM(event_count), 0)
       FROM llm_meter.daily_cost_aggregations
       WHERE customer_id = $CUSTOMER_ID AND date = '$1' AND aggregator_name = '$2' AND aggregator_value = '$3'"
}
expect "provider anthropic (cost|cached|events)" "$(agg "$TODAY" provider anthropic)" "0.02025|8000|1"
expect "provider openai" "$(agg "$TODAY" provider openai)" "0.02|8000|2"
expect "model gpt-4o" "$(agg "$TODAY" model gpt-4o)" "0.02|8000|1"
expect "model brand-new-model" "$(agg "$TODAY" model brand-new-model)" "0|0|1"
expect "feature chat" "$(agg "$TODAY" feature chat)" "0.02025|8000|1"
expect "feature search" "$(agg "$TODAY" feature search)" "0.02|8000|1"

step "8. Late event (timestamp 2 days ago) is still aggregated"
request POST "$API/usage-events" "{
  \"event_id\": \"evt_late_$RUN\",
  \"timestamp\": \"$TWO_DAYS_AGO_TS\",
  \"provider\": \"openai\",
  \"model\": \"gpt-4o-mini\",
  \"usage\": { \"prompt_tokens\": 1000000, \"completion_tokens\": 0 }
}" "${AUTH[@]}"
expect "status code" "$STATUS" "202"
echo "waiting ${AGG_WAIT_SECONDS}s"
sleep "$AGG_WAIT_SECONDS"
expect "model gpt-4o-mini on $TWO_DAYS_AGO" "$(agg "$TWO_DAYS_AGO" model gpt-4o-mini)" "0.15|0|1"

step "9. Admin pricing API"
request GET "$API/admin/llm-models" ""
if [ -z "$ADMIN_API_KEY" ]; then
  expect "admin disabled → 404" "$STATUS" "404"
  echo "ADMIN_API_KEY not set: skipping the rest of the admin checks and step 10."
else
  expect "missing key → 401" "$STATUS" "401"
  request GET "$API/admin/llm-models" "" -H "X-Admin-Key: wrong-key"
  expect "wrong key → 401" "$STATUS" "401"

  ADMIN=(-H "X-Admin-Key: $ADMIN_API_KEY")
  request POST "$API/admin/llm-models" "{
    \"provider\": \"openai\", \"model\": \"gpt-4o\",
    \"input_cost_per_1m\": 2.0, \"output_cost_per_1m\": 8.0, \"cached_input_cost_per_1m\": 1.0,
    \"effective_from\": \"$TOMORROW_TS\"
  }" "${ADMIN[@]}"
  expect "create version → 201" "$STATUS" "201"
  expect "display name copied" "$(echo "$BODY" | jq -r '.data.model_display_name')" "GPT-4o"

  request GET "$API/admin/llm-models?include_history=true" "" "${ADMIN[@]}"
  expect "history status" "$STATUS" "200"
  expect "versions of gpt-4o" "$(echo "$BODY" | jq '[.data.llm_models[] | select(.provider == "openai" and .model == "gpt-4o")] | length')" "2"
  expect "old version closed at new effective_from" \
    "$(echo "$BODY" | jq -r '[.data.llm_models[] | select(.provider == "openai" and .model == "gpt-4o" and .effective_to != null)][0].effective_to')" \
    "$TOMORROW_TS"

  request POST "$API/admin/llm-models" "{
    \"provider\": \"openai\", \"model\": \"gpt-4o\",
    \"input_cost_per_1m\": 2.0, \"output_cost_per_1m\": 8.0,
    \"effective_from\": \"2025-06-01T00:00:00Z\"
  }" "${ADMIN[@]}"
  expect "earlier effective_from → 409" "$STATUS" "409"

  request PATCH "$API/admin/llm-models" "{\"provider\": \"openai\", \"model\": \"does-not-exist\", \"input_cost_per_1m\": 1}" "${ADMIN[@]}"
  expect "patch unknown model → 404" "$STATUS" "404"

  step "10. Provider card does not double gpt-4o after a second price version"
  request POST "$API/dashboard/widgets" "{
    \"kind\": \"overview_card\", \"type\": \"provider\", \"name\": \"OpenAI spend\",
    \"settings\": { \"provider\": \"openai\" }
  }" "${SESSION[@]}"
  expect "create widget → 201" "$STATUS" "201"
  WIDGET_ID=$(echo "$BODY" | jq -r '.data.widget.id')

  request GET "$API/dashboard/widgets/$WIDGET_ID/data?start_date=$TODAY&end_date=$TODAY" "" "${SESSION[@]}"
  expect "status code" "$STATUS" "200"
  echo "$BODY" | jq -c '.data'
  expect "gpt-4o model cost" \
    "$(echo "$BODY" | jq -r '.data.model_breakdown[] | select(.model_name == "gpt-4o") | .total_cost')" "0.02"

  request DELETE "$API/dashboard/widgets/$WIDGET_ID" "" "${SESSION[@]}"
  expect "delete widget → 204" "$STATUS" "204"
  request GET "$API/dashboard/widgets/$WIDGET_ID/data?start_date=$TODAY&end_date=$TODAY" "" "${SESSION[@]}"
  expect "deleted widget data → 404" "$STATUS" "404"
fi

echo ""
echo "=========================================="
echo -e "  ${GREEN}passed: $PASS${NC}  ${RED}failed: $FAIL${NC}"
echo "=========================================="
[ "$FAIL" -eq 0 ]
