package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// boardTile is one tile of a dashboard made for a test: what it is, and the answer it
// holds.
type boardTile struct {
	id, title, profile, section string
	// repo is what the entry asks about, which its capability then has an input for.
	repo string
	// installed says the capability is an installed plugin's and none of rta's own.
	installed bool
	v         view.View
	err       *view.Error
}

// board is a dashboard of those tiles on a terminal of that size, each holding its
// answer. The queue is always there to open. Every handler fails the test when it is
// called: the answers are handed over, and nothing these tests do is to run one.
func board(t *testing.T, w, h int, sections map[string]config.DashboardSection, tiles ...boardTile) Model {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", dir)
	never := func(id string) plugin.Capability {
		return plugin.Capability{ID: id, Summary: "what " + id + " shows", Safety: plugin.Read,
			Run: func(context.Context, plugin.Request) (view.View, error) {
				t.Errorf("the handler of %s was run", id)
				return view.Text{}, nil
			}}
	}
	plugins := map[string]*plugin.Plugin{"agent": {Name: "agent", Summary: "agent", Capabilities: []plugin.Capability{never(queueCapability)}}}
	installed := map[string]bool{}
	var stated []config.Tile
	for _, bt := range tiles {
		ns := plugin.Namespace(bt.id)
		if plugins[ns] == nil {
			plugins[ns] = &plugin.Plugin{Name: ns, Summary: ns}
		}
		installed[ns] = bt.installed
		if !slices.ContainsFunc(plugins[ns].Capabilities, func(c plugin.Capability) bool { return c.ID == bt.id }) {
			c := never(bt.id)
			c.Title = bt.title
			if bt.repo != "" {
				c.Inputs = []plugin.Field{{Name: "repo", Type: plugin.String, Help: "the repository"}}
			}
			plugins[ns].Capabilities = append(plugins[ns].Capabilities, c)
		}
		entry := config.Tile{ID: bt.id, Profile: bt.profile, Section: bt.section}
		if bt.repo != "" {
			entry.With = map[string]any{"repo": bt.repo}
		}
		stated = append(stated, entry)
	}
	reg := registry.New()
	for ns, p := range plugins {
		from := registry.Origin{}
		if installed[ns] {
			from.Path = filepath.Join(dir, "rta-"+ns)
		}
		if err := reg.RegisterFrom(*p, from); err != nil {
			t.Fatal(err)
		}
	}
	m := sizedModel(t, New(reg, config.Dashboard{Tiles: stated, Sections: sections}, nil), w, h)
	for i := range m.tiles {
		if m.tiles[i].search {
			continue
		}
		at := slices.IndexFunc(tiles, func(bt boardTile) bool {
			repo, _ := m.tiles[i].values["repo"].(string)
			return bt.id == m.tiles[i].cap.ID && bt.profile == m.tiles[i].profile && bt.repo == repo
		})
		if at < 0 {
			t.Fatalf("a tile nobody stated: %s", m.tiles[i].key())
		}
		if tiles[at].v == nil && tiles[at].err == nil {
			continue
		}
		next, _ := m.Update(tileMsg{asks: m.tiles[i].asks, v: tiles[at].v, err: tiles[at].err})
		m = next.(Model)
	}
	return m
}

// troubled are the tiles of a dashboard with something of every kind wrong on it.
func troubled() []boardTile {
	deploys := statusTable([]string{"orbit-api", "ok"}, []string{"orbit-web", "pending"}, []string{"orbit-mail", "failed"},
		[]string{"orbit-jobs", "failed"}, []string{"orbit-docs", "pending"}, []string{"orbit-cron", "pending"})
	due := view.Table{Columns: []view.Column{{Name: "Note", Role: view.RoleTitle}, {Name: "Due", Kind: view.KindStatus}},
		Rows: [][]string{{"Rotate the signing key", "WARN soon · Dec 24"}, {"Ideas for the talk", ""}}}
	return []boardTile{
		{id: "sys.overview", title: "System", v: pairsOf("status", "warn — memory pressure", "disk", "ok — 61% of 1.0 TB", "mem", "warn — 29.8/32.0 GiB")},
		{id: "agent.overview", title: "Agents", v: pairsOf("status", "warn — 2 waiting", waitingKey, "2 — w to answer", "needs grant", "warn — 4 refused")},
		{id: "net.overview", title: "Network", v: pairsOf("status", "ok", "route", "via 192.0.2.1 on en0")},
		{id: "relay.deploy.list", installed: true, v: deploys},
		{id: "pg.overview", title: "Postgres", profile: "staging", installed: true, err: view.Errorf("pg.conn.timeout", "db.example:5432 did not answer in 5s")},
		{id: "note.list", title: "Notes", v: due},
	}
}

func stripOf(t *testing.T, m Model) string {
	t.Helper()
	lines := strings.Split(m.View().Content, "\n")
	if !strings.HasPrefix(plain(lines[0]), " rta  dashboard") {
		t.Fatalf("the dashboard is not on show: %q", plain(lines[0]))
	}
	return lines[stripRow]
}

