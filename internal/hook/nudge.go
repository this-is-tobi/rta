package hook

// This file is the nudge: a word to the agent, the first time a session runs
// a program rta has tools for, that those tools are there. It is the one rule
// that speaks to the agent alone, and so the one that must never be wrong
// about what it names: it fires only where the agent's CLI starts rta's
// server, where that server lists the area, and where the area is built into
// rta or its plugin is installed. What it cannot see — a plugin installed and
// not trusted — it leaves to the tool list the agent already has, which says
// the tools are not there.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/this-is-tobi/rta/builtin/audit"
	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/paths"
)

// nudge is the area of rta's tools a program's work is done by: Area, and
// whether it is built into rta or a plugin's. A program that does more than
// that area does is told only for the commands in Sub, read past the flags in
// valued: aws's s3, openssl's s_client.
type nudge struct {
	Area    string
	Builtin bool
	Sub     string
	valued  []string
}

// nudges is the map, by the name a program's rule is kept under.
var nudges = sync.OnceValue(func() map[string]nudge {
	s3 := nudge{Area: "s3"}
	terraform := nudge{Area: "terraform"}
	return map[string]nudge{
		"psql":      {Area: "pg"},
		"mysql":     {Area: "mysql"},
		"mariadb":   {Area: "mariadb"},
		"redis-cli": {Area: "redis"},
		"kubectl":   {Area: "kube"},
		"etcdctl":   {Area: "etcd"},
		"vault":     {Area: "vault"},
		"s3cmd":     s3,
		"aws":       {Area: "s3", Sub: "s3 s3api", valued: awsValued},
		// MinIO's client, by its commands: Midnight Commander is mc too.
		"mc":        {Area: "s3", Sub: "alias ls cp mv rm mb rb cat head mirror find du stat tree share", valued: []string{"--config-dir", "-C"}},
		"gh":        {Area: "github"},
		"glab":      {Area: "gitlab"},
		"docker":    {Area: "docker"},
		"argocd":    {Area: "argocd"},
		"terraform": terraform, "tofu": terraform,
		"openstack": {Area: "openstack"},
		"openssl":   {Area: "cert", Builtin: true, Sub: "s_client"},
	}
})

// NudgeAreas are the areas the nudge names, each with whether it is built
// into rta.
func NudgeAreas() map[string]bool {
	out := map[string]bool{}
	for _, n := range nudges() {
		out[n.Area] = n.Builtin
	}
	return out
}

// nudged is a program of a command line that rta has tools for.
type nudged struct {
	Program, Area string
	Builtin       bool
}

// nudgeOf is the programs of a command rta has tools for, in the order it runs
// them and each once, read through what only runs a command (sudo, env, xargs,
// sh -c). One that runs in a container or on another machine is not among them:
// rta's tools act from here.
func nudgeOf(cs []shellCommand) []nudged {
	var out []nudged
	for _, c := range cs {
		words, _ := programOf(c.words)
		if len(words) == 0 || c.away {
			continue
		}
		program := programName(words[0])
		n, ok := nudges()[program]
		if !ok || slices.ContainsFunc(out, func(d nudged) bool { return d.Program == program }) {
			continue
		}
		if n.Sub != "" {
			pos := positionals(words[1:], n.valued...)
			if len(pos) == 0 || !oneOf(pos[0], n.Sub) {
				continue
			}
		}
		out = append(out, nudged{Program: program, Area: n.Area, Builtin: n.Builtin})
	}
	return out
}

// nudgeSays is the nudge's words before a shell call to a program rta has
// tools for, said to the agent once a session for each program: the first of
// the line's programs it was not told of, whose tools the session's server
// offers (call.offers, which is nil where the agent cannot hear it).
func nudgeSays(s *State, c call) (Said, bool) {
	if s.Rules.Nudge != config.RuleTell || c.kind != activity.KindShell || c.offers == nil {
		return Said{}, false
	}
	for _, n := range nudgeOf(c.commands) {
		if s.wasGiven(config.RuleNudge, n.Program) || !c.offers(n) {
			continue
		}
		return Said{Rule: config.RuleNudge, Kind: AnswerTell, To: ToAgent, Text: nudgeSaid(n.Program, n.Area),
			once: givenKey(config.RuleNudge, n.Program)}, true
	}
	return Said{}, false
}

func nudgeSaid(program, area string) string {
	return "rta · rta's MCP server has " + area + "_* tools for what " + program + " does here: they run under " +
		"the person's grants, and rta's sealed record keeps each call."
}

// pluginPrefix is what a plugin's binary is named before its area, as the
// plugin host discovers it; the host itself is too heavy to load here, and a
// test in internal/app holds the two together.
const pluginPrefix = "rta-plugin-"

// PluginInstalled reports whether area's plugin is where the plugin host
// looks for one: on PATH, in the system root's plugins/bin, or in the managed
// store's.
func PluginInstalled(env Env, area string) bool {
	name := pluginPrefix + area
	if env.LookPath != nil {
		if _, err := env.LookPath(name); err == nil {
			return true
		}
	}
	for _, root := range []string{paths.System(), paths.Data()} {
		if root == "" {
			continue
		}
		if info, err := os.Stat(filepath.Join(root, "plugins", "bin", name)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

// Served is what the rta servers a session's CLI starts offer: every area, or
// the areas their --area names.
type Served struct {
	Every bool     `json:"every,omitempty"`
	Areas []string `json:"areas,omitempty"`
}

// servedBy is what servers, the argument lists the CLI starts them with,
// offer. An entry that does not run rta's MCP server offers nothing.
func servedBy(servers [][]string) *Served {
	s := &Served{}
	for _, args := range servers {
		if !audit.ServesMCP(args) {
			continue
		}
		var areas []string
		for _, v := range flagValues(args, "--area", "--area") {
			areas = append(areas, strings.Split(v, ",")...)
		}
		if len(areas) == 0 {
			s.Every = true
		}
		s.Areas = append(s.Areas, areas...)
	}
	return s
}

func (s *Served) offers(area string) bool { return s.Every || slices.Contains(s.Areas, area) }

// sessionDirs are the directories a CLI's registrations for a session in p
// are read for: Claude Code keys a directory's by where the session started,
// which is the project's root as often as where the call runs.
func (p Place) sessionDirs() []string {
	dirs := []string{p.Cwd}
	if p.Project != "" && p.Project != p.Cwd {
		dirs = append(dirs, p.Project)
	}
	return dirs
}

// ServesRTA reports whether c starts rta's MCP server, for any area, in a
// session in place: where it does not, the nudge has no tool to name, and
// `rta hook rules` says what adds it.
func (c CLI) ServesRTA(env Env, place Place) bool {
	if c.Servers == nil {
		return false
	}
	s := servedBy(c.Servers(env, place.sessionDirs()))
	return s.Every || len(s.Areas) > 0
}

// serves reports whether the rta servers the session's CLI starts offer
// area's tools. They are read from the CLI's configuration the first time a
// nudge asks and kept for the session: a CLI starts its servers when a
// session does, so a registration made since reaches the next one.
func (s *State) serves(c CLI, env Env, dirs []string, area string) bool {
	if s.Servers == nil {
		s.Servers = servedBy(c.Servers(env, dirs))
	}
	return s.Servers.offers(area)
}
