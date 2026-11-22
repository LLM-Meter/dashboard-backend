// GET /api/v1/dashboard/widgets/{id}/data?start_date=2026-01-01&end_date=2026-01-31
// For widgets of kind "overview_card". The response is one card, shaped by the widget's type.
// start_date/end_date are inclusive UTC days (YYYY-MM-DD, at most 366 days apart).
// delta_from_last_period is null when the previous period (same length, immediately before) had no spend.
// A provider card's model_breakdown may end with a {"model_name": "other"} row for spend not attributed
// to a known model of that provider (e.g. unpriced models).

request = {
    query: {
        "start_date": "2026-01-01",
        "end_date": "2026-01-31"
    }
}

// type "provider"
response = {
    "success": true,
    "data": {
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
    }
}

// type "dimension"
response = {
    "success": true,
    "data": {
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
}
