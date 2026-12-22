package recent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// typed is a capability with an input of every type a run keeps, beside the
// three it never does.
func typed() plugin.Capability {
	return capWith("demo.query",
		str("host"), path("file"),
		plugin.Field{Name: "limit", Type: plugin.Int, Min: 1, Max: 100},
		plugin.Field{Name: "ratio", Type: plugin.Float},
		plugin.Field{Name: "all", Type: plugin.Bool},
		plugin.Field{Name: "timeout", Type: plugin.Duration},
		plugin.Field{Name: "type", Type: plugin.String, Options: []string{"a", "mx"}},
		plugin.Field{Name: "tag", Type: plugin.StringSlice},
		plugin.Field{Name: "show", Type: plugin.StringSlice, Options: []string{"head", "body"}},
		plugin.Field{Name: "header", Type: plugin.StringSlice},
		plugin.Field{Name: "passphrase", Type: plugin.Secret},
		plugin.Field{Name: "data", Type: plugin.SecretSlice},
		plugin.Field{Name: "body", Type: plugin.Text},
		str("api-token"),
	)
}

// known answers for the capabilities it is given, as the registry does.
func known(caps ...plugin.Capability) func(string) (plugin.Capability, bool) {
	return func(id string) (plugin.Capability, bool) {
		for _, c := range caps {
			if c.ID == id {
				return c, true
			}
		}
		return plugin.Capability{}, false
	}
}

// submit keeps one run of c the way the TUI does.
func submit(c plugin.Capability, profile string, values map[string]any) {
	RecordRun(plugin.SurfaceTUI, c, profile, values)
}

