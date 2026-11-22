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
    password_hash VARCHAR(255) NOT NULL,
    api_key_hash VARCHAR(255) UNIQUE,
    api_key_prefix VARCHAR(16),
    api_key_created_at TIMESTAMPTZ,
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
    display_name TEXT,
    type VARCHAR(100),
    customer_id BIGINT REFERENCES llm_meter.customers(id) ON DELETE CASCADE,
    metric_type VARCHAR(100), -- ex: customer, feature, etc. do not query this has very high cardinality
    possible_values TEXT[]
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_aggregators_name_customer_id ON llm_meter.aggregators(name, customer_id);

-- ============================================================================
-- 3. USAGE EVENTS TABLE (Partitioned by timestamp)
-- ============================================================================
CREATE TABLE IF NOT EXISTS llm_meter.usage_events (
    id                    BIGSERIAL,
    event_id              TEXT NOT NULL DEFAULT gen_random_uuid()::text,
    timestamp             TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ingested_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    model                 VARCHAR(255) NOT NULL,       -- raw model string as sent
    priced_model          VARCHAR(255),                -- llm_model.model used for pricing, NULL if unpriced/client
    provider_id           VARCHAR(255),                -- provider (column name kept to limit churn)
    customer_id           BIGINT NOT NULL REFERENCES llm_meter.customers(id) ON DELETE CASCADE,
    input_tokens          BIGINT NOT NULL DEFAULT 0,   -- UNCACHED input tokens only (billed at full input price)
    cached_input_tokens   BIGINT NOT NULL DEFAULT 0,   -- cache reads
    cache_write_tokens    BIGINT NOT NULL DEFAULT 0,   -- cache writes, 5-minute TTL (or unknown TTL)
    cache_write_1h_tokens BIGINT NOT NULL DEFAULT 0,   -- cache writes, 1-hour TTL
    output_tokens         BIGINT NOT NULL DEFAULT 0,   -- includes reasoning tokens
    reasoning_tokens      BIGINT NOT NULL DEFAULT 0,   -- informational subset of output_tokens
    service_tier          VARCHAR(20) NOT NULL DEFAULT 'standard',
    cost                  DECIMAL(20, 6) NOT NULL DEFAULT 0.0,
    cost_source           VARCHAR(20) NOT NULL DEFAULT 'computed',  -- computed | client | unpriced
    currency              VARCHAR(10) NOT NULL DEFAULT 'USD',
    aggregators           JSONB NOT NULL DEFAULT '{}'::jsonb,
    PRIMARY KEY (id, timestamp)
) PARTITION BY RANGE (timestamp);

-- Defined on the parent so every existing and future partition gets them automatically
-- (repository/partition.repository.go uses CREATE TABLE ... PARTITION OF, which inherits parent indexes).
CREATE UNIQUE INDEX IF NOT EXISTS uk_usage_events_customer_event
    ON llm_meter.usage_events (customer_id, event_id, timestamp);
CREATE INDEX IF NOT EXISTS idx_usage_events_customer_ingested
    ON llm_meter.usage_events (customer_id, ingested_at);
CREATE INDEX IF NOT EXISTS idx_usage_events_unpriced
    ON llm_meter.usage_events (customer_id, timestamp) WHERE cost_source = 'unpriced';

-- ============================================================================
-- 4. LLM MODELS TABLE (Pricing)
-- Prices are versioned: a new price closes the open row (effective_to) and
-- inserts a new one, so historical events keep the price valid at their timestamp.
-- ============================================================================
CREATE TABLE IF NOT EXISTS llm_meter.llm_model (
    provider                   TEXT NOT NULL,
    model                      TEXT NOT NULL,
    provider_display_name      TEXT,
    model_display_name         TEXT,
    input_cost_per_1m          NUMERIC(20, 6) NOT NULL,
    output_cost_per_1m         NUMERIC(20, 6) NOT NULL,
    cached_input_cost_per_1m   NUMERIC(20, 6),          -- NULL → falls back to input_cost_per_1m
    cache_write_cost_per_1m    NUMERIC(20, 6),          -- NULL → falls back to input_cost_per_1m
    cache_write_1h_cost_per_1m NUMERIC(20, 6),          -- NULL → falls back to cache_write_cost_per_1m, then input
    batch_multiplier           NUMERIC(6, 4) NOT NULL DEFAULT 0.5,
    effective_from             TIMESTAMPTZ NOT NULL,
    effective_to               TIMESTAMPTZ,
    created_at                 TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at                 TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (provider, model, effective_from),
    CHECK (effective_to IS NULL OR effective_to > effective_from),
    CHECK (batch_multiplier > 0 AND batch_multiplier <= 1)
);
CREATE UNIQUE INDEX IF NOT EXISTS uk_llm_model_open_version
    ON llm_meter.llm_model (provider, model) WHERE effective_to IS NULL;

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
    cached_input_tokens   BIGINT NOT NULL DEFAULT 0,
    cache_write_tokens    BIGINT NOT NULL DEFAULT 0,   -- 5m + 1h combined
    reasoning_tokens      BIGINT NOT NULL DEFAULT 0,
    event_count           BIGINT NOT NULL DEFAULT 0,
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
    last_processed_ingested_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (aggregation_name, customer_id)
);

