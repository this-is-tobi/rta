package tui

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/render/theme/themetest"
	"github.com/this-is-tobi/rta/internal/render/viewtest"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// insideOf is what a panel holds between its borders, a line each and without the
// empty ones that fill it.
func insideOf(panel string) []string {
	lines := strings.Split(plain(panel), "\n")
	var out []string
	for _, line := range lines[1 : len(lines)-1] {
		if line = strings.TrimSpace(strings.Trim(line, "│┃")); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func tileOf(v view.View) tile { return tile{cap: plugin.Capability{ID: "x.y"}, view: v} }

// The `status` line a page opens with names the worst of the lines under it, and
// the head of a tile says that already: a dot says "ok", and a line with the
// same grade is where the fact is. It is drawn where it is the only line that
// says so.
func TestATileLeavesOutAStatusLineThatSaysNothingMore(t *testing.T) {
	masked := pairsOf("status", "ok", "route", "via 192.0.2.1")
	masked.Redacted = []string{"status"}
	partial := pairsOf("status", "warn — one disk was not read", "disk", "ok — 61% of 1.0 TB")
	partial.Warnings = []view.Error{{Code: "x.partial", Message: "one disk was not read"}}
	for name, tc := range map[string]struct {
		v     view.View
		drawn bool
	}{
		"only ok":                      {pairsOf("status", "ok", "route", "via 192.0.2.1"), false},
		"only ok, in capitals":         {pairsOf("status", " OK ", "route", "via 192.0.2.1"), false},
		"ok, and why":                  {pairsOf("status", "ok — unlocked in this session", "keys", "12"), true},
		"another good word":            {pairsOf("status", "ready", "keys", "12"), true},
		"a line has its grade":         {pairsOf("status", "warn — memory pressure", "mem", "warn — 29.8/32.0 GiB"), false},
		"several lines have its grade": {pairsOf("status", "fail — no route, no dns", "route", "fail — none", "dns", "fail — none"), false},
		"calls waiting have its grade": {pairsOf("status", "warn — 2 waiting", waitingKey, "2 — w to answer"), false},
		"no line has its grade":        {pairsOf("status", "fail — the daemon did not answer", "disk", "warn — 82%"), true},
		"nothing else is graded":       {pairsOf("status", "sealed — 0 of 1 key shares given", "version", "1.14.4"), true},
		"only a gap has its grade":     {partial, true},
		"the page's only line":         {pairsOf("status", "ok"), true},
		"a masked one":                 {masked, true},
		"a key holding an escape":      {pairsOf("stat\x1b[1mus", "ok", "route", "via 192.0.2.1"), false},
		"under another key":            {pairsOf("state", "ok", "route", "via 192.0.2.1"), true},
		"a part of a page of several":  {view.Sections{Items: []view.Section{{Title: "East", View: pairsOf("status", "ok", "nodes", "3")}}}, true},
	} {
		inside := insideOf(renderTile(tileOf(tc.v), 60, 12, false, false))
		drawn := slices.ContainsFunc(inside, func(line string) bool { return strings.HasPrefix(line, "stat") })
		if drawn != tc.drawn {
			t.Errorf("%s: the line is drawn %v, want %v:\n%s", name, drawn, tc.drawn, strings.Join(inside, "\n"))
		}
	}

	// An answer that is not current is drawn as it was when it was.
	kept := keptSince(pgTile, pairsOf("status", "ok", "version", "16.4"), true)
	if inside := insideOf(renderTile(kept, 60, 12, false, false)); !slices.Equal(inside, []string{"version  16.4"}) {
		t.Errorf("a tile drawn from an old answer holds %q", inside)
	}
}

// Only the painting of the tile leaves the line out: the page it opens has it,
// and so does what y copies from there and what the tile itself holds.
func TestAStatusLineATileLeavesOutIsOnItsPageAndInItsCopy(t *testing.T) {
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	stdin := fakeClipboard(t)
	answer := pairsOf("status", "warn — memory pressure", "mem", "warn — 29.8/32.0 GiB")
	c := plugin.Capability{ID: "x.overview", Summary: "x", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return answer, nil }}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "x", Summary: "x", Capabilities: []plugin.Capability{c}}); err != nil {
		t.Fatal(err)
	}
	m := filled(t, New(reg, config.Dashboard{Tiles: []config.Tile{{ID: "x.overview"}}}, nil), 80, 24)
	if frame := plain(m.View().Content); strings.Contains(frame, "status") || !strings.Contains(frame, "29.8/32.0 GiB") {
		t.Fatalf("the tile draws the line it should leave out:\n%s", frame)
	}
	if got := m.tileReturned(tileIndex(t, m, "x.overview")).(view.KeyValue); len(got.Pairs) != 2 {
		t.Errorf("the tile holds %v, want the answer whole", got.Pairs)
	}

	next, _ := m.Update(resultMsg{cap: c, view: answer})
	page := next.(Model)
	if frame := plain(page.View().Content); !strings.Contains(frame, "status  warn — memory pressure") {
		t.Errorf("the page lost its status line:\n%s", frame)
	}
	next, cmd := page.Update(pressFor("y"))
	settleCopy(t, next.(Model), cmd)
	if copied, err := os.ReadFile(stdin); err != nil || !strings.Contains(string(copied), "warn — memory pressure") {
		t.Errorf("y copied %q (%v), want the status line in it", copied, err)
	}
}

