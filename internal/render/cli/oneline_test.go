package cli

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A row is one line, and a value wider than its column is cut by what it is
// rather than wrapped onto the lines under it: a list read down its rows reads
// a row a line, and a value cut by its shape still says which one it is.

// shapesTable holds a value of every shape that a narrow terminal cuts: a
// title of prose, a path, a URL, a run's id, a note and a verdict with its
// reason.
func shapesTable() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Change", Role: view.RoleTitle},
		{Name: "File", Kind: view.KindName},
		{Name: "Pipeline"},
		{Name: "Run"},
		{Name: "Note"},
		{Name: "Result", Kind: view.KindStatus},
	}}
	for i, m := range deployMessages[:3] {
		svc := deployServices[i]
		t.Add(
			view.Plain(m),
			view.Name(fmt.Sprintf("/srv/releases/2026/12/%s/config/overlays/production/values-%02d.yaml", svc, i)),
			view.Plain(fmt.Sprintf("https://ci.example.invalid/platform/%s/-/pipelines/%d?ref=main", svc, 184400+i)),
			view.Plain(fmt.Sprintf("run_01JFZK3Q8F7M2N4P6R8T0V%04dXA", 1000+i*37)),
			view.Plain("the canary held for ten minutes before the rollout went on to the rest"),
			view.Plain("refused · the deploy window closed before the rollout finished"),
		)
	}
	return t
}

// cellsOf is each row of a grid drawn by renderWidth cut into its cells at the
// columns of its heading, which is where every cell of a column starts.
func cellsOf(t *testing.T, out string, headings []string) [][]string {
	t.Helper()
	lines := strings.Split(out, "\n")
	starts := make([]int, len(headings))
	for i, h := range headings {
		starts[i] = strings.Index(lines[0], h)
		if starts[i] < 0 {
			t.Fatalf("no %s on the heading %q", h, lines[0])
		}
	}
	var rows [][]string
	for _, line := range lines[1:] {
		runes := []rune(line)
		cells := make([]string, len(starts))
		for i, at := range starts {
			end := len(runes)
			if i+1 < len(starts) {
				end = min(starts[i+1], len(runes))
			}
			if at < len(runes) {
				cells[i] = strings.TrimSpace(string(runes[at:end]))
			}
		}
		rows = append(rows, cells)
	}
	return rows
}

func TestEveryValueIsCutByItsShapeOnOneLineARow(t *testing.T) {
	tbl := shapesTable()
	out, widest := renderWidth(t, tbl, Options{Width: 80, Screen: true})
	if !isGrid(out) {
		t.Fatalf("records at 80:\n%s", out)
	}
	if widest > 80 {
		t.Errorf("drawn %d wide:\n%s", widest, out)
	}
	if lines := strings.Count(out, "\n") + 1; lines != len(tbl.Rows)+1 {
		t.Fatalf("%d lines for a heading and %d rows:\n%s", lines, len(tbl.Rows), out)
	}
	rows := cellsOf(t, out, []string{"CHANGE", "FILE", "PIPELINE", "RUN", "NOTE", "RESULT"})
	for r, cells := range rows {
		for i, cell := range cells {
			if !strings.HasSuffix(cell, "…") && !strings.Contains(cell, "…") {
				t.Errorf("row %d: %s %q was not cut", r, tbl.Columns[i].Name, cell)
			}
		}
		change, file, pipeline, run, note, result := cells[0], cells[1], cells[2], cells[3], cells[4], cells[5]
		// Prose is cut where a word ends.
		if head := strings.TrimSuffix(change, "…"); !strings.HasPrefix(tbl.Rows[r][0], head) ||
			!strings.HasPrefix(tbl.Rows[r][0][len(head):], " ") {
			t.Errorf("row %d: the title %q is not cut after a word", r, change)
		}
		if head := strings.TrimSuffix(note, "…"); !strings.HasPrefix(tbl.Rows[r][4], head) {
			t.Errorf("row %d: the note %q is not cut at its end", r, note)
		}
		// A path keeps the end it is named by.
		if !strings.Contains(file, "…") || !strings.HasSuffix(file, ".yaml") && !strings.HasSuffix(file, "aml") {
			t.Errorf("row %d: the path %q lost its name", r, file)
		}
		// A URL loses its scheme first.
		if strings.HasPrefix(pipeline, "https://") || strings.HasPrefix(pipeline, "http") {
			t.Errorf("row %d: the URL %q kept its scheme", r, pipeline)
		}
		// A word with no break in it is cut in the middle, and keeps its end.
		if want := tbl.Rows[r][3][len(tbl.Rows[r][3])-2:]; strings.HasSuffix(run, "…") || !strings.HasSuffix(run, want) {
			t.Errorf("row %d: the run %q is not cut in the middle", r, run)
		}
		// A verdict keeps its word.
		if !strings.HasPrefix(result, "refused") {
			t.Errorf("row %d: the result %q lost its verdict", r, result)
		}
	}
}

