// Package apperr defines the application's client-facing error type.
//
// Services return *Error for failures the client should see (bad input, missing
// resources, conflicts, auth). Anything else is treated as an internal error and
// never shown to the client. The HTTP layer picks a response strategy per Kind
// (see package response).
package apperr

import "errors"

type Kind uint8

const (
	KindInternal Kind = iota
	KindInvalid
	KindUnauthorized
	KindForbidden
	KindNotFound
	KindConflict
	KindTooLarge
)

type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type Error struct {
	Kind    Kind
	Message string
	Fields  []FieldError
	cause   error
}

func (e *Error) Error() string {
	if e.cause != nil {
		return e.Message + ": " + e.cause.Error()
	}
	return e.Message
}

func (e *Error) Unwrap() error { return e.cause }

// Is matches another *Error with the same Kind and Message, so package-level
// sentinels keep working with errors.Is after Wrap.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Kind == e.Kind && t.Message == e.Message
}

// Wrap returns a copy of e that records cause for logging.
func (e *Error) Wrap(cause error) *Error {
	c := *e
	c.cause = cause
	return &c
}

func New(kind Kind, message string) *Error {
	return &Error{Kind: kind, Message: message}
}

func Invalid(message string) *Error      { return New(KindInvalid, message) }
func Unauthorized(message string) *Error { return New(KindUnauthorized, message) }
func Forbidden(message string) *Error    { return New(KindForbidden, message) }
func NotFound(message string) *Error     { return New(KindNotFound, message) }
func Conflict(message string) *Error     { return New(KindConflict, message) }
func TooLarge(message string) *Error     { return New(KindTooLarge, message) }

// Validation reports per-field input errors.
func Validation(fields []FieldError) *Error {
	return &Error{Kind: KindInvalid, Message: "validation failed", Fields: fields}
}

// Field is shorthand for a single FieldError.
func Field(field, message string) FieldError {
	return FieldError{Field: field, Message: message}
}

// As returns the *Error in err's chain, if any.
func As(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}
