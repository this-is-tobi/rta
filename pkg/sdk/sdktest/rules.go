package sdktest

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/this-is-tobi/rta/internal/grading"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/picture"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/spelling"
	"github.com/this-is-tobi/rta/pkg/view"
)

// --- (a) declaration ----------------------------------------------------

// checkDeclaration holds the plugin to what the host assumes before it ever
// runs anything: Validate passes.
//
// Validate is called rather than reimplemented — it is the same function the
// registry runs at load time, so agreeing with it is the point. It reports
// whether the declaration is sound enough to run, which is what tells Check
// whether driving the plugin would mean anything.
//
// This used to add two rules of its own, for declarations Validate then
// accepted: a default the declared type cannot hold, and a default outside
// the input's Options. Validate holds both now (StatedTypeProblem, and the
// options read the way the guard reads a value), and the copies here had
// drifted from what a run does: a StringSlice default among its options was
// compared as the text "[red]" and reported as none of them, and a bare
// string for a list or a float64 for an Int — each read correctly by its
// accessor — were reported as read as the zero. A conformance failure for a
// plugin that loads and runs is the suite disagreeing with the host, so they
// went, the way the Min/Max rules went before them (see checkBounds).
func checkDeclaration(t reporter, p plugin.Plugin) bool {
	t.Helper()

	if err := p.Validate(); err != nil {
		t.Errorf("sdktest: %s: %v", RuleDeclaration, err)
		return false
	}
	// Serve refuses the same declaration (plugin.ValidateKeys), so a suite
	// that passed it would pass a plugin that never starts.
	if err := p.ValidateKeys(); err != nil {
		t.Errorf("sdktest: %s: %v", RuleDeclaration, err)
		return false
	}
	return true
}

// --- (b) survives every renderer ----------------------------------------

// checkViews holds every view a capability returned to all four surfaces.
//
// This was written as the pkg-only half of the rule, on the belief that a
// package under pkg/ cannot import internal/render. That is wrong: Go's
// internal rule is about where the importing package sits in the source tree,
// and pkg/sdk/sdktest sits inside the tree rooted at this module, so the
// import is permitted — and it stays permitted for a stranger who imports
// sdktest from their own module, because the restriction is applied per
// package and not transitively.
//
// It matters because the half that was missing is the half a plugin author
// can most easily break. view.ToMap failing takes a NaN in a chart; the
// pretty renderer indexes rows against columns and measures strings in
// terminal cells, so a Table whose rows disagree with its header, or a Chart
// with an empty series, is an ordinary mistake with a panic at the end of it —
// inside rta, on the author's first run, with the plugin named in the trace
// only if they are lucky.
//
// The cost is that a plugin author's *test* binary links lipgloss and
// asciigraph. Their plugin binary does not; nothing here is imported by
// pkg/plugin or pkg/view.
func checkViews(t reporter, seen []observed, cfg config) {
	t.Helper()

	for _, o := range seen {
		if o.page || cfg.skipped(RuleViews, o.cap.ID) {
			continue
		}
		if o.err != nil {
			// AsError wraps a foreign error under a fallback code, so this
			// never breaks a surface — it costs the caller the stable,
			// namespaced code they were promised to branch on, and replaces
			// it with whichever generic one the host reached for. A warning,
			// because a handler is allowed to return an error from a library
			// it does not control; it should just not hand that error on.
			var coded *view.Error
			if !errors.As(o.err, &coded) {
				t.Logf("sdktest: %s: %s returned a plain error (%v); return view.Errorf so callers get a stable code",
					RuleViews, o.cap.ID, o.err)
			}
			checkErrorInput(t, o.cap, coded)
		}
		walkViews(o.view, func(v view.View) { checkOneView(t, o.cap, v) })
		if tbl, ok := o.view.(view.Table); ok {
			checkGoesOn(t, o.cap, tbl, o.limit)
		}
	}
}

// checkErrorInput holds an error's Input to the capability that returned it:
// the name of an input it declares. A host acts on no other — the form does
// not reopen, and an agent is not told — so a name that misses the
// declaration is a refusal that points at a box that is not there.
func checkErrorInput(t reporter, c plugin.Capability, verr *view.Error) {
	t.Helper()
	if verr == nil || verr.Input == "" {
		return
	}
	if _, ok := c.ErrorInput(verr); !ok {
		t.Errorf("sdktest: %s: %s answers %s naming the input %q, which it does not declare; "+
			"name an input by its Field.Name, or none for a refusal that is not about one input",
			RuleViews, c.ID, verr.Code, verr.Input)
	}
}

// checkValues holds a table's values to what the host keeps of them
// (view.Table.Values): row for row with the rows, a row's values one for each
// of its cells, each well formed for its column's kind. The host drops what is
// not, which is silent where it happens: the value is simply absent from
// `-o json` and from what an agent reads, and nothing tells the author.
func checkValues(t reporter, c plugin.Capability, tbl view.Table) {
	t.Helper()
	if len(tbl.Values) > len(tbl.Rows) {
		t.Errorf("sdktest: %s: %s carries values for %d rows and has %d; fill a table with values through Table.Add",
			RuleViews, c.ID, len(tbl.Values), len(tbl.Rows))
		return
	}
	for i, values := range tbl.Values {
		if len(values) == 0 {
			continue
		}
		if len(values) != len(tbl.Rows[i]) {
			t.Errorf("sdktest: %s: %s row %d has %d values for %d cells, so the host keeps none of them; fill it through Table.Add",
				RuleViews, c.ID, i, len(values), len(tbl.Rows[i]))
			return
		}
		for j, value := range values {
			if value == "" || j >= len(tbl.Columns) {
				continue
			}
			if tbl.Columns[j].Kind == view.KindStatus && !view.Grade(value).OK() {
				t.Errorf("sdktest: %s: %s row %d column %q is graded %q, which is no grade; "+
					"declare one of %s with view.Status, and say %q in the cell's text",
					RuleViews, c.ID, i, tbl.Columns[j].Name, value, gradeNames(), value)
				return
			}
			if col := tbl.Columns[j]; !view.ValueOK(col.Kind, value) {
				t.Errorf("sdktest: %s: %s row %d column %q (kind %q) has the value %q, which the host drops; "+
					"view.ValueOK says how a %q column's value is spelled, and the cell helpers (view.Bytes, view.Number, "+
					"view.Time and the rest) spell it so",
					RuleViews, c.ID, i, col.Name, col.Kind, value, col.Kind)
				return
			}
		}
	}
}

