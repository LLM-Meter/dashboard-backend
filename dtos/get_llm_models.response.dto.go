package dtos

import (
	"github.com/LLM-Meter/dashboard-backend/models"
)

type GetLLMModelsResponse struct {
	Models []models.LLMModel `json:"models"`
}
