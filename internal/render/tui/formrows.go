package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	huh "charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
)

// How a form is drawn: a box to a row, its name in a column the whole form
// shares and its answer to the right of it, and under the box the cursor is in,
// and under no other, what it is for.
//
// huh draws a box as a card of a title, its help and an input, with a blank row
// between two cards, which is four rows for a box of one line. A form of ten
// boxes showed four of them on a terminal of twenty-four rows, each repeating
// what the one above it said about the keys, and nobody could see what the form
// asks without walking it. The questions are the shape of a form and the help is
// about one of them at a time.
//
// huh keeps what it is good at: which box has the cursor, what a key does to it,
// what it refuses. This is a huh.Layout, the hook it has for drawing the groups
// some other way, so a form is still asked for its picture by its View, and a
// widget still draws the box that is being typed in, cursor, ghost and all. The
// widgets are built with no title and no help, which are drawn here.

// formBox is one box of a form: the widget huh drives, and what is drawn around it.
type formBox struct {
	widget huh.Field
	// typed is what a box of one line writes its value to (line).
	typed huh.Accessor[string]
	// name is the words on the left of the row.
	name string
	// head is the section the box opens, "" for none (withSection).
	head     string
	required bool
	// masked is a box whose text is not shown.
	masked bool
	// choices is what a list offers, nil for a box that is not one.
	choices []huh.Option[string]
	// help is what the box is for, said while the cursor is in it.
	help func() string
	// hint is what an empty box says in place of an answer, "" for nothing.
	hint func() string
	// from is who gave the answer the box shows, or gives one when it is left empty,
	// in few words, and "" where a person did or nobody does.
	from func() string
	// refused is why the box is not accepted as it is, naming it, "" for one that is.
	refused func() string
	// hidden is whether the box is not being asked about, nil for one that always is.
	hidden func() bool
}

// undrawn is a widget as huh holds it: it answers everything, and draws nothing.
//
// huh draws every box of the page after every message, for a view of its own that a
// form with a layout never shows, and the box the cursor is in twice. A list is drawn
// row by row for it and a text line by line, out of sight or not, so a key pressed in
// a long one was paid for several times over. The layout asks the widget itself (bare)
// for the one picture there is.
type undrawn struct{ huh.Field }

// View is the picture nobody looks at.
func (undrawn) View() string { return "" }

// Update is the widget's own. It hands back the wrapper, which huh keeps in its place.
func (u undrawn) Update(msg tea.Msg) (huh.Model, tea.Cmd) {
	_, cmd := u.Field.Update(msg)
	return u, cmd
}

// bare is the widget of a field, out of what huh was given of it (undrawn, textBox).
func bare(f huh.Field) huh.Field {
	switch u := f.(type) {
	case undrawn:
		return u.Field
	case textBox:
		return u.Field
	}
	return f
}

// newFormLayout is the layout of boxes, the words of each that a value can be in put on
// one line. **A box is one row, whatever its words hold**: a default with a newline in it,
// an example. The rows under one that took two would each be a row further down than the
// form counts, the last of them off the screen, and a click would land beside the box it
// was on. A name is one word (plugin.Field), and the help a paragraph, wrapped as one.
func newFormLayout(boxes []formBox) *formLayout {
	line := func(words func() string) func() string {
		return func() string { return oneLine(words()) }
	}
	for i, b := range boxes {
		boxes[i].hint = line(b.hint)
		boxes[i].from = line(b.from)
	}
	return &formLayout{boxes: boxes}
}

// asked is whether the box is on the form right now.
func (b formBox) asked() bool { return b.hidden == nil || !b.hidden() }

// formLayout lays a form out (huh.Layout) and keeps where its window is.
type formLayout struct {
	boxes []formBox
	// rows is how many rows there are to draw in, 0 for as many as it takes.
	rows int
	// width is what the form was given across.
	width int
	// sized is false from the moment huh hands every widget one width (GroupWidth)
	// until the ones that stand further in than a line of text are given theirs.
	sized bool
	// top is the first row drawn of a form taller than rows, and free whether it was
	// put there by the wheel, which the cursor's box does not move back until a key is
	// pressed (scroll).
	top  int
	free bool
	// over is the box each row drawn is of, -1 for one that is no box's.
	over []int
	// above and below are how many boxes are out of the window either way.
	above, below int
	// refusedAbove and refusedBelow are how many of those are refused.
	refusedAbove, refusedBelow int
	// walking is set while the cursor is taken over boxes nobody is leaving (goTo).
	walking bool
	// drawn is how many rows the multi-line box the cursor is in was last drawn at.
	drawn int
	// scrolled is the box of one line that shows the part of its value its cursor is in, at
	// the width it has now, and -1 for none yet (line).
	scrolled int
}

