-- ============================================================================
-- Complete Schema for LLM Meter Dashboard
-- Single migration file for initial setup
-- All objects live under schema llm_meter
-- ============================================================================

CREATE SCHEMA IF NOT EXISTS llm_meter;

-- ============================================================================
-- 1. CUSTOMERS TABLE
-- ============================================================================
CREATE TABLE IF NOT EXISTS llm_meter.customers (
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

CREATE INDEX IF NOT EXISTS idx_customers_api_key_hash ON llm_meter.customers(api_key_hash);
CREATE INDEX IF NOT EXISTS idx_customers_email ON llm_meter.customers(email);
CREATE INDEX IF NOT EXISTS idx_customers_is_active ON llm_meter.customers(is_active);

-- ============================================================================
-- 2. AGGREGATORS TABLE
-- ============================================================================
CREATE TABLE IF NOT EXISTS llm_meter.aggregators (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(255) NOT NULL,
    type VARCHAR(100),
    customer_id BIGINT REFERENCES llm_meter.customers(id) ON DELETE CASCADE,
    metric_type VARCHAR(100) -- ex: customer, feature, etc. do not query this has very high cardinality
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_aggregators_name_customer_id ON llm_meter.aggregators(name, customer_id);

-- ============================================================================
-- 3. USAGE EVENTS TABLE (Partitioned by timestamp)
-- ============================================================================
CREATE TABLE IF NOT EXISTS llm_meter.usage_events (
    id BIGSERIAL,
    timestamp TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    model VARCHAR(255) NOT NULL,
    provider_id VARCHAR(255),
    customer_id BIGINT NOT NULL REFERENCES llm_meter.customers(id) ON DELETE CASCADE,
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
CREATE TABLE IF NOT EXISTS llm_meter.llm_model (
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
CREATE TABLE IF NOT EXISTS llm_meter.daily_cost_aggregations (
    customer_id BIGINT NOT NULL REFERENCES llm_meter.customers(id) ON DELETE CASCADE,
    date DATE NOT NULL,
    aggregator_name TEXT NOT NULL,
    aggregator_value TEXT NOT NULL,
    aggregator_type VARCHAR(100),
    cost DECIMAL(20, 6) DEFAULT 0.0,
    output_tokens BIGINT DEFAULT 0,
    input_tokens BIGINT DEFAULT 0,
    currency VARCHAR(10) DEFAULT 'USD',
    aggregator_id BIGINT REFERENCES llm_meter.aggregators(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (customer_id, date, aggregator_name, aggregator_value)
) PARTITION BY RANGE (date);

-- ============================================================================
-- 6. AGGREGATION WATERMARK TABLE
-- ============================================================================
CREATE TABLE IF NOT EXISTS llm_meter.aggregation_watermark (
    id BIGSERIAL,
    aggregation_name TEXT NOT NULL,
    customer_id BIGINT NOT NULL REFERENCES llm_meter.customers(id) ON DELETE CASCADE,
    last_processed_event_timestamp TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (aggregation_name, customer_id)
);

CREATE INDEX IF NOT EXISTS idx_watermark_customer ON llm_meter.aggregation_watermark(customer_id, aggregation_name);

-- ============================================================================
-- 7. PROCESSING STATE TABLE (For maintenance/monitoring)
-- ============================================================================
CREATE TABLE IF NOT EXISTS llm_meter.usage_events_processing_state (
    event_id BIGINT NOT NULL,
    aggregation_name TEXT NOT NULL,
    processed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (event_id, aggregation_name, processed_at)
) PARTITION BY RANGE (processed_at);

CREATE INDEX IF NOT EXISTS idx_state_event_agg ON llm_meter.usage_events_processing_state(event_id, aggregation_name);
CREATE INDEX IF NOT EXISTS idx_state_aggregation ON llm_meter.usage_events_processing_state(aggregation_name, processed_at DESC);
CREATE INDEX IF NOT EXISTS idx_state_processed_at ON llm_meter.usage_events_processing_state(processed_at);

-- ============================================================================
-- 8. CREATE INITIAL PARTITIONS
-- ============================================================================

-- Usage events partitions (previous month + current + next 2 months)
DO $$
DECLARE
    start_date TIMESTAMPTZ;
    end_date TIMESTAMPTZ;
    partition_name TEXT;
BEGIN
    FOR i IN -1..2 LOOP
        start_date := DATE_TRUNC('month', NOW() + (i || ' months')::INTERVAL);
        end_date := DATE_TRUNC('month', NOW() + ((i + 1) || ' months')::INTERVAL);
        partition_name := 'usage_events_' || TO_CHAR(start_date, 'YYYY_MM');
        
        EXECUTE format('CREATE TABLE IF NOT EXISTS llm_meter.%I PARTITION OF llm_meter.usage_events FOR VALUES FROM (%L) TO (%L)', 
            partition_name, start_date, end_date);
        EXECUTE format('CREATE INDEX IF NOT EXISTS %I ON llm_meter.%I(customer_id)', 
            partition_name || '_customer_idx', partition_name);
        EXECUTE format('CREATE INDEX IF NOT EXISTS %I ON llm_meter.%I USING GIN(aggregators jsonb_path_ops)', 
            partition_name || '_agg_idx', partition_name);
    END LOOP;
END $$;

-- Daily cost aggregations partitions (previous month + current + next 2 months)
DO $$
DECLARE
    start_date DATE;
    end_date DATE;
    partition_name TEXT;
BEGIN
    FOR i IN -1..2 LOOP
        start_date := DATE_TRUNC('month', NOW() + (i || ' months')::INTERVAL)::DATE;
        end_date := DATE_TRUNC('month', NOW() + ((i + 1) || ' months')::INTERVAL)::DATE;
        partition_name := 'daily_cost_aggregations_' || TO_CHAR(start_date, 'YYYY_MM');
        
        EXECUTE format('CREATE TABLE IF NOT EXISTS llm_meter.%I PARTITION OF llm_meter.daily_cost_aggregations FOR VALUES FROM (%L) TO (%L)', 
            partition_name, start_date, end_date);
        EXECUTE format('CREATE INDEX IF NOT EXISTS %I ON llm_meter.%I(customer_id, date)', 
            partition_name || '_cust_date_idx', partition_name);
        EXECUTE format('CREATE INDEX IF NOT EXISTS %I ON llm_meter.%I(aggregator_name)', 
            partition_name || '_agg_name_idx', partition_name);
    END LOOP;
END $$;

-- Processing state partitions (previous month + current + next 2 months)
DO $$
DECLARE
    start_date TIMESTAMPTZ;
    end_date TIMESTAMPTZ;
    partition_name TEXT;
BEGIN
    FOR i IN -1..2 LOOP
        start_date := DATE_TRUNC('month', NOW() + (i || ' months')::INTERVAL);
        end_date := DATE_TRUNC('month', NOW() + ((i + 1) || ' months')::INTERVAL);
        partition_name := 'usage_events_processing_state_' || TO_CHAR(start_date, 'YYYY_MM');
        
        EXECUTE format('CREATE TABLE IF NOT EXISTS llm_meter.%I PARTITION OF llm_meter.usage_events_processing_state FOR VALUES FROM (%L) TO (%L)', 
            partition_name, start_date, end_date);
    END LOOP;
END $$;

-- ============================================================================
-- 9. TRIGGERS
-- ============================================================================

CREATE OR REPLACE FUNCTION llm_meter.update_updated_at_column()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS update_customers_updated_at ON llm_meter.customers;
CREATE TRIGGER update_customers_updated_at
BEFORE UPDATE ON llm_meter.customers
FOR EACH ROW
EXECUTE FUNCTION llm_meter.update_updated_at_column();

DROP TRIGGER IF EXISTS update_daily_cost_aggregations_updated_at ON llm_meter.daily_cost_aggregations;
CREATE TRIGGER update_daily_cost_aggregations_updated_at
BEFORE UPDATE ON llm_meter.daily_cost_aggregations
FOR EACH ROW
EXECUTE FUNCTION llm_meter.update_updated_at_column();

DROP TRIGGER IF EXISTS update_aggregation_watermark_updated_at ON llm_meter.aggregation_watermark;
CREATE TRIGGER update_aggregation_watermark_updated_at
BEFORE UPDATE ON llm_meter.aggregation_watermark
FOR EACH ROW
EXECUTE FUNCTION llm_meter.update_updated_at_column();
