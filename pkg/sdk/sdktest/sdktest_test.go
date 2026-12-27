package sdktest

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/builtin/all"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// recorder stands in for *testing.T so these tests can assert that a broken
// plugin is caught. Every rule below was written against a plugin that
// violates it; without this, "the suite passes" and "the suite checks
// nothing" are the same observation.
type recorder struct {
	errs []string
	logs []string
}

func (*recorder) Helper() {}

func (r *recorder) Errorf(format string, args ...any) {
	r.errs = append(r.errs, fmt.Sprintf(format, args...))
}

func (r *recorder) Logf(format string, args ...any) {
	r.logs = append(r.logs, fmt.Sprintf(format, args...))
}

func (r *recorder) errText() string { return strings.Join(r.errs, "\n") }
func (r *recorder) logText() string { return strings.Join(r.logs, "\n") }

func noConfig() config { return config{skips: map[Rule]map[string]string{}} }

// ok is a capability that does everything right, so a test can change exactly
// one thing about it and attribute the failure.
func ok() plugin.Capability {
	return plugin.Capability{
		ID: "demo.item.list", Summary: "list items", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "limit", Type: plugin.Int, Default: 10, Min: 1, Max: 100}},
		Run: func(context.Context, plugin.Request) (view.View, error) {
			return view.Table{Columns: []view.Column{{Name: "name"}}, Rows: [][]string{{"a"}}}, nil
		},
	}
}

func TestACorrectPluginPassesEveryRule(t *testing.T) {
	rec := &recorder{}
	p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{ok()}}
	if !checkDeclaration(rec, p) {
		t.Fatalf("a correct plugin failed to validate:\n%s", rec.errText())
	}
	checkVerbs(rec, p, noConfig())
	checkSpelling(rec, p, noConfig())
	seen := drive(rec, p, noConfig(), t.TempDir(), nil)
	checkViews(rec, seen, noConfig())
	checkRedaction(rec, seen, noConfig())
	checkActions(rec, seen, noConfig())
	if len(rec.errs) > 0 {
		t.Fatalf("a correct plugin was rejected:\n%s", rec.errText())
	}
}

// An error names the input it is about by a name the capability declares, or
// a host acts on nothing: the form does not reopen and an agent is not told.
// One naming an input that is not there points at a box that is not there. A
// warning crosses the wire as an error does, and is held to the same rule,
// whichever kind of answer it sits beside.
func TestAnErrorNamingAnInputItDoesNotDeclareIsRejected(t *testing.T) {
	refused := func(name string) (view.View, error) {
		return nil, view.Errorf("demo.item.unknown", "no such item").WithInput(name)
	}
	warned := func(name string) (view.View, error) {
		return view.Table{Columns: []view.Column{{Name: "name"}}, Warnings: []view.Error{
			{Code: "demo.item.partial", Message: "one page was not read", Input: name},
		}}, nil
	}
	warnedValue := func(name string) (view.View, error) {
		return view.KeyValue{Pairs: []view.Pair{{Key: "name", Value: "x"}}, Warnings: []view.Error{
			{Code: "demo.item.look.alike", Message: "another item is drawn the same", Input: name, Advisory: true},
		}}, nil
	}
	check := func(run func(string) (view.View, error), name string) *recorder {
		c := ok()
		c.Run = func(context.Context, plugin.Request) (view.View, error) { return run(name) }
		rec := &recorder{}
		p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
		checkViews(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
		return rec
	}
	for what, run := range map[string]func(string) (view.View, error){
		"an error": refused, "a warning": warned, "a value's warning": warnedValue,
	} {
		if rec := check(run, "item"); !strings.Contains(rec.errText(), `"item", which it does not declare`) {
			t.Errorf("%s naming an undeclared input was accepted: %q", what, rec.errText())
		}
		if rec := check(run, "limit"); len(rec.errs) > 0 {
			t.Errorf("%s naming a declared input was refused: %s", what, rec.errText())
		}
	}
}

// An action names a section of a page, and only a run can say what that
// section holds: Validate sees an ID, and an ID that names a list of facts,
// or a list without the column a key reads, is a key that never opens
// anything. A section the answer leaves out is no finding, since a page
// rightly leaves a list out — no token, no repository.
func TestASectionActionIsHeldToTheSectionItNames(t *testing.T) {
	table := view.Table{Columns: []view.Column{{Name: "#"}, {Name: "Title"}}, Rows: [][]string{{"7", "a"}}, Total: 1}
	facts := view.KeyValue{Pairs: []view.Pair{{Key: "status", Value: "ok"}}}
	cases := []struct {
		name    string
		page    view.Sections
		wantSub string
	}{
		{"a section of facts", view.Sections{Items: []view.Section{{ID: "review", Title: "Review", View: facts}}}, `section "review"`},
		{"a list without the seeded column", view.Sections{Items: []view.Section{{ID: "review", Title: "Review",
			View: view.Table{Columns: []view.Column{{Name: "Title"}}, Rows: [][]string{{"a"}}, Total: 1}}}}, `no column "#"`},
		{"the section left out", view.Sections{Items: []view.Section{{ID: "summary", Title: "Summary", View: facts}}}, ""},
		{"the section held twice", view.Sections{Items: []view.Section{{ID: "review", Title: "Review", View: table},
			{ID: "review", Title: "Also review", View: table}}}, "holds 2 times"},
		{"the list it names", view.Sections{Items: []view.Section{{ID: "summary", Title: "Summary", View: facts},
			{ID: "review", Title: "Review", View: table}}}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := plugin.Capability{ID: "demo.home", Summary: "the morning page", Safety: plugin.Read, Idempotent: true,
				Actions: []plugin.Action{{Key: "enter", Label: "show", Target: "demo.item.show", Source: plugin.ActionRow,
					Section: "review", Seed: map[string]string{"number": "#"}}},
				Run: func(context.Context, plugin.Request) (view.View, error) { return tc.page, nil }}
			show := plugin.Capability{ID: "demo.item.show", Summary: "show one item", Safety: plugin.Read, Idempotent: true,
				Inputs: []plugin.Field{{Name: "number", Type: plugin.Int, Positional: true, Required: true, Help: "n"}},
				Run:    func(context.Context, plugin.Request) (view.View, error) { return facts, nil }}
			p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{home, show}}
			rec := &recorder{}
			checkActions(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
			switch {
			case tc.wantSub == "" && len(rec.errs) > 0:
				t.Errorf("refused:\n%s", rec.errText())
			case tc.wantSub != "" && (!strings.Contains(rec.errText(), tc.wantSub) || !strings.Contains(rec.errText(), string(RuleActions))):
				t.Errorf("want an error under %s mentioning %q, got:\n%s", RuleActions, tc.wantSub, rec.errText())
			}
		})
	}
}

// A seed that says the row does not hold an input, or that the page does, names no
// column, and the section is not held to one.
func TestASeedFromNoColumnIsNotAColumnTheSectionLacks(t *testing.T) {
	for _, word := range []string{plugin.NoColumn, plugin.FromPage} {
		t.Run(word, func(t *testing.T) { sectionSeededFrom(t, word) })
	}
}

func sectionSeededFrom(t *testing.T, word string) {
	t.Helper()
	file := plugin.Field{Name: "file", Type: plugin.String, Positional: true, Default: "a", Help: "f"}
	list := view.Table{Columns: []view.Column{{Name: "Hash"}}, Rows: [][]string{{"abc1234"}}, Total: 1}
	page := view.Sections{Items: []view.Section{{ID: "log", Title: "Log", View: list}}}
	home := plugin.Capability{ID: "demo.home", Summary: "the page", Safety: plugin.Read, Idempotent: true,
		Actions: []plugin.Action{{Key: "enter", Label: "patch", Target: "demo.diff", Source: plugin.ActionRow, Section: "log",
			Seed: map[string]string{"commit": "Hash", "file": word}}},
		Inputs: []plugin.Field{file},
		Run:    func(context.Context, plugin.Request) (view.View, error) { return page, nil }}
	diff := plugin.Capability{ID: "demo.diff", Summary: "a diff", Safety: plugin.Read, Idempotent: true,
		Inputs: []plugin.Field{file, {Name: "commit", Type: plugin.String, Positional: true, Help: "c"}},
		Run:    func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "x"}, nil }}
	p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{home, diff}}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	checkActions(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
	if len(rec.errs) > 0 {
		t.Errorf("refused:\n%s", rec.errText())
	}
}

// A key on a node reads a tree and a key on a row a table, and a section holding the
// other is a key no line of the page offers.
func TestASectionActionIsHeldToTheListItsSourceReads(t *testing.T) {
	tree := view.Tree{Roots: []view.Node{{Label: "docs/", Children: []view.Node{{Label: "a.md", Ref: "docs/a.md"}}}}}
	table := view.Table{Columns: []view.Column{{Name: "Name"}}, Rows: [][]string{{"a.md"}}, Total: 1}
	for _, tc := range []struct {
		name    string
		source  plugin.ActionSource
		holds   view.View
		wantSub string
	}{
		{"a node action on a tree", plugin.ActionNode, tree, ""},
		{"a node action on a table", plugin.ActionNode, table, "holds a table; a node action reads a tree"},
		{"a row action on a tree", plugin.ActionRow, tree, "holds a tree; a row action reads a table"},
	} {
		home := plugin.Capability{ID: "demo.home", Summary: "the page", Safety: plugin.Read, Idempotent: true,
			Actions: []plugin.Action{{Key: "enter", Label: "show", Target: "demo.item.show", Source: tc.source, Section: "files"}},
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.Sections{Items: []view.Section{{ID: "files", Title: "Files", View: tc.holds}}}, nil
			}}
		p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{home}}
		rec := &recorder{}
		checkActions(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
		if tc.wantSub == "" && len(rec.errs) > 0 || !strings.Contains(rec.errText(), tc.wantSub) {
			t.Errorf("%s: want an error mentioning %q, got:\n%s", tc.name, tc.wantSub, rec.errText())
		}
	}
}

