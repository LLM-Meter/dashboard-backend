// GET /api/v1/dashboard/models
// Returns only the current (open) price version of each model. Prices are USD per 1M tokens.
// Null cache prices fall back to input_cost_per_1m (cache_write_1h falls back to cache_write first).

request = {}

response = {
    "success": true,
    "data": {
        "models": [
            {
                "provider": "openai",
                "model": "gpt-4o",
                "provider_display_name": "OpenAI",
                "model_display_name": "GPT-4o",
                "input_cost_per_1m": 2.5,
                "output_cost_per_1m": 10,
                "cached_input_cost_per_1m": 1.25,
                "cache_write_cost_per_1m": null,
                "cache_write_1h_cost_per_1m": null,
                "batch_multiplier": 0.5,
                "effective_from": "2025-01-01T00:00:00Z",
                "effective_to": null
            }
        ]
    }
}