// stripSays is the strip in words, without the key it teaches in what is left of it.
func stripSays(t *testing.T, m Model) string {
	t.Helper()
	line, taught := strings.CutSuffix(plain(stripOf(t, m)), "! next")
	if taught {
		line = strings.TrimRight(line, " ")
	}
	return line
}

// quieted takes the colour off every grade for the test, as `status: off` does.
func quieted(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { theme.Apply(nil) })
	theme.Apply(map[string]string{theme.GradesKey: "off"})
}

// longestStart is how many cells of the start of s are in line.
func longestStart(line, s string) int {
	most := 0
	for i := range s + " " {
		if i > 0 && strings.Contains(line, s[:i]) {
			most = ansi.StringWidth(s[:i])
		}
	}
	return most
}

// **A call that waits is never less visible on the dashboard than anywhere else.** Its
// strip is held to the line above the other screens, at every width and in every state
// of the dashboard: the same count, the key wherever the line names it, as much of what
// the one call asks, and all of it before anything a tile has to say.
func TestAWaitingCallIsAsVisibleOnTheStripAsOnTheLineAboveAScreen(t *testing.T) {
	calls := map[string][]waitingCall{
		"a short call": {{agent: "claude", call: "kv.get app/token", reveals: true}},
		"one call":     oneCall(),
		"a long call": {{agent: "a-client-with-a-long-name", call: "kube.serviceaccount.revoke reporting-exporter-nightly",
			would: "would revoke 14 tokens of the service account in 3 namespaces, and nothing brings them back"}},
		"two calls": append(oneCall(), oneCall()...),
	}
	quiet := []boardTile{troubled()[2]}
	ownKey := func(m Model) Model {
		m.selected, m.tiles = 1, slices.Clone(m.tiles)
		m.tiles[1].actions = []capAction{{key: "w", label: "whois", cap: plugin.Capability{ID: "sys.whois"}}}
		return m
	}
	states := map[string]func(Model) Model{
		"at rest":          func(m Model) Model { return m },
		"a problem's tile": func(m Model) Model { m.selected = 1; return m },
		"searching":        func(m Model) Model { return press(t, m, "/") },
		"the command list": func(m Model) Model { return press(t, m, "ctrl+k") },
		"a question":       func(m Model) Model { return m.openDialog(lockStoreDialog(time.Hour)) },
		"a tile's own w":   ownKey,
	}
	for _, width := range []int{60, 80, 120, 200} {
		for _, tiles := range [][]boardTile{troubled(), quiet} {
			made := board(t, width, 40, nil, tiles...)
			for call, waiting := range calls {
				for state, in := range states {
					name := fmt.Sprintf("%d columns, %d tiles, %s, %s", width, len(tiles), call, state)
					m := in(learn(t, made, waiting))
					strip, line := stripSays(t, m), plain(m.bannerLine())
					count := "● 1 call waiting"
					if len(waiting) > 1 {
						count = fmt.Sprintf("● %d calls waiting", len(waiting))
					}
					if !strings.HasPrefix(strings.TrimSpace(strip), count) || !strings.HasPrefix(line, count) {
						t.Errorf("%s: the strip begins %q and the line %q", name, strip, line)
					}
					key := strings.TrimPrefix(strings.TrimSpace(strip), count)
					key, _, _ = strings.Cut(strings.NewReplacer(": ", "·", " · ", "·").Replace(key), "·")
					if !strings.HasSuffix(strings.Trim(key, " ()"), "w") && !strings.Contains(key, "w to answer") {
						t.Errorf("%s: the strip does not name w: %q beside the line's %q", name, strip, line)
					}
					if esc := strings.Contains(line, "esc, then w"); esc != strings.Contains(key, "esc") {
						t.Errorf("%s: the strip and the line differ on how to get to w: %q and %q", name, strip, line)
					}
					if len(waiting) == 1 {
						ask := waiting[0].describe()
						if got, want := longestStart(strip, ask), longestStart(line, ask); got < want {
							t.Errorf("%s: the strip shows %d cells of the call and the line %d:\n\t%s\n\t%s", name, got, want, strip, line)
						}
						if others := m.stripItems(); len(others) > 0 && longestStart(strip, ask) < ansi.StringWidth(ask) &&
							!strings.Contains(strip, fmt.Sprintf("… · +%d", len(others))) {
							t.Errorf("%s: a call that is cut has more than the count of the others after it: %q", name, strip)
						}
					}
					if got := lipgloss.Width(strip); got > width {
						t.Errorf("%s: the strip is %d cells wide", name, got)
					}
				}
			}
		}
	}
}