// A key that names no section reads the table that is the whole answer, or a page's
// only one. On a page of several it is offered on no row and refused where it is
// pressed, and Validate cannot see it, since what a page holds is known when it is run.
func TestAPlainRowKeyOnAPageOfSeveralListsIsRejected(t *testing.T) {
	rows := func(id string) view.Section {
		return view.Section{ID: id, Title: id, View: view.Table{Columns: []view.Column{{Name: "Name"}}, Rows: [][]string{{"a"}}, Total: 1}}
	}
	tree := func(id string) view.Section {
		return view.Section{ID: id, Title: id, View: view.Tree{Roots: []view.Node{{Label: "a", Ref: "a"}}}}
	}
	nested := view.Section{ID: "more", Title: "more", View: view.Sections{Items: []view.Section{rows("inner")}}}
	page := func(items ...view.Section) view.View { return view.Sections{Items: items} }
	plain := func(source plugin.ActionSource) plugin.Action {
		return plugin.Action{Key: "w", Label: "why", Target: "demo.item.show", Source: source}
	}
	on := func(source plugin.ActionSource, section string) plugin.Action {
		a := plain(source)
		a.Section = section
		return a
	}
	const row, node = plugin.ActionRow, plugin.ActionNode
	for _, tc := range []struct {
		name    string
		actions []plugin.Action
		answer  view.View
		wantSub string
	}{
		{"a row key and two tables", []plugin.Action{plain(row)}, page(rows("one"), rows("two")), "holds several tables (one, two)"},
		{"a row key and a table nested under another", []plugin.Action{plain(row)}, page(rows("one"), nested), "holds several tables (one)"},
		{"a node key and two trees", []plugin.Action{plain(node)}, page(tree("one"), tree("two")), "holds several trees (one, two)"},
		{"a row key bound on one of them too", []plugin.Action{plain(row), on(row, "two")}, page(rows("one"), rows("two")), ""},
		{"a row key and one table beside a tree", []plugin.Action{plain(row)}, page(rows("one"), tree("two")), ""},
		{"a node key and one tree beside two tables", []plugin.Action{plain(node)}, page(tree("one"), rows("two"), rows("three")), ""},
		{"a row key and only tables no section of the page is", []plugin.Action{plain(row)},
			page(view.Section{ID: "more", Title: "more", View: page(rows("one"), rows("two"))}), ""},
		{"a key that reads no row", []plugin.Action{plain(plugin.ActionNone)}, page(rows("one"), rows("two")), ""},
		{"the table that is the whole answer", []plugin.Action{plain(row)}, rows("one").View, ""},
	} {
		home := ok()
		home.ID, home.Actions = "demo.home", tc.actions
		home.Run = func(context.Context, plugin.Request) (view.View, error) { return tc.answer, nil }
		p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{home}}
		rec := &recorder{}
		checkActions(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
		switch {
		case tc.wantSub == "" && len(rec.errs) > 0:
			t.Errorf("%s: refused:\n%s", tc.name, rec.errText())
		case tc.wantSub != "" && (!strings.Contains(rec.errText(), tc.wantSub) || !strings.Contains(rec.errText(), string(RuleActions))):
			t.Errorf("%s: want an error under %s mentioning %q, got:\n%s", tc.name, RuleActions, tc.wantSub, rec.errText())
		}
	}
}

// The TUI opens a Detailed capability on its detail page, so that is the page the keys on
// its rows are pressed on, and the list the suite ran it for is another answer. It is run
// for that page as well, and for the keys alone: every other rule is about the answer a
// script and an agent are given.
func TestTheDetailPageIsReadForTheKeysOnItsRows(t *testing.T) {
	list := view.Table{Columns: []view.Column{{Name: "name"}}, Rows: [][]string{{"a"}}, Total: 1}
	facts := view.KeyValue{Pairs: []view.Pair{{Key: "name", Value: "a"}}, Redacted: []string{"not here"},
		Warnings: []view.Error{{Code: "demo.item.partial", Message: "one page was not read", Input: "not here"}}}
	page := view.Sections{Items: []view.Section{{ID: "one", Title: "one", View: list}, {ID: "two", Title: "two", View: list},
		{ID: "facts", Title: "facts", View: facts}}}
	drives := func(mutate func(*plugin.Capability), cfg config, inputs map[string]any) (*recorder, []bool) {
		var ran []bool
		c := ok()
		c.Detailed, c.Copy = true, "name"
		c.Actions = []plugin.Action{{Key: "w", Label: "why", Target: "demo.item.show", Source: plugin.ActionRow}}
		c.Run = func(_ context.Context, req plugin.Request) (view.View, error) {
			ran = append(ran, req.Bool("detail"))
			if req.Bool("detail") {
				return page, nil
			}
			return list, nil
		}
		mutate(&c)
		rec := &recorder{}
		p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
		seen := drive(rec, p, cfg, t.TempDir(), map[string]map[string]any{c.ID: inputs})
		checkViews(rec, seen, cfg)
		checkRedaction(rec, seen, cfg)
		checkActions(rec, seen, cfg)
		return rec, ran
	}
	as := func(*plugin.Capability) {}

	rec, ran := drives(as, noConfig(), nil)
	if !slices.Equal(ran, []bool{false, true}) {
		t.Errorf("a list with a key on its rows was run with detail %v, want once without and once with", ran)
	}
	if len(rec.errs) != 1 || !strings.Contains(rec.errText(), "holds several tables (one, two)") {
		t.Errorf("want the plain key refused on the detail page and nothing else, got:\n%s", rec.errText())
	}
	for name, tc := range map[string]struct {
		mutate func(*plugin.Capability)
		cfg    config
		inputs map[string]any
		want   []bool
	}{
		"no key on a row":           {func(c *plugin.Capability) { c.Actions = nil }, noConfig(), nil, []bool{false}},
		"no detail page":            {func(c *plugin.Capability) { c.Detailed = false }, noConfig(), nil, []bool{false}},
		"the test gave the page":    {as, noConfig(), map[string]any{"detail": true}, []bool{true}},
		"the rule is waived":        {as, config{skips: map[Rule]map[string]string{RuleActions: {"demo.item.list": "why"}}}, nil, []bool{false}},
		"it is not run unasked":     {func(c *plugin.Capability) { c.NoPreview = true }, noConfig(), nil, nil},
		"it changes something":      {func(c *plugin.Capability) { c.Safety = plugin.Write }, noConfig(), nil, []bool{false}},
		"the test asked to run one": {func(c *plugin.Capability) { c.NoPreview = true }, config{previews: map[string]string{"demo.item.list": "why"}}, nil, []bool{false, true}},
	} {
		if _, ran := drives(tc.mutate, tc.cfg, tc.inputs); !slices.Equal(ran, tc.want) {
			t.Errorf("%s: run with detail %v, want %v", name, ran, tc.want)
		}
	}
}

// Copy names the column `c` copies from a result, and only a run can say
// whether the column is there: Validate sees a well-formed name, and a name
// that misses the view is a copy key that hints on the footer and never
// fires.
func TestACopyNamingAColumnTheViewLacksIsRejected(t *testing.T) {
	c := ok()
	c.Copy = "nope"
	p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
	rec := &recorder{}
	checkActions(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
	if !strings.Contains(rec.errText(), `Copy "nope"`) || !strings.Contains(rec.errText(), string(RuleActions)) {
		t.Fatalf("a Copy naming a missing column was not rejected under %s:\n%s", RuleActions, rec.errText())
	}

	c.Copy = "name"
	p.Capabilities[0] = c
	rec = &recorder{}
	checkActions(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
	if len(rec.errs) > 0 {
		t.Fatalf("a Copy naming a real column was rejected:\n%s", rec.errText())
	}
}

// Two inputs sharing a name reaches pflag, which panics with "flag
// redefined" while the command tree is built — killing every rta
// invocation, doctor included. Caught by Validate itself, via
// checkDeclaration, the same path real plugin loading takes.
func TestTwoInputsWithOneNameAreRejected(t *testing.T) {
	c := ok()
	c.Inputs = append(c.Inputs, plugin.Field{Name: "limit", Type: plugin.String})
	p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
	rec := &recorder{}
	if checkDeclaration(rec, p) {
		t.Fatal("a plugin with two inputs sharing a name passed declaration checks")
	}
	if !strings.Contains(rec.errText(), `declares input "limit" twice`) {
		t.Errorf("duplicate input accepted: %q", rec.errText())
	}
}

// The failure this pins is silent everywhere else: Resolve does not recognise
// the Go type, leaves the string in place, and req.Int hands the handler 0 —
// while --help advertises a default that never applies. Refused by Validate,
// which the suite reports.
func TestADefaultTheDeclaredTypeCannotHoldIsRejected(t *testing.T) {
	c := ok()
	c.Inputs = []plugin.Field{{Name: "timeout", Type: plugin.Int, Default: "30"}}
	rec := &recorder{}
	if checkDeclaration(rec, plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}) ||
		!strings.Contains(rec.errText(), `input "timeout" default is written as text`) {
		t.Errorf("mistyped default accepted: %q", rec.errText())
	}
}

func TestADefaultOutsideItsOwnOptionsIsRejected(t *testing.T) {
	c := ok()
	c.Inputs = []plugin.Field{{Name: "mode", Type: plugin.String, Options: []string{"fast", "slow"}, Default: "quick"}}
	rec := &recorder{}
	if checkDeclaration(rec, plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}) ||
		!strings.Contains(rec.errText(), "not one of its options") {
		t.Errorf("unreachable default accepted: %q", rec.errText())
	}
}

// A default every accessor reads as declared is not a finding. The suite's
// own copies of these rules reported a list default among its options as
// the text "[red]", and a bare string for a list or a float64 for an Int as
// read as the zero — conformance failures for plugins that load and run.
// The widths an integer legitimately arrives in keep passing: YAML hands the
// config loader uint64 and JSON hands it float64.
func TestADefaultTheHostReadsIsAccepted(t *testing.T) {
	for _, f := range []plugin.Field{
		{Name: "kinds", Type: plugin.StringSlice, Options: []string{"red", "blue"}, Default: []string{"red"}},
		{Name: "kinds", Type: plugin.StringSlice, Default: "red"},
		{Name: "n", Type: plugin.Int, Default: 10},
		{Name: "n", Type: plugin.Int, Default: int64(10)},
		{Name: "n", Type: plugin.Int, Default: uint64(10)},
		{Name: "n", Type: plugin.Int, Default: float64(10)},
	} {
		c := ok()
		c.Inputs = []plugin.Field{f}
		rec := &recorder{}
		if !checkDeclaration(rec, plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}) {
			t.Errorf("%s %T default rejected: %s", f.Name, f.Default, rec.errText())
		}
	}
}

// The Min/Max rules these two tests covered now live in plugin.Validate, and
// are tested there — the reason for the move is in checkBounds. What the
// suite still owes an author is that a Validate failure is *reported* rather
// than silently ending the run, which is what this checks: everything after
// the declaration rule is skipped when it fails, so if the failure were not
// printed the whole conformance run would come back green and empty.
func TestAFailedValidateIsReportedAndStopsTheRun(t *testing.T) {
	rec := &recorder{}
	ok := checkDeclaration(rec, plugin.Plugin{
		Name: "d", Summary: "demo",
		Capabilities: []plugin.Capability{
			{ID: "d.x.y", Summary: "x", Safety: plugin.Read, Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil },
				Inputs: []plugin.Field{
					{Name: "n", Type: plugin.Int, Min: 100, Max: 10},
				}},
		},
	})
	if ok {
		t.Error("checkDeclaration said a plugin Validate rejects is sound enough to drive")
	}
	if !strings.Contains(rec.errText(), "no value could ever be accepted") {
		t.Errorf("the Validate failure was not reported: %q", rec.errText())
	}
}

