package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Folding the sections of a result page: which start folded, what the keys and the
// mouse do to them, and what the rest of the page does with one that is folded.

// graded is a list of n rows, "<name>1" to "<name>n", each saying says.
func graded(name string, n int, says string) view.Table {
	t := view.Table{Columns: []view.Column{{Name: "name", Role: view.RoleTitle}, {Name: "state", Kind: view.KindStatus}, {Name: "temp"}}, Total: n}
	for i := range n {
		t.Rows = append(t.Rows, []string{fmt.Sprintf("%s%d", name, i+1), says, fmt.Sprintf("%d C", 40+i)})
	}
	return t
}

// saying is t with row i, counted from 1, saying says.
func saying(t view.Table, i int, says string) view.Table {
	t.Rows = slices.Clone(t.Rows)
	t.Rows[i-1] = slices.Clone(t.Rows[i-1])
	t.Rows[i-1][1] = says
	return t
}

// declaring is t with row i, counted from 1, saying says and graded grade.
func declaring(t view.Table, i int, says string, grade view.Grade) view.Table {
	t = saying(t, i, says)
	t.Values = append(slices.Clone(t.Values), make([][]string, len(t.Rows)-len(t.Values))...)
	t.Values[i-1] = make([]string, len(t.Columns))
	t.Values[i-1][1] = string(grade)
	return t
}

// machinePage is a machine's page: what sums it up, a long list with nothing to
// report, one with something wrong in it, a second quiet one, and a note.
func machinePage() view.Sections {
	return view.Sections{Items: []view.Section{
		{ID: "summary", Title: "Summary", View: view.KeyValue{Pairs: []view.Pair{{Key: "status", Value: "ok"}, {Key: "host", Value: "laptop"}}}},
		{ID: "sensors", Title: "Sensors", View: graded("core", 21, "ok")},
		{ID: "disks", Title: "Disks", View: saying(graded("disk", 3, "ok"), 2, "failed")},
		{ID: "services", Title: "Services", View: graded("svc", 12, "ok")},
		{ID: "note", Title: "Note", View: view.Text{Body: "read\nme"}},
	}}
}

