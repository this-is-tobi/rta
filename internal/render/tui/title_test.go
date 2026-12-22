package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/match"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The dashboard's search, the catalogue's filter and the command list are the
// three places a person looks a capability up, and each finds it by what it is
// called as well as by its ID.
func TestEverySearchFindsACapabilityByItsTitle(t *testing.T) {
	m, _ := realModel(t, 120, 40)

	m.query = "system"
	if got := m.searchResults(); len(got) == 0 || got[0].ID != "sys.overview" {
		t.Errorf("the dashboard search finds %v for system, want sys.overview first", firstIDs(got))
	}
	m.query = "sys.cpu"
	if got := m.searchResults(); len(got) == 0 || got[0].ID != "sys.cpu" {
		t.Errorf("an exact ID finds %v first, want sys.cpu", firstIDs(got))
	}
	m.query = ""

	var targets []string
	for _, it := range m.list.Items() {
		targets = append(targets, it.FilterValue())
	}
	ranks := catalogueFilter("system", targets)
	if len(ranks) == 0 || !strings.HasPrefix(targets[ranks[0].Index], "sys.overview ") {
		t.Errorf("the catalogue filter does not put sys.overview first for system")
	}

	m.selected = 1
	open := typed(t, openList(t, m), "system")
	if len(open.commands.shown) == 0 || open.commands.entries[open.commands.shown[0]].label != "sys.overview" {
		t.Fatalf("the command list does not put sys.overview first for system")
	}
	if frame := plain(open.View().Content); !strings.Contains(frame, "System · ") {
		t.Errorf("the found entry does not say what it is called:\n%s", frame)
	}

	m.selected, m.query, m.searchEditing = 0, "system", true
	if frame := plain(m.renderSearchTile(120, true)); !strings.Contains(frame, "sys.overview  System · ") {
		t.Errorf("the search box does not follow the ID with the title:\n%s", frame)
	}
}

func firstIDs(caps []plugin.Capability) []string {
	var out []string
	for _, c := range caps {
		out = append(out, c.ID)
		if len(out) == 3 {
			break
		}
	}
	return out
}

// A title is a plugin's own text and is drawn on the person's terminal, so it
// is cleaned where it is drawn as every other word of a plugin's is, whatever
// registration already refuses.
func TestATitleWithAnEscapeNeverReachesTheScreenRaw(t *testing.T) {
	m, _ := realModel(t, 120, 40)
	c := plugin.Capability{ID: "demo.item.list", Title: "Ev\x1b]52;c;aGk=\x07il\nTwo"}
	got := titled(c, "list items", 80)
	// The line reads what the open list was typed, so it needs one.
	m.commands = &commandList{}
	line := m.commandLine(command{kind: commandCapability, label: c.ID, detail: "list items", cap: c},
		match.Result{}, false, 100, commandsBox{label: 20, keyWidth: 2})
	for name, out := range map[string]string{"titled": got, "commandLine": line} {
		if strings.Contains(out, "\x1b]") || strings.ContainsAny(out, "\x07\n") {
			t.Errorf("%s carries the title raw: %q", name, out)
		}
		if !strings.Contains(ansi.Strip(out), "Ev") {
			t.Errorf("%s does not draw the title at all, so the test proves nothing: %q", name, out)
		}
	}
}

// The title follows the ID only where the row can spare it: the summary is what
// says what an entry does, and it keeps the room it needs to say anything.
func TestATitleGivesWayToTheSummary(t *testing.T) {
	c := plugin.Capability{ID: "sys.overview", Title: "System"}
	summary := "One-screen host health: cpu, memory, load, disk, uptime"
	if got := titled(c, summary, 60); got != "System · "+summary {
		t.Errorf("with room, titled = %q", got)
	}
	if got := titled(c, summary, 20); got != summary {
		t.Errorf("without room, titled = %q, want the summary alone", got)
	}
	if got := titled(plugin.Capability{ID: "a.b"}, summary, 60); got != summary {
		t.Errorf("untitled, titled = %q", got)
	}
}
