package cli

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

func drawn(t *testing.T, body string, noColor bool, width int) string {
	t.Helper()
	var out bytes.Buffer
	if err := Render(&out, view.Text{Body: body, Markdown: true}, Options{Format: Pretty, NoColor: noColor, Width: width, Screen: true}); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

const noteBody = "# Deploy plan\n\nRoll out **staging** first, then *prod*.\n\n" +
	"- check `rta kv get db/password`\n- read [the runbook](https://example.org/run)\n\n" +
	"1. drain\n2. upgrade\n\n> careful with the replica\n\n```\nkubectl rollout restart deploy/api\n```\n\n---\n"

// Without colour the markers are what says what the text is, so they stay, and
// nothing a terminal would draw is added: the text reads as it was written,
// lists and quotes drawn with the glyphs every other screen uses.
func TestMarkdownWithoutColourKeepsItsMarkersAndReadsAsWritten(t *testing.T) {
	got := drawn(t, noteBody, true, 80)
	for _, want := range []string{
		"# Deploy plan",
		"Roll out staging first, then prod.",
		"• check `rta kv get db/password`",
		"• read the runbook (https://example.org/run)",
		"1. drain",
		"│ careful with the replica",
		"  kubectl rollout restart deploy/api",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the note lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\x1b") {
		t.Errorf("a note drawn without colour carries an escape:\n%q", got)
	}
	if strings.Contains(got, "```") || strings.Contains(got, "\n\n\n") {
		t.Errorf("the fence or a run of blank lines was drawn:\n%s", got)
	}
}

// With colour the markers give way to the styles they stand for.
func TestMarkdownWithColourStylesWhatTheMarkersSaid(t *testing.T) {
	got := drawn(t, noteBody, false, 80)
	plain := ansi.Strip(got)
	for _, want := range []string{"Deploy plan", "Roll out staging first, then prod.", "check rta kv get db/password"} {
		if !strings.Contains(plain, want) {
			t.Errorf("the note lacks %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "# Deploy") || strings.Contains(plain, "**") || strings.Contains(plain, "`rta") {
		t.Errorf("a marker was drawn as text where a style stands for it:\n%s", plain)
	}
}

// A code span is left as it is inside, since a ** in a command is not emphasis,
// and emphasis needs text on both sides of its markers.
func TestCodeAndArithmeticAreNotEmphasis(t *testing.T) {
	got := drawn(t, "run `ls **/*.go` and 5 * 3 * 2", true, 80)
	if !strings.Contains(got, "run `ls **/*.go` and 5 * 3 * 2") {
		t.Errorf("code or arithmetic was read as emphasis: %q", got)
	}
}

// A fence opens and closes a block where CommonMark says it does, which is
// where every other reader of a note or a page draws it: "```npm i``` fails"
// is a line of prose starting with a code span, a block of four backticks
// shows a fence of three, and a fence with words after it is a line of the
// block it is in. Read by their first three characters, each of these drew
// the rest of the text as code, or the code as text.
func TestAFenceOpensAndClosesABlockWhereCommonMarkDoes(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"a code span opening a line", "```npm i``` fails\nfor everyone", []string{"```npm i``` fails for everyone"}},
		{"three backticks inside four", "````\n```\nx\n````\nafter", []string{"  ```", "  x", "after"}},
		{"a fence with words after it", "```\nx\n``` y\n```\nafter", []string{"  x", "  ``` y", "after"}},
	} {
		got := drawn(t, tc.body, true, 80)
		lines := strings.Split(got, "\n")
		for _, w := range tc.want {
			if !slices.Contains(lines, w) {
				t.Errorf("%s: no line %q in:\n%s", tc.name, w, got)
			}
		}
	}
}

// Off a screen a table in a page is shown as written, which another program reads as one,
// and as written it is rows: drawn as paragraph text it was one line of pipes, joined with
// its neighbours.
func TestATableKeepsItsRows(t *testing.T) {
	const table = "| key | value |\n|-----|-------|\n| a   | [x](https://example.org) |"
	page := view.Sections{Items: []view.Section{{Title: "notes", View: view.Text{Body: "Before.\n\n" + table + "\n\nAfter.", Markdown: true}}}}
	for _, noColor := range []bool{true, false} {
		got := ansi.Strip(shownAs(t, page, Options{NoColor: noColor, Width: 80}))
		if !strings.Contains(got, table) {
			t.Errorf("the table is not shown as written (no colour %v):\n%s", noColor, got)
		}
		if !strings.Contains(got, "Before.\n\n| key") || !strings.Contains(got, "|\n\nAfter.") {
			t.Errorf("the table ran into the paragraphs around it (no colour %v):\n%s", noColor, got)
		}
	}
}

// A body that is the whole answer is the data: what a pipe is written is the file it
// came from. A page is read, so a body in one is laid out wherever it goes.
func TestMarkdownThatIsTheAnswerGoesIntoAPipeAsItWasWritten(t *testing.T) {
	const body = "# Tides\n\n- [a table](https://example.org)\n\n| at | height |\n|---:|--------|\n| 6 | **low** |\n"
	text := view.Text{Body: body, Markdown: true}
	if got := shownAs(t, text, Options{NoColor: true}); got != body {
		t.Errorf("a pipe is written\n%s\nwant the source\n%s", got, body)
	}
	page := view.Sections{Items: []view.Section{{Title: "notes", View: text}}}
	if got := shownAs(t, page, Options{NoColor: true}); !strings.Contains(got, "a table (https://example.org)") {
		t.Errorf("a page in a pipe is not laid out:\n%s", got)
	}
}

// A list item, a quote and a paragraph wrap inside the width, each continuing
// under itself.
func TestMarkdownWrapsInsideTheWidthAndHangsUnderItself(t *testing.T) {
	long := strings.Repeat("word ", 30)
	got := drawn(t, "- "+long+"\n\n> "+long+"\n\n"+long, true, 40)
	for _, line := range strings.Split(strings.TrimRight(got, "\n"), "\n") {
		if lipgloss.Width(line) > 40 {
			t.Errorf("a line is %d wide, past 40: %q", lipgloss.Width(line), line)
		}
	}
	if !strings.Contains(got, "\n  word") || !strings.Contains(got, "\n│ word") {
		t.Errorf("the item or the quote does not continue under itself:\n%s", got)
	}
}

// What the body carries cannot pass as a style or a command to the terminal:
// it is cleaned after the styling, as glamour's output was.
func TestAHostileNoteBodyIsCleanedAfterItIsStyled(t *testing.T) {
	got := drawn(t, "# hi\x1b]52;c;aGk=\x07 there\n\n**\x1b[2Jbold**", false, 80)
	if strings.Contains(got, "\x1b]52") || strings.Contains(got, "\x1b[2J") {
		t.Errorf("a control sequence from the body reached the terminal: %q", got)
	}
}

func noteOnScreen(t *testing.T, body string, opts Options) string {
	t.Helper()
	opts.Screen = true
	return shownAs(t, view.Text{Body: body, Markdown: true}, opts)
}

// On a screen it is drawn as every other table is, its columns under each other and a
// cell's own markdown read.
func TestATableIsDrawnAsOneOnAScreen(t *testing.T) {
	for name, table := range map[string]string{
		"with its pipes":    "| key | what it does |\n|:---:|--------------|\n| `a` | the **first**, see [x](https://example.org) |\n| long-key | a \\| b |\n| c |\n",
		"without the outer": "key | what it does\n--- | ---\n`a` | the **first**, see [x](https://example.org)\nlong-key | a \\| b\nc |\n",
	} {
		got := ansi.Strip(noteOnScreen(t, "Before.\n\n"+table+"\nAfter.", Options{Width: 80}))
		want := "Before.\n\nKEY       WHAT IT DOES\n`a`       the first, see x (https://example.org)\nlong-key  a | b\nc\n\nAfter.\n"
		if blankEnds(got) != want {
			t.Errorf("a table %s is drawn\n%s\nwant\n%s", name, got, want)
		}
	}
	// Narrow, nothing of it is cut or left out.
	narrow := ansi.Strip(noteOnScreen(t, "| key | value |\n|---|---|\n| a | one two three four five six seven eight nine ten |\n", Options{Width: 24}))
	for _, word := range strings.Fields("one two three four five six seven eight nine ten") {
		if !strings.Contains(narrow, word) {
			t.Errorf("a narrow table lost %q:\n%s", word, narrow)
		}
	}
	for _, line := range strings.Split(narrow, "\n") {
		if lipgloss.Width(line) > 24 {
			t.Errorf("a line is wider than the screen: %q", line)
		}
	}
}

func blankEnds(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.Join(lines, "\n")
}

// A column its table sets to the right is one of figures, whose digits line up by their
// place; one with a sentence in it stays on the left, where it can be wrapped.
func TestAMarkdownColumnOfFiguresIsSetRight(t *testing.T) {
	table := "| step | takes | why |\n|:---|---:|---:|\n| drain | 40 | the pods on it move to another node first |\n| upgrade | 1,120 | |\n"
	got := blankEnds(ansi.Strip(noteOnScreen(t, table, Options{Width: 80})))
	want := "STEP     TAKES  WHY\ndrain       40  the pods on it move to another node first\nupgrade  1,120\n"
	if got != want {
		t.Errorf("drawn\n%s\nwant\n%s", got, want)
	}
	for side, right := range map[string]bool{"---:": true, ":---": false, ":---:": false, "---": false} {
		got := ansi.Strip(noteOnScreen(t, "| n |\n| "+side+" |\n| 5 |\n| 1000 |\n", Options{Width: 80}))
		if strings.Contains(got, "   5") != right {
			t.Errorf("under %s the figures are drawn\n%s", side, got)
		}
	}
}

// A line of pipes is a table only over the line that makes it one.
// A row may stop short of its table's last column. A table that is hardly written at all is
// shown as its author typed it: drawn, a few kilobytes of it take gigabytes.
func TestATableItsLinesLeaveEmptyIsAsItWasWritten(t *testing.T) {
	short := noteOnScreen(t, "| Name | Port | Note |\n|---|---|---|\n| api |\n| web | 443 |\n", Options{Width: 60})
	if strings.Contains(short, "|") || !strings.Contains(short, "api") || !strings.Contains(short, "443") {
		t.Errorf("rows that stop short are drawn as:\n%s", short)
	}
	const cols, rows = 300, 300
	body := strings.Repeat("|a", cols) + "|\n" + strings.Repeat("|-", cols) + "|\n" + strings.Repeat("|\n", rows)
	got := noteOnScreen(t, "before\n\n"+body+"\nafter\n", Options{Width: 60})
	if lines := strings.Count(got, "\n|\n"); lines == 0 || len(got) > 2*len(body) {
		t.Errorf("%d bytes are drawn as %d, with %d lines as written", len(body), len(got), lines)
	}
	if !strings.Contains(got, "before") || !strings.Contains(got, "after") {
		t.Error("what is around it is gone")
	}
}

func TestProseWithAPipeInItIsNoTable(t *testing.T) {
	for _, body := range []string{"run a | b\nthen c", "a | b\n---", "| a | b |\n| - |\n| c | d |", "|\n|-|"} {
		if got := noteOnScreen(t, body, Options{Width: 80}); strings.Contains(got, "RUN A") || strings.Contains(ansi.Strip(got), "A  B") {
			t.Errorf("%q was drawn as a table:\n%s", body, got)
		}
	}
}

// A block labelled with a language is drawn in its colours, and any other muted, as it
// always was.
func TestAFencedBlockIsDrawnInItsLanguage(t *testing.T) {
	body := "```yaml\nname: api\n# why\n\nrun: |\n  echo\n```\n\n~~~ JSON title=x\n{\"a\": 1}\n~~~\n\n```\nplain\n```\n"
	got := noteOnScreen(t, body, Options{Width: 80})
	key := lipgloss.NewStyle().Foreground(theme.Label)
	for _, want := range []string{
		"  " + key.Render("name") + ": api", "  " + theme.Subtle.Render("# why"),
		"  {" + key.Render(`"a"`) + ": " + lipgloss.NewStyle().Foreground(theme.Primary).Render("1") + "}",
		"  " + theme.Subtle.Render("plain"),
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the note lacks %q:\n%q", want, got)
		}
	}
	if plain, want := ansi.Strip(got), "  name: api\n  # why\n  \n  run: |\n    echo\n\n  {\"a\": 1}\n\n  plain\n"; plain != want {
		t.Errorf("the blocks read\n%q\nwant\n%q", plain, want)
	}
}

