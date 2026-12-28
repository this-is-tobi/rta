package timefmt

import (
	"testing"
	"time"
)

// The day the clocks go forward at midnight has no 00:00. Go answers one with an instant of
// the day before in a zone west of Greenwich, and a due date kept as that is due a day early.
func TestADayStartsAtItsFirstInstant(t *testing.T) {
	for _, tc := range []struct{ zone, day, want string }{
		{"America/Santiago", "2027-09-05", "2027-09-05T01:00:00-03:00"},
		{"America/Santiago", "2027-09-04", "2027-09-04T00:00:00-04:00"},
		{"America/Santiago", "2027-09-06", "2027-09-06T00:00:00-03:00"},
		{"Asia/Beirut", "2026-03-29", "2026-03-29T01:00:00+03:00"},
		// Midnight twice, the clocks going back from one o'clock: the first of them.
		{"America/Havana", "2026-11-01", "2026-11-01T00:00:00-04:00"},
		{"Asia/Amman", "2021-10-29", "2021-10-29T00:00:00+03:00"},
		{"UTC", "2027-09-05", "2027-09-05T00:00:00Z"},
	} {
		loc, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Skipf("no zone database here: %v", err)
		}
		got, ok := ParseInstant(tc.day, loc)
		if !ok || got.Format(time.RFC3339) != tc.want {
			t.Errorf("%s in %s starts at %s (read %v), want %s", tc.day, tc.zone, got.Format(time.RFC3339), ok, tc.want)
		}
		if wall, skipped := SkippedWallClock(tc.day, loc); skipped {
			t.Errorf("%s in %s is said never to have shown, as %s", tc.day, tc.zone, wall)
		}
	}
	santiago, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Skipf("no zone database here: %v", err)
	}
	// Its midnight is still a reading of the clock that never showed, and so is a day a zone
	// left out whole.
	if _, skipped := SkippedWallClock("2027-09-05 00:00", santiago); !skipped {
		t.Error("the midnight the clocks went over is read as a time they showed")
	}
	if apia, err := time.LoadLocation("Pacific/Apia"); err == nil {
		if _, skipped := SkippedWallClock("2011-12-30", apia); !skipped {
			t.Error("the day Samoa left out is read as one it had")
		}
	}
	if got := StartOfDay(2027, time.August, 36, santiago); got.Format(time.RFC3339) != "2027-09-05T01:00:00-03:00" {
		t.Errorf("a day past the end of its month starts at %s", got.Format(time.RFC3339))
	}
}