// A tile that is cut says how much it left out and the worst of it, which are the
// two things a person cannot see. The rows a listing says it has and did not send
// are left out too.
func TestACutTileSaysWhatItLeftOut(t *testing.T) {
	deploys := func(total int, status map[int]string) view.Table {
		tbl := statusTable()
		for i := range 27 {
			state := "ok"
			if s := status[i]; s != "" {
				state = s
			}
			tbl.Rows = append(tbl.Rows, []string{fmt.Sprintf("deploy-%02d", i), state})
		}
		tbl.Total = total
		return tbl
	}
	facts := func(values ...string) view.KeyValue {
		var kv view.KeyValue
		for i, v := range values {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: fmt.Sprintf("line-%d", i), Value: v})
		}
		return kv
	}
	continues := deploys(0, nil)
	continues.Page = &view.Cursor{Next: "deploy-26"}
	partial := deploys(27, nil)
	partial.Warnings = []view.Error{{Code: "x.partial", Message: "one cluster was not listed"}, {Code: "x.partial", Message: "nor another"}}
	footed := deploys(40, nil)
	footed.Rows = footed.Rows[:5]
	noted := facts("a", "b")
	noted.Warnings = []view.Error{{Code: "x.note", Message: "times are local", Advisory: true}}
	fits := deploys(6, nil)
	fits.Rows, fits.Warnings = fits.Rows[:6], partial.Warnings

	for name, tc := range map[string]struct {
		v    view.View
		want string
	}{
		// Eight lines of a box ten high hold a heading, six rows and this.
		"rows that are fine":         {deploys(27, nil), "… 21 more"},
		"rows that are not":          {deploys(27, map[int]string{2: "failed", 9: "failed", 20: "Failed — exit 1"}), "… 21 more · 2 failed: deploy-09, deploy-20"},
		"rows of several words":      {deploys(27, map[int]string{9: "pending", 10: "failed", 11: "pending"}), "… 21 more · 1 failed: deploy-10"},
		"the bad ones are drawn":     {deploys(27, map[int]string{2: "failed", 9: "pending"}), "… 21 more · 1 pending: deploy-09"},
		"rows it did not send":       {deploys(41, map[int]string{9: "failed"}), "… 35 more · 1 failed: deploy-09"},
		"a listing that goes on":     {continues, "… 21+ more"},
		"a list with a gap":          {partial, "… 21 more · 2 partial"},
		"rows and their footer":      {view.WithWarnings(footed, partial.Warnings), "… 35 more"}, // and the first warning is drawn
		"every row, and a gap":       {fits, "… 2 more · 2 partial"},
		"lines that are fine":        {facts("a", "b", "c", "d", "e", "f", "g", "h", "i", "j"), "… 3 more"},
		"lines that are not":         {facts("a", "b", "c", "d", "e", "f", "g", "warn — x", "did not answer", "unreachable — x"), "… 3 more · 1 did not answer: line-8"},
		"lines of one word":          {facts("a", "b", "c", "d", "e", "f", "g", "warn — x", "i", "warn — y"), "… 3 more · 2 warn: line-7, line-9"},
		"a text":                     {view.Text{Body: strings.Repeat("failed\n", 30)}, "… 23 more"},
		"a page of parts":            {view.Sections{Items: []view.Section{{Title: "A", View: facts("a", "b", "failed")}, {Title: "Deploys", View: deploys(27, map[int]string{1: "failed", 25: "failed"})}}}, "… 26 more · 2 failed: deploy-01, deploy-25"},
		"a page with two such lists": {view.Sections{Items: []view.Section{{Title: "Deploys", View: deploys(27, map[int]string{1: "failed", 25: "failed"})}, {Title: "Deploys", View: deploys(27, map[int]string{0: "Failed"})}}}, "… 52 more · 2 failed: deploy-25, deploy-00"},
		"a part under a warning":     {view.Sections{Items: []view.Section{{Title: "A", View: noted}, {Title: "B", View: facts("a", "failed", "c", "d")}}}, "… 3 more · 1 failed: line-1"},
	} {
		inside := insideOf(renderTile(tileOf(tc.v), 60, 10, false, false))
		if got := inside[len(inside)-1]; got != tc.want {
			t.Errorf("%s: the tile ends with %q, want %q:\n%s", name, got, tc.want, strings.Join(inside, "\n"))
		}
	}

	// A tile with the room for all of itself has nothing to say of the rest.
	if inside := insideOf(renderTile(tileOf(facts("a", "failed")), 60, 10, false, false)); len(inside) != 2 {
		t.Errorf("a tile that is not cut holds %q", inside)
	}
	// A failed run is cut as any other text is.
	down := tile{cap: plugin.Capability{ID: "x.y"}, err: view.Errorf("x.conn.timeout", "%s", strings.Repeat("no answer from db.example ", 20))}
	inside := insideOf(renderTile(down, 40, 6, false, false))
	if last := inside[len(inside)-1]; !strings.HasPrefix(last, "… ") || !strings.HasSuffix(last, " more") {
		t.Errorf("a failed tile that is cut ends with %q", last)
	}
}

