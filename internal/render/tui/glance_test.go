package tui

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func notebook() view.Table {
	return view.Table{
		Columns: []view.Column{
			{Name: "ID", Kind: view.KindNumber},
			{Name: "Status", Kind: view.KindStatus},
			{Name: "Due", Kind: view.KindStatus},
			{Name: "Age", Kind: view.KindDuration},
			{Name: "Note"},
		},
		Rows: [][]string{
			{"1", "open", "OVERDUE", "9h", "past due thing"},
			{"3", "open", "ok", "2h", "call the dentist about the appointment"},
			{"2", "open", "", "5m", "write the release notes"},
		},
	}
}

// glanced is a view drawn as a tile of inner cells, a line to an entry, with no
// line wider than the tile.
func glanced(t *testing.T, v view.View, inner int) []string {
	t.Helper()
	lines := strings.Split(strings.TrimRight(plain(tileBody(v, inner, everyLine, nil).Text), "\n"), "\n")
	for i, l := range lines {
		if w := lipgloss.Width(l); w > inner {
			t.Errorf("line %d is %d cells in a %d-cell tile: %q", i, w, inner, l)
		}
	}
	return lines
}

// A notebook of three entries took five lines each in a tile at 80 columns, so
// one and a half notes were on screen. As a table without borders it is the
// heading and a line per note, and what a note says survives: the name, how
// overdue it is, and its words.
func TestATableTooWideForItsTileIsOneLinePerRow(t *testing.T) {
	lines := glanced(t, notebook(), 35)
	if len(lines) != 4 {
		t.Fatalf("a header and three rows are %d lines:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	if !strings.Contains(lines[0], "ID") || !strings.Contains(lines[0], "DUE") || !strings.Contains(lines[0], "NOTE") {
		t.Errorf("the headings are gone, so the cells have no names: %q", lines[0])
	}
	if !strings.Contains(lines[1], "OVERDUE") || !strings.Contains(lines[1], "past due thing") {
		t.Errorf("the first note lost its grade or its words: %q", lines[1])
	}
	if strings.Contains(strings.Join(lines, ""), "│") {
		t.Errorf("a borderless table has borders:\n%s", strings.Join(lines, "\n"))
	}
	if !strings.Contains(lines[2], "…") {
		t.Errorf("the long note is not cut to the room there is: %q", lines[2])
	}
}

// "open" down a list of open notes is not a thing to glance at, and neither is
// a column with nothing in it. They go before a column that varies is touched,
// and a lone row keeps what it has, because one row is not "the same as the
// others".
func TestAColumnThatSaysNothingGoesFirst(t *testing.T) {
	tbl := notebook()
	tbl.Rows[0][3], tbl.Rows[1][3], tbl.Rows[2][3] = "9h", "9h", "9h"
	lines := glanced(t, tbl, 44)
	for _, gone := range []string{"STATUS", "AGE"} {
		if strings.Contains(lines[0], gone) {
			t.Errorf("%s says the same in every row and is still drawn: %q", gone, lines[0])
		}
	}
	for _, kept := range []string{"ID", "DUE", "NOTE"} {
		if !strings.Contains(lines[0], kept) {
			t.Errorf("%s varies and was dropped: %q", kept, lines[0])
		}
	}

	single := notebook()
	single.Rows = single.Rows[:1]
	one := glanced(t, single, 42)
	if !strings.Contains(one[0], "STATUS") {
		t.Errorf("a lone row lost a column for being like its neighbours, which it has none of: %q", one[0])
	}
}

// The dash a table draws for none says nothing either, on a tile as on a page:
// a column of them is not the varying column a glance keeps.
func TestAColumnOfDashesSaysNothingOnATile(t *testing.T) {
	tbl := notebook()
	tbl.Columns = append(tbl.Columns, view.Column{Name: "Tags"})
	for i := range tbl.Rows {
		tbl.Rows[i] = append(tbl.Rows[i], []string{"—", "", "—"}[i])
	}
	if lines := glanced(t, tbl, 44); strings.Contains(lines[0], "TAGS") {
		t.Errorf("a column of dashes is drawn on the tile: %q", lines[0])
	}
}

func services() view.Table {
	return view.Table{
		Columns: []view.Column{
			{Name: "Service"},
			{Name: "Owner"},
			{Name: "State", Kind: view.KindStatus},
			{Name: "Since", Kind: view.KindDuration},
			{Name: "Summary"},
		},
		Rows: [][]string{
			{"billing", "payments", "ok", "3d", "invoices and refunds for every plan"},
			{"search", "discovery", "warn", "5h", "the index and its nightly rebuild"},
			{"mail", "platform", "ok", "9d", "outbound transactional email"},
		},
	}
}

// When a column has to go it is a plain one, from the end of the table back: the
// columns at the end are the secondary facts. The ones that say when go next and
// the ones that grade themselves are the last of all, because a glance is for a
// verdict.
func TestWhenAColumnMustGoThePlainOnesGoBeforeTheOnesThatDateOrGrade(t *testing.T) {
	header := glanced(t, services(), 38)[0]
	if strings.Contains(header, "SUMMARY") {
		t.Errorf("the plain column at the end of the table survived where another had to go: %q", header)
	}
	for _, want := range []string{"SERVICE", "OWNER", "STATE", "SINCE"} {
		if !strings.Contains(header, want) {
			t.Errorf("%s was dropped before the plain column at the end: %q", want, header)
		}
	}
	tight := glanced(t, services(), 28)[0]
	if strings.Contains(tight, "OWNER") || !strings.Contains(tight, "SINCE") || !strings.Contains(tight, "STATE") {
		t.Errorf("at 28 cells the plain column goes before the date and the verdict: %q", tight)
	}
	tightest := glanced(t, services(), 20)[0]
	if strings.Contains(tightest, "SINCE") || !strings.Contains(tightest, "STATE") {
		t.Errorf("at 20 cells the date goes before the verdict: %q", tightest)
	}
}

// A grant's note is on the screen for the one grant that has one, and costs the
// other rows a column of nothing: it goes before a full column does. The
// notebook's text, full on every row, is what it is for, and stays.
func TestAMostlyEmptyColumnGoesBeforeAFullOne(t *testing.T) {
	grants := view.Table{
		Columns: []view.Column{
			{Name: "Capability"},
			{Name: "Record"},
			{Name: "Expires In", Kind: view.KindDuration},
			{Name: "Budget Left"},
			{Name: "Note"},
		},
		Rows: [][]string{
			{"note.add", "any", "15m", "unlimited", ""},
			{"net.dns", "any", "30m", "unlimited", "debugging dns"},
			{"kv.get", "db-password", "1h", "3 of 3 uses", ""},
		},
	}
	header := glanced(t, grants, 50)[0]
	if strings.Contains(header, "NOTE") {
		t.Errorf("a column that is empty on two rows of three outlived a full one: %q", header)
	}
	for _, want := range []string{"CAPABILITY", "RECORD", "EXPIRES IN", "BUDGET LEFT"} {
		if !strings.Contains(header, want) {
			t.Errorf("%s was dropped: %q", want, header)
		}
	}
	if kept := glanced(t, notebook(), 35)[0]; !strings.Contains(kept, "NOTE") {
		t.Errorf("the text of a notebook, full on every row, was dropped as an annotation: %q", kept)
	}
}

// A column a capability marked secret is masked in a tile as on a page: the
// one place it could be read raw would be the layout that was meant to be a
// courtesy.
func TestAGlancedTableStillMasksWhatItIsToldToMask(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "Name"}, {Name: "Kind"}, {Name: "Value"}},
		Rows: [][]string{
			{"db-main-url", "connection", "marker-one-and-a-long-tail"},
			{"api-main-ref", "reference", "marker-two-and-a-long-tail-too"},
		},
		Redacted: []string{"Value"},
	}
	joined := strings.Join(glanced(t, tbl, 30), "\n")
	if strings.Contains(joined, "marker-one") || strings.Contains(joined, "marker-two") {
		t.Errorf("a redacted column reached the screen through the reshaped table:\n%s", joined)
	}

	// Masked, every cell reads the same, so beside other rows the column says
	// nothing and goes; a lone row keeps it, and keeps it masked.
	tbl.Rows = tbl.Rows[:1]
	one := strings.Join(glanced(t, tbl, 32), "\n")
	if strings.Contains(one, "marker-one") || !strings.Contains(one, view.Mask) {
		t.Errorf("the one row shows its value or not its mask:\n%s", one)
	}
}