// gradeNames is the grades as an author writes them, for a finding about one that is not.
func gradeNames() string {
	return "view.GradeOK, GradeWarn, GradeFail, GradeInfo, GradeRunning and GradePlain"
}

// checkGrades holds each status a capability returned to having a grade (RuleGrades).
//
// A finding for each word and not for each row: a list of forty is in one of three states.
// A cell that leads with no word, "—" or "3/3" or a name, is none of these: there is no
// state in it for anybody to have graded.
func checkGrades(t reporter, seen []observed, cfg config) {
	t.Helper()
	for _, o := range seen {
		if o.page || cfg.skipped(RuleGrades, o.cap.ID) {
			continue
		}
		told := map[string]bool{}
		walkViews(o.view, func(v view.View) {
			tbl, ok := v.(view.Table)
			if !ok {
				return
			}
			for j, col := range tbl.Columns {
				if col.Kind != view.KindStatus || tbl.IsRedacted(col.Name) {
					continue
				}
				for i, row := range tbl.Rows {
					if j >= len(row) || tbl.Declared(i, j) != "" || tbl.Grade(i, j) != view.GradePlain {
						continue
					}
					word := grading.Lead(row[j])
					if word == "" || told[word] {
						continue
					}
					told[word] = true
					t.Errorf("sdktest: %s: %s says %q in the status column %q, a word rta has no grade for, so it is drawn plain "+
						"however bad it is; say how it stands with view.Status(%q, view.GradeWarn), or view.GradePlain where it grades nothing",
						RuleGrades, o.cap.ID, row[j], col.Name, row[j])
				}
			}
		})
	}
}