// The last line of a tile that is cut names what it counts, since a count of what is
// wrong sends a person to the page to learn of what: as many names as the line has room
// for, each of them whole, and an ellipsis where there are more. A name said twice is
// said once, one that is blank is not said, and the names go before the count does.
func TestACutTileNamesTheWorstOfWhatItLeftOut(t *testing.T) {
	release := func(rows ...[]string) view.Table {
		tbl := view.Table{Columns: []view.Column{{Name: "Id", Role: view.RoleID}, {Name: "Product"}, {Name: "Status", Kind: view.KindStatus}}}
		tbl.Rows = append([][]string{{"0", "first", "ok"}, {"1", "second", "ok"}}, rows...)
		return tbl
	}
	three := release([]string{"2", "valkey", "EOL"}, []string{"3", "keycloak", "EOL"}, []string{"4", "postgresql", "EOL"})
	for name, tc := range map[string]struct {
		v     view.View
		width int
		want  string
	}{
		"every one":              {three, 60, "… 4 more · 3 EOL: valkey, keycloak, postgresql"},
		"to the last cell":       {three, len("- 4 more - 3 EOL: valkey, keycloak, postgresql") + 4, "… 4 more · 3 EOL: valkey, keycloak, postgresql"},
		"a cell short of it":     {three, len("- 4 more - 3 EOL: valkey, keycloak, postgresql") + 3, "… 4 more · 3 EOL: valkey, keycloak, …"},
		"one, and that it is so": {three, 34, "… 4 more · 3 EOL: valkey, …"},
		"none that fits whole":   {three, 28, "… 4 more · 3 EOL"},
		"one that is said twice": {release([]string{"2", "redis", "EOL"}, []string{"3", "redis", "EOL"}, []string{"4", "nodejs", "EOL"}), 60, "… 4 more · 3 EOL: redis, nodejs"},
		"one with no name":       {release([]string{"2", "", "EOL"}, []string{"3", "nodejs", "EOL"}), 60, "… 3 more · 2 EOL: nodejs, …"},
		"none with a name":       {release([]string{"2", "", "EOL"}, []string{"3", " ", "EOL"}), 60, "… 3 more · 2 EOL"},
		"only the worst of them": {release([]string{"2", "redis", "warn"}, []string{"3", "nodejs", "EOL"}), 60, "… 3 more · 1 EOL: nodejs"},
		"a name of two lines":    {release([]string{"2", "a\nb", "EOL"}, []string{"3", "\x1b[1mc", "ok"}), 60, "… 3 more · 1 EOL: a b"},
		"a usage by its number":  {view.Table{Columns: []view.Column{{Name: "Disk"}, {Name: "Used", Kind: view.KindUsage}}, Rows: [][]string{{"/", "10%"}, {"/home", "20%"}, {"/data", "97%"}, {"/var", "98%"}}}, 60, "… 3 more · 2 high: /data, /var"},
	} {
		inside := insideOf(renderTile(tileOf(tc.v), tc.width, 5, false, false))
		if got := inside[len(inside)-1]; got != tc.want {
			t.Errorf("%s: a tile %d wide ends with %q, want %q:\n%s", name, tc.width, got, tc.want, strings.Join(inside, "\n"))
		}
	}

	// The names are of the rows under the cut, and of no row above it.
	above := release()
	above.Rows[0][2] = "EOL"
	above.Rows = append(above.Rows, []string{"2", "redis", "EOL"})
	if inside := insideOf(renderTile(tileOf(above), 60, 4, false, false)); inside[len(inside)-1] != "… 2 more · 1 EOL: redis" {
		t.Errorf("a tile with a bad row above its cut ends with %q", inside[len(inside)-1])
	}
	// Of calls that wait, the line is the key it is on, which says no more than the count.
	waiting := pairsOf("clients", "2", "one", "1", waitingKey, "2 — w to answer", "last", "none")
	if inside := insideOf(renderTile(tileOf(waiting), 60, 4, false, false)); inside[len(inside)-1] != "… 3 more · 2 waiting" {
		t.Errorf("a tile with calls waiting under its cut ends with %q", inside[len(inside)-1])
	}
}

