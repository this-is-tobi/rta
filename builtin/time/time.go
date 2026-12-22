// Package time is the built-in instant plugin: one capability that reads a
// timestamp in whatever form somebody has it and shows it in every form they
// might need next.
//
// It exists because the conversion is the part everybody gets wrong. An epoch
// number in a log line, a JWT's `exp`, a Kubernetes event's timestamp and a
// certificate's notAfter are all the same kind of fact spelled four ways, and
// answering "is that recent?" about any of them means either a second window
// with a converter in it or arithmetic done in the head — which is where the
// mistakes come from, in both directions. An agent is no better at it than a
// person; it is worse, because it will produce a confident wrong answer rather
// than reaching for a tool.
//
// Pure computation over its own argument, plus the machine's clock and zone.
// No network, no state, nothing to confine.
package time

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	stdtime "time"

	"github.com/this-is-tobi/rta/builtin/internal/timefmt"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Plugin returns the time plugin declaration.
func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name:    "time",
		Summary: "Read an instant in every form worth having: epoch, UTC, local, a named zone",
		Capabilities: []plugin.Capability{
			{
				ID:      "time.at",
				Title:   "Clock",
				Summary: "Convert an instant between epoch, UTC, local time and a named zone",
				// What the time is, said the way it is asked: `rta now` and `rta
				// date` are what a person types, and neither is in the ID or the
				// summary.
				Keywords: []string{"now", "date", "clock"},
				// Not HostSpecific, though two of its rows come from this
				// machine. The answer to `time at 1516242622` is the same
				// everywhere, and the two rows that are not — `local`, and
				// what `now` resolves to — carry the zone they were rendered
				// in, so a remote caller reading the server's clock can see
				// that is what they are reading. HostSpecific is for answers
				// that mislead when the server is not where you are sitting;
				// a labelled zone does not.
				//
				// Being the plugin's only previewable capability makes this
				// its dashboard tile, and with `when` defaulting to now that
				// tile is a clock showing UTC beside local. That is a
				// deliberate thing for it to be, not a side effect: correlating
				// a log line's UTC stamp against the wall clock is the most
				// common reason to want any of this.
				Safety:     plugin.Read,
				Idempotent: true,
				Detailed:   true,
				// The seconds on a tile are read as the time, so the pace of a
				// capability that reads no connection is the timer's own tick.
				// Left to itself it was thirty seconds, because `zone` has a
				// config key and any capability with one is taken to reach a
				// connection (plugin.Profilable): an instant up to half a minute
				// old, beside a row that said "just now".
				Refresh: plugin.PaceLocal,
				// An RFC3339 stamp with its zone is 29 cells and does not
				// survive being wrapped — half of one is not a timestamp.
				MinWidth: 40,
				Description: "Takes an instant in whatever form you have it — an epoch number at any " +
					"precision, an RFC3339 stamp, a plain date, or a duration either side of now " +
					"(`90m ago`, `in 2h`, `+90m`) — and shows it as UTC, as local time, as epoch " +
					"seconds and milliseconds, and as how long ago or away it is. With `zone`, in a " +
					"third timezone too. For `now` the how-long-ago row and the millisecond epoch say " +
					"nothing a clock needs, so they are left out unless `detail` asks for them; an " +
					"instant that was named keeps every row.\n\n" +
					"A bare number carries no unit, so the unit is chosen by magnitude and then " +
					"stated back to you in the `read-as` row: between 1970 and 1973 the ranges " +
					"overlap and no rule can resolve it. A time of day the local clock showed twice, the " +
					"night it went back, is answered as one of the two with the other named in an " +
					"`ambiguous` row; one it never showed is refused.",
				Agent: "`when` takes an epoch number at any precision, an RFC3339 stamp, a plain date, or a " +
					"duration either side of now (`90m ago`, `in 2h`); a bare number's unit is chosen by " +
					"magnitude and stated in the `read-as` row. `zone` adds an IANA timezone. Rows are utc, " +
					"local and epoch for now; `detail` adds `relative` and `epoch-ms`, always given for a named " +
					"instant. A local time the clock showed twice is answered as one, the other in `ambiguous`; " +
					"one it never showed is refused.",
				Inputs: []plugin.Field{
					{Name: "when", Type: plugin.String, Positional: true, Default: "now",
						Help: "an instant: now, an epoch number, 2026-09-04T12:00:00Z, 2026-09-04, or a relative duration like \"90m ago\""},
					{Name: "zone", Type: plugin.String, Config: "zone",
						Help: "also show it in this IANA timezone (Europe/Paris)"},
				},
				Run: runAt,
			},
		},
	}
}

