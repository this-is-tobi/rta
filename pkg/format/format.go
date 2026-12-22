// Package format holds the formatting vocabulary a view producer needs.
//
// A view carries pre-formatted strings (pkg/view contract): view.ColumnKind
// selects alignment and styling, never a number's rendering, so whoever
// builds the view formats it. This package exists so that everybody who has
// to do that says the same thing.
//
// In pkg rather than internal, because "everybody" is mostly not in this
// repository. It lived under internal while the only producers were built-in,
// which left every external plugin held to a contract whose vocabulary it
// could not import — so the first one to show a byte count showed
// `1392640`.
package format

import (
	"fmt"
	"math"
	"strconv"
	"time"
)

// Bytes renders a byte count in binary units: "512 B", "2.0 KiB", "3.0 GiB".
//
// It takes whatever integer type the caller is holding, because nothing in Go
// that measures bytes hands over a uint64: io.Copy returns int64, FileInfo.Size
// is int64, len is int, and a server's own stat is whatever its client library
// declared. While this took uint64 alone, every one of those callers wrote the
// widening itself — fifty-three sites across this repository and the plugins —
// and because gosec reads int64 -> uint64 as an overflow nothing has ruled out,
// five of them carried a //nolint repeating one sentence about one fact and
// three more clamped with max(n, 0) in case the sentence was wrong. Widening a
// byte count is this function's business, not the business of everybody who
// happens to have one.
//
// A negative count keeps its sign rather than wrapping into the unsigned
// range. Under the uint64 signature, a caller that subtracted its way below
// zero rendered -1 as "16.0 EiB" — a figure plausible enough for a reader to
// act on, which is worse than the "-1 B" that shows the bug.
func Bytes[T integer](n T) string {
	if n < 0 {
		// -(n+1)+1, not -n, which is still negative at T's own minimum.
		return "-" + binaryUnits(uint64(-(n+1))+1)
	}
	return binaryUnits(uint64(n))
}

// integer is every type a byte count turns up in. Unexported because a caller
// names the value, never the constraint.
type integer interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64
}

func binaryUnits(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	v := float64(b) / float64(div)
	// 1048575 bytes is 1023.999 KiB, which one decimal writes as "1024.0 KiB":
	// the next unit's whole, the one number a count in this unit never
	// reaches, beside "1.0 MiB" for the byte after it. What rounds to it is
	// counted in the next unit, as span does for a time.
	if exp < len("KMGTPE")-1 && math.Round(v*10)/10 >= unit {
		v /= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", v, "KMGTPE"[exp])
}

// Ago renders how long ago something happened, in the one unit that answers
// the question: "12s ago", "3h ago", "2w ago".
//
// The units are the letters a duration is typed with, so a column of them is
// half as wide as one of words, `rta time at "3h ago"` reads one back, and a
// moment is written alike in a list, a sentence and a tile. Always with its
// direction: a bare "6m" under a heading is an age to one reader and a
// countdown to the next.
//
// One unit, not two. A timestamp on a dashboard is read to answer "is this
// recent?", and "2w 3d 4h 11s ago" answers it worse than "2w ago" while taking
// three times the width. Rounded within that unit rather than truncated, for
// the same reason: 90 seconds is "2m ago" to a person and "1m ago" only to a
// computer.
//
// A time in the future says so rather than reading as a very old one, because
// clock skew between a machine and whatever stamped the record is ordinary and
// "in 3m" is a fact worth seeing. Where it is a deadline it is planned by, so it
// is what a countdown says of it (Left): "in 1h30m", and not the "in 1h" that
// one unit makes of it half an hour early.
//
// It is true on a screen that is being read, and nowhere it is kept: a table's
// cell says the moment itself beside it (view.Time), which is what a pipe, a
// file and an agent are given (view.Dated). A page about one thing says both
// (When).
//
// The zero time reads "never": this is for a record's own timestamp, where
// zero is what a field holds before anything has happened. An instant
// somebody named — a token's exp, a date typed in — goes to Relative.
func Ago(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	return Relative(t)
}

// Relative is Ago for an instant that is a value in its own right, where the
// zero time is 1 January of year 1 like any other date and not "unset": a
// token may carry it, and codec.jwt showed a token's year-1 iat as "never".
func Relative(t time.Time) string { return RelativeAt(t, time.Now()) }

// farSpan is where a distance is counted in calendar years rather than as a
// Duration, a little inside the 292 years a Duration can hold. Past that,
// time.Since saturates: an exp of 9999-12-31 — the usual way to write "does
// not expire" — came back as the most negative Duration, negated into itself,
// and read "in -9223372036s", and anything older than 1734 read "292y ago".
const farSpan = 290 * year

// year is one as a distance is counted in: 365 days, no calendar's.
const year = 365 * 24 * time.Hour

// RelativeAt is Relative as it reads at now, for a page whose parts are all said
// as of one reading of the clock.
func RelativeAt(t, now time.Time) string {
	d := now.Sub(t) // saturates rather than wraps, so the comparison holds
	switch {
	case d >= farSpan:
		return strconv.Itoa(yearsBetween(t, now)) + "y ago"
	case d <= -farSpan:
		return "in " + strconv.Itoa(yearsBetween(now, t)) + "y"
	case d <= -year:
		return "in " + span(-d)
	case d < 0:
		return "in " + Left(-d)
	case d < time.Second:
		return "just now"
	}
	return span(d) + " ago"
}

// yearsBetween counts the calendar years from from to to, rounded to the
// nearest the way span rounds within its unit. Only the part under a year is
// a Duration, which cannot overflow.
func yearsBetween(from, to time.Time) int {
	n := to.Year() - from.Year()
	if from.AddDate(n, 0, 0).After(to) {
		n--
	}
	if to.Sub(from.AddDate(n, 0, 0)) >= year/2 {
		n++
	}
	return n
}

// spanUnits are the units span counts in, each with the distance at which the
// next one takes over.
var spanUnits = []spanUnit{
	{"s", time.Second, time.Minute},
	{"m", time.Minute, time.Hour},
	{"h", time.Hour, 24 * time.Hour},
	{"d", 24 * time.Hour, 7 * 24 * time.Hour},
	{"w", 7 * 24 * time.Hour, year},
	{"y", year, 0},
}

// span is Ago's magnitude half, without the direction.
//
// **The count is rounded before the unit is judged.** 59.7 minutes is under
// an hour, so it was counted in minutes, and rounded to "60m": the next unit's
// whole, the one number a count in its own unit never reaches. The same at every
// step: "60s", "24h", "7d". A count that rounds up to the next unit is handed on
// to it.
func span(d time.Duration) string {
	last := spanUnits[len(spanUnits)-1]
	for _, u := range spanUnits[:len(spanUnits)-1] {
		if n := u.in(d); d < u.until && time.Duration(n)*u.size < u.until {
			return strconv.Itoa(n) + u.name
		}
	}
	return strconv.Itoa(last.in(d)) + last.name
}

type spanUnit struct {
	name        string
	size, until time.Duration
}

// in is d in whole units of u, rounded, and at least one.
func (u spanUnit) in(d time.Duration) int {
	return max(1, int(d.Round(u.size)/u.size))
}
