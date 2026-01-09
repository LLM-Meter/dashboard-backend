package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/LLM-Meter/dashboard-backend/repository"
)

type contextKey string

const CustomerIDKey contextKey = "customer_id"

type AuthMiddleware struct {
	customerRepo repository.CustomerRepository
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
			http.Error(w, `{"error":"Missing authorization header"}`, http.StatusUnauthorized)
			return
		}

		apiKey := strings.TrimPrefix(authHeader, "Bearer ")
		if apiKey == authHeader {
			http.Error(w, `{"error":"Invalid authorization header format. Use: Bearer <api_key>"}`, http.StatusUnauthorized)
			return
		}

		customer, err := m.customerRepo.FindByAPIKey(r.Context(), apiKey)
		if err != nil {
			http.Error(w, `{"error":"Invalid API key"}`, http.StatusUnauthorized)
			return
		}

		if !customer.IsActive {
			http.Error(w, `{"error":"Account is inactive"}`, http.StatusForbidden)
			return
		}

		go m.customerRepo.UpdateLastUsedAt(context.Background(), customer.ID)

		ctx := context.WithValue(r.Context(), CustomerIDKey, customer.ID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func GetCustomerID(ctx context.Context) (int64, bool) {
	customerID, ok := ctx.Value(CustomerIDKey).(int64)
	return customerID, ok
}

