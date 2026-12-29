package timefmt

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The unit is chosen by magnitude, and each of the four has to be recognised
// from a real timestamp of that precision rather than from a digit count that
// happens to work for one value.
func TestEachEpochPrecisionIsRecognisedFromItsMagnitude(t *testing.T) {
	// One instant, spelled four ways.
	const want = "2018-01-18T02:30:22Z"
	for _, tc := range []struct {
		raw  string
		unit Unit
	}{
		{"1516242622", Seconds},
		{"1516242622000", Millis},
		{"1516242622000000", Micros},
		{"1516242622000000000", Nanos},
	} {
		t.Run(string(tc.unit), func(t *testing.T) {
			got, unit, ok := ParseEpoch(tc.raw)
			if !ok {
				t.Fatalf("ParseEpoch(%q) refused a valid epoch", tc.raw)
			}
			if unit != tc.unit {
				t.Errorf("ParseEpoch(%q) read it as %s, want %s", tc.raw, unit, tc.unit)
			}
			if stamp := got.Format(time.RFC3339); stamp != want {
				t.Errorf("ParseEpoch(%q) = %s, want %s", tc.raw, stamp, want)
			}
		})
	}
}

// math.MinInt64 is the one value where negating an int64 does not change its
// sign, so a magnitude computed by negation stays negative — which compares
// below every ceiling and reads the largest nanosecond timestamp there is as a
// second count, placing it hundreds of millions of years off.
func TestTheLargestNegativeTimestampIsNotReadAsSeconds(t *testing.T) {
	got, unit, ok := ParseEpoch(strconv.FormatInt(math.MinInt64, 10))
	if !ok {
		t.Fatal("ParseEpoch refused math.MinInt64")
	}
	if unit != Nanos {
		t.Errorf("unit = %s, want %s — a value this large is nanoseconds or nothing", unit, Nanos)
	}
	if want := time.Unix(0, math.MinInt64).UTC(); !got.Equal(want) {
		t.Errorf("ParseEpoch(MinInt64) = %s, want %s", got, want)
	}
}

// What `date +%s.%N` and Python's time.time() print is an instant like any other.
func TestAnEpochIsReadWithItsFraction(t *testing.T) {
	for _, tc := range []struct {
		raw, want string
		unit      Unit
	}{
		{"1798483157.75", "2026-12-28T18:39:17.75Z", Seconds},
		{"1798483157.123456789", "2026-12-28T18:39:17.123456789Z", Seconds},
		{"1798483157000.5", "2026-12-28T18:39:17.0005Z", Millis},
		{"-1798483157.75", "1913-01-04T05:20:42.25Z", Seconds},
	} {
		got, unit, ok := ParseEpoch(tc.raw)
		if !ok || unit != tc.unit || got.Format(time.RFC3339Nano) != tc.want {
			t.Errorf("ParseEpoch(%q) = %s as %s (%v), want %s as %s", tc.raw, got.Format(time.RFC3339Nano), unit, ok, tc.want, tc.unit)
		}
	}
}

// An epoch is a base-10 number, and with a point in it one of nine digits or more: fewer are
// a version or a date somebody wrote with points. Anything else is somebody's version string,
// hash prefix or phone number, and coercing one into a date produces an answer
// that looks exactly like a real one.
func TestOnlyANumberOfItsSizeIsAnEpoch(t *testing.T) {
	for _, raw := range []string{"", "  ", "1.5", "2026.12", "1.29.4", "1798483157.", "1798483157.7e1", "1798483157.-5", "0x5A", "1e9", "1516242622abc", "yesterday", "--1"} {
		if _, _, ok := ParseEpoch(raw); ok {
			t.Errorf("ParseEpoch(%q) accepted something that is not an epoch", raw)
		}
	}
}

