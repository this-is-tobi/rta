package git

import (
	"io"
	"os/exec"
	"strings"
	"testing"
)

// A file with the attribute `ident` is checked out with the name of its own
// content in it, which git takes out before it compares: git.status listed each
// as modified once its timestamp moved, and git.diff showed the line. Each case
// is what git itself says of the same repository.
func TestAFileIsComparedWithItsIdentAsGitStoresIt(t *testing.T) {
	const id = "$Id: 4c2f3a7b1d9e8f605142332415069788796a5b4c $"
	for name, c := range map[string]lineEndingCase{
		"expanded":                       {stored: "a $Id$ b\n", attributes: "* ident\n", onDisk: "a " + id + " b\n"},
		"and a line more":                {stored: "$Id$\n", attributes: "* ident\n", onDisk: id + "\nmore\n"},
		"not expanded":                   {stored: "$Id$\n", attributes: "* ident\n", onDisk: "$Id$\n"},
		"stored expanded":                {stored: id + "\n", attributes: "* ident\n", onDisk: id + "\n"},
		"stored with nothing after it":   {stored: "$Id:$\n", attributes: "* ident\n", onDisk: "$Id:$\n"},
		"without the attribute":          {stored: "$Id$\n", onDisk: id + "\n"},
		"-ident":                         {stored: "$Id$\n", attributes: "* ident\n*.txt -ident\n", onDisk: id + "\n"},
		"!ident":                         {stored: "$Id$\n", attributes: "* ident\n*.txt !ident\n", onDisk: id + "\n"},
		"of a value":                     {stored: "$Id$\n", attributes: "* ident=yes\n", onDisk: id + "\n"},
		"two on a line":                  {stored: "$Id$$Id$\n", attributes: "* ident\n", onDisk: id + "$Id:$\n"},
		"over two lines":                 {stored: "$Id$\n", attributes: "* ident\n", onDisk: "$Id: a\n$\n"},
		"one under one left open":        {stored: "$Id: a\n$Id$\n", attributes: "* ident\n", onDisk: "$Id: a\n$Id: b$\n"},
		"left open at the end":           {stored: "$Id$ $Id: a", attributes: "* ident\n", onDisk: id + " $Id: a"},
		"after a dollar":                 {stored: "$$Id$ $I$Id$ $Id$Id$\n", attributes: "* ident\n", onDisk: "$$Id: a$ $I$Id: b$ $Id$Id: c$\n"},
		"of another case":                {stored: "$Id$\n", attributes: "* ident\n", onDisk: "$ID: a$\n"},
		"in a file that is no text":      {stored: "\x00$Id$\n", attributes: "* ident\n", onDisk: "\x00" + id + "\n"},
		"beside CRLF, text":              {stored: "$Id$\none\n", attributes: "* text ident\n", onDisk: id + "\r\none\r\n"},
		"beside CRLF, text=auto":         {stored: "$Id$\none\n", attributes: "* text=auto ident\n", onDisk: id + "\r\none\r\n"},
		"beside CRLF, -text":             {stored: "$Id$\r\none\r\n", attributes: "* -text ident\n", onDisk: id + "\r\none\r\n"},
		"beside CRLF stored":             {stored: "$Id$\r\none\r\n", attributes: "* text=auto ident\n", onDisk: id + "\r\none\r\n"},
		"beside CRLF in what is no text": {stored: "$Id$\r\n\x00\n", attributes: "* text=auto ident\n", onDisk: id + "\r\n\x00\n"},
		"stored so, beside CRLF stored":  {stored: id + "\r\n", attributes: "* text=auto ident\n", onDisk: id + "\r\n"},
		"a CR before the closing dollar": {stored: "$Id$\n", attributes: "* text ident\n", onDisk: "$Id: a\r$\r\n"},
		"over a line that ends in CRLF":  {stored: "$Id: a\n$\n", attributes: "* text ident\n", onDisk: "$Id: a\r\n$\r\n"},
		"behind a filter nobody defined": {stored: "$Id$\n", attributes: "* ident filter=none\n", onDisk: id + "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := c.repository(t)
			asGit(t, dir)
			_ = exec.Command("git", "-C", dir, "update-index", "-q", "--refresh").Run()
			touch(t, dir, "a.txt")
			asGit(t, dir)
		})
	}
}

// What git checks out itself is what it calls unchanged.
func TestAFileCheckedOutWithItsIdentIsUnchanged(t *testing.T) {
	dir := lineEndingCase{stored: "$Id$\none\n", attributes: "* ident text eol=crlf\n", onDisk: "x"}.repository(t)
	byGit(t, dir, "checkout", "-q", "--", "a.txt")
	touch(t, dir, "a.txt")
	if tbl := table(t, runStatus, req(t, dir, nil)); len(tbl.Rows) != 0 {
		t.Errorf("rows %q, want none", tbl.Rows)
	}
	asGit(t, dir)
}

// A file is read in pieces, and one may end anywhere in an ident; and what may
// be one is held for no longer than one could be.
func TestAnIdentIsReadAcrossTheCutsOfARead(t *testing.T) {
	const content, want = "$$Id: a$$Id: b\n$Id$Id: c$ $I $Id:", "$$Id$$Id: b\n$Id$Id$ $I $Id:"
	for size := 1; size <= len(content); size++ {
		var out strings.Builder
		w := conversion{ident: true}.into(&out)
		for rest := content; rest != ""; {
			n := min(size, len(rest))
			if _, err := io.WriteString(w, rest[:n]); err != nil {
				t.Fatal(err)
			}
			rest = rest[n:]
		}
		if err := w.Close(); err != nil || out.String() != want {
			t.Errorf("%d bytes at a time: %q, %v", size, out.String(), err)
		}
	}

	var out byteCount
	w := &identWriter{to: stored{&out}}
	piece := strings.Repeat("x", 1<<16)
	_, _ = io.WriteString(w, identOpen)
	for range 3 * maxIdent / len(piece) {
		_, _ = io.WriteString(w, piece)
		if len(w.held) > maxIdent {
			t.Fatalf("%d bytes held, past %d", len(w.held), maxIdent)
		}
	}
	if err := w.Close(); err != nil || int(out) != len(identOpen)+3*maxIdent {
		t.Errorf("%d bytes written, %v, want all of them", out, err)
	}
}