// What the renderer says under a table on a page is owed under one in a tile:
// rows missing, a cursor, and the warnings of a partial or flagged answer. A
// tile must never be why somebody does not see them.
func TestAGlancedTableKeepsWhatTheRendererPutsUnderATable(t *testing.T) {
	tbl := notebook()
	tbl.Total = 40
	tbl.Page = &view.Cursor{Next: "c7"}
	tbl.Warnings = []view.Error{{Code: "demo.partial", Message: "2 unreadable"}}
	joined := strings.Join(glanced(t, tbl, 35), "\n")
	for _, want := range []string{"3 of 40 rows", "more rows after c7", "2 unreadable"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the footer lost %q:\n%s", want, joined)
		}
	}
}

// A box too narrow for the name and a stub of text is still a line a row: the
// cards a table falls back to on a page are a block of lines each, and a tile
// has a handful of lines to show its rows in.
func TestATileTooNarrowForAColumnIsStillOneLinePerRow(t *testing.T) {
	for _, inner := range []int{8, 14, 20} {
		lines := glanced(t, notebook(), inner)
		if len(lines) != 4 {
			t.Errorf("%d cells: a header and three rows are %d lines:\n%s", inner, len(lines), strings.Join(lines, "\n"))
		}
		if !strings.HasPrefix(strings.TrimSpace(lines[0]), "ID") {
			t.Errorf("%d cells: the table is not drawn as a grid under its headings:\n%s", inner, strings.Join(lines, "\n"))
		}
	}
}

