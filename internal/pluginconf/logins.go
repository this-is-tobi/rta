package pluginconf

import (
	"fmt"
	"maps"
	"slices"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/login"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Logins is the `logins:` block matched to the artifacts it names: the servers a
// person agreed their own calls act with another program's login on.
type Logins struct {
	agreed map[string][]string
	// withheld is, by namespace, the lines that name it and do not apply, with
	// their servers.
	withheld map[string][]withheldLogin
}

type withheldLogin struct {
	problem Problem
	servers []string
}

// ResolveLogins matches every line of `logins:` to the artifact it names, as Resolve
// does a section and by the same reading of its pin: what a person agreed is that
// one build is handed their login, and another that answers to its name is not it.
//
// A line is held to what a call of the plugin could match, so that one which would
// never apply is said rather than read as agreed: a plugin rta knows no program for,
// and a server spelled otherwise than an address of it is read.
func ResolveLogins(cfg config.Config, cat Pins) (*Logins, []Problem) {
	l := &Logins{agreed: map[string][]string{}, withheld: map[string][]withheldLogin{}}
	var problems []Problem
	for _, heading := range slices.Sorted(maps.Keys(cfg.Logins)) {
		// Before the artifact is asked about, for the reason Resolve gives: a file
		// nobody named asks nothing of the installation.
		if !cfg.Trusted() {
			problems = append(problems, loginBlock.unhonoured(heading))
			continue
		}
		ns := config.PluginNamespace(heading)
		problem := func(reason, hint string) int {
			problems = append(problems, Problem{Block: loginBlock.name, Section: heading, Reason: reason, Hint: hint})
			return len(problems) - 1
		}
		if program, _ := plugin.LoginProgram(ns); program == "" {
			problem(fmt.Sprintf("rta knows no program that %q could act with the login of", ns),
				"it knows gh for github and glab for gitlab: remove the line")
			continue
		}
		servers, meant := agreedServers(ns, cfg.Logins[heading], problem)
		if _, p, known := loginBlock.named(cat, heading); p != nil {
			problems = append(problems, *p)
			if known {
				l.withheld[ns] = append(l.withheld[ns], withheldLogin{problem: *p, servers: servers})
			}
			continue
		}
		l.agreed[ns] = append(l.agreed[ns], servers...)
		for server, at := range meant {
			l.withheld[ns] = append(l.withheld[ns], withheldLogin{problem: problems[at], servers: []string{server}})
		}
	}
	return l, problems
}

// agreedServers is the servers of a line in the one spelling an address is compared
// with (login.Server), and a problem for each entry that is not in it. Such an entry
// is left out and not corrected: what a person agreed to is what the line says, and
// one that is nearly a server's name is not known to be that server's.
//
// meant is the server each entry of another spelling comes to, with the place of its
// problem: a call there is refused for the line, as it is for one that is left behind by an
// upgrade, since signed out it would answer a person who thinks they agreed.
func agreedServers(ns string, stated []string, problem func(reason, hint string) int) (servers []string, meant map[string]int) {
	if len(stated) == 0 {
		problem("names no server", "a line that names none agrees to nothing: `rta login "+ns+"` writes one, or remove the line")
	}
	servers, meant = make([]string, 0, len(stated)), map[string]int{}
	for _, entry := range stated {
		named, ok := login.Server(ns, "https://"+entry)
		// A token pasted where the server goes is not said back, and is no server either: what
		// is one here is listed by its name, and a program is asked about it.
		shown := textclean.Setting(entry)
		switch {
		case textclean.Setting(named) != named:
			problem(fmt.Sprintf("%q is not a server a login can be used on", shown),
				"it reads as a credential, which this file is no place for: write the server's name, or remove the entry")
		case ok && named == entry:
			servers = append(servers, entry)
		case ok:
			meant[named] = problem(fmt.Sprintf("%q is not how the server is named", shown), "write it as `"+named+"`")
		default:
			problem(fmt.Sprintf("%q is not a server a login can be used on", shown),
				"a host name as it stands in an https:// address, with its port when it has one")
		}
	}
	return servers, meant
}

// Agreed is the servers namespace's calls act with a login on.
func (l *Logins) Agreed(namespace string) []string {
	if l == nil {
		return nil
	}
	return l.agreed[namespace]
}

// Unapplied is the servers that a line names for namespace and none agrees to, which are
// the ones Withheld answers for.
func (l *Logins) Unapplied(namespace string) []string {
	if l == nil {
		return nil
	}
	var servers []string
	for _, w := range l.withheld[namespace] {
		for _, server := range w.servers {
			if _, withheld := l.Withheld(namespace, server); withheld && !slices.Contains(servers, server) {
				servers = append(servers, server)
			}
		}
	}
	slices.Sort(servers)
	return servers
}

// Withheld is why the login somebody agreed to for namespace on server does not
// apply, when no line that names the server does: a pin an upgrade left behind, most
// often.
//
// A call to that server is refused for it, as one is whose section does not apply
// (Resolver.Withheld), and a call to any other is not: nothing was agreed of it. By
// server and not by plugin, since a line that applies beside it says nothing of the
// servers this one names.
func (l *Logins) Withheld(namespace, server string) (Problem, bool) {
	if l == nil {
		return Problem{}, false
	}
	if slices.Contains(l.agreed[namespace], server) {
		return Problem{}, false
	}
	for _, w := range l.withheld[namespace] {
		if slices.Contains(w.servers, server) {
			return w.problem, true
		}
	}
	return Problem{}, false
}