CREATE INDEX IF NOT EXISTS idx_watermark_customer ON llm_meter.aggregation_watermark(customer_id, aggregation_name);

-- ============================================================================
-- 7. DASHBOARD WIDGETS TABLE (dashboard layout)
-- ============================================================================
-- One row per saved widget. kind is the dashboard section; type picks the widget
-- strategy within it. settings holds the type's inputs, e.g. {"provider": "openai"} or
-- {"dimension": "feature"}; the application validates them per type.
CREATE TABLE IF NOT EXISTS llm_meter.dashboard_widgets (
    id BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES llm_meter.customers(id) ON DELETE CASCADE,
    kind VARCHAR(64) NOT NULL CHECK (kind IN ('overview_card', 'timeseries_graph', 'top_cost_by_dimension_graph')),
    type VARCHAR(64) NOT NULL,
    name VARCHAR(255) NOT NULL,
    settings JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(settings) = 'object'),
    index INTEGER NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    UNIQUE (customer_id, kind, index)
);

CREATE INDEX IF NOT EXISTS idx_dashboard_widgets_customer_id ON llm_meter.dashboard_widgets(customer_id);

-- Move widgets from the per-kind tables used before dashboard_widgets, then drop them.
-- Timeseries graphs without a dimension are not copied: the dashboard never showed
-- them (its total cost chart is fixed).
DO $$
BEGIN
    IF to_regclass('llm_meter.overview_cards') IS NOT NULL THEN
        INSERT INTO llm_meter.dashboard_widgets (customer_id, kind, type, name, settings, index, created_at, updated_at)
        SELECT customer_id, 'overview_card', card_type, card_name,
               jsonb_strip_nulls(jsonb_build_object('provider', provider_name, 'dimension', group_by_dimension)),
               index, created_at, updated_at
        FROM llm_meter.overview_cards;
        DROP TABLE llm_meter.overview_cards;
    END IF;

    IF to_regclass('llm_meter.timeseries_graphs') IS NOT NULL THEN
        INSERT INTO llm_meter.dashboard_widgets (customer_id, kind, type, name, settings, index, created_at, updated_at)
        SELECT customer_id, 'timeseries_graph', 'by_dimension', graph_name,
               jsonb_build_object('dimension', group_by_dimension),
               index, created_at, updated_at
        FROM llm_meter.timeseries_graphs
        WHERE group_by_dimension IS NOT NULL;
        DROP TABLE llm_meter.timeseries_graphs;
    END IF;

    IF to_regclass('llm_meter.top_cost_by_dimension_graphs') IS NOT NULL THEN
        INSERT INTO llm_meter.dashboard_widgets (customer_id, kind, type, name, settings, index, created_at, updated_at)
        SELECT customer_id, 'top_cost_by_dimension_graph', 'top_cost_by_dimension', graph_name,
               jsonb_build_object('dimension', group_by_dimension),
               index, created_at, updated_at
        FROM llm_meter.top_cost_by_dimension_graphs;
        DROP TABLE llm_meter.top_cost_by_dimension_graphs;
    END IF;
END $$;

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

-- ============================================================================
-- 10. CREATE INITIAL PARTITIONS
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

-- ============================================================================
-- 11. TRIGGERS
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

DROP TRIGGER IF EXISTS update_llm_model_updated_at ON llm_meter.llm_model;
CREATE TRIGGER update_llm_model_updated_at
BEFORE UPDATE ON llm_meter.llm_model
FOR EACH ROW
EXECUTE FUNCTION llm_meter.update_updated_at_column();

DROP TRIGGER IF EXISTS update_alert_rules_updated_at ON llm_meter.alert_rules;
CREATE TRIGGER update_alert_rules_updated_at
BEFORE UPDATE ON llm_meter.alert_rules
FOR EACH ROW
EXECUTE FUNCTION llm_meter.update_updated_at_column();
