package tui

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The line over a result: what a person decides by, before they read the answer.

// resultMeta is the line under the panel's title, in the order it is needed: what the
// call may have changed, where the answer came from, how much came back and where in it
// the cursor is, when it is from, how it is arranged, what is in it, and how long it took
// where that was long. A line too narrow for all of that gives up the last of it first
// (fitMeta).
//
// **What is not worth a decision is not on it.** It opened with the safety class and
// `idempotent` on every answer, and on the most of them that was two words to say that
// nothing had happened, ahead of what the person had asked for.
//
// Blank and not missing where there is nothing to say, since the pane holds a line for it
// (metaLines); only an error has none, which is drawn as itself.
func (m Model) resultMeta() string {
	if m.result.err != nil {
		return ""
	}
	var parts []metaPart
	if class := m.classSaid(); class != "" {
		parts = append(parts, metaPart{forms: []string{class}})
	}
	parts = append(parts, m.fromSaid()...)
	parts = append(parts, quietEach(m.countSaid())...)
	parts = append(parts, m.timeSaid(time.Now())...)
	parts = append(parts, quietEach(m.arrangedSaid())...)
	parts = append(parts, quietEach(m.contentsSaid())...)
	if took := m.result.tookSaid(); took != "" {
		parts = append(parts, quiet(took))
	}
	// What the answer could not produce, or what a person should know about
	// it, said above the fold for every kind of answer that can carry it. A
	// page's title list is its table of contents, and a page that lost three
	// of its sections lists the survivors exactly as confidently as a whole
	// one does; a table, a value or a tree is no different. Only the head:
	// which parts and why is the renderer's job, since the pane draws through
	// cli.Render, which prints the warnings under the answer, and a second
	// copy here drew every one of them twice — in a narrower block that
	// truncated the messages the first copy wrapped.
	//
	// One head for every kind, and not one per kind: a table's own warnings
	// were headed as whole on their own and as partial inside a page — the
	// grant roster among them, flat until a role stood — and a key/value
	// list's, a text's, a tree's and a chart's were not headed at all.
	if head := warningsHead(pageWarnings(m.result.view)); head != "" {
		short, _, _ := strings.Cut(head, " (")
		parts = append(parts, warns(head, short))
	}
	return " " + fitMeta(parts, m.viewport.Width())
}

// classSaid is the safety class of a call that could change something, in the shared
// status colours, and "" for a read.
//
// The class is a cue (theme.Cue) and no grade: it says what the call may do, so it
// keeps its colour under every setting of how status is drawn. It is the word the
// catalogue has for the capability (classWord), so that the value `kv get` hands back
// is not headed by a write.
func (m Model) classSaid() string {
	switch m.current.Safety {
	case plugin.Write, plugin.Destructive:
		word := classWord(m.current)
		class, _ := theme.Cue(word)
		return class.Render(word)
	}
	return ""
}

// countSaid is how much came back, and the place of the cursor in it.
func (m Model) countSaid() []string {
	var said []string
	switch v := m.result.view.(type) {
	case view.Table:
		// Of the answer as it came, which a filter leaves as it is: the line
		// under this one says how many of its rows are shown (filterLine).
		all := v
		if t, ok := m.result.returned.(view.Table); ok {
			all = t
		}
		// Not over an empty listing's sentence, which the pane draws in
		// place of the grid: "0 of 0 rows" above "nothing is locked" says
		// the same thing twice, the second time as a figure. The count stays
		// over an empty grid, where it is what says nothing came back.
		if len(all.Rows) > 0 || all.Empty == "" {
			said = append(said, rowCount(all))
		}
		if m.walked() {
			said = append(said, fmt.Sprintf("row %d/%d", m.row+1, len(v.Rows)))
		}
	case view.KeyValue:
		said = append(said, format.CountOf(len(v.Pairs), "field"))
	case view.Tree:
		if n := countNodes(v.Roots); n > 0 || v.Empty == "" {
			said = append(said, format.CountOf(n, lineWord(true)))
			if m.walked() {
				said = append(said, fmt.Sprintf("%s %d/%d", lineWord(true), m.row+1, n))
			}
		}
	case view.Chart:
		said = append(said, seriesCount(v))
	case view.Text:
		// The lines its writer gave it: a page of Markdown is drawn in others, and one
		// line is there to be seen.
		if n := strings.Count(strings.TrimRight(v.Body, "\n"), "\n") + 1; n > 1 && !v.Markdown {
			said = append(said, format.CountOf(n, "line"))
		}
	case view.Sections:
		// Which row the cursor is on, as a table's own line says; on a page
		// of several lists, which list too, since the count is of that list's
		// rows and "row 1/1" alone does not say which list has one.
		if cur, ok := m.cursorIn(v); ok && m.walked() {
			name, at := cur.line(), fmt.Sprintf("%d/%d", cur.row+1, cur.stops())
			if len(walkedLists(v)) > 1 || cur.heading {
				name = cmp.Or(cur.title, cur.section)
			}
			if cur.heading {
				if at = "open"; m.result.folded(cur.at) {
					at = "folded"
				}
			}
			said = append(said, name+" "+at)
		}
	}
	return said
}

