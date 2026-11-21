package handler

import (
	"net/http/httptest"
	"testing"
)

func TestParseDateRange(t *testing.T) {
	tests := []struct {
		name      string
		query     string
		wantField []string
	}{
		{"missing both", "", []string{"start_date", "end_date"}},
		{"missing end", "?start_date=2026-11-01", []string{"end_date"}},
		{"bad format", "?start_date=2026/11/01&end_date=2026-11-21", []string{"start_date"}},
		{"not a date", "?start_date=2026-02-30&end_date=2026-03-01", []string{"start_date"}},
		{"start after end", "?start_date=2026-11-21&end_date=2026-11-01", []string{"start_date"}},
		{"367 day range", "?start_date=2025-01-01&end_date=2026-01-03", []string{"end_date"}},
		{"366 day range", "?start_date=2025-01-01&end_date=2026-01-02", nil},
		{"single day", "?start_date=2026-11-21&end_date=2026-11-21", nil},
		{"valid range", "?start_date=2026-10-23&end_date=2026-11-21", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/x"+tt.query, nil)
			_, _, errs := parseDateRange(r)
			if len(errs) != len(tt.wantField) {
				t.Fatalf("got %d errors %+v, want fields %v", len(errs), errs, tt.wantField)
			}
			for i, f := range tt.wantField {
				if errs[i].Field != f {
					t.Errorf("error %d field = %q, want %q", i, errs[i].Field, f)
				}
			}
		})
	}
}

func TestParseDimension(t *testing.T) {
	long := make([]byte, 65)
	for i := range long {
		long[i] = 'a'
	}
	tests := []struct {
		query   string
		wantErr bool
	}{
		{"", true},
		{"?dimension=" + string(long), true},
		{"?dimension=" + string(long[:64]), false},
		{"?dimension=feature", false},
	}
	for _, tt := range tests {
		r := httptest.NewRequest("GET", "/x"+tt.query, nil)
		_, errs := parseDimension(r)
		if (len(errs) > 0) != tt.wantErr {
			t.Errorf("query %q: errs = %+v, wantErr %v", tt.query, errs, tt.wantErr)
		}
	}
}
