package response

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LLM-Meter/dashboard-backend/apperr"
)

func TestErrorStrategies(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantError  string
		wantFields int
	}{
		{"not found", apperr.NotFound("card not found"), http.StatusNotFound, "card not found", 0},
		{"conflict wrapped", fmt.Errorf("create: %w", apperr.Conflict("exists")), http.StatusConflict, "exists", 0},
		{"unauthorized", apperr.Unauthorized("bad token"), http.StatusUnauthorized, "bad token", 0},
		{"forbidden", apperr.Forbidden("inactive"), http.StatusForbidden, "inactive", 0},
		{"invalid without fields", apperr.Invalid("Invalid request body"), http.StatusBadRequest, "Invalid request body", 0},
		{"validation", apperr.Validation([]apperr.FieldError{apperr.Field("email", "required")}), http.StatusBadRequest, "", 1},
		{"max bytes", &http.MaxBytesError{Limit: 10}, http.StatusRequestEntityTooLarge, "Request body too large", 0},
		{"plain error is internal", errors.New("pq: connection refused"), http.StatusInternalServerError, InternalErrorMessage, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			Error(rec, httptest.NewRequest(http.MethodGet, "/x", nil), tt.err)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			var body struct {
				Success *bool               `json:"success"`
				Error   string              `json:"error"`
				Errors  []apperr.FieldError `json:"errors"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Success == nil || *body.Success {
				t.Errorf("success = %v, want false", body.Success)
			}
			if body.Error != tt.wantError || len(body.Errors) != tt.wantFields {
				t.Errorf("body = %s", rec.Body.String())
			}
		})
	}
}

func TestInternalErrorDoesNotLeakCause(t *testing.T) {
	rec := httptest.NewRecorder()
	Error(rec, httptest.NewRequest(http.MethodGet, "/x", nil), errors.New("secret table name"))
	if got := rec.Body.String(); strings.Contains(got, "secret") {
		t.Fatalf("cause leaked: %s", got)
	}
}