func checkOneView(t reporter, c plugin.Capability, v view.View) {
	t.Helper()

	if view.TypeOf(v) == "unknown" {
		t.Errorf("sdktest: %s: %s returned %T, which is not a member of the view union", RuleViews, c.ID, v)
		return
	}
	m, err := view.ToMap(v)
	if err != nil {
		// The realistic cause is a NaN or an Inf in a Chart series: encoding
		// fails, and it fails inside `rta ... -o json` and inside the MCP
		// server's per-call goroutine, not in the handler that produced it.
		t.Errorf("sdktest: %s: %s does not encode: %v", RuleViews, jsonName(c, v), err)
		return
	}
	if got := m["type"]; got != view.TypeOf(v) {
		t.Errorf("sdktest: %s: %s encodes with type %v, want %q", RuleViews, jsonName(c, v), got, view.TypeOf(v))
	}
	if _, err := marshal(v); err != nil {
		t.Errorf("sdktest: %s: %s does not survive redaction and encoding: %v", RuleViews, jsonName(c, v), err)
	}
	checkRendered(t, c, v)
	for _, w := range view.WarningsOf(v) {
		if w.Code == "" {
			// Warnings exist so a partial answer says it is partial. An
			// uncoded one cannot be told from any other partial answer by
			// anything that is not a person reading English.
			t.Logf("sdktest: %s: %s carries an uncoded warning %q", RuleViews, c.ID, w.Message)
		}
		checkErrorInput(t, c, &w)
	}

	switch t2 := v.(type) {
	case view.Table:
		// Total is the paginated row count, so a Total below the rows on hand
		// is arithmetic no reader can make sense of: "showing 40 of 12".
		if t2.Total > 0 && t2.Total < len(t2.Rows) {
			t.Errorf("sdktest: %s: %s reports Total %d with %d rows", RuleViews, c.ID, t2.Total, len(t2.Rows))
		}
		if t2.More && len(t2.Rows) > 0 && t2.Total == len(t2.Rows) {
			t.Errorf("sdktest: %s: %s sets More and reports Total %d with %d rows, which says they are all there are; "+
				"leave Total at zero where the rest was not counted", RuleViews, c.ID, t2.Total, len(t2.Rows))
		}
		checkCursor(t, c, t2)
		title, titled := t2.TitleColumn(), false
		for i, col := range t2.Columns {
			// Zero is never given up and a higher number goes sooner, so a negative
			// one means nothing, and the wire sends it as zero: a plugin that wrote
			// one meant the opposite of what the host will do.
			if col.Priority < 0 {
				t.Errorf("sdktest: %s: %s column %q has priority %d; zero is never given up and a higher number is given up sooner",
					RuleViews, c.ID, col.Name, col.Priority)
			}
			switch col.Role {
			case view.RoleNone, view.RoleID:
			case view.RoleTitle:
				// A row has one name. The wire would carry both, and a renderer
				// would take the first and read the second as any other column.
				if titled {
					t.Errorf("sdktest: %s: %s column %q is a second title; a row has one name, and %q already is it",
						RuleViews, c.ID, col.Name, t2.Columns[title].Name)
				}
				titled = true
			default:
				// The wire has a name for each role and sends any other as none, so
				// a plugin that wrote one meant something the host will not draw.
				t.Errorf("sdktest: %s: %s column %q has role %q; the roles are %q and %q",
					RuleViews, c.ID, col.Name, col.Role, view.RoleTitle, view.RoleID)
			}
			if i != title || col.Priority <= 0 {
				continue
			}
			if col.Role == view.RoleTitle {
				t.Logf("sdktest: %s: %s gives its title %q a priority, which is not honoured: a title is never given up",
					RuleViews, c.ID, col.Name)
			} else {
				t.Logf("sdktest: %s: %s gives its title column %q a priority, which is not honoured: the title column names the row, and with no role declared it is the first column that is not an id",
					RuleViews, c.ID, col.Name)
			}
		}
		// Whole is for the column whose cut would change what the row says.
		// On every column it is a table drawn wrapped on every screen, which a
		// person can ask for and a plugin should not decide for them. A note
		// and not an error: the table still draws, taller than it needed to.
		if len(t2.Columns) > 1 && !slices.ContainsFunc(t2.Columns, func(col view.Column) bool { return !col.Whole }) {
			t.Logf("sdktest: %s: %s asks for every column to be read whole, so no value is ever cut and a short screen draws each row on as many lines as its longest value; ask it of the columns whose cut changes what the row says",
				RuleViews, c.ID)
		}
		for i, row := range t2.Rows {
			if len(row) > len(t2.Columns) {
				// A cell past the last column has no column name, and a cell
				// with no name cannot be marked Redacted — which makes an
				// over-long row a redaction hole and not only a layout one.
				t.Errorf("sdktest: %s: %s row %d has %d cells for %d columns; the extra cells cannot be named or redacted",
					RuleViews, c.ID, i, len(row), len(t2.Columns))
				break
			}
		}
		checkValues(t, c, t2)
	case view.Text:
		checkSyntax(t, c, "its text", t2.Syntax)
		if t2.Markdown && t2.Syntax != "" {
			t.Errorf("sdktest: %s: %s returns a text that is Markdown and in the syntax %q; it is drawn as markdown, and the syntax is for a text that is not prose",
				RuleViews, c.ID, t2.Syntax)
		}
	case view.KeyValue:
		for _, p := range t2.Pairs {
			checkSyntax(t, c, fmt.Sprintf("line %q", p.Key), p.Syntax)
			// The page reads the same either way, which is why nothing else
			// would say so: a figure naming no number is a line a dashboard
			// never draws a trend for and a program never finds its number by.
			if _, ok := t2.Numbers[p.Figure]; p.Figure != "" && !ok {
				t.Errorf("sdktest: %s: %s line %q names figure %q, which is not one of the page's Numbers",
					RuleViews, c.ID, p.Key, p.Figure)
			}
			// Read by the host as a text that leads with the word, and drawn plain
			// where it does not know it: the author sees no colour and no reason.
			if p.Status != "" && !p.Status.OK() {
				t.Errorf("sdktest: %s: %s line %q declares the status %q, which is no grade; "+
					"declare one of %s, and say %q in the line's value",
					RuleViews, c.ID, p.Key, p.Status, gradeNames(), p.Status)
			}
		}
	case view.Image:
		// Everything but a screen that draws has Alt and nothing else: a pipe's
		// notes, a report, an agent, a terminal with no colour.
		if strings.TrimSpace(t2.Alt) == "" {
			t.Errorf("sdktest: %s: %s returns a picture with no Alt, so an agent, a report and a terminal without colour are told nothing of it; "+
				"say what it shows, as you would to somebody on the phone", RuleViews, c.ID)
		}
		// Decoded, and by the host's own rule: what is cut short halfway starts as a
		// picture does, and one past the host's bound is a picture everywhere else.
		if _, err := picture.ReadAll(t2).Of(t2); err != nil {
			t.Errorf("sdktest: %s: %s returns a picture nobody can be shown: %s", RuleViews, c.ID, err.Message)
		}
	case view.Chart:
		if t2.Kind != view.ChartLine && t2.Kind != view.ChartBar && t2.Kind != view.ChartHeat {
			t.Errorf("sdktest: %s: %s has chart kind %q, want %q, %q or %q",
				RuleViews, c.ID, t2.Kind, view.ChartLine, view.ChartBar, view.ChartHeat)
		}
		// A heat chart's labels are its columns, and a column is a cell in every
		// row: a row with more or fewer cells than there are labels is a grid
		// that does not line up, so it is an error where a label no point has on
		// a line chart is a note. The renderers draw what is there and never
		// panic, so without this an author would not hear of it at all.
		if t2.Kind == view.ChartHeat && len(t2.Labels) > 0 {
			for i, s := range t2.Series {
				if len(s.Points) != len(t2.Labels) {
					t.Errorf("sdktest: %s: %s heat chart row %d (%q) has %d cells for %d column labels; the labels name the columns, so every row needs a cell under each",
						RuleViews, c.ID, i, s.Name, len(s.Points), len(t2.Labels))
				}
			}
		}
		// A mark is there to be found, and one that is not drawn says nothing at
		// all of why: the author pointed at a cell by a position that is not one,
		// or at a chart of a kind that draws none.
		if m := t2.Mark; m != nil {
			switch {
			case t2.Kind != view.ChartHeat:
				t.Errorf("sdktest: %s: %s marks a cell of a %s chart, and only a heat chart draws a mark", RuleViews, c.ID, t2.Kind)
			case m.Series < 0 || m.Series >= len(t2.Series) || m.Point < 0 || m.Point >= len(t2.Series[m.Series].Points):
				t.Errorf("sdktest: %s: %s marks point %d of series %d, which the chart does not have; both are counted from 0",
					RuleViews, c.ID, m.Point, m.Series)
			case strings.TrimSpace(m.Label) == "":
				t.Errorf("sdktest: %s: %s marks a cell and gives it no label, which is what the legend calls it", RuleViews, c.ID)
			}
		}
		// Ignored, so a note and not an error, as a priority on a title is: the
		// chart still draws. Labels no point has are what labels written for
		// another chart look like, and a bar chart draws none.
		longest := 0
		for _, s := range t2.Series {
			longest = max(longest, len(s.Points))
		}
		switch {
		case t2.Kind == view.ChartBar && len(t2.Labels) > 0:
			t.Logf("sdktest: %s: %s is a bar chart with labels, and a bar chart draws none: a bar is named by its series",
				RuleViews, c.ID)
		case t2.Kind == view.ChartLine && len(t2.Labels) > longest:
			t.Logf("sdktest: %s: %s names %d positions along the x-axis for a series of at most %d points, so the labels past the last point are not drawn",
				RuleViews, c.ID, len(t2.Labels), longest)
		}
	case view.Sections:
		for _, sec := range t2.Items {
			if sec.ID == "" {
				// A warning, not an error: view.Section leaves ID optional
				// on purpose, so a section pays for stability only when it
				// wants it, and plenty of pages never want it. But Key()
				// falling back to the title means a page without ids has
				// made its headings load-bearing — reword one and every
				// script that pulled that section out breaks, silently and
				// at a distance. rta's own catalogue sets one on every
				// section it produces.
				t.Logf("sdktest: %s: %s section %q has no ID, so its only stable handle is its heading; "+
					"set view.Section.ID (or Page.PutAs/AddAs) if anything is meant to address it",
					RuleViews, c.ID, sec.Title)
			}
		}
	}
}