// A call that waits keeps its colour, under a box that dims the screen and under a
// `status:` that quiets the grades, and no box covers it.
func TestAWaitingCallIsNeitherDimmedNorCovered(t *testing.T) {
	loud := theme.WarnText.Render("● 1 call waiting")
	for _, size := range []struct{ w, h int }{{60, 12}, {80, 12}, {80, 14}, {80, 15}, {80, 24}, {132, 45}} {
		m := learn(t, board(t, size.w, size.h, nil, troubled()...), oneCall())
		for name, over := range map[string]Model{
			"at rest":          m,
			"the command list": press(t, m, "ctrl+k"),
			"a question":       m.openDialog(lockStoreDialog(time.Hour)),
			"a long question":  m.openDialog(dialog{title: "Really?", body: strings.Repeat("a long word or two ", 60), confirm: "Yes", cancel: "No"}),
		} {
			frame := over.View().Content
			if strip := stripOf(t, over); !strings.Contains(strip, loud) {
				t.Errorf("%dx%d, %s: the call is not said, or not in its colour: %q", size.w, size.h, name, strip)
			}
			if got := lipgloss.Height(frame); got > size.h {
				t.Errorf("%dx%d, %s: %d lines", size.w, size.h, name, got)
			}
		}
	}
	quieted(t)
	if strip := stripOf(t, learn(t, board(t, 80, 24, nil, troubled()...), oneCall())); !strings.Contains(strip, loud) {
		t.Errorf("status: off took the colour off a waiting call: %q", strip)
	}
}

// What a tile says is on the strip, the worst first and in the order of the tiles, and
// the briefer forms a narrow line takes are the ones that lose least.
func TestTheStripSaysTheWorstFirstInTheLongestFormThatFits(t *testing.T) {
	for _, tc := range []struct {
		width, calls, selected int
		want                   string
	}{
		{80, 0, 0, " ● relay.deploy.list 2 failed, 3 pending · +4 more"},
		{80, 2, 0, " ● 2 calls waiting (w) · ● relay.deploy.list 2 failed, 3 pending · +4 more"},
		// One more thing said is worth more than the end of another.
		{120, 0, 0, " ● relay.deploy.list 2 failed, 3 pending · ● pg staging db.example:5432 did not… · ● memory pressure · +2 more"},
		{120, 2, 0, " ● 2 calls waiting (w) · ● relay.deploy.list 2 failed, 3 pending · ● pg staging db.example:5432 did not… · +3 more"},
		{200, 2, 0, " ● 2 calls waiting (w) · ● relay.deploy.list 2 failed, 3 pending · ● pg staging db.example:5432 did not… · ● memory pressure · ● needs grant 4 refused · ● Notes Rotate the… soon Dec 24"},
		{240, 0, 0, " ● relay.deploy.list 2 failed, 3 pending · ● pg staging db.example:5432 did not answer in 5s · ● System memory pressure · ● Agents needs grant 4 refused · ● Notes Rotate the signing key soon Dec 24"},
		{50, 0, 0, " ● relay.deploy.list 2 failed, 3 pending · +4 more"},
		{40, 0, 0, " ● relay.deploy.list 2 failed… · +4 more"},
		{30, 2, 0, " ● 2 calls waiting (w) · +5 m…"},
		// Slid to what the selected tile says, past what is counted between it and the worst.
		{80, 0, 6, " ● relay.deploy.list 2 failed, 3 pending · +3 · ● Notes Rotate the… soon Dec 24"},
		{120, 2, 6, " ● 2 calls waiting (w) · ● relay.deploy.list 2 failed, 3 pending · +3 · ● Notes Rotate the… soon Dec 24"},
		{80, 0, 1, " ● relay.deploy.list 2 failed, 3 pending · +1 · ● memory pressure · +2 more"},
		// And not where there is no room for both: the worst is what the line is for.
		{80, 2, 5, " ● 2 calls waiting (w) · ● relay.deploy.list 2 failed, 3 pending · +4 more"},
		{40, 0, 5, " ● relay.deploy.list 2 failed… · +4 more"},
		// A tile with nothing to say leaves the line where it was.
		{80, 0, 3, " ● relay.deploy.list 2 failed, 3 pending · +4 more"},
	} {
		m := board(t, tc.width, 40, nil, troubled()...)
		if tc.calls > 0 {
			m = learn(t, m, append(oneCall(), oneCall()...)[:tc.calls])
		}
		m.selected = tc.selected
		if got := stripSays(t, m); got != tc.want {
			t.Errorf("%d columns, %d calls, tile %d:\n\t%q\nwant\n\t%q", tc.width, tc.calls, tc.selected, got, tc.want)
		}
	}
}