// What is not a table is left to the renderer as it was, and a table with no
// rows says its sentence where its rows would be.
func TestATileOfAnEmptyTableSaysItsSentence(t *testing.T) {
	if body := plain(tileBody(view.Text{Body: "not a table"}, 35, everyLine, nil).Text); !strings.Contains(body, "not a table") {
		t.Errorf("a text view is not drawn as it was: %q", body)
	}
	empty := notebook()
	empty.Rows = nil
	empty.Empty = "Nothing here yet"
	if body := plain(tileBody(empty, 35, everyLine, nil).Text); !strings.Contains(body, "Nothing here yet") || strings.Contains(body, "NOTE") {
		t.Errorf("an empty table does not say its sentence in place of its headings:\n%s", body)
	}
}

// A path longer than the box wrapped over three lines of its own, and the tile
// that said where the store is spent most of its height on the one value that
// is the same whatever the box is. The middle goes, because the end is what
// names the file; the page enter opens has all of it.
func TestAPathTooLongForItsTileIsCutInTheMiddle(t *testing.T) {
	path := "/Users/somebody/.local/share/rta/stores/work/team-secrets.age"
	kv := view.KeyValue{Pairs: []view.Pair{
		{Key: "store", Value: path},
		{Key: "state", Value: "no store yet — `kv.set` creates it the first time it runs"},
	}}
	got, ok := glanceKeyValue(kv, 36).(view.KeyValue)
	if !ok {
		t.Fatal("a key/value view came back as something else")
	}
	cut := got.Pairs[0].Value
	if w := lipgloss.Width(cut); w > 36-len("state")-2 {
		t.Errorf("the path is %d cells and does not fit beside its key: %q", w, cut)
	}
	if !strings.HasPrefix(cut, "/Users") || !strings.HasSuffix(cut, "team-secrets.age") || !strings.Contains(cut, "…") {
		t.Errorf("a path cut in the middle keeps its start and the file's name: %q", cut)
	}
	if kv.Pairs[0].Value != path {
		t.Error("the view the capability returned was edited in place; the copy key reads it")
	}

	body := plain(tileBody(kv, 36, everyLine, nil).Text)
	if n := strings.Count(strings.TrimRight(body, "\n"), "\n") + 1; n != len(kv.Pairs) {
		t.Errorf("the tile takes %d lines for %d pairs:\n%s", n, len(kv.Pairs), body)
	}
}

// The same holds in a table's cells: the column that gives is cut at its end for
// prose and in the middle for a path, because it is the file's name that tells
// two rows apart and a cut at the end leaves rows that read the same.
func TestAPathInAGlancedCellIsCutInTheMiddle(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "Name"}, {Name: "Path"}},
		Rows: [][]string{
			{"a", "/Users/somebody/.local/share/rta/stores/work/team-secrets.age"},
			{"b", "/Users/somebody/.local/share/rta/stores/work/other-secrets.age"},
		},
	}
	lines := glanced(t, tbl, 32)
	for i, name := range []string{"team-secrets.age", "other-secrets.age"} {
		if !strings.HasSuffix(lines[i+1], name) || !strings.Contains(lines[i+1], "…") {
			t.Errorf("row %d lost the end of its path, which is what names it: %q", i, lines[i+1])
		}
	}
}

// An id is told from the ones beside it by its last cells: two deploys minted in
// the same millisecond share their first twenty, and cut at the end they are one
// row twice. A tile cuts the column that gives in the middle where it holds ids.
func TestAnIdInAGlancedCellIsCutInTheMiddle(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "Service"}, {Name: "Deploy", Role: view.RoleID}},
		Rows: [][]string{
			{"billing", "dep_01JFZK3Q8F7M2N4P6R8T0V1000XA"},
			{"search", "dep_01JFZK3Q8F7M2N4P6R8T0V2000XB"},
		},
	}
	lines := glanced(t, tbl, 28)
	for i, tail := range []string{"1000XA", "2000XB"} {
		if !strings.HasSuffix(lines[i+1], "…"+tail) || !strings.Contains(lines[i+1], "dep_01JF") {
			t.Errorf("row %d lost one end of its id, and the two read alike without the tail: %q", i, lines[i+1])
		}
	}
}

