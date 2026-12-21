package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	agentcap "github.com/this-is-tobi/rta/builtin/agent"
	"github.com/this-is-tobi/rta/builtin/audit"
	agentsession "github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The doctor's rows about AI clients: is any agent attached right now, and
// where is Claude Code told to start rta.
//
// Both exist because of one report — "I run several Claude Code sessions and
// never see any traffic" — that turned out to be three different situations
// the ledger cannot tell apart: a client attached and not calling, a client
// registered for one directory and started in another, and a server writing
// its record somewhere else. The first is answered by presence
// (internal/session); the second here, from audit.ClaudeRegistrations, which
// reads Claude Code's registrations by the scope each sits in. rta reads and
// never writes these — the same rule mcpinstall.go states for every client's
// file.

// claudeRegistrationsAt is where Claude Code starts rta from, for the home
// directory and the working directory, read where Claude Code keeps them.
func claudeRegistrationsAt(home, wd string) []audit.ClaudeRegistration {
	return audit.ClaudeRegistrations(audit.ClaudeJSONDir(home, os.Getenv), wd)
}

// scopeWhere is where a registration's scope reaches, as the operator reads it.
func scopeWhere(s audit.ClaudeScope) string {
	switch s {
	case audit.ScopeUser:
		return "every project"
	case audit.ScopeProject:
		return "this project (.mcp.json)"
	}
	return "this directory only"
}

// olderBuilds names the open servers running something other than this
// build, or "" when every one of them is on it.
//
// The list is session.OtherBuilds; what is here is the wording, because this
// is the screen an operator opens when a grant they can see is refused
// anyway. The refusal itself will not tell them — it tells an agent nothing
// about the operator's configuration, deliberately (see grant.refuseMissing)
// — so the remedy has to be findable here.
func olderBuilds(version string) string {
	others := agentsession.OtherBuilds(version)
	if len(others) == 0 {
		return ""
	}
	named := make([]string, 0, len(others))
	for _, s := range others {
		was := s.Version
		if was == "" {
			was = "a build from before rta recorded it"
		}
		who := s.Agent
		if who == "" {
			who = "unnamed"
		}
		named = append(named, fmt.Sprintf("%s (pid %d, %s)", who, s.PID, was))
	}
	return fmt.Sprintf("%s running a build this is not (%s): %s — a server keeps the code it "+
		"started with, so one started before an upgrade decides by the old rules while this page, "+
		"`rta grant list` and the TUI read the new ones. A grant can be listed healthy here and "+
		"refused there, with the same words an ungranted call gets. Reconnect the client to pick "+
		"this build up",
		format.Count(len(named), "server is", "servers are"), version, strings.Join(named, ", "))
}

// clientRows is what the doctor says about agents: who is attached now, and
// how Claude Code is registered when it is.
func clientRows(claudeInstalled bool, version string, detail bool) [][3]string {
	var rows [][3]string
	connected, n, err := agentcap.Connected()
	switch {
	case err != nil:
		rows = append(rows, [3]string{"agents connected", "warn",
			"could not check: " + err.Error()})
	case n == 0:
		// Ok, and not a note: a client that is not running is the ordinary state
		// of a machine, and nothing here is asked of the operator. What it is
		// worth knowing is that a registered client that is not connected looks
		// exactly like this, which is the first thing to rule out when no
		// traffic shows up.
		rows = append(rows, [3]string{"agents connected", "ok", said(detail,
			"none — no client has an rta server open right now",
			"; a client that is registered but not running, or running in a directory it was not "+
				"registered for, looks exactly like this")})
	default:
		rows = append(rows, [3]string{"agents connected", "ok", connected + " (`rta agent overview`)"})
		if older := olderBuilds(version); older != "" {
			rows = append(rows, [3]string{"agents connected", "warn", older})
		}
	}

	home, _ := os.UserHomeDir()
	wd, _ := os.Getwd()
	return append(rows, claudeRows(claudeInstalled, claudeRegistrationsAt(home, wd))...)
}

