#!/bin/bash

set -e

BASE_URL="http://localhost:8080"
GREEN='\033[0;32m'
BLUE='\033[0;34m'
YELLOW='\033[1;33m'
NC='\033[0m'

echo "=========================================="
echo "  LLM Meter Aggregation System Test"
echo "=========================================="
echo ""

echo -e "${BLUE}Step 1: Register Test Customer${NC}"
CUSTOMER_RESPONSE=$(curl -s -X POST "$BASE_URL/api/v1/customers/register" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Aggregation Test Corp",
    "email": "agg-test@example.com",
    "phone": "555-TEST",
    "city": "San Francisco",
    "state": "CA",
    "country": "USA"
  }')

API_KEY=$(echo "$CUSTOMER_RESPONSE" | grep -o '"api_key":"[^"]*"' | cut -d'"' -f4)
CUSTOMER_ID=$(echo "$CUSTOMER_RESPONSE" | grep -o '"id":[0-9]*' | head -1 | cut -d':' -f2)

echo "Customer ID: $CUSTOMER_ID"
echo "API Key: $API_KEY"
echo ""

echo -e "${BLUE}Step 2: Check Initial State of Tables${NC}"
echo "Checking usage_events table..."
docker exec llm-meter-db psql -U postgres -d llm_meter -c "SELECT COUNT(*) as usage_events_count FROM usage_events WHERE customer_id = $CUSTOMER_ID;"
echo ""

echo "Checking daily_cost_aggregations table..."
docker exec llm-meter-db psql -U postgres -d llm_meter -c "SELECT COUNT(*) as aggregations_count FROM daily_cost_aggregations WHERE customer_id = $CUSTOMER_ID;"
echo ""

echo "Checking aggregation_watermark table..."
docker exec llm-meter-db psql -U postgres -d llm_meter -c "SELECT * FROM aggregation_watermark WHERE customer_id = $CUSTOMER_ID;"
echo ""

echo -e "${BLUE}Step 3: Create Test Usage Events${NC}"
echo ""

echo -e "${YELLOW}Test Case 1: Single event with multiple aggregators${NC}"
curl -s -X POST "$BASE_URL/api/v1/usage-events" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-4",
    "provider_id": "openai",
    "input_tokens": 1000,
    "output_tokens": 500,
    "cost": 0.15,
    "currency": "USD",
    "aggregators": {
      "team": "engineering",
      "project": "llm-meter",
      "environment": "production"
    }
  }' | grep -o '"id":[0-9]*' | head -1
echo " - Created event with 3 aggregators (team, project, environment)"
echo ""

echo -e "${YELLOW}Test Case 2: Multiple events for same aggregator${NC}"
for i in {1..3}; do
  curl -s -X POST "$BASE_URL/api/v1/usage-events" \
    -H "Authorization: Bearer $API_KEY" \
    -H "Content-Type: application/json" \
    -d '{
      "model": "gpt-3.5-turbo",
      "provider_id": "openai",
      "input_tokens": 500,
      "output_tokens": 250,
      "cost": 0.05,
      "currency": "USD",
      "aggregators": {
        "team": "engineering",
        "service": "api"
      }
    }' > /dev/null
  echo " - Created event $i/3 (team=engineering, service=api)"
done
echo ""

echo -e "${YELLOW}Test Case 3: Events with different costs for ranking${NC}"
curl -s -X POST "$BASE_URL/api/v1/usage-events" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-4",
    "provider_id": "openai",
    "input_tokens": 5000,
    "output_tokens": 2500,
    "cost": 0.75,
    "currency": "USD",
    "aggregators": {
      "team": "data-science",
      "project": "ml-training"
    }
  }' > /dev/null
echo " - Created high-cost event (cost=0.75)"

curl -s -X POST "$BASE_URL/api/v1/usage-events" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-3.5-turbo",
    "provider_id": "openai",
    "input_tokens": 200,
    "output_tokens": 100,
    "cost": 0.01,
    "currency": "USD",
    "aggregators": {
      "team": "support",
      "project": "chatbot"
    }
  }' > /dev/null
echo " - Created low-cost event (cost=0.01)"
echo ""

echo -e "${YELLOW}Test Case 4: Events with overlapping aggregators${NC}"
curl -s -X POST "$BASE_URL/api/v1/usage-events" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-4",
    "provider_id": "openai",
    "input_tokens": 2000,
    "output_tokens": 1000,
    "cost": 0.30,
    "currency": "USD",
    "aggregators": {
      "team": "engineering",
      "project": "dashboard",
      "environment": "staging"
    }
  }' > /dev/null
echo " - Created event (team=engineering, project=dashboard, environment=staging)"
echo ""

echo -e "${BLUE}Step 4: State BEFORE Aggregation${NC}"
echo ""
echo "Usage Events for Customer $CUSTOMER_ID:"
docker exec llm-meter-db psql -U postgres -d llm_meter -c "
SELECT id, model, cost, aggregators, timestamp 
FROM usage_events 
WHERE customer_id = $CUSTOMER_ID 
ORDER BY id;
"
echo ""

echo "Total events created:"
docker exec llm-meter-db psql -U postgres -d llm_meter -c "
SELECT COUNT(*) as total_events, 
       SUM(cost) as total_cost,
       SUM(input_tokens) as total_input_tokens,
       SUM(output_tokens) as total_output_tokens
FROM usage_events 
WHERE customer_id = $CUSTOMER_ID;
"
echo ""

