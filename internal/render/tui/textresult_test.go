package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A text in a language is drawn in its colours, and the line over it says which it is, as
// it says markdown. Its words, and where they are on the screen, are those of the text.
func TestATextInALanguageIsDrawnInItsColoursAndNamed(t *testing.T) {
	const body = "# the api\nreplicas: 3\nimage: \"registry.example.com/orbit/api-of-a-very-long-name/that-is-wider-than-the-pane/api:1.4.2\"\n"
	plainly, named := onResult(t, view.Text{Body: body}), onResult(t, view.Text{Body: body, Syntax: "yaml"})

	if meta := plain(named.resultMeta()); !strings.Contains(meta, "yaml") {
		t.Errorf("the line over it says %q", meta)
	}
	if meta := plain(plainly.resultMeta()); strings.Contains(meta, "yaml") {
		t.Errorf("the line over a text in no language says %q", meta)
	}

	lines := func(m Model) (coloured, stripped []string) {
		content := m.viewport.GetContent()
		_, content, _ = strings.Cut(content, "# the")
		return strings.Split(content, "\n"), strings.Split(ansi.Strip(content), "\n")
	}
	_, was := lines(plainly)
	drawn, is := lines(named)
	if strings.Join(is, "\n") != strings.Join(was, "\n") {
		t.Errorf("in its colours it is laid out as\n%s\nand without as\n%s", strings.Join(is, "\n"), strings.Join(was, "\n"))
	}
	for i, line := range drawn {
		if strings.Contains(is[i], "replicas") && line == is[i] {
			t.Errorf("no colour is on %q", line)
		}
		if ansi.StringWidth(line) > named.viewport.Width() {
			t.Errorf("a line is wider than the pane: %q", is[i])
		}
	}
}
