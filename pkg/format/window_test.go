package format

import (
	"testing"
	"time"
)

func TestDurationReadsLikeSomethingAPersonWouldType(t *testing.T) {
	cases := map[time.Duration]string{
		24 * time.Hour:                                 "24h",
		time.Hour + 30*time.Minute:                     "1h30m",
		23*time.Hour + 59*time.Minute + 58*time.Second: "23h59m",
		15 * time.Minute:                               "15m",
		2*time.Minute + 30*time.Second:                 "2m30s",
		90 * time.Second:                               "1m30s",
		45 * time.Second:                               "45s",
		0:                                              "0s",
		1500 * time.Millisecond:                        "2s",
		-5 * time.Minute:                               "5m",
	}
	for d, want := range cases {
		if got := Duration(d); got != want {
			t.Errorf("Duration(%v) = %q, want %q", d, got, want)
		}
	}
}

// One spelling of how long something has been up, in the two units a person
// steers by: a host that has been up a fortnight is "14d 2h", and nobody reads
// the minutes of it. Truncated and not rounded, since this counts time that has
// passed and 59m59s has not been an hour.
func TestUptimeIsTheTwoUnitsAPersonSteersBy(t *testing.T) {
	cases := map[time.Duration]string{
		14*24*time.Hour + 2*time.Hour + 59*time.Minute: "14d 2h",
		24 * time.Hour:                  "1d 0h",
		23*time.Hour + 59*time.Minute:   "23h 59m",
		time.Hour:                       "1h 0m",
		90 * time.Minute:                "1h 30m",
		59*time.Minute + 59*time.Second: "59m",
		time.Minute:                     "1m",
		45 * time.Second:                "45s",
		0:                               "0s",
		900 * time.Millisecond:          "0s",
		-time.Hour:                      "0s",
		365*24*time.Hour + 5*time.Hour:  "365d 5h",
		time.Duration(1<<63 - 1):        "106751d 23h",
		4*24*time.Hour + 19*time.Hour + 5*time.Minute: "4d 19h",
	}
	for d, want := range cases {
		if got := Uptime(d); got != want {
			t.Errorf("Uptime(%v) = %q, want %q", d, got, want)
		}
	}
}

// The days are in mid-July because ClockAt reads them in the machine's own
// zone, and the table steps in whole days of 24 hours: across a change of
// the clocks one of those lands an hour off the time it was written for.
// Early September put Chile's spring forward inside the table, and under
// TZ=America/Santiago the day before read 05:20; no zone in the tz database
// moves its clocks between the days named here.
func TestClockSaysWhichDayOnceItIsNotToday(t *testing.T) {
	now := time.Date(2026, time.July, 12, 6, 20, 32, 0, time.Local)
	cases := []struct {
		at   time.Time
		want string
	}{
		{now.Add(15 * time.Minute), "06:35"},
		{now.Add(-15 * time.Minute), "06:05"},
		{now.Add(24 * time.Hour), "Mon 06:20"},
		{now.Add(5 * 24 * time.Hour), "Fri 06:20"},
		{now.Add(10 * 24 * time.Hour), "2026-07-22 06:20"},
		{now.Add(-24 * time.Hour), "2026-07-11 06:20"},
	}
	for _, c := range cases {
		if got := ClockAt(c.at, now); got != c.want {
			t.Errorf("ClockAt(%v) = %q, want %q", c.at, got, c.want)
		}
	}
}

// A moment about to come carries its seconds: a grant of 45 seconds issued at
// 06:20:10 stands "until 06:20" for most of its life, which is the minute it is
// already in and reads as one that is over. Past the last two minutes, and for a
// moment that has gone by, nobody steers by them.
func TestClockCarriesSecondsOnlyInTheLastTwoMinutes(t *testing.T) {
	now := time.Date(2026, time.July, 12, 6, 20, 10, 0, time.Local)
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{now.Add(45 * time.Second), "06:20:55"},
		{now.Add(2*time.Minute - time.Second), "06:22:09"},
		{now.Add(2 * time.Minute), "06:22"},
		{now.Add(-45 * time.Second), "06:19"},
		{now, "06:20"},
	} {
		if got := ClockAt(c.at, now); got != c.want {
			t.Errorf("ClockAt(%v) = %q, want %q", c.at.Sub(now), got, c.want)
		}
	}
	// Seconds before midnight the moment is tomorrow's, and says so.
	night := time.Date(2026, time.July, 12, 23, 59, 30, 0, time.Local)
	if got := ClockAt(night.Add(time.Minute), night); got != "Mon 00:00:30" {
		t.Errorf("a minute past midnight = %q, want Mon 00:00:30", got)
	}
}

// How much of a window is left, in two units at most and with seconds only at
// the end of it. "39m11s" beside "1h54m" read as the more urgent of two that
// were only written differently.
func TestLeftCountsDownInTheUnitsThatStillMatter(t *testing.T) {
	const day = 24 * time.Hour
	for _, c := range []struct {
		d    time.Duration
		want string
	}{
		{89*day + 20*time.Hour, "89d"},
		{7 * day, "7d"},
		{6*day + 4*time.Hour + 50*time.Minute, "6d4h"},
		{2 * day, "2d"},
		{day + 5*time.Hour, "1d5h"},
		{23*time.Hour + 59*time.Minute, "23h59m"},
		{time.Hour + 54*time.Minute + 10*time.Second, "1h54m"},
		{time.Hour, "1h"},
		{39*time.Minute + 11*time.Second, "39m"},
		{2 * time.Minute, "2m"},
		{2*time.Minute - time.Second, "1m59s"},
		{time.Minute, "1m"},
		{45 * time.Second, "45s"},
		{300 * time.Millisecond, "1s"},
		{0, "0s"},
		{-time.Minute, "0s"},
		// A window read as it opens is the window that was asked for.
		{2*time.Hour - 40*time.Millisecond, "2h"},
		{15*time.Minute - time.Second, "15m"},
		{90*day - time.Second, "90d"},
	} {
		if got := Left(c.d); got != c.want {
			t.Errorf("Left(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

// What Left writes is a length ParseDuration reads, as what Duration writes is:
// a profile offers the same words to type.
func TestLeftIsReadBack(t *testing.T) {
	for _, d := range []time.Duration{89 * 24 * time.Hour, 29 * time.Hour, 114 * time.Minute, 39 * time.Minute, 119 * time.Second, time.Second} {
		if got, err := ParseDuration(Left(d)); err != nil || got != d {
			t.Errorf("ParseDuration(Left(%v)) = %v, %v", d, got, err)
		}
	}
}

// A moment in a detail says when, and how far that is: the list it was opened
// from said only how far.
func TestWhenSaysTheMomentAndTheDistance(t *testing.T) {
	now := time.Date(2026, time.July, 12, 15, 37, 40, 0, time.Local)
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{now.Add(-16 * time.Minute), "2026-07-12 15:21 (16m ago)"},
		{now.Add(39 * time.Minute), "2026-07-12 16:16 (in 39m)"},
		{now.Add(-200 * time.Millisecond), "2026-07-12 15:37 (just now)"},
		{now.Add(-3 * 24 * time.Hour).UTC(), "2026-07-09 15:37 (3d ago)"},
	} {
		if got := whenAt(c.at, now); got != c.want {
			t.Errorf("whenAt(%v) = %q, want %q", c.at, got, c.want)
		}
	}
	if got := When(time.Time{}); got != "never" {
		t.Errorf("When(zero) = %q, want never", got)
	}
}
