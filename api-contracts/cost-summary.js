response = {
    "cards": [
        {
            "card_type": "provider",
            "provider_id": "string",
            "total_cost": "number",
            "delta_from_last_period": "number",
            "model_breakdown": [
                {
                    "delta_from_last_period": "number",
                    "model_name": "string",
                    "total_cost": "number"
                },
                {
                    "delta_from_last_period": "number",
                    "model_name": "string",
                    "total_cost": "number"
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
                    "delta_from_last_period": "number"
                },
                {
                    "dimension_value": "string",
                    "cost": "number",
                    "delta_from_last_period": "number"
                },
                {
                    "dimension_value": "string",
                    "cost": "number",
                    "delta_from_last_period": "number"
                },
                {
                    "dimension_value": "string",
                    "cost": "number",
                    "delta_from_last_period": "number"
                }
            ]
        }
    ]
}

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