package tui

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/render/theme/themetest"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// topBorder is the top border of a tile as text.
func topBorder(t tile, width int) string {
	head, _, _ := strings.Cut(plain(renderTile(t, width, 6, false, false)), "\n")
	return head
}

// keptSince is a tile drawn from an answer that was current at at, which is a time
// of today so the head says it without its day.
func keptSince(t tile, v view.View, failed bool) tile {
	t.kept = &keptAnswer{view: v, at: time.Now(), failed: failed}
	if failed {
		t.err = view.Errorf("x.conn.timeout", "no answer in 5s")
	} else {
		t.view = v
	}
	return t
}

func stampOf(t tile) string { return t.kept.at.Local().Format("15:04") }

var (
	sysTile = tile{cap: plugin.Capability{ID: "sys.overview", Title: "System"},
		view: pairsOf("status", "warn — memory pressure", "disk", "ok — 61% of 1.0 TB", "mem", "warn — 29.8/32.0 GiB")}
	agentTile = tile{cap: plugin.Capability{ID: "agent.overview", Title: "Agents"},
		view: pairsOf("status", "warn — 2 waiting", waitingKey, "2 — w to answer", "needs grant", "warn — 4 refused")}
	pgTile = tile{cap: plugin.Capability{ID: "pg.overview", Title: "Postgres"}, profile: "staging"}
)

