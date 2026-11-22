-- ============================================================================
-- Dev seed data: one demo customer with 30 days of usage events.
-- Runs after init-db.sh (schema + llm_model prices).
-- Dev only login: demo@llm-meter.dev / demo-password
-- Dev only API key: llm_demo_key_0001
--
-- daily_cost_aggregations is left empty on purpose: the aggregation job fills it
-- within ~1-2 minutes of the app starting.
-- ============================================================================

SELECT setseed(0.42);

-- password_hash is bcrypt (cost 10) of 'demo-password'.
INSERT INTO llm_meter.customers (name, email, password_hash, api_key_hash, api_key_prefix, api_key_created_at, is_active)
VALUES ('Demo Co', 'demo@llm-meter.dev',
        '$2a$10$AI91rz6bHvD521i/xppaIOMX3TbyvBpUqqytBgoum/GC/bYQAjjlS',
        encode(sha256('llm_demo_key_0001'::bytea), 'hex'), 'llm_demo_key', NOW(), true);

INSERT INTO llm_meter.aggregation_watermark (aggregation_name, customer_id, last_processed_ingested_at)
SELECT 'daily_cost_aggregations', id, NULL
FROM llm_meter.customers
WHERE email = 'demo@llm-meter.dev';

INSERT INTO llm_meter.aggregators (name, display_name, type, customer_id, metric_type)
SELECT a.name, a.display_name, a.type, c.id, a.metric_type
FROM llm_meter.customers c
CROSS JOIN (VALUES
    ('feature',     'Feature',     'metric',   NULL),
    ('customer',    'Customer',    'metric',   'customer'),
    ('environment', 'Environment', 'metric',   NULL),
    ('model',       'Model',       'model',    'model'),
    ('provider',    'Provider',    'provider', 'provider')
) AS a(name, display_name, type, metric_type)
WHERE c.email = 'demo@llm-meter.dev';

-- 40 events per UTC day for the last 30 days (today included, never in the future).
-- Costs use the standard-tier formula with the price version valid at each event's timestamp.
WITH draws AS MATERIALIZED (
    SELECT
        row_number() OVER (ORDER BY d.days_ago DESC, i.n) AS seq,
        day_start + random() * LEAST(interval '1 day', now() - day_start) AS ts,
        1 + floor(random() * 4)::int AS pair_idx,
        (ARRAY['chat', 'search', 'summarize', 'agent'])[1 + floor(random() * 4)::int] AS feature,
        (ARRAY['acme', 'globex', 'initech', 'umbrella', 'hooli'])[1 + floor(random() * 5)::int] AS customer,
        CASE WHEN random() < 0.8 THEN 'production' ELSE 'staging' END AS environment,
        500 + floor(random() * 7501)::bigint AS input_tokens,
        CASE WHEN random() < 0.3 THEN 0 ELSE floor(random() * 6001)::bigint END AS cached_input_tokens,
        100 + floor(random() * 1401)::bigint AS output_tokens
    FROM generate_series(0, 29) AS d(days_ago)
    CROSS JOIN LATERAL (
        SELECT ((now() AT TIME ZONE 'UTC')::date - d.days_ago)::timestamp AT TIME ZONE 'UTC' AS day_start
    ) AS ds
    CROSS JOIN generate_series(1, 40) AS i(n)
),
events AS (
    SELECT
        draws.*,
        (ARRAY['openai', 'openai', 'anthropic', 'google'])[pair_idx] AS provider,
        (ARRAY['gpt-4o', 'gpt-4o-mini', 'claude-sonnet-4-5', 'gemini-2.5-flash'])[pair_idx] AS model
    FROM draws
)
INSERT INTO llm_meter.usage_events (
    event_id, timestamp, model, priced_model, provider_id, customer_id,
    input_tokens, cached_input_tokens, output_tokens, service_tier,
    cost, cost_source, currency, aggregators
)
SELECT
    'seed_' || e.seq,
    e.ts,
    e.model,
    m.model,
    e.provider,
    c.id,
    e.input_tokens,
    e.cached_input_tokens,
    e.output_tokens,
    'standard',
    ROUND((e.input_tokens * m.input_cost_per_1m
         + e.cached_input_tokens * COALESCE(m.cached_input_cost_per_1m, m.input_cost_per_1m)
         + e.output_tokens * m.output_cost_per_1m) / 1000000, 6),
    'computed',
    'USD',
    jsonb_build_object(
        'feature', e.feature,
        'customer', e.customer,
        'environment', e.environment,
        'model', m.model,
        'provider', e.provider
    )
FROM events e
JOIN llm_meter.llm_model m
  ON m.provider = e.provider
 AND m.model = e.model
 AND m.effective_from <= e.ts
 AND (m.effective_to IS NULL OR e.ts < m.effective_to)
CROSS JOIN llm_meter.customers c
WHERE c.email = 'demo@llm-meter.dev'
ORDER BY e.seq;
