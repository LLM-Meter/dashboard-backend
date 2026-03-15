CREATE TABLE IF NOT EXISTS llm_meter.overview_cards (
    id BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES llm_meter.customers(id),
    card_type VARCHAR(50) NOT NULL CHECK (card_type IN ('provider', 'dimension')),
    card_name VARCHAR(255) NOT NULL,
    group_by_dimension VARCHAR(255),
    index INTEGER NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    UNIQUE (customer_id, index)
);

CREATE INDEX IF NOT EXISTS idx_overview_cards_customer_id ON llm_meter.overview_cards(customer_id);
