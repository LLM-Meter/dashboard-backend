#!/bin/bash

# Script to test maintenance operations manually

echo "=== Testing Partition Maintenance ==="
echo ""

echo "1. Current Partitions:"
docker exec llm-meter-db psql -U postgres -d llm_meter -c "
SELECT 
    tablename,
    pg_size_pretty(pg_total_relation_size(schemaname||'.'||tablename)) as size
FROM pg_tables 
WHERE schemaname = 'public' 
  AND (tablename LIKE 'usage_events_2%' OR tablename LIKE 'daily_cost_aggregations_2%')
ORDER BY tablename;
"

echo ""
echo "2. Row counts per partition:"
docker exec llm-meter-db psql -U postgres -d llm_meter -c "
SELECT 'usage_events_2026_01' as partition, COUNT(*) as rows FROM usage_events_2026_01
UNION ALL
SELECT 'usage_events_2026_02', COUNT(*) FROM usage_events_2026_02
UNION ALL
SELECT 'usage_events_2026_03', COUNT(*) FROM usage_events_2026_03
UNION ALL
SELECT 'usage_events_2026_04', COUNT(*) FROM usage_events_2026_04
UNION ALL
SELECT 'daily_cost_2026_01', COUNT(*) FROM daily_cost_aggregations_2026_01
UNION ALL
SELECT 'daily_cost_2026_02', COUNT(*) FROM daily_cost_aggregations_2026_02
UNION ALL
SELECT 'daily_cost_2026_03', COUNT(*) FROM daily_cost_aggregations_2026_03
UNION ALL
SELECT 'daily_cost_2026_04', COUNT(*) FROM daily_cost_aggregations_2026_04;
"

echo ""
echo "3. Test creating a new partition (May 2026):"
docker exec llm-meter-db psql -U postgres -d llm_meter << 'EOF'
-- Create May 2026 partition for testing
DO $$
DECLARE
    partition_name TEXT := 'usage_events_2026_05';
    start_date TIMESTAMPTZ := '2026-05-01 00:00:00+00';
    end_date TIMESTAMPTZ := '2026-06-01 00:00:00+00';
BEGIN
    EXECUTE format('CREATE TABLE IF NOT EXISTS %I PARTITION OF usage_events FOR VALUES FROM (%L) TO (%L)', 
        partition_name, start_date, end_date);
    EXECUTE format('CREATE INDEX IF NOT EXISTS %I ON %I(customer_id)', 
        partition_name || '_customer_idx', partition_name);
    EXECUTE format('CREATE INDEX IF NOT EXISTS %I ON %I USING GIN(aggregators jsonb_path_ops)', 
        partition_name || '_agg_idx', partition_name);
    
    RAISE NOTICE 'Created partition: %', partition_name;
END $$;
EOF

echo ""
echo "4. Verify new partition:"
docker exec llm-meter-db psql -U postgres -d llm_meter -c "
SELECT tablename 
FROM pg_tables 
WHERE schemaname = 'public' 
  AND tablename LIKE 'usage_events_2026_%'
ORDER BY tablename;
"

echo ""
echo "=== Maintenance Test Complete ==="

