package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// pairsOf is a page of facts, its keys and values given in turn.
func pairsOf(keysAndValues ...string) view.KeyValue {
	var out view.KeyValue
	for i := 0; i+1 < len(keysAndValues); i += 2 {
		out.Pairs = append(out.Pairs, view.Pair{Key: keysAndValues[i], Value: keysAndValues[i+1]})
	}
	return out
}

// statusTable is a list of rows graded by one status column, its first column
// the row's name.
func statusTable(rows ...[]string) view.Table {
	return view.Table{Columns: []view.Column{{Name: "Name"}, {Name: "Status", Kind: view.KindStatus}}, Rows: rows}
}

// declaredStatuses is statusTable with the grade each row's producer declared for it:
// a row is its name, what it says, and that grade.
func declaredStatuses(rows ...[3]string) view.Table {
	t := statusTable()
	for _, r := range rows {
		t.Add(view.Plain(r[0]), view.Status(r[1], view.Grade(r[2])))
	}
	return t
}

// saidFacts is each fact as one line, for comparing lists of them.
func saidFacts(facts []fact) []string {
	out := make([]string, len(facts))
	for i, f := range facts {
		out[i] = fmt.Sprintf("%s ×%d %q %q %q", [...]string{"none", "good", "warn", "bad"}[f.grade], f.count, f.label, f.word, f.says)
	}
	return out
}

func assertFacts(t *testing.T, name string, v view.View, want ...string) {
	t.Helper()
	if got := saidFacts(gradedFacts(v).facts); !slices.Equal(got, want) {
		t.Errorf("%s says\n\t%s\nwant\n\t%s", name, strings.Join(got, "\n\t"), strings.Join(want, "\n\t"))
	}
}

