package apperr

import (
	"errors"
	"fmt"
	"testing"
)

func TestIsMatchesSentinelAfterWrap(t *testing.T) {
	sentinel := Conflict("email taken")
	wrapped := fmt.Errorf("register: %w", sentinel.Wrap(errors.New("unique violation")))

	if !errors.Is(wrapped, sentinel) {
		t.Fatal("wrapped error should match its sentinel")
	}
	if errors.Is(wrapped, Conflict("something else")) {
		t.Fatal("different message must not match")
	}
	if errors.Is(wrapped, NotFound("email taken")) {
		t.Fatal("different kind must not match")
	}

	e, ok := As(wrapped)
	if !ok || e.Kind != KindConflict || e.Message != "email taken" {
		t.Fatalf("As = %+v, %v", e, ok)
	}
	if got := e.Error(); got != "email taken: unique violation" {
		t.Errorf("Error() = %q", got)
	}
}

func TestWrapDoesNotMutateSentinel(t *testing.T) {
	sentinel := NotFound("missing")
	_ = sentinel.Wrap(errors.New("cause"))
	if sentinel.Unwrap() != nil {
		t.Fatal("Wrap must copy, not mutate the sentinel")
	}
}