// A NaN in a page's numbers is the realistic way a view stops encoding, and it fails
// inside `-o json` and inside the MCP server's per-call goroutine rather than
// in the handler that produced it.
func TestAViewThatCannotEncodeIsRejected(t *testing.T) {
	nan := func() float64 { var z float64; return z / z }()
	c := ok()
	c.Run = func(context.Context, plugin.Request) (view.View, error) {
		return view.KeyValue{Pairs: []view.Pair{{Key: "load", Value: "?"}}, Numbers: map[string]float64{"load": nan}}, nil
	}
	rec := &recorder{}
	p := plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{c}}
	checkViews(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
	if !strings.Contains(rec.errText(), "does not encode") {
		t.Errorf("unencodable view accepted: %q", rec.errText())
	}
}

// A handler whose error is a nil *view.Error has answered, as the plugin's
// server reads it, and its view is held to the rules like any other: read as
// a failure, the view the host renders was the one the suite never looked at.
func TestAViewBesideANilViewErrorIsStillChecked(t *testing.T) {
	nan := func() float64 { var z float64; return z / z }()
	var none *view.Error
	c := ok()
	c.Run = func(context.Context, plugin.Request) (view.View, error) {
		return view.KeyValue{Pairs: []view.Pair{{Key: "load", Value: "?"}}, Numbers: map[string]float64{"load": nan}}, none
	}
	rec := &recorder{}
	p := plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{c}}
	checkViews(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
	if !strings.Contains(rec.errText(), "does not encode") {
		t.Errorf("the view beside a nil *view.Error was not checked: %q", rec.errText())
	}
}

// Sections is the composability seam, so a rule that stopped at the top-level
// view would stop applying the moment a capability grew a detail page out of
// the views it already had.
func TestTheViewRulesReachInsideSections(t *testing.T) {
	c := ok()
	c.Run = func(context.Context, plugin.Request) (view.View, error) {
		return view.Sections{Items: []view.Section{
			{Title: "inner", View: view.Table{Columns: []view.Column{{Name: "a"}}, Total: 1, Rows: [][]string{{"x"}, {"y"}}}},
		}}, nil
	}
	rec := &recorder{}
	p := plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{c}}
	checkViews(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
	if !strings.Contains(rec.errText(), "reports Total 1 with 2 rows") {
		t.Errorf("nested view not checked: %q", rec.errText())
	}
}

// A view is rendered the way a terminal draws it, not only the way a pipe
// does: an empty result's sentence (view.Table.Empty and its siblings) is
// drawn in pretty output only on a screen, and the conformance render set
// Screen nowhere, so a plugin's sentence never went through the renderer
// before a person first saw it.
func TestAViewIsRenderedAsAScreenDrawsIt(t *testing.T) {
	saved := render
	t.Cleanup(func() { render = saved })
	var drawn []cli.Options
	render = func(w io.Writer, v view.View, opts cli.Options) error {
		drawn = append(drawn, opts)
		return saved(w, v, opts)
	}
	rec := &recorder{}
	checkRendered(rec, ok(), view.Table{Columns: []view.Column{{Name: "name"}}, Empty: "nothing yet"})
	if len(rec.errs) > 0 {
		t.Fatalf("an empty table with a sentence was rejected:\n%s", rec.errText())
	}
	if !slices.ContainsFunc(drawn, func(o cli.Options) bool { return o.Format == cli.Pretty && o.Screen }) ||
		!slices.ContainsFunc(drawn, func(o cli.Options) bool { return o.Format == cli.Pretty && !o.Screen }) {
		t.Errorf("rendered with %+v, want pretty both on a screen and into a pipe", drawn)
	}
}

// This is the whole reason the redaction rule has an error half: Redact
// matches by name and silently does nothing when the name is wrong, so the
// declaration reviews like protection and prints the secret.
func TestRedactingAKeyTheViewDoesNotContainIsRejected(t *testing.T) {
	c := ok()
	c.Run = func(context.Context, plugin.Request) (view.View, error) {
		return view.KeyValue{
			Pairs:    []view.Pair{{Key: "Token", Value: "s3cret"}},
			Redacted: []string{"token"},
		}, nil
	}
	rec := &recorder{}
	p := plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{c}}
	checkRedaction(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
	if !strings.Contains(rec.errText(), "the value is printed in full") {
		t.Errorf("misspelt redaction accepted: %q", rec.errText())
	}
}

// A capability that handles secrets and marks nothing is asked about, not
// failed: kv.list names keys and shows none of their values, and erroring
// would make the cheapest way to go green a redaction entry that protects
// nothing.
func TestASecretHandlingCapabilityThatMarksNothingWarnsRatherThanFails(t *testing.T) {
	c := ok()
	c.NeedsGrant = true
	c.Run = func(context.Context, plugin.Request) (view.View, error) {
		return view.KeyValue{Pairs: []view.Pair{{Key: "token", Value: "s3cret"}}}, nil
	}
	rec := &recorder{}
	p := plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{c}}
	checkRedaction(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
	if len(rec.errs) > 0 {
		t.Errorf("warning half was made an error: %s", rec.errText())
	}
	if !strings.Contains(rec.logText(), "marks nothing Redacted") {
		t.Errorf("no warning raised: %q", rec.logText())
	}
	// Three exits, each named: the author is not left guessing which of them
	// the rule wants.
	for _, exit := range []string{"mark it Redacted", "view.RevealKey", "declare Reveals", "sdktest.Skip(sdktest.RuleRedaction"} {
		if !strings.Contains(rec.logText(), exit) {
			t.Errorf("the warning does not offer %q as a way out: %q", exit, rec.logText())
		}
	}
}

// reveal is a capability that is the reveal: gated, narrowed to a record, and
// returning the value it exists to show.
func reveal() plugin.Capability {
	return plugin.Capability{
		ID: "demo.item.get", Summary: "reveal an item's value", Safety: plugin.Write, Idempotent: true,
		NeedsGrant: true, Scope: "key", Reveals: true,
		Inputs: []plugin.Field{{Name: "key", Type: plugin.String, Default: "a", Help: "the item"}},
		Run: func(context.Context, plugin.Request) (view.View, error) {
			return view.KeyValue{Pairs: []view.Pair{{Key: "value", Value: "s3cret"}}}, nil
		},
	}
}

func redactionOf(t *testing.T, cfg config, c plugin.Capability) *recorder {
	t.Helper()
	rec := &recorder{}
	p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
	if !checkDeclaration(rec, p) {
		t.Fatalf("the fixture does not validate:\n%s", rec.errText())
	}
	checkRedaction(rec, drive(rec, p, cfg, t.TempDir(), nil), cfg)
	return rec
}

// A reveal that masks its own value contradicts itself: every renderer masks
// what is marked, so nobody, under any grant, could read what it was granted
// to show. This is the bug the Reveals declaration exists to make a failure
// instead of a shipped plugin.
func TestARevealThatMarksItsOwnValueRedactedIsRejected(t *testing.T) {
	c := reveal()
	c.Run = func(context.Context, plugin.Request) (view.View, error) {
		return view.KeyValue{
			Pairs:    []view.Pair{{Key: "value", Value: "s3cret"}},
			Redacted: []string{"value"},
		}, nil
	}
	rec := redactionOf(t, noConfig(), c)
	if !strings.Contains(rec.errText(), "declares Reveals and marks value Redacted") {
		t.Fatalf("a reveal masking its own value was accepted: errors %q", rec.errText())
	}
	if len(redactionOf(t, noConfig(), reveal()).errs) > 0 {
		t.Errorf("an unmasked reveal was rejected")
	}
}

// A reveal is the answer to the nag, not a target of it: it shows the secret
// on purpose.
func TestARevealIsNotAskedWhetherItMarksNothing(t *testing.T) {
	rec := redactionOf(t, noConfig(), reveal())
	if len(rec.errs) > 0 || strings.Contains(rec.logText(), "marks nothing") {
		t.Errorf("a reveal was asked about its redaction:\nerrors %q\nlogs %q", rec.errText(), rec.logText())
	}
}

// A mask with nothing beside it is a dead end: three plugins shipped a value
// no caller could read under a grant meant to allow it. The capability that
// masks has to say where the value can be read, or say the mask is permanent
// and why.
func TestAMaskedViewThatSaysNowhereToReadItIsRejected(t *testing.T) {
	masked := func(pairs ...view.Pair) plugin.Capability {
		c := ok()
		c.Run = func(context.Context, plugin.Request) (view.View, error) {
			return view.KeyValue{
				Pairs:    append([]view.Pair{{Key: "token", Value: "s3cret"}}, pairs...),
				Redacted: []string{"token"},
			}, nil
		}
		return c
	}

	rec := redactionOf(t, noConfig(), masked())
	if !strings.Contains(rec.errText(), "says nowhere to read it") ||
		!strings.Contains(rec.errText(), "view.RevealKey") {
		t.Fatalf("a mask with no pointer was accepted: errors %q", rec.errText())
	}

	pointing := masked(view.Pair{Key: view.RevealKey, Value: "rta demo item get a"})
	if rec := redactionOf(t, noConfig(), pointing); len(rec.errs) > 0 {
		t.Errorf("a mask with a pointer was rejected: %s", rec.errText())
	}

	// The permanent mask: waived by the author, and the reason is printed on
	// every run, so the exception is on the record and not merely quiet.
	cfg := noConfig()
	Skip(RuleRedaction, "demo.item.list", "the credential rta itself connects with")(&cfg)
	if rec := redactionOf(t, cfg, masked()); len(rec.errs) > 0 {
		t.Errorf("a mask waived with a reason was rejected: %s", rec.errText())
	}
	if lines := skipLines(cfg); len(lines) != 1 ||
		!strings.Contains(lines[0], "the credential rta itself connects with") {
		t.Errorf("the waiver does not print its reason: %q", lines)
	}
}

// Where the masked thing is a table, the pointer sits in the page the table
// is part of: a Table has no pair of its own.
func TestAMaskedTableIsPointedAtFromThePageItIsPartOf(t *testing.T) {
	table := view.Table{
		Columns:  []view.Column{{Name: "name"}, {Name: "value"}},
		Rows:     [][]string{{"a", "s3cret"}},
		Redacted: []string{"value"},
	}
	run := func(v view.View) plugin.Capability {
		c := ok()
		c.Run = func(context.Context, plugin.Request) (view.View, error) { return v, nil }
		return c
	}
	if rec := redactionOf(t, noConfig(), run(table)); !strings.Contains(rec.errText(), "says nowhere to read it") {
		t.Errorf("a masked table with no pointer was accepted: %q", rec.errText())
	}
	page := view.Sections{Items: []view.Section{
		{ID: "items", Title: "Items", View: table},
		{ID: "reveal", Title: "Reveal", View: view.KeyValue{Pairs: []view.Pair{{Key: view.RevealKey, Value: "rta demo item get a"}}}},
	}}
	if rec := redactionOf(t, noConfig(), run(page)); len(rec.errs) > 0 {
		t.Errorf("a masked table pointed at from its page was rejected: %s", rec.errText())
	}
}

