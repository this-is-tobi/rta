package clock

import (
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/testenv"
)

// An hour is an hour whichever clock saw it go by: awake, asleep, or with the clock on
// the wall set to another time in the middle of it.
func TestTimeGoesByAwakeAsleepAndWhateverTheWallSays(t *testing.T) {
	then := time.Now()
	for name, tc := range map[string]struct {
		now  time.Time
		want time.Duration
	}{
		"awake":                       {then.Add(time.Hour), time.Hour},
		"asleep":                      {testenv.Slept(t, then, time.Hour), time.Hour},
		"asleep for some of it":       {testenv.Slept(t, then.Add(20*time.Minute), 40*time.Minute), time.Hour},
		"the wall set back meanwhile": {testenv.Slept(t, then.Add(time.Hour), -3*time.Hour), time.Hour},
		"read from a file":            {then.Add(time.Hour).Round(0), time.Hour},
		"none":                        {then, 0},
	} {
		if got := Since(then, tc.now); got != tc.want {
			t.Errorf("%s: %v went by, want %v", name, got, tc.want)
		}
		deadline := then.Add(time.Hour)
		if got := Until(deadline, tc.now); got != time.Hour-tc.want {
			t.Errorf("%s: %v left of an hour, want %v", name, got, time.Hour-tc.want)
		}
		if got := Reached(deadline, tc.now); got != (tc.want == time.Hour) {
			t.Errorf("%s: the hour is up: %v", name, got)
		}
	}
}