// The border of a tile, the facts it is read by and what the strip says of it are
// one reading: a tile is amber or red exactly when it has a fact that is not fine,
// and then the strip has something to say of it that is as bad, whatever shape its
// answer has and whatever state its run is in.
func TestATileIsColouredExactlyWhenItHasAFactToSay(t *testing.T) {
	failing := plugin.Capability{ID: "db.status"}
	partial := []view.Error{{Code: "x.partial", Message: "one namespace was not listed"}}
	advisory := []view.Error{{Code: "x.note", Message: "a name is drawn the same", Advisory: true}}
	masked := pairsOf("token", "expired yesterday")
	masked.Redacted = []string{"token"}
	bars := view.Chart{Kind: view.ChartBar, Series: []view.Series{{Name: "cpu", Points: []float64{99}}}}
	partialBars, notedBars := bars, bars
	partialBars.Warnings, notedBars.Warnings = partial, advisory
	timeout := view.Errorf("db.conn.timeout", "no answer in 5s")

	for name, tc := range map[string]struct {
		tile tile
		want grade
	}{
		"a failed row":          {tile{view: statusTable([]string{"a", "ok"}, []string{"b", "failed"})}, gradeBad},
		"a pending row":         {tile{view: statusTable([]string{"a", "ok"}, []string{"b", "pending"})}, gradeWarn},
		"rows that are fine":    {tile{view: statusTable([]string{"a", "ok"})}, gradeGood},
		"a list with no grades": {tile{view: view.Table{Columns: []view.Column{{Name: "Name"}}, Rows: [][]string{{"down"}}}}, gradeNone},
		"a disk nearly full":    {tile{view: view.Table{Columns: []view.Column{{Name: "Use%", Kind: view.KindUsage}}, Rows: [][]string{{"12%"}, {"97%"}}}}, gradeBad},
		"a line that is down":   {tile{view: pairsOf("daemon", "did not answer — refused")}, gradeBad},
		"a line that warns":     {tile{view: pairsOf("mem", "warn — 29.8/32.0 GiB")}, gradeWarn},
		"plain facts":           {tile{view: pairsOf("host", "laptop.home")}, gradeNone},
		"a masked line":         {tile{view: masked}, gradeNone},
		"calls waiting":         {tile{view: pairsOf(waitingKey, "2 — w to answer")}, gradeWarn},
		"a page of parts":       {tile{view: view.Sections{Items: []view.Section{{Title: "A", View: view.Text{Body: "x"}}, {Title: "B", View: statusTable([]string{"b", "error"})}}}}, gradeBad},
		"a page with a gap":     {tile{view: view.Sections{Warnings: partial}}, gradeWarn},
		"a text":                {tile{view: view.Text{Body: "failed"}}, gradeNone},
		"a partial text":        {tile{view: view.Text{Body: "x", Warnings: partial}}, gradeWarn},
		"a partial tree":        {tile{view: view.Tree{Roots: []view.Node{{Label: "r"}}, Warnings: partial}}, gradeWarn},
		"a partial chart":       {tile{view: partialBars}, gradeWarn},
		"a chart with a note":   {tile{view: notedBars}, gradeNone},
		"a failed run":          {tile{cap: failing, err: timeout}, gradeBad},
		"a refused credential":  {tile{cap: failing, err: refused(), refused: credentialRefusals}, gradeBad},
		"a failed refresh": {tile{cap: failing, err: timeout,
			kept: &keptAnswer{view: pairsOf("status", "ok"), at: time.Now(), failed: true}}, gradeBad},
		"an old answer that warns": {tile{cap: failing, view: pairsOf("mem", "warn — 29.8/32.0 GiB"),
			kept: &keptAnswer{view: pairsOf("mem", "warn — 29.8/32.0 GiB"), at: time.Now()}}, gradeWarn},
		"nothing to say from here": {tile{cap: plugin.Capability{ID: "git.overview"}, err: view.Errorf("git.notarepo", "not here").WithAbsent("not in a checkout")}, gradeNone},
		"loading":                  {tile{cap: failing}, gradeNone},
		"not run yet":              {tile{cap: failing, notBefore: time.Now().Add(time.Hour)}, gradeNone},
	} {
		worst := gradeNone
		for _, f := range tc.tile.reading().facts {
			worst = max(worst, f.grade)
			if f.grade >= gradeWarn && f.word == "" {
				t.Errorf("%s: a fact that asks for something has no word for it: %+v", name, f)
			}
		}
		if worst != tc.want {
			t.Errorf("%s: the worst fact is %v, want %v", name, worst, tc.want)
		}
		if g, _ := tileGrade(tc.tile); g != worst {
			t.Errorf("%s: the tile grades %v and its worst fact %v", name, g, worst)
		}
		said := tc.tile.reading().forStrip(false)
		if (len(said) > 0) != (tc.want >= gradeWarn) || len(said) > 0 && said[0].grade != tc.want {
			t.Errorf("%s: the tile grades %v and the strip says %+v of it", name, tc.want, said)
		}
		for _, p := range said {
			if words := p.cut(36); words == "" || strings.ContainsAny(words, "\n\t") {
				t.Errorf("%s: the strip has no words for it, or more than a line: %q", name, words)
			}
		}
		want := colourOf(t, theme.Border)
		if tc.want >= gradeWarn {
			want = colourOf(t, theme.Grade(tc.want.kind()))
		}
		if got := borderOf(t, renderTile(tc.tile, 60, 8, false, false)); got != want {
			t.Errorf("%s: the border is %s, want %s", name, got, want)
		}
	}
}