func runAt(_ context.Context, req plugin.Request) (view.View, error) {
	when := strings.TrimSpace(req.String("when"))
	t, unit, err := resolve(when, stdtime.Now())
	if err != nil {
		return nil, err.WithInput("when")
	}
	// A clock keeps to the three rows it can tell you something with. The other
	// two are the answer to a conversion and stay on it, and on the page that
	// `detail` asks for.
	clock := isNow(when) && !req.Bool("detail")

	pairs := []view.Pair{
		{Key: "utc", Value: t.UTC().Format(stdtime.RFC3339)},
		{Key: "local", Value: withZone(t.In(timefmt.Zone()))},
	}

	// Cut before it is looked up, since the refusal of a name says it twice: no
	// zone's is as long, and the ellipsis keeps a cut one from being another's.
	if name := format.Clip(strings.TrimSpace(req.String("zone")), maxQuoted); name != "" {
		loc, zoneErr := stdtime.LoadLocation(name)
		if zoneErr != nil {
			return nil, view.Errorf("time.at.zone", "%q is not a timezone rta could load: %v", name, zoneErr).
				WithHint("an IANA name like Europe/Paris, America/New_York or UTC").WithInput("zone")
		}
		pairs = append(pairs, view.Pair{Key: loc.String(), Value: withZone(t.In(loc))})
	}

	if !clock {
		pairs = append(pairs, view.Pair{Key: "relative", Value: format.Relative(t)})
	}
	pairs = append(pairs, view.Pair{Key: "epoch", Value: strconv.FormatInt(t.Unix(), 10)})
	if !clock {
		pairs = append(pairs, view.Pair{Key: "epoch-ms", Value: strconv.FormatInt(t.UnixMilli(), 10)})
	}
	// Only when a unit was guessed. On every other input there was nothing to
	// assume, and a row saying so would be noise on the common path.
	if unit != "" {
		pairs = append(pairs, view.Pair{Key: "read-as", Value: string(unit)})
	}
	if note := ambiguousClock(strings.TrimSpace(req.String("when")), t); note != "" {
		pairs = append(pairs, view.Pair{Key: "ambiguous", Value: note})
	}
	return view.KeyValue{Pairs: pairs}, nil
}

// maxQuoted is how many characters of a value a refusal quotes. It is there to
// show the person what they gave, and its start does.
const maxQuoted = 64

// isNow is whether what somebody typed means the present: nothing, or the word.
func isNow(raw string) bool { return raw == "" || strings.EqualFold(raw, "now") }

// resolve turns what somebody typed into an instant, and names the epoch unit
// when it had to pick one.
//
// Order is by how specific the form is, not by how likely it is: `now` is a
// word, an epoch is digits, and everything else is a layout. Nothing here
// matches two of those, so the order is for reading rather than for
// correctness — except the unsigned-duration case at the end, which is a
// refusal and has to come after every form that would have succeeded.
func resolve(raw string, now stdtime.Time) (stdtime.Time, timefmt.Unit, *view.Error) {
	if isNow(raw) {
		return now, "", nil
	}
	if d, ok := relativeDuration(raw); ok {
		return now.Add(d), "", nil
	}
	if t, unit, ok := timefmt.ParseEpoch(raw); ok {
		return t, unit, nil
	}
	zone := timefmt.Zone()
	if t, ok := timefmt.ParseInstant(raw, zone); ok {
		if wall, skipped := timefmt.SkippedWallClock(raw, zone); skipped {
			return stdtime.Time{}, "", skippedClock(raw, wall, t)
		}
		return t, "", nil
	}
	shown := format.Clip(raw, maxQuoted)
	// A length of time is not an instant, and guessing which end of now it
	// hangs off would be wrong half the time. This is separate from the
	// message below because "I do not understand that" is unhelpful when the
	// value is understood perfectly and only the direction is missing.
	if _, parseErr := format.ParseDuration(raw); parseErr == nil {
		return stdtime.Time{}, "", view.Errorf("time.at.unsigned",
			"%q is a length of time, not an instant — in which direction?", shown).
			WithHint("say which: `" + shown + " ago`, or `in " + shown + "`")
	}
	if field := timefmt.OutOfRange(raw, zone); field != "" {
		return stdtime.Time{}, "", view.Errorf("time.at.unreadable",
			"%q is written as a date, but its %s is out of range", shown, field).WithHint(timefmt.RangeHint)
	}
	return stdtime.Time{}, "", view.Errorf("time.at.unreadable",
		"%q is not an instant this understands", shown).
		WithHint("`now`, an epoch number (1516242622), a relative duration (`90m ago`, `in 2h`), " +
			"or an exact time (" + strings.Join(timefmt.Examples(now), ", ") + ")")
}