// checkCursor holds a table's cursor to naming the input that takes it.
//
// A table that stops short hands back where the call left off, and whoever
// reads it — a person at a terminal, an agent with a schema — has to be told
// which input to give it to: "more rows after k8s-0412" names a value and
// leaves the argument for them to guess. Cursor.Input is that name. An agent
// is the reader that matters, so it has to be an input an agent can give: one
// that is declared, is not Local (the schema hides those and the bridge drops
// them unread), and takes text, which is what a cursor is.
//
// A cursor naming nothing is a note and not a failure: every table written
// before the field existed is one, and the cursor in it still works for
// whoever knows the plugin.
func checkCursor(t reporter, c plugin.Capability, tbl view.Table) {
	t.Helper()
	if tbl.Page == nil || tbl.Page.Next == "" {
		return
	}
	if tbl.Page.Input == "" {
		t.Logf("sdktest: %s: %s returns a cursor and does not say which input takes it; set view.Cursor.Input",
			RuleViews, c.ID)
		return
	}
	var f plugin.Field
	for _, in := range c.Inputs {
		if in.Name == tbl.Page.Input {
			f = in
		}
	}
	switch {
	case f.Name == "":
		t.Errorf("sdktest: %s: %s names %q as the input that takes its cursor, and declares no such input",
			RuleViews, c.ID, tbl.Page.Input)
	case f.Local:
		t.Errorf("sdktest: %s: %s names %q as the input that takes its cursor, and that input is Local: "+
			"an agent's schema does not have it, so the cursor can never be given back",
			RuleViews, c.ID, f.Name)
	case f.Type != plugin.String:
		t.Errorf("sdktest: %s: %s names %q as the input that takes its cursor, and it is %s; a cursor is text, "+
			"so it takes a %s", RuleViews, c.ID, f.Name, f.Type, plugin.String)
	}
}

// checkGoesOn asks a list that stopped at its limit to say so where a program
// can read it.
//
// The sentence beside such a list, "stopped at 30 pull requests; there are
// more", tells a person. It does not tell the TUI, whose M asks for more rows and
// whose filter says that the rest was not searched, nor a script, and neither can
// take it from the warning, which on another list is about a folder that could not
// be read. The three fields that say it are Total, Page and More.
//
// Told by its length: as many rows as the call asked for and a warning beside
// them. That is a guess, and a list of exactly that many with something else to
// warn of is one it gets wrong, so it is a note and never a failure.
func checkGoesOn(t reporter, c plugin.Capability, tbl view.Table, limit int) {
	t.Helper()
	cut := limit > 0 && len(tbl.Rows) == limit && len(tbl.Warnings) > 0
	said := tbl.Total > len(tbl.Rows) || tbl.More || tbl.Page != nil && tbl.Page.Next != ""
	if cut && !said {
		t.Logf("sdktest: %s: %s returned the %d rows its limit asks for and a warning; if there are more, set view.Table.More "+
			"(or Total, where they were counted), so a program can tell", RuleViews, c.ID, limit)
	}
}

// checkRendered holds one view to the renderers a person reads.
//
// A panic is the outcome worth catching and the reason this recovers rather
// than letting the test crash: the failure has to name the capability and the
// format, because "index out of range" ten frames inside a table layout names
// neither. rta itself does not recover — a panic in a renderer is a bug in
// rta or in the plugin, and swallowing it in production would replace a
// crash with silently wrong output — so this is the one place that turns it
// into a sentence.
//
// CSV is offered every view, not only a Table: it writes each shape as rows
// of its own, because a refusal there reached the caller after the handler
// had run — a write that landed reported as one that failed. A view csv
// cannot write is a failure like any other.
//
// Pretty is rendered twice, on a screen and into a pipe, because the two
// draw different things: an empty result's sentence (view.Table.Empty and
// its siblings) is drawn only on a screen, headings in its place into a
// pipe. Rendered into a pipe alone, a plugin's sentence reached the renderer
// for the first time on somebody's terminal.
func checkRendered(t reporter, c plugin.Capability, v view.View) {
	t.Helper()

	for _, r := range []struct {
		name   string
		f      cli.Format
		screen bool
	}{
		{"pretty on a screen", cli.Pretty, true},
		{"pretty into a pipe", cli.Pretty, false},
		{string(cli.Markdown), cli.Markdown, false},
		{string(cli.CSV), cli.CSV, false},
	} {
		if err := renderOnce(v, r.f, r.screen); err != nil {
			t.Errorf("sdktest: %s: %s does not render as %s: %v", RuleViews, jsonName(c, v), r.name, err)
		}
	}
}

// renderOnce renders into nothing and reports what went wrong, panic included.
//
// Width is fixed and colour is off so the verdict is about the view and not
// about the terminal the author happens to be sitting at: a table that only
// fails at 80 columns is still a table that fails, and it must fail on CI too.
func renderOnce(v view.View, f cli.Format, screen bool) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return render(io.Discard, v, cli.Options{Format: f, NoColor: true, Width: 80, Screen: screen})
}

// render is cli.Render, a variable so a test can see what each view was
// rendered with.
var render = cli.Render

// --- (d) verb vocabulary ------------------------------------------------

// checkVerbs reports last ID segments that are not the word rta already uses.
//
// It logs and never errors: a hard error here would fight legitimate
// domain verbs, and the catalogue is full of them — `net.ping`, `codec.b64`,
// `cert.chain`. The signal worth having is narrower than "unknown word", so
// the two cases are reported differently: a word that duplicates one already
// in the vocabulary gets named with its replacement, and everything else is
// listed once per plugin rather than once per capability, because thirty
// individually-correct warnings are indistinguishable from noise.
func checkVerbs(t reporter, p plugin.Plugin, cfg config) {
	t.Helper()

	var novel []string
	for _, c := range p.Capabilities {
		if cfg.skipped(RuleVerbs, c.ID) {
			continue
		}
		words := c.Words()
		verb := words[len(words)-1]
		if slices.Contains(vocabulary, verb) {
			continue
		}
		if std, dup := synonyms[verb]; dup {
			t.Logf("sdktest: %s: %s — rta spells this %q; rename to %s.%s",
				RuleVerbs, c.ID, std, strings.Join(words[:len(words)-1], "."), std)
			continue
		}
		novel = append(novel, verb)
	}
	if len(novel) == 0 {
		return
	}
	sort.Strings(novel)
	novel = dedupe(novel)
	// Counted as the host counts (pkg/format), so the suite that holds a
	// plugin's words does not print "2 verb(s)" at the author it holds.
	t.Logf("sdktest: %s: %s introduces %s the catalogue does not use: %s. "+
		"Fine for a domain word; if %s %s, use that instead.",
		RuleVerbs, p.Name, format.CountOf(len(novel), "verb"), strings.Join(novel, ", "),
		format.Plural(len(novel), "it means", "one of these means"), strings.Join(vocabulary, "/"))
}