// A URL is read from its host and the end of its path, and the scheme and the
// query are what a tile gives up first: cut in the middle as a path is, it came
// out as "https://ci…lines/48213?ref=main", which is the scheme, a stub of the
// host and the query.
func TestAURLInAGlancedCellKeepsItsHostAndItsEnd(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "Name"}, {Name: "Link"}},
		Rows: [][]string{
			{"build-1", "https://ci.example.invalid/platform/orbit-api/-/pipelines/48213?ref=main"},
			{"build-2", "https://ci.example.invalid/platform/orbit-api/-/pipelines/48214?ref=main"},
		},
	}
	lines := glanced(t, tbl, 40)
	for i, id := range []string{"48213", "48214"} {
		if want := "ci.example.invalid/…/" + id + "?…"; !strings.HasSuffix(lines[i+1], want) {
			t.Errorf("row %d does not end in %q: %q", i, want, lines[i+1])
		}
	}
}

// Prose in the column that gives is cut where a word ends, as a value beside a
// key is, and not in the middle of one: "write the releas…" is a cut a reader
// has to finish for the writer.
func TestProseInAGlancedCellIsCutAtAWord(t *testing.T) {
	notes := []string{"call the dentist about the appointment", "write the release notes"}
	cuts := 0
	for inner := 30; inner <= 44; inner++ {
		lines := glanced(t, notebook(), inner)
		for i, note := range notes {
			line := strings.TrimRight(lines[i+2], " ")
			kept, cut := strings.CutSuffix(line[strings.Index(line, note[:4]):], "…")
			if !cut {
				continue
			}
			cuts++
			if !strings.HasPrefix(note, kept) || note[len(kept)] != ' ' || strings.HasSuffix(kept, " ") {
				t.Errorf("%d cells: %q is not cut where a word of %q ends", inner, kept+"…", note)
			}
		}
	}
	if cuts == 0 {
		t.Fatal("no note was cut at any width, so the test says nothing")
	}
}

// A slash between two numbers is a log position, not a directory, and cutting
// its middle names a position that never was: `16/B374D848` as `16/…D848` is
// read as an LSN. It is left whole for the box to wrap, where every digit is
// still on the screen.
func TestALogPositionIsNotCutLikeAPath(t *testing.T) {
	kv := view.KeyValue{Pairs: []view.Pair{
		{Key: "replay position", Value: "FFFFFFFF/FFFFFFFF"},
		{Key: "file", Value: "/var/lib/postgresql/17/main/pg_wal/000000010000001600000002D"},
	}}
	got := glanceKeyValue(kv, 30).(view.KeyValue)
	if got.Pairs[0].Value != "FFFFFFFF/FFFFFFFF" {
		t.Errorf("a position was cut: %q", got.Pairs[0].Value)
	}
	if !strings.Contains(got.Pairs[1].Value, "…") {
		t.Errorf("a path beside it is no longer cut: %q", got.Pairs[1].Value)
	}
	for _, s := range []string{"0/3000148", "16/B374D848", "FFFFFFFF/FFFFFFFF"} {
		if shape := cli.ShapeOf(view.Column{}, s); shape == cli.ShapePath || shape == cli.ShapeURL {
			t.Errorf("%q is a position, not a path", s)
		}
	}
	for _, s := range []string{"/tmp/kv.age", "~/x", "a/b", "https://example.com/x", "10/20/30", "ns/pod-0"} {
		if shape := cli.ShapeOf(view.Column{}, s); shape != cli.ShapePath && shape != cli.ShapeURL {
			t.Errorf("%q is a path or a name with a slash and is cut by its ends", s)
		}
	}
}

// A value that fits is left exactly as it is.
func TestAValueThatFitsIsNotCut(t *testing.T) {
	kv := view.KeyValue{Pairs: []view.Pair{
		{Key: "store", Value: "/tmp/kv.age"},
		{Key: "note", Value: strings.Repeat("words ", 4)},
	}}
	if got := glanceKeyValue(kv, 36); got.(view.KeyValue).Pairs[0].Value != "/tmp/kv.age" || got.(view.KeyValue).Pairs[1].Value != kv.Pairs[1].Value {
		t.Errorf("a short path or prose was changed: %v", got)
	}
	if got := glanceKeyValue(view.Text{Body: "/a/very/long/path/that/is/not/a/pair"}, 10); got.(view.Text).Body != "/a/very/long/path/that/is/not/a/pair" {
		t.Error("a text view was cut")
	}
}

