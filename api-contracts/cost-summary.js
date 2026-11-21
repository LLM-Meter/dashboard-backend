// POST /api/v1/dashboard/cost-overview
// start_date/end_date are inclusive UTC days (YYYY-MM-DD, at most 366 days apart); 1–5 cards.
// delta_from_last_period is null when the previous period (same length, immediately before) had no spend.
// A provider card's model_breakdown may end with a {"model_name": "other"} row for spend not attributed
// to a known model of that provider (e.g. unpriced models).

request = {
    "start_date": "2026-01-01",
    "end_date": "2026-01-31",
    "cards": [
        {
            "card_type": "provider",
            "provider_name": "string",
        },
        {
            "card_type": "dimension",
            "dimension_name": "string",
        }
    ]
}

response = {
    "success": true,
    "data": {
        "cards": [
            {
                "card_type": "provider",
                "provider_id": "string",
                "total_cost": "number",
                "delta_from_last_period": "number | null",
                "model_breakdown": [
                    {
                        "model_name": "string",
                        "total_cost": "number",
                        "delta_from_last_period": "number | null"
                    },
                    {
                        "model_name": "other",
                        "total_cost": "number",
                        "delta_from_last_period": null
                    }
                ]
            },
            {
                "card_type": "dimension",
                "dimension": "string",
                "dimension_value_costs": [
                    {
                        "dimension_value": "string",
                        "cost": "number",
                        "delta_from_last_period": "number | null"
                    }
                ]
            }
        ]
    }
}
