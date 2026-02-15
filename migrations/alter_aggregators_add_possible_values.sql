ALTER TABLE llm_meter.aggregators
ADD COLUMN IF NOT EXISTS possible_values TEXT[];
