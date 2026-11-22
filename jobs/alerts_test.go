package jobs

import (
	"testing"
	"time"
)

func TestDailyScheduleNext(t *testing.T) {
	at := func(s string) time.Time {
		t.Helper()
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	schedule := DailySchedule{Hour: 0, Minute: 5}
	tests := []struct {
		name    string
		current string
		want    string
	}{
		{"before run time", "2026-11-22T00:04:00Z", "2026-11-22T00:05:00Z"},
		{"exactly at run time moves on", "2026-11-22T00:05:00Z", "2026-11-23T00:05:00Z"},
		{"late in the day", "2026-11-22T23:59:00Z", "2026-11-23T00:05:00Z"},
		{"month and year rollover", "2026-12-31T12:00:00Z", "2027-01-01T00:05:00Z"},
		{"non-UTC input", "2026-11-22T20:00:00-05:00", "2026-11-24T00:05:00Z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := schedule.Next(at(tt.current)); !got.Equal(at(tt.want)) {
				t.Errorf("Next(%s) = %s, want %s", tt.current, got.Format(time.RFC3339), tt.want)
			}
		})
	}
}
