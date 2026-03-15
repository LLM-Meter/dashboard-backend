ALTER TABLE llm_meter.aggregators
ADD COLUMN IF NOT EXISTS display_name VARCHAR(255);
