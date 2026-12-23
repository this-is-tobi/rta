// Package compact decides whether a listing is drawn as the few columns a
// person reads across a screen or as every field it has.
//
// The agent record and the grant roster each carry more than a dozen fields,
// and at an ordinary terminal width a table that wide is not drawn as a table
// at all: the renderer falls back to a card for each row, nine lines a call,
// and thirty calls are most of a screen of scrolling. What a person scans for
// is the time, the capability, the record it named and what became of it, so
// that is what a terminal gets by default — and every field is still one
// `--detail` away, and is what every reader that is not a person receives.
//
// **Which reader is which is a fact about stdout, and nothing else is
// consulted.** A request does not say which format the result is written in,
// and the contract is that json, yaml and csv are exact: a log shipper
// reading `agent log --after N -o json` is promised every field of every row
// whatever else changes. So the narrow listing is for the two readers that are
// certainly looking at it — the TUI, and the command line writing to a
// terminal — and everything piped, redirected or run from a script keeps the
// full table, as the renderer already keeps its natural width for them. A
// machine format written to a terminal is still one, whether it was asked for by
// a flag, by RTA_OUTPUT or by the config file's `output:`, because a promise of
// exactness that holds until somebody forgets to pipe it is not one. The command
// line says which it resolved (stdio.SetMachineReadable).
package compact

import (
	"os"

	"golang.org/x/term"

	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// For reports whether req is answered with the compact listing.
//
// The TUI always is: its whole-screen result carries `detail` by default, and
// that means "the page", not "every column". On the command line the listing
// is compact when a person is reading it, which is a terminal on stdout, no
// machine format asked for, and no `--detail`.
func For(req plugin.Request) bool {
	if req.Surface() == plugin.SurfaceCLI && req.Bool("detail") {
		return false
	}
	return Screen(req)
}

// Tile reports whether req's result is drawn in a tile of the dashboard: the TUI
// without `detail`, in a box a third of a screen wide, about thirty-five cells a
// line. The page enter opens from it carries `detail`, and has the screen.
//
// Narrower than For, which the page and a terminal are too: a line that says
// what to type, or a heading in full, is theirs, and a tile has the cells for
// the word it is about.
func Tile(req plugin.Request) bool {
	return req.Surface() == plugin.SurfaceTUI && !req.Bool("detail")
}

// Screen reports whether req's result is drawn for a person to scan: the TUI,
// or the command line writing the pretty format to a terminal.
//
// It is the question under For, without `--detail`, which changes how much a
// person is shown and not whether a person is reading. Anything that is cut to
// fit a screen — a column dropped, a sentence clipped to a line — is cut only
// where this is true, because json is the one exact format and a document
// written with `-o md` is not a scrollback.
func Screen(req plugin.Request) bool {
	switch req.Surface() {
	case plugin.SurfaceTUI:
		return true
	case plugin.SurfaceCLI:
		return stdoutIsTerminal() && !stdio.MachineReadable()
	}
	return false
}

var stdoutIsTerminal = func() bool { return term.IsTerminal(int(os.Stdout.Fd())) }

// Pretend makes For see the command line as written to a terminal, or to a
// pipe, in the pretty format. For tests, which run with neither.
func Pretend(terminal bool) (restore func()) {
	was, wasMachine := stdoutIsTerminal, stdio.MachineReadable()
	stdoutIsTerminal = func() bool { return terminal }
	stdio.SetMachineReadable(false)
	return func() {
		stdoutIsTerminal = was
		stdio.SetMachineReadable(wasMachine)
	}
}
