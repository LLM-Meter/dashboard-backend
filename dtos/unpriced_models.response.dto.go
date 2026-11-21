package dtos

import "time"

type UnpricedModel struct {
	Provider   string    `json:"provider"`
	Model      string    `json:"model"`
	EventCount int64     `json:"event_count"`
	FirstSeen  time.Time `json:"first_seen"`
	LastSeen   time.Time `json:"last_seen"`
}

type GetUnpricedModelsResponse struct {
	UnpricedModels []UnpricedModel `json:"unpriced_models"`
}