const (
	// railWidth is the mark in front of the box the cursor is in, and the space
	// that keeps every other box in line with it.
	railWidth = 2
	// labelGap is what stands between a name and its answer.
	labelGap = 2
	// leadWidth is the glyph an answer begins with: a prompt for text, an arrow
	// for a choice.
	leadWidth = 2
	// narrowestInput is the narrowest an answer may be beside its name. With less
	// the name goes above, and the answer has the whole row.
	narrowestInput = 24
	// textRows is how tall a multi-line box opens: enough to say that it takes
	// more than a line, and no more, since an empty one is as empty at six.
	textRows = 2
	// tallestText is as many rows as the text area draws, whatever it is given.
	tallestText = 99
	// unsized is what a form nobody gave a width is laid out at.
	unsized = 80
)

const (
	textLead   = "> "
	choiceLead = "▾ "
	// refusedLead is where the prompt is on a refusal under a box.
	refusedLead = "✗ "
	// requiredMark stands beside the name of a box that has to be answered. What
	// it means is on the border under the form (legend).
	requiredMark = " *"
)

// boxColumns is where a row's two halves go.
type boxColumns struct {
	label, input int
	// stacked says the name stands above its answer and not beside it.
	stacked bool
	// names is each box's name as it fits the column, by box.
	names []string
}

// columns is the form's one pair of columns. Measured over every box, one a
// condition hides included, so that answering the question a hidden box waits for
// moves no other box sideways.
func (l *formLayout) columns() boxColumns {
	inner := max(l.width-railWidth, 1)
	names := make([]string, len(l.boxes))
	longest := 0
	for i, b := range l.boxes {
		names[i] = textclean.Terminal(b.name)
		longest = max(longest, measure.Width(names[i])+markWidth(b))
	}
	c := boxColumns{label: min(longest, l.width/3), names: names}
	c.input = inner - c.label - labelGap
	if c.input >= narrowestInput {
		if cut, distinct := cutNames(l.boxes, names, c.label); distinct {
			c.names = cut
			return c
		}
	}
	return boxColumns{label: 0, input: max(inner-labelGap, leadWidth+1), stacked: true, names: names}
}

func markWidth(b formBox) int {
	if b.required {
		return measure.Width(requiredMark)
	}
	return 0
}

// cutNames is every name in the cells the column has, and whether no two of them
// read the same, which is what a cut must not make of two different boxes.
//
// Cut in the middle, because the names of one form begin alike (`target-host`,
// `target-port`), and because where the cut falls is moved until two that would
// still meet do not.
func cutNames(boxes []formBox, names []string, room int) ([]string, bool) {
	cut := func(head int) []string {
		out := make([]string, len(names))
		for i, name := range names {
			out[i] = cutMiddle(name, room-markWidth(boxes[i]), head)
		}
		return out
	}
	distinct := func(cut []string) bool {
		whole := map[string]string{}
		for i, short := range cut {
			if was, seen := whole[short]; seen && was != names[i] {
				return false
			}
			whole[short] = names[i]
		}
		return true
	}
	half := room / 2
	for _, step := range []int{0, 1, -1, 2, -2, 3, -3, 4, -4, 5, -5} {
		if head := half + step; head > 0 && head < room-1 {
			if out := cut(head); distinct(out) {
				return out, true
			}
		}
	}
	return names, false
}

// cutMiddle is s in room cells, with what does not fit taken out of its middle
// after its first head cells.
func cutMiddle(s string, room, head int) string {
	width := measure.Width(s)
	if width <= room {
		return s
	}
	if room < 3 {
		return measure.Truncate(s, max(room, 0), "")
	}
	head = min(max(head, 1), room-2)
	return measure.Truncate(s, head, "") + "…" + measure.TruncateLeft(s, width-(room-head-1), "")
}