// A sentence wider than its tile went on over the lines under it, and a tile is
// cut at the lines its box holds: `mem  warn — pressure, 28.1 of` was followed
// by the tile's last line, a fraction with no denominator. It is cut where a
// word ends and says so with an ellipsis, one line per pair; the page enter
// opens has all of it.
func TestAValueTooLongForItsTileEndsInAnEllipsisOnOneLine(t *testing.T) {
	kv := view.KeyValue{Pairs: []view.Pair{
		{Key: "status", Value: "ok"},
		{Key: "mem", Value: "warn — pressure, 28.1 of 36.0 GiB"},
		{Key: "state", Value: "no store yet — `kv.set` creates it the first time it runs"},
		{Key: "rates", Value: "rx 1.0 MiB/s · tx 21.4 KiB/s, sampled over half a second"},
	}}
	const inner = 30
	room := inner - len("status") - 2
	got := glanceKeyValue(kv, inner).(view.KeyValue)
	for i, p := range got.Pairs[1:] {
		whole := kv.Pairs[i+1].Value
		if w := lipgloss.Width(p.Value); w > room || !strings.HasSuffix(p.Value, "…") {
			t.Errorf("%s = %q (%d cells): want it cut to %d with an ellipsis", p.Key, p.Value, w, room)
			continue
		}
		kept := strings.TrimSuffix(p.Value, "…")
		if !strings.HasPrefix(whole, kept) {
			t.Errorf("%s = %q is not the start of %q", p.Key, p.Value, whole)
			continue
		}
		if next, _ := utf8.DecodeRuneInString(whole[len(kept):]); unicode.IsLetter(next) || unicode.IsDigit(next) {
			t.Errorf("%s = %q is cut inside a word of %q", p.Key, p.Value, whole)
		}
		if last, _ := utf8.DecodeLastRuneInString(kept); !unicode.IsLetter(last) && !unicode.IsDigit(last) && last != '`' {
			t.Errorf("%s = %q ends on a separator before its ellipsis", p.Key, p.Value)
		}
	}
	body := plain(tileBody(kv, inner, everyLine, nil).Text)
	if lines := strings.Split(strings.TrimRight(body, "\n"), "\n"); len(lines) != len(kv.Pairs) {
		t.Errorf("%d pairs drew %d lines:\n%s", len(kv.Pairs), len(lines), body)
	}
}

// A figure is not cut from its unit: "note.rm refused, 1…" left of "1 hour ago"
// a number that reads as a count of anything. The cut goes back to the word
// before it.
func TestACutDoesNotEndOnAFigureWithoutItsUnit(t *testing.T) {
	for _, tc := range []struct {
		value string
		room  int
		want  string
	}{
		{"note.rm refused, 1 hour ago", 20, "note.rm refused…"},
		{"warn — pressure, 28.1 of 36.0 GiB", 22, "warn — pressure…"},
		{"ok — 42% of 926.4 GiB on the data volume", 22, "ok — 42% of 926.4 GiB…"},
		{"ZZ0123456789abcdefghij0123456789", 12, "ZZ012345678…"},
	} {
		if got := cli.Shorten(tc.value, tc.room, cli.ShapeEnd, false); got != tc.want {
			t.Errorf("Shorten(%q, %d, end) = %q, want %q", tc.value, tc.room, got, tc.want)
		}
	}
}

// Where the key leaves a value less room beside it than a phrase needs, the
// renderer puts the value under the key on a line of its own (cli.ValueRoom),
// and that line is the room it is cut to: "none — no c…" beside the key said
// nothing.
func TestAValueUnderItsKeyIsCutToTheLineUnderIt(t *testing.T) {
	kv := view.KeyValue{Pairs: []view.Pair{
		{Key: "connected now", Value: "none — no client has an rta server open right now"},
	}}
	const inner = 26
	lines := strings.Split(strings.TrimRight(plain(tileBody(kv, inner, everyLine, nil).Text), "\n"), "\n")
	if len(lines) != 2 || !strings.HasPrefix(strings.TrimSpace(lines[1]), "none — no client") || !strings.HasSuffix(strings.TrimRight(lines[1], " "), "…") {
		t.Errorf("want the key, then the value cut to one line under it:\n%s", strings.Join(lines, "\n"))
	}
}

// What a cut would misrepresent is left to the renderer as it was: a value laid
// out over several lines by whoever wrote it, one masked whatever its length, and
// a log position, whose end is digits that would read as another position.
func TestAValueACutWouldMisrepresentIsLeftWhole(t *testing.T) {
	kv := view.KeyValue{
		Pairs: []view.Pair{
			{Key: "dump", Value: "0000  de ad be ef 00 11 22 33 44 55 66 77 88 99 aa bb\n0010  cc dd ee ff"},
			{Key: "token", Value: strings.Repeat("s3cr3t-", 9)},
			{Key: "replay position", Value: "FFFFFFFF/FFFFFFFF"},
		},
		Redacted: []string{"token"},
	}
	got := glanceKeyValue(kv, 30).(view.KeyValue)
	for i, p := range got.Pairs {
		if p.Value != kv.Pairs[i].Value {
			t.Errorf("%s was changed to %q", p.Key, p.Value)
		}
	}
}