// onDisk is the file as another program would read it.
func onDisk(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// planted writes the file somebody else might have left.
func planted(t *testing.T, content any) {
	t.Helper()
	raw, err := json.Marshal(content)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// A run comes back with each value in the type its input declares, so a form
// opened on it is seeded as it would be by the run itself.
func TestARunComesBackAsItWasSubmitted(t *testing.T) {
	isolated(t)
	c := typed()
	values := map[string]any{
		"host": "example.com", "file": "./hosts", "limit": 5, "ratio": 0.5, "all": true,
		"timeout": "30s", "type": "mx", "tag": []string{"team", "a,b"}, "show": []string{"head", "body"},
		"header": []string{"Accept: text/html", "application/json"},
	}
	submit(c, "staging", values)

	got := Runs(known(c))
	if len(got) != 1 {
		t.Fatalf("%d runs came back, want the one submitted: %v", len(got), got)
	}
	if got[0].Capability != c.ID || got[0].Profile != "staging" || got[0].At.IsZero() {
		t.Errorf("the run is %q on %q at %v", got[0].Capability, got[0].Profile, got[0].At)
	}
	if !reflect.DeepEqual(got[0].Values, values) {
		t.Errorf("values = %#v\nwant     %#v", got[0].Values, values)
	}
}

// A form somebody submitted is the one thing that makes a run, so the surface
// that has forms is the only one that may keep one. Named rather than "not
// MCP": a surface added later is refused until it is written here.
func TestOnlyTheTUIKeepsARun(t *testing.T) {
	isolated(t)
	c := typed()
	for _, s := range []plugin.Surface{
		plugin.SurfaceCLI, plugin.SurfaceMCP, plugin.SurfaceCompletion, plugin.SurfaceUnknown, "later",
	} {
		RecordRun(s, c, "", map[string]any{"host": "example.com"})
		if got := Runs(known(c)); len(got) != 0 {
			t.Errorf("the %q surface kept a run: %v", s, got)
		}
	}
	if _, err := os.Stat(Path()); !os.IsNotExist(err) {
		t.Errorf("a file was written for a surface that may not keep a run: %v", err)
	}
}

// refused is every kind of value a run is not kept with, each beside the input
// it was given to.
func refused() map[string]struct {
	input string
	value any
} {
	return map[string]struct {
		input string
		value any
	}{
		"a secret":                {"passphrase", notAKey},
		"a list of secrets":       {"data", []string{"password=" + notAKey}},
		"free text":               {"body", "a body " + notAKey},
		"an input named for one":  {"api-token", notAKey},
		"a header that is one":    {"header", []string{"Accept: text/html", "X-Api-Key: " + notAKey}},
		"half a header":           {"header", []string{"Cookie: a=b", notAKey}},
		"a URL with a password":   {"host", "https://user:" + notAKey + "@example.com"},
		"a URL with a signature":  {"host", "https://example.com/?sig=" + notAKey},
		"text drawn as another":   {"host", notAKey + string(rune(0x202e)) + "moc"},
		"two lines":               {"host", notAKey + "\nsecond"},
		"a value past the length": {"host", notAKey + strings.Repeat("a", maxValue)},
		"a list past the length":  {"tag", []string{notAKey, strings.Repeat("a", maxValue-len(notAKey))}},
		"one of a list":           {"tag", []string{"team", "https://user:" + notAKey + "@example.com"}},
	}
}

// What a run may not keep is not in the file under any name, and nothing says
// there was something to leave out: a box that comes back empty is the whole
// of what a refusal shows.
func TestAValueARunMayNotKeepIsNowhereInTheFile(t *testing.T) {
	for name, tc := range refused() {
		t.Run(name, func(t *testing.T) {
			isolated(t)
			c := typed()
			submit(c, "", map[string]any{"limit": 5, tc.input: tc.value})

			got := Runs(known(c))
			if len(got) != 1 || !reflect.DeepEqual(got[0].Values, map[string]any{"limit": 5}) {
				t.Errorf("the run came back as %v, want its limit and nothing about the rest", got)
			}
			raw := onDisk(t)
			if strings.Contains(raw, notAKey) || strings.Contains(raw, `"`+tc.input+`"`) {
				t.Errorf("%s left something of itself in the file:\n%s", name, raw)
			}
		})
	}
}

// A toggle and a word from a closed set are kept whatever their input is
// called, since neither can hold a credential.
func TestAToggleAndAChoiceAreKeptWhateverTheyAreCalled(t *testing.T) {
	isolated(t)
	c := capWith("demo.login",
		plugin.Field{Name: "token", Type: plugin.Bool},
		plugin.Field{Name: "password", Type: plugin.String, Options: []string{"ask", "none"}})
	values := map[string]any{"token": true, "password": "ask"}
	submit(c, "", values)

	if got := Runs(known(c)); len(got) != 1 || !reflect.DeepEqual(got[0].Values, values) {
		t.Errorf("runs = %v, want both answers", got)
	}
}

// A run nothing may be kept of is the capability's own entry in the catalogue
// under another name, and one given nothing is the same thing.
func TestARunWithNothingToKeepIsNotKept(t *testing.T) {
	isolated(t)
	c := typed()
	submit(c, "", nil)
	submit(c, "", map[string]any{"passphrase": notAKey})
	submit(c, "", map[string]any{"detail": true, "profile": "staging"})

	if got := Runs(known(c)); len(got) != 0 {
		t.Errorf("runs = %v, want none", got)
	}
	if _, err := os.Stat(Path()); !os.IsNotExist(err) {
		t.Errorf("a file was written for runs that were not kept: %v", err)
	}
}

// The same capability, profile and values is one run however often it is made,
// and the last one made is the first. Two that differ only by a value that was
// refused are the same run here, because the file has nothing to tell them
// apart by.
func TestARepeatedRunMovesToTheFront(t *testing.T) {
	isolated(t)
	c := typed()
	submit(c, "", map[string]any{"host": "first", "limit": 5, "tag": []string{"a"}, "passphrase": "one"})
	submit(c, "", map[string]any{"host": "second"})
	submit(c, "", map[string]any{"host": "first", "limit": 5, "tag": []string{"a"}, "passphrase": "two"})

	if got := hosts(Runs(known(c))); !reflect.DeepEqual(got, []string{"first", "second"}) {
		t.Errorf("runs = %v, want the repeated one first and once", got)
	}
	for range maxRuns {
		submit(c, "", map[string]any{"host": "third"})
	}
	if got := hosts(Runs(known(c))); !reflect.DeepEqual(got, []string{"third", "first", "second"}) {
		t.Errorf("runs = %v, want one made over and over to take one place", got)
	}
}

// A number past what a float64 holds comes back as it was given, and not as
// the nearest one that does.
func TestALargeNumberComesBackAsItWasGiven(t *testing.T) {
	isolated(t)
	c := capWith("demo.seek", plugin.Field{Name: "offset", Type: plugin.Int})
	submit(c, "", map[string]any{"offset": 1<<53 + 1})
	if got := valuesOf(Runs(known(c))); !reflect.DeepEqual(got, []map[string]any{{"offset": 1<<53 + 1}}) {
		t.Errorf("read back as %v, want the offset given", got)
	}
}

// A run is of the connection it went to: the same values under another
// profile are another run.
func TestTheSameValuesUnderAnotherProfileAreAnotherRun(t *testing.T) {
	isolated(t)
	c := typed()
	for _, profile := range []string{"", "staging", "staging/analytics"} {
		submit(c, profile, map[string]any{"host": "db"})
	}
	var got []string
	for _, r := range Runs(known(c)) {
		got = append(got, r.Profile)
	}
	if !reflect.DeepEqual(got, []string{"staging/analytics", "staging", ""}) {
		t.Errorf("the runs are of %q, want one of each connection", got)
	}
}

func TestOnlyTheLastThirtyRunsAreKept(t *testing.T) {
	isolated(t)
	c := typed()
	for i := range maxRuns + 3 {
		submit(c, "", map[string]any{"host": fmt.Sprintf("host-%d", i)})
	}
	got := hosts(Runs(known(c)))
	if len(got) != 30 || got[0] != "host-32" || got[29] != "host-3" {
		t.Errorf("%d runs from %s to %s, want the last thirty, newest first", len(got), got[0], got[len(got)-1])
	}
	var held struct{ Runs []json.RawMessage }
	if err := json.Unmarshal([]byte(onDisk(t)), &held); err != nil || len(held.Runs) != 30 {
		t.Errorf("the file holds %d runs (%v), want the thirty", len(held.Runs), err)
	}
}

// The two halves of the file are written by different runs and each keeps the
// other: a command at a terminal does not cost somebody their runs, and a run
// does not cost them their suggestions. A file from before there were runs has
// none, and keeps what it had.
func TestTheRunsAndTheShortlistsKeepEachOther(t *testing.T) {
	isolated(t)
	c := typed()
	planted(t, map[string]any{
		"inputs": map[string][]string{Key("", c.ID, "host"): {"before"}},
		"order":  []string{Key("", c.ID, "host")},
	})
	if got := Runs(known(c)); len(got) != 0 {
		t.Fatalf("a file with no runs in it answered %v", got)
	}
	submit(c, "", map[string]any{"host": "a-run"})
	if got := Load().For("", c.ID, "host"); !reflect.DeepEqual(got, []string{"before"}) {
		t.Errorf("after a run the shortlist is %v, want it as it was", got)
	}
	Record(plugin.SurfaceCLI, c, "", map[string]any{"host": "typed"})
	if got := hosts(Runs(known(c))); !reflect.DeepEqual(got, []string{"a-run"}) {
		t.Errorf("after a command the runs are %v, want the one there was", got)
	}
	if got := Load().For("", c.ID, "host"); !reflect.DeepEqual(got, []string{"typed", "before"}) {
		t.Errorf("the shortlist is %v, want both", got)
	}
}

func TestTheFileOfRunsIsPrivate(t *testing.T) {
	isolated(t)
	submit(typed(), "", map[string]any{"host": "db"})
	info, err := os.Stat(Path())
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("mode = %o, want 600", mode)
	}
}

// The file is one anything running as this user can write, so what is read
// from it is held to what may be written to it: an entry is worth the values
// that pass, in the types their inputs declare, and one with none is nothing.
func TestAPlantedRunIsHeldToTheRulesOfWritingOne(t *testing.T) {
	c := typed()
	run := func(values map[string]any) map[string]any {
		return map[string]any{"capability": c.ID, "values": values, "at": "2026-01-02T03:04:05Z"}
	}
	for name, tc := range map[string]struct {
		entry any
		want  map[string]any
	}{
		"as rta writes it":             {run(map[string]any{"host": "db", "limit": 5}), map[string]any{"host": "db", "limit": 5}},
		"a capability there is not":    {map[string]any{"capability": "demo.gone", "values": map[string]any{"host": "db"}}, nil},
		"an input there is not":        {run(map[string]any{"gone": "x", "host": "db"}), map[string]any{"host": "db"}},
		"only inputs there are not":    {run(map[string]any{"gone": "x", "detail": true, "yes": true}), nil},
		"text where a number goes":     {run(map[string]any{"limit": "5"}), nil},
		"part of a number":             {run(map[string]any{"limit": 1.5}), nil},
		"a number out of range":        {run(map[string]any{"limit": 5000}), nil},
		"a word outside the set":       {run(map[string]any{"type": "txt"}), nil},
		"text where a yes goes":        {run(map[string]any{"all": "true"}), nil},
		"a duration with no unit":      {run(map[string]any{"timeout": "30"}), nil},
		"a list of other things":       {run(map[string]any{"tag": []any{"a", 5}}), nil},
		"a list in a list":             {run(map[string]any{"tag": []any{[]any{"a"}}}), nil},
		"an empty list":                {run(map[string]any{"tag": []any{}}), nil},
		"text where a list goes":       {run(map[string]any{"tag": "a"}), nil},
		"a closed set chosen for ever": {run(map[string]any{"show": []any{"head", "head", "head"}}), nil},
		"an object":                    {run(map[string]any{"host": map[string]any{"a": 1}}), nil},
		"nothing at all":               {run(map[string]any{"host": nil}), nil},
		"no run":                       {"a sentence", nil},
		"a profile that is no name":    {map[string]any{"capability": c.ID, "profile": 5, "values": map[string]any{"host": "db"}}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			isolated(t)
			planted(t, map[string]any{"runs": []any{tc.entry, run(map[string]any{"host": "after"})}})
			got := Runs(known(c))
			want := []map[string]any{{"host": "after"}}
			if tc.want != nil {
				want = append([]map[string]any{tc.want}, want...)
			}
			if values := valuesOf(got); !reflect.DeepEqual(values, want) {
				t.Errorf("read back as %#v\nwant         %#v", values, want)
			}
		})
	}
	for name, tc := range refused() {
		t.Run(name, func(t *testing.T) {
			isolated(t)
			planted(t, map[string]any{"runs": []any{run(map[string]any{"limit": 5, tc.input: tc.value})}})
			if got := valuesOf(Runs(known(c))); !reflect.DeepEqual(got, []map[string]any{{"limit": 5}}) {
				t.Errorf("read back as %#v, want its limit and nothing else", got)
			}
		})
	}
}

