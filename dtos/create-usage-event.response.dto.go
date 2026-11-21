package dtos

const (
	UsageEventStatusAccepted  = "accepted"
	UsageEventStatusDuplicate = "duplicate"
	UsageEventStatusRejected  = "rejected"
)

type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type UsageEventResult struct {
	Index       *int         `json:"index,omitempty"` // only in batch
	EventID     *string      `json:"event_id"`
	Status      string       `json:"status"`
	Cost        *float64     `json:"cost,omitempty"`
	CostSource  *string      `json:"cost_source,omitempty"`
	PricedModel *string      `json:"priced_model"`
	Errors      []FieldError `json:"errors,omitempty"`
}

type UsageEventBatchResponse struct {
	Accepted   int                `json:"accepted"`
	Duplicates int                `json:"duplicates"`
	Rejected   int                `json:"rejected"`
	Results    []UsageEventResult `json:"results"`
}