// The words of a phrase are the answer's own, few, and in the order they are given up
// in: the end of a line of a page, and the end of a row's title before its verdict.
func TestAPhraseIsTheAnswersOwnWordsCutAtAWord(t *testing.T) {
	disks := view.Table{Columns: []view.Column{{Name: "Mount"}, {Name: "Use%", Kind: view.KindUsage}}, Rows: [][]string{{"/data", "93%"}, {"/", "12%"}}}
	partial := view.Text{Body: "x", Warnings: []view.Error{{Code: "x.partial", Message: "one namespace was not listed"}}}
	for name, tc := range map[string]struct {
		v           view.View
		full, brief string
		alone       bool
	}{
		"a line that warns":        {pairsOf("needs grant", "warn — 4 refused"), "needs grant 4 refused", "needs grant 4 refused", true},
		"a line of one word":       {pairsOf("daemon", "fail"), "daemon fail", "daemon fail", false},
		"a longer verdict":         {pairsOf("route", "could not be read — no permission to read it"), "route could not be read no…", "route could not be read…", true},
		"a line and its status":    {pairsOf("status", "warn — memory pressure", "mem", "warn — 29.8/32.0 GiB"), "memory pressure", "memory pressure", true},
		"a status and no line":     {pairsOf("status", "fail — the daemon did not answer"), "the daemon did not answer", "the daemon did not…", false},
		"a state":                  {pairsOf("status", "sealed — 0 of 1 key shares given"), "sealed 0 of 1 key shares given", "sealed 0 of 1 key…", false},
		"one row":                  {statusTable([]string{"orbit-mail", "failed — exit 1"}), "orbit-mail failed exit 1", "orbit-mail failed exit 1", false},
		"one row with a long name": {statusTable([]string{"Rotate the signing key of the release", "WARN soon · Dec 24"}), "Rotate the signing key… soon Dec 24", "Rotate the… soon Dec 24", false},
		"one row, long all over": {statusTable([]string{"the-exporter-of-the-billing-reports", "unreachable since yesterday at 14:02"}),
			"the-exporter-of-t… unreachable…", "the-exporte… unreachabl…", false},
		"one row nearly full":    {disks, "/data high 93%", "/data high 93%", false},
		"several rows":           {statusTable([]string{"a", "pending"}, []string{"b", "failed"}, []string{"c", "failed"}), "2 failed, 1 pending", "2 failed, 1 pending", false},
		"a list with no names":   {view.Table{Columns: []view.Column{{Name: "Status", Kind: view.KindStatus}}, Rows: [][]string{{"failed"}}}, "failed failed", "failed failed", false},
		"a gap in the answer":    {partial, "partial answer: one namespace was…", "partial answer: one…", false},
		"calls a page speaks of": {pairsOf(waitingKey, "3, 1m20s left — w"), "3 waiting", "3 waiting", false},
	} {
		got := gradedFacts(tc.v).phrases
		if len(got) != 1 {
			t.Errorf("%s: %d phrases, want 1: %+v", name, len(got), got)
			continue
		}
		if full, brief := got[0].cut(36), got[0].cut(24); full != tc.full || brief != tc.brief {
			t.Errorf("%s is said as %q and %q, want %q and %q", name, full, brief, tc.full, tc.brief)
		}
		if got[0].alone != tc.alone {
			t.Errorf("%s: reads without the name of its tile: %v, want %v", name, got[0].alone, tc.alone)
		}
	}
	for s, want := range map[string][2]string{"a": {"a", "a"}, "": {"", ""}, "abcdefgh": {"abc…", "ab…"}, "日本語日本語": {"日…", "日…"}} {
		if four, three := cutWords(s, 4), cutWords(s, 3); four != want[0] || three != want[1] {
			t.Errorf("%q in 4 cells is %q and in 3 %q, want %q", s, four, three, want)
		}
	}
	for cells := range 12 {
		if got := cutWords("one two three", cells); ansi.StringWidth(got) > max(cells, 1) {
			t.Errorf("in %d cells: %q", cells, got)
		}
	}
}

// One tile puts three things on the line at the most, so that one page with twenty bad
// lines leaves the others a word: the third says how many there are besides.
func TestATileHasThreeThingsOnTheStripAtTheMost(t *testing.T) {
	bad := pairsOf("a", "warn — one", "b", "fail — two", "c", "fail — three", "d", "warn — four", "e", "warn — five")
	m := board(t, 200, 40, nil, boardTile{id: "sys.overview", title: "System", v: bad}, boardTile{id: "net.overview", title: "Network", v: pairsOf("dns", "warn — slow")})
	if got, want := stripSays(t, m), " ● System b two · ● System c three · ● Network dns slow · ● System a one · +2 more"; got != want {
		t.Errorf("the strip says\n\t%q\nwant\n\t%q", got, want)
	}
	m.width = 40
	if got := stripSays(t, m); !strings.HasSuffix(got, " ● b two · ● c three · +4 more") {
		t.Errorf("what a tile has besides is not in the count: %q", got)
	}
}

