package cli

import (
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// treeLine is one node of a tree as it is drawn: the trunk it hangs from and the
// connector to it, both empty for a root, and what the lines its label and detail wrap
// to begin with.
type treeLine struct {
	node         view.Node
	root         bool
	trunk, joint string
	hang         string
}

// treeLines are the nodes of t in the order they are drawn, each before what is under
// it, which is the order a host counts them in as it counts the rows of a table
// (Mark.Row).
//
// Laid out before any is drawn, because the connector of a node is a matter of what
// comes after it: a node drawn again under the cursor (Drawing.Highlighted) is drawn
// alone, with the one it has.
func (st styles) treeLines(t view.Tree) []treeLine {
	var out []treeLine
	var under func(nodes []view.Node, trunk string)
	under = func(nodes []view.Node, trunk string) {
		for i, n := range nodes {
			joint, next := st.glyphs.branch, trunk+st.glyphs.trunk
			if i == len(nodes)-1 {
				joint, next = st.glyphs.last, trunk+st.glyphs.gap
			}
			out = append(out, treeLine{node: n, trunk: trunk, joint: joint, hang: trunk + "    "})
			under(n.Children, next)
		}
	}
	for _, root := range t.Roots {
		out = append(out, treeLine{node: root, root: true, hang: "  "})
		under(root.Children, "")
	}
	return out
}

func prettyTree(w io.Writer, t view.Tree, st styles, highlight int) error {
	if len(t.Roots) == 0 {
		return drawEmpty(w, t.Empty, st)
	}
	lines := st.treeLines(t)
	for i, l := range lines {
		draw := l.draw
		if st.cursor {
			draw = func(w io.Writer, st styles) error { return l.drawWalked(w, st, i, i == highlight-1) }
		}
		if err := draw(w, st); err != nil {
			return err
		}
	}
	if st.cursor && st.steered {
		st.rec.keep(part{section: st.section, rows: len(lines), draw: func(rec *recorder, i int) error {
			alone := st
			alone.rec = rec
			return lines[i].drawWalked(rec, alone, i, true)
		}})
	}
	return nil
}

// draw writes l as a terminal or a pipe is given it.
func (l treeLine) draw(w io.Writer, st styles) error {
	line := l.trunk + st.muted.Render(l.joint) + l.node.Label
	if l.root {
		line = st.key.Render(l.node.Label)
	}
	if l.node.Detail != "" {
		line += " " + st.muted.Render(l.node.Detail)
	}
	_, err := fmt.Fprintln(w, wrap(line, st.width, l.hang))
	return err
}

// drawWalked writes l for a host whose cursor walks the nodes: behind the cells the
// cursor's marker is drawn in (Options.Cursor), in the band of the cursor's row where
// marked, and with the lines it took marked as those of node i.
//
// Wrapped before it is coloured, where draw colours first. A colour that is still on
// where a line ends is on for what the host draws after it, and the band is a background
// that would run on through the pane's border.
func (l treeLine) drawWalked(w io.Writer, st styles, i int, marked bool) error {
	parts := []segment{{text: l.trunk, style: theme.Plain}, {text: l.joint, style: *st.muted}, {text: l.node.Label, style: theme.Plain}}
	if l.root {
		parts[2].style = *st.key
	}
	if l.node.Detail != "" {
		parts = append(parts, segment{text: " "}, segment{text: l.node.Detail, style: *st.muted})
	}
	var text strings.Builder
	for _, p := range parts {
		text.WriteString(p.text)
	}
	blank := indent(st.glyphs.marker)
	first := st.rec.line()
	for n, segs := range inked(wrap(text.String(), st.width-measure.Width(blank), l.hang), l.hang, parts) {
		lead := blank
		if marked && n == 0 {
			lead = st.glyphs.marker
		}
		segs = append([]segment{{text: lead}}, segs...)
		if _, err := fmt.Fprintln(w, st.line(segs, marked && st.color, st.width)); err != nil {
			return err
		}
	}
	st.rec.mark(st.section, i, first)
	return nil
}

// inked is shown, the text of parts wrapped to a width behind hang, as its lines and
// each as the segments it is drawn in. The two hold the same characters in the same
// order but for the blanks a wrap drops and what it hangs a line from, so a part is as
// many characters that are not blank as it was given.
func inked(shown, hang string, parts []segment) [][]segment {
	lines := strings.Split(shown, "\n")
	out := make([][]segment, len(lines))
	n, left := 0, inkIn(parts[0].text)
	for i, line := range lines {
		if rest, hung := strings.CutPrefix(line, hang); i > 0 && hung {
			out[i], line = append(out[i], segment{text: hang}), rest
		}
		from := 0
		for at, c := range line {
			if unicode.IsSpace(c) {
				continue
			}
			for left == 0 && n < len(parts)-1 {
				if at > from {
					out[i] = append(out[i], segment{text: line[from:at], style: parts[n].style})
					from = at
				}
				n++
				left = inkIn(parts[n].text)
			}
			left--
		}
		out[i] = append(out[i], segment{text: line[from:], style: parts[n].style})
	}
	return out
}

// inkIn is how many characters of s are not blank.
func inkIn(s string) int {
	n := 0
	for _, c := range s {
		if !unicode.IsSpace(c) {
			n++
		}
	}
	return n
}
