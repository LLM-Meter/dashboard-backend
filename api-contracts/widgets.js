// Saved dashboard widgets. kind is the dashboard section; type picks how the widget's data is
// built; settings holds the type's inputs (unused settings must be empty).
//
//   kind                          type                    settings
//   overview_card                 provider                { provider }
//   overview_card                 dimension               { dimension }
//   timeseries_graph              by_dimension            { dimension }
//   top_cost_by_dimension_graph   top_cost_by_dimension   { dimension }
//
// Data for a widget: GET /api/v1/dashboard/widgets/{id}/data (see widget-data-*.js).

// GET /api/v1/dashboard/widgets — ordered by kind, then index
response = {
    "success": true,
    "data": {
        "widgets": [
            {
                "id": 1,
                "customer_id": 7,
                "kind": "overview_card",
                "type": "provider",
                "name": "OpenAI Total Spend",
                "settings": { "provider": "openai" },
                "index": 0,
                "created_at": "2026-11-22T10:00:00Z",
                "updated_at": "2026-11-22T10:00:00Z"
            }
        ]
    }
}

// POST /api/v1/dashboard/widgets → 201, { "widget": { ...as above } }
// provider is stored trimmed and lowercased. index defaults to after the last widget of the
// same kind; a taken index is 409.
request = {
    "kind": "timeseries_graph",
    "type": "by_dimension",
    "name": "Cost by Feature",
    "settings": { "dimension": "feature" },
    "index": 0 // optional
}

// DELETE /api/v1/dashboard/widgets/{id} → 204, or 404 if it doesn't exist