// machineRegistry declares demo.machine, whose x removes a sensor and whose o opens a
// disk, demo.other, and what they open.
func machineRegistry(t *testing.T, removed *[]string) *registry.Registry {
	t.Helper()
	reg := registry.New()
	page := func(context.Context, plugin.Request) (view.View, error) { return machinePage(), nil }
	name := []plugin.Field{{Name: "name", Type: plugin.String, Positional: true, Required: true, Help: "n"}}
	err := reg.Register(plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{
		{ID: "demo.machine", Summary: "machine", Safety: plugin.Read, Idempotent: true, Run: page,
			Inputs: []plugin.Field{{Name: "all", Type: plugin.Bool, Help: "a"}},
			Actions: []plugin.Action{
				{Key: "x", Label: "remove", Target: "demo.rm", Source: plugin.ActionRow, Section: "sensors"},
				{Key: "o", Label: "open", Target: "demo.show", Source: plugin.ActionRow, Bare: true, Section: "disks"},
			}},
		{ID: "demo.other", Summary: "other", Safety: plugin.Read, Idempotent: true, Run: page},
		{ID: "demo.show", Summary: "show", Safety: plugin.Read, Idempotent: true, Inputs: name,
			Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "shown"}, nil }},
		{ID: "demo.rm", Summary: "remove", Safety: plugin.Write, Idempotent: true, Inputs: name,
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				*removed = append(*removed, req.String("name"))
				return view.Text{Body: "removed"}, nil
			}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func machineOn(t *testing.T, page view.View, w, h int) Model {
	t.Helper()
	return openedAt(t, machineRegistry(t, &[]string{}), "demo.machine", page, w, h)
}

// foldedHeadings are the headings of the page drawn folded, without their rule.
func foldedHeadings(m Model) []string {
	var out []string
	for _, line := range strings.Split(plain(m.viewport.GetContent()), "\n") {
		if text, _, _ := strings.Cut(line, " ─"); strings.HasPrefix(text, "+ ") || strings.HasPrefix(text, "▸ ") && strings.ToUpper(text[:8]) == text[:8] {
			out = append(out, strings.TrimSpace(text))
		}
	}
	return out
}

func holds(t *testing.T, m Model, when string, words ...string) {
	t.Helper()
	page := plain(m.viewport.GetContent())
	for _, w := range words {
		if !strings.Contains(page, w) {
			t.Errorf("%s the page does not hold %q:\n%s", when, w, page)
		}
	}
}

func holdsNone(t *testing.T, m Model, when string, words ...string) {
	t.Helper()
	page := plain(m.viewport.GetContent())
	for _, w := range words {
		if strings.Contains(page, w) {
			t.Errorf("%s the page holds %q:\n%s", when, w, page)
		}
	}
}

// onHeadingOf fails t unless the cursor of m is on the heading of section, drawn there
// and named by the line above the answer.
func onHeadingOf(t *testing.T, m Model, section, says string) {
	t.Helper()
	at, ok := m.cursorIn(m.result.view)
	if !ok || !at.heading || at.section != section {
		t.Fatalf("the cursor is on %s row %d (heading %v), want the heading of %s:\n%s", at.section, at.row, at.heading, section, plain(m.resultView()))
	}
	mark := "▾ "
	if m.result.folded(at.at) {
		mark = "▸ "
	}
	holds(t, m, "on the heading of "+section, mark+strings.ToUpper(at.title))
	if meta := plain(m.resultMeta()); !strings.Contains(meta, says) {
		t.Errorf("the line above the page says %q, want %q", meta, says)
	}
	rowOnPane(t, m, "on the heading of "+section+",")
}

func TestAPageOpensOnWhatIsNotFine(t *testing.T) {
	m := machineOn(t, machinePage(), 80, 24)
	want := []string{"+ SENSORS · 21 rows · all ok", "+ SERVICES · 12 rows · all ok"}
	if got := foldedHeadings(m); !slices.Equal(got, want) {
		t.Errorf("folded are %q, want %q:\n%s", got, want, plain(m.resultView()))
	}
	holds(t, m, "opened", "laptop", "disk2", "failed", "read")
	holdsNone(t, m, "opened", "core1", "svc1")
	standsOn(t, m, "disks", 0, "disk1")
	atItsTop(t, m, "opened,")
	if meta := plain(m.resultMeta()); !strings.Contains(meta, "Disks 1/3") {
		t.Errorf("the line above the page says %q, want the row the cursor is on counted in its list", meta)
	}
}

// The rule, a list at a time: what each differs in from one that starts folded.
func TestOnlyAListThatIsFineToItsLastRowStartsFolded(t *testing.T) {
	quiet := graded("core", 21, "ok")
	masked := graded("core", 21, "ok")
	masked.Redacted = []string{"state"}
	usage := graded("core", 21, "ok")
	usage.Columns = append(slices.Clone(usage.Columns), view.Column{Name: "used", Kind: view.KindUsage})
	usage.Rows = slices.Clone(usage.Rows)
	for i := range usage.Rows {
		usage.Rows[i] = append(slices.Clone(usage.Rows[i]), "12%")
	}
	full := usage
	full.Rows = slices.Clone(usage.Rows)
	full.Rows[20] = []string{"core21", "ok", "60 C", "97%"}
	part, warned, advised := quiet, quiet, quiet
	part.Total = 400
	warned.Warnings = []view.Error{{Code: "x.partial", Message: "one sensor was not read"}}
	advised.Warnings = []view.Error{{Code: "x.old", Message: "read an hour ago", Advisory: true}}
	ungraded := quiet
	ungraded.Columns = []view.Column{{Name: "name"}, {Name: "state"}, {Name: "temp"}}

	jobsDone := graded("job", 21, "success")
	for i := range jobsDone.Rows {
		jobsDone = declaring(jobsDone, i+1, "success", "ok")
	}

	short := graded("core", 21, "ok")
	short.Rows[20] = []string{"core21"}

	filling := usage
	filling.Rows = slices.Clone(usage.Rows)
	filling.Rows[20] = []string{"core21", "ok", "60 C", "85%"}
	unread := usage
	unread.Rows = slices.Clone(usage.Rows)
	unread.Rows[20] = []string{"core21", "ok", "60 C", "not read"}

	facts := view.Section{ID: "summary", Title: "Summary", View: factsOf(2)}
	jobs := view.Section{ID: "jobs", Title: "Jobs", View: graded("job", 2, "running")}
	gpus := view.Section{ID: "gpus", Title: "GPUs", View: graded("gpu", 9, "ok")}
	none := view.Section{ID: "none", Title: "Locks", View: view.Table{Columns: jobs.View.(view.Table).Columns, Empty: "no locks"}}
	unanswered := view.Section{ID: "none", Title: "Locks", View: view.Table{Warnings: []view.Error{{Code: "x.locks", Message: "the locks were not read"}}}}
	inner := view.Section{ID: "inner", Title: "Inner", View: view.Sections{Items: []view.Section{jobs}}}
	others := []view.Section{facts, jobs}
	for name, tc := range map[string]struct {
		list   view.View
		beside []view.Section
		folded bool
	}{
		"every row ok":                                  {quiet, others, true},
		"in capitals":                                   {graded("core", 21, "OK"), others, true},
		"as many rows as are worth a fold":              {graded("core", 8, "ok"), others, true},
		"and room to spare in every disk":               {usage, others, true},
		"one row fewer":                                 {graded("core", 7, "ok"), others, false},
		"one failed":                                    {saying(quiet, 21, "failed"), others, false},
		"one to look at":                                {saying(quiet, 21, "degraded"), others, false},
		"one done with":                                 {saying(quiet, 21, "disabled"), others, false},
		"one in a word nobody grades":                   {saying(quiet, 21, "purple"), others, false},
		"one that is only running":                      {saying(quiet, 21, "running"), others, false},
		"one that says nothing":                         {saying(quiet, 21, "—"), others, false},
		"one drawn green for being switched on":         {saying(quiet, 21, "active"), others, false},
		"ok, and what is not":                           {saying(quiet, 21, "ok — 3 of 5 replicas missing"), others, false},
		"ok, and what is not, in brackets":              {saying(quiet, 21, "ok (2 of 3)"), others, false},
		"up, and unhealthy":                             {saying(quiet, 21, "Up 2 days (unhealthy)"), others, false},
		"what a call may do and not how it is":          {graded("grant", 21, "read"), others, false},
		"every row declared ok":                         {jobsDone, others, true},
		"a word nobody declared ok":                     {graded("job", 21, "success"), others, false},
		"one ok declared a warning":                     {declaring(quiet, 21, "ok", "warn"), others, false},
		"one ok declared nothing to grade":              {declaring(quiet, 21, "ok", view.GradePlain), others, false},
		"a row with fewer cells than there are columns": {short, others, false},
		"declared ok, and what is not":                  {declaring(quiet, 21, "ok — 3 of 5 replicas missing", "ok"), others, false},
		"declared ok, and what is not, in brackets":     {declaring(quiet, 21, "Up 2 days (unhealthy)", "ok"), others, false},
		"a disk that is full":                           {full, others, false},
		"a disk that is filling":                        {filling, others, false},
		"a disk nobody could read":                      {unread, others, false},
		"no status at all":                              {ungraded, others, false},
		"a status that is masked":                       {masked, others, false},
		"the start of a longer list":                    {part, others, false},
		"a warning under it":                            {warned, others, false},
		"advice under it":                               {advised, others, false},
		"nothing else on the page":                      {quiet, nil, false},
		"nothing else to read":                          {quiet, []view.Section{gpus}, false},
		"facts beside two that are fine":                {quiet, []view.Section{gpus, facts}, true},
		"nothing beside two but an empty list":          {quiet, []view.Section{gpus, none}, false},
		"nothing beside two but an empty note":          {quiet, []view.Section{gpus, {ID: "text", Title: "Text", View: view.Text{Body: "\n"}}}, false},
		"nothing beside two but facts of none":          {quiet, []view.Section{gpus, {ID: "kv", Title: "KV", View: factsOf(0)}}, false},
		"nothing beside two but an empty tree":          {quiet, []view.Section{gpus, {ID: "tree", Title: "Tree", View: view.Tree{Empty: "no folders"}}}, false},
		"nothing beside two but an empty chart":         {quiet, []view.Section{gpus, {ID: "chart", Title: "Chart", View: view.Chart{Kind: view.ChartLine}}}, false},
		"nothing beside two but an empty page":          {quiet, []view.Section{gpus, {ID: "more", Title: "More", View: view.Sections{Items: []view.Section{none}}}}, false},
		"a page of facts beside two that are fine":      {quiet, []view.Section{gpus, {ID: "more", Title: "More", View: view.Sections{Items: []view.Section{facts}}}}, true},
		"what was not read beside two that are fine":    {quiet, []view.Section{gpus, unanswered}, true},
		"the only list, under facts":                    {quiet, []view.Section{facts}, false},
		"the only list with a row in it":                {quiet, []view.Section{facts, none}, false},
		"the only list but for one further down":        {quiet, []view.Section{facts, inner}, false},
		"facts":                                         {factsOf(30), others, false},
	} {
		t.Run(name, func(t *testing.T) {
			page := view.Sections{Items: append([]view.Section{{ID: "list", Title: "List", View: tc.list}}, tc.beside...)}
			m := machineOn(t, page, 100, 40)
			if got := len(foldedHeadings(m)) > 0; got != tc.folded {
				t.Errorf("starts folded %v, want %v:\n%s", got, tc.folded, plain(m.viewport.GetContent()))
			}
		})
	}
}

// A folded heading has the colour of the grade declared for its worst row and says what
// that row says.
func TestAFoldedHeadingSaysTheTextOfARowGradedAsDeclared(t *testing.T) {
	quiet := graded("job", 9, "ok")
	for name, tc := range map[string]struct {
		list  view.Table
		state string
		grade view.Grade
	}{
		"a declared warning":  {declaring(quiet, 4, "action required", "warn"), "● job4 action required", view.GradeWarn},
		"a declared failure":  {declaring(quiet, 4, "timed out", "fail"), "● job4 timed out", view.GradeFail},
		"a failure let be":    {declaring(quiet, 4, "failed", "info"), "", ""},
		"every row but by ok": {declaring(quiet, 4, "success", "ok"), "all ok", view.GradeOK},
	} {
		if f := foldedSaid(tc.list); f.State != tc.state || f.Grade != tc.grade {
			t.Errorf("%s: the heading says %q graded %v, want %q graded %v", name, f.State, f.Grade, tc.state, tc.grade)
		}
	}
}

// A page of one list is opened for it, whatever its facts say and however fine its rows
// read; beside another list it is one of the parts of the page, and gives way.
func TestTheOnlyListOfAPageStaysOpen(t *testing.T) {
	facts := view.Section{ID: "summary", Title: "Summary", View: pairsOf("reached", "no", "note", "stopped after 12 hops")}
	route := view.Section{ID: "route", Title: "Route", View: graded("hop", 12, "ok")}
	jobs := view.Section{ID: "jobs", Title: "Jobs", View: graded("job", 2, "running")}

	m := machineOn(t, view.Sections{Items: []view.Section{facts, route}}, 80, 24)
	holds(t, m, "with one list", "hop1", "hop12")
	standsOn(t, m, "route", 0, "hop1")

	m = machineOn(t, view.Sections{Items: []view.Section{facts, route, jobs}}, 80, 24)
	if got := foldedHeadings(m); !slices.Equal(got, []string{"+ ROUTE · 12 rows · all ok"}) {
		t.Errorf("with two lists folded are %q", got)
	}
	standsOn(t, m, "jobs", 0, "job1")
}

// Pages as their plugins write them, each opened for a list whose words are drawn green
// and say nothing of how it is: a to-do not done yet, a line of a file that is not
// commented out, a node that takes no new work and one that is running out of memory.
func TestAListInWordsThatAreNoVerdictStaysOpen(t *testing.T) {
	list := func(status int, columns []string, rows ...[]string) view.Table {
		tbl := view.Table{Total: len(rows), Rows: rows}
		for i, name := range columns {
			c := view.Column{Name: name}
			if i == status {
				c.Kind = view.KindStatus
			}
			tbl.Columns = append(tbl.Columns, c)
		}
		return tbl
	}
	var steps, hosts, nodes [][]string
	for i := range 10 {
		steps = append(steps, []string{fmt.Sprint(i + 2), "open", fmt.Sprintf("step-%d", i+1)})
		hosts = append(hosts, []string{fmt.Sprint(i + 1), "active", fmt.Sprintf("192.0.2.%d", i+1), fmt.Sprintf("host-%d", i+1)})
		nodes = append(nodes, []string{fmt.Sprintf("node-%d", i+1), "Ready", "", "v1.35.1"})
	}
	nodes[4][1], nodes[7][2] = "Ready,SchedulingDisabled", "DiskPressure, MemoryPressure"
	beside := view.Section{ID: "beside", Title: "Beside", View: graded("job", 2, "running")}
	for name, tc := range map[string]struct {
		facts view.KeyValue
		list  view.Table
		row   string
	}{
		"the sub-notes of a to-do":  {pairsOf("status", "open", "sub-notes", "0 of 10 done"), list(1, []string{"ID", "Status", "Sub-note"}, steps...), "step-1"},
		"the hosts file":            {pairsOf("status", "ok", "dns", "192.0.2.53"), list(1, []string{"Line", "Status", "Address", "Names"}, hosts...), "host-1"},
		"the nodes of a cluster":    {pairsOf("status", "warn — 1 node under pressure"), list(1, []string{"node", "status", "pressure", "version"}, nodes...), "node-5"},
		"the containers of a stack": {pairsOf("status", "ok"), graded("web", 9, "Up 2 days (unhealthy)"), "web1"},
	} {
		page := view.Sections{Items: []view.Section{{ID: "facts", Title: "Facts", View: tc.facts}, {ID: "list", Title: "List", View: tc.list}, beside}}
		m := machineOn(t, page, 80, 24)
		if got := *m.result.folds; len(got) > 0 {
			t.Errorf("%s: folded are %v", name, got)
		}
		holds(t, m, name+" opened,", tc.row)
	}
}

func TestZFoldsTheSectionOfTheCursorAndOpensItAgain(t *testing.T) {
	m := send(t, machineOn(t, machinePage(), 100, 40), "down")
	standsOn(t, m, "disks", 0, "disk2")
	m = send(t, m, "z")
	onHeadingOf(t, m, "disks", "Disks folded")
	holds(t, m, "folded", "▸ DISKS · 3 rows · ● disk2 failed")
	holdsNone(t, m, "folded", "disk1")
	m = send(t, m, "z")
	standsOn(t, m, "disks", 0, "disk2")
	holds(t, m, "opened again", "disk1", "disk3")

	// On a heading, enter and space are the same key: there is no row to open.
	for _, key := range []string{"enter", "space"} {
		m = send(t, m, "z")
		m = send(t, m, key)
		standsOn(t, m, "disks", 0, "disk2")
		if m.inspecting() {
			t.Errorf("%s on a heading opened a record", key)
		}
	}
}

func TestZFoldsEverySectionAndOpensThemAll(t *testing.T) {
	m := send(t, machineOn(t, machinePage(), 100, 40), "Z")
	want := []string{"+ SUMMARY · 2 fields · ok", "+ SENSORS · 21 rows · all ok", "▸ DISKS · 3 rows · ● disk2 failed", "+ SERVICES · 12 rows · all ok", "+ NOTE · 2 lines"}
	if got := foldedHeadings(m); !slices.Equal(got, want) {
		t.Errorf("folded are %q, want %q", got, want)
	}
	if m.flash != "folded 5 sections" {
		t.Errorf("Z says %q", m.flash)
	}
	onHeadingOf(t, m, "disks", "Disks folded")
	m = send(t, m, "Z")
	if got := foldedHeadings(m); len(got) > 0 || m.flash != "unfolded 5 sections" {
		t.Errorf("pressed again, folded are %q and it says %q", got, m.flash)
	}
	standsOn(t, m, "disks", 0, "disk1")
	// Nothing is left of it: the headings are no stops on the way down the rows.
	if got := send(t, m, "home"); got.row != 0 {
		t.Errorf("home is place %d", got.row)
	} else {
		standsOn(t, got, "sensors", 0, "core1")
	}
}

// The cursor of a page nobody has moved in is on the first row of its first list, which
// can be anywhere below the pane, and of one turned by its pager it can be anywhere
// above it: z folds what is read and nothing out of sight.
func TestZWithTheCursorOffThePaneFoldsWhatIsAtItsTop(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "host", Title: "Host", View: factsOf(12)},
		{ID: "cpu", Title: "CPU", View: factsOf(40)},
		{ID: "storage", Title: "Storage", View: graded("disk", 2, "ok")},
		{ID: "log", Title: "Log", View: view.Text{Body: strings.Repeat("read me\n", 60)}},
	}}
	opened := machineOn(t, page, 80, 24)
	if opened.rowShown() {
		t.Fatal("the cursor is on the pane, so this proves nothing")
	}
	m := send(t, opened, "z")
	if got := foldedHeadings(m); !slices.Equal(got, []string{"▸ HOST · 12 fields"}) {
		t.Errorf("on a page just opened z folds %q", got)
	}
	onHeadingOf(t, m, "host", "Host folded")
	atItsTop(t, m, "with its first section folded,")
	m = send(t, m, "z")
	onHeadingOf(t, m, "host", "Host open")
	atItsTop(t, m, "with it open again,")

	// Turned to the middle of a section, whose heading is above the pane, to the blank line
	// over the next, and to that one's heading.
	heading := func(m Model, title string) int {
		for i, l := range strings.Split(plain(m.viewport.GetContent()), "\n") {
			if strings.HasPrefix(l, title+" ") {
				return i
			}
		}
		t.Fatalf("no heading %s", title)
		return 0
	}
	cpu, log := heading(opened, "CPU"), heading(opened, "LOG")
	for at, want := range map[int]string{
		cpu - 2: "host", cpu - 1: "cpu", cpu: "cpu", cpu + 9: "cpu",
		log + 1: "log", log + 20: "log",
	} {
		turned := opened
		turned.viewport.SetYOffset(at)
		if turned.rowShown() || turned.viewport.YOffset() != at {
			t.Fatalf("the pane is at line %d with the cursor on it %v, so this proves nothing", turned.viewport.YOffset(), turned.rowShown())
		}
		got, _ := turned.pageFoldKeys("z")
		if on, _ := got.onHeading(); on.section != want || !got.result.folded(on.at) {
			t.Errorf("with the pane at line %d z folds %q, want %q: folded are %q", at, on.section, want, foldedHeadings(got))
		}
		rowOnPane(t, got, fmt.Sprintf("folded from line %d,", at))
	}

	// A page with no list on it has no cursor, and folds as well.
	prose := view.Sections{Items: []view.Section{{ID: "gone", Title: "Gone"}, page.Items[0], page.Items[3]}}
	m = send(t, machineOn(t, prose, 80, 24), "z")
	onHeadingOf(t, m, "host", "Host folded")
}