// A `status` line names the worst of the lines under it, so it is no fact beside
// them: with one other line of its grade that line is what it is about and takes
// its words, with several each is its own fact, and with none it is the fact.
func TestAStatusLineIsASummaryAndNotASecondFact(t *testing.T) {
	assertFacts(t, "one other line of its grade",
		pairsOf("status", "warn — memory pressure", "disk", "ok — 61% of 1.0 TB", "mem", "warn — 29.8/32.0 GiB"),
		`warn ×1 "" "warn" "memory pressure"`)
	assertFacts(t, "one other line of its grade, and no word of why",
		pairsOf("status", "warn", "mem", "warn — 29.8/32.0 GiB"),
		`warn ×1 "mem" "warn" "29.8/32.0 GiB"`)
	assertFacts(t, "several of its grade",
		pairsOf("status", "fail — no route, no dns", "route", "fail — no default route", "dns", "fail — none configured"),
		`bad ×1 "route" "fail" "no default route"`, `bad ×1 "dns" "fail" "none configured"`)
	assertFacts(t, "a call waiting is a line of its grade",
		pairsOf("status", "warn — 2 waiting", waitingKey, "2, 1m20s left — w", "needs grant", "warn — 4 refused"),
		`warn ×2 "waiting on you" "waiting" "1m20s left — w"`, `warn ×1 "needs grant" "warn" "4 refused"`)
	assertFacts(t, "none of its grade",
		pairsOf("status", "fail — the daemon did not answer", "context", "lab", "nodes", "could not be read — forbidden"),
		`bad ×1 "" "fail" "the daemon did not answer"`, `warn ×1 "nodes" "could not be read" "forbidden"`)
	assertFacts(t, "a state that is its own reason", pairsOf("status", "sealed — 0 of 1 key shares given"),
		`bad ×1 "" "sealed" "0 of 1 key shares given"`)

	// What the system tile answers when memory is short, on a Mac, whose swap line
	// has no grade, and on Linux, where a full swap has one. The cause is said on the
	// line under the dashboard's header and in the tile's head either way.
	mac := pairsOf("status", "warn — memory pressure", "mem", "warn — pressure, 76% used", "swap", "16.6 GiB used")
	linux := pairsOf("status", "warn — memory pressure", "mem", "warn — pressure, 76% used", "swap", "warn — 3.5/4.0 GiB (88%)")
	for name, tc := range map[string]struct {
		v     view.View
		strip []string
	}{
		"a Mac": {mac, []string{"memory pressure"}},
		"Linux": {linux, []string{"mem pressure, 76% used", "swap 3.5/4.0 GiB (88%)"}},
	} {
		r := gradedFacts(tc.v)
		var said []string
		for _, p := range r.phrases {
			said = append(said, p.cut(40))
		}
		if !slices.Equal(said, tc.strip) || r.summary != "memory pressure" {
			t.Errorf("%s: the strip says %q and the head %q, want %q and memory pressure", name, said, r.summary, tc.strip)
		}
	}

	// A gap in the answer is said beside the page and is no line of it, so it
	// cannot be what the summary is about.
	partial := pairsOf("status", "warn — memory pressure")
	partial.Warnings = []view.Error{{Code: "x.partial", Message: "one disk was not read"}}
	assertFacts(t, "a partial answer", partial,
		`warn ×1 "" "warn" "memory pressure"`, `warn ×1 "" "partial" "one disk was not read"`)
	partial.Pairs = append(partial.Pairs, view.Pair{Key: "mem", Value: "warn — 29.8/32.0 GiB"})
	assertFacts(t, "a partial answer with the line it is about", partial,
		`warn ×1 "" "warn" "memory pressure"`, `warn ×1 "" "partial" "one disk was not read"`)

	// The one `status` line of a page speaks for the whole of it; where every part
	// has its own, each speaks for its part.
	deploys := statusTable([]string{"orbit-api", "ok"}, []string{"notifications", "failed · 14:02"})
	assertFacts(t, "a page with one status line",
		view.Sections{Items: []view.Section{{Title: "Status", View: pairsOf("status", "fail — a deploy failed")}, {Title: "Deploys", View: deploys}}},
		`bad ×1 "" "failed" "a deploy failed"`, `good ×1 "" "" ""`)
	assertFacts(t, "a page whose parts each have one",
		view.Sections{Items: []view.Section{{Title: "East", View: pairsOf("status", "fail — no leader")}, {Title: "West", View: pairsOf("status", "fail — unreachable")}}},
		`bad ×1 "" "fail" "no leader"`, `bad ×1 "" "fail" "unreachable"`)
}

// `status ok` is the page saying it is fine, and the one line that may: "up 3
// days" under another key is a fact, and nobody asked it for a verdict.
func TestOnlyAStatusLineSaysAPageIsFine(t *testing.T) {
	for name, tc := range map[string]struct {
		v    view.View
		want grade
	}{
		"status ok":                 {pairsOf("status", "ok", "route", "via 192.0.2.1"), gradeGood},
		"status ok, with a reason":  {pairsOf("status", "ok — unlocked in this session"), gradeGood},
		"another key says up":       {pairsOf("uptime", "up 3 days", "disk", "ok — 61% of 1.0 TB"), gradeNone},
		"a status that is no word":  {pairsOf("status", "running since Tuesday"), gradeNone},
		"ok over a line that warns": {pairsOf("status", "ok", "mem", "warn — 29.8/32.0 GiB"), gradeWarn},
	} {
		if got := gradedFacts(tc.v).grade; got != tc.want {
			t.Errorf("%s: graded %v, want %v", name, got, tc.want)
		}
	}
}

