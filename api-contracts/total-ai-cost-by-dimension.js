// GET /api/v1/dashboard/total-ai-cost-by-dimension?start_date=2026-02-01&end_date=2026-02-15&dimension=provider
// Ordered by total_cost desc (ties by name), followed by the aggregator's possible values with no spend.

request = {
    query: {
        "start_date": "2026-02-01",
        "end_date": "2026-02-15",
        "dimension": "provider"
    }
}

response = {
    "success": true,
    "data": {
        "total_cost": [
            {
                "dimension_value": "openai",
                "total_cost": 300
            },
            {
                "dimension_value": "anthropic",
                "total_cost": 100
            },
            {
                "dimension_value": "google",
                "total_cost": 0
            }
        ]
    }
}