// Pressed twice Z undoes itself, for the pane as for the sections.
func TestZTwiceLeavesAPageWhereItWasRead(t *testing.T) {
	page := machinePage()
	page.Items[0].View = factsOf(40)
	m := machineOn(t, page, 80, 24)
	if m.rowShown() {
		t.Fatal("the cursor is on the pane, so this proves nothing")
	}
	twice := send(t, send(t, m, "Z"), "Z")
	atItsTop(t, twice, "folded and opened again,")
	standsOn(t, twice, "disks", 0, "disk1")

	twice = send(t, send(t, send(t, m, "down"), "Z"), "Z")
	standsOn(t, twice, "disks", 0, "disk2")
	rowOnPane(t, twice, "folded and opened again from a row,")
}

// A section with no row in it is opened from its heading and folded from it again: the
// cursor stays where the key was pressed.
func TestASectionWithNoRowsIsFoldedFromWhereItWasOpened(t *testing.T) {
	m := send(t, send(t, machineOn(t, machinePage(), 100, 40), "Z"), "home")
	onHeadingOf(t, m, "summary", "Summary folded")
	m = send(t, m, "enter")
	onHeadingOf(t, m, "summary", "Summary open")
	holds(t, m, "opened", "laptop")
	m = send(t, m, "enter")
	onHeadingOf(t, m, "summary", "Summary folded")
	holdsNone(t, m, "folded again", "laptop")
}

