package format

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestBytes(t *testing.T) {
	tests := []struct {
		in   uint64
		want string
	}{
		{512, "512 B"},
		{2048, "2.0 KiB"},
		{3 * 1024 * 1024 * 1024, "3.0 GiB"},
		// What one decimal rounds up to the next unit's whole is counted in
		// that unit: 1048575 was "1024.0 KiB", beside "1.0 MiB" for the next byte.
		{1023, "1023 B"},
		{1024*1024 - 1, "1.0 MiB"},
		{1024*1024 - 51, "1.0 MiB"},
		{1024*1024 - 52, "1023.9 KiB"},
		{1024*1024*1024 - 1, "1.0 GiB"},
		{1<<50 - 1, "1.0 PiB"},
		{1<<64 - 1, "16.0 EiB"},
	}
	for _, tt := range tests {
		if got := Bytes(tt.in); got != tt.want {
			t.Errorf("Bytes(%d) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// Ago answers "is this recent?" in one unit, which is the only question a
// timestamp on a dashboard is read for.
//
// The table is read from one instant the test holds, through RelativeAt,
// and not against Ago's own clock: an instant taken here and Ago's reading
// of the clock are two moments, and "12s ago" stays that only while
// they are under half a second apart — a test a busy machine held back
// between the two read "13s ago". What is Ago's own, the zero time
// and reading the clock at all, is asked of an instant hours away, which
// no stall a test survives moves to another answer.
func TestAgo(t *testing.T) {
	now := time.Date(2026, 9, 25, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{now.Add(-200 * time.Millisecond), "just now"},
		{now.Add(-12 * time.Second), "12s ago"},
		{now.Add(-time.Minute), "1m ago"},
		{now.Add(-90 * time.Second), "2m ago"}, // rounded within the unit
		{now.Add(-59 * time.Minute), "59m ago"},
		{now.Add(-3 * time.Hour), "3h ago"},
		{now.Add(-50 * time.Hour), "2d ago"},
		{now.Add(-13 * 24 * time.Hour), "2w ago"},
		{now.Add(-800 * 24 * time.Hour), "2y ago"},
		{now.Add(3 * time.Minute), "in 3m"},
	} {
		if got := RelativeAt(c.at, now); got != c.want {
			t.Errorf("%v from %v = %q, want %q", c.at, now, got, c.want)
		}
	}
	if got := Ago(time.Time{}); got != "never" {
		t.Errorf("Ago(zero) = %q, want never", got)
	}
	if at := time.Now().Add(-3 * time.Hour); Ago(at) != "3h ago" {
		t.Errorf("Ago(%v) = %q, want 3h ago", at, Ago(at))
	}
}

// A distance that rounds up to the next unit's whole is counted in that unit.
// 59.7 minutes was "60m": under an hour, so counted in minutes, then
// rounded to the one number a count of minutes never reaches. A token minted
// for an hour read "in 60m" and, an hour on, "1h ago".
func TestAgoHandsARoundedUpCountToTheNextUnit(t *testing.T) {
	now := time.Date(2026, 9, 25, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{now.Add(-59*time.Second - 600*time.Millisecond), "1m ago"},
		{now.Add(-59*time.Minute - 40*time.Second), "1h ago"},
		{now.Add(-23*time.Hour - 40*time.Minute), "1d ago"},
		{now.Add(-6*24*time.Hour - 15*time.Hour), "1w ago"},
		{now.Add(59*time.Minute + 40*time.Second), "in 1h"},
		{now.Add(59*time.Minute + 20*time.Second), "in 59m"},
		{now.Add(364*24*time.Hour + 20*time.Hour), "in 364d"},
		// A future instant under half a second away is not no distance.
		{now.Add(300 * time.Millisecond), "in 1s"},
	} {
		if got := RelativeAt(c.at, now); got != c.want {
			t.Errorf("%v from %v = %q, want %q", c.at.Sub(now), now, got, c.want)
		}
	}
}

// What is ahead is planned by, so it is said as a countdown says it: a lock with
// an hour and a half to stand lifted "in 2h", or "in 1h" a moment later. What is
// behind stays in the one unit that says whether it is recent.
func TestAMomentAheadIsSaidAsWhatIsLeft(t *testing.T) {
	now := time.Date(2026, 9, 25, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		away          time.Duration
		ahead, behind string
	}{
		{90 * time.Minute, "in 1h30m", "2h ago"},
		{105 * time.Second, "in 1m45s", "2m ago"},
		{29 * time.Hour, "in 1d5h", "1d ago"},
		{89 * 24 * time.Hour, "in 89d", "13w ago"},
		{400 * 24 * time.Hour, "in 1y", "1y ago"},
	} {
		if got := RelativeAt(now.Add(c.away), now); got != c.ahead || got[len("in "):] != Left(c.away) && c.away < 365*24*time.Hour {
			t.Errorf("%v ahead = %q, want %q", c.away, got, c.ahead)
		}
		if got := RelativeAt(now.Add(-c.away), now); got != c.behind {
			t.Errorf("%v behind = %q, want %q", c.away, got, c.behind)
		}
	}
}

// An instant centuries away is counted in calendar years. time.Since saturates
// at about 292 years, so a token's exp of 9999-12-31, the usual way to write
// "does not expire", read "in -9223372036s" once negated, and 1700 was
// "292y ago". The zero time is an instant too — 1 January of year 1, a
// date a token can carry — and only Ago, for a caller whose zero means that
// nothing happened yet, reads it as "never".
func TestRelativeCountsAFarInstantInYears(t *testing.T) {
	now := time.Date(2026, 9, 25, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC), "in 7973y"},
		{time.Date(2400, 1, 1, 0, 0, 0, 0, time.UTC), "in 373y"},
		{time.Date(1700, 1, 1, 0, 0, 0, 0, time.UTC), "327y ago"},
		{time.Time{}, "2026y ago"},
		{now.AddDate(-291, 0, 0), "291y ago"},
		{now.AddDate(289, 0, 0), "in 289y"},
		{now.AddDate(-2, 0, 0), "2y ago"},
		{now.Add(3 * time.Minute), "in 3m"},
	} {
		if got := RelativeAt(c.at, now); got != c.want {
			t.Errorf("relative %v from %v = %q, want %q", c.at, now, got, c.want)
		}
	}
	if got := Ago(time.Time{}); got != "never" {
		t.Errorf("Ago(zero) = %q, want never", got)
	}
	if got := Relative(time.Time{}); got == "never" || !strings.HasSuffix(got, "y ago") {
		t.Errorf("Relative(zero) = %q, want the years since year 1", got)
	}
}

// Bytes takes the type the caller is holding, which is the whole point of the
// signature: io.Copy hands over an int64, len an int, a client library whatever
// it declared. A caller that has to convert is a caller writing the conversion,
// and fifty-three of them wrote it.
func TestBytesTakesWhateverIntegerTypeTheCallerHolds(t *testing.T) {
	const want = "2.0 KiB"
	got := map[string]string{
		"int":    Bytes(int(2048)),
		"int32":  Bytes(int32(2048)),
		"int64":  Bytes(int64(2048)),
		"uint":   Bytes(uint(2048)),
		"uint32": Bytes(uint32(2048)),
		"uint64": Bytes(uint64(2048)),
		"len":    Bytes(len(make([]byte, 2048))),
	}
	for kind, s := range got {
		if s != want {
			t.Errorf("Bytes(%s) = %q, want %q", kind, s, want)
		}
	}
}

// A negative byte count is a bug in whoever computed it, and it now reads as
// one. Under the uint64 signature it wrapped instead: -1 rendered "16.0 EiB",
// which is a number a reader believes.
func TestBytesKeepsTheSignOfANegativeCount(t *testing.T) {
	for _, c := range []struct {
		in   int64
		want string
	}{
		{-1, "-1 B"},
		{-2048, "-2.0 KiB"},
		{math.MinInt64, "-8.0 EiB"}, // -n is still negative here; -(n+1)+1 is not
	} {
		if got := Bytes(c.in); got != c.want {
			t.Errorf("Bytes(%d) = %q, want %q", c.in, got, c.want)
		}
	}
	// The same minimum in the narrowest signed type, because the arithmetic that
	// survives it is per-type, not per-int64.
	if got := Bytes(int8(math.MinInt8)); got != "-128 B" {
		t.Errorf("Bytes(int8 minimum) = %q, want %q", got, "-128 B")
	}
}
