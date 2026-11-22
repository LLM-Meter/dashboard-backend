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

	"github.com/LLM-Meter/dashboard-backend/auth"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

type contextKey string

const CustomerIDKey contextKey = "customer_id"

const (
	lastUsedWriteInterval = 60 * time.Second
	lastUsedWriteTimeout  = 5 * time.Second
)

// AuthMiddleware authenticates requests and stores the customer ID in the request context.
// RequireSession accepts dashboard login tokens; RequireAPIKey accepts ingestion API keys.
type AuthMiddleware struct {
	customerRepo repository.CustomerRepository
	tokens       *auth.TokenIssuer
	// lastUsedWrites maps customer ID to the time of the last last_used_at write.
	lastUsedWrites sync.Map
}

func NewAuthMiddleware(customerRepo repository.CustomerRepository, tokens *auth.TokenIssuer) *AuthMiddleware {
	return &AuthMiddleware{
		customerRepo: customerRepo,
		tokens:       tokens,
	}
}

func (m *AuthMiddleware) RequireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearerToken(w, r)
		if !ok {
			return
		}

		customerID, err := m.tokens.Parse(token)
		if err != nil {
			writeJSONError(w, http.StatusUnauthorized, "Invalid or expired session")
			return
		}

		customer, err := m.customerRepo.FindByID(r.Context(), customerID)
		if errors.Is(err, repository.ErrNotFound) {
			writeJSONError(w, http.StatusUnauthorized, "Invalid or expired session")
			return
		}
		m.serveCustomer(w, r, next, customer, err)
	})
}

func (m *AuthMiddleware) RequireAPIKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiKey, ok := bearerToken(w, r)
		if !ok {
			return
		}

		customer, err := m.customerRepo.FindByAPIKey(r.Context(), apiKey)
		if errors.Is(err, repository.ErrNotFound) {
			writeJSONError(w, http.StatusUnauthorized, "Invalid API key")
			return
		}
		if err == nil && customer.IsActive {
			m.touchLastUsed(customer.ID)
		}
		m.serveCustomer(w, r, next, customer, err)
	})
}

// bearerToken extracts the credential from "Authorization: Bearer <credential>",
// writing a 401 and returning false when it is missing or malformed.
func bearerToken(w http.ResponseWriter, r *http.Request) (string, bool) {
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" {
		writeJSONError(w, http.StatusUnauthorized, "Missing authorization header")
		return "", false
	}
	credential := strings.TrimPrefix(authHeader, "Bearer ")
	if credential == authHeader || credential == "" {
		writeJSONError(w, http.StatusUnauthorized, "Invalid authorization header format. Use: Bearer <token>")
		return "", false
	}
	return credential, true
}

func (m *AuthMiddleware) serveCustomer(w http.ResponseWriter, r *http.Request, next http.Handler, customer *models.Customer, lookupErr error) {
	if lookupErr != nil {
		log.Printf("internal error: %s %s: authenticate: %v", r.Method, r.URL.Path, lookupErr)
		writeJSONError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	if !customer.IsActive {
		writeJSONError(w, http.StatusForbidden, "Account is inactive")
		return
	}
	ctx := context.WithValue(r.Context(), CustomerIDKey, customer.ID)
	next.ServeHTTP(w, r.WithContext(ctx))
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

// CustomerID returns the authenticated customer's ID. It must only be called from handlers
// mounted behind RequireSession or RequireAPIKey; anywhere else is a programming error.
func CustomerID(ctx context.Context) int64 {
	customerID, ok := ctx.Value(CustomerIDKey).(int64)
	if !ok {
		panic("middleware.CustomerID called on a route without auth middleware")
	}
	return customerID
}
