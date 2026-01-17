# LLM Meter API Quick Start Guide

This guide shows you how to start using the LLM Meter API to track your LLM usage and costs.

## Prerequisites

- LLM Meter service running at `http://localhost:8080`
- `curl` or any HTTP client

## Step 1: Register a New Customer

First, create a customer account to get your API key.

### Request

```bash
curl -X POST http://localhost:8080/api/v1/customers/register \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Acme Corporation",
    "email": "api@acme.com",
    "phone": "+1-555-0100",
    "city": "San Francisco",
    "state": "CA",
    "country": "USA"
  }'
```

### Response

```json
{
  "customer": {
    "id": 1,
    "name": "Acme Corporation",
    "email": "api@acme.com",
    "phone": "+1-555-0100",
    "city": "San Francisco",
    "state": "CA",
    "country": "USA",
    "is_active": true,
    "created_at": "2026-01-10T19:00:00Z",
    "updated_at": "2026-01-10T19:00:00Z"
  },
  "api_key": "llm_rOI91MCOVhfvOC5-6eLj7d_ON62Y3TZnWM4Ffo4Jvjo=",
  "message": "Customer registered successfully. Please save your API key securely."
}
```

**⚠️ Important:** Save your API key securely! It cannot be retrieved later (only regenerated).

---

## Step 2: Track LLM Usage Events

Now you can track your LLM API calls by posting usage events.

### Basic Usage Event

```bash
curl -X POST http://localhost:8080/api/v1/usage-events \
  -H "Authorization: Bearer llm_rOI91MCOVhfvOC5-6eLj7d_ON62Y3TZnWM4Ffo4Jvjo=" \
  -H "Content-Type: application/json" \
  -d '{
    "timestamp": "2026-01-10T19:05:00Z",
    "model": "gpt-4-turbo",
    "provider_id": "openai",
    "input_tokens": 1000,
    "output_tokens": 500,
    "aggregators": {
      "team": "engineering",
      "project": "chatbot",
      "environment": "production"
    }
  }'
```

### Response

```json
{
  "id": 1,
  "timestamp": "2026-01-10T19:05:00Z",
  "model": "gpt-4-turbo",
  "provider_id": "openai",
  "customer_id": 1,
  "input_tokens": 1000,
  "output_tokens": 500,
  "cost": 0.025,
  "currency": "USD",
  "aggregators": {
    "team": "engineering",
    "project": "chatbot",
    "environment": "production",
    "gpt-4-turbo": "gpt-4-turbo"
  }
}
```

**Note:** 
- The `timestamp` field is **required** and must be in ISO 8601 format (e.g., `2026-01-10T19:05:00Z`)
- The `cost` is automatically calculated based on model pricing
- The model name is automatically added as an aggregator

---

## More Examples

### Track GPT-3.5 Turbo Usage

```bash
curl -X POST http://localhost:8080/api/v1/usage-events \
  -H "Authorization: Bearer YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "timestamp": "2026-01-10T19:10:00Z",
    "model": "gpt-3.5-turbo",
    "provider_id": "openai",
    "input_tokens": 500,
    "output_tokens": 250,
    "aggregators": {
      "team": "support",
      "service": "customer-chat"
    }
  }'
```

### Track Claude Usage

```bash
curl -X POST http://localhost:8080/api/v1/usage-events \
  -H "Authorization: Bearer YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "timestamp": "2026-01-10T19:15:00Z",
    "model": "claude-3-sonnet-20240229",
    "provider_id": "anthropic",
    "input_tokens": 2000,
    "output_tokens": 1000,
    "aggregators": {
      "team": "data-science",
      "project": "ml-training",
      "environment": "development"
    }
  }'
```

### Track with Specific Timestamp

For batch processing or historical data, specify the exact timestamp when the LLM call occurred:

```bash
curl -X POST http://localhost:8080/api/v1/usage-events \
  -H "Authorization: Bearer YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "timestamp": "2026-01-10T15:30:00Z",
    "model": "gpt-4o",
    "provider_id": "openai",
    "input_tokens": 3000,
    "output_tokens": 1500,
    "aggregators": {
      "team": "engineering",
      "project": "api",
      "environment": "staging"
    }
  }'
```

---

## Step 3: Query Cost Aggregations

After your events are processed (runs every 1 minute), you can query aggregated costs.

### Get Top Costs by Team

```bash
curl -X GET "http://localhost:8080/api/v1/dashboard/top-costs?aggregator_name=team&limit=5" \
  -H "Authorization: Bearer YOUR_API_KEY"
```

### Response

