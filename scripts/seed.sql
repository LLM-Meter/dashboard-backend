-- ============================================================================
-- Seed Data for LLM Meter Dashboard
-- ============================================================================

-- Insert test customers with bcrypt hashed API keys
-- API keys: llm_acme_key_001, llm_techstart_key_002, llm_global_key_003
INSERT INTO llm_meter.customers (name, email, phone, address, city, state, zip, country, api_key_hash, is_active) VALUES
('Acme Corporation', 'admin@acme.com', '555-0100', '123 Tech Street', 'San Francisco', 'CA', '94105', 'USA', '$2a$10$YourHashedKeyHere1', true),
('TechStart Inc', 'contact@techstart.io', '555-0101', '456 Innovation Ave', 'Austin', 'TX', '78701', 'USA', '$2a$10$YourHashedKeyHere2', true),
('Global Dynamics', 'info@globaldynamics.com', '555-0102', '789 Business Blvd', 'New York', 'NY', '10001', 'USA', '$2a$10$YourHashedKeyHere3', true)
ON CONFLICT (email) DO NOTHING;

-- Get customer IDs (they will be auto-generated)
DO $$
DECLARE
    acme_id BIGINT;
    techstart_id BIGINT;
    global_id BIGINT;
    event_timestamp TIMESTAMPTZ;
    i INT;
BEGIN
    -- Get customer IDs
    SELECT id INTO acme_id FROM llm_meter.customers WHERE email = 'admin@acme.com';
    SELECT id INTO techstart_id FROM llm_meter.customers WHERE email = 'contact@techstart.io';
    SELECT id INTO global_id FROM llm_meter.customers WHERE email = 'info@globaldynamics.com';

    -- Insert aggregators
    INSERT INTO llm_meter.aggregators (name, customer_id) VALUES
    ('production', acme_id),
    ('staging', acme_id),
    ('development', acme_id),
    ('production', techstart_id),
    ('qa', techstart_id),
    ('production', global_id)
    ON CONFLICT DO NOTHING;

    -- Insert usage events for Acme Corp (last 7 days)
    FOR i IN 0..6 LOOP
        event_timestamp := NOW() - (i || ' days')::INTERVAL;
        
        -- GPT-4o events
        INSERT INTO llm_meter.usage_events (timestamp, model, provider_id, customer_id, input_tokens, output_tokens, cost, currency, aggregators)
        VALUES
        (event_timestamp - INTERVAL '10 hours', 'gpt-4o', 'openai', acme_id, 50000, 25000, 0.625, 'USD', 
         '{"environment": "production", "team": "backend", "service": "api"}'),
        (event_timestamp - INTERVAL '8 hours', 'gpt-4o', 'openai', acme_id, 75000, 30000, 0.825, 'USD', 
         '{"environment": "staging", "team": "frontend", "service": "web"}'),
        (event_timestamp - INTERVAL '6 hours', 'gpt-4o', 'openai', acme_id, 100000, 50000, 1.25, 'USD', 
         '{"environment": "production", "team": "ml", "service": "recommendations"}');

        -- Claude Sonnet events
        INSERT INTO llm_meter.usage_events (timestamp, model, provider_id, customer_id, input_tokens, output_tokens, cost, currency, aggregators)
        VALUES
        (event_timestamp - INTERVAL '9 hours', 'claude-3-sonnet-20240229', 'anthropic', acme_id, 80000, 40000, 0.84, 'USD', 
         '{"environment": "production", "team": "backend", "service": "chatbot"}'),
        (event_timestamp - INTERVAL '7 hours', 'claude-3-sonnet-20240229', 'anthropic', acme_id, 120000, 60000, 1.26, 'USD', 
         '{"environment": "development", "team": "research", "service": "experiments"}');

        -- Gemini events
        INSERT INTO llm_meter.usage_events (timestamp, model, provider_id, customer_id, input_tokens, output_tokens, cost, currency, aggregators)
        VALUES
        (event_timestamp - INTERVAL '5 hours', 'gemini-1.5-flash', 'google', acme_id, 200000, 100000, 0.175, 'USD', 
         '{"environment": "production", "team": "analytics", "service": "insights"}');
    END LOOP;

    -- Insert usage events for TechStart (last 3 days)
    FOR i IN 0..2 LOOP
        event_timestamp := NOW() - (i || ' days')::INTERVAL;
        
        INSERT INTO llm_meter.usage_events (timestamp, model, provider_id, customer_id, input_tokens, output_tokens, cost, currency, aggregators)
        VALUES
        (event_timestamp - INTERVAL '12 hours', 'gpt-4-turbo', 'openai', techstart_id, 40000, 20000, 1.0, 'USD', 
         '{"environment": "production", "region": "us-east", "app": "mobile"}'),
        (event_timestamp - INTERVAL '10 hours', 'claude-3-haiku-20240307', 'anthropic', techstart_id, 150000, 75000, 0.131, 'USD', 
         '{"environment": "qa", "region": "us-west", "app": "web"}'),
        (event_timestamp - INTERVAL '8 hours', 'gpt-3.5-turbo', 'openai', techstart_id, 300000, 150000, 0.375, 'USD', 
         '{"environment": "production", "region": "eu-west", "app": "api"}');
    END LOOP;

    -- Insert usage events for Global Dynamics (last 2 days)
    FOR i IN 0..1 LOOP
        event_timestamp := NOW() - (i || ' days')::INTERVAL;
        
        INSERT INTO llm_meter.usage_events (timestamp, model, provider_id, customer_id, input_tokens, output_tokens, cost, currency, aggregators)
        VALUES
        (event_timestamp - INTERVAL '14 hours', 'claude-3-opus-20240229', 'anthropic', global_id, 30000, 15000, 1.575, 'USD', 
         '{"environment": "production", "department": "research", "project": "alpha"}'),
        (event_timestamp - INTERVAL '11 hours', 'gemini-pro', 'google', global_id, 250000, 125000, 0.078, 'USD', 
         '{"environment": "production", "department": "engineering", "project": "beta"}'),
        (event_timestamp - INTERVAL '9 hours', 'gpt-4o', 'openai', global_id, 60000, 30000, 0.75, 'USD', 
         '{"environment": "production", "department": "marketing", "project": "campaigns"}');
    END LOOP;

    RAISE NOTICE 'Seeded % usage events for % customers', 
        (SELECT COUNT(*) FROM llm_meter.usage_events), 
        (SELECT COUNT(*) FROM llm_meter.customers);
END $$;