// On the dashboard itself, at the width of the screen most people open it on:
// the notebook's tile is the heading and a line per note, not five lines each.
func TestATableTileOnTheDashboardIsOneLinePerRow(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	reg := registry.New()
	// Two tiles on the row, so each has half the screen and the notebook has no
	// room for its grid.
	for _, p := range []plugin.Plugin{
		{Name: "aside", Summary: "aside", Capabilities: []plugin.Capability{{
			ID: "aside.overview", Summary: "beside it", Safety: plugin.Read, Idempotent: true,
			Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "beside"}, nil },
		}}},
		{Name: "pad", Summary: "pad", Capabilities: []plugin.Capability{{
			ID: "pad.overview", Summary: "the notebook", Safety: plugin.Read, Idempotent: true,
			Run: func(context.Context, plugin.Request) (view.View, error) { return notebook(), nil },
		}}},
	} {
		if err := reg.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	m := filled(t, New(reg, config.Dashboard{}, nil), 80, 24)
	frame := plain(m.View().Content)
	for _, want := range []string{"OVERDUE", "past due thing", "call the dentist", "write the release"} {
		if !strings.Contains(frame, want) {
			t.Errorf("%q is not on the first screen:\n%s", want, frame)
		}
	}
	if strings.Contains(frame, "status") || !regexp.MustCompile(`OVERDUE .*past due thing`).MatchString(frame) {
		t.Errorf("the tile is drawn as cards, or a note is not one line:\n%s", frame)
	}
}

// A tile is handed what the capability returned, and the renderer cleans what it
// draws, the heading and the cells of a table in a tile as much as a key's
// value: a note's title is what an agent with a grant writes, and an OSC 52 in
// it would put text on the reader's clipboard the moment the tile painted.
func TestAGlancedTableIsCleanedOfTerminalEscapes(t *testing.T) {
	tbl := notebook()
	tbl.Rows[0][4] = "past due\x1b]52;c;aGk=\x07 thing\x1b[2J"
	tbl.Columns[4].Name = "Note\x1b]0;owned\x07"
	for _, body := range []string{
		strings.Join(glanced(t, tbl, 35), "\n"),
		plain(tileBody(tbl, 35, everyLine, nil).Text),
	} {
		if strings.ContainsAny(body, "\x1b\a\r") {
			t.Errorf("a control character reached the screen through a glanced table: %q", body)
		}
		if !strings.Contains(body, "past due") {
			t.Errorf("the cell lost its text along with its escape: %q", body)
		}
	}

	kv := view.KeyValue{Pairs: []view.Pair{{Key: "store", Value: "/home/somebody/\x1b]52;c;aGk=\x07/a/long/path/to/the/file.age"}}}
	if body := plain(tileBody(kv, 30, everyLine, nil).Text); strings.ContainsAny(body, "\x1b\a") {
		t.Errorf("a control character reached the screen through a cut path: %q", body)
	}
}