// A head says, in this order of what it keeps longest: which capability this is
// and against which environment, that its answer failed, when it was current, what
// a person calls it, and the longer words for how it is. A plugin writes its own
// title, and may call itself what it likes, so the title never costs the id or
// the profile a cell.
func TestATilesHeadGivesUpItsPartsInOrder(t *testing.T) {
	deploys := tile{cap: plugin.Capability{ID: "relay.deploy.list"}, view: statusTable([]string{"a", "ok"}, []string{"b", "failed"})}
	failed := keptSince(pgTile, pairsOf("status", "ok", "version", "16.4"), true)
	old := keptSince(pgTile, pairsOf("status", "ok", "version", "16.4"), false)
	paused := tile{cap: pgTile.cap, profile: "staging", err: refused(), refused: credentialRefusals}
	long := failed
	long.profile = "staging-eu-west-1"
	at := stampOf(failed)
	pulls := tile{cap: plugin.Capability{ID: "forge.pr.list", Title: "Pull requests", Inputs: []plugin.Field{{Name: "repo", Type: plugin.String},
		{Name: "draft", Type: plugin.Bool}, {Name: "label", Type: plugin.StringSlice}, {Name: "limit", Type: plugin.Int}, {Name: "token", Type: plugin.Secret}}},
		values: map[string]any{"repo": "acme/billing", "token": "hunter2"}, view: statusTable([]string{"a", "failed"})}
	pinned := pulls
	pinned.profile = "staging"
	many := pulls
	many.values = map[string]any{"draft": true, "label": []string{"security", "dependencies", "documentation"}}
	deep := pulls
	deep.values = map[string]any{"repo": "acme-corporation/platform-services/billing-web"}
	draft := pulls
	draft.values = map[string]any{"repo": "acme/billing", "draft": true}
	deepFine := deep
	deepFine.view = nil
	named := deepFine
	named.values = map[string]any{"repo": "acme/the-billing-service-of-2026"}
	folder := deepFine
	folder.values = map[string]any{"repo": "acme-corporation/platform-services/billing-web/"}
	bare := deep
	bare.cap.Title, bare.view = "", nil
	capped := pulls
	capped.values = map[string]any{"limit": 50}
	stale := keptSince(pulls, pulls.view, true)
	fine := pulls
	fine.view = nil
	for _, tc := range []struct {
		name  string
		tile  tile
		width int
		// left and right are what the border says on each side, @ the time of the answer.
		left, right string
	}{
		{"a page and what is wrong with it", sysTile, 60, "● System  sys.overview", "memory pressure"},
		{"the longer words go first", sysTile, 38, "● System  sys.overview", "warn"},
		{"then the title", sysTile, 30, "● sys.overview", "warn"},
		{"and the word before the id", sysTile, 22, "● sys.overview", ""},

		{"no title", deploys, 60, "● relay.deploy.list", "failed"},
		{"no title, a long id", deploys, 38, "● relay.deploy.list", "failed"},
		{"a long id and no room for a word", deploys, 30, "● relay.deploy.list", ""},
		{"a long id and no room for a dot", deploys, 24, "relay.deploy.list", ""},

		{"calls waiting", agentTile, 60, "● Agents  agent.overview", "● 2 waiting"},
		{"calls waiting outlive the title", agentTile, 38, "● agent.overview", "● 2 waiting"},
		{"and the end of the id, as they did", agentTile, 30, "agent.ove…", "● 2 waiting"},

		{"a failed refresh", failed, 72, "● Postgres  pg.overview  staging", "as of @ · refresh failed"},
		{"a failed refresh, briefer", failed, 60, "● Postgres  pg.overview  staging", "@ · failed"},
		{"the title goes before the time", failed, 48, "● pg.overview  staging", "@ · failed"},
		{"the time goes before the profile", failed, 38, "● pg.overview  staging", "failed"},
		{"and the note before the profile", failed, 30, "● pg.overview  staging", ""},
		{"a long profile loses its end", long, 44, "● pg.overview  staging-eu-we…", "failed"},
		{"a profile down to a letter", failed, 24, "● pg.overview  s…", ""},
		{"and none, not an id that looks cut", failed, 23, "● pg.overview", ""},

		{"an old answer", old, 60, "● Postgres  pg.overview  staging", "as of @"},
		{"an old answer, briefer", old, 48, "● Postgres  pg.overview  staging", "@"},
		{"an old answer without its title", old, 38, "● pg.overview  staging", "@"},

		{"what its entry asks about", pulls, 72, "● Pull requests  forge.pr.list  repo acme/billing", "failed"},
		{"without the name of its input beside a title", pulls, 60, "● Pull requests  forge.pr.list  acme/billing", "failed"},
		{"which it outlives", pulls, 52, "● forge.pr.list  repo acme/billing", "failed"},
		{"and the word", pulls, 42, "● forge.pr.list  repo acme/billing", ""},
		{"and is the shorter for", pulls, 38, "● forge.pr.list  acme/billing", ""},
		{"but not when the answer was current, beside its last part", stale, 49, "● forge.pr.list  …/billing", "@ · failed"},
		{"which goes before that", stale, 42, "● forge.pr.list", "@ · failed"},
		{"down to its last part", pulls, 33, "● forge.pr.list  …/billing", ""},
		{"and goes before the id", pulls, 31, "● forge.pr.list", "failed"},
		{"beside a profile", pinned, 60, "● forge.pr.list  staging  repo acme/billing", "failed"},
		{"which it goes before", pinned, 40, "● forge.pr.list  staging", "failed"},
		{"with nothing on the right", fine, 60, "Pull requests  forge.pr.list  repo acme/billing", ""},
		{"a path loses its beginning", deep, 48, "● forge.pr.list  …ces/billing-web", "failed"},
		{"the name of its input before that", bare, 70, "forge.pr.list  acme-corporation/platform-services/billing-web", ""},
		{"but its last part is whole beside a title", deepFine, 52, "Pull requests  forge.pr.list  …es/billing-web", ""},
		{"down to the slash", deepFine, 50, "Pull requests  forge.pr.list  …/billing-web", ""},
		{"and no further", deepFine, 49, "forge.pr.list  …tform-services/billing-web", ""},
		{"nor to the slash it ends on", folder, 50, "forge.pr.list  …tform-services/billing-web/", ""},
		{"a last part that is long itself", named, 42, "forge.pr.list  …ing-service-of-2026", ""},
		{"a path that is not all of it", draft, 60, "● forge.pr.list  repo acme/billing · draft", "failed"},
		{"keeps the rest", draft, 50, "● forge.pr.list  …e/billing · draft", "failed"},
		{"with a title too", deep, 72, "● Pull requests  forge.pr.list  …orm-services/billing-web", "failed"},
		{"a number keeps the name of its input", capped, 50, "● forge.pr.list  limit 50", "failed"},
		{"more than there is room for", many, 72, "● Pull requests  forge.pr.list  draft · label security d…", "failed"},

		{"a credential refused", paused, 60, "● Postgres  pg.overview  staging", "credentials refused"},
		{"a credential refused, briefer", paused, 48, "● Postgres  pg.overview  staging", "paused"},
		{"words that never fit", tile{cap: pgTile.cap, view: pairsOf("db", "answered, and refused — denied")}, 40, "● Postgres  pg.overview", ""},
		{"a failed run", tile{cap: pgTile.cap, err: timedOut()}, 48, "● Postgres  pg.overview", "failed"},
		{"loading", tile{cap: pgTile.cap}, 48, "Postgres  pg.overview", ""},
		{"nothing graded", tile{cap: pgTile.cap, view: pairsOf("version", "16.4")}, 48, "Postgres  pg.overview", ""},
		{"fine", tile{cap: pgTile.cap, view: pairsOf("status", "ok", "version", "16.4")}, 48, "● Postgres  pg.overview", ""},
	} {
		right := strings.ReplaceAll(tc.right, "@", at)
		if right != "" {
			right = " " + right + " "
		}
		fill := tc.width - lipgloss.Width(tc.left) - lipgloss.Width(right) - 6
		want := "╭─ " + tc.left + " " + strings.Repeat("─", fill) + right + "─╮"
		if got := topBorder(tc.tile, tc.width); got != want {
			t.Errorf("%s, %d cells:\n got %s\nwant %s", tc.name, tc.width, got, want)
		}
	}
}