echo "Aggregators breakdown (what we expect to aggregate):"
docker exec llm-meter-db psql -U postgres -d llm_meter -c "
SELECT 
    agg.key as aggregator_name,
    agg.value as aggregator_value,
    COUNT(*) as event_count,
    SUM(e.cost) as total_cost
FROM usage_events e
CROSS JOIN LATERAL jsonb_each_text(e.aggregators) AS agg(key, value)
WHERE e.customer_id = $CUSTOMER_ID
GROUP BY agg.key, agg.value
ORDER BY aggregator_name, total_cost DESC;
"
echo ""

echo "Current watermark state:"
docker exec llm-meter-db psql -U postgres -d llm_meter -c "
SELECT * FROM aggregation_watermark 
WHERE customer_id = $CUSTOMER_ID 
ORDER BY aggregator_name, aggregator_name;
"
echo ""

echo -e "${BLUE}Step 5: Wait for Aggregation Job (60 seconds)${NC}"
echo "Aggregation jobs run every 1 minute..."
for i in {60..1}; do
  echo -ne "\rWaiting... $i seconds remaining  "
  sleep 1
done
echo ""
echo ""

echo -e "${BLUE}Step 6: State AFTER Aggregation${NC}"
echo ""
echo "Daily Cost Aggregations for Customer $CUSTOMER_ID:"
docker exec llm-meter-db psql -U postgres -d llm_meter -c "
SELECT 
    date,
    aggregator_name,
    aggregator_value,
    cost,
    input_tokens,
    output_tokens,
    created_at,
    updated_at
FROM daily_cost_aggregations 
WHERE customer_id = $CUSTOMER_ID 
ORDER BY aggregator_name, aggregator_value, date;
"
echo ""

echo "Aggregation summary by aggregator name:"
docker exec llm-meter-db psql -U postgres -d llm_meter -c "
SELECT 
    aggregator_name,
    COUNT(*) as aggregation_count,
    SUM(cost) as total_cost,
    SUM(input_tokens) as total_input_tokens,
    SUM(output_tokens) as total_output_tokens
FROM daily_cost_aggregations 
WHERE customer_id = $CUSTOMER_ID 
GROUP BY aggregator_name
ORDER BY aggregator_name;
"
echo ""

echo "Updated watermark state:"
docker exec llm-meter-db psql -U postgres -d llm_meter -c "
SELECT 
    aggregator_name,
    last_processed_at,
    updated_at
FROM aggregation_watermark 
WHERE customer_id = $CUSTOMER_ID 
ORDER BY aggregator_name;
"
echo ""

echo -e "${BLUE}Step 7: Verify Data Integrity${NC}"
echo ""
echo "Comparing totals (should match):"
docker exec llm-meter-db psql -U postgres -d llm_meter -c "
WITH event_totals AS (
    SELECT 
        'usage_events' as source,
        SUM(cost) as total_cost,
        SUM(input_tokens) as total_input_tokens,
        SUM(output_tokens) as total_output_tokens
    FROM usage_events 
    WHERE customer_id = $CUSTOMER_ID
),
agg_totals AS (
    SELECT 
        'aggregations (team)' as source,
        SUM(cost) as total_cost,
        SUM(input_tokens) as total_input_tokens,
        SUM(output_tokens) as total_output_tokens
    FROM daily_cost_aggregations 
    WHERE customer_id = $CUSTOMER_ID AND aggregator_name = 'team'
)
SELECT * FROM event_totals
UNION ALL
SELECT * FROM agg_totals;
"
echo ""

echo -e "${BLUE}Step 8: Test API Endpoints${NC}"
echo ""
echo "Get top costs by team:"
curl -s -X GET "$BASE_URL/api/v1/dashboard/top-costs?aggregator_name=team&start_date=2026-01-01&end_date=2026-12-31&limit=10" \
  -H "Authorization: Bearer $API_KEY" | python3 -m json.tool
echo ""

echo "Get top costs by project:"
curl -s -X GET "$BASE_URL/api/v1/dashboard/top-costs?aggregator_name=project&start_date=2026-01-01&end_date=2026-12-31&limit=10" \
  -H "Authorization: Bearer $API_KEY" | python3 -m json.tool
echo ""

echo -e "${BLUE}Step 9: Test Incremental Updates${NC}"
echo ""
echo "Adding more events to existing aggregators..."
curl -s -X POST "$BASE_URL/api/v1/usage-events" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-4",
    "provider_id": "openai",
    "input_tokens": 3000,
    "output_tokens": 1500,
    "cost": 0.45,
    "currency": "USD",
    "aggregators": {
      "team": "engineering",
      "project": "llm-meter"
    }
  }' > /dev/null
echo " - Added event to existing team=engineering, project=llm-meter"
echo ""

echo "Waiting for next aggregation cycle (60 seconds)..."
for i in {60..1}; do
  echo -ne "\rWaiting... $i seconds remaining  "
  sleep 1
done
echo ""
echo ""

echo "Updated aggregations:"
docker exec llm-meter-db psql -U postgres -d llm_meter -c "
SELECT 
    aggregator_name,
    aggregator_value,
    cost,
    updated_at
FROM daily_cost_aggregations 
WHERE customer_id = $CUSTOMER_ID 
  AND aggregator_name IN ('team', 'project')
  AND aggregator_value IN ('engineering', 'llm-meter')
ORDER BY aggregator_name, aggregator_value;
"
echo ""

echo -e "${GREEN}=========================================="
echo "  Aggregation Test Complete!"
echo "==========================================${NC}"

