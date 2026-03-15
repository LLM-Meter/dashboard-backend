ALTER TABLE llm_meter.llm_model
ADD COLUMN IF NOT EXISTS provider_display_name TEXT,
ADD COLUMN IF NOT EXISTS model_display_name TEXT;
