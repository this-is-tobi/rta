package tui

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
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

// A text is copied to be put in a file or run, so `y` copies it and not the JSON of the
// view it is in, whose line breaks are spelled out. An answer of any other shape, a page
// with a text in it and a text with nothing in it are copied as JSON.
func TestCopyingATextCopiesTheTextItself(t *testing.T) {
	const patch = "--- a/x\n+++ b/x\n@@ -1 +1 @@\n-old\n+a line wide enough that no pane of this width has the room to show it on the one line that it is\n"
	for name, tc := range map[string]struct {
		view        view.View
		says, holds string
	}{
		"a patch":             {view.Text{Body: patch, Syntax: "diff"}, "copied the text", patch},
		"markdown":            {view.Text{Body: "# Tides\n\n- **one**\n", Markdown: true}, "copied the text", "# Tides\n\n- **one**\n"},
		"a page with a patch": {view.Sections{Items: []view.Section{{ID: "p", View: view.Text{Body: patch}}}}, "copied as JSON", ""},
		"no text":             {view.Text{Empty: "nothing changed"}, "copied as JSON", ""},
	} {
		stdin := fakeClipboard(t)
		m := onResult(t, tc.view)
		label := "y copy json"
		if tc.holds != "" {
			label = "y copy text"
		}
		if keys := plainFooter(m); !strings.Contains(keys, label) {
			t.Errorf("%s: the bar does not say %q: %q", name, label, keys)
		}
		next, cmd := m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
		if batch, ok := cmd().(tea.BatchMsg); !ok || len(batch) != 2 {
			t.Errorf("%s: not sent to both the clipboard and the terminal", name)
		}
		if got := settleCopy(t, next.(Model), cmd).flash; got != tc.says {
			t.Errorf("%s: it says %q, want %q", name, got, tc.says)
		}
		copied, err := os.ReadFile(stdin)
		if err != nil {
			t.Fatal(err)
		}
		if tc.holds != "" && string(copied) != tc.holds {
			t.Errorf("%s: the clipboard holds %q, want %q", name, copied, tc.holds)
		}
	}

	t.Setenv("PATH", t.TempDir())
	next, cmd := onResult(t, view.Text{Body: patch}).Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if got := settleCopy(t, next.(Model), cmd).flash; !strings.HasPrefix(got, "sent the text to the terminal") {
		t.Errorf("with no clipboard program it says %q", got)
	}
}