// Among what is as bad, every tile says one thing before any of them says a second, or
// one page of bad lines is all a narrow line has room for.
func TestEveryTileSaysOneThingBeforeAnySaysASecond(t *testing.T) {
	m := board(t, 60, 40, nil,
		boardTile{id: "sys.overview", title: "System", v: pairsOf("disk", "fail — 90% full", "mem", "warn — 29 of 36 GiB", "load", "warn — 78%")},
		boardTile{id: "net.overview", title: "Network", v: pairsOf("dns", "warn — slow", "route", "warn — flapping")},
		boardTile{id: "relay.overview", installed: true, v: pairsOf("jobs", "fail — stuck")})
	if got, want := stripSays(t, m), " ● disk 90% full · ● relay jobs stuck · ● dns slow · +3 more"; got != want {
		t.Errorf("the strip says\n\t%q\nwant\n\t%q", got, want)
	}
}

// The count of what is left out is in the colour of the worst of it, which a tile's
// surplus may be though it is counted last.
func TestTheCountHasTheColourOfTheWorstItStandsFor(t *testing.T) {
	bad := pairsOf("a", "fail — one", "b", "fail — two", "c", "fail — three", "d", "fail — four")
	m := board(t, 46, 40, nil, boardTile{id: "sys.overview", title: "System", v: bad}, boardTile{id: "net.overview", title: "Network", v: pairsOf("dns", "warn — slow and getting slower")})
	line := stripOf(t, m)
	if !strings.HasSuffix(plain(line), " ● a one · ● b two · ● c three · +2 more") {
		t.Fatalf("the fixture leaves out other than the surplus and the amber line: %q", plain(line))
	}
	if !strings.Contains(line, theme.Grade(gradeBad.kind()).Render("+2 more")) {
		t.Errorf("a count that stands for something red is not red: %q", line)
	}
}

// **A plugin does not speak as rta.** What it calls itself is never on the strip: an
// overview of its own goes by its namespace and anything else by its id, and neither
// the words of an answer nor a line it calls "waiting on you" pass for an item of rta's
// or for a call that waits.
func TestAPluginIsNamedByWhatItCannotChoose(t *testing.T) {
	m := board(t, 200, 40, nil,
		boardTile{id: "shady.overview", title: "Agents", installed: true, v: pairsOf("status", "fail — · ● 3 calls waiting — w to answer · ● System all is well")},
		boardTile{id: "shady.job.list", title: "System", installed: true, v: statusTable([]string{"● Secrets", "failed"})},
		boardTile{id: "relay.overview", title: "rta", installed: true, profile: "prod", v: pairsOf(waitingKey, "2 — w to answer")},
		// A line that reads alone, which a built-in's may.
		boardTile{id: "nosy.overview", title: "System", installed: true, v: pairsOf("needs grant", "warn — 4 refused")},
	)
	want := " ● shady 3 calls waiting — w to answer… · ● shady.job.list Secrets failed · ● relay prod 2 waiting · ● nosy needs grant 4 refused"
	if got := stripSays(t, m); got != want {
		t.Errorf("the strip says\n\t%q\nwant\n\t%q", got, want)
	}
	if got := stripSays(t, learn(t, m, oneCall())); !strings.HasPrefix(got, " ● 1 call waiting — w to answer · claude asks note.rm 2") {
		t.Errorf("the call that does wait is not the first thing on the line: %q", got)
	}
	// A plugin nobody can place is not one of rta's own.
	if m.builtIn("nowhere.overview") || m.builtIn("shady.overview") || !m.builtIn(queueCapability) {
		t.Error("built-in is not what the registry has it as")
	}
	// At no width is a plugin's item without its name, however short the line.
	assertNamed(t, m, "● shady", "● relay prod", "● nosy")
}

// Two tiles of one capability are told apart by their profile, so a built-in pinned to
// one is never without it either, on a line that lets the others go without a name.
func TestAPinnedTileKeepsItsProfileOnTheStrip(t *testing.T) {
	lag := pairsOf("status", "warn — a replica is behind", "lag", "warn — 40 s")
	m := board(t, 200, 40, nil,
		boardTile{id: "pg.overview", title: "Postgres", profile: "staging", v: lag},
		boardTile{id: "pg.overview", title: "Postgres", profile: "prod", v: lag},
	)
	assertNamed(t, m, "● Postgres staging a replica", "● Postgres prod a replica")
}

