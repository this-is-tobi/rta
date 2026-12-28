package git

import "io"

// identOpen is what git's `ident` expands `$Id$` to on checkout, up to the name
// of the content it puts in it.
const identOpen = "$Id:"

// maxIdent is the length of an `$Id: ... $` past which it is not read as one.
// git has no such bound, and expands it to 50 bytes; without one a file of a
// single line, which any caller with a file to write can make, would be held in
// memory whole for the `$` that never came.
const maxIdent = 1 << 20

// identWriter writes what it is given to another writer with each `$Id: ... $`
// on one line as the `$Id$` git stores for it.
//
// **Checked out, the file holds the name of its own content**, which no content
// can: compared by their bytes, each file with the attribute was modified the
// moment its timestamp moved, and stayed so.
type identWriter struct {
	to   io.WriteCloser
	held []byte // from a `$` that may open one, until what follows tells
}

func (w *identWriter) Write(p []byte) (int, error) {
	out := make([]byte, 0, len(w.held)+len(p))
	for _, c := range p {
		switch open := len(w.held); {
		case open < len(identOpen) && c == identOpen[open]:
			w.held = append(w.held, c)
		case open >= len(identOpen) && c == '$':
			out = append(out, "$Id$"...)
			w.held = w.held[:0]
		case open >= len(identOpen) && c != '\n' && open < maxIdent:
			w.held = append(w.held, c)
		case c == '$':
			// What was held opens nothing, and this may.
			out = append(out, w.held...)
			w.held = append(w.held[:0], c)
		default:
			out = append(append(out, w.held...), c)
			w.held = w.held[:0]
		}
	}
	_, err := w.to.Write(out)
	return len(p), err
}

// Close writes what was held, which nothing closed.
func (w *identWriter) Close() error {
	if _, err := w.to.Write(w.held); err != nil {
		return err
	}
	return w.to.Close()
}
