package cli

import (
	"bytes"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

func shownAs(t *testing.T, v view.View, opts Options) string {
	t.Helper()
	var out bytes.Buffer
	if opts.Format == "" {
		opts.Format = Pretty
	}
	if err := Render(&out, v, opts); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

const manifest = "# the api\nname: api\nreplicas: 3\nimage: \"registry.example.com/platform/orbit/api:1.4.2\"\n" +
	"command: run the server with every flag it was given on the day it was first deployed\n"

func TestATextInAKnownLanguageIsDrawnInItsColours(t *testing.T) {
	got := shownAs(t, view.Text{Body: manifest, Syntax: "yaml"}, Options{Screen: true, Width: 100})
	for part, style := range map[string]lipgloss.Style{
		"# the api": theme.Subtle, "replicas": lipgloss.NewStyle().Foreground(theme.Label), "3": lipgloss.NewStyle().Foreground(theme.Primary),
		`"registry.example.com/platform/orbit/api:1.4.2"`: theme.AccentTxt,
	} {
		if !strings.Contains(got, style.Render(part)) {
			t.Errorf("%q is not in its colour:\n%q", part, got)
		}
	}
	patch := shownAs(t, view.Text{Body: "@@ -1 +1 @@\n-old\n+new\n", Syntax: "diff"}, Options{Screen: true, Width: 100})
	if !strings.Contains(patch, theme.BadText.Render("-old")) || !strings.Contains(patch, theme.GoodText.Render("+new")) {
		t.Errorf("the lines a patch takes away and adds are not told apart:\n%q", patch)
	}
}

// What a colour is for is the reading, so the text is the same one, broken in the same
// places, whether it is drawn in any or not: at every width, and beside a key.
func TestAColourMovesNothing(t *testing.T) {
	for _, body := range []string{
		manifest,
		"{\"url\": \"https://example.com/a/very/long/path/that/no/terminal/has/the/room/for\", \"list\": [1, 2, 3], \"name\":   \"spaced   out\"}",
		"key: \u00e9t\u00e9 \u65e5\u672c\u8a9e\u65e5\u672c\u8a9e\u65e5\u672c\u8a9e\u65e5\u672c\u8a9e\u2003wide \u00a0 blanks\n\n\n  trailing   \nnon\u2011breaking-hyphen: a-b-c-d-e-f-g-h-i-j-k-l-m\n",
		"\ttabbed: 1\r\nnext: \"a\r\n b\"\n",
	} {
		for _, width := range []int{0, 16, 17, 23, 40, 79, 200} {
			for name, of := range map[string]func(syntax string) view.View{
				"a text": func(syntax string) view.View { return view.Text{Body: body, Syntax: syntax} },
				"a line": func(syntax string) view.View {
					return view.KeyValue{Pairs: []view.Pair{{Key: "status", Value: "ok"}, {Key: "body", Value: body, Status: view.StatusPlain, Syntax: syntax}}}
				},
			} {
				opts := Options{Screen: true, Width: width}
				got, want := shownAs(t, of("yaml"), opts), shownAs(t, of(""), opts)
				if ansi.Strip(got) != ansi.Strip(want) {
					t.Errorf("%s at %d cells is laid out otherwise in colour:\n%q\nwant\n%q", name, width, ansi.Strip(got), ansi.Strip(want))
				}
				if got == want {
					t.Errorf("%s at %d cells has no colour", name, width)
				}
			}
		}
	}
}

// The TUI draws a page a line at a time, with a border on each side: a colour a line
// leaves open runs into the border, and one the line before opened is not there when
// the page is scrolled past it.
func TestNoColourRunsPastItsLine(t *testing.T) {
	body := "a: \"a string that is long enough to be broken over several lines of a narrow screen\"\nb: \"one\n  two\"\n"
	for i, line := range strings.Split(shownAs(t, view.Text{Body: body, Syntax: "yaml"}, Options{Screen: true, Width: 24}), "\n") {
		if ansi.Strip(line) == "" {
			continue
		}
		if !strings.HasSuffix(line, "\x1b[m") && strings.Contains(line, "\x1b[") {
			t.Errorf("line %d leaves its colour open: %q", i, line)
		}
		if strings.Contains(ansi.Strip(line), "several") && !strings.Contains(line, theme.AccentTxt.Render(strings.TrimSpace(ansi.Strip(line)))) {
			t.Errorf("line %d lost the colour of the string it is part of: %q", i, line)
		}
	}
}

func TestATextIsDrawnPlainWhereAColourSaysNothing(t *testing.T) {
	for name, v := range map[string]view.View{
		"in no language":           view.Text{Body: manifest},
		"in one nobody here knows": view.Text{Body: manifest, Syntax: "klingon"},
		"past what is worth it":    view.Text{Body: strings.Repeat("a: 1\n", maxPainted/5+1), Syntax: "yaml"},
	} {
		if got := shownAs(t, v, Options{Screen: true, Width: 100}); strings.Contains(got, "\x1b") {
			t.Errorf("a text %s carries an escape", name)
		}
	}
	if got := shownAs(t, view.Text{Body: manifest, Syntax: "yaml"}, Options{Screen: true, Width: 100, NoColor: true}); got != manifest {
		t.Errorf("without colour the text is not the text:\n%q", got)
	}
	// What a pipe is written is a file.
	if got := shownAs(t, view.Text{Body: manifest, Syntax: "yaml"}, Options{NoColor: true}); got != manifest {
		t.Errorf("a pipe is written something else:\n%q", got)
	}
}

// A body is somebody else's text, and a colour of its own would pass for one of ours:
// a removed line drawn as an added one.
func TestATextsOwnEscapesAreNotDrawn(t *testing.T) {
	green := "\x1b[32m"
	got := shownAs(t, view.Text{Body: "@@ -1 +1 @@\n-" + green + "old\n+new\n", Syntax: "diff"}, Options{Screen: true, Width: 100})
	if strings.Contains(got, green) || !strings.Contains(got, theme.BadText.Render("-old")) {
		t.Errorf("the text's own colour was drawn: %q", got)
	}
}

// A document that opens with a word a line is graded by says nothing about how anything
// is.
func TestADocumentIsNotGradedByItsFirstWord(t *testing.T) {
	got := shownAs(t, view.KeyValue{Pairs: []view.Pair{{Key: "body", Value: "failed: 1\n", Syntax: "yaml"}}}, Options{Screen: true, Width: 100})
	if !strings.Contains(got, lipgloss.NewStyle().Foreground(theme.Label).Render("failed")) || strings.Contains(got, theme.BadText.Render("failed")) {
		t.Errorf("the document is drawn as %q", got)
	}
}

// Colours go by where each character is in the text, and over any other text they would
// be on whatever happened to be there.
func TestATextThatIsNotTheOneSaidIsLeftAlone(t *testing.T) {
	st := newStyles(false)
	for _, shown := range []string{"b: 1", "a: 2", "a: 1 and more"} {
		if got := st.paintCode(shown, "a: 1", "yaml"); got != shown {
			t.Errorf("%q was painted as if it were another text: %q", shown, got)
		}
	}
	if got := st.paintCode("a:\n1", "a: 1", "yaml"); got == "a:\n1" {
		t.Error("the text as it is wrapped was not painted")
	}
}

// Every log GitHub stores begins with a byte-order mark, which is not a character anybody
// sees and must not cost the log its colours.
func TestALogIsDrawnByHowBadItsLinesAre(t *testing.T) {
	log := "\ufeff2026-12-23T10:20:01Z ##[error]no such file\n2026-12-23T10:20:02Z WARN slow\n2026-12-23T10:20:03Z done, 0 errors\n"
	for name, v := range map[string]view.View{
		"a text": view.Text{Body: log, Syntax: "log"},
		"a line": view.KeyValue{Pairs: []view.Pair{{Key: "log", Value: log, Syntax: "log"}}},
	} {
		got := shownAs(t, v, Options{Screen: true, Width: 100})
		for _, part := range []string{theme.BadText.Render("##[error]no such file"), penOf(theme.WarnText).down + "WARN", "done, 0 errors"} {
			if !strings.Contains(got, part) {
				t.Errorf("%s does not hold %q:\n%q", name, part, got)
			}
		}
	}
}

func TestAMaskedLineIsAMask(t *testing.T) {
	got := shownAs(t, view.KeyValue{Pairs: []view.Pair{{Key: "body", Value: `{"a": 1}`, Syntax: "json"}}, Redacted: []string{"body"}},
		Options{Screen: true, Width: 100})
	if !strings.Contains(ansi.Strip(got), view.Mask) || strings.Contains(got, "1") && strings.Contains(ansi.Strip(got), "1") {
		t.Errorf("the masked line reads %q", ansi.Strip(got))
	}
}

// A report is markdown, where a text in a language is a code block: without one, a patch
// is a list, its lines run together, and a file's comment is a heading.
func TestAReportFencesATextUnderItsLanguage(t *testing.T) {
	for _, tc := range []struct{ body, syntax, want string }{
		{"@@ -1 +1 @@\n-a\n+b\n", "diff", "```diff\n@@ -1 +1 @@\n-a\n+b\n```\n"},
		{"# a\n", "klingon", "```klingon\n# a\n```\n"},
		{"a: |\n  ```\n  b\n  ````\n", "yaml", "`````yaml\na: |\n  ```\n  b\n  ````\n`````\n"},
		{"prose", "", "prose\n"},
	} {
		if got := shownAs(t, view.Text{Body: tc.body, Syntax: tc.syntax}, Options{Format: Markdown, NoColor: true}); got != tc.want {
			t.Errorf("a text in %q is reported as\n%q\nwant\n%q", tc.syntax, got, tc.want)
		}
	}
	both := view.Text{Body: "# Tides\n", Markdown: true, Syntax: "yaml"}
	if got := shownAs(t, both, Options{Format: Markdown, NoColor: true}); got != "# Tides\n" {
		t.Errorf("markdown that names a language as well is reported as %q", got)
	}
}
