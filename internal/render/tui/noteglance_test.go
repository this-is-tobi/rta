package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// **The notebook's tile says what is overdue, by how much, and what it is.** In a
// box a third of a screen wide the list was `open  OVERDUE…  rotate the…`: how
// late was cut from the one column that says it, and the note was two words of
// itself, for a status every row had and a day nobody could read.
func TestTheNotesTileSaysHowLateEachNoteIsAndWhatItIs(t *testing.T) {
	t.Setenv("RTA_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	reg := realRegistry(t)
	now := time.Now()
	for _, n := range []map[string]any{
		{"title": "rotate the staging key", "due": now.AddDate(0, 0, -3).Format("2006-01-02")},
		{"title": "call the dentist", "due": now.Format("2006-01-02")},
		{"title": "renew the registrar before it lapses", "due": now.AddDate(0, 0, 1).Format("2006-01-02")},
		{"title": "write the release notes", "due": now.AddDate(0, 0, 20).Format("2006-01-02")},
		{"title": "ideas for the talk"},
	} {
		if _, err := mustCap(t, reg, "note.add").Run(context.Background(), plugin.NewRequest(n, false, false)); err != nil {
			t.Fatal(err)
		}
	}
	v, err := mustCap(t, reg, "note.list").Run(context.Background(), plugin.NewRequest(nil, false, false).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	m := filled(t, New(reg, config.Dashboard{Tiles: []config.Tile{{ID: "note.list"}}}, nil), 120, 24)
	if time.Now().Day() != now.Day() {
		t.Skip("midnight passed under the test")
	}
	lines := glanced(t, v, 35)
	want := []string{
		"DUE         NOTE",
		"OVERDUE 3d  rotate the staging key",
		"today       call the dentist",
		"in 1d       renew the registrar…",
		"in 20d      write the release notes",
		"            ideas for the talk",
	}
	if len(lines) != len(want) {
		t.Fatalf("the tile is\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	for i := range want {
		if strings.TrimRight(lines[i], " ") != want[i] {
			t.Errorf("line %d is %q, want %q", i, lines[i], want[i])
		}
	}
	// The line over the tiles reads the same cells: the day a note is due today and
	// the one tomorrow ask for something, the one in three weeks does not.
	line := plain(m.View().Content)
	for _, said := range []string{"1 OVERDUE", "1 today", "1 in 1d"} {
		if !strings.Contains(line, said) {
			t.Errorf("%q is not said over the tiles:\n%s", said, line)
		}
	}
	if strings.Contains(line, "1 in 20d") {
		t.Errorf("a note due in three weeks is said to need attention:\n%s", line)
	}
	// The number a row's keys are given is on the list they open, cut from the tile
	// and not from the answer.
	if got, ok := cellNamed(v.(view.Table), v.(view.Table).Rows[0], "id"); !ok || got != "1" {
		t.Errorf("the first row's number is %q, want 1", got)
	}
}