// A list that was sent in part says so under its rows, and a tile cut below that
// said it again on its last line, in a box of a few lines. The cut line is the one
// that is there at every height the rest is, so the other gives its line to what
// follows it, and the tile is as tall as it was.
func TestATileSaysOnceHowManyRowsItIsMissing(t *testing.T) {
	list := statusTable()
	for i := range 5 {
		list.Rows = append(list.Rows, []string{fmt.Sprintf("deploy-%02d", i), "ok"})
	}
	list.Warnings = []view.Error{
		{Code: "x.partial", Message: "one cluster was not listed"}, {Code: "x.partial", Message: "nor another"}, {Code: "x.partial", Message: "nor a third"},
	}
	sent, goesOn, both := list, list, list
	sent.Total, both.Total = 540, 540
	goesOn.Page, both.Page = &view.Cursor{Next: "deploy-04"}, &view.Cursor{Next: "deploy-04"}
	for name, tc := range map[string]struct {
		v    view.View
		said string
		// again is whether the cut line says it too, once every row is drawn.
		again bool
	}{
		"a count":              {sent, "5 of 540 rows", true},
		"a count and a cursor": {both, "5 of 540 rows · more rows after deploy-04", true},
		// It has no number to say, so the cut line counts the lines under it.
		"a cursor alone": {goesOn, "more rows after deploy-04", false},
		// The cut line of a page of parts counts lines, whichever part they are of.
		"a list in a page": {view.Sections{Items: []view.Section{{Title: "Deploys", View: sent}}}, "5 of 540 rows", false},
	} {
		tl := tileOf(tc.v)
		whole := drawTile(tl, 60, false, everyLine).lines
		at := slices.IndexFunc(whole, func(line string) bool { return plain(line) == tc.said })
		if at < 0 || len(whole) != at+4 {
			t.Fatalf("%s: the fixture draws %q, want %q and three warnings at its end", name, whole, tc.said)
		}
		for height := tileMinHeight; height <= len(whole)+3; height++ {
			inside := insideOf(renderTile(tl, 60, height, false, false))
			if want := min(height-2, len(whole)); len(inside) != want {
				t.Errorf("%s, %d lines tall, holds %d lines, want %d:\n%s", name, height, len(inside), want, strings.Join(inside, "\n"))
			}
			cut, last := len(whole) > height-2, inside[len(inside)-1]
			// With one line for all of it, the count is at the end of the first row.
			said := strings.HasPrefix(last, "… ") || height == tileMinHeight && strings.HasPrefix(last, "deploy-00  ok  … ")
			if cut != said {
				t.Errorf("%s, %d lines tall, is cut %v and ends with %q", name, height, cut, last)
			}
			drawn := slices.Contains(inside, tc.said)
			if want := !cut || !tc.again && at < height-3; drawn != want {
				t.Errorf("%s, %d lines tall, draws %q %v, want %v:\n%s", name, height, tc.said, drawn, want, strings.Join(inside, "\n"))
			}
			if tc.again && cut && at <= height-3 && !strings.HasPrefix(last, "… 535 more") {
				t.Errorf("%s, %d lines tall, does not say how many rows it is missing:\n%s", name, height, strings.Join(inside, "\n"))
			}
			if gap := slices.ContainsFunc(inside, func(line string) bool { return strings.HasPrefix(line, "! ") }); cut && gap == strings.HasSuffix(last, " · 3 partial") {
				t.Errorf("%s, %d lines tall, draws a warning %v and ends with %q", name, height, gap, last)
			}
			// Without the line, what follows it is a line further up.
			if tc.again && cut && at < height-3 && inside[at] != plain(whole[at+1]) {
				t.Errorf("%s, %d lines tall, has %q after its rows, want %q", name, height, inside[at], plain(whole[at+1]))
			}
		}
	}
}

