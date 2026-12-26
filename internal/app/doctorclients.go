package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	agentcap "github.com/this-is-tobi/rta/builtin/agent"
	"github.com/this-is-tobi/rta/builtin/audit"
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/registry"
	agentsession "github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The doctor's rows about AI clients: is any agent attached right now, and
// where is each client here told to start rta.
//
// Both exist because of one report — "I run several Claude Code sessions and
// never see any traffic" — that turned out to be three different situations
// the ledger cannot tell apart: a client attached and not calling, a client
// registered for one directory and started in another, and a server writing
// its record somewhere else. The first is answered by presence
// (internal/session); the second here, from audit.RegistrationsByScope, which
// reads Claude Code's registrations by the scope each sits in. rta reads and
// never writes these — the same rule mcpinstall.go states for every client's
// file.

// scopedRegistrations is where c starts rta from, for the home directory and
// the working directory, by the scope each registration sits in.
func scopedRegistrations(c *aicli.Client, home, wd string) []audit.ScopedRegistration {
	return audit.RegistrationsByScope(c, machine(home), wd)
}

// machine is this one, for the account whose home directory is home.
func machine(home string) aicli.Env {
	env := aicli.HostEnv()
	env.Home = home
	return env
}

// scopeWhere is where a registration's scope reaches, as the operator reads it.
func scopeWhere(s aicli.Scope) string {
	switch s {
	case aicli.ScopeUser:
		return "every project"
	case aicli.ScopeProject:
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
		named = append(named, s.Named(was))
	}
	return fmt.Sprintf("%s running a build this is not (%s): %s — a server keeps the code it "+
		"started with, so one started before an upgrade decides by the old rules while this page, "+
		"`rta grant list` and the TUI read the new ones. A grant can be listed healthy here and "+
		"refused there, with the same words an ungranted call gets. Reconnect the client to pick "+
		"this build up",
		format.Count(len(named), "server is", "servers are"), version, strings.Join(named, ", "))
}

// startedWithRows is what the servers open now go on with that is not so here
// any more: a plugin and the grant guard, which a server has as they were when it
// started (session.Record.Plugins, Guard). One row for each way that goes wrong,
// naming every server it is so of, since the fix is one act for each client.
//
// The rta it runs is olderBuilds', and says nothing of these: `rta plugin
// upgrade` and `rta grant guard on` leave every server on the build this is.
//
// Judged against the plugins this process loaded, as the grants above are
// (doctorGrants). Two are no news of a server and are left out. One that is
// loaded here and not there is a tool the agent does not have, which hides
// nothing: no call is refused that a page calls granted. One that failed to start
// here has a row of its own with the way out, and a server that still has it
// running is not to be told to let go of it.
func startedWithRows(reg *registry.Registry) [][3]string {
	open, err := agentsession.List()
	if err != nil {
		return nil // connectedRows says it could not check
	}
	now := guard.Standing()
	var replaced, gone, unguarded, late []string
	for _, s := range open {
		var other, dropped []string
		for _, ns := range slices.Sorted(maps.Keys(s.Plugins)) {
			switch origin, loaded := reg.Origin(ns); {
			// A build of `rta plugin dev` stands in for the installed one for
			// this run only, and says nothing of what a server should have.
			case origin.Dev, !loaded && failedHere(ns):
			case !loaded:
				dropped = append(dropped, ns)
			case origin.Digest != s.Plugins[ns]:
				other = append(other, ns)
			}
		}
		if len(other) > 0 {
			replaced = append(replaced, s.Named(other...))
		}
		if len(dropped) > 0 {
			gone = append(gone, s.Named(dropped...))
		}
		switch {
		// A guard whose state does not read honours no grant on any server, and
		// the guard's own row has the way out of that, which ends in another key:
		// reconnecting a client before it changes nothing.
		case s.Guard == "", s.Guard == now, now == guard.Unreadable:
		case s.Guard == guard.Off:
			late = append(late, s.Named())
		default:
			unguarded = append(unguarded, s.Named())
		}
	}

	var rows [][3]string
	say := func(status string, named []string, how, so string) {
		if n := len(named); n > 0 {
			rows = append(rows, [3]string{"agents connected", status, fmt.Sprintf("%s %s: %s — %s",
				format.Count(n, "server", "servers"), how, strings.Join(named, ", "), so)})
		}
	}
	say("warn", replaced, format.Plural(len(replaced), "is", "are")+" running another build of a plugin than this rta",
		"a server keeps the plugins it started with, so a grant issued now, for the build here, covers nothing "+
			"there, and the call it is for is answered as one nobody granted. Reconnect the client to pick the "+
			"plugins up as they are now")
	say("warn", gone, format.Plural(len(gone), "offers", "offer")+" a plugin rta does not load now",
		"removing a plugin or taking its trust back does not reach a server already open, where it can go on "+
			"running and a grant issued for it still counts. Reconnect the client to be rid of it")
	how := "started under another grant guard than the one now"
	if now == guard.Off {
		how = "started with the grant guard on, which is off now"
	}
	// Not "reconnect the client" alone. A server refuses here because a guard
	// that goes away is what an attack on it looks like (guard.Pin), and one
	// started again takes whatever is there for the guard: a person who did not
	// change it is not to be told to finish the job.
	say("warn", unguarded, how,
		"it refuses every call that needs a grant, whatever is granted, until it is started again. If you "+
			"changed the guard, reconnect the client; if you did not, something else did, and `rta agent log` "+
			"is where to look first")
	// A note: nothing is refused that should not be, and nothing let through. Every
	// server reads the guard as it checks a grant, and what one started before it
	// lacks is the Pin.
	say("info", late, "started with the grant guard off, which is on now",
		"only a grant the guard signed counts there too, but were the guard taken away again, a server started "+
			"before it would go by unsigned grants, where one started under it refuses every grant. Reconnect the "+
			"client to have it refuse them")
	return rows
}

