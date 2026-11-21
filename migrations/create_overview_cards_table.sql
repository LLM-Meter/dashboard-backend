CREATE TABLE IF NOT EXISTS llm_meter.overview_cards (
    id BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES llm_meter.customers(id) ON DELETE CASCADE,
    card_type VARCHAR(50) NOT NULL CHECK (card_type IN ('provider', 'dimension')),
    card_name VARCHAR(255) NOT NULL,
    provider_name VARCHAR(64),
    group_by_dimension VARCHAR(255),
    index INTEGER NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    UNIQUE (customer_id, index),
    CHECK (
        (card_type = 'provider'  AND provider_name IS NOT NULL AND group_by_dimension IS NULL) OR
        (card_type = 'dimension' AND group_by_dimension IS NOT NULL AND provider_name IS NULL)
    )
);

CREATE INDEX IF NOT EXISTS idx_overview_cards_customer_id ON llm_meter.overview_cards(customer_id);