// A table is said by the words its rows grade by, counted, the worst first, and
// one bad row is named: "2 failed" and "1 pending" are what a person looks for,
// and a list of thirty rows is not thirty facts.
func TestATableIsCountedByTheWordsItsRowsGradeBy(t *testing.T) {
	assertFacts(t, "deploys", statusTable([]string{"a", "ok"}, []string{"b", "pending"}, []string{"c", "failed"}, []string{"d", "ok"},
		[]string{"e", "Failed — exit 1"}, []string{"f", ""}),
		`bad ×2 "" "failed" ""`, `warn ×1 "b" "pending" ""`, `good ×2 "" "" ""`)
	assertFacts(t, "a due note", view.Table{Columns: []view.Column{
		{Name: "ID", Role: view.RoleID}, {Name: "Note", Role: view.RoleTitle}, {Name: "Due", Kind: view.KindStatus}},
		Rows: [][]string{{"1", "Rotate the signing key", "WARN soon · Dec 24"}, {"2", "Ideas for the talk", ""}}},
		`warn ×1 "Rotate the signing key" "soon" "Dec 24"`)

	// A row is one row whatever it grades by: its worst cell, and the one with a
	// word in it before a number.
	disks := view.Table{Columns: []view.Column{{Name: "Mount"}, {Name: "Use%", Kind: view.KindUsage}, {Name: "Status", Kind: view.KindStatus}},
		Rows: [][]string{{"/", "61%", "ok"}, {"/data", "93%", "ERROR >90%"}, {"/tmp", "84%", ""}}}
	assertFacts(t, "disks", disks,
		`bad ×1 "/data" "error" ">90%"`, `warn ×1 "/tmp" "high" "84%"`, `good ×1 "" "" ""`)
}

// A row is graded as its producer declared and said in the words of its text: a job's
// "action required" is that and never the "warn" it was declared, whole where its first
// word alone does not say what it is graded by.
func TestARowIsGradedAsDeclaredAndSaidInItsText(t *testing.T) {
	assertFacts(t, "jobs", declaredStatuses(
		[3]string{"lint", "success", "ok"},
		[3]string{"unit", "action required", "warn"},
		[3]string{"e2e", "timed out", "fail"},
		[3]string{"docs", "timed out", "fail"},
		[3]string{"page", "untrusted · secret", "plain"},
		[3]string{"scan", "failed (allowed)", "warn"},
		[3]string{"send", "rule of two · 2 sends", "warn"},
		[3]string{"call", "asked → failed", "fail"},
		[3]string{"ship", "unreachable since 14:02", ""},
	),
		`bad ×2 "" "timed out" ""`, `bad ×1 "call" "asked → failed" ""`, `bad ×1 "ship" "unreachable" "since 14:02"`,
		`warn ×1 "unit" "action required" ""`, `warn ×1 "scan" "failed" "(allowed)"`, `warn ×1 "send" "rule of two" "2 sends"`,
		`good ×1 "" "" ""`)

	masked := declaredStatuses([3]string{"e2e", "timed out", "fail"})
	masked.Redacted = []string{"Status"}
	assertFacts(t, "a masked status", masked)
}

// declaredLines is a page of facts with the word each line's producer declared for it:
// a line is its key, what it says, and that word.
func declaredLines(lines ...[3]string) view.KeyValue {
	var out view.KeyValue
	for _, l := range lines {
		out.Pairs = append(out.Pairs, view.Pair{Key: l[0], Value: l[1], Status: view.Grade(l[2])})
	}
	return out
}

