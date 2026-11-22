package handler

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestPathID(t *testing.T) {
	tests := []struct {
		id      string
		want    int64
		wantErr bool
	}{
		{"7", 7, false},
		{"0", 0, true},
		{"-3", 0, true},
		{"abc", 0, true},
		{"", 0, true},
	}
	for _, tt := range tests {
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", tt.id)
		r := httptest.NewRequest("GET", "/x", nil)
		r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))

		got, err := pathID(r)
		if tt.wantErr {
			if !errors.Is(err, errInvalidID) {
				t.Errorf("pathID(%q) err = %v, want errInvalidID", tt.id, err)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("pathID(%q) = %d, %v; want %d", tt.id, got, err, tt.want)
		}
	}
}