// A cursor is a service's own text and can be of several lines, and the count is then
// of as many: taken out, it can leave fewer lines than the box holds.
func TestACountOfSeveralLinesIsTakenOutWhole(t *testing.T) {
	list := statusTable([]string{"deploy-00", "ok"})
	list.Total, list.Page = 540, &view.Cursor{Next: "a\nb\nc\nd"}
	list.Warnings = []view.Error{{Code: "x.partial", Message: "one cluster was not listed"}, {Code: "x.partial", Message: "nor another"}}
	for height, want := range map[int][]string{
		6: {"NAME       STATUS", "deploy-00  ok", "! x.partial  one cluster was not listed", "… 539 more"},
		9: {"NAME       STATUS", "deploy-00  ok", "! x.partial  one cluster was not listed", "! x.partial  nor another", "… 539 more"},
	} {
		if inside := insideOf(renderTile(tileOf(list), 60, height, false, false)); !slices.Equal(inside, want) {
			t.Errorf("%d lines tall it holds %q, want %q", height, inside, want)
		}
	}
}

// Two notes on a tile of two lines were `NOTE` and `… 2 more`: the heading of a list
// of which nothing was drawn. A line that names what is under it gives way where the
// cut leaves nothing under it, and stays in every box that has room for both.
func TestAShortTileShowsARowBeforeItsHeading(t *testing.T) {
	list := func(states ...string) view.Table {
		tbl := statusTable()
		for i, state := range states {
			tbl.Rows = append(tbl.Rows, []string{fmt.Sprintf("deploy-%02d", i), state})
		}
		return tbl
	}
	of := func(total int, tbl view.Table) view.Table { tbl.Total = total; return tbl }
	goingOn := func(tbl view.Table) view.Table { tbl.Page = &view.Cursor{Next: "deploy-09"}; return tbl }
	page := func(parts ...view.View) view.Sections {
		var s view.Sections
		for i, v := range parts {
			s.Items = append(s.Items, view.Section{Title: fmt.Sprintf("Part %d", i+1), View: v})
		}
		return s
	}
	facts := func(n int) view.KeyValue {
		var kv view.KeyValue
		for i := range n {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: fmt.Sprintf("line-%02d", i), Value: "said"})
		}
		return kv
	}
	partial := page(facts(1), facts(1))
	partial.Items[0].View = nil

	const heading = "NAME       STATUS"
	three := list("ok", "failed", "ready")
	for name, tc := range map[string]struct {
		v    view.View
		room int
		want []string
	}{
		"both rows of a list of two":       {list("ok", "ready"), 2, []string{"deploy-00  ok", "deploy-01  ready"}},
		"the first of a longer one":        {list("ok", "ready", "ok"), 2, []string{"deploy-00  ok", "… 2 more"}},
		"the heading, with room for a row": {list("ok", "ready", "ok"), 3, []string{heading, "deploy-00  ok", "… 2 more"}},
		"what is wrong is under the cut":   {list("ok", "failed", "failed"), 2, []string{"deploy-00  ok", "… 2 more · 2 failed: deploy-01, deploy-02"}},
		"what is wrong is above it":        {list("failed", "ok", "ok"), 2, []string{"deploy-00  failed", "… 2 more"}},
		"rows that were not sent":          {of(540, list("ok", "ready")), 2, []string{"deploy-00  ok", "… 539 more"}},
		"a list that goes on":              {goingOn(list("ok", "ready")), 2, []string{"deploy-00  ok", "… 1+ more"}},
		"a row, and that the list goes on": {goingOn(list("ok")), 2, []string{"deploy-00  ok", "more rows after deploy-09"}},

		"a part's title and its lines":      {page(facts(2)), 2, []string{"line-00  said", "line-01  said"}},
		"the first line of a longer part":   {page(facts(4)), 2, []string{"line-00  said", "… 3 more"}},
		"a title, with room for a line":     {page(facts(4)), 3, []string{"PART 1", "line-00  said", "… 3 more"}},
		"a title and a heading":             {page(three), 2, []string{"deploy-00  ok", "… 2 more · 1 failed: deploy-01"}},
		"a title, and a row for a heading":  {page(three), 3, []string{"PART 1", "deploy-00  ok", "… 2 more · 1 failed: deploy-01"}},
		"a title, a heading and a row":      {page(three), 4, []string{"PART 1", heading, "deploy-00  ok", "… 2 more · 1 failed: deploy-01"}},
		"a page in a page":                  {page(page(three)), 3, []string{"deploy-00  ok", "deploy-01  failed", "deploy-02  ready"}},
		"a part with nothing in it":         {partial, 2, []string{"line-00  said"}},
		"a later part, cut at its heading":  {page(facts(1), three), 6, []string{"PART 1", "line-00  said", "PART 2", "deploy-00  ok", "… 2 more · 1 failed: deploy-01"}}, // and the blank between them
		"a later part, cut after its title": {page(facts(1), three), 5, []string{"PART 1", "line-00  said", "PART 2", "… 4 more · 1 failed: deploy-01"}},
	} {
		tl := tileOf(tc.v)
		if whole := drawTile(tl, 60, false, everyLine).lines; len(whole) <= tc.room {
			t.Fatalf("%s: the fixture is %d lines and fits a box of %d", name, len(whole), tc.room)
		}
		inside := insideOf(renderTile(tl, 60, tc.room+2, false, false))
		for i := range inside {
			inside[i] = strings.TrimRight(inside[i], " ─")
		}
		if !slices.Equal(inside, tc.want) {
			t.Errorf("%s: with room for %d lines it holds\n%s\nwant\n%s", name, tc.room, strings.Join(inside, "\n"), strings.Join(tc.want, "\n"))
		}
	}
}