// A pane clips what is wider than it, so a command in a block was cut there and could
// not be read. A terminal wraps it by itself, and copies it whole when it does.
func TestALineOfABlockWiderThanAPaneIsWrapped(t *testing.T) {
	const command = "kubectl --context staging rollout restart deployment/api deployment/worker"
	for _, word := range []string{"", "sh"} {
		body := "```" + word + "\n" + command + "\n```\n"
		pane := ansi.Strip(noteOnScreen(t, body, Options{Width: 30, Fill: true}))
		for _, line := range strings.Split(pane, "\n") {
			if lipgloss.Width(line) > 30 {
				t.Errorf("a line of a %q block is wider than its pane: %q", word, line)
			}
		}
		if strings.Join(strings.Fields(pane), " ") != command {
			t.Errorf("a %q block in a pane reads %q", word, pane)
		}
		if got := ansi.Strip(noteOnScreen(t, body, Options{Width: 30})); got != "  "+command+"\n" {
			t.Errorf("a %q block at a terminal reads %q", word, got)
		}
	}
}

// A block nothing closes is one to the end of the text.
func TestABlockNothingClosesIsDrawnToTheEnd(t *testing.T) {
	if got := ansi.Strip(noteOnScreen(t, "a\n```sh\necho 1\n\n# two\n", Options{Width: 80})); got != "a\n  echo 1\n  \n  # two\n" {
		t.Errorf("reads %q", got)
	}
}
