package tui

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	huh "charm.land/huh/v2"
	"github.com/atotto/clipboard"
)

// A text of several lines keeps its tabs in a box that has none.
//
// The text area holds four spaces for each tab it is given, on every way into it (bubbles'
// sanitizer, which nothing outside can set), and huh writes what the area holds back over
// the answer after every message, a blink of the cursor among them. So the title of a note
// was changed and the Makefile in its body was saved with spaces, which make refuses, and a
// table pasted from a sheet arrived as one column.
//
// So the answer is not what the area holds. It is the text that was given to it, and what
// the area says since then is read as one edit of that: what stands before it and behind it
// is as it was, tabs and all (retabbed). One message makes one edit, so nothing has to be
// guessed but where among equal characters it was made, which reads the same either way.

// areaTab is what the text area holds, and draws, for a tab.
const areaTab = "    "

// areaLines is how many lines the text area holds, which is bubbles' own bound and one nothing
// outside can set either. It takes no line past them and does not say so. The end of a longer
// text is kept beside what the area holds (syncString.beyond), and a paste there is no room
// for is refused.
const areaLines = 10_000

// asInArea is text as the text area holds it.
func asInArea(text string) string { return strings.ReplaceAll(text, "\t", areaTab) }

// areaText is text from elsewhere as a box can hold it, its tabs kept: a line ends the way it
// does here, and what the area would leave out is left out, so that nothing is sent that was
// not to be seen.
//
// The two characters that end a line on another system are one line's end. The area takes each
// of them for one, and put an empty line after every line of such a text.
func areaText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\r', r == '\n':
			return '\n'
		case r == '\t':
			return r
		case r == utf8.RuneError, unicode.IsControl(r):
			return -1
		}
		return r
	}, text)
}

// retabbed is was with the edit in it that made the area hold now: its own characters, or put
// where that is what came in, which has its tabs still.
//
// An edit inside the four columns of a tab leaves the spaces that are left of it, as the
// screen does.
func retabbed(was, now, put string) string {
	held := asInArea(was)
	if now == held {
		return was
	}
	short := min(len(held), len(now))
	before, behind := 0, 0
	for before < short && held[before] == now[before] {
		before++
	}
	for behind < short && held[len(held)-1-behind] == now[len(now)-1-behind] {
		behind++
	}
	if in := asInArea(put); in != "" && len(now) == len(held)+len(in) {
		// What came in can begin or end as what it stands beside does, so the two ends that
		// are as they were can overlap, and it is somewhere in there.
		for at := before; at >= len(held)-behind; at-- {
			if now[at:at+len(in)] == in {
				return upTo(was, at) + put + from(was, at)
			}
		}
	}
	behind = min(behind, short-before)
	return upTo(was, before) + now[before:len(now)-behind] + from(was, len(held)-behind)
}

// upTo is what of text the area holds in front of at, and from what it holds behind it. A tab
// that at is inside of is spaces on either side.
func upTo(text string, at int) string {
	i, over := within(text, at)
	return text[:i] + areaTab[:over]
}

func from(text string, at int) string {
	i, over := within(text, at)
	if over == 0 {
		return text[i:]
	}
	return areaTab[over:] + text[i+1:]
}

// within is the byte of text that the area holds at at, and how far into a tab that is.
func within(text string, at int) (i, over int) {
	held := 0
	for i = 0; i < len(text) && held < at; i++ {
		if text[i] != '\t' {
			held++
			continue
		}
		if held+len(areaTab) > at {
			return i, at - held
		}
		held += len(areaTab)
	}
	return i, 0
}

// withoutEmptyEnds is text without the lines around it that hold nothing, and without the space
// it ends in. How far in its first line begins is part of it, as it is of every other line.
func withoutEmptyEnds(text string) string {
	text = strings.TrimRightFunc(text, unicode.IsSpace)
	words := strings.IndexFunc(text, func(r rune) bool { return !unicode.IsSpace(r) })
	return text[strings.LastIndexByte(text[:max(words, 0)], '\n')+1:]
}

// hold makes text what the box holds, whatever it held before: the lines the area has room
// for, and the rest beside them.
func (s *syncString) hold(text string) {
	s.mu.Lock()
	s.value, s.beyond = text, ""
	for at, lines := 0, 1; at < len(text); at++ {
		if text[at] != '\n' {
			continue
		}
		if lines++; lines > areaLines {
			s.value, s.beyond = text[:at], text[at:]
			break
		}
	}
	s.mu.Unlock()
	*s.mirror = text
}

// whole is all of the text, with what the box has no room for.
func (s *syncString) whole() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.value + s.beyond
}

// textBox is the widget of a text of several lines, as huh holds it.
type textBox struct {
	undrawn
	typed *syncString
}

// Update is the widget's own, which is told of a paste with what it would make of one line's
// end taken care of. The answer is told of its tabs, which the widget has no place for.
func (b textBox) Update(msg tea.Msg) (huh.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.KeyPressMsg:
		switch m.String() {
		case "ctrl+e":
			return b, (&textEdit{box: b}).open()
		case "ctrl+v":
			return b, pasteClipboard
		}
	case tea.PasteMsg:
		m.Content = areaText(m.Content)
		if lines := strings.Count(b.typed.Get()+m.Content, "\n") + 1; lines > areaLines {
			return b, func() tea.Msg {
				return boxRefusedMsg(fmt.Sprintf("nothing was pasted — a text box holds %d lines, and this would be %d", areaLines, lines))
			}
		}
		b.typed.putting(m.Content)
		defer b.typed.putting("")
		msg = m
	}
	_, cmd := b.Field.Update(msg)
	return b, cmd
}

// boxRefusedMsg is what a text box did not do, for the footer to say.
type boxRefusedMsg string

// fromClipboard reads the machine's clipboard, a var so that a test never does.
var fromClipboard = clipboard.ReadAll

// pasteClipboard is the paste of the area's own key, as the terminal would send it. The area
// answers that key with a message of its own that nothing outside can read, and the tabs in
// it were gone by the time the answer was told.
func pasteClipboard() tea.Msg {
	text, err := fromClipboard()
	if err != nil {
		return boxRefusedMsg(fmt.Sprintf("the clipboard was not read: %v — your terminal's own paste key does without it", err))
	}
	return tea.PasteMsg{Content: text}
}
