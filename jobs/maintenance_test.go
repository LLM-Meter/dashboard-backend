package jobs

import (
	"testing"
	"time"
)

func TestMonthlyScheduleNext(t *testing.T) {
	at := func(s string) time.Time {
		t.Helper()
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	tests := []struct {
		name     string
		schedule MonthlySchedule
		current  string
		want     string
	}{
		{"later this month", MonthlySchedule{Day: 25, Hour: 2}, "2026-11-22T10:00:00Z", "2026-11-25T02:00:00Z"},
		{"already passed this month", MonthlySchedule{Day: 1, Hour: 2}, "2026-11-22T10:00:00Z", "2026-12-01T02:00:00Z"},
		{"same day before hour", MonthlySchedule{Day: 22, Hour: 12}, "2026-11-22T10:00:00Z", "2026-11-22T12:00:00Z"},
		{"exactly at run time moves on", MonthlySchedule{Day: 22, Hour: 10}, "2026-11-22T10:00:00Z", "2026-12-22T10:00:00Z"},
		{"year rollover", MonthlySchedule{Day: 1, Hour: 0}, "2026-12-15T00:00:00Z", "2027-01-01T00:00:00Z"},
		{"day clamped to month end", MonthlySchedule{Day: 31, Hour: 3}, "2027-02-01T00:00:00Z", "2027-02-28T03:00:00Z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.schedule.Next(at(tt.current)); !got.Equal(at(tt.want)) {
				t.Errorf("Next(%s) = %s, want %s", tt.current, got.Format(time.RFC3339), tt.want)
			}
		})
	}
}
