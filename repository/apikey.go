package repository

import (
	"crypto/sha256"
	"encoding/hex"
)

// HashAPIKey returns the hex SHA-256 digest stored in customers.api_key_hash.
// API keys are 32 random bytes, so a fast unsalted hash is enough and allows an indexed lookup.
func HashAPIKey(apiKey string) string {
	sum := sha256.Sum256([]byte(apiKey))
	return hex.EncodeToString(sum[:])
}
