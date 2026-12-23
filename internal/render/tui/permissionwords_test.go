package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/toolcall"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The words of the permission column are short, so the page that says what the keys do says
// what they mean: every one of them, beside the sentence the line above the bar has for it.
func TestTheCataloguesHelpSaysWhatThePermissionWordsMean(t *testing.T) {
	for _, size := range [][2]int{{44, 14}, {60, 20}, {80, 24}, {120, 40}, {200, 60}} {
		m, _ := catalogueAt(t, size[0], size[1])
		label := fmt.Sprintf("%dx%d", size[0], size[1])
		m = press(t, m, "?")
		if missing := missingFromTheOverlay(m); len(missing) > 0 {
			t.Errorf("%s: the overlay does not list %v", label, missing)
		}
		// Read as one run of words, since a narrow terminal takes a sentence to a second line.
		lines, visible := m.helpList()
		said := strings.Join(strings.Fields(ansi.Strip(strings.Join(lines, " "))), " ")
		for _, want := range []string{
			"what an agent needs",
			"read an agent can call it at once",
			"read by grant an agent needs a grant you issue first",
			"write an agent needs a grant you issue first",
			"reveal an agent needs a grant you issue first",
			"destructive an agent needs a grant you issue first",
			"write · yours never for an agent — yours alone",
		} {
			if !strings.Contains(said, want) {
				t.Errorf("%s: the overlay does not say %q:\n%s", label, want, ansi.Strip(strings.Join(lines, "\n")))
			}
		}
		for top := 0; top <= max(len(lines)-visible, 0); top++ {
			m.helpScroll = top
			frame := strings.Split(ansi.Strip(m.View().Content), "\n")
			if len(frame) > size[1] {
				t.Errorf("%s at line %d: the frame is %d lines", label, top, len(frame))
			}
			for _, line := range frame {
				if ansi.StringWidth(line) > size[0] {
					t.Errorf("%s at line %d: %d cells wide: %q", label, top, ansi.StringWidth(line), line)
				}
			}
		}
	}

	// The dashboard has no such column, and its page is of keys alone.
	d, _ := realModel(t, 120, 40)
	d = press(t, d, "?")
	if lines, _ := d.helpList(); strings.Contains(ansi.Strip(strings.Join(lines, "\n")), "what an agent needs") {
		t.Error("the dashboard's overlay explains a column the dashboard does not have")
	}
}

// needAlone is what an agent needs for c on a machine where nothing is configured.
func needAlone(c plugin.Capability) agentNeed { return agentNeed{Need: toolcall.NeedOf(c, nil)} }

// Every word the column can have is on that page: a new one is a word nobody explains.
func TestEveryPermissionWordIsExplained(t *testing.T) {
	_, reg := realModel(t, 80, 24)
	explained := map[string]bool{}
	for _, c := range permissionKinds {
		explained[permissionText(c, needAlone(c))] = true
	}
	for _, c := range reg.Capabilities() {
		text := permissionText(c, needAlone(c))
		if class, yours := strings.CutSuffix(text, " · yours"); yours {
			text = "write · yours"
			if class == "" {
				t.Errorf("%s names no class", c.ID)
			}
		}
		if !explained[text] {
			t.Errorf("%s is %q, which the catalogue's help does not explain", c.ID, text)
		}
	}
}

// The search box has the same words at the end of its rows, and no sentence.
func TestTheSearchResultsHaveThePermissionWordsOfTheCatalogue(t *testing.T) {
	m, _ := realModel(t, 100, 40)
	for query, want := range map[string]string{
		"kv.get": "reveal", "net.dns": "read by grant", "gen.password": "read", "note.rm": "destructive", "lock.add": "write · yours",
	} {
		found := searchingFor(t, m, query)
		line := frameLineWith(t, plain(found.View().Content), "❯ "+query+"  ")
		if got := strings.TrimRight(line, " │↓"); !strings.HasSuffix(got, " "+want) {
			t.Errorf("the row of %s is %q, want it to end with %q", query, got, want)
		}
	}
}

// searchingFor is the dashboard with the query typed into its search box.
func searchingFor(t *testing.T, m Model, query string) Model {
	t.Helper()
	m = press(t, m, "/")
	for _, r := range query {
		m = press(t, m, string(r))
	}
	if m.query != query {
		t.Fatalf("the box holds %q, want %q", m.query, query)
	}
	return m
}

// frameLineWith is the first line of a frame that has the text.
func frameLineWith(t *testing.T, frame, text string) string {
	t.Helper()
	for _, line := range strings.Split(frame, "\n") {
		if strings.Contains(line, text) {
			return line
		}
	}
	t.Fatalf("no line has %q:\n%s", text, frame)
	return ""
}

// The page explains each word with the capability it is the word of, so the sentence
// beside it is the one that capability has on the line above the bar.
func TestThePermissionKindsAreCapabilitiesThatCouldBe(t *testing.T) {
	for _, c := range permissionKinds {
		if !plugin.ValidSafety(string(c.Safety)) {
			t.Errorf("%+v has no safety class", c)
		}
		if c.HumanOnly && c.NeedsGrant || c.Reveals && c.Safety == plugin.Read {
			t.Errorf("%+v could not be registered", c)
		}
	}
}