// With room for one line the count was all of it, on every tile of the screen: `… 5
// more`, of what the tile did not say. The first thing the answer says has the line,
// and the count is at the end of it, in as few words as leave the most of it.
func TestATileOfOneLineHoldsTheFirstThingItSays(t *testing.T) {
	disks := pairsOf("disk", "ok — 69% of 926.4 GiB", "mem", "warn — 27.4/36.0 GiB", "load", "ok — 12%/core")
	long := statusTable([]string{"deploy-00", "ok"}, []string{"deploy-01", "ok"})
	long.Total = 1234567
	short := statusTable([]string{"deploy-00", "ok"}, []string{"deploy-01", "failed"})
	short.Total = 1234567
	unsent := view.Table{Total: 540, Page: &view.Cursor{Next: "a\nb"}}
	for name, tc := range map[string]struct {
		v     view.View
		width int
		want  string
	}{
		"both, where they fit":                {disks, 60, "disk  ok — 69% of 926.4 GiB  … 2 more · 1 warn: mem"},
		"both, without the name":              {disks, 52, "disk  ok — 69% of 926.4 GiB  … 2 more · 1 warn"},
		"the count alone, for the whole line": {disks, 42, "disk  ok — 69% of 926.4 GiB  … 2 more"},
		"the line cut, on a narrower tile":    {disks, 34, "disk  ok — 69% of…  … 2 more"},
		"a row before the heading":            {statusTable([]string{"deploy-00", "ok"}, []string{"deploy-01", "failed"}), 60, "deploy-00  ok  … 1 more · 1 failed: deploy-01"},
		"the only row, and no count":          {statusTable([]string{"deploy-00", "ok"}), 60, "deploy-00  ok"},
		"the count, where it is the longer":   {long, 24, "… 1234566 more"},
		"a line shorter than the count":       {short, 33, "deploy-00  ok  … 1234566 more"},
		"the count, of a list with no row":    {unsent, 60, "… 540 more"},
		"the count, of a blank first cell":    {view.Table{Columns: long.Columns, Rows: [][]string{{"", "ready"}, {"deploy-orbit-api-eu", "ok"}}}, 34, "… 1 more"},
		"a sentence":                          {view.Text{Body: "\nthe first line of it\nand a second"}, 60, "the first line of it  … 1 more"},
	} {
		tl := tileOf(tc.v)
		if inside := insideOf(renderTile(tl, tc.width, tileMinHeight, false, false)); !slices.Equal(inside, []string{tc.want}) {
			t.Errorf("%s: a tile of one line, %d wide, holds %q, want %q", name, tc.width, inside, tc.want)
		}
	}
	failed := tile{cap: plugin.Capability{ID: "x.y"}, err: &view.Error{Code: "x.down", Message: "the daemon did not answer", Hint: "start it"}}
	if inside := insideOf(renderTile(failed, 60, tileMinHeight, false, false)); len(inside) != 1 || !strings.Contains(inside[0], "the daemon did not answer") {
		t.Errorf("a tile of one line that failed holds %q, want what went wrong", inside)
	}
	unrun := tile{cap: plugin.Capability{ID: "x.y"}, notBefore: time.Now().Add(time.Hour)}
	if inside := insideOf(renderTile(unrun, 24, tileMinHeight, false, false)); !slices.Equal(inside, []string{"not run…  … 1 more"}) {
		t.Errorf("a tile of one line that was not run holds %q", inside)
	}
}

