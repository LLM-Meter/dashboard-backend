package models

import (
	"database/sql"
	"time"
)

type Customer struct {
	ID              int64          `json:"id"`
	Name            string         `json:"name"`
	Email           string         `json:"email"`
	Phone           string         `json:"phone,omitempty"`
	Address         string         `json:"address,omitempty"`
	City            string         `json:"city,omitempty"`
	State           string         `json:"state,omitempty"`
	Zip             string         `json:"zip,omitempty"`
	Country         string         `json:"country,omitempty"`
	PasswordHash    string         `json:"-"`
	APIKeyHash      sql.NullString `json:"-"`
	APIKeyPrefix    sql.NullString `json:"-"`
	APIKeyCreatedAt sql.NullTime   `json:"-"`
	IsActive        bool           `json:"is_active"`
	LastUsedAt      sql.NullTime   `json:"last_used_at,omitempty"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
}

// APIKeyInfo describes the customer's API key without revealing it.
type APIKeyInfo struct {
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

type CustomerResponse struct {
	ID        int64       `json:"id"`
	Name      string      `json:"name"`
	Email     string      `json:"email"`
	Phone     string      `json:"phone,omitempty"`
	Address   string      `json:"address,omitempty"`
	City      string      `json:"city,omitempty"`
	State     string      `json:"state,omitempty"`
	Zip       string      `json:"zip,omitempty"`
	Country   string      `json:"country,omitempty"`
	IsActive  bool        `json:"is_active"`
	APIKey    *APIKeyInfo `json:"api_key"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
}

// NewCustomerResponse builds the public view of a customer. APIKey is nil when no key exists.
func NewCustomerResponse(c *Customer) CustomerResponse {
	resp := CustomerResponse{
		ID:        c.ID,
		Name:      c.Name,
		Email:     c.Email,
		Phone:     c.Phone,
		Address:   c.Address,
		City:      c.City,
		State:     c.State,
		Zip:       c.Zip,
		Country:   c.Country,
		IsActive:  c.IsActive,
		CreatedAt: c.CreatedAt,
		UpdatedAt: c.UpdatedAt,
	}
	if c.APIKeyHash.Valid {
		info := &APIKeyInfo{Prefix: c.APIKeyPrefix.String, CreatedAt: c.APIKeyCreatedAt.Time}
		if c.LastUsedAt.Valid {
			info.LastUsedAt = &c.LastUsedAt.Time
		}
		resp.APIKey = info
	}
	return resp
}