// skippedClock refuses a reading of the clock that this machine's zone never
// showed, because the clocks went forward over it. moved is where Go put it, an
// hour or so on; the offset in force before the change is what lets the person
// name the instant they meant, and is read from half a day before it.
func skippedClock(raw string, wall, moved stdtime.Time) *view.Error {
	example := timefmt.SkippedExample(wall, moved)
	return view.Errorf("time.at.skipped",
		"%q never showed on this machine's clock — the clocks went forward over it", format.Clip(raw, maxQuoted)).
		WithHint("name the instant with an offset (" + example + "), or write a time the clock did show")
}

// ambiguousClock says so when raw is a reading of the clock this machine's
// zone showed twice, the night the clocks went back, and names the other
// instant it could have meant. t is the one that was answered.
//
// Said beside the answer rather than refused, as a reading the clock skipped
// is: that one names no instant at all, and this names two, one of which is
// what was asked for half the time. Every other row is right for the instant
// read, and the person who meant the other one needs the offset that names it.
func ambiguousClock(raw string, t stdtime.Time) string {
	zone := timefmt.Zone()
	first, second, ok := timefmt.AmbiguousWallClock(raw, zone)
	if !ok {
		return ""
	}
	which, other := "earlier", second
	if !t.Equal(first) {
		which, other = "later", first
	}
	return fmt.Sprintf("the clock showed this twice that day; read as the %s one, the other is %s (epoch %d), "+
		"so add an offset to name the one meant", which, withZone(other.In(zone)), other.Unix())
}

// relativeDuration reads the spellings that carry their own direction: `-90m`,
// `+90m`, `90m ago` and `in 90m`. A bare `90m` is not one of them, and resolve
// refuses it rather than picking a direction.
//
// The worded forms are not sugar. A CLI cannot be handed `-90m` as an argument
// without `--` in front of it — the leading dash is a flag to any parser that
// sees it first — so on the surface where this capability is most used, the
// signed spelling is the one with a trap in it and `90m ago` is the one that
// just works.
func relativeDuration(raw string) (stdtime.Duration, bool) {
	lower := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(raw, "+"), strings.HasPrefix(raw, "-"):
		d, err := format.ParseWindow(raw)
		return d, err == nil
	case strings.HasSuffix(lower, " ago"):
		d, err := format.ParseDuration(strings.TrimSpace(lower[:len(lower)-len(" ago")]))
		return -d, err == nil
	case strings.HasPrefix(lower, "in "):
		d, err := format.ParseDuration(strings.TrimSpace(lower[len("in "):]))
		return d, err == nil
	}
	return 0, false
}

// withZone spells an instant with the abbreviation of the zone it is being
// shown in. RFC3339 carries the offset but not the name, and "+02:00" in
// summer and "+01:00" in winter are the same zone — the abbreviation is what
// says so.
func withZone(t stdtime.Time) string {
	name, _ := t.Zone()
	stamp := t.Format(stdtime.RFC3339)
	if name == "" {
		return stamp
	}
	return stamp + " " + name
}