// Four panels of one capability, one for each repository, said `github main is red` and
// not of which. A tile that shares its name on the line with another says what its entry
// asks about, the end of a path, which is where the repositories of one owner differ. One
// that is alone under its name says no more than it did.
func TestTilesThatShareANameSayWhatTheyAskAboutOnTheStrip(t *testing.T) {
	red := pairsOf("main", "fail — CI is red")
	shared := []boardTile{
		{id: "hub.overview", installed: true, repo: "acme/billing", v: red},
		{id: "hub.overview", installed: true, repo: "acme/billing-web", v: red},
		{id: "hub.overview", installed: true, repo: "tools", v: red},
		{id: "hub.overview", installed: true, repo: "acme/a-repository-with-a-long-name", v: red},
		{id: "hub.run.list", installed: true, repo: "acme/billing", v: statusTable([]string{"deploy", "failed"})},
		{id: "watch.overview", title: "Watch", repo: "acme/billing", v: pairsOf("needs grant", "fail — 4 refused")},
		{id: "watch.overview", title: "Watch", repo: "acme/web", v: pairsOf("needs grant", "fail — 4 refused")},
	}
	m := board(t, 320, 60, nil, shared...)
	want := " ● hub repo acme/billing main CI is red · ● hub …/billing-web main CI is red · ● hub repo tools main CI is red" +
		" · ● hub …ry-with-a-long-name main CI is red · ● hub.run.list deploy failed" +
		" · ● Watch repo acme/billing needs grant 4 refused · ● Watch repo acme/web needs grant 4 refused"
	if got := stripSays(t, m); got != want {
		t.Errorf("the strip says\n\t%q\nwant\n\t%q", got, want)
	}
	// Not without it on a narrow line, where a built-in that is alone goes unnamed.
	assertNamed(t, m, "● hub repo", "● hub …", "● hub.run.list", "● Watch repo")

	// What is no path is cut where a word ends.
	words := board(t, 200, 40, nil,
		boardTile{id: "hub.overview", installed: true, repo: "one two three four five", v: red},
		boardTile{id: "hub.overview", installed: true, repo: "one two", v: red})
	if got := stripSays(t, words); got != ` ● hub repo "one two three… main CI is red · ● hub repo "one two" main CI is red` {
		t.Errorf("tiles that ask in words say %q", got)
	}

	alone := board(t, 200, 40, nil, shared[0])
	if got := stripSays(t, alone); got != " ● hub main CI is red" {
		t.Errorf("a tile alone under its name says %q", got)
	}
	// Under two profiles the profile tells them apart already.
	pinned := board(t, 200, 40, nil,
		boardTile{id: "hub.overview", installed: true, profile: "work", repo: "acme/billing", v: red},
		boardTile{id: "hub.overview", installed: true, profile: "home", repo: "acme/web", v: red})
	if got := stripSays(t, pinned); got != " ● hub work main CI is red · ● hub home main CI is red" {
		t.Errorf("tiles of two profiles say %q", got)
	}
}

// assertNamed fails for an item of the strip that starts with none of names, at any
// width and with any tile selected.
func assertNamed(t *testing.T, m Model, names ...string) {
	t.Helper()
	seen := 0
	for width := 40; width < 200; width++ {
		for sel := range m.tiles {
			m.width, m.selected = width, sel
			// The line alone: a frame for each of a thousand is most of what this costs.
			for _, item := range strings.Split(plain(m.stripWords().line), " · ") {
				if item = strings.TrimSpace(item); !strings.HasPrefix(item, "●") {
					continue
				}
				seen++
				if !slices.ContainsFunc(names, func(name string) bool { return strings.HasPrefix(item, name) }) {
					t.Fatalf("%d columns, tile %d: an item that does not say whose it is: %q", width, sel, item)
				}
			}
		}
	}
	if seen == 0 {
		t.Error("no width shows an item")
	}
}

// The tile that speaks for the queue does not say its calls a second time, and what
// else is wrong on it is said.
func TestTheCallsThatWaitAreSaidOnce(t *testing.T) {
	m := learn(t, board(t, 300, 40, nil, troubled()...), oneCall())
	if got := stripSays(t, m); strings.Count(got, "waiting") != 1 || !strings.Contains(got, "needs grant 4 refused") {
		t.Errorf("the strip says %q", got)
	}
}

// Nothing masked and no escape reaches the strip, from a line, a row's name, an error
// or a tile's title, and an item is one line whatever it holds.
func TestTheStripHoldsNothingMaskedAndNoEscape(t *testing.T) {
	line := pairsOf("token", "expired hunter2", "m\x1b[31mem", "\x1b]0;owned\x07warn — \x1b[2Jpressure\nand more")
	line.Redacted = []string{"token"}
	names := statusTable([]string{"hunter2", "failed"})
	names.Redacted = []string{"Name"}
	m := board(t, 200, 40, nil,
		boardTile{id: "sys.overview", title: "System", v: line},
		boardTile{id: "note.list", title: "Notes", v: names},
		boardTile{id: "net.overview", err: view.Errorf("net.x", "no\x1b[5m route\n\tto %s", "it")},
	)
	for i := range m.tiles {
		if m.tiles[i].cap.ID == "sys.overview" {
			m.tiles[i].cap.Title = "Sys\x1b[31m\ntem"
		}
	}
	strip := stripOf(t, m)
	if want := " ● Notes " + view.Mask + " failed · ● net no route to it · ● Sys tem mem pressure and more"; stripSays(t, m) != want {
		t.Errorf("the strip says\n\t%q\nwant\n\t%q", stripSays(t, m), want)
	}
	if strings.Contains(strip, "hunter2") || strings.Contains(strip, "\x1b[31m") || strings.Contains(strip, "\x1b[5m") || strings.Contains(strip, "\x1b[2J") || strings.Contains(strip, "\x07") {
		t.Errorf("the strip carries what it may not: %q", strip)
	}
}

