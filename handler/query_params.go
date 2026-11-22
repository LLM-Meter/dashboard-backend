package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/LLM-Meter/dashboard-backend/apperr"
	"github.com/LLM-Meter/dashboard-backend/models"
	"github.com/LLM-Meter/dashboard-backend/repository"
)

const (
	maxDateRangeDays   = 366
	maxDimensionLength = 64
)

// parseDateRange reads start_date and end_date (YYYY-MM-DD, UTC days) from the query string.
func parseDateRange(r *http.Request) (start, end string, errs []apperr.FieldError) {
	q := r.URL.Query()
	start = q.Get("start_date")
	end = q.Get("end_date")
	return start, end, validateDateRange(start, end)
}

func validateDateRange(start, end string) []apperr.FieldError {
	var errs []apperr.FieldError
	startDate, err := time.Parse(time.DateOnly, start)
	if err != nil {
		errs = append(errs, apperr.FieldError{Field: "start_date", Message: "start_date must be YYYY-MM-DD"})
	}
	endDate, err := time.Parse(time.DateOnly, end)
	if err != nil {
		errs = append(errs, apperr.FieldError{Field: "end_date", Message: "end_date must be YYYY-MM-DD"})
	}
	if len(errs) > 0 {
		return errs
	}
	if startDate.After(endDate) {
		return []apperr.FieldError{{Field: "start_date", Message: "start_date must be on or before end_date"}}
	}
	if endDate.Sub(startDate) > maxDateRangeDays*24*time.Hour {
		return []apperr.FieldError{{Field: "end_date", Message: "date range must be at most 366 days"}}
	}
	return nil
}

const (
	defaultAlertListLimit = 50
	maxAlertListLimit     = 200
)

// parseAlertListFilter reads status (open, resolved or all), limit and before_id from the query string.
func parseAlertListFilter(r *http.Request) (repository.AlertListFilter, []apperr.FieldError) {
	q := r.URL.Query()
	f := repository.AlertListFilter{Limit: defaultAlertListLimit}
	var errs []apperr.FieldError

	switch status := models.AlertStatus(q.Get("status")); status {
	case "", "all":
	case models.AlertStatusOpen, models.AlertStatusResolved:
		f.Status = &status
	default:
		errs = append(errs, apperr.Field("status", "status must be one of: open resolved all"))
	}

	if v := q.Get("limit"); v != "" {
		limit, err := strconv.Atoi(v)
		if err != nil || limit < 1 || limit > maxAlertListLimit {
			errs = append(errs, apperr.Field("limit", fmt.Sprintf("limit must be between 1 and %d", maxAlertListLimit)))
		} else {
			f.Limit = limit
		}
	}

	if v := q.Get("before_id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id < 1 {
			errs = append(errs, apperr.Field("before_id", "before_id must be a positive integer"))
		} else {
			f.BeforeID = &id
		}
	}
	return f, errs
}

func parseDimension(r *http.Request) (string, []apperr.FieldError) {
	dimension := r.URL.Query().Get("dimension")
	if len(dimension) == 0 || len(dimension) > maxDimensionLength {
		return dimension, []apperr.FieldError{{Field: "dimension", Message: "dimension is required and must be at most 64 characters"}}
	}
	return dimension, nil
}