// The two panels of a row are a cell apart in an odd window, and the lists of two
// repositories side by side were one with its title and one without.
func TestTwoTilesOfARowAreCalledTheSame(t *testing.T) {
	pulls := plugin.Capability{ID: "github.pr.list", Title: "Pull requests", Inputs: []plugin.Field{{Name: "repo", Type: plugin.String}}}
	for _, repo := range []string{"acme-platform/web", "acme-platform/web-plugins"} {
		for _, width := range []int{59, 60} {
			head := tile{cap: pulls, values: map[string]any{"repo": repo}, view: statusTable([]string{"a", "ok"})}.head(time.Now()).fit(width)
			if head.Title != "Pull requests" || !strings.HasSuffix(head.About, repo[strings.Index(repo, "/"):]) {
				t.Errorf("%s in %d cells is called %+v", repo, width, head)
			}
		}
	}
}

// The word for the grade has the grade's colour beside what the tile is about as well.
func TestTheWordOfATileAboutSomethingIsColoured(t *testing.T) {
	about := tile{cap: plugin.Capability{ID: "forge.pr.list", Inputs: []plugin.Field{{Name: "repo", Type: plugin.String}}},
		values: map[string]any{"repo": "acme/billing"}, view: statusTable([]string{"a", "failed"})}
	if head := about.head(time.Now()).fit(72); head.About != "repo acme/billing" || head.Right != "failed" || head.RightGrade != gradeBad {
		t.Errorf("the head is %+v", head)
	}
}

// What a tile says of itself is not given up for what it is about: rows from an hour ago
// under a border that only says there is no answer read as the rows of now.
func TestWhatATileIsAboutTakesNothingFromItsState(t *testing.T) {
	stale := tileHead{id: "share.usage", about: "host nas", notes: [3]string{"as of 01:01 · no answer yet", "as of 01:01 · no answer", "no answer"}, least: "no answer"}
	plain := stale
	plain.about = ""
	said := 0
	for width := 20; width < 90; width++ {
		head, want := stale.fit(width), plain.fit(width)
		if head.Right != want.Right {
			t.Errorf("in %d cells it says %q for %q", width, head.Right, want.Right)
		}
		if head.About != "" {
			said++
		}
	}
	if said == 0 {
		t.Error("premise: no width has room for what it is about")
	}
}

