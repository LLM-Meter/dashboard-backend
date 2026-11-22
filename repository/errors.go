package repository

import (
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

// VersionConflictError is returned when a new price version does not start after the
// open version. It matches ErrConflict.
type VersionConflictError struct {
	CurrentEffectiveFrom time.Time
}

func (e *VersionConflictError) Error() string {
	return "conflict: effective_from not after current version's (" + e.CurrentEffectiveFrom.UTC().Format(time.RFC3339) + ")"
}

func (e *VersionConflictError) Is(target error) bool {
	return target == ErrConflict
}

const uniqueViolation = "23505"

// isUniqueViolation reports whether err is a unique-constraint violation, optionally on a
// specific constraint (empty constraint matches any).
func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == uniqueViolation &&
		(constraint == "" || pgErr.ConstraintName == constraint)
}
