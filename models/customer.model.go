package models

import (
	"database/sql"
	"time"
)

type Customer struct {
	ID          int64        `json:"id"`
	Name        string       `json:"name"`
	Email       string       `json:"email"`
	Phone       string       `json:"phone,omitempty"`
	Address     string       `json:"address,omitempty"`
	City        string       `json:"city,omitempty"`
	State       string       `json:"state,omitempty"`
	Zip         string       `json:"zip,omitempty"`
	Country     string       `json:"country,omitempty"`
	APIKeyHash  string       `json:"-"`
	IsActive    bool         `json:"is_active"`
	LastUsedAt  sql.NullTime `json:"last_used_at,omitempty"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
}

type CustomerResponse struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Email      string    `json:"email"`
	Phone      string    `json:"phone,omitempty"`
	Address    string    `json:"address,omitempty"`
	City       string    `json:"city,omitempty"`
	State      string    `json:"state,omitempty"`
	Zip        string    `json:"zip,omitempty"`
	Country    string    `json:"country,omitempty"`
	IsActive   bool      `json:"is_active"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type CustomerWithAPIKey struct {
	Customer
	APIKey string `json:"api_key"`
}

