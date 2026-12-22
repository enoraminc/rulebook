package promise

import (
	"testing"
	"time"
	_ "time/tzdata" // the test must not depend on the machine's zone files
)

// TestFulfillRefusesZeroTime: a zero FulfilledAt means "not fulfilled", so
// accepting one would report success and leave the promise open.
func TestFulfillRefusesZeroTime(t *testing.T) {
	if _, err := mk("p1", time.Hour, nil).Fulfill(time.Time{}); err == nil {
		t.Fatal("Fulfill accepted a zero time")
	}
}

// TestQuietDaysAcrossClockChange: a 23-hour or 25-hour day is still one day.
func TestQuietDaysAcrossClockChange(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for name, miss := range map[string]time.Time{
		"spring": time.Date(2026, 3, 7, 12, 0, 0, 0, ny),   // clocks go forward on 8 March
		"autumn": time.Date(2026, 10, 31, 12, 0, 0, 0, ny), // and back on 1 November
	} {
		for days := 1; days <= 10; days++ {
			p := Promise{ID: "p", MadeAt: miss.AddDate(0, 0, -1), Deadline: miss}
			if got, ok := QuietDays(miss.AddDate(0, 0, days), []Promise{p}); !ok || got != days {
				t.Errorf("%s: %d days after a miss: got %d, %v", name, days, got, ok)
			}
		}
	}
}