// A line is graded as its producer declared, as a row is: a count that is a failure is one,
// and a title that begins with a word for trouble is somebody's sentence and no fact.
func TestALineIsGradedAsDeclaredAndSaidInItsText(t *testing.T) {
	assertFacts(t, "facts", declaredLines(
		[3]string{"title", "Fail fast when the config is empty", string(view.GradePlain)},
		[3]string{"writes", "writes 120/s", string(view.GradePlain)},
		[3]string{"replicas", "0 of 3 ready", "fail"},
		[3]string{"lag", "4h behind, and growing", "warn"},
		[3]string{"disk", "warn — 81% of 1.0 TB", ""},
	),
		`bad ×1 "replicas" "0 of 3 ready" ""`, `warn ×1 "lag" "4h behind" "and growing"`, `warn ×1 "disk" "warn" "81% of 1.0 TB"`)
	assertFacts(t, "lines that open with a count",
		declaredLines(
			[3]string{"pods", "164 · 6 over 10 restarts", "warn"},
			[3]string{"claims", "1,204 — 2 lost, 1 pending", "fail"},
			[3]string{"slots", "93% · 12 free", "warn"},
			[3]string{"ready", "3/5 · 2 starting", "warn"},
			[3]string{"shards", "4, 6 and 7 are down", "fail"},
			[3]string{"restarts", "164", "warn"},
		),
		`warn ×1 "pods" "6 over 10 restarts" ""`, `bad ×1 "claims" "2 lost" "1 pending"`,
		`warn ×1 "slots" "93%" "12 free"`, `warn ×1 "ready" "3/5" "2 starting"`,
		`bad ×1 "shards" "4" "6 and 7 are down"`, `warn ×1 "restarts" "164" ""`)
	assertFacts(t, "a status line said in other words",
		declaredLines([3]string{"status", "all 3 nodes answer", "ok"}, [3]string{"host", "a", ""}), `good ×1 "" "" ""`)
	assertFacts(t, "a status line that is no verdict",
		declaredLines([3]string{"status", "error budget 98% left", string(view.GradePlain)}))

	masked := declaredLines([3]string{"token", "0 of 3", "fail"})
	masked.Redacted = []string{"token"}
	assertFacts(t, "a masked line", masked)
}

// A tile leaves its status line out where the line says only "ok", which the dot in
// its head says as well. One declared ok says more than that, and one that says "ok"
// and is declared something worse is where the fact is, so both are drawn.
func TestATileLeavesOutNoStatusLineThatSaysMoreThanOk(t *testing.T) {
	for name, tc := range map[string]struct {
		text, word string
		left       bool
	}{
		"ok":                          {"ok", "", true},
		"ok, declared":                {"ok", "ok", true},
		"declared ok, in other words": {"all 3 nodes answer", "ok", false},
		"ok, declared a warning":      {"ok", "warn", false},
	} {
		page := declaredLines([3]string{"status", tc.text, tc.word}, [3]string{"host", "a", ""})
		if got := gradedFacts(page).restated; got != tc.left {
			t.Errorf("%s: the line is left out %v, want %v", name, got, tc.left)
		}
	}
}

// The word a fact is said in is the answer's own: what grades it, without the
// "warn" and "fail" that only lead to it, and without the reason after it.
func TestAVerdictIsSaidInTheAnswersOwnWords(t *testing.T) {
	for value, want := range map[string][2]string{
		"warn — 4 refused":               {"warn", "4 refused"},
		"fail — no default route":        {"fail", "no default route"},
		"failed":                         {"failed", ""},
		"WARN soon · Dec 24":             {"soon", "Dec 24"},
		"WARN <30d":                      {"warn", "<30d"},
		"ERROR critical":                 {"critical", ""},
		"ERROR: connection refused":      {"error", "connection refused"},
		"WARN TLS 1.0 (deprecated)":      {"warn", "TLS 1.0 (deprecated)"},
		"fail brew: no such command":     {"fail", "brew: no such command"},
		"OVERDUE · Dec 2":                {"OVERDUE", "Dec 2"},
		"could not be read — forbidden":  {"could not be read", "forbidden"},
		"did not answer":                 {"did not answer", ""},
		"answered, and refused — denied": {"answered, and refused", "denied"},
		"unreachable since 14:02":        {"unreachable", "since 14:02"},
		"NotReady,SchedulingDisabled":    {"NotReady", "SchedulingDisabled"},
		"Init:CrashLoopBackOff":          {"Init:CrashLoopBackOff", ""},
		"failed\n3/3 pods\nexit 1":       {"failed", "3/3 pods exit 1"},
		"  down (since Tuesday)":         {"down", "(since Tuesday)"},
		"could not be read because the token has no right to list": {"could not be read", "because the token has no right to list"},
	} {
		word, says := verdictOf(value, view.GradeOf(value))
		if word != want[0] || says != want[1] {
			t.Errorf("%q is said as %q and %q, want %q and %q", value, word, says, want[0], want[1])
		}
	}
}