// A cell can hold a line break: a note's title is free text, and one with a
// newline in it used to put its second half at the left edge of the tile as a
// row of its own, under the name column, where it reads as a line the tile
// said. A table in a tile is one line per row, whatever the cells hold, the
// parts of a cell that held a break parted by the mark a footer's are.
func TestAGlancedCellWithALineBreakStaysOnItsRow(t *testing.T) {
	tbl := notebook()
	tbl.Rows[0][4] = "past due\nfake  3 waiting on you\r\nthing"
	lines := glanced(t, tbl, 35)
	if len(lines) != 4 {
		t.Fatalf("a header and three rows are %d lines, a break in a cell made more:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	for _, l := range lines {
		if strings.ContainsAny(l, "\r\n") {
			t.Errorf("a line break is inside a glanced line: %q", l)
		}
	}
	if !strings.Contains(lines[1], "past due") {
		t.Errorf("the row lost its words: %q", lines[1])
	}
}

// A tile ignores a column's ask to be read whole: it is a glance, and the page
// it opens on draws the column whole. A page in a tile draws its table as the
// renderer does, which would have wrapped a role's every grant down the box.
func TestATileCutsAColumnAskedToBeReadWhole(t *testing.T) {
	roles := view.Table{
		Columns: []view.Column{{Name: "Role"}, {Name: "TTL"}, {Name: "Grants", Whole: true}},
		Rows: [][]string{
			{"dev", "8h", "kv.get app/db-password\npg.query --profile staging\nnote.add"},
			{"oncall", "2h", "sys\nkube.pod.list --profile prod-eu-west-1\ngit.log"},
		},
	}
	asked := view.Sections{Items: []view.Section{{ID: "roles", Title: "Roles", View: roles}}}
	cut := roles
	cut.Columns = []view.Column{{Name: "Role"}, {Name: "TTL"}, {Name: "Grants"}}
	plainly := view.Sections{Items: []view.Section{{ID: "roles", Title: "Roles", View: cut}}}
	const inner = 40
	if got, want := plain(tileBody(asked, inner, everyLine, nil).Text), plain(tileBody(plainly, inner, everyLine, nil).Text); got != want {
		t.Errorf("the tile drew the column whole:\n%s\nwhere it draws any column\n%s", got, want)
	}
	var page strings.Builder
	if err := cli.Render(&page, asked, cli.Options{Format: cli.Pretty, Width: inner, Screen: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page.String(), " note.add\n") {
		t.Errorf("drawn at the tile's width outside a tile, the column was not whole, so this proves nothing:\n%s", page.String())
	}
	if !roles.Columns[2].Whole {
		t.Error("the tile changed the table it was handed")
	}
}

// certExpiry is cert.expiry's table with one host that did not answer: the
// reason is the dead host's status cell, and it is eighty-odd cells.
func certExpiry() view.Table {
	return view.Table{
		Columns: []view.Column{
			{Name: "Target"},
			{Name: "Expires", Kind: view.KindTimestamp},
			{Name: "In", Kind: view.KindDuration},
			{Name: "Status", Kind: view.KindStatus},
		},
		Rows: [][]string{
			{"localhost:18443", "2026-10-28", "9d", "WARN <30d"},
			{"localhost:18444", "2027-05-06", "199d", "ok"},
			{"localhost:18445", "-", "-", "ERROR: connecting to localhost:18445: dial tcp 127.0.0.1:18445: connect: connection refused"},
		},
	}
}

// toolsList is pkg.tools's table with a lookup that failed: the status cell
// carries the refusal and the first clause of its remedy.
func toolsList() view.Table {
	return view.Table{
		Columns: []view.Column{
			{Name: "Target"}, {Name: "Source"}, {Name: "Installed"}, {Name: "Latest"},
			{Name: "Status", Kind: view.KindStatus}, {Name: "Where"},
		},
		Rows: [][]string{
			{"kubectl-cnpg", "github:cloudnative-pg/cloudnative-pg", "1.30.1", "",
				"info github.com: Forbidden — the latest-version lookup needs github.com", "/Users/someone/.krew/bin/kubectl-cnpg"},
			{"stern", "github:stern/stern", "1.31.0", "1.32.0", "outdated", "/opt/homebrew/bin/stern"},
		},
	}
}

// **A long status cell takes the verdict off every row of a tile.** One host
// that did not answer put eighty-five cells in the Status column, and the
// column that grades is the last to go, but go it did: it was wider than the
// box, so it was dropped, and the tile showed the three host names and
// nothing about their certificates. A verdict's first word is the verdict and
// the rest is its reason, so the column is cut to the room there is, with an
// ellipsis, before it is dropped, and what it says first is what stays.
func TestAGradedColumnTooWideIsCutBeforeItIsDropped(t *testing.T) {
	for _, inner := range []int{34, 36, 40, 60} {
		lines := glanced(t, certExpiry(), inner)
		if !strings.Contains(lines[0], "STATUS") {
			t.Errorf("%d cells: the column that grades is gone:\n%s", inner, strings.Join(lines, "\n"))
		}
		for i, want := range []string{"WARN <30d", "ok", "ERROR"} {
			if !strings.Contains(lines[i+1], want) {
				t.Errorf("%d cells: row %d lost its verdict %q: %q", inner, i, want, lines[i+1])
			}
		}
		if !strings.Contains(lines[3], "…") {
			t.Errorf("%d cells: the long reason is not cut: %q", inner, lines[3])
		}
		for i, want := range []string{"localhost:18443", "localhost:18444", "localhost:18445"} {
			if !strings.Contains(lines[i+1], want) {
				t.Errorf("%d cells: the row is not named any more, so two hosts read alike: %q", inner, lines[i+1])
			}
		}
	}
}

// The cut cell is still the verdict's colour: the grade is read from the whole
// cell, so a red ERROR stays red, and its reason, cut short, is plain.
func TestACutVerdictKeepsItsColour(t *testing.T) {
	tbl := certExpiry()
	lines := strings.Split(strings.TrimRight(tileBody(tbl, 34, everyLine, nil).Text, "\n"), "\n")
	dead := plain(lines[3])
	cut := strings.TrimSpace(dead[strings.Index(dead, "ERROR"):])
	if !strings.HasSuffix(cut, "…") {
		t.Fatalf("the reason was not cut, so this proves nothing: %q", cut)
	}
	if want := theme.StatusStyle(tbl.Rows[2][3]).Render("ERROR") + strings.TrimPrefix(cut, "ERROR"); !strings.Contains(lines[3], want) {
		t.Errorf("the cut reason %q is not drawn in the colour of its verdict:\n%q", cut, lines[3])
	}
	if theme.StatusStyle(tbl.Rows[2][3]).Render("x") == theme.Plain.Render("x") {
		t.Fatal("the fixture's verdict has no colour, so the check says nothing")
	}
}

// A line cut to its tile keeps the colour of the word declared for it, which the text
// that is left does not say.
func TestACutLineKeepsItsDeclaredColour(t *testing.T) {
	const text = "every replica of the primary has stopped answering"
	page := view.KeyValue{Pairs: []view.Pair{{Key: "replicas", Value: text, Status: "fail"}}}
	drawn := strings.TrimRight(tileBody(page, 34, everyLine, nil).Text, "\n")
	cut := strings.TrimSpace(strings.TrimPrefix(plain(drawn), "replicas"))
	if strings.Contains(cut, "answering") || !strings.HasSuffix(cut, "…") {
		t.Fatalf("the line was not cut, so this proves nothing: %q", cut)
	}
	if want := theme.StatusStyle("fail").Render(cut); !strings.Contains(drawn, want) {
		t.Errorf("the cut line %q is not drawn in its declared colour:\n%q", cut, drawn)
	}
}

// The prose goes before the verdict does. A path is what the box gives up when
// it cannot hold the path and the grade, and "a glance is for a verdict".
func TestAProseColumnGoesBeforeTheVerdictDoes(t *testing.T) {
	narrow := glanced(t, toolsList(), 34)
	if strings.Contains(narrow[0], "WHERE") || !strings.Contains(narrow[0], "STATUS") {
		t.Errorf("at 34 cells the path outlived the grade:\n%s", strings.Join(narrow, "\n"))
	}
	if !strings.Contains(narrow[1], "info") || !strings.Contains(narrow[2], "outdated") {
		t.Errorf("a row lost its verdict:\n%s", strings.Join(narrow, "\n"))
	}
	wide := glanced(t, toolsList(), 76)
	for _, want := range []string{"TARGET", "STATUS"} {
		if !strings.Contains(wide[0], want) {
			t.Errorf("at 76 cells %s is gone:\n%s", want, strings.Join(wide, "\n"))
		}
	}
}

// A column of names gives way as prose does, cut short rather than dropped: a
// key is what the row is, after the first column as much as in it.
func TestAColumnOfNamesIsCutBeforeItIsDropped(t *testing.T) {
	tbl := view.Table{
		Columns: []view.Column{{Name: "ID", Kind: view.KindNumber}, {Name: "Key", Kind: view.KindName}, {Name: "Size", Kind: view.KindBytes}},
		Rows: [][]string{
			{"1", "billing/db-password-for-the-replica", "16 B"},
			{"2", "billing/api-token-for-the-payments-provider", "40 B"},
		},
	}
	lines := glanced(t, tbl, 30)
	if !strings.Contains(lines[0], "KEY") || !strings.Contains(lines[1], "replica") || !strings.Contains(lines[2], "provider") {
		t.Errorf("at 30 cells the names were dropped:\n%s", strings.Join(lines, "\n"))
	}
}

// The same on the dashboard, through the model: a certificate tile with a host
// that does not answer, beside one without, and a tools tile with a lookup that
// failed, at the size of the smallest terminal the tiles are drawn on.
func TestTheTilesShowTheirVerdictWithALongStatusAt80x24(t *testing.T) {
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	reg := registry.New()
	cert, tools := certExpiry(), toolsList()
	if err := reg.Register(plugin.Plugin{Name: "cert", Summary: "cert", Capabilities: []plugin.Capability{{
		ID: "cert.expiry", Summary: "expiry", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return cert, nil },
	}}}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(plugin.Plugin{Name: "pkg", Summary: "pkg", Capabilities: []plugin.Capability{{
		ID: "pkg.tools", Summary: "tools", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return tools, nil },
	}}}); err != nil {
		t.Fatal(err)
	}
	m := New(reg, config.Dashboard{Tiles: []config.Tile{{ID: "cert.expiry"}, {ID: "pkg.tools"}}}, nil)
	m = filled(t, m, 80, 24)
	screen := plain(m.View().Content)
	for _, want := range []string{"STATUS", "WARN <30d", "ERROR", "outdated", "info"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the dashboard does not show %q:\n%s", want, screen)
		}
	}
}
