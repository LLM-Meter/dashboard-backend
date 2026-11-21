CREATE TABLE IF NOT EXISTS llm_meter.top_cost_by_dimension_graphs (
    id BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES llm_meter.customers(id) ON DELETE CASCADE,
    graph_name VARCHAR(255) NOT NULL,
    group_by_dimension VARCHAR(255) NOT NULL,
    index INTEGER NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    UNIQUE (customer_id, index)
);

CREATE INDEX IF NOT EXISTS idx_top_cost_by_dimension_graphs_customer_id ON llm_meter.top_cost_by_dimension_graphs(customer_id);