func TestTheBarOfAPageOffersItsFolds(t *testing.T) {
	entry := func(m Model, key string) string {
		for _, it := range m.footerItems(modeResult) {
			if slices.Contains(it.keys, key) {
				return it.label
			}
		}
		return ""
	}
	m := machineOn(t, machinePage(), 100, 40)
	if entry(m, "z") != "fold" || entry(m, "Z") != "fold all" || entry(m, "space") != "inspect" {
		t.Errorf("on a row z is %q, Z %q and space %q", entry(m, "z"), entry(m, "Z"), entry(m, "space"))
	}
	m = send(t, m, "up")
	onHeadingOf(t, m, "sensors", "Sensors folded")
	if entry(m, "enter") != "unfold" || entry(m, "space") != "unfold" {
		t.Errorf("on a folded heading enter is %q and space %q", entry(m, "enter"), entry(m, "space"))
	}
	if entry(m, "x") != "" {
		t.Error("the bar offers a row's key on a heading")
	}
	if entry(send(t, send(t, send(t, m, "Z"), "home"), "enter"), "enter") != "fold" {
		t.Error("enter on the heading of a section opened from it is not to fold it")
	}

	for name, v := range map[string]view.View{
		"a list":                graded("core", 21, "ok"),
		"a page of one section": view.Sections{Items: machinePage().Items[1:2]},
	} {
		alone := machineOn(t, v, 100, 40)
		if entry(alone, "z") != "" || entry(alone, "Z") != "" {
			t.Errorf("%s offers to fold", name)
		}
		if after := send(t, send(t, alone, "z"), "Z"); after.flash != "" || len(foldedHeadings(after)) > 0 {
			t.Errorf("%s folds, and says %q", name, after.flash)
		}
	}
}

