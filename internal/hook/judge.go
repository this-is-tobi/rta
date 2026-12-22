package hook

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/this-is-tobi/rta/internal/activity"
)

// RTAServer is the name `rta mcp install` registers rta under in every CLI,
// which is how a CLI's report names a call to it.
const RTAServer = "rta"

// CallsRTA is a call to rta's own server, as its CLI names it: by the server
// rta registers itself under. A server registered under another name is
// known to be rta only by rta's record, which the session pages read and a
// hook, answering before the call, cannot.
func CallsRTA(kind, subject string) bool {
	server, _, _ := strings.Cut(subject, "/")
	return kind == activity.KindMCP && server == RTAServer
}

// JudgeCall is what a recorded call reached for, as the session pages and the
// hooks both read it, so that the rule a hook asks about is the one the page
// draws.
//
// rtas is a call to rta's own server, and revealed is whether rta's record
// says it handed the agent a stored value. Such a call is a secret when it
// revealed and nothing otherwise: rta's gates decided it and its record says
// what it did, where the tool's name alone would mark every session that
// used rta.
//
// Every other call is what its event says it touched (Event.Touched), which
// the hook judged from the whole of it. An event recorded before the hooks
// wrote that is judged by the line it kept (ReachOf), so of a script it shows
// what its first line did.
func JudgeCall(kind, subject, touched string, p Place, rtas, revealed bool) Reach {
	if kind == activity.KindMCP && rtas {
		if revealed {
			return Secret
		}
		return 0
	}
	if r, judged := reachIn(touched); judged {
		return r
	}
	return ReachOf(kind, subject, p)
}

// ProjectRoot is where the project of a directory starts, which a write out
// of it leaves: the nearest directory at or above cwd that holds a .git — a
// repository's top, or a linked worktree's — and cwd itself outside one.
func ProjectRoot(cwd string) string {
	if cwd == "" {
		return ""
	}
	for dir := cwd; ; {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return cwd
		}
		dir = parent
	}
}