// The rule the http post/put/delete postmortem paid for: a
// dry run reports what would happen, and does not do it first.
func TestADryRunThatWritesIsRejected(t *testing.T) {
	dir := t.TempDir()
	c := plugin.Capability{
		ID: "demo.item.rm", Summary: "remove", Safety: plugin.Destructive,
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			// The bug in its purest form: the handler does the work and then
			// says it would have.
			_ = os.WriteFile(filepath.Join(dir, "items.json"), []byte("{}"), 0o600)
			return view.Text{Body: "would remove item"}, nil
		},
	}
	rec := &recorder{}
	drive(rec, plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{c}}, noConfig(), dir, nil)
	if !strings.Contains(rec.errText(), "created items.json") {
		t.Errorf("a writing dry run passed: %q", rec.errText())
	}
}

// Rewriting a file with identical bytes has changed nothing, and a suite that
// failed on it would teach authors to distrust it.
func TestADryRunThatRewritesIdenticalBytesIsInert(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "items.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := plugin.Capability{
		ID: "demo.item.rm", Summary: "remove", Safety: plugin.Destructive,
		Run: func(context.Context, plugin.Request) (view.View, error) {
			_ = os.WriteFile(path, []byte("{}"), 0o600)
			return view.Text{Body: "would remove item"}, nil
		},
	}
	rec := &recorder{}
	drive(rec, plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{c}}, noConfig(), dir, nil)
	if len(rec.errs) > 0 {
		t.Errorf("an inert rewrite was reported as a change: %s", rec.errText())
	}
}

// A skip is not silence, and for a mutating capability it is not a log line
// either. The coverage the suite does not have looked exactly like coverage:
// every external plugin called Check, every one went green, and behind that
// six handlers wrote to remote systems under --dry-run because not one of
// them was ever driven. A read that cannot be driven is a gap worth naming; a
// Write or Destructive one that cannot be driven means the only rule with a
// postmortem behind it did not run, which is a failure.
func TestAnUndrivableCapabilityIsReportedRatherThanPassedOver(t *testing.T) {
	c := plugin.Capability{
		ID: "demo.item.add", Summary: "add", Safety: plugin.Write,
		Inputs: []plugin.Field{{Name: "title", Type: plugin.String, Required: true}},
		Run:    func(context.Context, plugin.Request) (view.View, error) { return nil, nil },
	}
	rec := &recorder{}
	drive(rec, plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{c}}, noConfig(), t.TempDir(), nil)
	if !strings.Contains(rec.errText(), "was never run — no value for required input title") {
		t.Errorf("an undriven mutating capability passed: %q", rec.errText())
	}

	// The read half stays a log: it is missing coverage, not a broken promise,
	// and erroring would demand a live target for every diagnostic in the
	// catalogue — which is the thing conformanceInputs deliberately withholds.
	read := c
	read.ID, read.Safety = "demo.item.show", plugin.Read
	rec = &recorder{}
	drive(rec, plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{read}}, noConfig(), t.TempDir(), nil)
	if len(rec.errs) > 0 {
		t.Errorf("an undrivable read was an error: %s", rec.errText())
	}
	if !strings.Contains(rec.logText(), "no value for required input title") {
		t.Errorf("skip was silent: %q", rec.logText())
	}
	// And WithInputs is the way out of it: with a title, it runs.
	rec = &recorder{}
	drive(rec, plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{c}}, noConfig(), t.TempDir(),
		map[string]map[string]any{"demo.item.add": {"title": "x"}})
	if strings.Contains(rec.logText(), "no value for required input") {
		t.Errorf("WithInputs values were not used: %q", rec.logText())
	}
	// It ran, and returning nothing under --dry-run is its own failure.
	if !strings.Contains(rec.errText(), "returned nothing under --dry-run") {
		t.Errorf("a silent dry run passed: %q", rec.errText())
	}
}

// The host refuses a value outside a field's range or options before the
// handler runs, and the suite ran the handler on it anyway: `limit: 0` on a
// field bounded 1..100 reached it here while `rta` answers core.input.range.
// Not driven now, and said so the way a missing required input is — an
// error for a capability whose dry run is then unchecked, a log for a read.
func TestAValueTheHostRefusesIsNotRunByTheSuite(t *testing.T) {
	ran := false
	read := ok()
	read.Run = func(context.Context, plugin.Request) (view.View, error) { ran = true; return view.Text{Body: "x"}, nil }
	rec := &recorder{}
	seen := drive(rec, plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{read}}, noConfig(), t.TempDir(),
		map[string]map[string]any{"demo.item.list": {"limit": 0}})
	if ran || len(seen) != 0 {
		t.Errorf("the handler ran on a value the host refuses")
	}
	if len(rec.errs) > 0 || !strings.Contains(rec.logText(), "the host refuses the inputs supplied") ||
		!strings.Contains(rec.logText(), "from 1 to 100") {
		t.Errorf("errs %q, logs %q", rec.errText(), rec.logText())
	}

	write := read
	write.ID, write.Safety = "demo.item.add", plugin.Write
	rec = &recorder{}
	drive(rec, plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{write}}, noConfig(), t.TempDir(),
		map[string]map[string]any{"demo.item.add": {"limit": 500}})
	if ran || !strings.Contains(rec.errText(), "was never run — the host refuses the inputs supplied") {
		t.Errorf("an undriven mutating capability passed: %q", rec.errText())
	}
}

// A required input supplied with nothing in it is not supplied: the host
// refuses the call before the handler, as it refuses one leaving the input
// out, so the suite does not drive it either and says why the same way.
// Counted by presence alone, `title: ""` ran the handler here on a call rta
// never makes.
func TestAnEmptyRequiredInputIsNotRunByTheSuite(t *testing.T) {
	ran := false
	c := plugin.Capability{
		ID: "demo.item.add", Summary: "add", Safety: plugin.Write,
		Inputs: []plugin.Field{{Name: "title", Type: plugin.String, Required: true}},
		Run: func(context.Context, plugin.Request) (view.View, error) {
			ran = true
			return view.Text{Body: "would add"}, nil
		},
	}
	rec := &recorder{}
	drive(rec, plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{c}}, noConfig(), t.TempDir(),
		map[string]map[string]any{"demo.item.add": {"title": ""}})
	if ran || !strings.Contains(rec.errText(), "was never run — no value for required input title") {
		t.Errorf("ran %v, errs %q", ran, rec.errText())
	}
}

// Warnings rather than errors here, and the suite has to keep that choice
// even for the case it is most confident about.
func TestASynonymOfAVocabularyWordWarnsAndNamesTheReplacement(t *testing.T) {
	rec := &recorder{}
	checkVerbs(rec, plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{
		{ID: "demo.item.remove", Summary: "s", Safety: plugin.Read},
	}}, noConfig())
	if len(rec.errs) > 0 {
		t.Errorf("verb check errored, it must only warn: %s", rec.errText())
	}
	if !strings.Contains(rec.logText(), "demo.item.rm") {
		t.Errorf("replacement not named: %q", rec.logText())
	}
}

// A domain verb is what this refuses to fight, so it is reported in one line
// per plugin rather than one per capability — thirty individually correct
// warnings are indistinguishable from noise.
func TestDomainVerbsAreReportedOncePerPlugin(t *testing.T) {
	rec := &recorder{}
	checkVerbs(rec, plugin.Plugin{Name: "net", Capabilities: []plugin.Capability{
		{ID: "net.ping", Summary: "s", Safety: plugin.Read},
		{ID: "net.trace", Summary: "s", Safety: plugin.Read},
		{ID: "net.dns", Summary: "s", Safety: plugin.Read},
	}}, noConfig())
	if len(rec.logs) != 1 {
		t.Fatalf("want one aggregate warning, got %d:\n%s", len(rec.logs), rec.logText())
	}
	if !strings.Contains(rec.logs[0], "dns, ping, trace") {
		t.Errorf("aggregate does not name the words: %q", rec.logs[0])
	}
	// Counted as a sentence counts, one verb and three verbs, never "3
	// verb(s)".
	if !strings.Contains(rec.logs[0], "introduces 3 verbs the") || !strings.Contains(rec.logs[0], "if one of these means") {
		t.Errorf("three verbs are not counted as three: %q", rec.logs[0])
	}
	one := &recorder{}
	checkVerbs(one, plugin.Plugin{Name: "net", Capabilities: []plugin.Capability{
		{ID: "net.ping", Summary: "s", Safety: plugin.Read},
	}}, noConfig())
	if len(one.logs) != 1 || !strings.Contains(one.logs[0], "introduces 1 verb the") ||
		!strings.Contains(one.logs[0], "if it means") {
		t.Errorf("one verb is not counted as one: %q", one.logText())
	}
}

// A word cannot be both the catalogue's spelling and a mistake for another
// one: the synonym advice would tell an author to rename a capability that
// was already right.
func TestNoVocabularyWordIsAlsoListedAsASynonym(t *testing.T) {
	for word := range synonyms {
		if slices.Contains(vocabulary, word) {
			t.Errorf("%q is both vocabulary and a synonym", word)
		}
	}
	for _, std := range synonyms {
		if !slices.Contains(vocabulary, std) {
			t.Errorf("synonym points at %q, which is not vocabulary", std)
		}
	}
}

// A synonym is advice to rename, so it has to be right for every plugin that
// takes it, and a word that means a different act in a domain is not a
// synonym for the vocabulary word nearest to it. The first three were on the
// list and told rta's own plugins to rename `pg.query` to `pg.search`,
// `pg.dump` to `pg.show` and `vault.kv.destroy` to `vault.kv.rm`: a read that
// runs SQL, a backup to a file, and the irreversible cousin of a delete that
// `rm` keeps restorable. The rest are the HTTP methods the list's own comment
// refuses on the same ground; nothing held that comment to what the map does.
func TestAWordForADifferentActIsNotSomeoneElsesSynonym(t *testing.T) {
	for word, why := range map[string]string{
		"dump":    "a backup to a file, where `show` reads one thing out",
		"query":   "runs a statement the caller wrote, where `search` finds records by a word",
		"destroy": "removes for good what `rm` keeps restorable",
		"delete":  "an HTTP method, and the store's own word for a removal that can be undone",
		"put":     "an HTTP method",
		"post":    "an HTTP method",
		"head":    "an HTTP method",
		"patch":   "an HTTP method",
	} {
		if std, listed := synonyms[word]; listed {
			t.Errorf("%q is listed as a synonym of %q, but it means %s", word, std, why)
		}
		rec := &recorder{}
		checkVerbs(rec, plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{
			{ID: "demo.item." + word, Summary: "s", Safety: plugin.Read},
		}}, noConfig())
		if strings.Contains(rec.logText(), "rename to") {
			t.Errorf("demo.item.%s is told to rename itself: %s", word, rec.logText())
		}
	}
}