func TestAClickOnAHeadingFoldsItsSection(t *testing.T) {
	m := machineOn(t, machinePage(), 100, 40)
	line := func(m Model, title string) int {
		for i, l := range screenLines(m) {
			if strings.Contains(l, title+" ") && strings.Contains(l, "─") {
				return i
			}
		}
		t.Fatalf("no heading %s:\n%s", title, plain(m.View().Content))
		return 0
	}
	at := line(m, "SENSORS")
	m = clickAt(t, m, 4, at)
	standsOn(t, m, "sensors", 0, "core1")
	if line(m, "SENSORS") != at {
		t.Errorf("the heading went from line %d to %d under the pointer", at, line(m, "SENSORS"))
	}
	m = clickAt(t, m, 4, at)
	onHeadingOf(t, m, "sensors", "Sensors folded")
	if line(m, "SENSORS") != at {
		t.Errorf("the heading went from line %d to %d under the pointer", at, line(m, "SENSORS"))
	}
	// One that was never a place for the cursor, and one further down the page.
	m = clickAt(t, m, 4, line(m, "SUMMARY"))
	onHeadingOf(t, m, "summary", "Summary folded")
	m = clickAt(t, m, 4, line(m, "NOTE"))
	onHeadingOf(t, m, "note", "Note folded")

	// On a pane that is scrolled, where the names of a list's columns are kept over its
	// rows and are no heading.
	long := send(t, send(t, machineOn(t, machinePage(), 80, 24), "home"), "enter")
	for range 18 {
		long = send(t, long, "down")
	}
	names := lineWith(t, long, 0, "NAME")
	if long.viewport.YOffset() == 0 || names != 1 {
		t.Fatalf("the list is not scrolled past its first rows:\n%s", plain(long.View().Content))
	}
	if got := clickAt(t, long, 4, names); got.result.folded(1) {
		t.Error("a click on the names of the columns folded the list")
	}
	long = send(t, long, "end")
	opened := clickAt(t, long, 4, line(long, "SERVICES"))
	standsOn(t, opened, "services", 0, "svc1")
	if opened.viewport.YOffset() != long.viewport.YOffset() {
		t.Errorf("the pane went from line %d to %d under the pointer", long.viewport.YOffset(), opened.viewport.YOffset())
	}
	onHeadingOf(t, clickAt(t, long, 4, line(long, "NOTE")), "note", "Note folded")
}

// Down the page and up it, every place is a row that is drawn or the heading of a
// folded section, and the line above the page counts it.
func TestTheCursorNeverRestsInAFoldedSection(t *testing.T) {
	m := send(t, machineOn(t, machinePage(), 80, 24), "home")
	var places []string
	for range 40 {
		at, ok := m.cursorIn(m.result.view)
		if !ok {
			t.Fatal("the page has no cursor")
		}
		place, drawn := at.section, "▸ "+strings.ToUpper(at.section)
		if !at.heading {
			place = at.table.Rows[at.row][0]
			drawn = "▸ " + place
			if meta := plain(m.resultMeta()); !strings.Contains(meta, fmt.Sprintf("%s %d/%d", at.title, at.row+1, len(at.table.Rows))) {
				t.Errorf("on %s the line above the page says %q", place, meta)
			}
		}
		holds(t, m, "on "+place, drawn)
		rowOnPane(t, m, "on "+place+",")
		if len(places) > 0 && places[len(places)-1] == place {
			break
		}
		places = append(places, place)
		m = send(t, m, "down")
	}
	if want := []string{"sensors", "disk1", "disk2", "disk3", "services"}; !slices.Equal(places, want) {
		t.Errorf("the cursor goes through %q, want %q", places, want)
	}
	for range 10 {
		m = send(t, m, "up")
	}
	onHeadingOf(t, m, "sensors", "Sensors folded")
}

// A row's key has no row to act on there, and does nothing to one nobody sees.
func TestARowsKeyOnAFoldedSectionActsOnNoRow(t *testing.T) {
	var removed []string
	m := openedAt(t, machineRegistry(t, &removed), "demo.machine", machinePage(), 100, 40)
	m = quietly(t, send(t, m, "home"), pressFor("x"))
	if len(removed) > 0 || m.mode != modeResult || !strings.Contains(m.flash, "heading of Sensors") || !strings.Contains(m.flash, "enter unfolds it") {
		t.Errorf("x on a folded section removed %q and said %q", removed, m.flash)
	}
	m = quietly(t, m, pressFor("o"))
	if !strings.Contains(m.flash, "acts on a row of Disks") {
		t.Errorf("another list's key says %q", m.flash)
	}
	m = send(t, m, "enter")
	if form, _ := m.Update(pressFor("x")); form.(Model).mode == modeResult {
		t.Errorf("x on a row of the open section opened nothing: %q", form.(Model).flash)
	}
}