// checkKeywords says when a search word adds nothing. Search matches a query's
// words against the words of the ID and the summary as prefixes, so a keyword
// the capability's own words already start with is found without it, and a
// list padded with such words hides the few that earn their place.
//
// A note and never a failure: it costs nothing but the author's attention, and
// a keyword that is redundant today is not one tomorrow, when the summary is
// reworded.
func checkKeywords(t reporter, p plugin.Plugin, cfg config) {
	t.Helper()

	for _, c := range p.Capabilities {
		if cfg.skipped(RuleDeclaration, c.ID) {
			continue
		}
		own := wordsOf(c.ID + " " + c.Summary)
		for _, k := range c.Keywords {
			for _, w := range own {
				if strings.HasPrefix(w, k) {
					t.Logf("sdktest: %s: %s keyword %q is already a word of its ID or summary (%q); "+
						"search finds it without", RuleDeclaration, c.ID, k, w)
					break
				}
			}
		}
	}
}

// checkTitles says when a tile would be headed by less than it could be: an
// overview with no title, which the dashboard shows without being asked and so
// heads by its ID alone, and a title that is the ID or the namespace again,
// which the head already draws beside it.
//
// A note and never a failure: a tile headed by its ID works, and only the
// author knows what a person would call the thing.
func checkTitles(t reporter, p plugin.Plugin, cfg config) {
	t.Helper()

	for _, c := range p.Capabilities {
		if cfg.skipped(RuleDeclaration, c.ID) {
			continue
		}
		switch {
		case c.Title == "" && strings.HasSuffix(c.ID, ".overview"):
			t.Logf("sdktest: %s: %s has no Title; its tile is headed by the ID alone, so name what it "+
				"shows in a word or two", RuleDeclaration, c.ID)
		case strings.EqualFold(c.Title, c.ID) || strings.EqualFold(c.Title, p.Name):
			t.Logf("sdktest: %s: %s title %q repeats the ID or the namespace, which the head draws "+
				"beside it; name what it shows, or leave Title empty", RuleDeclaration, c.ID, c.Title)
		}
	}
}

// checkReach says when a capability that is offered to agents can never be
// called by one: it has an input that is Required and Local with no Config key
// and no EnvFallback, so nothing but a person at a terminal can give it. The
// host's refusal of such a call is right — "ask the operator to run it from
// their own terminal" — and is the answer to a call; this is the question
// before it, whether the capability was meant for agents at all. A tool no
// agent can use is still listed to every one of them, on every connection.
//
// A note and never a failure: the host handles the case on purpose, and a
// capability the operator is expected to run themselves is legitimate. The
// way out is HumanOnly, which leaves it out of the tool list, or a Config key
// or an EnvFallback, which lets the operator set the input ahead of time.
func checkReach(t reporter, p plugin.Plugin, cfg config) {
	t.Helper()

	for _, c := range p.Capabilities {
		if c.HumanOnly || cfg.skipped(RuleDeclaration, c.ID) {
			continue
		}
		if f, stuck := c.OperatorOnlyInput(); stuck {
			t.Logf("sdktest: %s: %s is offered to agents and none can call it: input %q is Required and Local, "+
				"and with no Config key and no EnvFallback only a person at a terminal can give it. Declare the "+
				"capability HumanOnly to keep it out of an agent's tool list, or give the input a Config key or "+
				"an EnvFallback so the operator can set it ahead of time", RuleDeclaration, c.ID, f.Name)
		}
	}
}

// checkAgentSecrets says when a capability offered to agents has a credential
// input an agent is asked to fill: a Secret that is not Local. The model is
// then to put the value in its tool call, and so holds it in its context, which
// is the exposure Local exists to keep a credential out of — the operator
// supplies a Local one from the environment or a profile, and no call is ever
// asked to carry it.
//
// A note and never a failure, since a Secret is also the type of a value an
// agent is meant to give and have kept, and a capability that stores one is
// legitimate: kv.set's value is such an input. The way out is Local, with an
// EnvFallback, or a Skip that says why the agent is the one who has the value.
func checkAgentSecrets(t reporter, p plugin.Plugin, cfg config) {
	t.Helper()

	for _, c := range p.Capabilities {
		if cfg.skipped(RuleDeclaration, c.ID) {
			continue
		}
		if fields := c.AgentSecretInputs(); len(fields) > 0 {
			t.Logf("sdktest: %s: %s is offered to agents with a credential among the inputs they fill: %s. A Secret "+
				"that is not Local is an argument the model puts in its tool call, and so holds in its context. "+
				"Declare it Local: true, EnvFallback: true so the operator supplies it ahead of time; if the agent "+
				"is the one that has the value, as for a value to store, waive this note with "+
				"sdktest.Skip(sdktest.RuleDeclaration, %q, why)", RuleDeclaration, c.ID, quotedNames(fields), c.ID)
		}
	}
}

// quotedNames is the names of fields as an author reads them in a declaration:
// `"key"`, or `"key", "token"`.
func quotedNames(fields []plugin.Field) string {
	names := make([]string, len(fields))
	for i, f := range fields {
		names[i] = fmt.Sprintf("%q", f.Name)
	}
	return strings.Join(names, ", ")
}