// The built-ins are the catalogue the synonyms point at, so none of them can
// end in a word the map tells an author to replace. The plugins in
// rta-plugins are held to the same on their own side, by reading the notes of
// their conformance suites under `go test -v`.
func TestNoBuiltinCapabilityIsAdvisedToRename(t *testing.T) {
	reg, err := all.Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range reg.Capabilities() {
		words := c.Words()
		if std, listed := synonyms[words[len(words)-1]]; listed {
			t.Errorf("%s would be told to rename to %q", c.ID, std)
		}
	}
}

// What a plugin declares is shown on every surface at once, and an agent
// told to raise --limit has a limit argument and no flags: a flag, or a
// command line naming the plugin's own capability, anywhere in what it
// declares is an error naming whose text it is and where.
func TestDeclaredTextSpellingForATerminalIsRejected(t *testing.T) {
	c := ok()
	c.Inputs[0].Help = "raise --limit to see more"
	c.Toggles = []plugin.Toggle{{Key: "A", Label: "as `demo item list --limit 1`", Input: "limit"}}
	p := plugin.Plugin{Name: "demo", Summary: "start with `rta demo item list`", Capabilities: []plugin.Capability{c}}
	rec := &recorder{}
	checkSpelling(rec, p, noConfig())
	for _, want := range []string{"demo summary", "demo.item.list help of limit", "demo.item.list toggle A"} {
		if !strings.Contains(rec.errText(), string(RuleSpelling)+": "+want+" spells") {
			t.Errorf("%s was not held:\n%s", want, rec.errText())
		}
	}
	if len(rec.errs) != 3 {
		t.Errorf("want three findings, got %d:\n%s", len(rec.errs), rec.errText())
	}
}

// A HumanOnly capability is read at a terminal alone, where one of rta's own
// commands has no other spelling; a capability's command line is still held,
// the plugin's own or a built-in's the plugin's speller was never given,
// since the TUI reads the same text.
func TestHumanOnlyTextMayNameOneOfRtasOwnCommands(t *testing.T) {
	c := ok()
	c.HumanOnly = true
	c.Description = "`rta doctor` says whether it is set up"
	rec := &recorder{}
	checkSpelling(rec, plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}, noConfig())
	if len(rec.errs) > 0 {
		t.Errorf("a command of rta's own was held against HumanOnly text:\n%s", rec.errText())
	}
	for _, text := range []string{"`rta demo item list --limit 5` lists five", "`rta net dns example.org` resolves it"} {
		rec = &recorder{}
		c.Description = text
		checkSpelling(rec, plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}, noConfig())
		if len(rec.errs) != 1 {
			t.Errorf("%q in HumanOnly text: want one finding, got:\n%s", text, rec.errText())
		}
	}
}

// A text that must spell what the speller holds is waived through Skip, by
// the capability, or by the plugin's name for its own summary, and nothing
// else it declares goes with it.
func TestASpellingSkipWaivesOnlyTheTextItNames(t *testing.T) {
	c := ok()
	c.Description = "the same as `pg_dump --jobs`, run with --jobs 4"
	p := plugin.Plugin{Name: "demo", Summary: "try --verbose", Capabilities: []plugin.Capability{c}}
	cfg := noConfig()
	Skip(RuleSpelling, "demo.item.list", "quotes pg_dump's own usage")(&cfg)
	rec := &recorder{}
	checkSpelling(rec, p, cfg)
	if len(rec.errs) != 1 || !strings.Contains(rec.errs[0], "demo summary") {
		t.Errorf("want the summary alone held, got:\n%s", rec.errText())
	}
	Skip(RuleSpelling, "demo", "the summary names a flag on purpose")(&cfg)
	rec = &recorder{}
	checkSpelling(rec, p, cfg)
	if len(rec.errs) > 0 {
		t.Errorf("a waived text was held:\n%s", rec.errText())
	}
}

func TestVocabularyCannotBeMutatedByACaller(t *testing.T) {
	Vocabulary()[0] = "mutated"
	if Vocabulary()[0] == "mutated" {
		t.Error("Vocabulary hands out the package's own slice")
	}
}

func pagedBy(input string, inputs ...plugin.Field) plugin.Capability {
	c := ok()
	c.Inputs = append(c.Inputs, inputs...)
	c.Run = func(context.Context, plugin.Request) (view.View, error) {
		return view.Table{
			Columns: []view.Column{{Name: "name"}}, Rows: [][]string{{"a"}},
			Total: 9, Page: &view.Cursor{Next: "k-2", Input: input},
		}, nil
	}
	return c
}

func viewsOf(t *testing.T, c plugin.Capability) *recorder {
	t.Helper()
	rec := &recorder{}
	p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
	if !checkDeclaration(rec, p) {
		t.Fatalf("the fixture does not validate:\n%s", rec.errText())
	}
	checkViews(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
	return rec
}

// A cursor is useful to whoever can give it back, and the table says how:
// the input that takes it has to be one an agent can give.
func TestACursorNamingAnInputNobodyCanGiveIsRejected(t *testing.T) {
	after := plugin.Field{Name: "after", Type: plugin.String, Help: "continue after this"}
	if rec := viewsOf(t, pagedBy("after", after)); len(rec.errs) > 0 || len(rec.logs) > 0 {
		t.Errorf("a cursor naming a declared string input was reported:\nerrors %q\nlogs %q", rec.errText(), rec.logText())
	}

	for name, tc := range map[string]struct {
		c    plugin.Capability
		want string
	}{
		"undeclared": {pagedBy("after"+"x", after), "declares no such input"},
		"local":      {pagedBy("after", plugin.Field{Name: "after", Type: plugin.String, Local: true, Help: "h"}), "is Local"},
		"a number":   {pagedBy("after", plugin.Field{Name: "after", Type: plugin.Int, Help: "h"}), "a cursor is text"},
	} {
		t.Run(name, func(t *testing.T) {
			if rec := viewsOf(t, tc.c); !strings.Contains(rec.errText(), tc.want) {
				t.Errorf("want an error containing %q, got %q", tc.want, rec.errText())
			}
		})
	}
}

// Every table written before the field existed returns a cursor and names no
// input; that is a note, because the cursor in it still works.
func TestACursorThatNamesNoInputIsANoteNotAFailure(t *testing.T) {
	rec := viewsOf(t, pagedBy("", plugin.Field{Name: "after", Type: plugin.String, Help: "h"}))
	if len(rec.errs) > 0 {
		t.Errorf("an unnamed cursor was made an error: %s", rec.errText())
	}
	if !strings.Contains(rec.logText(), "set view.Cursor.Input") {
		t.Errorf("an unnamed cursor was not noted: %q", rec.logText())
	}
}

// goingOn is a list that stops at the two rows its limit asks for.
func goingOn(shape func(*view.Table)) plugin.Capability {
	c := ok()
	c.Inputs = []plugin.Field{{Name: "limit", Type: plugin.Int, Default: 2, Min: 1, Max: 9, Help: "how many"}}
	c.Run = func(context.Context, plugin.Request) (view.View, error) {
		tbl := view.Table{Columns: []view.Column{{Name: "name"}}, Rows: [][]string{{"a"}, {"b"}}}
		shape(&tbl)
		return tbl, nil
	}
	return c
}

// A total that is the rows sent is a claim that they are all there are, which is the one
// thing More says is not so.
func TestAListThatGoesOnAndCountsItselfWholeIsRejected(t *testing.T) {
	for name, tc := range map[string]struct {
		shape func(*view.Table)
		bad   bool
	}{
		"no total":              {func(t *view.Table) { t.More = true }, false},
		"a total past its rows": {func(t *view.Table) { t.More, t.Total = true, 9 }, false},
		"a total of its rows":   {func(t *view.Table) { t.More, t.Total = true, 2 }, true},
	} {
		if rec := viewsOf(t, goingOn(tc.shape)); strings.Contains(rec.errText(), "sets More") != tc.bad || len(rec.errs) > 0 != tc.bad {
			t.Errorf("%s: errors %q", name, rec.errText())
		}
	}
}

// A list as long as its limit with a warning beside it is most often one that stopped
// there, and no program reads that out of the warning. A note, because the warning may be
// about something else.
func TestAListThatStopsAtItsLimitWithAWarningIsNotedWhereNothingSaysItGoesOn(t *testing.T) {
	warn := []view.Error{{Code: "demo.list.partial", Message: "stopped at 2 items; there are more"}}
	for name, tc := range map[string]struct {
		shape func(*view.Table)
		noted bool
	}{
		"a warning alone":           {func(t *view.Table) { t.Warnings = warn }, true},
		"and a total of its rows":   {func(t *view.Table) { t.Warnings, t.Total = warn, 2 }, true},
		"with More":                 {func(t *view.Table) { t.Warnings, t.More = warn, true }, false},
		"with a total of the rest":  {func(t *view.Table) { t.Warnings, t.Total = warn, 9 }, false},
		"with a cursor":             {func(t *view.Table) { t.Warnings, t.Page = warn, &view.Cursor{Next: "b"} }, false},
		"shorter than its limit":    {func(t *view.Table) { t.Warnings, t.Rows = warn, t.Rows[:1] }, false},
		"as long, and nothing said": {func(*view.Table) {}, false},
	} {
		rec := viewsOf(t, goingOn(tc.shape))
		if len(rec.errs) > 0 {
			t.Errorf("%s: a list was refused for it: %s", name, rec.errText())
		}
		if got := strings.Contains(rec.logText(), "set view.Table.More"); got != tc.noted {
			t.Errorf("%s: noted %v, want %v: %q", name, got, tc.noted, rec.logText())
		}
	}
}

// Search finds a query's words in the ID and the summary as prefixes, so a
// keyword they already start with adds nothing: the note says so, and leaves
// the ones that earn their place alone.
func TestAKeywordTheCapabilityAlreadyContainsIsNoted(t *testing.T) {
	c := ok()
	c.Keywords = []string{"list", "item", "inventory"}
	rec := &recorder{}
	checkKeywords(rec, plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}, noConfig())
	if len(rec.errs) > 0 {
		t.Errorf("a redundant keyword was made an error: %s", rec.errText())
	}
	for _, redundant := range []string{`"list"`, `"item"`} {
		if !strings.Contains(rec.logText(), "keyword "+redundant+" is already a word") {
			t.Errorf("redundant keyword %s was not noted: %q", redundant, rec.logText())
		}
	}
	if strings.Contains(rec.logText(), `"inventory"`) {
		t.Errorf("a keyword that earns its place was noted: %q", rec.logText())
	}
}