// FromSeconds guards the range before time.Unix sees it. NaN is listed by name
// because every comparison against it is false: a lone `math.Abs(v) > max`
// would answer "in range" and hand time.Unix a number that is not one.
func TestANumericDateOutsideTheRangeOfATimeIsRefused(t *testing.T) {
	for _, v := range []float64{
		math.NaN(),
		math.Inf(1),
		math.Inf(-1),
		1e300,
		-1e300,
	} {
		if got, ok := FromSeconds(v); ok {
			t.Errorf("FromSeconds(%v) = %s, want a refusal", v, got)
		}
	}
}

// RFC 7519 permits a NumericDate to carry a fraction, so a token that spells
// its expiry to the millisecond must not lose it.
func TestANumericDateKeepsItsFraction(t *testing.T) {
	got, ok := FromSeconds(1516242622.5)
	if !ok {
		t.Fatal("FromSeconds refused a fractional NumericDate")
	}
	if want := time.Unix(1516242622, 500*int64(time.Millisecond)).UTC(); !got.Equal(want) {
		t.Errorf("FromSeconds = %s, want %s", got.Format(time.RFC3339Nano), want.Format(time.RFC3339Nano))
	}
}

// Examples exists to be pasted back in. Every spelling it prints has to be one
// ParseInstant accepts, or the hint is telling somebody to type a string that
// does not work — which is the exact failure it was written to fix, Go's
// `Z07:00` having been rendered as though it were an example.
func TestEveryExampleParsesBackAsAnInstant(t *testing.T) {
	at := time.Date(2026, 9, 4, 15, 4, 5, 0, time.UTC)
	examples := Examples(at)
	if len(examples) == 0 {
		t.Fatal("Examples returned nothing")
	}
	for _, e := range examples {
		if strings.Contains(e, "Z07:00") || strings.Contains(e, "2006") {
			t.Errorf("example %q is a Go layout, not a time somebody can type", e)
		}
		if _, ok := ParseInstant(e, time.UTC); !ok {
			t.Errorf("Examples printed %q, which ParseInstant refuses", e)
		}
	}
	// The full-precision spelling has to survive the round trip exactly; the
	// shorter ones legitimately drop what they do not carry.
	if back, ok := ParseInstant(examples[0], time.UTC); !ok || !back.Equal(at) {
		t.Errorf("round trip of %q = %s, want %s", examples[0], back, at)
	}
}

// A spelling with no zone in it means the caller's zone, not UTC. Getting this
// backwards silently shifts every hand-typed time by the offset.
func TestAZonelessSpellingIsReadInTheGivenLocation(t *testing.T) {
	loc := time.FixedZone("test", 5*3600)
	got, ok := ParseInstant("2026-09-04 12:00:00", loc)
	if !ok {
		t.Fatal("ParseInstant refused a zoneless spelling")
	}
	if want := time.Date(2026, 9, 4, 12, 0, 0, 0, loc); !got.Equal(want) {
		t.Errorf("ParseInstant = %s, want %s", got, want)
	}
	// An RFC3339 offset is the whole reason to write one, so it wins over loc.
	got, ok = ParseInstant("2026-09-04T12:00:00Z", loc)
	if !ok {
		t.Fatal("ParseInstant refused RFC3339")
	}
	if want := time.Date(2026, 9, 4, 12, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("ParseInstant ignored the offset it was given: %s, want %s", got, want)
	}
}