func TestARefreshKeepsWhatAPersonFoldedAndOpened(t *testing.T) {
	m := send(t, machineOn(t, machinePage(), 100, 40), "z")                                // disks, folded by hand
	m = send(t, send(t, m, "up"), "enter")                                                 // sensors, opened by hand
	m = send(t, m, "down")                                                                 // and walked in
	want := []string{"+ DISKS · 3 rows · ● disk2 failed", "+ SERVICES · 12 rows · all ok"} // the rule's
	for name, after := range map[string]func(Model) Model{
		"a refresh":     func(m Model) Model { return answer(t, m, "demo.machine", machinePage()) },
		"W":             func(m Model) Model { return send(t, m, "W") },
		"another width": func(m Model) Model { return sent(t, m, tea.WindowSizeMsg{Width: 80, Height: 24}) },
		"a page opened from it": func(m Model) Model {
			return answer(t, answer(t, m, "demo.show", view.Text{Body: "shown"}), "demo.machine", machinePage())
		},
	} {
		got := after(m)
		if folded := foldedHeadings(got); !slices.Equal(folded, want) {
			t.Errorf("after %s folded are %q, want %q", name, folded, want)
		}
		standsOn(t, got, "sensors", 0, "core2")
	}

	// What the page holds changes under a fold, and the heading says what.
	page := machinePage()
	page.Items[2].View = saying(graded("disk", 4, "ok"), 4, "degraded")
	holds(t, answer(t, m, "demo.machine", page), "refreshed", "+ DISKS · 4 rows · ● disk4 degraded")

	other := answer(t, m, "demo.other", machinePage())
	if got, want := foldedHeadings(other), foldedHeadings(machineOn(t, machinePage(), 100, 40)); !slices.Equal(got, want) {
		t.Errorf("another answer opens with %q folded, want the rule's %q", got, want)
	}
}

// The rule folds what has nothing to report when a page opens, and after that only
// opens: what went wrong is shown at the next refresh, and nothing folds under a
// reader.
func TestARefreshOpensWhatWentWrongAndFoldsNothing(t *testing.T) {
	wrong := machinePage()
	wrong.Items[1].View = saying(graded("core", 21, "ok"), 7, "failed")
	m := send(t, machineOn(t, machinePage(), 100, 60), "home")
	onHeadingOf(t, m, "sensors", "Sensors folded")
	m = answer(t, m, "demo.machine", wrong)
	holds(t, m, "refreshed", "core7", "failed")
	standsOn(t, m, "sensors", 0, "core1")

	m = answer(t, m, "demo.machine", machinePage())
	if got := foldedHeadings(m); !slices.Equal(got, []string{"+ SERVICES · 12 rows · all ok"}) {
		t.Errorf("fine again, folded are %q: the list being read was folded away", got)
	}

	// Asked something else, the page is a new one for the rule, and not for a person's
	// own folds.
	m = send(t, m, "z")
	onHeadingOf(t, m, "sensors", "Sensors folded")
	m.lastValues = map[string]any{"all": true}
	m = answer(t, answer(t, m, "demo.machine", wrong), "demo.machine", machinePage())
	if got := foldedHeadings(m); !slices.Contains(got, "▸ SENSORS · 21 rows · all ok") {
		t.Errorf("a person's own fold went with the question: %q", got)
	}

	m = answer(t, machineOn(t, wrong, 100, 60), "demo.machine", machinePage())
	holds(t, m, "refreshed,", "core7")
	m.lastValues = map[string]any{"all": true}
	m = answer(t, m, "demo.machine", machinePage())
	if got := foldedHeadings(m); !slices.Contains(got, "+ SENSORS · 21 rows · all ok") {
		t.Errorf("asked something else, folded are %q", got)
	}
}

// What folds a list when a page opens is what is beside it as well, and none of that is
// a reason to open it under a reader: it still has nothing to report.
func TestARefreshOpensNothingThatIsStillFine(t *testing.T) {
	opened := send(t, machineOn(t, machinePage(), 100, 40), "down")
	alone, shorter, none := machinePage(), machinePage(), machinePage()
	alone.Items[2].View, alone.Items[3].View = view.Table{Empty: "no disks"}, view.Table{Empty: "no services"}
	shorter.Items[1].View = graded("core", 7, "ok")
	for name, tc := range map[string]struct {
		page view.Sections
		want string
	}{
		"the other lists empty": {alone, "SENSORS · 21 rows · all ok"},
		"a shorter list":        {shorter, "SENSORS · 7 rows · all ok"},
	} {
		if got := foldedHeadings(answer(t, opened, "demo.machine", tc.page)); !slices.ContainsFunc(got, func(h string) bool { return strings.HasSuffix(h, tc.want) }) {
			t.Errorf("refreshed with %s, folded are %q", name, got)
		}
	}
	none.Items[1].View = view.Table{Columns: graded("core", 0, "").Columns, Empty: "no sensor answered"}
	m := answer(t, opened, "demo.machine", none)
	holds(t, m, "refreshed with nothing in the list", "no sensor answered")
}

// Asked something else, a page is folded afresh but for the list the reader is in.
func TestAnotherQuestionLeavesTheListBeingReadOpen(t *testing.T) {
	wrong := machinePage()
	wrong.Items[1].View = saying(graded("core", 21, "ok"), 7, "failed")
	wrong.Items[3].View = saying(graded("svc", 12, "ok"), 7, "failed")
	m := machineOn(t, wrong, 100, 60)
	for range 5 {
		m = send(t, m, "down")
	}
	standsOn(t, m, "sensors", 0, "core6")
	m.lastValues = map[string]any{"all": true}
	m = answer(t, m, "demo.machine", machinePage())
	standsOn(t, m, "sensors", 0, "core6")
	if got := foldedHeadings(m); !slices.Equal(got, []string{"+ SERVICES · 12 rows · all ok"}) {
		t.Errorf("asked something else, folded are %q", got)
	}
}

// Closed and opened again, a page is asked afresh what of it has nothing to report.
func TestAPageOpenedAgainStartsFromTheRule(t *testing.T) {
	wrong := machinePage()
	wrong.Items[1].View = saying(graded("core", 21, "ok"), 7, "failed")
	m := machineOn(t, wrong, 100, 60)
	c, _ := m.reg.Capability("demo.machine")
	m.tiles = append(m.tiles, tile{cap: c})
	m.origin = modeDashboard
	closed, _ := m.closeToOrigin()
	next, _ := closed.(Model).openTile(len(m.tiles) - 1)
	m = answer(t, next.(Model), "demo.machine", machinePage())
	if got := foldedHeadings(m); !slices.Contains(got, "+ SENSORS · 21 rows · all ok") {
		t.Errorf("opened again, folded are %q", got)
	}
	standsOn(t, m, "disks", 0, "disk1")
}