// GroupWidth is asked by huh before it sizes a group's widgets: every box of the
// form is as wide as the answer column.
func (l *formLayout) GroupWidth(_ *huh.Form, _ *huh.Group, w int) int {
	l.width, l.sized = w, false
	return l.columns().input
}

// drawnBox is one box as rows, and what they are rows of.
type drawnBox struct {
	box   int
	lines []string
}

// View draws the form: the rows of every box asked about, and of those the window
// around the box the cursor is in.
func (l *formLayout) View(f *huh.Form) string {
	if l.width <= 0 {
		f.WithWidth(unsized)
	}
	cols := l.columns()
	l.size(cols)
	focused := l.focused(f)

	var drawn []drawnBox
	for i, b := range l.boxes {
		if b.asked() {
			drawn = append(drawn, drawnBox{box: i})
		}
	}
	fixed := 0
	for i := range drawn {
		if b := drawn[i].box; b != focused {
			drawn[i].lines = l.head(b)
			fixed += len(drawn[i].lines) + l.shortest(b, cols)
		}
	}
	for i := range drawn {
		if b := drawn[i].box; b == focused {
			drawn[i].lines = l.head(b)
			own := l.open(f, b, cols, l.leaves(fixed+len(drawn[i].lines)), len(drawn[i].lines))
			fixed += len(drawn[i].lines) + len(own)
			drawn[i].lines = append(drawn[i].lines, own...)
		}
	}
	for i := range drawn {
		if b := drawn[i].box; b != focused {
			own := l.closed(b, cols, l.leaves(fixed))
			fixed += len(own) - l.shortest(b, cols)
			drawn[i].lines = append(drawn[i].lines, own...)
		}
	}
	return l.window(drawn, focused)
}

// focused is the box the cursor is in, -1 for none.
func (l *formLayout) focused(f *huh.Form) int {
	at := bare(f.GetFocusedField())
	return slices.IndexFunc(l.boxes, func(b formBox) bool { return b.widget == at })
}

// leaves is how many rows the boxes that take used rows leave of the window: as
// many as anybody wants where there is no window.
func (l *formLayout) leaves(used int) int {
	if l.rows <= 0 {
		return 1 << 16
	}
	return max(l.rows-used, 0)
}

// size gives the widgets that stand further in than a line of text the width they
// have there. huh gives every widget of a group one width, which is a line's.
//
// Drawn once at it, for nobody: a list and a text know how far they can be scrolled by
// what they last drew, and one that has drawn nothing yet does not go to its cursor.
//
// A list is as tall as its options until somebody is in it (open). One with no height of
// its own draws every option after every key, in whichever box, to learn that much.
func (l *formLayout) size(cols boxColumns) {
	if l.sized {
		return
	}
	l.sized, l.scrolled = true, -1
	for _, b := range l.boxes {
		if _, line := b.widget.(*huh.Input); line {
			continue
		}
		b.widget.WithWidth(cols.input - leadWidth)
		if list, ok := b.widget.(*huh.Select[string]); ok {
			list.Height(l.listRows(b, cols))
		}
		b.widget.View()
	}
}

// head is the rule of the section box i opens.
func (l *formLayout) head(i int) []string {
	if l.boxes[i].head == "" {
		return nil
	}
	return []string{strings.Repeat(" ", railWidth) + theme.PanelTitle.Render(sectionRule(l.boxes[i].head))}
}

// shortest is the fewest rows box i takes without the cursor in it.
func (l *formLayout) shortest(i int, cols boxColumns) int {
	rows := 1
	if _, text := l.boxes[i].widget.(*huh.Text); text {
		rows = textRows
	}
	if cols.stacked {
		rows++
	}
	return rows + len(l.refusal(l.boxes[i], cols))
}

