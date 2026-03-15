package dtos

import (
	"github.com/LLM-Meter/dashboard-backend/models"
)

type GetAggregatorsResponse struct {
	Aggregators []models.Aggregator `json:"aggregators"`
}
