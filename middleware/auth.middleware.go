package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/LLM-Meter/dashboard-backend/repository"
)

type contextKey string

const CustomerIDKey contextKey = "customer_id"

const (
	lastUsedWriteInterval = 60 * time.Second
	lastUsedWriteTimeout  = 5 * time.Second
)

type AuthMiddleware struct {
	customerRepo repository.CustomerRepository
	// lastUsedWrites maps customer ID to the time of the last last_used_at write.
	lastUsedWrites sync.Map
}

func NewAuthMiddleware(customerRepo repository.CustomerRepository) *AuthMiddleware {
	return &AuthMiddleware{
		customerRepo: customerRepo,
	}
}

func (m *AuthMiddleware) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			writeJSONError(w, http.StatusUnauthorized, "Missing authorization header")
			return
		}

		apiKey := strings.TrimPrefix(authHeader, "Bearer ")
		if apiKey == authHeader {
			writeJSONError(w, http.StatusUnauthorized, "Invalid authorization header format. Use: Bearer <api_key>")
			return
		}

		customer, err := m.customerRepo.FindByAPIKey(r.Context(), apiKey)
		if errors.Is(err, repository.ErrNotFound) {
			writeJSONError(w, http.StatusUnauthorized, "Invalid API key")
			return
		}
		if err != nil {
			log.Printf("internal error: %s %s: authenticate: %v", r.Method, r.URL.Path, err)
			writeJSONError(w, http.StatusInternalServerError, "Internal server error")
			return
		}

		if !customer.IsActive {
			writeJSONError(w, http.StatusForbidden, "Account is inactive")
			return
		}

		m.touchLastUsed(customer.ID)

		ctx := context.WithValue(r.Context(), CustomerIDKey, customer.ID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (m *AuthMiddleware) touchLastUsed(customerID int64) {
	now := time.Now()
	if last, ok := m.lastUsedWrites.Load(customerID); ok && now.Sub(last.(time.Time)) < lastUsedWriteInterval {
		return
	}
	m.lastUsedWrites.Store(customerID, now)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), lastUsedWriteTimeout)
		defer cancel()
		if err := m.customerRepo.UpdateLastUsedAt(ctx, customerID); err != nil {
			log.Printf("failed to update last_used_at for customer %d: %v", customerID, err)
		}
	}()
}

// writeJSONError mirrors handler.RespondWithError; handler imports this package, so it can't be used here.
func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": false,
		"error":   msg,
	})
}

func GetCustomerID(ctx context.Context) (int64, bool) {
	customerID, ok := ctx.Value(CustomerIDKey).(int64)
	return customerID, ok
}