// open is the box the cursor is in: its answer as the widget draws it, then what
// it is for. spare is how many rows the other boxes leave it, and above how many
// rows of its own already stand over it.
//
// A list or a long text takes what the others leave, and up to half the window
// where they leave less: a list of two rows is no list to choose from, and the
// boxes it covers come back with the cursor's next move.
func (l *formLayout) open(f *huh.Form, i int, cols boxColumns, spare, above int) []string {
	b, width := l.boxes[i], cols.input-leadWidth
	var row, line string
	credited := false
	switch w := b.widget.(type) {
	case *huh.Input:
		w.Placeholder(b.hint())
		line, credited = b.typing(l.line(w, i, cols.input), cols.input)
	case *huh.Text:
		// Of a text that holds something nothing says here who gave it, and the
		// whole of it is not read for that: it can be thousands of lines.
		if w.GetValue() == "" {
			_, credited = b.row(width)
		}
	default:
		row, credited = b.row(width)
	}
	refusal := l.refusal(b, cols)
	under := slices.Concat(refusal, l.said(b, cols, i, credited))
	most := func(want, own int) int {
		if l.rows <= 0 {
			return want
		}
		room := max(spare-own-len(under), l.rows/2)
		room = min(room, l.rows-above-own-min(len(under), max(len(refusal), 1)))
		return min(want, max(room, 1))
	}
	over := 0
	if cols.stacked {
		over = 1
	}
	var answer []string
	switch w := b.widget.(type) {
	case *huh.Input:
		answer = []string{line}
	case *huh.Text:
		w.Placeholder(b.hint())
		holds := max(l.textRows(i, cols), textRows)
		if rows := min(holds, most(tallestText, over)); rows != l.drawn {
			// Through the height of the whole text, which is what takes the text
			// back to its first row: given more rows where it stood, it kept the
			// rows above it out of sight and drew blank ones under it.
			w.Lines(holds)
			l.drawn = rows
		}
		w.Lines(l.drawn)
		answer = led(held(textLead), strings.Split(w.View(), "\n"))
	case *huh.Select[string]:
		w.Title(listTitle(row))
		w.Height(most(l.listRows(b, cols), over+1) + 1)
		answer = led(held(choiceLead), strings.Split(w.View(), "\n"))
	case *huh.MultiSelect[string]:
		// The filter is drawn after the title, so a list being narrowed has none.
		if filterHoldsEsc(f) {
			row = ""
		}
		w.Title(listTitle(row))
		w.Height(most(l.listRows(b, cols), over+1) + 1)
		toItsCursor(w)
		answer = led(held(choiceLead), strings.Split(w.View(), "\n"))
	case *huh.Confirm:
		answer = led(held(choiceLead), append([]string{row}, strings.Split(w.View(), "\n")...))
	default:
		answer = strings.Split(w.View(), "\n")
	}
	if room := l.rows - above - over - len(answer); l.rows > 0 && len(under) > max(room, 0) {
		under = under[:max(room, 0)]
	}
	return l.beside(b, cols, i, slices.Concat(answer, under), true)
}

// line is the row of the box of one line that the cursor is in, as its widget draws it.
//
// Of a value longer than its box the widget shows a part, and it takes another part when
// its cursor leaves the one it showed: not when it is given its width, which is after its
// value. So a form opened on a long value, or in a window made narrower, had a part to
// draw that its box has no room for. huh wraps what it draws, and the row that is taken
// of it was empty, or held the words the value begins with and no cursor.
//
// A part of the right width can be too wide even so. The widget counts a character at a
// time, and a sign with the mark that makes a picture of it is one cell to it and two on
// most screens. It is given less room then, by as much as it took too much.
//
// The last cell of the row is left free. The widget draws its cursor after the text or on
// it, and a text that ends there says nothing of a cursor after it that was cut off.
func (l *formLayout) line(w *huh.Input, i, width int) string {
	draw := func() (string, int) {
		row, _, _ := strings.Cut(l.boxes[i].picture(w), "\n")
		over := measure.Width(strings.TrimRight(ansi.Strip(row), " ")) - (width - 1)
		return measure.Truncate(row, width, ""), over
	}
	row, over := draw()
	if over <= 0 && l.scrolled == i {
		return row
	}
	l.scrolled = i
	for room := width - leadWidth - 2; room > 0; room -= over {
		// Drawn on twice the width, which leaves huh nothing to wrap. The text is given what
		// the prompt leaves, less a cell for the cursor: so a long one while that is worked out.
		w.Prompt(strings.Repeat(" ", 2*width-1-room)).WithWidth(2 * width)
		w.Prompt(textLead)
		aroundItsCursor(w, l.boxes[i].typed, room)
		if row, over = draw(); over <= 0 {
			break
		}
	}
	return row
}

