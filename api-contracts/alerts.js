// Cost alerts. An alert rule is a condition on spend; an alert is one firing of a rule.
// A rule fires at most once per period (day, week Monday–Sunday, month; all UTC).
// Every endpoint needs Authorization: Bearer <session token>.
//
//   type             required settings                    optional settings                     period
//   budget_percent   budget_amount (0<x≤1e9), percent     dimension + value                     day | week | month
//                    (0<x≤1000)
//   spend_amount     amount (0<x≤1e9)                     dimension + value                     day | week | month
//   cost_spike       percent (0<x≤10000)                  min_daily_cost (0≤x≤1e9, default 1),  omitted or day
//                                                         baseline (day | week | month,
//                                                         default week), dimension + value
//
// cost_spike compares today's cost with its baseline: day = yesterday's cost, week = average daily
// cost of the previous 7 days, month = of the previous 30 days. Responses always include baseline.
// Settings not listed for a type are rejected ("settings.<f> must be empty for <type> rules").
// dimension must be one of the customer's aggregator names; value is lowercased for provider.
//
// Creating a rule, or updating an enabled one, evaluates it immediately: it may fire an alert or resolve
// one (condition_cleared, period_ended). Updating with enabled: false resolves its open alerts
// (rule_disabled). Deleting a rule deletes its alerts. Refetch rules, alerts and the summary after
// every mutation.

// GET /api/v1/alerts/rules — ordered by id; [] when none
response = {
    "success": true,
    "data": {
        "rules": [
            {
                "id": 7,
                "name": "80% of monthly budget",
                "type": "budget_percent",
                "severity": "critical",
                "period": "month",
                "settings": { "budget_amount": 1000, "percent": 80 },
                "enabled": true,
                "created_at": "2026-11-22T13:40:00Z",
                "updated_at": "2026-11-22T13:40:00Z",
                "has_open_alert": true,                       // read-only
                "last_triggered_at": "2026-11-22T13:40:00Z"   // read-only, null if never fired
            },
            {
                "id": 8,
                "name": "OpenAI daily spike over 35%",
                "type": "cost_spike",
                "severity": "warning",
                "period": "day",
                "settings": { "percent": 35, "min_daily_cost": 1, "baseline": "week", "dimension": "provider", "value": "openai" },
                "enabled": true,
                "created_at": "2026-11-22T13:41:00Z",
                "updated_at": "2026-11-22T13:41:00Z",
                "has_open_alert": false,
                "last_triggered_at": null
            }
        ]
    }
}

// POST /api/v1/alerts/rules → 201, { "rule": { ...as above } }
// 409 { "success": false, "error": "You can have at most 50 alert rules" }
request = {
    "name": "80% of monthly budget",   // required, ≤255, trimmed
    "type": "budget_percent",          // required, cannot change later
    "severity": "critical",            // warning | critical
    "period": "month",                 // required for budget_percent/spend_amount; omit or "day" for cost_spike
    "enabled": true,                   // optional, default true
    "settings": { "budget_amount": 1000, "percent": 80 }
}
response = {
    "success": true,
    "data": {
        "rule": {
            "id": 7,
            "name": "80% of monthly budget",
            "type": "budget_percent",
            "severity": "critical",
            "period": "month",
            "settings": { "budget_amount": 1000, "percent": 80 },
            "enabled": true,
            "created_at": "2026-11-22T13:40:00Z",
            "updated_at": "2026-11-22T13:40:00Z",
            "has_open_alert": true,
            "last_triggered_at": "2026-11-22T13:40:00Z"
        }
    }
}

// Validation: struct tags are checked first and returned alone...
request = { "name": " ", "type": "spend_amount", "severity": "high", "settings": { "percent": 5 } }
response = {
    "success": false,
    "errors": [{ "field": "Severity", "message": "Severity must be one of: warning critical" }]
}
// ...then the service returns all its errors at once (same body with "severity": "warning"):
response = {
    "success": false,
    "errors": [
        { "field": "Name", "message": "Name is required" },
        { "field": "Period", "message": "Period is required for spend_amount rules" },
        { "field": "settings.amount", "message": "settings.amount is required for spend_amount rules" },
        { "field": "settings.percent", "message": "settings.percent must be empty for spend_amount rules" }
    ]
}

