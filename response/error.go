package response

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	chimw "github.com/go-chi/chi/v5/middleware"
)

// InternalErrorMessage is the only thing a client ever sees for a 500.
const InternalErrorMessage = "Internal server error"

// ErrorStrategy writes the HTTP response for one kind of application error.
type ErrorStrategy interface {
	Respond(w http.ResponseWriter, r *http.Request, err *apperr.Error)
}

// statusStrategy answers with a fixed status and the error's message.
type statusStrategy struct {
	status int
}

func (s statusStrategy) Respond(w http.ResponseWriter, _ *http.Request, err *apperr.Error) {
	writeJSON(w, s.status, errorEnvelope{Success: false, Error: err.Message})
}

// invalidStrategy answers 400, listing field errors when there are any.
type invalidStrategy struct{}

func (invalidStrategy) Respond(w http.ResponseWriter, _ *http.Request, err *apperr.Error) {
	if len(err.Fields) == 0 {
		writeJSON(w, http.StatusBadRequest, errorEnvelope{Success: false, Error: err.Message})
		return
	}
	writeJSON(w, http.StatusBadRequest, struct {
		Success bool                `json:"success"`
		Errors  []apperr.FieldError `json:"errors"`
	}{Success: false, Errors: err.Fields})
}

// internalStrategy logs the real cause and answers 500 with a generic message.
type internalStrategy struct{}

func (internalStrategy) Respond(w http.ResponseWriter, r *http.Request, err *apperr.Error) {
	slog.ErrorContext(r.Context(), "internal error",
		"method", r.Method,
		"path", r.URL.Path,
		"request_id", chimw.GetReqID(r.Context()),
		"error", err.Unwrap(),
	)
	writeJSON(w, http.StatusInternalServerError, errorEnvelope{Success: false, Error: InternalErrorMessage})
}

var strategies = map[apperr.Kind]ErrorStrategy{
	apperr.KindInvalid:      invalidStrategy{},
	apperr.KindUnauthorized: statusStrategy{status: http.StatusUnauthorized},
	apperr.KindForbidden:    statusStrategy{status: http.StatusForbidden},
	apperr.KindNotFound:     statusStrategy{status: http.StatusNotFound},
	apperr.KindConflict:     statusStrategy{status: http.StatusConflict},
	apperr.KindTooLarge:     statusStrategy{status: http.StatusRequestEntityTooLarge},
	apperr.KindInternal:     internalStrategy{},
}

// Error writes err using the strategy registered for its kind. Errors that are not
// *apperr.Error (database failures, bugs) are internal: logged, never shown.
func Error(w http.ResponseWriter, r *http.Request, err error) {
	appErr := classify(err)
	strategy, ok := strategies[appErr.Kind]
	if !ok {
		strategy = internalStrategy{}
	}
	strategy.Respond(w, r, appErr)
}

func classify(err error) *apperr.Error {
	if appErr, ok := apperr.As(err); ok {
		return appErr
	}
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		return apperr.TooLarge("Request body too large").Wrap(err)
	}
	return apperr.New(apperr.KindInternal, InternalErrorMessage).Wrap(err)
}