// picture is a box of one line as its widget draws it, with what signs in to an address in it
// covered: a password typed into a url is as much on the screen as one in a box that asks for
// it, and stays there for as long as the form is open.
//
// Drawn by a copy that holds the value covered. The widget has one way to hide what it holds,
// which is to hide all of it, and a character stands for each that is covered, so the cursor
// and the part that is shown of a long value are where they were.
func (b formBox) picture(w *huh.Input) string {
	held, _ := w.GetValue().(string)
	shown := textclean.Covered(held)
	if b.masked || shown == held {
		return w.View()
	}
	drawn := *w
	drawn.Value(&shown)
	return drawn.View()
}

// aroundItsCursor has a box of one line take the part of its value to show again, with room
// cells for it: the cursor where it was, and what stands on both sides of it in sight.
//
// The widget says of its cursor only what its keys do. So it deletes what is after the
// cursor, in a copy: completions read the value itself meanwhile, on another goroutine
// (syncString). It keeps its cursor as it is given the whole value back, and is walked
// from there. A cursor at the end needs no walk, and most are: every step begins its
// blinking anew, and nobody here can return the command that goes on with it.
func aroundItsCursor(w *huh.Input, value huh.Accessor[string], room int) {
	refused := w.Error() != nil
	press := func(k tea.KeyPressMsg, times int) {
		for range times {
			w.Update(k)
		}
	}
	text := value.Get()
	w.Value(&text)
	w.Update(nil)
	// As the widget holds it, which is without what a line cannot: a line break, half a letter.
	held := text
	if measure.Width(held) <= room {
		w.Accessor(value)
		return
	}
	press(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl}, 1)
	before := text
	w.Accessor(value)
	if measure.Width(before) <= room/2 {
		press(tea.KeyPressMsg{Code: tea.KeyHome}, 1)
		press(tea.KeyPressMsg{Code: tea.KeyRight}, len([]rune(before)))
	} else {
		after := len([]rune(measure.Truncate(held[len(before):], room/2, "")))
		press(tea.KeyPressMsg{Code: tea.KeyRight}, after)
		press(tea.KeyPressMsg{Code: tea.KeyLeft}, after)
	}
	if refused {
		// Any key makes it forget what it refuses, and this one asks it again.
		press(tea.KeyPressMsg{Code: tea.KeyEnter}, 1)
	}
}

// toItsCursor scrolls a list to the option its cursor is on. huh does it for a list of one
// answer as its height is set, and for one of several only once a key is pressed in it: the
// first of those, a space most often, was pressed on a row nobody could see. So it is given
// a key that says nothing, and asked again what it refuses, which any key makes it forget.
func toItsCursor(list *huh.MultiSelect[string]) {
	refused := list.Error() != nil
	list.Update(tea.KeyPressMsg{})
	if refused {
		list.Blur()
		list.Focus()
	}
}

// closed is a box the cursor is not in: its answer, cut to its row.
func (l *formLayout) closed(i int, cols boxColumns, spare int) []string {
	b := l.boxes[i]
	lead := textLead
	if _, input := b.widget.(*huh.Input); !input {
		lead = choiceLead
	}
	if _, text := b.widget.(*huh.Text); text {
		lead = textLead
		answer := led(theme.Subtle.Render(lead), l.excerpt(i, cols, textRows+spare))
		return l.beside(b, cols, i, slices.Concat(answer, l.refusal(b, cols)), false)
	}
	row, _ := b.row(cols.input - leadWidth)
	return l.beside(b, cols, i, append([]string{theme.Subtle.Render(lead) + row}, l.refusal(b, cols)...), false)
}

// row is a box on one line of width cells: its answer and who gave it, or what an
// empty one says in place of both. credited is whether all of who gave it is there.
//
// An answer too long for the line is cut before the words about it are, down to half
// of it: `db.staging` in a box is read one way when an environment put it there and
// another when a person did, and what is lost to a cut in the middle of a long name
// is less than that.
func (b formBox) row(width int) (line string, credited bool) {
	answer := b.answer()
	if answer == "" {
		hint := b.hint()
		return theme.Subtle.Render(measure.Truncate(hint, width, "…")), measure.Width(hint) <= width
	}
	if b.from() == "" {
		return cutMiddle(answer, width, width/2), true
	}
	credit, whole := b.credit(max(width-measure.Width(answer), width/2) - 1)
	left := width - measure.Width(credit) - 1
	return cutMiddle(answer, left, left/2) + " " + theme.Subtle.Render(credit), whole
}

