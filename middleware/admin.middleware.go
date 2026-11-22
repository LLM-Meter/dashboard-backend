package middleware

import (
	"crypto/subtle"
	"net/http"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/response"
)

const AdminKeyHeader = "X-Admin-Key"

var errInvalidAdminKey = apperr.Unauthorized("Invalid admin key")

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
			response.Error(w, r, errInvalidAdminKey)
			return
		}

		next.ServeHTTP(w, r)
	})
}