// Whatever an answer holds, something of it is drawn over the count in a box of two
// lines or more, and with one line for both the two fit it.
func TestNoCutLeavesATileWithTitlesAndHeadingsAlone(t *testing.T) {
	short := 0
	for seed := range uint64(300) {
		r := viewtest.Rand(seed)
		tl, width := tileOf(viewtest.Answer(r, 9)), 24+r.IntN(60)
		whole := drawTile(tl, width, false, tileHeight)
		named := map[int]bool{}
		for _, m := range whole.marks {
			named[m.Line] = m.Row == cli.TitleRow || m.Row == cli.HeadingRow
		}
		names := map[string]bool{"": true}
		says := false
		for i, line := range whole.lines {
			if line = strings.TrimSpace(plain(line)); named[i] {
				names[line] = true
			} else if line != "" {
				says = true
			}
		}
		if !says {
			continue
		}
		for room := 1; room <= 4 && room < len(whole.lines); room++ {
			short++
			lines := whole.within(tl, room)
			if len(lines) > room {
				t.Fatalf("seed %d, %d wide: %d lines for a box of %d", seed, width, len(lines), room)
			}
			drawn := slices.ContainsFunc(lines, func(line string) bool {
				line = strings.TrimSpace(plain(line))
				return !names[line] && !strings.HasPrefix(line, "… ")
			})
			if !drawn && room > 1 || strings.HasPrefix(plain(lines[0]), "…  ") {
				t.Errorf("seed %d, %d wide, with room for %d lines, says nothing:\n%s\nof\n%s", seed, width, room, plain(strings.Join(lines, "\n")), plain(strings.Join(whole.lines, "\n")))
			}
			for _, line := range lines {
				if w := ansi.StringWidth(line); room == 1 && w > width-4 && !strings.HasPrefix(plain(line), "… ") {
					t.Errorf("seed %d: a line of %d cells in a box of %d: %q", seed, w, width-4, plain(line))
				}
			}
		}
	}
	if short < 500 {
		t.Errorf("%d answers were cut: too few to say much", short)
	}
}

