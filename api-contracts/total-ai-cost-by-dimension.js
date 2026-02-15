request = {
    "start_date": "2026-02-01",
    "end_date": "2026-02-15",
    "dimension": "provider"
}


response = {
    "total_cost": [
        {
            "dimension_value": "openai",
            "total_cost": 100
        },
        {
            "dimension_value": "anthropic",
            "total_cost": 100
        },
        {
            "dimension_value": "google",
            "total_cost": 100
        }
    ]
}