// What a column is cut to when it has to be cut: a figure, never; a status,
// to its verdict and the ellipsis after it; an id, to both its ends; the
// title, to what still tells one row from the next; anything else, to a few
// words.
func TestTheFloorsOfALineARow(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{
		{Name: "Change", Role: view.RoleTitle},
		{Name: "Run", Role: view.RoleID},
		{Name: "Result", Kind: view.KindStatus},
		{Name: "Note"},
		{Name: "Size", Kind: view.KindBytes},
		{Name: "Took", Kind: view.KindDuration},
		{Name: "OK", Kind: view.KindStatus},
	}, Rows: [][]string{{
		deployMessages[0], "run_01JFZK3Q8F7M2N4P6R8T0V1000XA", "unreachable · the host did not answer within 5s",
		deployMessages[1], "1,234.5 MiB", "3m 12s", "ok",
	}}}
	headers := headingsOf(tbl)
	natural := naturalWidths(tbl.Rows, headers)
	for _, tc := range []struct {
		ascii bool
		want  []int
	}{
		// "unreachable" and the ellipsis: 12. "ok" is narrower than its
		// heading, which is never cut.
		{false, []int{minTitle, minID, len("unreachable") + 1, minCut, len("1,234.5 MiB"), len("3m 12s"), len("OK")}},
		// The ASCII ellipsis is three cells, and is charged.
		{true, []int{minTitle, minID, len("unreachable") + 3, minCut, len("1,234.5 MiB"), len("3m 12s"), len("OK")}},
	} {
		st := stylesFor(Options{Width: 80, ASCII: tc.ascii})
		if got := floors(tbl, headers, natural, st, tbl.TitleColumn()); !slices.Equal(got, tc.want) {
			t.Errorf("ASCII %v: floors %v, want %v", tc.ascii, got, tc.want)
		}
	}
	// And drawn at them, the verdict is whole and so are the figures.
	row := tbl.Rows[0]
	drawn := view.Table{
		Columns: []view.Column{tbl.Columns[0], tbl.Columns[1], tbl.Columns[2], tbl.Columns[4], tbl.Columns[5]},
		Rows:    [][]string{{row[0], row[1], row[2], row[4], row[5]}},
	}
	out, _ := renderWidth(t, drawn, Options{Width: minTitle + minID + 12 + 11 + 6 + 4*columnGap, Screen: true})
	if !isGrid(out) {
		t.Fatalf("records at the floors:\n%s", out)
	}
	for _, want := range []string{"fix(api): retry the…", "run_01…000XA", "unreachable…", "1,234.5 MiB", "3m 12s"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

// A graded column is never given less than the verdict it opens with, a word or
// the few that say it: at the ten cells any text is cut to, "WARN today" and
// "WARN soon" were both a warning of nothing. A sentence that grades is held to
// its first word, since a column as wide as a sentence is what a cut is for.
func TestTheFloorOfAGradeIsItsWholeVerdict(t *testing.T) {
	for _, tc := range []struct {
		cell string
		want int
	}{
		{"WARN today · Dec 22, after the review", len("WARN today") + 1},
		{"could not be read — the token names one namespace", len("could not be read") + 1},
		{"ok — 61% of 926.4 GiB", minCut},
		{"unreachable · the host did not answer", len("unreachable") + 1},
		{"waiting for the previous deployment to finish", minCut},
	} {
		tbl := view.Table{Columns: []view.Column{{Name: "Name"}, {Name: "Due", Kind: view.KindStatus}},
			Rows: [][]string{{"one", tc.cell}}}
		headers := headingsOf(tbl)
		for _, tile := range []bool{false, true} {
			st := stylesFor(Options{Width: 80, Tile: tile})
			if got := floors(tbl, headers, naturalWidths(tbl.Rows, headers), st, 0)[1]; got != tc.want {
				t.Errorf("%q, tile %v: the floor is %d, want %d", tc.cell, tile, got, tc.want)
			}
		}
	}
}

// rolesTable is what `rta grant roles` lists: a role's grants one to a line of
// its cell, on purpose.
func rolesTable() view.Table {
	return view.Table{
		Columns: []view.Column{{Name: "Role"}, {Name: "From"}, {Name: "Agent"}, {Name: "TTL"}, {Name: "Grants"}},
		Rows: [][]string{
			{"dev", "yours (~/.config/rta/config.yaml)", "claude", "8h", "kv.get app/db-password\npg.query --profile staging\nnote.add"},
			{"oncall", "the team's (~/work/platform/.rta-policy.yaml)", "—", "2h", "sys\nkube.pod.list --profile prod-eu-west-1\nkv.get ops/pagerduty-routing-key\ngit.log"},
			{"review", "yours (~/.config/rta/config.yaml)", "codex", "30m", "git"},
		},
		Total: 3,
	}
}

// A cell's lines are joined on its row's one line, by the same mark that
// parts the parts of a footer: a line break in a borderless grid starts what
// reads as a row of its own.
func TestACellsLinesAreJoinedOnItsRowsLine(t *testing.T) {
	for _, tc := range []struct {
		ascii bool
		want  string
	}{
		{false, "kv.get app/db-password · pg.query --profile staging · note.add"},
		{true, "kv.get app/db-password - pg.query --profile staging - note.add"},
	} {
		for _, width := range []int{0, 200} {
			out, _ := renderWidth(t, rolesTable(), Options{Width: width, ASCII: tc.ascii, Screen: true})
			if lines := strings.Count(out, "\n") + 1; lines != 4 {
				t.Errorf("ASCII %v at %d: %d lines for a heading and three rows:\n%s", tc.ascii, width, lines, out)
			}
			if !strings.Contains(out, tc.want) {
				t.Errorf("ASCII %v at %d: no %q in:\n%s", tc.ascii, width, tc.want, out)
			}
		}
	}
}

// Two different names cut to the same text are one name on the screen, and a
// person acts on the row they read. So a column of names or ids whose values a
// cut would make alike is given the room that tells them apart before any
// other column is given more.
func TestTwoIDsThatShareALongPrefixAreToldApart(t *testing.T) {
	tbl := view.Table{Columns: []view.Column{
		{Name: "Deploy", Role: view.RoleID},
		{Name: "Change", Role: view.RoleTitle},
		{Name: "Result", Kind: view.KindStatus},
	}}
	for i, region := range []string{"eu-west-1", "us-east-2", "ap-south-1"} {
		tbl.Add(
			view.Plain("deploy-orbit-api-production-"+region+"-canary"),
			view.Plain(deployMessages[i]),
			view.Plain("ok"),
		)
	}
	out, widest := renderWidth(t, tbl, Options{Width: 80, Screen: true})
	if !isGrid(out) || widest > 80 {
		t.Fatalf("not a grid at 80:\n%s", out)
	}
	rows := cellsOf(t, out, []string{"DEPLOY", "CHANGE", "RESULT"})
	seen := map[string]bool{}
	for _, cells := range rows {
		if seen[cells[0]] {
			t.Errorf("two deploys are drawn as %q:\n%s", cells[0], out)
		}
		seen[cells[0]] = true
	}
}

// Records cut each field to the one line beside its label, as a grid cuts a
// cell, rather than wrapping it under the label.
func TestARecordIsOneLineAField(t *testing.T) {
	tbl := deploysTable(2)
	out, widest := renderWidth(t, tbl, Options{Width: 80, Screen: true})
	if isGrid(out) {
		t.Fatalf("a grid at 80:\n%s", out)
	}
	if widest > 80 {
		t.Errorf("a line runs to %d:\n%s", widest, out)
	}
	labels := []string{"service", "status", "image", "config", "pipeline", "command", "message", "size", "cpu", "age"}
	blocks := strings.Split(out, "\n\n")
	if len(blocks) != 2 {
		t.Fatalf("%d blocks for two rows:\n%s", len(blocks), out)
	}
	for _, block := range blocks {
		lines := strings.Split(block, "\n")
		if len(lines) != 1+len(labels) {
			t.Errorf("%d lines for a heading and %d fields:\n%s", len(lines), len(labels), block)
			continue
		}
		for i, label := range labels {
			if !strings.HasPrefix(lines[i+1], "    "+label+" ") {
				t.Errorf("line %d is not the %s field beside its label: %q", i+1, label, lines[i+1])
			}
		}
	}
	for _, want := range []string{"    config    /srv/…/", "    pipeline  ci.example.invalid/…/", "    size      37.0 MiB"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

// Wrapped, a table is drawn the old layout: every value wraps inside its column,
// a row keeps all the lines of its cells, and a rule parts the rows when any of
// them takes more than one. --no-trunc and W give it. A path or a URL is broken
// between its segments, which is how every wrapped text breaks one now
// (separatorCut), and these frames hold it so.
func TestWrappedATableIsDrawnAsItAlwaysWas(t *testing.T) {
	const paths = `PATH                                                        SIZE  USE%  MODIFIED
/Users/ada/work/platform/services/orbit-api/internal/    4.0 KiB    0%        0d
handlers/v2/session_handler_00_test.go
────────────────────────────────────────────────────────────────────────────────
/Users/ada/work/platform/services/orbit-worker/          4.9 KiB   13%        1d
internal/handlers/v2/token_handler_01_test.go
────────────────────────────────────────────────────────────────────────────────
/Users/ada/work/platform/services/billing-gateway/       5.8 KiB   26%        2d
internal/handlers/v2/webhook_handler_02_test.go
────────────────────────────────────────────────────────────────────────────────
/Users/ada/work/platform/services/identity-broker/       6.7 KiB   39%        3d
internal/handlers/v2/invoice_handler_03_test.go
`
	const records = `  dep_01JFZK3Q8F7M2N4P6R8T0V1000XA
    service   orbit-api
    status    ok
    image
      registry.example.invalid/platform/
      orbit-api@sha256:003f2ab7c9d1e0f4a6b8c2d5e7f9a1b3c5d7e9f0a2b4c6d8e0091c
    config
      /srv/releases/2026/12/orbit-api/config/overlays/production/eu-west-1/
      values-00.yaml
    pipeline
      https://ci.example.invalid/platform/orbit-api/-/pipelines/184400/jobs/
      998100?ref=main
    command   helm upgrade --install orbit-api ./charts/orbit-api -n
              prod-eu-west-1 -f values-00.yaml --atomic --timeout 10m
    message   fix(api): retry the upstream token exchange when the identity
              provider answers 503 during key rotation
    size      37.0 MiB
    cpu       0%
    age       1h

  dep_01JFZK3Q8F7M2N4P6R8T0V1037XA
    service   orbit-worker
    status    ok
    image
      registry.example.invalid/platform/
      orbit-worker@sha256:013f2ab7c9d1e0f4a6b8c2d5e7f9a1b3c5d7e9f0a2b4c6d8e0791c
    config
      /srv/releases/2026/12/orbit-worker/config/overlays/production/us-east-2/
      values-01.yaml
    pipeline
      https://ci.example.invalid/platform/orbit-worker/-/pipelines/184401/jobs/
      998103?ref=main
    command   helm upgrade --install orbit-worker ./charts/orbit-worker -n
              prod-us-east-2 -f values-01.yaml --atomic --timeout 10m
    message   feat(worker): batch the outbound webhooks per tenant so a slow
              receiver no longer stalls the whole queue
    size      50.0 MiB
    cpu       17%
    age       4h
`
	const commits = `HASH     SUBJECT                                               AUTHOR
7ede492  fix(api): retry the upstream token exchange when the  Ada Lovelace
         identity provider answers 503 during key rotation
────────────────────────────────────────────────────────────────────────────────
7edf495  feat(worker): batch the outbound webhooks per tenant  Grace Hopper
         so a slow receiver no longer stalls the whole queue
────────────────────────────────────────────────────────────────────────────────
7ee0498  chore(deps): bump the postgres driver to pick up the  Katherine Johnson
         fix for prepared statements across a failover
────────────────────────────────────────────────────────────────────────────────
7ee149b  perf(search): cache the analyzer per index instead    Ada Lovelace
         of rebuilding it on every query
────────────────────────────────────────────────────────────────────────────────
7ee249e  revert: "feat(billing): prorate seat changes          Grace Hopper
         mid-cycle" — finance asked to hold it until January
1 column hidden to fit: When
`
	const roles = `ROLE    FROM                           AGENT   TTL  GRANTS
dev     yours                          claude  8h   kv.get app/db-password
        (~/.config/rta/config.yaml)                 pg.query --profile staging
                                                    note.add
────────────────────────────────────────────────────────────────────────────────
oncall  the team's                     —       2h   sys
        (~/work/platform/                           kube.pod.list --profile
        .rta-policy.yaml)                           prod-eu-west-1
                                                    kv.get
                                                    ops/pagerduty-routing-key
                                                    git.log
────────────────────────────────────────────────────────────────────────────────
review  yours                          codex   30m  git
        (~/.config/rta/config.yaml)
`
	const cursor = `  PATH                                  SIZE  USE%  MODIFIED
  /Users/ada/work/platform/          4.0 KiB    0%        0d
  services/orbit-api/internal/
  handlers/v2/
  session_handler_00_test.go
  ----------------------------------------------------------
> /Users/ada/work/platform/          4.9 KiB   13%        1d
  services/orbit-worker/internal/
  handlers/v2/
  token_handler_01_test.go
  ----------------------------------------------------------
  /Users/ada/work/platform/          5.8 KiB   26%        2d
  services/billing-gateway/
  internal/handlers/v2/
  webhook_handler_02_test.go
`
	for _, tc := range []struct {
		name string
		v    view.View
		opts Options
		want string
	}{
		{"paths", pathsTable(4), Options{Width: 80, Screen: true}, paths},
		{"records", deploysTable(2), Options{Width: 80, Screen: true}, records},
		{"commits", commitsTable(), Options{Width: 80, Screen: true}, commits},
		{"roles", rolesTable(), Options{Width: 80, Screen: true}, roles},
		{"ascii beside a cursor", pathsTable(3), Options{Width: 60, Screen: true, ASCII: true, Cursor: true, Highlight: RowMark{Row: 2}}, cursor},
	} {
		var buf bytes.Buffer
		o := tc.opts
		o.Format, o.NoColor, o.Wrap = Pretty, true, true
		if err := Render(&buf, tc.v, o); err != nil {
			t.Fatal(err)
		}
		if got := buf.String(); got != tc.want {
			t.Errorf("%s: drawn\n%s\nwant\n%s", tc.name, got, tc.want)
		}
	}
}

// A pipe with no width joins a cell's lines unless the person asked for them:
// asked to wrap, it has no width to wrap to, and keeps each line of a cell under
// the one before, ruled apart, as a pipe drew every table before a row was a
// line. --wide joins them as it does at a width.
func TestAPipeKeepsACellsLinesOnlyWhereTheyWereAskedFor(t *testing.T) {
	const kept = `ROLE    FROM                                           AGENT   TTL  GRANTS
dev     yours (~/.config/rta/config.yaml)              claude  8h   kv.get app/db-password
                                                                    pg.query --profile staging
                                                                    note.add
──────────────────────────────────────────────────────────────────────────────────────────────────────────
oncall  the team's (~/work/platform/.rta-policy.yaml)  —       2h   sys
                                                                    kube.pod.list --profile prod-eu-west-1
                                                                    kv.get ops/pagerduty-routing-key
                                                                    git.log
──────────────────────────────────────────────────────────────────────────────────────────────────────────
review  yours (~/.config/rta/config.yaml)              codex   30m  git
`
	for _, tc := range []struct {
		name   string
		opts   Options
		joined bool
	}{
		{"plain", Options{}, true},
		{"wrapped", Options{Wrap: true}, false},
		{"wide", Options{Wide: true}, true},
		{"wide and wrapped", Options{Wide: true, Wrap: true}, true},
	} {
		var buf bytes.Buffer
		o := tc.opts
		o.Format, o.NoColor, o.Screen = Pretty, true, true
		if err := Render(&buf, rolesTable(), o); err != nil {
			t.Fatal(err)
		}
		got := buf.String()
		switch {
		case tc.joined && (strings.Count(got, "\n") != 4 || !strings.Contains(got, "kv.get app/db-password · pg.query --profile staging · note.add")):
			t.Errorf("%s: not a row a line:\n%s", tc.name, got)
		case !tc.joined && got != kept:
			t.Errorf("%s: drawn\n%s\nwant\n%s", tc.name, got, kept)
		}
	}
}

// wholeRoles is rolesTable as `rta grant roles` declares it: its grants a list
// whose every line is the point, asked to be read whole, and where each role
// is defined the column a narrow terminal gives up first.
func wholeRoles() view.Table {
	t := rolesTable()
	t.Columns[1].Priority = 1
	t.Columns[4].Whole = true
	return t
}

// A column that asks to be read whole is wrapped in its cell where the others
// are cut, its own lines kept, and its rows ruled apart as any row of several
// lines is: a role's grants cut after the first read as a role of one grant.
func TestAColumnAskedToBeReadWholeIsWrappedWhereTheOthersAreCut(t *testing.T) {
	grants := []string{"kv.get app/db-password", "pg.query --profile staging", "note.add",
		"sys", "kube.pod.list --profile prod-eu-west-1", "kv.get ops/pagerduty-routing-key", "git.log"}
	for _, width := range []int{60, 80} {
		out, widest := renderWidth(t, wholeRoles(), Options{Width: width, Screen: true})
		if !isGrid(out) || widest > width {
			t.Fatalf("at %d, not a grid inside the width:\n%s", width, out)
		}
		lines := strings.Split(out, "\n")
		for _, g := range grants {
			if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasSuffix(l, "  "+g) }) {
				t.Errorf("at %d, the grant %q is not a line of its own:\n%s", width, g, out)
			}
		}
		if strings.Count(out, "────\n") != 2 {
			t.Errorf("at %d, the three roles are not ruled apart:\n%s", width, out)
		}
	}
	// The column given up for the width is the one declared to go first.
	if out, _ := renderWidth(t, wholeRoles(), Options{Width: 60, Screen: true}); !strings.HasSuffix(out, "1 column hidden to fit: From") {
		t.Errorf("at 60, From is not the column hidden:\n%s", out)
	}
	// Cut, From says so; read whole, the grants never do.
	if out, _ := renderWidth(t, wholeRoles(), Options{Width: 80, Screen: true}); !strings.Contains(out, "yours (~/.config/r…") {
		t.Errorf("at 80, From is not cut:\n%s", out)
	}
	tbl := wholeRoles()
	headers := headingsOf(tbl)
	natural := naturalWidths(rowsAsDrawn(tbl, stylesFor(Options{Width: 80})), headers)
	cut := floors(tbl, headers, natural, stylesFor(Options{Width: 80}), 0)
	wrapped := floors(tbl, headers, natural, stylesFor(Options{Width: 80, Wrap: true}), 0)
	if cut[4] != wrapped[4] || cut[1] == wrapped[1] {
		t.Errorf("floors cut %v and wrapped %v: the whole column takes Wrap's floor, and only it", cut, wrapped)
	}
}

// Where nothing is cut, a column asked to be read whole is drawn as every other
// is: a pipe and --wide join its lines on the row's one line, and wrapped, it is
// one more column that wraps.
func TestAColumnAskedToBeReadWholeIsDrawnAsAnyOtherWhereNothingIsCut(t *testing.T) {
	for _, o := range []Options{{Width: 0, Screen: true}, {Width: 80, Screen: true, Wide: true}} {
		out, _ := renderWidth(t, wholeRoles(), o)
		if lines := strings.Count(out, "\n") + 1; lines != 4 || !strings.Contains(out, "kv.get app/db-password · pg.query --profile staging · note.add") {
			t.Errorf("width %d, wide %v: not a row a line:\n%s", o.Width, o.Wide, out)
		}
	}
	plain := wholeRoles()
	plain.Columns[4].Whole = false
	for _, width := range []int{60, 80} {
		whole, _ := renderWidth(t, wholeRoles(), Options{Width: width, Screen: true, Wrap: true})
		every, _ := renderWidth(t, plain, Options{Width: width, Screen: true, Wrap: true})
		if whole != every {
			t.Errorf("at %d, wrapped, the whole column is drawn\n%s\nwhere any column is drawn\n%s", width, whole, every)
		}
	}
}

// A value of one word, a generated key, is broken over the lines of its cell
// and never loses a character to an ellipsis, where the prose beside it is cut.
func TestAKeyAskedToBeReadWholeIsBrokenAndNeverCut(t *testing.T) {
	// Put together at run time, as TestBase64IsCutAsATokenAndNotAsAPath's is.
	encoded := strings.Repeat("esvdO9xq3", 3) + "/6XFgDVglY+" + strings.Repeat("Qm9Lm7", 4) + "=="
	tbl := view.Table{Columns: []view.Column{{Name: "For"}, {Name: "Value", Whole: true}, {Name: "Command"}}}
	tbl.Add(view.Plain("a session secret"), view.Plain(encoded), view.Plain("gen token --length 48 --encoding base64 --count 1"))
	out, widest := renderWidth(t, tbl, Options{Width: 70, Screen: true})
	if !isGrid(out) || widest > 70 {
		t.Fatalf("not a grid inside 70:\n%s", out)
	}
	rows := cellsOf(t, out, []string{"FOR", "VALUE", "COMMAND"})
	var value strings.Builder
	for _, cells := range rows {
		value.WriteString(cells[1])
	}
	if value.String() != encoded {
		t.Errorf("the key reads %q over its lines:\n%s", value.String(), out)
	}
	if !strings.Contains(rows[0][2], "…") {
		t.Errorf("the command beside it was not cut:\n%s", out)
	}
}

// Drawn as records, a field asked to be read whole wraps under its label where
// the fields beside it are cut to their line.
func TestAFieldAskedToBeReadWholeWrapsInARecord(t *testing.T) {
	tbl := deploysTable(2)
	for i, c := range tbl.Columns {
		tbl.Columns[i].Whole = c.Name == "Message"
	}
	out, widest := renderWidth(t, tbl, Options{Width: 80, Screen: true})
	if isGrid(out) || widest > 80 {
		t.Fatalf("not records inside 80:\n%s", out)
	}
	for _, want := range []string{
		"    message   fix(api): retry the upstream token exchange when the identity\n              provider answers 503 during key rotation\n",
		"    config    /srv/…/",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

// tabbedTable is lines of code beside the commit each came from, which is where
// a cell holds a tab.
func tabbedTable() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Line", Role: view.RoleTitle},
		{Name: "Text"},
		{Name: "Commit"},
	}}
	t.Add(view.Plain("1"), view.Plain("func main() {"), view.Plain("4830ab62"))
	t.Add(view.Plain("2"), view.Plain("\tif err := run(os.Args[1:], os.Stdout);\terr != nil {"), view.Plain("97f73167"))
	t.Add(view.Plain("3"), view.Plain("\t\tos.Exit(1)"), view.Plain("5d880d70"))
	return t
}