// Two entries that are the same once what may not be kept is gone are one, and
// a file with more than rta keeps is read to the same length.
func TestAPlantedFileIsNoLongerThanOneRtaWrote(t *testing.T) {
	isolated(t)
	c := typed()
	var entries []any
	for i := range maxRuns * 3 {
		values := map[string]any{"host": fmt.Sprintf("host-%d", i/2), "gone": i}
		entries = append(entries, map[string]any{"capability": c.ID, "values": values})
	}
	planted(t, map[string]any{"runs": entries})
	got := hosts(Runs(known(c)))
	if len(got) != maxRuns || got[0] != "host-0" || got[maxRuns-1] != "host-29" {
		t.Errorf("read %d runs: %v, want the first thirty that differ", len(got), got)
	}
}

// Each half of the file is read on its own, so what is wrong with one costs
// nothing of the other.
func TestOneBrokenHalfOfTheFileCostsOnlyItself(t *testing.T) {
	c := typed()
	key := Key("", c.ID, "host")
	good := []any{map[string]any{"capability": c.ID, "values": map[string]any{"host": "db"}}}

	isolated(t)
	planted(t, map[string]any{"runs": "many", "inputs": map[string][]string{key: {"typed"}}})
	if got := Runs(known(c)); len(got) != 0 {
		t.Errorf("runs = %v, want none", got)
	}
	if got := Load().For("", c.ID, "host"); !reflect.DeepEqual(got, []string{"typed"}) {
		t.Errorf("the shortlist is %v, want it whatever the runs are", got)
	}
	submit(c, "", map[string]any{"host": "db"})
	if got := hosts(Runs(known(c))); !reflect.DeepEqual(got, []string{"db"}) {
		t.Errorf("runs = %v, want the next one kept in place of what was there", got)
	}

	planted(t, map[string]any{"runs": good, "inputs": "many"})
	if got := hosts(Runs(known(c))); !reflect.DeepEqual(got, []string{"db"}) {
		t.Errorf("runs = %v, want them whatever the shortlists are", got)
	}
}

// Past what rta writes there the file is nobody's list, and reading all of it
// is a cost something else would be choosing.
func TestAFileLargerThanRtaWritesIsNotRead(t *testing.T) {
	isolated(t)
	c := typed()
	planted(t, map[string]any{
		"padding": strings.Repeat("a", maxFile),
		"inputs":  map[string][]string{Key("", c.ID, "host"): {"typed"}},
		"runs":    []any{map[string]any{"capability": c.ID, "values": map[string]any{"host": "db"}}},
	})
	if got := Runs(known(c)); len(got) != 0 {
		t.Errorf("runs = %v, want none", got)
	}
	if got := Load(); len(got) != 0 {
		t.Errorf("shortlists = %v, want none", got)
	}
}

func hosts(runs []Run) []string {
	out := make([]string, 0, len(runs))
	for _, r := range runs {
		out = append(out, fmt.Sprint(r.Values["host"]))
	}
	return out
}

func valuesOf(runs []Run) []map[string]any {
	out := make([]map[string]any, 0, len(runs))
	for _, r := range runs {
		out = append(out, r.Values)
	}
	return out
}
