package yamlguard

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/this-is-tobi/rta/pkg/format"
)

const (
	maxBlankLines = 1000

	// stepsBase and stepsPerByte are how many characters of a run the lexer may
	// look at again, and copiesBase and copiesPerByte how many bytes of a block
	// of text it may copy again. A copy is several times the bytes it is of,
	// where a look is nothing kept.
	stepsBase     = 1 << 24
	stepsPerByte  = 256
	copiesBase    = 1 << 22
	copiesPerByte = 32
)

// ErrRuns is a document with a run of characters the lexer reads over and over.
var ErrRuns = errors.New("holds a run of characters far longer than text has")

// block is a block scalar that may be open: the offset of the line that begins
// it, and how far in its own text is.
type block struct {
	start, inner int
	// stated is one whose first line may say how far in its text is. A line may
	// then be to the left of the first one and be text all the same.
	stated bool
}

// blocks are the block scalars that may be open, none of them further in than
// the one after it. begun is the one that the last line with anything on it may
// have begun, whose text is still to come.
type blocks struct {
	open  []block
	begun *block
}

// refuseRuns refuses the four shapes the lexer is not linear in, each of which
// it reads again and again: blank lines at the end of a block scalar (the scalar
// is copied once for each), tabs in a double-quoted string (the rest of the line
// is searched from each), a row of `<` (its length is counted from each), and
// the number after the `|` or the `>` of a block scalar (it is parsed for each
// character of the text).
//
// Nothing here knows whether a character is inside a string, so tabs, `<` and
// numbers are counted wherever they are, against a bound no document reaches by
// being one: a table in a block scalar has short lines, and short cells.
//
// What a blank line costs is the text before it in the same scalar, so that has
// to be known. Any line with a `|` or a `>` may begin one (begins), as far as
// this can tell, and the text ends at a line to the left of its first one. A
// line that only looks like a beginning makes a block of what is no block, which
// counts more than there is and never less: every real one is among those
// counted.
func refuseRuns(data []byte) error {
	var b blocks
	steps, copies, blank, number := 0, 0, 0, 0
	mostCopies := copiesBase + copiesPerByte*len(data)
	past := func(format string, args ...any) error {
		return refusal{ErrRuns, fmt.Sprintf(format+" (line %d goes past that)", append(args, number)...)}
	}
	// ended is the end of a text that began at an offset, with the blank lines
	// that were read last after it.
	ended := func(start, at int) error {
		if copies += blank * (at - start); copies <= mostCopies {
			return nil
		}
		return past("has %d blank lines after a text of %s, and rta reads no more than %s of text again for the blank lines "+
			"after it; take them out", blank, format.Bytes(at-start), format.Bytes(mostCopies))
	}
	for at := 0; at < len(data); {
		line := data[at:]
		if end := bytes.IndexAny(line, "\r\n"); end >= 0 {
			line = line[:end]
		}
		number++
		if len(bytes.TrimLeft(line, " \t")) == 0 {
			if blank++; blank > maxBlankLines {
				return past("holds more than %d blank lines in a row, the most rta reads; take them out", maxBlankLines)
			}
		} else {
			if start, some := b.next(line, at); some {
				if err := ended(start, at); err != nil {
					return err
				}
			}
			blank = 0
		}
		// One text is read at a time, so the longest number bounds what all of
		// them come to.
		if digits := zeros(line); digits*len(data) > stepsBase+stepsPerByte*len(data) {
			return past("has a number of %d digits after a | or a >, and rta reads it again for each character of the text; write one digit",
				digits)
		}
		if steps += again(line); steps > stepsBase+stepsPerByte*len(data) {
			return past("has %d tabs or < on a line of %s, and rta reads the rest of the line again from each; break the line",
				bytes.Count(line, []byte("\t"))+bytes.Count(line, []byte("<")), format.Bytes(len(line)))
		}
		at += len(line)
		if at+1 < len(data) && data[at] == '\r' && data[at+1] == '\n' {
			at++
		}
		at++
	}
	if len(b.open) > 0 {
		return ended(b.open[0].start, len(data))
	}
	return nil
}

// next reads a line with something on it, and is where the longest text began
// of those it may have ended, if it may have ended one.
func (b *blocks) next(line []byte, at int) (start int, some bool) {
	in := len(line) - len(bytes.TrimLeft(line, " "))
	if separates(line) {
		in = -1
	}
	kept := len(b.open)
	for kept > 0 && b.open[kept-1].inner > in {
		kept--
	}
	if kept < len(b.open) {
		start, some = b.open[kept].start, true
	}
	still := b.open[kept:]
	b.open = b.open[:kept]
	if in >= 0 {
		for _, over := range still {
			if over.stated {
				over.inner = in
				b.add(over)
			}
		}
		if b.begun != nil {
			b.begun.inner = in
			b.add(*b.begun)
		}
	}
	b.begun = nil
	if stated, may := begins(line); may {
		b.begun = &block{start: at, stated: stated}
	}
	return start, some
}

// begins reports whether a line may begin a block scalar that has the blank
// lines at its end taken off one at a time: one whose `|` or `>` is not followed
// by the `-` that has them all taken off at once, or by the `+` that has them
// kept. stated is set when a line may say how far in the text is.
func begins(line []byte) (stated, may bool) {
	for {
		at := bytes.IndexAny(line, "|>")
		if at < 0 {
			return stated, may
		}
		line = line[at+1:]
		header := line[:len(line)-len(bytes.TrimLeft(line, "+-0123456789"))]
		stated = stated || bytes.ContainsAny(header, "123456789")
		may = may || !bytes.ContainsAny(header, "+-")
	}
}

// zeros is how many zeros the longest number on a line begins with, of those
// after a `|` or a `>`. The lexer takes none past nine there, so a long one that
// it does not refuse begins with them.
func zeros(line []byte) int {
	most := 0
	for at := bytes.IndexAny(line, "|>"); at >= 0; at = bytes.IndexAny(line, "|>") {
		line = bytes.TrimLeft(line[at+1:], "+-")
		most = max(most, len(line)-len(bytes.TrimLeft(line, "0")))
	}
	return most
}

// add opens a block, unless the one around it ends wherever it does.
func (b *blocks) add(one block) {
	if len(b.open) > 0 {
		around := b.open[len(b.open)-1]
		if around.inner == one.inner && (around.stated || !one.stated) {
			return
		}
	}
	b.open = append(b.open, one)
}

// separates reports whether a line begins or ends a document, wherever it is.
func separates(line []byte) bool {
	if !bytes.HasPrefix(line, []byte("---")) && !bytes.HasPrefix(line, []byte("...")) {
		return false
	}
	return len(line) == 3 || line[3] == ' ' || line[3] == '\t'
}

// again is how many characters of a line the lexer looks at again: from each
// tab the rest of the line, and from each `<` the rest of its row.
func again(line []byte) int {
	steps, tabs, arrows := 0, 0, 0
	for _, c := range line {
		switch c {
		case '\t':
			tabs++
			arrows = 0
		case '<':
			arrows++
		default:
			arrows = 0
		}
		steps += tabs + arrows
	}
	return steps
}