// What a fact says reaches the screen beside rta's own words, so it is read from
// what the tile draws: nothing of a masked line or a masked name, and no escape
// sequence, in the words or in what grades them.
func TestAFactHoldsNothingMaskedAndNoEscape(t *testing.T) {
	secret := pairsOf("status", "ok", "token", "expired hunter2")
	secret.Redacted = []string{"token"}
	assertFacts(t, "a masked line", secret, `good ×1 "" "" ""`)

	names := statusTable([]string{"hunter2", "failed"})
	names.Redacted = []string{"Name"}
	assertFacts(t, "a masked name", names, fmt.Sprintf(`bad ×1 %q "failed" ""`, view.Mask))

	assertFacts(t, "escapes", pairsOf("m\x1b[31mem", "\x1b]0;owned\x07warn — \x1b[2Jpressure\nand more"),
		`warn ×1 "mem" "warn" "pressure and more"`)
	assertFacts(t, "escapes in a table", statusTable([]string{"or\x1b[5mbit\n\tapi", "\x1b[32mfailed"}),
		`bad ×1 "orbit api" "failed" ""`)
}

// What a failed tile says is its own state and nothing of the answer it still
// draws, which is no longer what is true.
func TestAFailedTileSaysItsStateAndNoneOfItsOldFacts(t *testing.T) {
	old := &keptAnswer{view: pairsOf("status", "warn — memory pressure"), at: time.Now(), failed: true}
	timeout := view.Errorf("db.conn.timeout", "no answer\n\x1b[31min 5s")
	for name, tc := range map[string]struct {
		tile tile
		want string
	}{
		"a failed run":         {tile{err: timeout}, `bad ×1 "" "failed" "no answer in 5s"`},
		"a failed refresh":     {tile{err: timeout, kept: old}, `bad ×1 "" "failed" "refresh failed"`},
		"a refused credential": {tile{err: refused(), refused: credentialRefusals}, `bad ×1 "" "paused" "credentials refused"`},
	} {
		if got := saidFacts(tc.tile.reading().facts); len(got) != 1 || got[0] != tc.want {
			t.Errorf("%s says %v, want %s", name, got, tc.want)
		}
	}
}

// An answer is read for its facts once, when it arrives. A border, a head and a
// folded header ask for them at every paint, and four lists of five hundred rows
// were walked for each arrow key.
func TestAnAnswerIsReadForItsFactsOnce(t *testing.T) {
	m := largeDashboard(t)
	before := answersRead.Load()
	_ = m.View()
	for _, key := range []tea.KeyPressMsg{{Code: tea.KeyDown}, {Code: tea.KeyRight}, {Code: tea.KeyUp}} {
		next, _ := m.Update(key)
		m = next.(Model)
		_ = m.View()
	}
	clicked, _ := m.Update(onATile(t, m))
	_ = clicked.(Model).View()
	if read := answersRead.Load() - before; read != 0 {
		t.Errorf("five paints and four events read %d answers again", read)
	}
	next, _ := m.Update(tileMsg{asks: m.tiles[1].asks, v: podList(20)})
	_ = next.(Model).View()
	if read := answersRead.Load() - before; read != 1 {
		t.Errorf("an answer and its paint read %d answers, want the one that arrived", read)
	}
}

// A folded section of overviews that all say `status ok` is fine, and says so:
// the header had only its tile count to give, since a page of facts could never
// say better than nothing.
func TestAFoldedSectionOfHealthyOverviewsSaysOk(t *testing.T) {
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	reg := answeringRegistry(t, "alpha", "beta")
	m := New(reg, config.Dashboard{
		Tiles:    []config.Tile{{ID: "alpha.overview", Section: "g"}, {ID: "beta.overview", Section: "g"}},
		Sections: map[string]config.DashboardSection{"g": {Collapsed: true}},
	}, nil)
	m = sizedModel(t, m, 120, 40)
	for i := range m.tiles {
		if m.tiles[i].search {
			continue
		}
		next, _ := m.Update(tileMsg{asks: m.tiles[i].asks, v: pairsOf("status", "ok", "route", "via 192.0.2.1")})
		m = next.(Model)
	}
	if header := strings.Split(plain(m.View().Content), "\n")[m.gridTop()]; !strings.Contains(header, "2 tiles · ok") {
		t.Errorf("the header is %q, want it to say ok", header)
	}
}