// The list a person filters is the one the cursor is on the heading of, and the rows
// found in it are shown for as long as the filter is on.
func TestAFilterOpensTheFoldedSectionItIsIn(t *testing.T) {
	m := send(t, machineOn(t, machinePage(), 100, 40), "home")
	m = filterRows(t, m, "core1")
	standsOn(t, m, "sensors", 0, "core1")
	holds(t, m, "filtered", "core10", "core19")
	holdsNone(t, m, "filtered", "core20")
	m = send(t, m, "enter")
	holds(t, m, "with the filter kept", "core10")

	held := send(t, m, "z")
	if !strings.Contains(held.flash, "the filter keeps Sensors open") {
		t.Errorf("z in a filtered section says %q", held.flash)
	}
	holds(t, held, "after z", "core10")
	if all := send(t, m, "Z"); all.flash != "folded 4 sections" || !strings.Contains(plain(all.viewport.GetContent()), "core10") {
		t.Errorf("Z with a filter on says %q:\n%s", all.flash, plain(all.viewport.GetContent()))
	}

	m = send(t, m, "esc")
	onHeadingOf(t, m, "sensors", "Sensors folded")
	holdsNone(t, m, "with the filter cleared", "core10")

	// One that finds nothing says so in the list's place, and gives the cursor back.
	none := filterRows(t, m, "nowhere")
	holds(t, none, "with nothing found", "no row matches")
	onHeadingOf(t, send(t, none, "esc"), "sensors", "Sensors folded")
}

func TestASortOfAFoldedSectionOpensIt(t *testing.T) {
	m := send(t, machineOn(t, machinePage(), 100, 40), "home")
	for _, o := range m.sortOptions() {
		if o.value != "" && orderOfPick(o.value).section != "sensors" {
			t.Errorf("on the heading of the sensors S offers %q", o.label)
		}
	}
	sorted := m.sortResult(tableOrder{section: "sensors", column: "name", desc: true})
	standsOn(t, sorted, "sensors", 0, "core21")
	if as := m.sortResult(tableOrder{}); len(foldedHeadings(as)) != 2 {
		t.Errorf("as returned, folded are %q", foldedHeadings(as))
	}

	if p, ok := m.columnsTable(); !ok || p.section != "sensors" {
		t.Errorf("on the heading of the sensors C is of %q (%v)", p.section, ok)
	}
	chosen := m.chooseColumns("sensors", []string{"name", "state"}, []string{"name", "state", "temp"})
	standsOn(t, chosen, "sensors", 0, "core1")
	holdsNone(t, chosen, "with a column off", "TEMP\n  core1")
}

func TestACopyOfAPageHoldsWhatIsFolded(t *testing.T) {
	m := send(t, machineOn(t, machinePage(), 100, 40), "Z")
	inView, _ := m.copyInView()
	got, err := json.Marshal(view.Envelope{View: inView})
	if err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(view.Envelope{View: machinePage()})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("y copies\n%s\nwant the whole of the page\n%s", got, want)
	}
}

// The record beside a list stays beside it as the cursor crosses a heading, which has
// no fields: it says what the heading does, and no key goes into it.
func TestTheRecordBesideAFoldedHeadingSaysWhatIsInIt(t *testing.T) {
	m := send(t, machineOn(t, machinePage(), 160, 40), "space")
	recordOnScreen(t, m, inspectSplit, false)
	m = send(t, m, "up")
	recordOnScreen(t, m, inspectSplit, false)
	if pane := flowed(paneOf(t, m)); !strings.Contains(pane, "Sensors") || !strings.Contains(pane, "21 rows · all ok") || !strings.Contains(pane, "enter unfolds it") {
		t.Errorf("the record beside the heading says:\n%s", paneOf(t, m))
	}
	m = send(t, m, "tab")
	recordOnScreen(t, m, inspectSplit, false)
	onHeadingOf(t, m, "sensors", "Sensors folded")
	recordOnScreen(t, send(t, m, "space"), inspectClosed, false)
	standsOn(t, send(t, m, "enter"), "sensors", 0, "core1")

	// From row to row in the record, a folded section is stepped over.
	m = keysOn(t, send(t, m, "down"), "tab", "right", "right")
	standsOn(t, m, "disks", 0, "disk3")
	m = keysOn(t, m, "right")
	standsOn(t, m, "disks", 0, "disk3")
	recordOnScreen(t, m, inspectSplit, true)

	// Over the list too, and folding it from there gives the keys back.
	sheet := keysOn(t, machineOn(t, machinePage(), 80, 24), "space")
	recordOnScreen(t, sheet, inspectSheet, true)
	sheet = send(t, sheet, "z")
	recordOnScreen(t, sheet, inspectClosed, false)
	onHeadingOf(t, sheet, "disks", "Disks folded")
}

// What a folded section says of itself: how much there is, that all of it is ok where
// every row says that and no more, the worst of it where something is wrong and how much
// there is besides, and nothing of a part that says anything else.
func TestAFoldedHeadingSaysWhatIsInIt(t *testing.T) {
	two := saying(saying(graded("disk", 9, "ok"), 2, "failed"), 5, "degraded")
	part := graded("svc", 9, "ok")
	part.Total = 400
	for want, v := range map[string]view.View{
		"LIST · 9 rows · all ok":                 graded("svc", 9, "ok"),
		"LIST · 9 rows":                          saying(graded("svc", 9, "ok"), 4, "running"),
		"LIST · 8 rows":                          saying(graded("svc", 8, "ok"), 4, "ok — 3 of 5 replicas missing"),
		"LIST · 7 rows":                          graded("svc", 7, "active"),
		"LIST · 9 of 400 rows":                   part,
		"LIST · 1 row · ● disk1 failed":          graded("disk", 1, "failed"),
		"LIST · 9 rows · ● 1 failed, 1 degraded": two,
		"LIST · 1 field · ok":                    pairsOf("status", "ok"),
		"LIST · 1 field":                         pairsOf("status", "up 2 days (unhealthy)"),
		"LIST · 2 fields · ok":                   declaredLines([3]string{"status", "healthy", "ok"}, [3]string{"host", "laptop", ""}),
		"LIST · 4 fields": declaredLines([3]string{"status", "healthy, 1 of 3 behind", "ok"},
			[3]string{"host", "laptop", ""}, [3]string{"os", "linux", ""}, [3]string{"arch", "arm64", ""}),
		"LIST · 3 fields":                                 pairsOf("status", "ok — 3 of 5 replicas", "host", "laptop", "os", "linux"),
		"LIST · 2 fields · ● power on battery":            pairsOf("host", "laptop", "power", "warn — on battery"),
		"LIST · 3 fields · ● power on battery and 1 more": pairsOf("host", "laptop", "power", "warn — on battery", "swap", "warn — 9 GiB"),
		"LIST · 1 line":                                   view.Text{Body: "read me\n"},
		"LIST · 1 section":                                view.Sections{Items: []view.Section{{ID: "in", Title: "In", View: factsOf(1)}}},
	} {
		page := view.Sections{Items: []view.Section{{ID: "list", Title: "List", View: v}, {ID: "note", Title: "Note", View: factsOf(1)}}}
		m := send(t, machineOn(t, page, 100, 40), "Z")
		if got := foldedHeadings(m); len(got) != 2 || strings.TrimLeft(got[0], "+▸ ") != want {
			t.Errorf("folded it says %q, want %q", got, want)
		}
	}
}