// An offset written the short way, or after a space as git writes a commit's
// date, names the instant as well as RFC3339's does: loc is not read, and what
// its clock skipped or showed twice is no concern of it.
func TestAShortSpellingKeepsTheOffsetItCarries(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip("no tz database to read Europe/Paris from")
	}
	for in, want := range map[string]string{
		"2026-09-04T12:00Z":           "2026-09-04T12:00:00Z",
		"2026-09-04T12:00-05:30":      "2026-09-04T17:30:00Z",
		"2026-09-04 12:00:00 +0200":   "2026-09-04T10:00:00Z",
		"2026-09-04 12:00:00 -0330":   "2026-09-04T15:30:00Z",
		"2026-09-04 12:00:00.5 +0000": "2026-09-04T12:00:00.5Z",
		// Paris had no 02:30 on the first of these days, and two on the second.
		"2026-03-29T02:30Z":         "2026-03-29T02:30:00Z",
		"2026-03-29 02:30:00 +0100": "2026-03-29T01:30:00Z",
		"2026-10-25T02:30+01:00":    "2026-10-25T01:30:00Z",
		"2026-10-25 02:30:00 +0200": "2026-10-25T00:30:00Z",
		// The offset without a colon, or as hours alone: `date +%z`, ISO 8601's
		// basic spelling and what PostgreSQL prints.
		"2026-09-04T12:00:00+0200":    "2026-09-04T10:00:00Z",
		"2026-09-04T12:00:00.25-0530": "2026-09-04T17:30:00.25Z",
		"2026-09-04T12:00+0200":       "2026-09-04T10:00:00Z",
		"2026-09-04T12:00:00+02":      "2026-09-04T10:00:00Z",
		"2026-09-04T12:00-05":         "2026-09-04T17:00:00Z",
		"2026-09-04 12:00:00+02":      "2026-09-04T10:00:00Z",
		"2026-09-04 12:00:00.5-03":    "2026-09-04T15:00:00.5Z",
		"2026-09-04 12:00:00+05:30":   "2026-09-04T06:30:00Z",
		"2026-09-04 12:00:00+0530":    "2026-09-04T06:30:00Z",
		"2026-03-29T02:30:00+01":      "2026-03-29T01:30:00Z",
	} {
		got, ok := ParseInstant(in, paris)
		if !ok || got.UTC().Format(time.RFC3339Nano) != want {
			t.Errorf("ParseInstant(%q) = %s, %v, want %s", in, got.UTC().Format(time.RFC3339Nano), ok, want)
		}
		if _, skipped := SkippedWallClock(in, paris); skipped {
			t.Errorf("%q names its offset and is said to be skipped", in)
		}
		if _, _, twice := AmbiguousWallClock(in, paris); twice {
			t.Errorf("%q names its offset and is said to be ambiguous", in)
		}
	}
}

// A date written correctly with a field that does not exist is named by that
// field; a string that is not written as a date at all is not.
//
// Including one that goes wrong early: Go's parser reports a month of 13
// before it has read what follows, so "2026-13-01 garbage" and "2026-13"
// answered "month" — and fixing the month was then answered with "not an
// instant this understands", the first refusal having pointed at the wrong
// thing.
func TestOutOfRangeNamesTheFieldThatDoesNotExist(t *testing.T) {
	for in, want := range map[string]string{
		"2026-02-30":                    "day",
		"2026-13-01":                    "month",
		"2026-09-24 25:00":              "hour",
		"2026-09-24 10:61":              "minute",
		"2026-09-24 10:00:61":           "second",
		"2026-09-24T10:00:00+25:00":     "time zone offset hour",
		"2026-13-24T10:00:00Z":          "month",
		"2026-13-24T10:00:00-05:00":     "month",
		"2026-13-24T10:00:00.250+01:00": "month", // Go reads a fraction after any seconds
		"2026-09-24 10:00:61,5":         "second",
		"2026-09-24 9:61":               "minute", // Go reads the hour in one digit too
		"2026-09-24 9:00:61":            "second",
		"2026-09-24 9:00:61.5":          "second",
		"2026-13-24T9:00:00Z":           "month",
		"2026-13-24T9:00:00.250+01:00":  "month",
		"2026-09-24T9:00:00+25:00":      "time zone offset hour",
		"2026-13-24T10:00Z":             "month",
		"2026-09-24T10:61+02:00":        "minute",
		"2026-02-30 10:00:00 +0200":     "day",
		"2026-09-24 9:00:61 -0500":      "second",
		"2026-13-24 10:00:00 +2":        "", // not an offset of any layout
		"2026-09-24T10:00:00+25":        "time zone offset hour",
		"2026-09-24T10:00:00+24":        "time zone offset hour",
		"2026-09-24 10:00:00-99":        "time zone offset hour",
		"2026-09-24T10:00:00+0260":      "time zone offset minute",
		"2026-09-24T10:00+2500":         "time zone offset hour",
		"2026-13-24T10:00:00+02":        "month",
		"2026-09-24 9:61.5":             "",
		"2026-09-24 123:00":             "",
		"2026-13-01 garbage":            "", // not the shape of any layout
		"2026-13":                       "",
		"2026-13-01T10":                 "",
		"2026-09-24 10:61.5":            "", // no layout here has seconds to carry the fraction
		"2026-09-24":                    "", // a real date
		"yesterday":                     "", // not a date at all
		"":                              "",
	} {
		if got := OutOfRange(in, time.UTC); got != want {
			t.Errorf("OutOfRange(%q) = %q, want %q", in, got, want)
		}
	}
}

