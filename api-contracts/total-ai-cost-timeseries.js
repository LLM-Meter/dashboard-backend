// GET /api/v1/dashboard/total-cost-timeseries?start_date=2026-02-01&end_date=2026-02-15
// One point per UTC day in the inclusive range, ascending; days without spend have cost 0.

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
                "date": "2026-02-01",
                "cost": 100
            },
            {
                "date": "2026-02-02",
                "cost": 200
            }
        ]
    }
}