// credit is who gave a box its answer in room cells, and whether that is all of it.
func (b formBox) credit(room int) (string, bool) {
	words := "(" + b.from() + ")"
	return measure.Truncate(words, max(room, 0), "…"), measure.Width(words) <= room
}

// typing is the line of a one-line box with the cursor in it, as its widget draws it
// across width cells, and who gave the answer after it where the line has the room.
// Nothing of the answer is cut for it, since that is what is being typed. The cursor
// stands in the space between the two, so the words are where they were before it
// came.
func (b formBox) typing(line string, width int) (string, bool) {
	held, _ := b.widget.GetValue().(string)
	if held == "" {
		return line, measure.Width(b.hint()) < width-leadWidth
	}
	if b.from() == "" {
		return line, true
	}
	cells := measure.Width(textclean.Covered(held))
	if b.masked {
		cells = len([]rune(held))
	}
	at := leadWidth + cells + 1
	credit, whole := b.credit(width - at)
	if !whole || strings.TrimSpace(ansi.Strip(measure.TruncateLeft(line, at, ""))) != "" {
		return line, false
	}
	return measure.Truncate(line, at, "") + theme.Subtle.Render(credit), true
}

// listTitle is a row as a list's title. huh draws no title for an empty one, and the
// filter goes with it.
func listTitle(row string) string {
	if row == "" {
		return " "
	}
	return row
}

// excerpt is a multi-line answer in at most rows rows, and never in fewer than an
// empty one has. What does not fit is counted on the last of them.
func (l *formLayout) excerpt(i int, cols boxColumns, rows int) []string {
	b, width := l.boxes[i], cols.input-leadWidth
	text := b.answer()
	if text == "" {
		hint, _ := b.row(width)
		return append([]string{hint}, slices.Repeat([]string{""}, textRows-1)...)
	}
	lines := strings.Split(measure.Wrap(text, width, ""), "\n")
	if rows = max(rows, textRows); len(lines) > rows {
		left := len(lines) - rows + 1
		lines = append(lines[:rows-1:rows-1], theme.Subtle.Render(fmt.Sprintf("… %d more lines", left)))
	}
	last := len(lines) - 1
	if credit, whole := b.credit(width - measure.Width(lines[last]) - 1); whole && b.from() != "" {
		lines[last] += " " + theme.Subtle.Render(credit)
	}
	for len(lines) < textRows {
		lines = append(lines, "")
	}
	return lines
}

// answer is what the box holds, as text.
func (b formBox) answer() string {
	switch v := b.widget.GetValue().(type) {
	case bool:
		if v {
			return "yes"
		}
		return "no"
	case []string:
		names := make([]string, len(v))
		for i, picked := range v {
			names[i] = b.chosen(picked)
		}
		return strings.Join(names, ", ")
	case string:
		switch {
		case b.choices != nil:
			return b.chosen(v)
		case b.masked:
			// What the widget draws for it, one mark a character: a box that
			// was left reads as it did with the cursor in it.
			return strings.Repeat("*", len([]rune(v)))
		}
		if _, text := b.widget.(*huh.Text); text {
			// A tab is the four spaces the text area makes of it: a terminal goes on to
			// a stop of its own, and the row would be longer than it was measured.
			return strings.TrimRight(strings.ReplaceAll(textclean.Terminal(v), "\t", "    "), "\n")
		}
		return strings.TrimSpace(oneLine(textclean.Terminal(textclean.Covered(v))))
	}
	return ""
}

// chosen is the words a list shows for one of its values.
func (b formBox) chosen(value string) string {
	for _, o := range b.choices {
		if o.Value == value {
			return o.Key
		}
	}
	return optionWords(value)
}

// refusal is why a box is not accepted, under its answer whether the cursor is in it
// or not: a box somebody tabbed past is refused where it is.
func (l *formLayout) refusal(b formBox, cols boxColumns) []string {
	why := b.refused()
	if why == "" {
		return nil
	}
	lines := inWords(why, cols.input-leadWidth)
	for i, line := range lines {
		lines[i] = theme.BadText.Render(line)
	}
	return led(theme.BadText.Render(refusedLead), lines)
}

