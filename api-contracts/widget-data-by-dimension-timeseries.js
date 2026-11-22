// GET /api/v1/dashboard/widgets/{id}/data?start_date=2026-02-01&end_date=2026-02-15
// For widgets of kind "timeseries_graph", type "by_dimension" (here settings.dimension = "provider").
// Days are ascending. Every day lists every value in the same order: values with spend by total cost
// (desc, ties by name), then the aggregator's remaining possible values. Missing costs are 0.

request = {
    query: {
        "start_date": "2026-02-01",
        "end_date": "2026-02-15"
    }
}

response = {
    "success": true,
    "data": {
        "cost_timeseries": [
            {
                date: "2026-02-01",
                dimension_values: [
                    {
                        dimension_value: "openai",
                        cost: 100
                    },
                    {
                        dimension_value: "anthropic",
                        cost: 100
                    },
                    {
                        dimension_value: "google",
                        cost: 0
                    }
                ]
            },
            {
                date: "2026-02-02",
                dimension_values: [
                    {
                        dimension_value: "openai",
                        cost: 100
                    },
                    {
                        dimension_value: "anthropic",
                        cost: 100
                    },
                    {
                        dimension_value: "google",
                        cost: 0
                    }
                ]
            }
        ]
    }
}