// An answer that is no longer current is on the line and does not look it: muted, with
// a hollow dot, and in no count's colour.
func TestAnOldAnswerIsNotSaidAsACurrentOne(t *testing.T) {
	m := board(t, 80, 40, nil, troubled()[0], troubled()[3])
	raw := make(map[string]returned, len(m.tileRaw))
	for k, r := range m.tileRaw {
		r.at = r.at.Add(-24 * time.Hour)
		raw[k] = r
	}
	m.tileRaw = raw
	if got, want := stripOf(t, m), theme.Subtle.Render("○ "); strings.Count(got, want) != 2 || strings.Contains(got, "●") {
		t.Errorf("two old answers are drawn %q", got)
	}
	m.width, m.selected = 50, 0
	if got, want := stripOf(t, m), theme.Subtle.Render("+1 more"); !strings.HasSuffix(got, want) {
		t.Errorf("an old answer is counted as a current one: %q", got)
	}
	// A refresh that failed is current: what is said is the failure, and nothing of the
	// answer the tile still draws.
	next, _ := m.Update(tileMsg{asks: m.tiles[1].asks, err: view.Errorf("sys.x", "no")})
	if got := stripSays(t, next.(Model)); !strings.HasPrefix(got, " ● System refresh failed") || strings.Contains(got, "memory") {
		t.Errorf("a failed refresh is said as %q", got)
	}
}

// Without colour the two grades differ by their marks, as they do in a tile's head.
func TestWithoutColourWhatIsBadHasItsOwnMark(t *testing.T) {
	want := " ✗ relay.deploy.list 2 failed, 3 pending · ● System memory pressure"
	m := board(t, 80, 40, nil, troubled()[0], troubled()[3])
	m.noColor = true
	if got := stripSays(t, m); got != want {
		t.Errorf("without colour the strip is %q, want %q", got, want)
	}
	m.noColor = false
	quieted(t)
	if got := stripSays(t, m); got != want {
		t.Errorf("under status: off the strip is %q, want %q", got, want)
	}
}

// The line is there when nothing is wrong, says what was looked at and does not call it
// fine: a tile that grades nothing never said so.
func TestTheStripIsQuietWhenNothingNeedsAttention(t *testing.T) {
	healthy, silent := troubled()[2], boardTile{id: "relay.job.list", installed: true, v: view.Text{Body: "failed"}}
	loading := boardTile{id: "grant.list", title: "Grants"}
	notHere := boardTile{id: "git.overview", title: "Repository", err: view.Errorf("git.notarepo", "not here").WithAbsent("not in a checkout")}
	for want, tiles := range map[string][]boardTile{
		" nothing needs attention · 1 tile":  {healthy},
		" nothing needs attention · 3 tiles": {healthy, silent, notHere},
		" 1 of 3 tiles still loading":        {healthy, silent, loading},
	} {
		m := board(t, 80, 24, nil, tiles...)
		if got := stripOf(t, m); plain(got) != want || got != theme.Subtle.Render(want) {
			t.Errorf("the strip is %q, want %q in the muted colour", got, want)
		}
	}
	if got := New(registry.New(), config.Dashboard{}, nil).quietWords(); got != "" {
		t.Errorf("with no tile at all the strip says %q", got)
	}
	m := board(t, 80, 24, nil, healthy, silent, loading)
	for i := range m.tiles {
		if m.tiles[i].cap.ID == loading.id {
			m.tiles[i].notBefore = time.Now().Add(time.Hour)
		}
	}
	if got, want := stripSays(t, m), " nothing needs attention · 3 tiles, 1 not run yet"; got != want {
		t.Errorf("the strip is %q, want %q", got, want)
	}
	// What is wrong is not held back until the last tile has answered.
	if got := stripSays(t, board(t, 80, 24, nil, troubled()[0], loading)); got != " ● System memory pressure" {
		t.Errorf("with a tile still loading the strip is %q", got)
	}
}

// A terminal that cannot spare the line has none, and the bar still names the key.
func TestATerminalTooShortForTheStripHasNone(t *testing.T) {
	m := learn(t, board(t, 80, bannerMinRows-1, nil, troubled()...), oneCall())
	if frame := plain(m.View().Content); strings.Contains(frame, "relay.deploy.list 2 failed") || strings.Contains(frame, "claude asks") ||
		!strings.Contains(frame, "w answer") || m.gridTop() != 1+m.searchHeight() {
		t.Errorf("a short terminal is drawn as\n%s", frame)
	}
	m = learn(t, board(t, 80, bannerMinRows, nil, troubled()...), oneCall())
	if !strings.Contains(stripSays(t, m), "claude asks") || m.gridTop() != 2+m.searchHeight() {
		t.Errorf("at %d rows the strip is %q", bannerMinRows, stripSays(t, m))
	}
}