// The words on the right are the answer's: those of its `status` line where they
// are about the worst thing in it, and otherwise the verdict of the worst fact.
// Never the name rta has for a grade.
func TestTheWordOfAHeadIsTheAnswersOwn(t *testing.T) {
	note := view.Table{Columns: []view.Column{{Name: "Note"}, {Name: "Due", Kind: view.KindStatus}},
		Rows: [][]string{{"Rotate the signing key", "WARN soon · Dec 24"}}}
	disks := view.Table{Columns: []view.Column{{Name: "Mount"}, {Name: "Use%", Kind: view.KindUsage}}, Rows: [][]string{{"/", "93%"}}}
	worse := view.Sections{Items: []view.Section{
		{Title: "Status", View: pairsOf("status", "warn — one replica behind")}, {Title: "Pods", View: statusTable([]string{"a", "CrashLoopBackOff"})}}}
	several := view.Sections{Items: []view.Section{
		{Title: "East", View: pairsOf("status", "fail — no leader")}, {Title: "West", View: pairsOf("status", "warn — one replica behind")}}}
	for name, tc := range map[string]struct {
		v    view.View
		want string
	}{
		"the worst of several status lines":     {several, "no leader"},
		"the status line's words":               {pairsOf("status", "fail — no route, no dns", "route", "fail — none"), "no route, no dns"},
		"a status that is its own word":         {pairsOf("status", "sealed — 0 of 1 key shares given"), "sealed"},
		"a status with no words":                {pairsOf("status", "warn", "mem", "warn — 29.8/32.0 GiB"), "warn"},
		"no status line":                        {pairsOf("daemon", "did not answer — refused"), "did not answer"},
		"a list":                                {statusTable([]string{"a", "pending"}, []string{"b", "failed"}), "failed"},
		"a verdict behind the word it is under": {note, "soon"},
		"a number":                              {disks, "high"},
		"something worse than the status line":  {worse, "CrashLoopBackOff"},
		"a partial answer":                      {view.Text{Body: "x", Warnings: []view.Error{{Code: "x.partial", Message: "one namespace was not listed"}}}, "partial"},
	} {
		head := topBorder(tile{cap: plugin.Capability{ID: "x.y"}, view: tc.v}, 60)
		if !strings.HasSuffix(head, "─ "+tc.want+" ─╮") {
			t.Errorf("%s: the head is %s, want it to end with %q", name, head, tc.want)
		}
	}
}

// oldNote is the right-hand side a tile's top border had before it had a dot, a
// title or a word for its grade, for a border width cells wide.
func oldNote(t tile, width int) string {
	title := lipgloss.Width(t.cap.ID)
	if t.profile != "" {
		title += 2 + lipgloss.Width(t.profile)
	}
	note := ""
	if n := waitingCalls(t.view); n > 0 {
		note = "● 2 waiting"
	}
	if t.kept != nil {
		forms := []string{"as of " + stampOf(t), stampOf(t)}
		if t.kept.failed {
			forms = []string{"as of " + stampOf(t) + " · refresh failed", "as of " + stampOf(t) + " · failed", stampOf(t) + " · failed"}
		}
		for _, note = range forms {
			if width-lipgloss.Width(note)-9 >= title {
				break
			}
		}
	}
	if note != "" && width-lipgloss.Width(note)-9 < 8 {
		return ""
	}
	return note
}

// The parts of a head are told apart by their colours: the name a person reads
// is the pane's, the id is muted, the profile is its own, and the dot and the
// word are the grade's.
func TestTheHeadOfATileIsDrawnInTheColoursOfItsParts(t *testing.T) {
	pinned := sysTile
	pinned.profile, pinned.color = "prod", "#dd3333"
	head, _, _ := strings.Cut(renderTile(pinned, 72, 6, false, false), "\n")
	warn := colourOf(t, theme.WarnText)
	for part, want := range map[string]string{
		"● ": warn, "System": colourOf(t, theme.PanelTitle), "  sys.overview": colourOf(t, theme.Subtle),
		"  prod": "38;2;221;51;51", "memory pressure": warn,
	} {
		if got := fgBefore(t, head, part); got != want {
			t.Errorf("%q is drawn in %s, want %s", part, got, want)
		}
	}
	if !strings.Contains(theme.PanelTitle.Render("System"), "\x1b[1") {
		t.Fatal("a pane's name is not bold, so this says nothing")
	}
	if !strings.Contains(head, theme.PanelTitle.Render("System")) {
		t.Errorf("the title is not drawn as a pane's name is: %q", head)
	}

	// Focus takes the border's colour, and the dot and the word still say how it is.
	selected, _, _ := strings.Cut(renderTile(sysTile, 60, 6, true, false), "\n")
	if got, want := borderOf(t, selected), colourOf(t, lipgloss.NewStyle().Foreground(theme.Primary)); got != want {
		t.Errorf("the selected tile's border is %s, want the focus colour %s", got, want)
	}
	for _, part := range []string{"● ", "memory pressure"} {
		if got := fgBefore(t, selected, part); got != warn {
			t.Errorf("%q of the selected tile is drawn in %s, want %s", part, got, warn)
		}
	}

	// An answer that is no longer current does not get to be green.
	old := keptSince(tile{cap: sysTile.cap}, pairsOf("status", "ok"), false)
	if got, want := fgBefore(t, renderTile(old, 60, 6, false, false), "● "), colourOf(t, theme.Subtle); got != want {
		t.Errorf("the dot of an old answer that was fine is %s, want it muted", got)
	}
	if got, want := fgBefore(t, renderTile(tile{cap: sysTile.cap, view: pairsOf("status", "ok")}, 60, 6, false, false), "● "),
		colourOf(t, theme.Grade(view.GradeOK)); got != want {
		t.Errorf("the dot of a tile that is fine is %s, want %s", got, want)
	}
}

