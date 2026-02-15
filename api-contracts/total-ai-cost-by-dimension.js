request = {
    "start_date": "2026-02-01",
    "end_date": "2026-02-15",
    "dimension": "provider"
}

response = {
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
                    cost: 100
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
                    cost: 100
                }
            ]
        }
    ]
}