// The heading says what is in a folded list as the list would have shown it, and a
// column the answer masks is masked in it.
func TestAFoldedHeadingSaysNothingThatIsMasked(t *testing.T) {
	page, list := machinePage(), saying(graded("disk", 3, "ok"), 2, "failed")
	list.Redacted = []string{"name", "state"}
	page.Items[2].View = list
	m := send(t, machineOn(t, page, 100, 40), "z")
	onHeadingOf(t, m, "disks", "Disks folded")
	holds(t, m, "folded", "▸ DISKS · 3 rows ─")
	holdsNone(t, m, "folded", "disk2", "failed")
}

// The list of commands is of the place the cursor is in, a heading as well as a row.
func TestTheCommandsOfAHeadingFoldIt(t *testing.T) {
	m := send(t, machineOn(t, machinePage(), 100, 40), "down")
	if got := m.commandsSubject(); got != "row 2 · disk2" {
		t.Errorf("on a row the commands are of %q", got)
	}
	m = openList(t, send(t, m, "home"))
	if m.commands.subject != "Sensors" {
		t.Errorf("on a heading the commands are of %q", m.commands.subject)
	}
	var labels []string
	for _, e := range m.commands.entries {
		labels = append(labels, e.label)
	}
	if !slices.Contains(labels, "unfold") || !slices.Contains(labels, "fold all") || slices.Contains(labels, "remove") {
		t.Errorf("on a heading the commands are %q", labels)
	}
}

// A log opens on its newest row and goes to the next one as it comes, and folded it
// has none on screen to go to: a refresh leaves the page where it is read.
func TestAFoldedLogTakesNobodyToItsEnd(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "log", Title: "Log", View: view.Table{Columns: []view.Column{{Name: "line"}}, Rows: [][]string{{"one"}, {"two"}}, Tail: true}},
		{ID: "about", Title: "About", View: view.Text{Body: strings.Repeat("read me\n", 40)}},
	}}
	m := machineOn(t, page, 80, 24)
	standsOn(t, m, "log", 0, "two")
	m = send(t, send(t, m, "up"), "z")
	m = answer(t, m, "demo.machine", page)
	onHeadingOf(t, m, "log", "Log folded")
	atItsTop(t, m, "refreshed with its log folded,")
}

// What a call would do is read whole before it is allowed.
func TestAPreviewFoldsNothing(t *testing.T) {
	m := machineOn(t, machinePage(), 100, 60)
	c, _ := m.reg.Capability("demo.rm")
	m.result = resultMsg{cap: c, view: machinePage(), preview: true}.cleaned()
	m.mode = modeConfirm
	m.renderResult()
	holds(t, m, "before it is confirmed", "core1", "svc12")
}

// Two sections of one key are two folds.
func TestSectionsThatShareAKeyFoldApart(t *testing.T) {
	page := machinePage()
	page.Items[4].ID = "summary"
	m := send(t, machineOn(t, page, 100, 40), "Z")
	m = send(t, m, "end")
	onHeadingOf(t, m, "summary", "Note folded")
	m = send(t, m, "enter")
	holds(t, m, "the second opened", "read", "+ SUMMARY")
	m = answer(t, m, "demo.machine", page)
	onHeadingOf(t, m, "summary", "Note open")
	holds(t, m, "refreshed", "+ SUMMARY")
}

// A page turned by its pager reaches its end with its sections folded, and the cursor
// with it.
func TestAPageWithFoldsIsPagedToItsEnds(t *testing.T) {
	page := machinePage()
	page.Items[0].View = factsOf(40)
	page.Items[4].View = view.Text{Body: strings.Repeat("read me\n", 40)}
	m := machineOn(t, page, 80, 24)
	for range 12 {
		m = send(t, m, "pgdown")
	}
	if !m.viewport.AtBottom() {
		t.Errorf("paged down the pane is at line %d of %d", m.viewport.YOffset(), m.viewport.TotalLineCount())
	}
	for range 12 {
		m = send(t, m, "pgup")
	}
	atItsTop(t, m, "paged back up,")
	m = send(t, m, "end")
	onHeadingOf(t, m, "services", "Services folded")
	onHeadingOf(t, send(t, m, "home"), "sensors", "Sensors folded")
}

// A section opened at the foot of the pane brings its rows onto it, its heading kept.
func TestASectionOpenedAtTheFootOfThePaneIsShown(t *testing.T) {
	page := machinePage()
	page.Items[0].View = factsOf(30)
	m := send(t, machineOn(t, page, 80, 24), "home")
	onHeadingOf(t, m, "sensors", "Sensors folded")
	m = send(t, m, "enter")
	pane := strings.Join(paneLines(m), "\n")
	if !strings.Contains(pane, "SENSORS") || !strings.Contains(pane, "core10") {
		t.Errorf("opened, the pane shows:\n%s", pane)
	}
}

// A list that goes on is no list whose every row is fine, and is counted so on its heading.
func TestAListThatGoesOnIsNotAllFine(t *testing.T) {
	list := view.Table{Columns: []view.Column{{Name: "Name"}, {Name: "State", Kind: view.KindStatus}},
		Rows: [][]string{{"a", "ok"}, {"b", "ok"}}}
	if !allFine(list) || sizeOf(list) != "2 rows" {
		t.Errorf("a whole list of rows that are ok: fine %v, %q", allFine(list), sizeOf(list))
	}
	list.More = true
	if allFine(list) || sizeOf(list) != "2+ rows" {
		t.Errorf("one that goes on: fine %v, %q", allFine(list), sizeOf(list))
	}
}