// claudeRows says where Claude Code starts rta from, and what a session opened
// somewhere else would find. The remedy it names is the command that makes the
// registration, not claude's own spelling of it: that is the one rta verified.
func claudeRows(claudeInstalled bool, regs []audit.ClaudeRegistration) [][3]string {
	if len(regs) == 0 {
		if !claudeInstalled {
			return nil
		}
		return [][3]string{{"claude code", "info", "rta is not registered — `rta mcp install claude --global` " +
			"registers it for every project (without --global, for this directory only)"}}
	}
	everywhere := ""
	haveEverywhere := false
	for _, r := range regs {
		if r.Scope == audit.ScopeUser {
			everywhere, haveEverywhere = r.As(), true
		}
	}
	var rows [][3]string
	for _, r := range regs {
		status, detail := "ok", "starts rta as "+r.As()+" — "+scopeWhere(r.Scope)
		if r.As() == "" {
			// rta mcp serve refuses to start without a name, so this is a
			// registration that never connects.
			status, detail = "warn", "starts rta with no --as — "+scopeWhere(r.Scope)+
				", and the server refuses to start without one; `rta mcp install claude` registers it again"
			rows = append(rows, [3]string{"claude code", status, detail})
			continue
		}
		if r.Scope == audit.ScopeLocal {
			switch {
			case !haveEverywhere:
				status = "info"
				detail += "; a session opened elsewhere has no rta. For every project: `rta mcp install claude --global`"
			case everywhere != r.As():
				status = "info"
				detail += fmt.Sprintf("; it overrides the every-project registration here, which starts it as %s, "+
					"so a grant issued to one does not reach the other", everywhere)
			}
		}
		rows = append(rows, [3]string{"claude code", status, detail})
	}
	return rows
}

// clientSeen is a client rta registers with, and how it is known to be on this
// machine: its own command on PATH, or the directory it leaves in the home
// directory once it has been run.
type clientSeen struct {
	client mcpClient
	cli    bool
	dir    bool
}

func (s clientSeen) present() bool { return s.cli || s.dir }

// seenClients is every client rta knows, with what could be told of it here.
func seenClients(home string) []clientSeen {
	clients := mcpClients()
	out := make([]clientSeen, 0, len(clients))
	for _, c := range clients {
		seen := clientSeen{client: c}
		if c.bin != "" {
			_, err := exec.LookPath(c.bin)
			seen.cli = err == nil
		}
		if c.dir != nil && home != "" {
			seen.dir = hasDir(c.dir(home), c.signs)
		}
		out = append(out, seen)
	}
	return out
}

// hasDir reports whether dir is there or, when there are signs, one of them is
// in it.
func hasDir(dir string, signs []string) bool {
	if len(signs) == 0 {
		info, err := os.Stat(dir)
		return err == nil && info.IsDir()
	}
	for _, sign := range signs {
		if hasDir(filepath.Join(dir, sign), nil) {
			return true
		}
	}
	return false
}

// otherClientRows says, for every client but Claude Code that is on this
// machine, whether rta is registered with it. Read-only: the files are opened
// by the reader `rta audit clients` uses, and a client that is not here earns
// no row, since "not registered" about a tool nobody installed is noise.
func otherClientRows(home, wd string) [][3]string {
	found, unread := audit.Registrations(home, wd)
	var rows [][3]string
	for _, seen := range seenClients(home) {
		c := seen.client
		if c.name == "claude" || !seen.present() {
			continue
		}
		registered := false
		for _, r := range found {
			if !strings.HasPrefix(r.Label, c.auditLabel) {
				continue
			}
			registered = true
			if r.As() == "" {
				rows = append(rows, [3]string{c.name, "warn", "starts rta with no --as in " + plugin.ShortHome(r.File, home) +
					", and the server refuses to start without one; `rta mcp install " + c.name + "` registers it again"})
				continue
			}
			rows = append(rows, [3]string{c.name, "ok", "starts rta as " + r.As() + " — " + plugin.ShortHome(r.File, home)})
		}
		if registered {
			continue
		}
		var cannot []string
		for _, u := range unread {
			if strings.HasPrefix(u.Label, c.auditLabel) {
				cannot = append(cannot, plugin.ShortHome(u.File, home))
			}
		}
		if len(cannot) > 0 {
			rows = append(rows, [3]string{c.name, "warn", "could not read " + strings.Join(cannot, ", ") +
				", so whether rta is registered with " + c.label + " is not known"})
			continue
		}
		rows = append(rows, [3]string{c.name, "info", c.label + " is here and rta is not registered with it — `rta mcp install " + c.name + "`"})
	}
	return rows
}
