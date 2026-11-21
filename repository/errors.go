package repository

import "errors"

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

// conflictError carries a client-facing message and matches ErrConflict.
type conflictError struct {
	msg string
}

func (e *conflictError) Error() string {
	return e.msg
}

func (e *conflictError) Is(target error) bool {
	return target == ErrConflict
}
