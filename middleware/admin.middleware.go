package middleware

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
)

const AdminKeyHeader = "X-Admin-Key"

type AdminMiddleware struct {
	adminAPIKey string
}

func NewAdminMiddleware(adminAPIKey string) *AdminMiddleware {
	return &AdminMiddleware{adminAPIKey: adminAPIKey}
}

// Authenticate requires X-Admin-Key to equal ADMIN_API_KEY. When ADMIN_API_KEY is
// unset every admin route answers 404 so the feature is indistinguishable from absent.
func (m *AdminMiddleware) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m.adminAPIKey == "" {
			http.NotFound(w, r)
			return
		}

		key := r.Header.Get(AdminKeyHeader)
		if subtle.ConstantTimeCompare([]byte(key), []byte(m.adminAPIKey)) != 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false,
				"error":   "Invalid admin key",
			})
			return
		}

		next.ServeHTTP(w, r)
	})
}