```json
{
  "success": true,
  "data": {
    "count": 3,
    "items": [
      {
        "customer_id": 1,
        "date": "2026-01-10T00:00:00Z",
        "aggregator_name": "team",
        "aggregator_value": "engineering",
        "aggregator_type": "metric",
        "cost": 125.50,
        "input_tokens": 50000,
        "output_tokens": 25000,
        "currency": "USD",
        "created_at": "2026-01-10T19:00:00Z",
        "updated_at": "2026-01-10T19:05:00Z"
      },
      {
        "aggregator_name": "team",
        "aggregator_value": "data-science",
        "aggregator_type": "metric",
        "cost": 89.25,
        "input_tokens": 35000,
        "output_tokens": 18000
      },
      {
        "aggregator_name": "team",
        "aggregator_value": "support",
        "aggregator_type": "metric",
        "cost": 12.50,
        "input_tokens": 10000,
        "output_tokens": 5000
      }
    ]
  }
}
```

### Get Top Costs by Project

```bash
curl -X GET "http://localhost:8080/api/v1/dashboard/top-costs?aggregator_name=project&limit=10" \
  -H "Authorization: Bearer YOUR_API_KEY"
```

### Get Top Costs by Model

```bash
curl -X GET "http://localhost:8080/api/v1/dashboard/top-costs?aggregator_name=gpt-4-turbo&limit=5" \
  -H "Authorization: Bearer YOUR_API_KEY"
```

### Filter by Date Range

```bash
curl -X GET "http://localhost:8080/api/v1/dashboard/top-costs?aggregator_name=team&start_date=2026-01-01&end_date=2026-01-31&limit=10" \
  -H "Authorization: Bearer YOUR_API_KEY"
```

---

## Supported Models

### OpenAI
- `gpt-4o` - $5/$15 per 1M tokens (input/output)
- `gpt-4-turbo` - $10/$30 per 1M tokens
- `gpt-3.5-turbo` - $0.50/$1.50 per 1M tokens

### Anthropic
- `claude-3-opus-20240229` - $15/$75 per 1M tokens
- `claude-3-sonnet-20240229` - $3/$15 per 1M tokens
- `claude-3-haiku-20240307` - $0.25/$1.25 per 1M tokens

### Google
- `gemini-pro` - $0.125/$0.375 per 1M tokens
- `gemini-1.5-flash` - $0.35/$1.05 per 1M tokens

---

## Aggregators

Aggregators are custom dimensions you can use to slice and analyze your costs. Common examples:

- **team** - Which team is using the LLM (e.g., "engineering", "support", "sales")
- **project** - Which project (e.g., "chatbot", "analytics", "summarizer")
- **environment** - Which environment (e.g., "production", "staging", "development")
- **service** - Which service (e.g., "api", "web", "mobile")
- **user** - Which user or customer
- **feature** - Which feature (e.g., "autocomplete", "translation", "sentiment")

You can use any aggregator names and values that make sense for your use case. The model name is automatically added as an aggregator with type "model".

---

## Error Handling

### 401 Unauthorized

```json
{
  "error": "Unauthorized"
}
```

**Solution:** Check that your API key is correct and included in the Authorization header as `Bearer YOUR_API_KEY`.

### 400 Bad Request

```json
{
  "error": "Invalid request body or validation errors",
  "validation_errors": [
    {
      "field": "timestamp",
      "message": "timestamp is required"
    },
    {
      "field": "input_tokens",
      "message": "input_tokens is required"
    }
  ]
}
```

**Solution:** Check the validation errors and fix your request body. Common issues:
- Missing required fields: `timestamp`, `model`, `provider_id`, `input_tokens`, `output_tokens`, `aggregators`
- Invalid timestamp format (must be ISO 8601: `YYYY-MM-DDTHH:MM:SSZ`)

### 500 Internal Server Error

```json
{
  "error": "model gpt-5 is not supported"
}
```

**Solution:** Make sure you're using a supported model from the list above.

---

## Best Practices

1. **Save your API key securely** - Store it in environment variables or a secrets manager
2. **Use meaningful aggregators** - Choose aggregators that help you understand your costs
3. **Track all LLM calls** - Post an event for every LLM API call in your application
4. **Use accurate timestamps** - Always include the actual timestamp when the LLM call occurred (required in ISO 8601 format)
5. **Monitor regularly** - Check your top costs dashboard frequently to identify expensive operations

---

## Next Steps

- View aggregated costs in the dashboard
- Set up alerts for high-cost operations
- Analyze usage patterns by team, project, or model
- Optimize your LLM usage based on cost insights
