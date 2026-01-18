-- ============================================================================
-- Complete Schema for LLM Meter Dashboard
-- Single migration file for initial setup
-- ============================================================================

-- ============================================================================
-- 1. CUSTOMERS TABLE
-- ============================================================================
CREATE TABLE IF NOT EXISTS customers (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(255) NOT NULL,
    email VARCHAR(255) UNIQUE NOT NULL,
    phone VARCHAR(50),
    address VARCHAR(500),
    city VARCHAR(100),
    state VARCHAR(100),
    zip VARCHAR(20),
    country VARCHAR(100),
    api_key_hash VARCHAR(255) UNIQUE NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    last_used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_customers_api_key_hash ON customers(api_key_hash);
CREATE INDEX IF NOT EXISTS idx_customers_email ON customers(email);
CREATE INDEX IF NOT EXISTS idx_customers_is_active ON customers(is_active);

-- ============================================================================
-- 2. AGGREGATORS TABLE
-- ============================================================================
CREATE TABLE IF NOT EXISTS aggregators (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(255) NOT NULL,
    type VARCHAR(100),
    customer_id BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    metric_type VARCHAR(100) -- ex: customer, feature, etc. do not query this has very high cardinality
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_aggregators_name_customer_id ON aggregators(name, customer_id);

-- ============================================================================
-- 3. USAGE EVENTS TABLE (Partitioned by timestamp)
-- ============================================================================
CREATE TABLE IF NOT EXISTS usage_events (
    id BIGSERIAL,
    timestamp TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    model VARCHAR(255) NOT NULL,
    provider_id VARCHAR(255),
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    input_tokens BIGINT DEFAULT 0,
    output_tokens BIGINT DEFAULT 0,
    cost DECIMAL(20, 6) DEFAULT 0.0,
    currency VARCHAR(10) DEFAULT 'USD',
    aggregators JSONB,
    PRIMARY KEY (id, timestamp)
) PARTITION BY RANGE (timestamp);

-- ============================================================================
-- 4. LLM MODELS TABLE (Pricing)
-- ============================================================================
CREATE TABLE IF NOT EXISTS llm_model (
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    input_cost_per_1m NUMERIC NOT NULL,
    output_cost_per_1m NUMERIC NOT NULL,
    effective_from TIMESTAMPTZ NOT NULL,
    effective_to TIMESTAMPTZ,
    PRIMARY KEY (provider, model, effective_from)
);

-- ============================================================================
-- 5. DAILY COST AGGREGATIONS TABLE (Partitioned by date)
-- ============================================================================
CREATE TABLE IF NOT EXISTS daily_cost_aggregations (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    date DATE NOT NULL,
    aggregator_name TEXT NOT NULL,
    aggregator_value TEXT NOT NULL,
    aggregator_type VARCHAR(100),
    cost DECIMAL(20, 6) DEFAULT 0.0,
    output_tokens BIGINT DEFAULT 0,
    input_tokens BIGINT DEFAULT 0,
    currency VARCHAR(10) DEFAULT 'USD',
    aggregator_id BIGINT REFERENCES aggregators(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (customer_id, date, aggregator_name, aggregator_value)
) PARTITION BY RANGE (date);

-- ============================================================================
-- 6. AGGREGATION WATERMARK TABLE
-- ============================================================================
CREATE TABLE IF NOT EXISTS aggregation_watermark (
    aggregation_name TEXT NOT NULL,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    aggregator_name TEXT NOT NULL,
    last_processed_at TIMESTAMPTZ NOT NULL DEFAULT '1970-01-01'::TIMESTAMPTZ,
    events_processed BIGINT DEFAULT 0,
    last_run_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (aggregation_name, customer_id, aggregator_name)
);

CREATE INDEX IF NOT EXISTS idx_watermark_customer ON aggregation_watermark(customer_id, aggregation_name);
CREATE INDEX IF NOT EXISTS idx_watermark_aggregator ON aggregation_watermark(aggregator_name);
CREATE INDEX IF NOT EXISTS idx_watermark_last_processed ON aggregation_watermark(last_processed_at);

-- ============================================================================
-- 7. PROCESSING STATE TABLE (For maintenance/monitoring)
-- ============================================================================
CREATE TABLE IF NOT EXISTS usage_events_processing_state (
    event_id BIGINT NOT NULL,
    aggregation_name TEXT NOT NULL,
    processed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (event_id, aggregation_name, processed_at)
) PARTITION BY RANGE (processed_at);

CREATE INDEX IF NOT EXISTS idx_state_event_agg ON usage_events_processing_state(event_id, aggregation_name);
CREATE INDEX IF NOT EXISTS idx_state_aggregation ON usage_events_processing_state(aggregation_name, processed_at DESC);
CREATE INDEX IF NOT EXISTS idx_state_processed_at ON usage_events_processing_state(processed_at);

-- ============================================================================
-- 8. CREATE INITIAL PARTITIONS
-- ============================================================================

-- Usage events partitions (current + next 2 months)
DO $$
DECLARE
    start_date TIMESTAMPTZ;
    end_date TIMESTAMPTZ;
    partition_name TEXT;
BEGIN
    FOR i IN 0..2 LOOP
        start_date := DATE_TRUNC('month', NOW() + (i || ' months')::INTERVAL);
        end_date := DATE_TRUNC('month', NOW() + ((i + 1) || ' months')::INTERVAL);
        partition_name := 'usage_events_' || TO_CHAR(start_date, 'YYYY_MM');
        
        EXECUTE format('CREATE TABLE IF NOT EXISTS %I PARTITION OF usage_events FOR VALUES FROM (%L) TO (%L)', 
            partition_name, start_date, end_date);
        EXECUTE format('CREATE INDEX IF NOT EXISTS %I ON %I(customer_id)', 
            partition_name || '_customer_idx', partition_name);
        EXECUTE format('CREATE INDEX IF NOT EXISTS %I ON %I USING GIN(aggregators jsonb_path_ops)', 
            partition_name || '_agg_idx', partition_name);
    END LOOP;
END $$;

-- Daily cost aggregations partitions (current + next 2 months)
DO $$
DECLARE
    start_date DATE;
    end_date DATE;
    partition_name TEXT;
BEGIN
    FOR i IN 0..2 LOOP
        start_date := DATE_TRUNC('month', NOW() + (i || ' months')::INTERVAL)::DATE;
        end_date := DATE_TRUNC('month', NOW() + ((i + 1) || ' months')::INTERVAL)::DATE;
        partition_name := 'daily_cost_aggregations_' || TO_CHAR(start_date, 'YYYY_MM');
        
        EXECUTE format('CREATE TABLE IF NOT EXISTS %I PARTITION OF daily_cost_aggregations FOR VALUES FROM (%L) TO (%L)', 
            partition_name, start_date, end_date);
        EXECUTE format('CREATE INDEX IF NOT EXISTS %I ON %I(customer_id, date)', 
            partition_name || '_cust_date_idx', partition_name);
        EXECUTE format('CREATE INDEX IF NOT EXISTS %I ON %I(aggregator_name)', 
            partition_name || '_agg_name_idx', partition_name);
    END LOOP;
END $$;

-- Processing state partitions (current + next 2 months)
DO $$
DECLARE
    start_date TIMESTAMPTZ;
    end_date TIMESTAMPTZ;
    partition_name TEXT;
BEGIN
    FOR i IN 0..2 LOOP
        start_date := DATE_TRUNC('month', NOW() + (i || ' months')::INTERVAL);
        end_date := DATE_TRUNC('month', NOW() + ((i + 1) || ' months')::INTERVAL);
        partition_name := 'usage_events_processing_state_' || TO_CHAR(start_date, 'YYYY_MM');
        
        EXECUTE format('CREATE TABLE IF NOT EXISTS %I PARTITION OF usage_events_processing_state FOR VALUES FROM (%L) TO (%L)', 
            partition_name, start_date, end_date);
    END LOOP;
END $$;

-- ============================================================================
-- 9. TRIGGERS
-- ============================================================================

CREATE OR REPLACE FUNCTION update_updated_at_column()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS update_customers_updated_at ON customers;
CREATE TRIGGER update_customers_updated_at
BEFORE UPDATE ON customers
FOR EACH ROW
EXECUTE FUNCTION update_updated_at_column();

DROP TRIGGER IF EXISTS update_daily_cost_aggregations_updated_at ON daily_cost_aggregations;
CREATE TRIGGER update_daily_cost_aggregations_updated_at
BEFORE UPDATE ON daily_cost_aggregations
FOR EACH ROW
EXECUTE FUNCTION update_updated_at_column();

DROP TRIGGER IF EXISTS update_aggregation_watermark_updated_at ON aggregation_watermark;
CREATE TRIGGER update_aggregation_watermark_updated_at
BEFORE UPDATE ON aggregation_watermark
FOR EACH ROW
EXECUTE FUNCTION update_updated_at_column();

-- ============================================================================
-- 10. AGGREGATION FUNCTIONS
-- ============================================================================

-- Aggregate daily costs from a batch of event IDs
CREATE OR REPLACE FUNCTION aggregate_daily_costs_batch(event_ids BIGINT[], target_aggregator_name TEXT)
RETURNS BIGINT AS $$
DECLARE
    aggregations_count BIGINT;
BEGIN
    WITH selected_events AS (
        SELECT
            e.id,
            e.timestamp,
            e.model,
            e.provider_id,
            e.customer_id,
            e.input_tokens,
            e.output_tokens,
            e.cost,
            e.currency,
            e.aggregators
        FROM usage_events e
        WHERE e.id = ANY(event_ids)
    ),
    aggregation_result AS (
        INSERT INTO daily_cost_aggregations (
            customer_id, date, aggregator_name, aggregator_value, aggregator_id, aggregator_type,
            cost, input_tokens, output_tokens, currency, created_at, updated_at
        )
        SELECT
            e.customer_id,
            DATE(e.timestamp) AS date,
            aggregator.key AS aggregator_name,
            aggregator.value AS aggregator_value,
            (SELECT id FROM aggregators WHERE name = aggregator.key AND customer_id = e.customer_id LIMIT 1) AS aggregator_id,
            (SELECT type FROM aggregators WHERE name = aggregator.key AND customer_id = e.customer_id LIMIT 1) AS aggregator_type,
            SUM(e.cost) AS cost,
            SUM(e.input_tokens) AS input_tokens,
            SUM(e.output_tokens) AS output_tokens,
            'USD' AS currency,
            NOW(),
            NOW()
        FROM selected_events e
        CROSS JOIN LATERAL jsonb_each_text(e.aggregators) AS aggregator(key, value)
        WHERE aggregator.key = target_aggregator_name
        GROUP BY e.customer_id, DATE(e.timestamp), aggregator.key, aggregator.value
        ON CONFLICT (customer_id, date, aggregator_name, aggregator_value) DO UPDATE SET
            cost = daily_cost_aggregations.cost + EXCLUDED.cost,
            input_tokens = daily_cost_aggregations.input_tokens + EXCLUDED.input_tokens,
            output_tokens = daily_cost_aggregations.output_tokens + EXCLUDED.output_tokens,
            updated_at = NOW()
        RETURNING 1
    )
    SELECT COUNT(*) INTO aggregations_count FROM aggregation_result;
    
    RETURN aggregations_count;
END;
$$ LANGUAGE plpgsql;

-- ============================================================================
-- 11. VIEWS
-- ============================================================================

CREATE OR REPLACE VIEW aggregation_watermark_status AS
SELECT 
    customer_id,
    aggregator_name,
    aggregation_name,
    last_processed_at,
    EXTRACT(EPOCH FROM (NOW() - last_processed_at)) / 3600 AS hours_behind,
    events_processed,
    last_run_at,
    CASE
        WHEN last_processed_at < NOW() - INTERVAL '6 hours' THEN 'LAGGING'
        WHEN last_processed_at < NOW() - INTERVAL '3 hours' THEN 'WARNING'
        ELSE 'OK'
    END AS status
FROM aggregation_watermark
ORDER BY hours_behind DESC;

-- ============================================================================
-- COMMENTS
-- ============================================================================
COMMENT ON TABLE usage_events IS 'Append-only table for raw usage events';
COMMENT ON TABLE aggregation_watermark IS 'Tracks last processed event timestamp per customer/aggregator';
COMMENT ON COLUMN aggregation_watermark.last_processed_at IS 'MAX event timestamp (from usage_events.timestamp) processed, NOT wall clock time';