// The dot and the word are grades and follow the `status:` setting, as the border
// does; the count of calls waiting is a request and keeps its colour. Where a
// grade has no colour, a dot that is bad is a cross, so it and one that warns are
// still told apart.
func TestTheHeadOfATileFollowsTheSetting(t *testing.T) {
	bad := tile{cap: plugin.Capability{ID: "x.y"}, err: timedOut()}
	fine := tile{cap: plugin.Capability{ID: "x.y"}, view: pairsOf("status", "ok")}
	topOf := func(tl tile, heavy bool) string {
		head, _, _ := strings.Cut(renderTile(tl, 60, 6, false, heavy), "\n")
		return head
	}
	themetest.Each(t, func(t *testing.T, mode theme.Grades) {
		cross := "● "
		if mode == theme.GradesOff {
			cross = "✗ "
		}
		for _, tc := range []struct {
			head, part string
			kind       view.Grade
		}{
			{topOf(fine, false), "● ", view.GradeOK},
			{topOf(sysTile, false), "● ", view.GradeWarn},
			{topOf(sysTile, false), "memory pressure", view.GradeWarn},
			{topOf(bad, false), cross, view.GradeFail},
			{topOf(bad, false), "failed", view.GradeFail},
		} {
			if got, want := themetest.ColourBefore(t, tc.head, tc.part), themetest.Drawn(mode, tc.kind); got != want {
				t.Errorf("%q is drawn in %q under status: %s, want %q: %s", tc.part, got, mode, want, plain(tc.head))
			}
		}
		if got, want := themetest.ColourBefore(t, topOf(agentTile, false), "● 2 waiting"), themetest.ColourOf(theme.WarnText); got != want {
			t.Errorf("the calls waiting are drawn in %q under status: %s, want %q", got, mode, want)
		}
		for name, tc := range map[string]struct {
			tile tile
			want string
		}{"bad": {bad, "╭─ ✗ x.y ─"}, "warned of": {sysTile, "╭─ ● System  "}, "fine": {fine, "╭─ ● x.y ─"}} {
			if head := plain(topOf(tc.tile, true)); !strings.HasPrefix(head, tc.want) {
				t.Errorf("on a terminal without colour a tile that is %s is headed %q, want %q", name, head, tc.want)
			}
		}
	})
}

// A title is a plugin's text, and the words on the right are its answer's: an
// escape sequence in either is not sent to the terminal, and a masked line says
// nothing in the head, whatever its text would have graded.
func TestAHeadHoldsNoEscapeAndNothingMasked(t *testing.T) {
	hostile := tile{cap: plugin.Capability{ID: "x.y", Title: "Sys\x1b]0;owned\x07\x1b[31mtem\nhere"},
		view: pairsOf("status", "warn — \x1b[2Jpressure\x1b]8;;http://192.0.2.1\x07")}
	head, _, _ := strings.Cut(renderTile(hostile, 60, 6, false, false), "\n")
	if strings.Contains(head, "\x1b]") || strings.Contains(head, "\x07") || strings.Contains(head, "\x1b[2J") || strings.Contains(head, "\x1b[31m") {
		t.Errorf("an escape sequence reached the head: %q", head)
	}
	if want := "╭─ ● System here  x.y ─"; !strings.HasPrefix(plain(head), want) || !strings.HasSuffix(plain(head), "─ pressure ─╮") {
		t.Errorf("the head is %q", plain(head))
	}

	masked := pairsOf("token", "expired hunter2", "version", "16.4")
	masked.Redacted = []string{"token"}
	if got, want := topBorder(tile{cap: plugin.Capability{ID: "x.y"}, view: masked}, 40), "╭─ x.y ────────────────────────────────╮"; got != want {
		t.Errorf("a masked line reached the head:\n got %s\nwant %s", got, want)
	}
	named := statusTable([]string{"a", "failed"})
	named.Redacted = []string{"Status"}
	if got, want := topBorder(tile{cap: plugin.Capability{ID: "x.y"}, view: named}, 40), "╭─ x.y ────────────────────────────────╮"; got != want {
		t.Errorf("a masked column reached the head:\n got %s\nwant %s", got, want)
	}
}