// repeatVerbs are last ID segments for an act that is done again each time it
// is called: restarting a service restarts it again, a request is a new one,
// and rotating a credential issues another. A capability that ends in one and
// declares Idempotent has told an MCP client that a retry is free, and the
// first time the retry is a second restart it was wrong.
//
// Drawn from what the catalogue uses, and then cut by it. `renew` and
// `restore` read as the same kind of verb and are not in the list: rta's own
// grant.renew extends a grant to a fixed deadline and keys.restore refuses to
// write over a key it already wrote, so each is idempotent as declared and a
// note on either would have been wrong about rta.
var repeatVerbs = []string{"reload", "request", "restart", "retry", "rotate"}

// checkRepeats says when a capability that does something again each time it
// is called claims that running it again changes nothing more.
//
// Idempotent is the claim the verb contradicts, and only an author can say
// whether this once it holds: a reload that is a no-op when nothing changed is
// idempotent in a way a restart is not. So a note and never a failure, which
// the author waives for that capability with Skip and a reason that stays on
// the record. A Read is left alone, since it changes nothing to repeat.
func checkRepeats(t reporter, p plugin.Plugin, cfg config) {
	t.Helper()

	for _, c := range p.Capabilities {
		if !c.Idempotent || c.Safety == plugin.Read || cfg.skipped(RuleDeclaration, c.ID) {
			continue
		}
		words := c.Words()
		if verb := words[len(words)-1]; slices.Contains(repeatVerbs, verb) {
			t.Logf("sdktest: %s: %s is declared Idempotent, and %q is an act that is done again each time it "+
				"is called. Idempotent tells an MCP client that a retry changes nothing more, so drop it unless "+
				"running this twice really is the same as once; then waive this note with "+
				"sdktest.Skip(sdktest.RuleDeclaration, %q, why), and say why a repeat is a no-op",
				RuleDeclaration, c.ID, verb, c.ID)
		}
	}
}

// wordsOf splits text into the lowercase words search matches by.
func wordsOf(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
}

func dedupe(sorted []string) []string {
	out := sorted[:0]
	var last string
	for i, s := range sorted {
		if i == 0 || s != last {
			out = append(out, s)
		}
		last = s
	}
	return out
}

// --- (e) redaction ------------------------------------------------------

// checkRedaction has an error half and a warning half, and the split is the
// whole design.
//
// The error half is a mask that protects nothing or leads nowhere. A Redacted
// entry naming a key or column that does not exist: view.Redact matches by
// name and silently does nothing when the name is wrong, so
// `Redacted: []string{"token"}` above a pair called "Token" is a declaration
// that looks like protection, reviews like protection, and prints the secret.
// A view that masks a value and says nowhere it can be read: a mask with
// nothing beside it is a dead end, and nobody can tell whether the value is
// out of reach by design or only out of this page — which is how three
// plugins came to ship a value no caller could ever see, under a grant that
// was meant to let them. And a capability that declares Reveals yet marks
// something Redacted, which says it is the reveal and masks the very thing it
// reveals, for every reader, whatever the grant.
//
// The first has no intended case. The second has one, a permanent mask — the
// credentials rta itself connects with, which the operator already holds, are
// withheld by design — and the author says so with Skip, which prints the
// reason on every run, so the exception is on the record and not merely
// quiet. The third is contradictory on its face.
//
// The warning half is a capability that handles secrets — a Secret input, or
// NeedsGrant because its class understates it — and returns a KeyValue or
// Table with nothing marked at all. That is often correct: `kv.list` names
// keys and shows none of their values, and `kv.status` reports whether a
// store is unlocked. Erroring would make the cheapest way to go green a
// redaction entry that protects nothing, which is strictly worse than the
// gap. So it asks, once, and names the three honest answers: mask the
// credential and say where to read it, declare that this is the reveal, or
// say that nothing it shows is a secret. A capability that declares Reveals
// has answered already, and is not asked.
func checkRedaction(t reporter, seen []observed, cfg config) {
	t.Helper()

	for _, o := range seen {
		if o.page || cfg.skipped(RuleRedaction, o.cap.ID) || o.err != nil && o.view == nil {
			continue
		}
		nameable, pointed := false, false
		var masked, names []string
		walkViews(o.view, func(v view.View) {
			switch t2 := v.(type) {
			case view.KeyValue:
				nameable = true
				masked = append(masked, t2.Redacted...)
				keys := make([]string, 0, len(t2.Pairs))
				for _, p := range t2.Pairs {
					keys = append(keys, p.Key)
					pointed = pointed || p.Key == view.RevealKey
				}
				names = append(names, keys...)
				reportUnmatched(t, o.cap, "key", t2.Redacted, keys)
			case view.Table:
				nameable = true
				masked = append(masked, t2.Redacted...)
				cols := make([]string, 0, len(t2.Columns))
				for _, c := range t2.Columns {
					cols = append(cols, c.Name)
				}
				names = append(names, cols...)
				reportUnmatched(t, o.cap, "column", t2.Redacted, cols)
			}
		})
		switch {
		case o.cap.Reveals && len(masked) > 0:
			t.Errorf("sdktest: %s: %s declares Reveals and marks %s Redacted; a reveal exists to show the value, "+
				"and every renderer masks what is marked, for every reader and whatever the grant — return it "+
				"unmarked (the grant is the control), or drop Reveals if this view is meant to be masked",
				RuleRedaction, o.cap.ID, strings.Join(masked, ", "))
		case len(masked) > 0 && !pointed:
			t.Errorf("sdktest: %s: %s masks %s but its view says nowhere to read it; add a pair keyed "+
				"view.RevealKey whose value is the call that returns it (req.Surface().Call(...); a Table carries "+
				"it in a Sections page beside a KeyValue), or, where the mask is permanent, say why with "+
				"sdktest.Skip(sdktest.RuleRedaction, %q, \"...\")",
				RuleRedaction, o.cap.ID, strings.Join(masked, ", "), o.cap.ID)
		case nameable && len(masked) == 0 && !o.cap.Reveals && handlesSecrets(o.cap):
			t.Logf("sdktest: %s: %s %s but marks nothing Redacted. If it shows a credential, mark it Redacted "+
				"and point at where it can be read (a pair keyed view.RevealKey). If what it shows is the secret "+
				"itself, because this is the reveal, declare Reveals. If it shows no secret, say so with "+
				"sdktest.Skip(sdktest.RuleRedaction, %q, \"...\").",
				RuleRedaction, o.cap.ID, secretReason(o.cap), o.cap.ID)
		case nameable && len(masked) == 0 && !o.cap.Reveals && o.cap.Safety == plugin.Read && !handlesSecrets(o.cap):
			if named := credentialNamed(names); len(named) > 0 {
				t.Logf("sdktest: %s: %s is Read, so an agent calls it with no grant, and its answer has %s "+
					"with nothing marked Redacted. If it shows a credential, mark it Redacted and point at where "+
					"it can be read (a pair keyed view.RevealKey); an answer that is the credential itself is not "+
					"a Read — declare NeedsGrant with a Scope, and Reveals. If what it shows is a name or a date "+
					"and not the value, say so with sdktest.Skip(sdktest.RuleRedaction, %q, \"...\").",
					RuleRedaction, o.cap.ID, quotedFields(named), o.cap.ID)
			}
		}
	}
}

