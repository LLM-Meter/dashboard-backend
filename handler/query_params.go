package handler

import (
	"net/http"
	"time"
)

const (
	maxDateRangeDays   = 366
	maxDimensionLength = 64
)

// parseDateRange reads start_date and end_date (YYYY-MM-DD, UTC days) from the query string.
func parseDateRange(r *http.Request) (start, end string, errs []ValidationError) {
	q := r.URL.Query()
	start = q.Get("start_date")
	end = q.Get("end_date")
	return start, end, validateDateRange(start, end)
}

func validateDateRange(start, end string) []ValidationError {
	var errs []ValidationError
	startDate, err := time.Parse(time.DateOnly, start)
	if err != nil {
		errs = append(errs, ValidationError{Field: "start_date", Message: "start_date must be YYYY-MM-DD"})
	}
	endDate, err := time.Parse(time.DateOnly, end)
	if err != nil {
		errs = append(errs, ValidationError{Field: "end_date", Message: "end_date must be YYYY-MM-DD"})
	}
	if len(errs) > 0 {
		return errs
	}
	if startDate.After(endDate) {
		return []ValidationError{{Field: "start_date", Message: "start_date must be on or before end_date"}}
	}
	if endDate.Sub(startDate) > maxDateRangeDays*24*time.Hour {
		return []ValidationError{{Field: "end_date", Message: "date range must be at most 366 days"}}
	}
	return nil
}

func parseDimension(r *http.Request) (string, []ValidationError) {
	dimension := r.URL.Query().Get("dimension")
	if len(dimension) == 0 || len(dimension) > maxDimensionLength {
		return dimension, []ValidationError{{Field: "dimension", Message: "dimension is required and must be at most 64 characters"}}
	}
	return dimension, nil
}
