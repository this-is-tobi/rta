package cli

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Folds are the sections of a page a host shows as their heading alone, each by its
// place among the sections of the page, counted from 0, with what its heading says
// of what is under it.
//
// By place and not by key, since a page may hold a key twice, and only of the page a
// host draws: a page inside it is one of its sections, and folds with it.
//
// It is how a host draws a page, and no format a program reads has a use for it: a
// person who folded a section did not take it out of the answer.
type Folds map[int]Folded

// Folded is what the heading of a folded section says of what is in it: how much
// there is, and what it says of itself, in the colour of its grade. Both are plain
// text and either may be "": the host reads the section, and the theme is asked for
// the colour when the heading is drawn, so a drawing after a change of theme is in
// the new one.
type Folded struct {
	Size, State string
	Grade       view.Grade
}

// foldedTitle is the least of its title a folded heading keeps beside its state.
const foldedTitle = 12

// sectionHeading is the heading of a section of a page: its title, and a rule to the
// width, so that sections read as bands and not as floating labels. f is what a
// folded one says of what is in it, nil for one that is open, and here that it is
// the line a person is steering.
//
// A folded one has the sign of what is not shown before it (glyphs.notShown), which
// the marker takes the place of: they say the same of the line to a person who is on
// it, that there is more under it, and the title does not move as the cursor comes. On
// one that is open the marker would say that of a section whose lines are right under
// it, so it has the other of the two signs a dashboard's sections have (glyphs.opened).
//
// **What a narrow line gives up is how much there is, then the end of the title, and
// the state last.** The state is the one thing folding a section must not hide, and
// it is a few cells where the title has the room to give.
func (st styles) sectionHeading(title string, f *Folded, here bool) string {
	lead, rest := "", ""
	switch {
	case here && f == nil:
		lead = st.glyphs.opened
	case here:
		lead = st.glyphs.marker
	case f != nil:
		lead = st.glyphs.notShown + " "
	}
	size, state := "", ""
	if f != nil {
		size, state = f.Size, f.State
	}
	join := measure.Width(st.glyphs.join)
	part := func(s string) int {
		if s == "" {
			return 0
		}
		return join + measure.Width(s)
	}
	if st.width > 0 && f != nil {
		over := func() int {
			return measure.Width(lead) + measure.Width(title) + part(size) + part(state) - st.width
		}
		if over() > 0 {
			size = ""
		}
		if n := over(); n > 0 {
			keep := max(measure.Width(title)-n, min(measure.Width(title), foldedTitle))
			title = Shorten(title, keep, ShapeEnd, st.ascii)
		}
		if n := over(); n > 0 {
			state = measure.Truncate(state, max(measure.Width(state)-n, 1), st.glyphs.ellipsis)
		}
	}
	segs := []segment{{text: lead, style: *st.faint}, {text: title, style: st.paneName()}}
	for _, p := range []segment{{text: size, style: *st.muted}, {text: state, style: st.graded(f)}} {
		if p.text != "" {
			segs = append(segs, segment{text: st.glyphs.join, style: *st.faint}, p)
		}
	}
	// By the larger count of the two there are (textclean.Held): the rule fills the line, and a
	// title in Thai has more cells on most terminals than it was laid out by.
	used := 0
	for _, s := range segs {
		used += max(measure.Width(s.text), ansi.StringWidthWc(s.text))
	}
	// Left off where the title has the whole line, as it is under a rule of none.
	if pad := st.width - used - 1; pad > 0 {
		rest = " " + strings.Repeat(st.glyphs.rule, pad)
	}
	segs = append(segs, segment{text: rest, style: *st.faint})
	return st.line(segs, here && st.color, st.width)
}

// graded is the colour of what f says of itself, none where nothing is coloured.
func (st styles) graded(f *Folded) lipgloss.Style {
	if f == nil || !st.color {
		return theme.Plain
	}
	return theme.Grade(f.Grade)
}

// at is what the heading of the section at place i says, nil for one that is open.
func (f *Folds) at(i int) *Folded {
	if f == nil {
		return nil
	}
	if folded, ok := (*f)[i]; ok {
		return &folded
	}
	return nil
}