// credentialNouns are the words that end the name of a key or a column whose
// value is a credential: `token`, `wrapping-token`, `client secret`.
var credentialNouns = []string{
	"token", "password", "passwd", "passphrase", "secret", "api-key", "apikey", "private-key",
	"secret-key", "access-key",
}

// credentialNamed picks the names that read as a credential: the noun is the
// whole name or its last word, so `secret rotated`, `actual token expiry` and
// `credentials` — about a credential, not holding one — are left alone. A name
// is all there is to go on, so a column that lists the names of Secrets is
// still picked, which is why this is a note and the way out is one line.
func credentialNamed(names []string) []string {
	flatten := strings.NewReplacer(" ", "-", "_", "-", ".", "-")
	var out []string
	for _, n := range names {
		flat := strings.ToLower(flatten.Replace(strings.TrimSpace(n)))
		for _, noun := range credentialNouns {
			if flat == noun || strings.HasSuffix(flat, "-"+noun) {
				out = append(out, n)
				break
			}
		}
	}
	return out
}

func quotedFields(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = fmt.Sprintf("%q", n)
	}
	return format.CountOf(len(names), "field") + " named " + strings.Join(quoted, ", ")
}

func reportUnmatched(t reporter, c plugin.Capability, kind string, redacted, present []string) {
	t.Helper()
	for _, name := range redacted {
		if !slices.Contains(present, name) {
			t.Errorf("sdktest: %s: %s redacts %s %q, which the view does not contain (has: %s); "+
				"the value is printed in full",
				RuleRedaction, c.ID, kind, name, strings.Join(present, ", "))
		}
	}
}

func handlesSecrets(c plugin.Capability) bool {
	if c.NeedsGrant {
		return true
	}
	for _, f := range c.Inputs {
		if f.Type.Sensitive() {
			return true
		}
	}
	return false
}

func secretReason(c plugin.Capability) string {
	if c.NeedsGrant {
		return "needs a grant"
	}
	return "takes a secret input"
}

// --- (f) actions ----------------------------------------------------------

// checkActions holds the declared behaviour Validate cannot see without a run:
// the column or key a capability names — Copy for the TUI's `c`, Primary for
// what a pipe is handed — is one the capability actually returns. Validate
// sees a well-formed name; a name that misses the view is a copy key that
// hints on the footer and never fires, or a pipe that is handed nothing,
// which is exactly the shape a conformance suite exists to catch. So is the
// section a row action names on a page (checkSections), and the lack of one on
// a page of several lists (checkPlainKeys). The rest of the
// declaration — keys, targets, bare, toggles, live, flash — is admitted by
// Validate, which checkDeclaration already runs.
func checkActions(t reporter, seen []observed, cfg config) {
	t.Helper()

	for _, o := range seen {
		c := o.cap
		// Not on a dry run's view: it says what the call would do, and Copy
		// and Primary name a column or a key of what it answers when it
		// does it. A Write or a Destructive capability is only ever seen
		// here dry, so its names are held to a preview they were never
		// about: a destructive dry run answers one line, as the host
		// previews it, and a Primary of the response body failed there; a
		// request's dry run that happened to show the request's body
		// passed, for the wrong body.
		if o.err != nil && o.view == nil || o.dry || cfg.skipped(RuleActions, c.ID) {
			continue
		}
		if page, isPage := o.view.(view.Sections); isPage {
			checkSections(t, c, page)
			checkPlainKeys(t, c, page)
		}
		if o.page {
			continue
		}
		if c.Copy != "" {
			checkNamed(t, c, o.view, "Copy", c.Copy)
		}
		if c.Primary != "" {
			checkNamed(t, c, o.view, "Primary", c.Primary)
		}
	}
}

// checkSections holds each section an action names to the page it is read
// from: a list, carrying every column the action seeds from. A section the
// page left out is no finding — a page rightly drops a list it has nothing
// for, no token or no repository — so the plugin's own tests are what show
// each one present.
func checkSections(t reporter, c plugin.Capability, page view.Sections) {
	t.Helper()

	for _, a := range c.Actions {
		if a.Section == "" {
			continue
		}
		// A key names one list: a host walks, marks and sorts the first section
		// of it, and the second is a list whose rows nothing can act on.
		if n := len(slices.DeleteFunc(slices.Clone(page.Items), func(it view.Section) bool { return it.Key() != a.Section })); n > 1 {
			t.Errorf("sdktest: %s: %s's action %q names section %q, which the page holds %d times; a section key names one list",
				RuleActions, c.ID, a.Key, a.Section, n)
		}
		for _, it := range page.Items {
			if it.Key() != a.Section {
				continue
			}
			if _, isTree := it.View.(view.Tree); a.Source == plugin.ActionNode {
				if !isTree {
					t.Errorf("sdktest: %s: %s's action %q names section %q, which holds a %s; a node action reads a tree",
						RuleActions, c.ID, a.Key, a.Section, view.TypeOf(it.View))
				}
				break
			}
			tbl, isTable := it.View.(view.Table)
			if !isTable {
				t.Errorf("sdktest: %s: %s's action %q names section %q, which holds a %s; a row action reads a table",
					RuleActions, c.ID, a.Key, a.Section, view.TypeOf(it.View))
				break
			}
			for _, column := range slices.Sorted(maps.Values(a.Seed)) {
				if column == plugin.NoColumn || column == plugin.FromPage {
					continue
				}
				if !slices.ContainsFunc(tbl.Columns, func(col view.Column) bool { return strings.EqualFold(col.Name, column) }) {
					t.Errorf("sdktest: %s: %s's action %q reads section %q, which has no column %q",
						RuleActions, c.ID, a.Key, a.Section, column)
				}
			}
			break
		}
	}
}