// TestATabInACellIsAsWideAsItIsDrawn holds a tab to what a row was laid out for:
// measured as no cell and drawn as several, it pushed the cells after it out of
// their columns, and the last of them off the edge.
func TestATabInACellIsAsWideAsItIsDrawn(t *testing.T) {
	for _, width := range []int{0, 80, 48} {
		out, widest := renderWidth(t, tabbedTable(), Options{Width: width, Screen: true})
		if strings.Contains(out, "\t") {
			t.Fatalf("a tab was left in the rows at %d:\n%q", width, out)
		}
		if width > 0 && widest > width {
			t.Errorf("drawn %d wide at %d:\n%s", widest, width, out)
		}
		for i, cells := range cellsOf(t, out, []string{"LINE", "TEXT", "COMMIT"}) {
			if want := tabbedTable().Rows[i][2]; cells[2] != want {
				t.Errorf("row %d at %d has %q under its commit, not %q:\n%s", i, width, cells[2], want, out)
			}
		}
	}
	wrapped, widest := renderWidth(t, tabbedTable(), Options{Width: 48, Wrap: true, Screen: true})
	if strings.Contains(wrapped, "\t") || widest > 48 {
		t.Errorf("wrapped, drawn %d wide:\n%q", widest, wrapped)
	}
}

