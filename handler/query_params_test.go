package handler

import (
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/LLM-Meter/dashboard-backend/apperr"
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

func TestParseAlertListFilter(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantStatus string
		wantLimit  int
		wantBefore int64
		wantErrs   []apperr.FieldError
	}{
		{name: "defaults", wantLimit: 50},
		{name: "all", query: "?status=all", wantLimit: 50},
		{name: "open page", query: "?status=open&limit=2&before_id=29", wantStatus: "open", wantLimit: 2, wantBefore: 29},
		{name: "resolved max limit", query: "?status=resolved&limit=200", wantStatus: "resolved", wantLimit: 200},
		{name: "everything invalid", query: "?status=closed&limit=0&before_id=-1", wantErrs: []apperr.FieldError{
			{Field: "status", Message: "status must be one of: open resolved all"},
			{Field: "limit", Message: "limit must be between 1 and 200"},
			{Field: "before_id", Message: "before_id must be a positive integer"},
		}},
		{name: "non-numeric", query: "?limit=ten&before_id=x", wantErrs: []apperr.FieldError{
			{Field: "limit", Message: "limit must be between 1 and 200"},
			{Field: "before_id", Message: "before_id must be a positive integer"},
		}},
		{name: "limit over max", query: "?limit=201", wantErrs: []apperr.FieldError{
			{Field: "limit", Message: "limit must be between 1 and 200"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, errs := parseAlertListFilter(httptest.NewRequest("GET", "/alerts"+tt.query, nil))
			if !reflect.DeepEqual(errs, tt.wantErrs) {
				t.Fatalf("errs = %+v, want %+v", errs, tt.wantErrs)
			}
			if tt.wantErrs != nil {
				return
			}
			status := ""
			if f.Status != nil {
				status = string(*f.Status)
			}
			var before int64
			if f.BeforeID != nil {
				before = *f.BeforeID
			}
			if status != tt.wantStatus || f.Limit != tt.wantLimit || before != tt.wantBefore {
				t.Fatalf("filter = (%q, %d, %d), want (%q, %d, %d)", status, f.Limit, before, tt.wantStatus, tt.wantLimit, tt.wantBefore)
			}
		})
	}
}