// Idempotent tells an MCP client that a retry changes nothing more, and a
// restart is the act that does more each time: the first plugin to declare one
// that way is the case this exists for. A note, since a reload that is a no-op
// when nothing changed is idempotent in a way a restart is not, and the author
// is the one who knows.
func TestAnIdempotentClaimOnAnActDoneAgainEachTimeIsNotedAndNeverFailed(t *testing.T) {
	repeat := func(verb string) plugin.Plugin {
		c := ok()
		c.ID = "demo.service." + verb
		c.Safety, c.Idempotent = plugin.Write, true
		return plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
	}

	for _, verb := range repeatVerbs {
		rec := &recorder{}
		checkRepeats(rec, repeat(verb), noConfig())
		if len(rec.errs) > 0 {
			t.Errorf("%s: a note was made an error: %s", verb, rec.errText())
		}
		for _, want := range []string{"demo.service." + verb + " is declared Idempotent", `"` + verb + `"`, "sdktest.Skip(sdktest.RuleDeclaration"} {
			if !strings.Contains(rec.logText(), want) {
				t.Errorf("%s: the note does not say %q: %q", verb, want, rec.logText())
			}
		}
	}

	// The way out is the same one the other notes offer, and silences it.
	cfg := noConfig()
	cfg.skips[RuleDeclaration] = map[string]string{"demo.service.restart": "a restart of a stopped service starts it once"}
	rec := &recorder{}
	checkRepeats(rec, repeat("restart"), cfg)
	if rec.logText() != "" {
		t.Errorf("a waived note was said: %q", rec.logText())
	}
}

// What first-party plugins and rta's own capabilities declare Idempotent above
// Read ends in these words, and none of them is an act that does more when it
// is repeated: stopping a stopped container, setting a value to itself,
// renewing a grant to a fixed deadline and restoring a key that is not
// overwritten change nothing the second time. The note holds nothing against
// them, nor against a claim that is not made or a capability that changes
// nothing to begin with.
func TestTheNoteOnRepeatedActsLeavesWhatTheCatalogueClaimsAlone(t *testing.T) {
	check := func(verb string, safety plugin.Safety, idempotent bool) string {
		c := ok()
		c.ID = "demo.service." + verb
		c.Safety, c.Idempotent = safety, idempotent
		rec := &recorder{}
		checkRepeats(rec, plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}, noConfig())
		return rec.logText()
	}

	for _, verb := range []string{
		"activity", "decrypt", "delete", "destroy", "done", "dump", "edit", "env", "get", "init", "inspect",
		"put", "query", "renew", "reopen", "restore", "revoke", "scroll", "set", "slowlog", "stop", "undelete",
	} {
		if got := check(verb, plugin.Write, true); got != "" {
			t.Errorf("%s: an idempotent claim was noted: %q", verb, got)
		}
	}
	if got := check("restart", plugin.Write, false); got != "" {
		t.Errorf("a capability that does not claim it was noted: %q", got)
	}
	if got := check("restart", plugin.Read, true); got != "" {
		t.Errorf("a Read, which changes nothing to repeat, was noted: %q", got)
	}
	if got := check("restart", plugin.Destructive, true); got == "" {
		t.Error("a Destructive restart that claims it was not noted")
	}
}

// A dry run answers what the call would do, and Copy and Primary name what it
// answers when it does it: a destructive capability whose dry run is the one
// line the host previews is not held to a Primary of the answer it gives for
// real, which the suite never sees, since it never runs a write.
func TestADryRunIsNotHeldToTheAnswersPrimary(t *testing.T) {
	c := ok()
	c.ID, c.Safety, c.Primary = "demo.item.rm", plugin.Destructive, "body"
	c.Run = func(_ context.Context, req plugin.Request) (view.View, error) {
		if req.DryRun {
			return view.Text{Body: "would remove the item"}, nil
		}
		return view.KeyValue{Pairs: []view.Pair{{Key: "body", Value: "removed"}}}, nil
	}
	p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
	rec := &recorder{}
	checkActions(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
	if len(rec.errs) > 0 {
		t.Fatalf("a dry run's one line was held to the answer's Primary:\n%s", rec.errText())
	}
}

// Primary is what a pipe is handed in place of the table around it, so a name
// the view lacks hands it nothing, and a name the view masks hands it the
// mask. Both are findings only a run can make.
func TestAPrimaryValueTheViewDoesNotHaveOrMasksIsRejected(t *testing.T) {
	check := func(c plugin.Capability) *recorder {
		rec := &recorder{}
		p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
		checkActions(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
		return rec
	}

	c := ok()
	c.Primary = "nope"
	if rec := check(c); !strings.Contains(rec.errText(), `Primary "nope"`) {
		t.Errorf("a Primary naming a missing column was accepted: %q", rec.errText())
	}

	c.Primary = "name"
	if rec := check(c); len(rec.errs) > 0 {
		t.Errorf("a Primary naming a real column was rejected: %s", rec.errText())
	}

	masked := ok()
	masked.Primary = "token"
	masked.Run = func(context.Context, plugin.Request) (view.View, error) {
		return view.KeyValue{Pairs: []view.Pair{{Key: "token", Value: "s3cret"}}, Redacted: []string{"token"}}, nil
	}
	if rec := check(masked); !strings.Contains(rec.errText(), "would be the mask") {
		t.Errorf("a masked Primary was accepted: %q", rec.errText())
	}

	maskedColumn := ok()
	maskedColumn.Primary = "token"
	maskedColumn.Run = func(context.Context, plugin.Request) (view.View, error) {
		return view.Table{
			Columns:  []view.Column{{Name: "name"}, {Name: "token"}},
			Rows:     [][]string{{"a", "s3cret"}},
			Redacted: []string{"token"},
		}, nil
	}
	if rec := check(maskedColumn); !strings.Contains(rec.errText(), "would be the mask") {
		t.Errorf("a Primary naming a masked column was accepted: %q", rec.errText())
	}

	text := ok()
	text.Primary = "token"
	text.Run = func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "s3cret"}, nil }
	if rec := check(text); !strings.Contains(rec.errText(), "but returns a text") {
		t.Errorf("a Primary on a text view was accepted: %q", rec.errText())
	}
}

// A Read capability is the free tier, so one that returns a token unmarked is
// a grant-free read of a secret, and nothing in the suite looked: the warning
// half of the redaction rule is asked only of a capability that takes a Secret
// or needs a grant. The name is all there is to go on, so it is a note, with
// the same way out the other note offers — never a failure, which would make
// the cheapest way to go green a redaction entry that protects nothing.
func TestAReadThatReturnsAFieldNamedLikeACredentialIsNotedAndNeverFailed(t *testing.T) {
	c := ok()
	c.ID = "demo.config.show"
	c.Run = func(context.Context, plugin.Request) (view.View, error) {
		return view.KeyValue{Pairs: []view.Pair{{Key: "endpoint", Value: "https://x.example"}, {Key: "token", Value: "tok_live_9f8e7d"}}}, nil
	}
	rec := redactionOf(t, noConfig(), c)
	if len(rec.errs) > 0 {
		t.Errorf("a note was made an error: %s", rec.errText())
	}
	for _, want := range []string{`"token"`, "Read", "mark it Redacted", "sdktest.Skip(sdktest.RuleRedaction"} {
		if !strings.Contains(rec.logText(), want) {
			t.Errorf("the note does not say %q: %q", want, rec.logText())
		}
	}

	// A column counts as a key does, and the way out silences it.
	c.Run = func(context.Context, plugin.Request) (view.View, error) {
		return view.Table{Columns: []view.Column{{Name: "name"}, {Name: "API key"}}, Rows: [][]string{{"a", "k"}}}, nil
	}
	if rec := redactionOf(t, noConfig(), c); !strings.Contains(rec.logText(), `"API key"`) {
		t.Errorf("a column named like a credential was not noted: %q", rec.logText())
	}
	skipped := noConfig()
	skipped.skips[RuleRedaction] = map[string]string{c.ID: "names the key, never its value"}
	if rec := redactionOf(t, skipped, c); rec.logText() != "" {
		t.Errorf("a Skip did not silence the note: %q", rec.logText())
	}
}

// What is about a credential and not one — when a secret was rotated, how long
// a token has left, a heading — is left alone, or the note would be said so
// often it stopped being read. The name has to end in the noun.
func TestAFieldThatOnlyMentionsACredentialIsLeftAlone(t *testing.T) {
	c := ok()
	c.Run = func(context.Context, plugin.Request) (view.View, error) {
		return view.KeyValue{Pairs: []view.Pair{
			{Key: "secret rotated", Value: "3 days ago"}, {Key: "actual token expiry", Value: "1h"},
			{Key: "Credentials", Value: "from a secret"}, {Key: "keyring", Value: "ok"},
		}}, nil
	}
	if rec := redactionOf(t, noConfig(), c); rec.logText() != "" || len(rec.errs) > 0 {
		t.Errorf("a field that only mentions a credential was noted: %q %q", rec.logText(), rec.errText())
	}
}

// A capability offered to agents with an input only a person at a terminal can
// give is listed to every one of them and refused on every call. The host's
// refusal is deliberate; the note is for the author, who meant either a
// capability for the terminal (HumanOnly) or an input an operator can set.
func TestACapabilityNoAgentCanCallIsNotedForItsAuthor(t *testing.T) {
	c := ok()
	c.Inputs = append(c.Inputs, plugin.Field{Name: "name", Type: plugin.String, Required: true, Local: true})
	p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
	rec := &recorder{}
	checkReach(rec, p, noConfig())
	for _, want := range []string{"demo.item.list", `"name"`, "HumanOnly", "Config key", "EnvFallback"} {
		if !strings.Contains(rec.logText(), want) {
			t.Errorf("the note does not say %q: %q", want, rec.logText())
		}
	}
	if len(rec.errs) > 0 {
		t.Errorf("the note was made an error: %s", rec.errText())
	}

	// None of the four ways a call can be reached is noted.
	for name, change := range map[string]func(*plugin.Capability){
		"HumanOnly":    func(c *plugin.Capability) { c.HumanOnly = true },
		"a Config key": func(c *plugin.Capability) { c.Inputs[len(c.Inputs)-1].Config = "name" },
		"EnvFallback":  func(c *plugin.Capability) { c.Inputs[len(c.Inputs)-1].EnvFallback = true },
		"not Local":    func(c *plugin.Capability) { c.Inputs[len(c.Inputs)-1].Local = false },
	} {
		c := ok()
		c.Inputs = append(c.Inputs, plugin.Field{Name: "name", Type: plugin.String, Required: true, Local: true})
		change(&c)
		rec := &recorder{}
		checkReach(rec, plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}, noConfig())
		if rec.logText() != "" {
			t.Errorf("%s: a capability an agent can reach was noted: %q", name, rec.logText())
		}
	}
}