// failedHere is whether the plugin ns is trusted here and did not start.
func failedHere(ns string) bool {
	return slices.ContainsFunc(failedPluginsFound, func(f pluginhost.Failed) bool { return f.Name == ns })
}

// connectedRows is what the doctor says about the agents attached now.
func connectedRows(version string, detail bool) [][3]string {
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
	return rows
}

// scopedRows says where a client with scopes starts rta from, and what a
// session opened somewhere else would find. The remedy it names is the command
// that makes the registration, not the client's own spelling of it: that is the
// one rta verified.
func scopedRows(c *aicli.Client, installed bool, regs []audit.ScopedRegistration) [][3]string {
	check, install := strings.ToLower(c.Label), "`rta mcp install "+c.Name
	if len(regs) == 0 {
		if !installed {
			return nil
		}
		return [][3]string{{check, "info", "rta is not registered — " + install + " --global` " +
			"registers it for every project (without --global, for this directory only)"}}
	}
	everywhere := ""
	haveEverywhere := false
	for _, r := range regs {
		if r.Scope == aicli.ScopeUser {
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
				", and the server refuses to start without one; "+install+"` registers it again"
			rows = append(rows, [3]string{check, status, detail})
			continue
		}
		if r.Scope == aicli.ScopeLocal {
			switch {
			case !haveEverywhere:
				status = "info"
				detail += "; a session opened elsewhere has no rta. For every project: " + install + " --global`"
			case everywhere != r.As():
				status = "info"
				detail += fmt.Sprintf("; it overrides the every-project registration here, which starts it as %s, "+
					"so a grant issued to one does not reach the other", everywhere)
			}
		}
		rows = append(rows, [3]string{check, status, detail})
	}
	return rows
}

// otherClientRows says, for every client on this machine but those with scopes
// (scopedRows), whether rta is registered with it. Read-only: the files are opened
// by the reader `rta audit clients` uses, and a client that is not here earns
// no row, since "not registered" about a tool nobody installed is noise.
func otherClientRows(home, wd string) [][3]string {
	found, unread := audit.Registrations(home, wd)
	var rows [][3]string
	for _, c := range mcpClients() {
		if c.MCP.ByScope || !c.Found(machine(home)) {
			continue
		}
		registered := false
		for _, r := range found {
			if r.Client != c.Name {
				continue
			}
			registered = true
			file := plugin.ShortHome(r.File, home)
			switch {
			case r.Off:
				rows = append(rows, [3]string{c.Name, "info", "has rta registered and turned off, so it starts none — " + file})
			case r.As() == "":
				rows = append(rows, [3]string{c.Name, "warn", "starts rta with no --as in " + file +
					", and the server refuses to start without one; `rta mcp install " + c.Name + "` registers it again"})
			default:
				rows = append(rows, [3]string{c.Name, "ok", "starts rta as " + r.As() + " — " + file})
			}
		}
		var cannot []string
		for _, u := range unread {
			if u.Client == c.Name {
				cannot = append(cannot, plugin.ShortHome(u.File, home))
			}
		}
		switch {
		case len(cannot) > 0 && registered:
			rows = append(rows, [3]string{c.Name, "warn", "could not read " + strings.Join(cannot, ", ") +
				", so whether " + c.Label + " goes by another rta there is not known"})
		case len(cannot) > 0:
			rows = append(rows, [3]string{c.Name, "warn", "could not read " + strings.Join(cannot, ", ") +
				", so whether rta is registered with " + c.Label + " is not known"})
		case !registered:
			rows = append(rows, [3]string{c.Name, "info", c.Label + " is here and rta is not registered with it — `rta mcp install " + c.Name + "`"})
		}
	}
	return rows
}
