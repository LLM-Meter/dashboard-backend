-- ============================================================================
-- Seed Data for LLM Meter Dashboard
-- ============================================================================

-- Common LLM models with pricing
INSERT INTO llm_meter.llm_model (provider, model, input_cost_per_1m, output_cost_per_1m, effective_from, effective_to) VALUES
('openai', 'gpt-4o', 5.00, 15.00, '2024-05-13 00:00:00Z', NULL),
('openai', 'gpt-4-turbo', 10.00, 30.00, '2023-11-06 00:00:00Z', NULL),
('openai', 'gpt-3.5-turbo', 0.50, 1.50, '2024-01-25 00:00:00Z', NULL),
('anthropic', 'claude-3-opus-20240229', 15.00, 75.00, '2024-03-04 00:00:00Z', NULL),
('anthropic', 'claude-3-sonnet-20240229', 3.00, 15.00, '2024-03-04 00:00:00Z', NULL),
('anthropic', 'claude-3-haiku-20240307', 0.25, 1.25, '2024-03-14 00:00:00Z', NULL),
('google', 'gemini-pro', 0.125, 0.375, '2023-12-13 00:00:00Z', NULL),
('google', 'gemini-1.5-flash', 0.35, 1.05, '2024-05-14 00:00:00Z', NULL)
ON CONFLICT (provider, model, effective_from) DO NOTHING;

