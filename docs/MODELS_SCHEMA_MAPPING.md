# Models to Database Schema Mapping

This document shows how Go models map to database tables. **Models are manually maintained** - no code generation tools.

## 📋 Table of Contents
1. [Customers](#customers)
2. [Aggregators](#aggregators)
3. [Usage Events](#usage-events)
4. [LLM Models](#llm-models)
5. [Daily Cost Aggregations](#daily-cost-aggregations)
6. [Aggregation Watermark](#aggregation-watermark)

---

## Customers

**File:** `models/customers.model.go`

```go
type Customer struct {
    ID           int64     `json:"id"`
    Name         string    `json:"name"`
    Email        string    `json:"email"`
    Phone        *string   `json:"phone,omitempty"`        // Nullable
    Address      *string   `json:"address,omitempty"`      // Nullable
    City         *string   `json:"city,omitempty"`         // Nullable
    State        *string   `json:"state,omitempty"`        // Nullable
    Zip          *string   `json:"zip,omitempty"`          // Nullable
    Country      *string   `json:"country,omitempty"`      // Nullable
    APIKey       string    `json:"api_key"`
    APIKeySecret string    `json:"-"`                      // Not in JSON response
    CreatedAt    time.Time `json:"created_at"`
    UpdatedAt    time.Time `json:"updated_at"`
}
```

**Database:**
- Table: `customers`
- Primary Key: `id` (BIGSERIAL)
- Unique: `email`, `api_key`

---

## Aggregators

**File:** `models/aggregators.model.go`

```go
type Aggregator struct {
    ID         int64   `json:"id"`
    Name       string  `json:"name"`
    CustomerID *int64  `json:"customer_id,omitempty"`  // Nullable FK
}
```

**Database:**
- Table: `aggregators`
- Primary Key: `id` (BIGSERIAL)
- Foreign Key: `customer_id` → `customers(id)` ON DELETE CASCADE

---

## Usage Events

**File:** `models/usage_events.model.go`

```go
type UsageEvent struct {
    ID           int64           `json:"id"`
    Timestamp    time.Time       `json:"timestamp"`
    Model        string          `json:"model"`
    ProviderID   *string         `json:"provider_id,omitempty"`  // Nullable
    CustomerID   int64           `json:"customer_id"`
    InputTokens  int64           `json:"input_tokens"`
    OutputTokens int64           `json:"output_tokens"`
    Cost         float64         `json:"cost"`
    Currency     string          `json:"currency"`
    Aggregators  json.RawMessage `json:"aggregators"`            // JSONB in DB
}
```

**Database:**
- Table: `usage_events` (append-only)
- Primary Key: `id` (BIGSERIAL)
- Foreign Key: `customer_id` → `customers(id)` ON DELETE CASCADE
- JSONB column: `aggregators` stores `{"key1": "value1", "key2": "value2"}`

**Notes:**
- Use `json.RawMessage` for JSONB columns
- Table is designed to be append-only (no updates/deletes)

---

## LLM Models

**File:** `models/llm_models.model.go`

```go
type LLMModel struct {
    Provider        string     `json:"provider"`
    Model           string     `json:"model"`
    InputCostPer1M  float64    `json:"input_cost_per_1m"`
    OutputCostPer1M float64    `json:"output_cost_per_1m"`
    EffectiveFrom   time.Time  `json:"effective_from"`
    EffectiveTo     *time.Time `json:"effective_to"`  // Nullable
}
```

**Database:**
- Table: `llm_model`
- Primary Key: `(provider, model, effective_from)` (composite)
- Stores pricing history with temporal validity

---

## Daily Cost Aggregations

**File:** `models/daily_cost_aggregations.model.go`

```go
type DailyCostAggregation struct {
    CustomerID      int64     `json:"customer_id"`
    Date            time.Time `json:"date"`
    AggregatorName  string    `json:"aggregator_name"`
    AggregatorValue string    `json:"aggregator_value"`
    Cost            float64   `json:"cost"`
    OutputTokens    int64     `json:"output_tokens"`
    InputTokens     int64     `json:"input_tokens"`
    Currency        string    `json:"currency"`
    AggregatorID    *int64    `json:"aggregator_id"`  // Nullable FK
    CreatedAt       time.Time `json:"created_at"`
    UpdatedAt       time.Time `json:"updated_at"`
}
```

**Database:**
- Table: `daily_cost_aggregations`
- Primary Key: `(customer_id, date, aggregator_name, aggregator_value)` (composite)
- Foreign Keys:
  - `customer_id` → `customers(id)` ON DELETE CASCADE
  - `aggregator_id` → `aggregators(id)` ON DELETE SET NULL

**Notes:**
- No `id` field - uses composite primary key
- Updated via `ON CONFLICT DO UPDATE` (upsert)

---

## Aggregation Watermark

**File:** `models/aggregation_watermark.model.go`

```go
type AggregationWatermark struct {
    AggregationName string     `json:"aggregation_name"`
    CustomerID      int64      `json:"customer_id"`
    AggregatorName  string     `json:"aggregator_name"`
    LastProcessedAt time.Time  `json:"last_processed_at"`  // MAX event timestamp
    EventsProcessed int64      `json:"events_processed"`
    LastRunAt       *time.Time `json:"last_run_at,omitempty"`  // Wall clock time
    CreatedAt       time.Time  `json:"created_at"`
    UpdatedAt       time.Time  `json:"updated_at"`
}
```

**Database:**
- Table: `aggregation_watermark`
- Primary Key: `(aggregation_name, customer_id, aggregator_name)` (composite)
- Tracks processing progress per customer + aggregator combination

**Notes:**
- `LastProcessedAt` = MAX event timestamp processed (event time)
- `LastRunAt` = Wall clock time of last job run

---

## 🔧 Working with Nullable Fields

### Scanning from Database
```go
var customer models.Customer
err := db.QueryRow(ctx, query).Scan(
    &customer.ID,
    &customer.Name,
    &customer.Email,
    &customer.Phone,    // *string handles NULL
    &customer.Address,  // *string handles NULL
    // ...
)
```

### Inserting to Database
```go
phone := "123-456-7890"
customer := models.Customer{
    Name:  "John Doe",
    Email: "john@example.com",
    Phone: &phone,  // Pass pointer
    // Or: Phone: nil for NULL
}
```

---

## 📝 Maintenance Guidelines

1. **When adding a new field:**
   - Update the model struct
   - Add migration SQL
   - Update any affected queries

2. **Nullable vs Required:**
   - Use `*Type` for nullable database columns
   - Use `Type` for NOT NULL columns

3. **JSONB Handling:**
   - Use `json.RawMessage` for JSONB columns
   - Marshal/unmarshal as needed in application code

4. **Composite Keys:**
   - No separate `id` field
   - Order fields to match PRIMARY KEY order
   - Use all key fields in queries

---

## ✅ Validation

Build test:
```bash
make build
```

All models are now correctly aligned with database schema!