// TestATabIsLaidOutAsWideAsItIsDrawn is the same of every other shape: a line is
// broken for the width it has with its tabs drawn, and holds none of them.
func TestATabIsLaidOutAsWideAsItIsDrawn(t *testing.T) {
	said := strings.Repeat("\tone\ttwo and three", 6)
	fault := view.Errorf("a.b", "%s", said)
	fault.Hint = said
	for name, v := range map[string]view.View{
		"a text":   view.Text{Body: said + "\n" + said},
		"a field":  view.KeyValue{Pairs: []view.Pair{{Key: "line", Value: said}, {Key: "size", Value: "3"}}},
		"a branch": view.Tree{Roots: []view.Node{{Label: "root", Children: []view.Node{{Label: said, Detail: said}}}}},
		"a list":   view.Table{Columns: []view.Column{{Name: "File"}, {Name: "A\tline"}}, Rows: [][]string{{"a.go", said}}},
		"a fault":  fault,
	} {
		for _, width := range []int{80, 40} {
			out, widest := renderWidth(t, v, Options{Width: width, Screen: true})
			if strings.Contains(out, "\t") || widest > width {
				t.Errorf("%s at %d is drawn %d wide:\n%q", name, width, widest, out)
			}
		}
	}
}

// TestATabGoesToTheNextStop holds what is written in columns with tabs to its
// columns, a line of a patch to the lines beside it, and a list of a markdown text
// that is indented with tabs to its own levels.
func TestATabGoesToTheNextStop(t *testing.T) {
	for in, want := range map[string]string{
		"a\tb\nabc\tb":            "a   b\nabc b",
		"abcd\tb":                 "abcd    b",
		"+\tnew\n \told":          "+   new\n    old",
		"\u754c\tb":               "\u754c  b",
		"nothing of the kind\n x": "nothing of the kind\n x",
	} {
		if got := spread(in); got != want {
			t.Errorf("%q is spread as %q, not %q", in, got, want)
		}
	}
	list := view.Text{Markdown: true, Body: "1.\tone\n\t-\tunder it\n2.\ttwo\n"}
	asBlanks := view.Text{Markdown: true, Body: "1.  one\n    - under it\n2.  two\n"}
	got, _ := renderWidth(t, list, Options{Width: 60, Screen: true})
	want, _ := renderWidth(t, asBlanks, Options{Width: 60, Screen: true})
	if got != want {
		t.Errorf("a list indented with tabs is drawn\n%s\nand with blanks\n%s", got, want)
	}
}

// TestAPipeIsWrittenTheTabsOfAText holds a text to its bytes where nothing asked
// for a width: `rta git diff > x.patch` is owed a patch that applies.
func TestAPipeIsWrittenTheTabsOfAText(t *testing.T) {
	body := "-\tone\n+\ttwo"
	if out, _ := renderWidth(t, view.Text{Body: body}, Options{}); out != body {
		t.Errorf("a pipe was written %q for %q", out, body)
	}
}
