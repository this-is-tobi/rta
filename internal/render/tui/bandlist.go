package tui

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
)

// A band list: a rule carrying a name on the left and the fact you scan for on
// the right, with the detail indented under it.
//
// The plugins pane invented this grammar and it earned its keep — four facts
// about provenance, reach, size and dashboard state on two unseparated lines,
// repeated twelve times, is a wall where every line looks like every other one
// and the eye has nothing to catch on. Two panes now want it (environments, and
// the plugins inside one), so it lives here rather than being copied: two
// copies of a layout drift into two layouts, and the whole argument for the
// grammar was that a person learns to read it once.
type band struct {
	// name goes in the rule, upper-cased and cleaned by the renderer.
	//
	// **Plain text, and the renderer enforces it.** Every name on these lists
	// is a string somebody else wrote — a profile's name and a plugin key come
	// out of a config file, a plugin's name out of an artifact on $PATH — and
	// a value carrying `ESC [ 2 J` clears the screen from inside a pane rta
	// drew. internal/textclean exists for this and was reaching the strings a
	// plugin returns and not the ones a file holds; here is the other half.
	name string
	// right is the pre-rendered status cluster, joined with the muted middot.
	right []string
	// detail is the indented lines under the rule, already styled: two for every
	// band, which is what the rows of a pane have in common, a problem standing in
	// for the second.
	detail []string
	// problem is why the entry cannot be used, as plain text the renderer cleans
	// and styles. Wrapped and never cut, for the reason a note is, and drawn in the
	// failure colour under the first detail line, with the note under it: what is
	// wrong, then what to do about it.
	problem string
	// note is a sentence about the entry that has to be read whole, as plain text
	// the renderer cleans and styles: the reason a row is `warn`, which is the only
	// thing that says why, or what mends a problem. It is wrapped to the band's width and drawn in the
	// warning colour under the first detail line, so a band is as tall as its note
	// is long and no taller when it has none. A detail line is cut at the edge of
	// the pane and marked, which is right for a value somebody is checking and
	// wrong for a sentence that is cut where it turns actionable.
	note string
}

// bandHeight is the lines one band occupies when it has nothing more to say: the
// rule plus its two detail lines. A band with a note is taller by the note's own
// lines (height), which is why the arithmetic of a pane's scroll walks its bands
// and no longer multiplies.
const bandHeight = 3

// saidLines is the band's problem and note, styled and wrapped to what is left of
// inner after the indent, a word that is longer than that broken and not cut, since
// cutting is what the two exist to avoid.
func (b band) saidLines(inner int) []string {
	var lines []string
	for _, said := range []struct {
		text  string
		style lipgloss.Style
	}{{b.problem, theme.BadText}, {b.note, theme.WarnText}} {
		if said.text == "" {
			continue
		}
		wrapped := measure.Wrap(textclean.Terminal(said.text), max(inner-pluginTextAt, 1), "")
		for line := range strings.SplitSeq(wrapped, "\n") {
			lines = append(lines, said.style.Render(line))
		}
	}
	return lines
}

// detailLines is how many detail lines are drawn, empty ones included.
func (b band) detailLines() int {
	if b.problem != "" {
		return max(len(b.detail), bandHeight-2)
	}
	return max(len(b.detail), bandHeight-1)
}

// height is the lines the band takes drawn inner cells wide: its rule, the detail
// lines every band has, its problem and its note.
func (b band) height(inner int) int {
	return 1 + b.detailLines() + len(b.saidLines(inner))
}

// renderBands paints the visible slice of a band list.
//
// Truncation is per line and marked, never silent: a detail line that ran off
// the edge says so with an ellipsis, because the values on these lines are the
// ones somebody is checking before they let an agent near them. A problem and a
// note are wrapped and not cut, since each is a sentence and not a value.
func renderBands(bands []band, sel, scroll, visible, inner int) string {
	var b strings.Builder
	for i := scroll; i < len(bands) && i < scroll+visible; i++ {
		row := bands[i]

		right := ""
		if len(row.right) > 0 {
			right = " " + strings.Join(row.right, theme.Subtle.Render(" · ")) + " "
		}
		b.WriteString(bandRule(strings.ToUpper(textclean.Terminal(row.name)), right, i == sel, inner) + "\n")

		indent := strings.Repeat(" ", pluginTextAt)
		for j := range row.detailLines() {
			line := ""
			if j < len(row.detail) {
				line = row.detail[j]
			}
			b.WriteString(measure.Truncate(indent+line, inner, "…") + "\n")
			// Under the first line, which is what it qualifies: the second line a
			// band has always had was taken by the note where it was one, and
			// the credentials follow it.
			if j == 0 {
				for _, said := range row.saidLines(inner) {
					b.WriteString(indent + said + "\n")
				}
			}
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// bandRule is a band's first line, inner cells wide: "─❯ NAME ──── status ─",
// the name plain text and the status already styled, the marker there when the
// band is the selection.
//
// **What a narrow band gives up is the end of the name, and the status never**,
// renderSectionHeader's rule for the same reason: the status is what a person
// scans the right-hand side for, and here it is whether an environment is on —
// whether this is production — and whether rta runs a plugin at all. Drawn whole
// and cut at the panel's edge, a band lost exactly that, "invalid" at 44
// columns and narrower the "[on …]" before it. The name is what has the room to
// give, and is cut with an ellipsis down to that alone; a pane too narrow for
// the status beside it is cut at its edge, as any line wider than it is.
func bandRule(name, right string, selected bool, inner int) string {
	if room := inner - measure.Width(right) - 5; measure.Width(name) > room {
		name = measure.Truncate(name, max(room, 1), "…")
	}
	mark, label := " ", theme.Key.Render(" "+name+" ")
	if selected {
		mark, label = theme.AccentTxt.Render("❯"), theme.Title.Render(" "+name+" ")
	}
	rule := max(inner-measure.Width(" "+name+" ")-measure.Width(right)-3, 0)
	return theme.Subtle.Render("─") + mark + label + theme.Subtle.Render(strings.Repeat("─", rule)) +
		right + theme.Subtle.Render("─")
}

// bandsFit is how many bands, from the one at from, fit in a body of this height
// drawn inner cells wide, never fewer than one: a pane that shows nothing because
// the terminal is short is worse than one that shows a single entry badly.
func bandsFit(bands []band, from, bodyHeight, inner int) int {
	count, used := 0, 0
	for i := from; i < len(bands); i++ {
		used += bands[i].height(inner)
		if used > bodyHeight {
			break
		}
		count++
	}
	return max(count, 1)
}

// maxBandScroll is the furthest the window may start: the first band from which
// everything to the end fits, so that scrolling to the end fills the body and
// does not leave the last band alone above dead space. Bands have their own
// heights, so it is a walk back from the end.
func maxBandScroll(bands []band, bodyHeight, inner int) int {
	used := 0
	for s := len(bands) - 1; s >= 0; s-- {
		used += bands[s].height(inner)
		if used > bodyHeight {
			return min(s+1, len(bands)-1)
		}
	}
	return 0
}

// clampBand keeps a selection inside its own scroll window.
func clampBand(sel int, scroll *int, bands []band, bodyHeight, inner int) {
	*scroll = min(*scroll, maxBandScroll(bands, bodyHeight, inner))
	if sel < *scroll {
		*scroll = sel
	}
	for sel >= *scroll+bandsFit(bands, *scroll, bodyHeight, inner) {
		*scroll++
	}
	*scroll = max(*scroll, 0)
}