// cost_spike against yesterday; an unknown baseline is
// 400 { "field": "settings.baseline", "message": "settings.baseline must be one of: day week month" }
request = { "name": "Daily spike over 50% vs yesterday", "type": "cost_spike", "severity": "warning", "settings": { "percent": 50, "baseline": "day" } }
// → rule.settings = { "percent": 50, "min_daily_cost": 1, "baseline": "day" }
// When it fires: "Today's cost $90.00 is 50% above yesterday's cost of $60.00."
// (baseline month: "... above the 30-day daily average of $60.00.")

// PUT /api/v1/alerts/rules/{id} → 200, { "rule": { ... } }  (full replace, same body as POST)
// 400 validation, or { "error": "Invalid ID" }; 404 { "error": "Alert rule not found" }
// Changing type → 400 { "field": "Type", "message": "Type cannot be changed; create a new rule instead" }
request = {
    "name": "80% of monthly budget",
    "type": "budget_percent",
    "severity": "critical",
    "period": "month",
    "enabled": false,
    "settings": { "budget_amount": 1000, "percent": 80 }
}
response = {
    "success": true,
    "data": {
        "rule": {
            "id": 7,
            "name": "80% of monthly budget",
            "type": "budget_percent",
            "severity": "critical",
            "period": "month",
            "settings": { "budget_amount": 1000, "percent": 80 },
            "enabled": false,
            "created_at": "2026-11-22T13:40:00Z",
            "updated_at": "2026-11-22T14:00:00Z",
            "has_open_alert": false,                      // its open alert is now resolved / rule_disabled
            "last_triggered_at": "2026-11-22T13:40:00Z"
        }
    }
}

// DELETE /api/v1/alerts/rules/{id} → 204 (also deletes the rule's alerts)
// 400 { "error": "Invalid ID" }; 404 { "error": "Alert rule not found" }

// GET /api/v1/alerts?status=open&limit=2&before_id= — newest first
//   status:    open | resolved | all (default all)
//   limit:     1..200 (default 50)
//   before_id: positive int, the previous page's next_cursor
// next_cursor is the last alert's id when the page is full, else null.
// 400 errors: status "status must be one of: open resolved all", limit "limit must be between 1 and 200",
//             before_id "before_id must be a positive integer"
response = {
    "success": true,
    "data": {
        "alerts": [
            {
                "id": 31,
                "rule_id": 7,
                "title": "80% of monthly budget",
                "message": "Spent $812.40 of $1000.00 monthly budget (81%).",
                "severity": "critical",
                "status": "open",
                "period_start": "2026-11-01",
                "observed_value": 812.4,
                "threshold_value": 800,
                "triggered_at": "2026-11-22T05:12:00Z",
                "resolved_at": null,
                "resolved_reason": null
            },
            {
                "id": 29,
                "rule_id": 8,
                "title": "OpenAI daily spike over 35%",
                "message": "Today's cost $85.20 is 42% above the 7-day daily average of $60.00. Scope: provider = openai.",
                "severity": "warning",
                "status": "open",
                "period_start": "2026-11-22",
                "observed_value": 85.2,
                "threshold_value": 81,
                "triggered_at": "2026-11-22T04:45:00Z",
                "resolved_at": null,
                "resolved_reason": null
            }
        ],
        "next_cursor": 29
    }
}
// GET /api/v1/alerts?status=open&limit=2&before_id=29
response = { "success": true, "data": { "alerts": [], "next_cursor": null } }

// GET /api/v1/alerts/summary — "this month" = since the 1st of the current UTC month
response = {
    "success": true,
    "data": {
        "open_count": 2,
        "open_critical_count": 1,
        "enabled_rule_count": 4,
        "rule_count": 5,
        "triggered_this_month": 3
    }
}

// POST /api/v1/alerts/{id}/resolve → 200 (no request body)
// 400 { "error": "Invalid ID" }; 404 { "error": "Alert not found" } (also another customer's alert);
// 409 { "error": "Alert is already resolved" }
response = {
    "success": true,
    "data": {
        "alert": {
            "id": 31,
            "rule_id": 7,
            "title": "80% of monthly budget",
            "message": "Spent $812.40 of $1000.00 monthly budget (81%).",
            "severity": "critical",
            "status": "resolved",
            "period_start": "2026-11-01",
            "observed_value": 812.4,
            "threshold_value": 800,
            "triggered_at": "2026-11-22T05:12:00Z",
            "resolved_at": "2026-11-22T14:02:11Z",
            "resolved_reason": "manual"   // manual | period_ended | condition_cleared | rule_disabled
        }
    }
}
