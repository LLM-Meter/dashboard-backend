-- ============================================================================
-- Seed Data for LLM Meter Dashboard
-- ============================================================================

-- List prices in USD per 1M tokens. NULL cache prices fall back to input_cost_per_1m
-- (cache_write_1h falls back to cache_write first).
INSERT INTO llm_meter.llm_model (
    provider, model, provider_display_name, model_display_name,
    input_cost_per_1m, output_cost_per_1m,
    cached_input_cost_per_1m, cache_write_cost_per_1m, cache_write_1h_cost_per_1m,
    batch_multiplier, effective_from, effective_to
) VALUES
('openai',    'gpt-4o',                 'OpenAI',    'GPT-4o',                 2.50,  10.00, 1.25,  NULL,  NULL,  0.5, '2025-01-01T00:00:00Z', NULL),
('openai',    'gpt-4o-mini',            'OpenAI',    'GPT-4o mini',            0.15,  0.60,  0.075, NULL,  NULL,  0.5, '2025-01-01T00:00:00Z', NULL),
('openai',    'gpt-4.1',                'OpenAI',    'GPT-4.1',                2.00,  8.00,  0.50,  NULL,  NULL,  0.5, '2025-01-01T00:00:00Z', NULL),
('openai',    'gpt-4.1-mini',           'OpenAI',    'GPT-4.1 mini',           0.40,  1.60,  0.10,  NULL,  NULL,  0.5, '2025-01-01T00:00:00Z', NULL),
('openai',    'gpt-4.1-nano',           'OpenAI',    'GPT-4.1 nano',           0.10,  0.40,  0.025, NULL,  NULL,  0.5, '2025-01-01T00:00:00Z', NULL),
('openai',    'o3',                     'OpenAI',    'o3',                     2.00,  8.00,  0.50,  NULL,  NULL,  0.5, '2025-01-01T00:00:00Z', NULL),
('openai',    'o4-mini',                'OpenAI',    'o4-mini',                1.10,  4.40,  0.275, NULL,  NULL,  0.5, '2025-01-01T00:00:00Z', NULL),
('openai',    'text-embedding-3-small', 'OpenAI',    'Embedding 3 small',      0.02,  0.00,  NULL,  NULL,  NULL,  0.5, '2025-01-01T00:00:00Z', NULL),
('anthropic', 'claude-opus-4-1',        'Anthropic', 'Claude Opus 4.1',        15.00, 75.00, 1.50,  18.75, 30.00, 0.5, '2025-01-01T00:00:00Z', NULL),
('anthropic', 'claude-sonnet-4-5',      'Anthropic', 'Claude Sonnet 4.5',      3.00,  15.00, 0.30,  3.75,  6.00,  0.5, '2025-01-01T00:00:00Z', NULL),
('anthropic', 'claude-sonnet-4',        'Anthropic', 'Claude Sonnet 4',        3.00,  15.00, 0.30,  3.75,  6.00,  0.5, '2025-01-01T00:00:00Z', NULL),
('anthropic', 'claude-haiku-4-5',       'Anthropic', 'Claude Haiku 4.5',       1.00,  5.00,  0.10,  1.25,  2.00,  0.5, '2025-01-01T00:00:00Z', NULL),
('anthropic', 'claude-3-5-haiku',       'Anthropic', 'Claude 3.5 Haiku',       0.80,  4.00,  0.08,  1.00,  1.60,  0.5, '2025-01-01T00:00:00Z', NULL),
('google',    'gemini-2.5-pro',         'Google',    'Gemini 2.5 Pro',         1.25,  10.00, 0.125, NULL,  NULL,  0.5, '2025-01-01T00:00:00Z', NULL),
('google',    'gemini-2.5-flash',       'Google',    'Gemini 2.5 Flash',       0.30,  2.50,  0.03,  NULL,  NULL,  0.5, '2025-01-01T00:00:00Z', NULL),
('google',    'gemini-2.5-flash-lite',  'Google',    'Gemini 2.5 Flash-Lite',  0.10,  0.40,  0.01,  NULL,  NULL,  0.5, '2025-01-01T00:00:00Z', NULL)
ON CONFLICT (provider, model, effective_from) DO NOTHING;