// An offset is held to what RangeHint says: under 24 hours, its minutes 00 to
// 59. Go's own parser lets +24:59 through and reads +05:60 as +06:00, so the
// hint refusing +25:00 stated a rule an accepted value had just broken.
func TestAnOffsetNoZoneHasIsRefusedAndNamed(t *testing.T) {
	for in, want := range map[string]string{
		"2026-09-24T10:00:00+24:00":     "time zone offset hour",
		"2026-09-24T10:00:00+24:59":     "time zone offset hour",
		"2026-09-24T10:00:00-24:00":     "time zone offset hour",
		"2026-09-24T10:00:00+05:60":     "time zone offset minute",
		"2026-09-24T10:00:00+05:61":     "time zone offset minute",
		"2026-09-24T10:00:00.5+05:60":   "time zone offset minute",
		"2026-09-24T10:00+24:00":        "time zone offset hour",
		"2026-09-24T10:00-05:60":        "time zone offset minute",
		"2026-09-24 10:00:00 +2459":     "time zone offset hour",
		"2026-09-24 10:00:00 -0560":     "time zone offset minute",
		"2026-09-24 10:00:00 +1400":     "",
		"2026-09-24T10:00Z":             "",
		"2026-09-24T10:00:00+14:00":     "",
		"2026-09-24T10:00:00-12:00":     "",
		"2026-09-24T10:00:00+05:59":     "",
		"2026-09-24T10:00:00Z":          "",
		"2026-09-24T10:00:00.123-03:30": "",
	} {
		if got := OutOfRange(in, time.UTC); got != want {
			t.Errorf("OutOfRange(%q) = %q, want %q", in, got, want)
		}
		if _, ok := ParseInstant(in, time.UTC); ok != (want == "") {
			t.Errorf("ParseInstant(%q) accepted = %v, want %v", in, ok, want == "")
		}
	}
	if !strings.Contains(RangeHint, "under 24 hours") || !strings.Contains(RangeHint, "minutes run 00 to 59") {
		t.Errorf("RangeHint = %q, want it to state the offset rule applied", RangeHint)
	}
}

// Stamp carries both halves because each is useless for the other's job: the
// exact spelling cannot be read at a glance, and the relative phrase cannot be
// pasted anywhere.
func TestStampCarriesBothTheExactTimeAndTheDistance(t *testing.T) {
	got := Stamp(time.Now().Add(-2 * time.Hour))
	if !strings.Contains(got, "T") || !strings.HasSuffix(got, ")") {
		t.Errorf("Stamp = %q, want an RFC3339 stamp and a parenthesised distance", got)
	}
	if !strings.Contains(got, "2h ago") {
		t.Errorf("Stamp = %q, want it to say how long ago", got)
	}
}

// Half an offset is not guessed at.
func TestAnOffsetThatCouldBeTwoIsRefused(t *testing.T) {
	for _, in := range []string{
		"2026-09-04T12:00:00+2", "2026-09-04T12:00:00+200", "2026-09-04T12:00:00+02:0",
		"2026-09-04T12:00:00 02", "2026-09-04T12+02", "2026-09-04+02",
		"2026-09-04T12:00:00+24", "2026-09-04T12:00:00+0199",
	} {
		if got, ok := ParseInstant(in, time.UTC); ok {
			t.Errorf("ParseInstant(%q) = %s, want it refused", in, got.UTC().Format(time.RFC3339))
		}
	}
}
