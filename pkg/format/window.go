package format

import (
	"fmt"
	"time"
)

// Duration renders a window the way a person types one — "24h", "1h30m",
// "15m", "90s" — rather than the way time.Duration prints itself, which is
// "24h0m0s" and "15m0s": accepted by ParseDuration and typed by nobody.
//
// Two units at most, and seconds drop out once a window reaches an hour. For a
// window somebody chose, whose 2m30s is not 2m; how much of one is left is
// Left, which stops at the units that still matter.
func Duration(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	d = d.Round(time.Second)
	h := d / time.Hour
	m := (d % time.Hour) / time.Minute
	s := (d % time.Minute) / time.Second
	switch {
	case h > 0 && m == 0:
		return fmt.Sprintf("%dh", h)
	case h > 0:
		return fmt.Sprintf("%dh%dm", h, m)
	case m > 0 && s == 0:
		return fmt.Sprintf("%dm", m)
	case m > 0:
		return fmt.Sprintf("%dm%ds", m, s)
	default:
		return fmt.Sprintf("%ds", s)
	}
}

// lastMinutes is how near a deadline is when its seconds start to matter: with
// longer than this to go nobody steers by them, and a figure that changes on
// every read is noise beside the one that does not.
const lastMinutes = 2 * time.Minute

// LeftUntil is Left of the time from now to t, and the days there are where that is more
// than a Duration holds. A certificate that says it does not expire ends in 9999, and
// counted down through a Duration it had 106751 days left, the most one holds.
func LeftUntil(t, now time.Time) string {
	if d := t.Sub(now); d < farSpan {
		return Left(d)
	}
	return fmt.Sprintf("%dd", DaysBetween(now, t))
}

// DaysBetween counts the whole days of 24 hours from from to to, at any distance.
func DaysBetween(from, to time.Time) int64 {
	return (to.Unix() - from.Unix()) / (24 * 60 * 60)
}

// Left renders how much of a window is left: "89d", then "6d4h" inside a week,
// "1h54m" inside a day, "39m", and "1m45s" in the last two minutes.
//
// One rule for every countdown, since a precision that varies reads as urgency
// that does: a grant with "39m11s" left stood beside one with "1h54m" as the
// one to hurry for. The unit shown last is truncated, because what is left is
// what somebody plans by and 89 days and a half are not 90, but only once the
// window is rounded to the minute (to the second in its last two): read a
// moment after it opened, a window of two hours is "2h" and not "1h59m".
//
// "0s" for a window that is over, which the caller words: "expired", "off".
func Left(d time.Duration) string {
	if d <= 0 {
		return "0s"
	}
	if d < lastMinutes {
		return Duration(max(d.Round(time.Second), time.Second))
	}
	const day = 24 * time.Hour
	d = d.Round(time.Minute)
	days, hours := d/day, d%day/time.Hour
	switch {
	case days >= 7 || days > 0 && hours == 0:
		return fmt.Sprintf("%dd", days)
	case days > 0:
		return fmt.Sprintf("%dd%dh", days, hours)
	}
	return Duration(d)
}

// When renders a moment on a page about one thing: when it was, on this
// machine's clock, and how far that is, "2026-12-21 15:21 (16m ago)". A list
// says the distance alone (Ago), and this is the page it opens on, where the
// question is no longer whether it is recent but when it was. "never" for the
// zero time, as Ago has it.
//
// The minute is as fine as it goes. A record whose seconds matter, a log's line,
// writes its own.
func When(t time.Time) string {
	if t.IsZero() {
		return Ago(t)
	}
	return whenAt(t, time.Now())
}

func whenAt(t, now time.Time) string {
	return t.Local().Format(dayAndMinute) + " (" + RelativeAt(t, now) + ")"
}

const dayAndMinute = "2006-01-02 15:04"

// Uptime renders how long something has been up, in the two units a person
// steers by: "14d 2h", then "5h 12m" under a day, "12m" under an hour and "45s"
// under a minute. A host that has been up a fortnight is not described by its
// minutes, and the plugins spelled this four ways (`336h`, `4d 4h`, a date, and
// `18d 0h 33m`) until there was one place to say it.
//
// Truncated and not rounded, since it counts time that has passed: 59m59s has
// not been an hour. Never negative, because a clock stepped back between the
// boot and the read is not an uptime less than nothing. Unlike Duration it is
// not something a person types back in, and has a space between its units.
func Uptime(d time.Duration) string {
	d = max(d, 0)
	days := int64(d / (24 * time.Hour))
	hours := int64(d % (24 * time.Hour) / time.Hour)
	mins := int64(d % time.Hour / time.Minute)
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, mins)
	case mins > 0:
		return fmt.Sprintf("%dm", mins)
	default:
		return fmt.Sprintf("%ds", int64(d/time.Second))
	}
}

// Clock renders a moment for a sentence that says "until", "by" or "as of": the
// time of day alone while that day is today, the weekday in front of it inside
// the week ahead, the date past that and for any day gone by. A day-long grant
// issued at 06:20 used to read "until 06:20:32", which at 06:20 reads as a
// grant that has already ended.
//
// To the minute, except for a moment less than two minutes ahead: a grant of 45
// seconds would stand "until 06:20" for most of its life, the minute it is
// already in.
func Clock(t time.Time) string {
	return ClockAt(t, time.Now())
}

// ClockAt is Clock as it reads at now, as RelativeAt is Relative.
func ClockAt(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	clock := "15:04"
	if t.After(now) && t.Sub(now) < lastMinutes {
		clock = "15:04:05"
	}
	y, m, d := t.Date()
	ny, nm, nd := now.Date()
	if y == ny && m == nm && d == nd {
		return t.Format(clock)
	}
	if t.After(now) && t.Sub(now) < 6*24*time.Hour {
		return t.Format("Mon " + clock)
	}
	return t.Format(dayAndMinute)
}