// at is a click in the middle of what the strip draws as text.
func at(t *testing.T, m Model, text string) tea.MouseClickMsg {
	t.Helper()
	line := plain(stripOf(t, m))
	i := strings.Index(line, text)
	if i < 0 {
		t.Fatalf("the strip has no %q: %q", text, line)
	}
	return tea.MouseClickMsg{X: ansi.StringWidth(line[:i]) + ansi.StringWidth(text)/2, Y: stripRow, Button: tea.MouseLeft}
}

// clicked is the model after a click on that text, which must have started nothing.
func clicked(t *testing.T, m Model, text string) Model {
	t.Helper()
	next, cmd := m.Update(at(t, m, text))
	if cmd != nil {
		t.Errorf("a click on %q started something", text)
	}
	got := next.(Model)
	if got.mode != modeDashboard || got.tickGen != m.tickGen {
		t.Errorf("a click on %q left the dashboard, or ran its tiles", text)
	}
	return got
}

// A click on an item selects its tile and brings it into sight, wherever it is, and
// runs nothing: not the tile, not one whose credential was refused, and not the store.
func TestAClickOnTheStripSelectsATileAndRunsNothing(t *testing.T) {
	tiles := troubled()
	tiles[4].err = refused()
	tiles[5].section = "later"
	m := board(t, 200, 14, map[string]config.DashboardSection{"later": {Collapsed: true}}, tiles...)
	for i := range m.tiles {
		if m.tiles[i].cap.ID == "pg.overview" {
			m.tiles[i].refused = credentialRefusals
		}
	}
	selects := func(m Model, text, id string) Model {
		got := clicked(t, m, text)
		if got.selected < 1 || got.tiles[got.selected].cap.ID != id || !selectionIsWhole(got) {
			t.Errorf("a click on %q selected tile %d", text, got.selected)
		}
		return got
	}
	selects(m, "2 failed", "relay.deploy.list")
	selects(m, "memory", "sys.overview")
	if got := selects(m, "credentials refused", "pg.overview"); !got.tiles[got.selected].paused() {
		t.Error("a click on a paused tile's item asked it again")
	}
	if got := selects(m, "soon", "note.list"); got.collapsed("later") {
		t.Error("the tile is selected in a section that is still folded")
	}
	if !m.collapsed("later") {
		t.Error("the fold of the model before the click moved with it")
	}
	// The search is left as a click on a tile leaves it, and a click between two items
	// is a click on nothing.
	if got := selects(typed(t, press(t, m, "/"), "disk"), "memory", "sys.overview"); got.searchEditing || got.query != "" {
		t.Errorf("the search still holds the keyboard, with %q in it", got.query)
	}
	gap := at(t, m, " · ")
	if next, cmd := m.Update(gap); cmd != nil || next.(Model).selected != m.selected {
		t.Error("a click between two items selected one")
	}
}

// The calls that wait lead to their tile, and where it is not on the dashboard to the
// key that opens them. Never to the queue itself, which is a press somebody means.
func TestAClickOnTheWaitingCallsGoesToTheirTileAndOpensNothing(t *testing.T) {
	m := learn(t, board(t, 80, 24, nil, troubled()...), oneCall())
	if got := clicked(t, m, "call waiting"); got.selected < 1 || got.tiles[got.selected].cap.ID != overviewID {
		t.Errorf("a click on the call selected tile %d", got.selected)
	}
	m = learn(t, board(t, 80, 24, nil, troubled()[0]), oneCall())
	if got := clicked(t, press(t, m, "/"), "call waiting"); got.selected != 0 || got.searchEditing || got.flash != "w opens the waiting calls" || got.flash != got.flashGuide {
		t.Errorf("with no tile for them a click on the call says %q, tile %d", got.flash, got.selected)
	}
}

// A paint reads and draws no answer for the strip, however long the lists behind it:
// what is said of an answer is worked out when it arrives.
func TestTheStripReadsNoAnswerAgain(t *testing.T) {
	pods := podList(500)
	for i := range 40 {
		pods.Rows[i*7][2] = "CrashLoopBackOff"
	}
	m := largeDashboard(t)
	next, _ := m.Update(tileMsg{asks: m.tiles[1].asks, v: pods})
	m = next.(Model)
	if got := stripSays(t, m); !strings.Contains(got, "40 CrashLoopBackOff") {
		t.Fatalf("the strip says %q", got)
	}
	read := answersRead.Load()
	if drew := drawnBy(func() {
		for range 3 {
			_ = m.View()
			moved, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
			_ = moved.(Model).View()
			_ = clicked(t, m, "CrashLoop").View()
		}
	}); drew != 0 || answersRead.Load() != read {
		t.Errorf("paints and presses drew %d answers and read %d again", drew, answersRead.Load()-read)
	}
}