// A Secret an agent is offered is a credential the model is asked to carry in
// its tool call, and nothing else flags it: the declaration is valid, because
// a value to store is a legitimate one. So it is noted for the author, who
// either meant Local, with the operator supplying it, or knows the agent is
// the one that has the value and waives the note saying why.
func TestACredentialAnAgentIsOfferedIsNotedForItsAuthor(t *testing.T) {
	declared := func(change func(*plugin.Capability)) *recorder {
		c := ok()
		c.Inputs = append(c.Inputs, plugin.Field{Name: "apikey", Type: plugin.Secret, Help: "the key"})
		change(&c)
		rec := &recorder{}
		checkAgentSecrets(rec, plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}, noConfig())
		return rec
	}

	rec := declared(func(*plugin.Capability) {})
	for _, want := range []string{"demo.item.list", `"apikey"`, "Local: true", "EnvFallback", "sdktest.Skip"} {
		if !strings.Contains(rec.logText(), want) {
			t.Errorf("the note does not say %q: %q", want, rec.logText())
		}
	}
	if len(rec.errs) > 0 {
		t.Errorf("the note was made an error: %s", rec.errText())
	}

	for name, change := range map[string]func(*plugin.Capability){
		"Local":     func(c *plugin.Capability) { c.Inputs[len(c.Inputs)-1].Local = true },
		"HumanOnly": func(c *plugin.Capability) { c.HumanOnly = true },
		"not a Secret": func(c *plugin.Capability) {
			c.Inputs[len(c.Inputs)-1].Type = plugin.String
		},
	} {
		if rec := declared(change); rec.logText() != "" {
			t.Errorf("%s: an input no agent carries a credential in was noted: %q", name, rec.logText())
		}
	}

	waived := noConfig()
	waived.skips[RuleDeclaration] = map[string]string{"demo.item.list": "the agent has the value to store"}
	c := ok()
	c.Inputs = append(c.Inputs, plugin.Field{Name: "keys", Type: plugin.SecretSlice, Help: "the keys"})
	both := &recorder{}
	checkAgentSecrets(both, plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}, noConfig())
	if !strings.Contains(both.logText(), `"keys"`) {
		t.Errorf("a SecretSlice an agent is offered was not noted: %q", both.logText())
	}
	silent := &recorder{}
	checkAgentSecrets(silent, plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}, waived)
	if silent.logText() != "" {
		t.Errorf("a Skip did not silence the note: %q", silent.logText())
	}
}

// An input an agent is offered with no Help is a property with an empty
// description in every session's tool list: a bool called shout, for the model
// to guess at. Noted, never failed, and the neighbours of the rule are left
// alone: a Local input is not in the schema, so its help is the person's to
// write, and one that has Help is said nothing of.
func TestAnInputAnAgentIsOfferedWithNoHelpIsNotedForItsAuthor(t *testing.T) {
	declared := func(change func(*plugin.Capability)) *recorder {
		c := ok()
		c.Summary = "List items"
		c.Inputs = []plugin.Field{
			{Name: "limit", Type: plugin.Int, Default: 10, Min: 1, Max: 100, Help: "how many"},
			{Name: "shout", Type: plugin.Bool},
		}
		change(&c)
		rec := &recorder{}
		checkWording(rec, plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}, noConfig())
		return rec
	}

	rec := declared(func(*plugin.Capability) {})
	for _, want := range []string{"demo.item.list", `"shout"`, "Help", "description"} {
		if !strings.Contains(rec.logText(), want) {
			t.Errorf("the note does not say %q: %q", want, rec.logText())
		}
	}
	if strings.Contains(rec.logText(), `"limit"`) {
		t.Errorf("an input with Help was noted: %q", rec.logText())
	}
	if len(rec.errs) > 0 {
		t.Errorf("the note was made an error: %s", rec.errText())
	}

	for name, change := range map[string]func(*plugin.Capability){
		"Local":     func(c *plugin.Capability) { c.Inputs[1].Local = true },
		"HumanOnly": func(c *plugin.Capability) { c.HumanOnly = true },
		"Help":      func(c *plugin.Capability) { c.Inputs[1].Help = "upper-case the result" },
	} {
		if rec := declared(change); rec.logText() != "" {
			t.Errorf("%s: an input that is described to no one was noted: %q", name, rec.logText())
		}
	}

	waived := noConfig()
	waived.skips[RuleWording] = map[string]string{"demo.item.list": "the name says it"}
	c := ok()
	c.Summary = "List items"
	c.Inputs = []plugin.Field{{Name: "shout", Type: plugin.Bool}}
	silent := &recorder{}
	checkWording(silent, plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}, waived)
	if silent.logText() != "" {
		t.Errorf("a Skip did not silence the note: %q", silent.logText())
	}
}

// A priority is a hint for fitting a width, and a negative one has no meaning
// to a host that sends it as zero: the plugin meant something else.
func TestANegativeColumnPriorityIsAConformanceFailure(t *testing.T) {
	c := ok()
	c.Run = func(context.Context, plugin.Request) (view.View, error) {
		return view.Table{Columns: []view.Column{{Name: "a"}, {Name: "b", Priority: -1}}, Total: 1, Rows: [][]string{{"x", "y"}}}, nil
	}
	rec := &recorder{}
	p := plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{c}}
	checkViews(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
	if !strings.Contains(rec.errText(), "has priority -1") {
		t.Errorf("a negative priority passed: %q", rec.errText())
	}
}

func roleTable(cols ...view.Column) func(context.Context, plugin.Request) (view.View, error) {
	row := make([]string, len(cols))
	return func(context.Context, plugin.Request) (view.View, error) {
		return view.Table{Columns: cols, Total: 1, Rows: [][]string{row}}, nil
	}
}

