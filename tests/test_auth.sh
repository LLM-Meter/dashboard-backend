#!/bin/bash
#
# End-to-end checks for email/password auth, session vs API-key scoping,
# and API key create/rotate.
#
# Prerequisites:
#   docker compose -f docker-compose.dev.yml down -v      # fresh DB with the demo seed
#   make dev-docker
#   ./tests/test_auth.sh
#
# Env overrides: BASE_URL.
# Requires: curl, jq.

set -u

BASE_URL="${BASE_URL:-http://localhost:8080}"
API="$BASE_URL/api/v1"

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

# request <method> <url> <body> [extra curl args...] → sets STATUS and BODY
request() {
  local method=$1 url=$2 body=$3
  shift 3
  local out
  out=$(curl -s -w '\n%{http_code}' -X "$method" "$url" -H "Content-Type: application/json" "$@" ${body:+-d "$body"})
  STATUS=$(echo "$out" | tail -n1)
  BODY=$(echo "$out" | sed '$d')
}

bearer() { echo "Authorization: Bearer $1"; }

RUN=$(date +%s)
EMAIL="auth-$RUN@example.com"
PASSWORD="correct-horse-battery"

step "1. Register"
request POST "$API/auth/register" "{\"name\": \"Auth Test\", \"email\": \"$EMAIL\", \"password\": \"short\"}"
expect "password under 8 chars rejected" "$STATUS" "400"
request POST "$API/auth/register" "{\"name\": \"Auth Test\", \"email\": \"$EMAIL\", \"password\": \"$PASSWORD\"}"
expect "register status" "$STATUS" "201"
expect "register returns a token" "$(echo "$BODY" | jq -r '.data.token | length > 20')" "true"
expect "new account has no API key" "$(echo "$BODY" | jq -r '.data.customer.api_key')" "null"
request POST "$API/auth/register" "{\"name\": \"Auth Test\", \"email\": \"AUTH-$RUN@Example.com\", \"password\": \"$PASSWORD\"}"
expect "same email in another case → 409" "$STATUS" "409"

step "2. Login"
request POST "$API/auth/login" "{\"email\": \"$EMAIL\", \"password\": \"wrong-password\"}"
expect "wrong password → 401" "$STATUS" "401"
request POST "$API/auth/login" "{\"email\": \"nobody-$RUN@example.com\", \"password\": \"$PASSWORD\"}"
expect "unknown email → 401" "$STATUS" "401"
request POST "$API/auth/login" "{\"email\": \"  $(echo "$EMAIL" | tr '[:lower:]' '[:upper:]')  \", \"password\": \"$PASSWORD\"}"
expect "login status (email case-insensitive)" "$STATUS" "200"
TOKEN=$(echo "$BODY" | jq -r '.data.token')

step "3. Session scope"
request GET "$API/customers/me" "" -H "$(bearer "$TOKEN")"
expect "me with session" "$STATUS" "200"
expect "me email" "$(echo "$BODY" | jq -r '.data.email')" "$EMAIL"
request GET "$API/dashboard/aggregators" "" -H "$(bearer "$TOKEN")"
expect "dashboard with session" "$STATUS" "200"
request POST "$API/usage-events" "{}" -H "$(bearer "$TOKEN")"
expect "usage-events rejects a session token" "$STATUS" "401"
request GET "$API/dashboard/aggregators" "" -H "$(bearer "${TOKEN}x")"
expect "tampered token → 401" "$STATUS" "401"
request GET "$API/dashboard/aggregators" ""
expect "no token → 401" "$STATUS" "401"

step "4. API key create / rotate"
request POST "$API/customers/me/api-key/rotate" "" -H "$(bearer "$TOKEN")"
expect "rotate before create → 404" "$STATUS" "404"
request POST "$API/customers/me/api-key" "" -H "$(bearer "$TOKEN")"
expect "create status" "$STATUS" "201"
KEY1=$(echo "$BODY" | jq -r '.data.api_key')
PREFIX1=$(echo "$BODY" | jq -r '.data.prefix')
expect "prefix is the key's first 12 chars" "$PREFIX1" "${KEY1:0:12}"
request POST "$API/customers/me/api-key" "" -H "$(bearer "$TOKEN")"
expect "create twice → 409" "$STATUS" "409"
request GET "$API/customers/me" "" -H "$(bearer "$TOKEN")"
expect "me shows key prefix" "$(echo "$BODY" | jq -r '.data.api_key.prefix')" "$PREFIX1"
expect "me never shows the full key" "$(echo "$BODY" | grep -c "$KEY1")" "0"

request POST "$API/usage-events" "{}" -H "$(bearer "$KEY1")"
expect "usage-events accepts the API key (body invalid → 400, not 401)" "$STATUS" "400"
request GET "$API/dashboard/aggregators" "" -H "$(bearer "$KEY1")"
expect "dashboard rejects an API key" "$STATUS" "401"

request POST "$API/customers/me/api-key/rotate" "" -H "$(bearer "$TOKEN")"
expect "rotate status" "$STATUS" "200"
KEY2=$(echo "$BODY" | jq -r '.data.api_key')
[ "$KEY1" != "$KEY2" ] && pass "rotation issues a new key" || fail "rotation returned the old key"
request POST "$API/usage-events" "{}" -H "$(bearer "$KEY1")"
expect "old key stops working" "$STATUS" "401"
request POST "$API/usage-events" "{}" -H "$(bearer "$KEY2")"
expect "new key works" "$STATUS" "400"

step "5. Seeded demo account"
request POST "$API/auth/login" '{"email": "demo@llm-meter.dev", "password": "demo-password"}'
expect "demo login" "$STATUS" "200"
expect "demo key prefix" "$(echo "$BODY" | jq -r '.data.customer.api_key.prefix')" "llm_demo_key"

echo -e "\n${GREEN}$PASS passed${NC}, ${RED}$FAIL failed${NC}"
[ "$FAIL" -eq 0 ]