// The words of a cut line are about lines that are not drawn, at every height and
// with the `status` line left out above them, which moves every line up by one.
func TestACutLineCountsExactlyTheLinesThatAreNotDrawn(t *testing.T) {
	for at := 1; at < 12; at++ {
		kv := pairsOf("status", "warn — line under pressure")
		for i := 1; i < 12; i++ {
			value := "fine"
			if i == at {
				value = "warn — 29.8/32.0 GiB"
			}
			kv.Pairs = append(kv.Pairs, view.Pair{Key: fmt.Sprintf("line-%02d", i), Value: value})
		}
		for height := 4; height <= 14; height++ {
			inside := insideOf(renderTile(tileOf(kv), 60, height, false, false))
			drawn := 0
			for _, line := range inside {
				if strings.HasPrefix(line, "line-") {
					drawn++
				}
			}
			want := ""
			if drawn < 11 {
				want = fmt.Sprintf("… %d more", 11-drawn)
				if at > drawn {
					want += fmt.Sprintf(" · 1 warn: line-%02d", at)
				}
			}
			got := ""
			if last := inside[len(inside)-1]; strings.HasPrefix(last, "…") {
				got = last
			}
			if got != want {
				t.Fatalf("line %d warns and %d lines of 11 are drawn at height %d: the tile says %q, want %q", at, drawn, height, got, want)
			}
		}
	}
}

// The count is muted and the grade is in its colour, under the setting that draws
// it, and an answer that is no longer current has no colour in either.
func TestACutLineIsDrawnInTheGradeOfWhatItHides(t *testing.T) {
	rows := func(state string) view.Table {
		tbl := statusTable()
		for i := range 20 {
			tbl.Rows = append(tbl.Rows, []string{fmt.Sprintf("deploy-%02d", i), "ok"})
		}
		tbl.Rows[19][1] = state
		return tbl
	}
	themetest.Each(t, func(t *testing.T, mode theme.Grades) {
		for state, kind := range map[string]view.Grade{"failed": view.GradeFail, "pending": view.GradeWarn} {
			panel := renderTile(tileOf(rows(state)), 60, 8, false, false)
			_, cut, _ := strings.Cut(panel, "deploy-03")
			if got, want := themetest.ColourBefore(t, cut, "1 "+state), themetest.Drawn(mode, kind); got != want {
				t.Errorf("under status: %s %q is drawn in %q, want %q", mode, "1 "+state, got, want)
			}
			if got, want := themetest.ColourBefore(t, cut, "… 16 more"), themetest.ColourOf(theme.Subtle); got != want {
				t.Errorf("under status: %s the count is drawn in %q, want it muted", mode, got)
			}
		}
	})
	kept := tile{cap: plugin.Capability{ID: "x.y"}, view: rows("failed"), kept: &keptAnswer{view: rows("failed"), at: time.Now()}}
	panel := renderTile(kept, 60, 8, false, false)
	_, cut, _ := strings.Cut(panel, "deploy-03")
	if got, want := themetest.ColourBefore(t, cut, "… 16 more · 1 failed"), themetest.ColourOf(theme.Subtle); got != want {
		t.Errorf("the cut line of an old answer is drawn in %q, want it muted: %q", got, cut)
	}
}