// said is what stands under the box the cursor is in: what it is for, once, over
// as many rows as the column needs. The whole name leads it where the column cut
// it, and who gave the answer ends it where the row does not say (credited).
func (l *formLayout) said(b formBox, cols boxColumns, i int, credited bool) []string {
	help := strings.TrimSpace(b.help())
	if whole := textclean.Terminal(b.name); cols.names[i] != whole {
		help = clauses(whole, help)
	}
	if !credited {
		help = clauses(help, b.from())
	}
	if help == "" {
		return nil
	}
	lines := inWords(help, cols.input-leadWidth)
	for i, line := range lines {
		lines[i] = strings.Repeat(" ", leadWidth) + theme.Subtle.Render(line)
	}
	return lines
}

// inWords is s in lines of width cells, broken between words: `--max-uses` is what
// somebody types next, and cut after a dash it reads as two. A word wider than a line
// has no other place to break.
func inWords(s string, width int) []string {
	wrapped := wrapWords(s, width)
	lines := make([]string, 0, len(wrapped))
	for _, line := range wrapped {
		lines = append(lines, strings.Split(measure.Hardwrap(line, max(width, 1), false), "\n")...)
	}
	return lines
}

// clauses is what a help line says of two things, either of them possibly nothing.
func clauses(first, second string) string {
	if first == "" || second == "" {
		return first + second
	}
	return first + " — " + second
}

// held is a mark of the box the cursor is in, in the colour a form gives what is
// chosen (theme.Form).
func held(mark string) string {
	return lipgloss.NewStyle().Foreground(theme.Primary).Render(mark)
}

// led puts lead in front of the first line and keeps the rest in line with it.
func led(lead string, lines []string) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		if i == 0 {
			out[i] = lead + line
			continue
		}
		out[i] = strings.Repeat(" ", measure.Width(lead)) + line
	}
	return out
}

// beside is a box's lines with its name on the first of them, or above them all on
// a form too narrow for both, behind the rail where the cursor is.
func (l *formLayout) beside(b formBox, cols boxColumns, i int, lines []string, focused bool) []string {
	rail, name := strings.Repeat(" ", railWidth), lipgloss.NewStyle().Foreground(theme.Label)
	if focused {
		rail, name = held("┃ "), theme.PanelTitle
	}
	label := name.Render(cols.names[i])
	if b.required {
		label += theme.WarnText.Render(requiredMark)
	}
	out := make([]string, 0, len(lines)+1)
	if cols.stacked {
		out = append(out, rail+measure.Truncate(label, max(l.width-railWidth, 1), "…"))
		for _, line := range lines {
			out = append(out, rail+strings.Repeat(" ", labelGap)+line)
		}
		return out
	}
	for n, line := range lines {
		column := strings.Repeat(" ", cols.label)
		if n == 0 {
			column = label + strings.Repeat(" ", max(cols.label-measure.Width(label), 0))
		}
		out = append(out, rail+column+strings.Repeat(" ", labelGap)+line)
	}
	return out
}

// listRows is how many rows a list's choices take, one that wraps counted for all
// of its lines.
func (l *formLayout) listRows(b formBox, cols boxColumns) int {
	if _, wraps := b.widget.(*huh.Select[string]); !wraps {
		return max(len(b.choices), 1)
	}
	rows := 0
	for _, o := range b.choices {
		rows += lipgloss.Height(lipgloss.Wrap(o.Key, max(cols.input-2*leadWidth, 1), ",.-; "))
	}
	return max(rows, 1)
}

// textRows is how many rows the text of a multi-line box takes, as the widget that
// is typed in wraps it: a text area of the same width is asked, since a second
// expression of its wrapping would leave a row too many or one too few.
//
// Of as many lines as it can draw rows, and no more: a line takes a row at least, so
// the ones after those are out of sight whatever they hold.
func (l *formLayout) textRows(i int, cols boxColumns) int {
	text, _ := l.boxes[i].widget.GetValue().(string)
	if lines := strings.SplitN(text, "\n", tallestText+1); len(lines) > tallestText {
		text = strings.Join(lines[:tallestText], "\n")
	}
	area := textarea.New()
	area.Prompt, area.ShowLineNumbers, area.DynamicHeight = "", false, true
	area.SetWidth(cols.input - leadWidth)
	area.SetValue(text)
	return area.Height()
}