// arrangedSaid is what the person did to the answer, which a refresh keeps: the order
// they put a list in and the columns they turned off.
func (m Model) arrangedSaid() []string {
	var said []string
	if order := orderSaid(m.result.returned, m.result.lens.order); order != "" {
		said = append(said, order)
	}
	if columns := columnsSaid(m.result.raw, m.result.lens); columns != "" {
		said = append(said, columns)
	}
	return said
}

// contentsSaid is what the answer is made of, which the answer itself shows as it is
// read: the titles of a page's sections and the language of a text. Last, since the
// titles of the forge's seven sections alone fill 120 columns.
func (m Model) contentsSaid() []string {
	switch v := m.result.view.(type) {
	case view.Text:
		switch {
		case v.Markdown:
			return []string{"markdown"}
		case v.Syntax != "":
			return []string{v.Syntax}
		}
	case view.Sections:
		titles := make([]string, 0, len(v.Items))
		for _, it := range v.Items {
			titles = append(titles, it.Title)
		}
		// None for a page with no sections, which the pane says in words
		// (view.Sections.Empty): an empty list of them left a separator
		// pointing at nothing.
		if len(titles) > 0 {
			return []string{strings.Join(titles, " › ")}
		}
	}
	return nil
}

// metaPart is one thing the line says, in the forms there may be room for, the fullest
// first.
type metaPart struct {
	forms []string
	// kept is for what a person has to see: it is said in fewer cells once nothing else
	// is left to give up, and never not at all.
	kept bool
}

// quiet is a part that is there to be read, and warns one that has to be seen.
func quiet(forms ...string) metaPart { return metaPart{forms: drawnIn(theme.Subtle, forms)} }

func warns(forms ...string) metaPart {
	return metaPart{forms: drawnIn(theme.WarnText, forms), kept: true}
}

// quietEach is each of said as a part of its own.
func quietEach(said []string) []metaPart {
	parts := make([]metaPart, 0, len(said))
	for _, words := range said {
		parts = append(parts, quiet(words))
	}
	return parts
}

func drawnIn(style lipgloss.Style, forms []string) []string {
	out := make([]string, len(forms))
	for i, words := range forms {
		out[i] = style.Render(words)
	}
	return out
}

// fitMeta joins the line's parts, and when they are wider than the pane gives them up
// from the right, each in fewer cells first and then altogether, so a long line loses
// what it could best do without rather than being cut mid-word.
//
// What warns is held back and always kept: `⚠ partial` says "you are not looking at all
// of it", and at forty columns it was the part the pane clipped.
func fitMeta(parts []metaPart, width int) string {
	sep := theme.Subtle.Render(" · ")
	form := make([]int, len(parts))
	line := func() string {
		said := make([]string, 0, len(parts))
		for i, part := range parts {
			if form[i] < len(part.forms) {
				said = append(said, part.forms[form[i]])
			}
		}
		return strings.Join(said, sep)
	}
	fits := func(s string) bool { return width <= 0 || measure.Width(s)+1 <= width }
	for _, kept := range []bool{false, true} {
		for i := len(parts) - 1; i >= 0; i-- {
			last := len(parts[i].forms)
			if kept {
				last--
			}
			for ; parts[i].kept == kept && form[i] < last; form[i]++ {
				if said := line(); fits(said) {
					return said
				}
			}
		}
	}
	return line()
}