// checkPlainKeys holds a key on a row or a node that names no section to a page
// with one list for it. On a page of several the host reads none, since which of
// them its columns are would be a guess that takes one list's record off another's
// row, so the key is offered nowhere on the page and refused where it is pressed.
//
// Not where the same key is bound on a section too: the plain one is then for the
// list shown bare, which is another answer (plugin.Action.Section). And only where a
// list of the page itself could have been named, which a list nested in a page of its
// own cannot.
func checkPlainKeys(t reporter, c plugin.Capability, page view.Sections) {
	t.Helper()

	for _, a := range c.Actions {
		if a.Section != "" || !onALine(a) || slices.ContainsFunc(c.Actions, func(b plugin.Action) bool {
			return b.Key == a.Key && b.Source == a.Source && b.Section != ""
		}) {
			continue
		}
		reads, lists := view.TypeOf(view.Table{}), "tables"
		if a.Source == plugin.ActionNode {
			reads, lists = view.TypeOf(view.Tree{}), "trees"
		}
		several := 0
		walkViews(page, func(v view.View) {
			if view.TypeOf(v) == reads {
				several++
			}
		})
		var named []string
		for _, it := range page.Items {
			if view.TypeOf(it.View) == reads {
				named = append(named, it.Key())
			}
		}
		if several > 1 && len(named) > 0 {
			t.Errorf("sdktest: %s: %s's action %q names no section, and its page holds several %s (%s), so the key answers on "+
				"none of them; bind it with the Section it reads, beside this one if that list is also an answer of its own",
				RuleActions, c.ID, a.Key, lists, strings.Join(named, ", "))
		}
	}
}

// checkNamed holds one declared name to the view it should find itself in.
//
// A Primary the view marks Redacted is an error as well: it is the whole
// answer a pipe is handed, and the mask is what the pipe would get.
func checkNamed(t reporter, c plugin.Capability, v view.View, what, name string) {
	t.Helper()

	switch v := v.(type) {
	case view.Table:
		names := make([]string, 0, len(v.Columns))
		for _, col := range v.Columns {
			names = append(names, col.Name)
		}
		if !slices.Contains(names, name) {
			t.Errorf("sdktest: %s: %s declares %s %q, and its table has no such column (columns: %s)",
				RuleActions, c.ID, what, name, strings.Join(names, ", "))
		} else if what == "Primary" && v.IsRedacted(name) {
			t.Errorf("sdktest: %s: %s declares Primary %q, and its table marks that column Redacted; "+
				"the value a pipe is handed would be the mask", RuleActions, c.ID, name)
		}
	case view.KeyValue:
		found := false
		for _, pair := range v.Pairs {
			found = found || pair.Key == name
		}
		if !found {
			t.Errorf("sdktest: %s: %s declares %s %q, and its pairs carry no such key", RuleActions, c.ID, what, name)
		} else if what == "Primary" && v.IsRedacted(name) {
			t.Errorf("sdktest: %s: %s declares Primary %q, and its view marks that key Redacted; "+
				"the value a pipe is handed would be the mask", RuleActions, c.ID, name)
		}
	default:
		t.Errorf("sdktest: %s: %s declares %s %q, but returns a %s; it names a Table's column or a KeyValue's key",
			RuleActions, c.ID, what, name, view.TypeOf(v))
	}
}

// --- (g) spelling ---------------------------------------------------------

// checkSpelling holds what a plugin declares to spell nothing for one
// surface: no flag, and no `rta …` command line — none in a code span, and
// none naming one of its capabilities or its namespace wherever it stands
// (spelling.Speller.Find).
//
// What a capability declares is shown on every surface at once — `rta
// explain` and --help, the TUI's form and its footer, an agent's tool list —
// and has no surface to ask which one is reading. An agent told "raise
// --limit" has a schema with a limit argument and no flags at all, and the
// TUI a box: the hint sends both looking for something that is not there. So
// it names an input as `limit` and a capability by its ID, and text worded
// at run time asks the request's surface (plugin.Surface) instead.
//
// A HumanOnly capability is read at a terminal alone, and may name one of
// rta's own commands, which no capability is behind: `rta doctor` has no
// other spelling. Not a built-in's, `rta net dns` in a code span, though the
// speller knows only this plugin's capabilities: the TUI reads the same text
// and names net.dns its own way.
//
// An error, not a log line: every official plugin carried this rule as a copy
// of rta's own test before it was exported, and each of those copies was
// written after hints had gone out naming flags to agents. A text that must
// spell a flag — one quoting another program the speller mistakes for rta's —
// is waived with Skip, and the reason is printed on every run.
func checkSpelling(t reporter, p plugin.Plugin, cfg config) {
	t.Helper()

	sp := spelling.ForPlugin(p)
	for _, d := range spelling.Declared(p) {
		if cfg.skipped(RuleSpelling, d.ID) {
			continue
		}
		for _, hit := range sp.Find(d.Text, d.TerminalOnly) {
			t.Errorf("sdktest: %s: %s %s spells what only a terminal can act on: …%s…; name an input as "+
				"`limit` and a capability by its ID, or word the text at run time through req.Surface()",
				RuleSpelling, d.ID, d.Where, hit)
		}
	}
}

// checkSyntax reports a word that names no language, which the host drops without
// saying so: the text is drawn plain, and nothing tells the author why.
func checkSyntax(t reporter, c plugin.Capability, where, syntax string) {
	if syntax == "" || view.SyntaxOK(syntax) {
		return
	}
	t.Errorf("sdktest: %s: %s declares the syntax %q for %s, which the host drops; "+
		"a syntax is one word in lower case, the one a fenced code block is labelled with, such as \"json\" or \"yaml\"",
		RuleViews, c.ID, syntax, where)
}
