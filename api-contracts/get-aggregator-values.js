// GET /api/v1/dashboard/aggregators/{name}/values
// Values of one of the customer's aggregators: those seen in the last 90 UTC days plus the
// aggregator's possible_values. Sorted ascending, de-duplicated, at most 500; [] when none.
// 404 { "success": false, "error": "Dimension not found" } when name is not one of the customer's aggregators.
request = {
    "name": "feature"
}

response = {
    "success": true,
    "data": {
        "values": ["chat", "search"]
    }
}