func viewRulesOver(t *testing.T, run func(context.Context, plugin.Request) (view.View, error)) *recorder {
	t.Helper()
	c := ok()
	c.Run = run
	rec := &recorder{}
	p := plugin.Plugin{Name: "demo", Capabilities: []plugin.Capability{c}}
	checkViews(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
	return rec
}

// A row has one name. Two titles leave a renderer choosing between them, and
// it would choose the first: the plugin meant something that cannot be drawn.
func TestASecondTitleColumnIsAConformanceFailure(t *testing.T) {
	rec := viewRulesOver(t, roleTable(
		view.Column{Name: "a", Role: view.RoleTitle}, view.Column{Name: "b"}, view.Column{Name: "c", Role: view.RoleTitle}))
	if !strings.Contains(rec.errText(), `column "c" is a second title`) {
		t.Errorf("two titles passed: %q", rec.errText())
	}
	one := viewRulesOver(t, roleTable(view.Column{Name: "id", Role: view.RoleID}, view.Column{Name: "b", Role: view.RoleTitle}))
	if len(one.errs) != 0 {
		t.Errorf("an id and a title failed: %s", one.errText())
	}
}

// The wire carries the roles it has a name for and sends the rest as none, so
// a plugin that wrote another meant something the host will not do.
func TestARoleOutsideTheSetIsAConformanceFailure(t *testing.T) {
	rec := viewRulesOver(t, roleTable(view.Column{Name: "a"}, view.Column{Name: "b", Role: view.ColumnRole("headline")}))
	if !strings.Contains(rec.errText(), `column "b" has role "headline"`) {
		t.Errorf("a role outside the set passed: %q", rec.errText())
	}
}

// A title is the one column a renderer never gives up, so a priority on it is a
// hint the host cannot follow. A note and not an error, as a priority on the
// first column always was: the table still draws, and says what it can.
func TestAPriorityOnTheTitleIsNotedAndNotAnError(t *testing.T) {
	declared := viewRulesOver(t, roleTable(
		view.Column{Name: "when"}, view.Column{Name: "what", Role: view.RoleTitle, Priority: 3}))
	if !strings.Contains(declared.logText(), `title "what"`) || !strings.Contains(declared.logText(), "a title is never given up") {
		t.Errorf("a priority on a declared title was not noted: %q", declared.logText())
	}
	if len(declared.errs) != 0 {
		t.Errorf("a priority on a title was made an error: %s", declared.errText())
	}

	inferred := viewRulesOver(t, roleTable(view.Column{Name: "id", Role: view.RoleID}, view.Column{Name: "note", Priority: 2}))
	if !strings.Contains(inferred.logText(), `title column "note"`) {
		t.Errorf("a priority on the title column that nothing declared was not noted: %q", inferred.logText())
	}

	elsewhere := viewRulesOver(t, roleTable(view.Column{Name: "when", Priority: 2}, view.Column{Name: "what", Role: view.RoleTitle}))
	if strings.Contains(elsewhere.logText(), "not honoured") || len(elsewhere.errs) != 0 {
		t.Errorf("a priority on a column that is not the title was noted: %q %q", elsewhere.logText(), elsewhere.errText())
	}
}

// Asking for every column to be read whole decides for the person that the
// table is drawn wrapped, which is theirs to ask for. Noted, as a hint that
// costs more than it buys; one column asking it, or a table of one column,
// is what the hint is for.
func TestEveryColumnAskingToBeReadWholeIsNoted(t *testing.T) {
	every := viewRulesOver(t, roleTable(view.Column{Name: "for", Whole: true}, view.Column{Name: "value", Whole: true}))
	if !strings.Contains(every.logText(), "asks for every column to be read whole") {
		t.Errorf("every column whole was not noted: %q", every.logText())
	}
	if len(every.errs) != 0 {
		t.Errorf("every column whole was made an error: %s", every.errText())
	}
	for name, cols := range map[string][]view.Column{
		"one column of two": {{Name: "for"}, {Name: "value", Whole: true}},
		"a single column":   {{Name: "sentence", Whole: true}},
	} {
		if rec := viewRulesOver(t, roleTable(cols...)); strings.Contains(rec.logText(), "read whole") || len(rec.errs) != 0 {
			t.Errorf("%s was noted: %q %q", name, rec.logText(), rec.errText())
		}
	}
}

func chartOf(c view.Chart) func(context.Context, plugin.Request) (view.View, error) {
	return func(context.Context, plugin.Request) (view.View, error) { return c, nil }
}

// A label no point has, and a label on a chart that draws none, are ignored,
// which is why they are a note and not an error: the chart still draws. But
// they are the mark of labels written for another chart's points, and a
// plugin author is told while the mistake is one line.
func TestALabelNoPointHasIsNotedAndNotAnError(t *testing.T) {
	line := view.Chart{Kind: view.ChartLine, Series: []view.Series{
		{Name: "a", Points: []float64{1, 2, 3}}, {Name: "b", Points: []float64{3, 2}},
	}}
	for _, c := range []struct {
		name   string
		chart  view.Chart
		labels []string
		noted  string
	}{
		{"more labels than the longest series has points", line, []string{"x", "y", "z", "w"}, "names 4 positions"},
		{"labels on a bar chart", view.Chart{Kind: view.ChartBar, Series: line.Series[:1]}, []string{"x"}, "draws none"},
		{"as many labels as points", line, []string{"x", "y", "z"}, ""},
		{"fewer labels than points", line, []string{"x"}, ""},
	} {
		c.chart.Labels = c.labels
		rec := viewRulesOver(t, chartOf(c.chart))
		if len(rec.errs) != 0 {
			t.Errorf("%s: failed the rules: %s", c.name, rec.errText())
		}
		if got := strings.Contains(rec.logText(), "labels"); got != (c.noted != "") ||
			c.noted != "" && !strings.Contains(rec.logText(), c.noted) {
			t.Errorf("%s: noted %q, want %q", c.name, rec.logText(), c.noted)
		}
	}
}

// The labels of a heat chart are its columns, so a row with a cell more or less
// than there are labels is a grid that does not line up, and the author is told
// in a failure and not a note: nothing draws it as meant. With no labels the
// columns are unnamed and any row length is a grid the renderer can draw.
func TestAHeatChartsRowsHaveAsManyCellsAsItHasLabels(t *testing.T) {
	week := func(labels []string, rows ...[]float64) view.Chart {
		c := view.Chart{Kind: view.ChartHeat, Labels: labels, Unit: "calls"}
		for i, points := range rows {
			c.Series = append(c.Series, view.Series{Name: fmt.Sprintf("row %d", i), Points: points})
		}
		return c
	}
	for _, c := range []struct {
		name  string
		chart view.Chart
		fails string
	}{
		{"a well-formed grid", week([]string{"0", "1", "2"}, []float64{1, 0, 2}, []float64{0, 4, 1}), ""},
		{"no labels at all", week(nil, []float64{1, 0, 2}, []float64{4}), ""},
		{"a row with a cell too few", week([]string{"0", "1", "2"}, []float64{1, 0, 2}, []float64{4, 1}), "(\"row 1\") has 2 cells for 3 column labels"},
		{"a row with a cell too many", week([]string{"0", "1"}, []float64{1, 0, 2}), "(\"row 0\") has 3 cells for 2 column labels"},
	} {
		rec := viewRulesOver(t, chartOf(c.chart))
		switch {
		case c.fails == "" && len(rec.errs) != 0:
			t.Errorf("%s: failed the rules: %s", c.name, rec.errText())
		case c.fails != "" && !strings.Contains(rec.errText(), c.fails):
			t.Errorf("%s: errors %q, want one saying %q", c.name, rec.errText(), c.fails)
		}
	}
}

// A mark that is not drawn says nothing of why, so an author who points past
// the grid, at a chart that draws none, or at a cell without saying what it is
// hears of it here.
func TestAMarkNamesACellOfAHeatChart(t *testing.T) {
	grid := view.Chart{Kind: view.ChartHeat, Series: []view.Series{{Name: "Mon", Points: []float64{1, 2}}, {Name: "Tue", Points: []float64{3}}}}
	line := view.Chart{Kind: view.ChartLine, Series: grid.Series}
	for _, c := range []struct {
		name  string
		chart view.Chart
		mark  view.Mark
		fails string
	}{
		{"a cell of the grid", grid, view.Mark{Series: 0, Point: 1, Label: "now"}, ""},
		{"a row past the last", grid, view.Mark{Series: 2, Point: 0, Label: "now"}, "point 0 of series 2"},
		{"a cell past the end of its row", grid, view.Mark{Series: 1, Point: 1, Label: "now"}, "point 1 of series 1"},
		{"a position below 0", grid, view.Mark{Series: -1, Point: 0, Label: "now"}, "point 0 of series -1"},
		{"no label", grid, view.Mark{Series: 0, Point: 0}, "no label"},
		{"a line chart", line, view.Mark{Series: 0, Point: 0, Label: "now"}, "only a heat chart"},
	} {
		c.chart.Mark = &c.mark
		rec := viewRulesOver(t, chartOf(c.chart))
		switch {
		case c.fails == "" && len(rec.errs) != 0:
			t.Errorf("%s: failed the rules: %s", c.name, rec.errText())
		case c.fails != "" && !strings.Contains(rec.errText(), c.fails):
			t.Errorf("%s: errors %q, want one saying %q", c.name, rec.errText(), c.fails)
		}
	}
}

// A NoPreview capability is not run unasked, and that costs it every rule a
// run holds: an overview page is where most sections, actions and warnings
// are, and none of them was read. Preview runs one, for a test that points its
// inputs at a fake, and the rules then see the page it answers.
func TestPreviewRunsANoPreviewCapabilityTheRulesThenRead(t *testing.T) {
	ran := 0
	page := plugin.Capability{
		ID: "demo.overview", Summary: "the items at a glance", Safety: plugin.Read, NoPreview: true,
		Run: func(context.Context, plugin.Request) (view.View, error) {
			ran++
			// Total below the rows on hand, which the view rule fails.
			return view.Sections{Items: []view.Section{{ID: "items", Title: "Items",
				View: view.Table{Columns: []view.Column{{Name: "name"}}, Rows: [][]string{{"a"}, {"b"}}, Total: 1}}}}, nil
		},
	}
	p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{ok(), page}}

	rec := &recorder{}
	checkViews(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
	if ran != 0 || !strings.Contains(rec.logText(), "demo.overview not run — NoPreview") {
		t.Fatalf("a NoPreview capability was run unasked (%d runs): %s", ran, rec.logText())
	}

	cfg := noConfig()
	Preview("demo.overview", "its inputs point at a fake")(&cfg)
	rec = &recorder{}
	checkViews(rec, drive(rec, p, cfg, t.TempDir(), nil), cfg)
	if ran != 1 {
		t.Fatalf("Preview ran demo.overview %d times, want once", ran)
	}
	if !strings.Contains(rec.errText(), "demo.overview reports Total 1 with 2 rows") {
		t.Errorf("the rules did not read the page Preview ran: %q", rec.errText())
	}
	if lines := strings.Join(skipLines(cfg), "\n"); !strings.Contains(lines,
		"demo.overview run although it declares NoPreview — its inputs point at a fake") {
		t.Errorf("the reason is not printed: %q", lines)
	}
}

// A Preview that runs nothing is the test's mistake: a capability the plugin
// does not declare, or one the suite runs without it — a read that is not
// NoPreview, and a write, which is always run once as a dry run.
func TestAPreviewThatRunsNothingIsRejected(t *testing.T) {
	write := ok()
	write.ID, write.Safety, write.NoPreview = "demo.item.set", plugin.Write, true
	p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{ok(), write}}
	for id, want := range map[string]string{
		"demo.item.absent": `Preview names "demo.item.absent", which is no capability of demo`,
		"demo.item.list":   "Preview names demo.item.list, which the suite runs without it",
		"demo.item.set":    "Preview names demo.item.set, which the suite runs without it",
	} {
		cfg := noConfig()
		Preview(id, "a fake")(&cfg)
		rec := &recorder{}
		checkPreviews(rec, p, cfg)
		if !strings.Contains(rec.errText(), want) {
			t.Errorf("Preview(%q): %q, want %q", id, rec.errText(), want)
		}
	}
	// Another plugin's capability is a catalogue's to hold, as with Skip.
	cfg := noConfig()
	Preview("other.overview", "a fake")(&cfg)
	rec := &recorder{}
	checkPreviews(rec, p, cfg)
	if len(rec.errs) > 0 {
		t.Errorf("a Preview of another plugin's capability was held to demo: %s", rec.errText())
	}
}

// An overview is the tile a plugin gets on the dashboard without being asked,
// so one with no title is headed by its ID alone. A note, since it loads and
// runs.
func TestAnOverviewWithNoTitleIsNoted(t *testing.T) {
	over, titled, list := ok(), ok(), ok()
	over.ID = "demo.overview"
	titled.ID = "demo.item.overview"
	titled.Title = "Items"
	rec := &recorder{}
	checkTitles(rec, demoOf(over, titled, list), noConfig())
	if len(rec.errs) > 0 {
		t.Errorf("a missing title was made an error: %s", rec.errText())
	}
	if !strings.Contains(rec.logText(), "demo.overview has no Title") {
		t.Errorf("an untitled overview was not noted: %q", rec.logText())
	}
	if strings.Contains(rec.logText(), "demo.item.overview") || strings.Contains(rec.logText(), "demo.item.list") {
		t.Errorf("a titled overview or an untitled list was noted: %q", rec.logText())
	}
}

// A title that is the ID or the namespace again says nothing the head does not
// already draw beside it, whatever its case.
func TestATitleThatRepeatsTheIDOrTheNamespaceIsNoted(t *testing.T) {
	namespace, id, name := ok(), ok(), ok()
	namespace.ID, namespace.Title = "demo.a.list", "Demo"
	id.ID, id.Title = "demo.b.list", "Demo.B.List"
	name.ID, name.Title = "demo.c.list", "Demonstrations"
	rec := &recorder{}
	checkTitles(rec, demoOf(namespace, id, name), noConfig())
	if len(rec.errs) > 0 {
		t.Errorf("a repeating title was made an error: %s", rec.errText())
	}
	for _, repeats := range []string{`demo.a.list title "Demo"`, `demo.b.list title "Demo.B.List"`} {
		if !strings.Contains(rec.logText(), repeats) {
			t.Errorf("%s was not noted: %q", repeats, rec.logText())
		}
	}
	if strings.Contains(rec.logText(), "demo.c.list") {
		t.Errorf("a title of its own was noted: %q", rec.logText())
	}
}

func demoOf(caps ...plugin.Capability) plugin.Plugin {
	return plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: caps}
}

// A failure that carries its answer is drawn at a terminal like any other, so the
// answer is held to the rules on a view and the failure to the ones on an error.
func TestAnAnsweredFailuresAnswerIsHeldToTheRules(t *testing.T) {
	c := ok()
	c.Copy = "digest"
	c.Run = func(context.Context, plugin.Request) (view.View, error) {
		return nil, &plugin.AnsweredError{
			View: view.KeyValue{Pairs: []view.Pair{{Key: "mem", Value: "79%", Figure: "gone"}}, Redacted: []string{"password"}},
			Err:  view.Errorf("demo.partly", "one could not be read").WithInput("nobody"),
		}
	}
	rec := &recorder{}
	p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
	seen := drive(rec, p, noConfig(), t.TempDir(), nil)
	checkViews(rec, seen, noConfig())
	checkRedaction(rec, seen, noConfig())
	checkActions(rec, seen, noConfig())
	for _, want := range []string{`"gone"`, `"nobody"`, `"password"`, `"digest"`} {
		if !strings.Contains(rec.errText(), want) {
			t.Errorf("no finding names %s: %q", want, rec.errText())
		}
	}
}