// window is the rows of the form there is room for, moved as little as it takes to
// show the box the cursor is in, and a row of the ones around it where there is
// one, so a form that goes on is seen to. One shorter than the window is drawn to
// its foot, as the panel around it is.
func (l *formLayout) window(drawn []drawnBox, focused int) string {
	var (
		lines      []string
		first, end int
	)
	l.over = l.over[:0]
	for _, d := range drawn {
		if d.box == focused {
			first, end = len(lines), len(lines)+len(d.lines)
		}
		lines = append(lines, d.lines...)
		l.over = append(l.over, slices.Repeat([]int{d.box}, len(d.lines))...)
	}
	if l.rows <= 0 || len(lines) <= l.rows {
		l.top, l.above, l.below, l.refusedAbove, l.refusedBelow = 0, 0, 0, 0, 0
		for len(lines) < l.rows {
			lines, l.over = append(lines, ""), append(l.over, -1)
		}
		return strings.Join(lines, "\n")
	}
	if !l.free {
		from, to := max(first-1, 0), min(end+1, len(lines))
		if to-from > l.rows {
			from, to = first, min(end, first+l.rows)
		}
		l.top = min(max(l.top, to-l.rows), from)
	}
	l.top = min(max(l.top, 0), len(lines)-l.rows)
	l.over = l.over[l.top : l.top+l.rows]

	l.above, l.below, l.refusedAbove, l.refusedBelow = 0, 0, 0, 0
	at := 0
	for _, d := range drawn {
		refused := 0
		if l.boxes[d.box].refused() != "" {
			refused = 1
		}
		switch {
		case at+len(d.lines) <= l.top:
			l.above++
			l.refusedAbove += refused
		case at >= l.top+l.rows:
			l.below++
			l.refusedBelow += refused
		}
		at += len(d.lines)
	}
	return strings.Join(lines[l.top:l.top+l.rows], "\n")
}

// position says where the cursor is among the boxes being asked, as "3 of 10",
// and nothing for a form of one box, which has no length to speak of. A box a
// condition hides (hideUnless) is not asked, so it is not counted; a heading
// (withSection) is a row of the box it opens and counts for nothing of its own.
func (l *formLayout) position(f *huh.Form) string {
	if f == nil || f.State != huh.StateNormal {
		return ""
	}
	focused := l.focused(f)
	at, total := 0, 0
	for i, b := range l.boxes {
		if !b.asked() {
			continue
		}
		total++
		if i == focused {
			at = total
		}
	}
	if total < 2 || at == 0 {
		return ""
	}
	return fmt.Sprintf("%d of %d", at, total)
}

// legend is what the border under the form says in as many cells as it has: how many
// boxes are out of the window, and of those how many are refused, and what the mark
// beside a name means where a box has one.
//
// What does not fit goes by how little is lost with it: what the mark means, which a
// form sent without the box says again, then how many boxes there are beside the
// refused ones, then the side where none is. The refused ones go last. Nothing else on
// the screen says there is one.
func (l *formLayout) legend(room int) string {
	var whole, short, refused []string
	for _, out := range []struct {
		way            string
		boxes, refused int
	}{{"↑", l.above, l.refusedAbove}, {"↓", l.below, l.refusedBelow}} {
		if out.boxes == 0 {
			continue
		}
		more := fmt.Sprintf("%s %d more", out.way, out.boxes)
		if out.refused == 0 {
			whole, short = append(whole, more), append(short, more)
			continue
		}
		count := fmt.Sprintf("%d %s", out.refused, strings.TrimSpace(refusedLead))
		whole = append(whole, more+", "+count)
		short, refused = append(short, out.way+" "+count), append(refused, out.way+" "+count)
	}
	says := [][]string{whole, short, refused}
	if slices.ContainsFunc(l.boxes, func(b formBox) bool { return b.required && b.asked() }) {
		says = slices.Insert(says, 0, append(slices.Clone(whole), strings.TrimSpace(requiredMark)+" required"))
	}
	for _, parts := range says {
		if s := strings.Join(parts, " · "); measure.Width(s) <= room {
			return s
		}
	}
	return ""
}
