package hook

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/config"
)

// nudgeSession is a session of cli with the nudge on, whose CLI starts rta's
// server with serve (none when nil), and whose data directory holds the
// binary of each plugin named. Nothing of the machine running the test is
// read: PATH, the system root and the CLIs' own variables point nowhere.
func nudgeSession(t *testing.T, cli string, serve []string, plugins ...string) *ruled {
	t.Helper()
	s := tellSession(t, cli, config.HookRules{Nudge: config.RuleTell})
	t.Setenv("PATH", t.TempDir())
	t.Setenv("RTA_SYSTEM_DIR", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	home := os.Getenv("HOME")
	if serve != nil {
		quoted := make([]string, len(serve))
		for i, a := range serve {
			quoted[i] = strconv.Quote(a)
		}
		args := "[" + strings.Join(quoted, ", ") + "]"
		writeFile(t, filepath.Join(home, ".claude.json"),
			[]byte(`{"mcpServers": {"rta": {"command": "/usr/local/bin/rta", "args": `+args+`}}}`))
		writeFile(t, filepath.Join(home, ".codex", "config.toml"),
			[]byte("[mcp_servers.rta]\ncommand = \"/usr/local/bin/rta\"\nargs = "+args+"\n"))
	}
	for _, area := range plugins {
		writeFile(t, filepath.Join(s.dir, "plugins", "bin", pluginPrefix+area), []byte("#!/bin/sh\n"))
	}
	return s
}

func serveAs(name string, more ...string) []string {
	return append([]string{"mcp", "serve", "--as", name}, more...)
}

func TestNudgeOf(t *testing.T) {
	for line, want := range map[string][]nudged{
		"psql -c 'select 1'":                 {{Program: "psql", Area: "pg"}},
		"sudo kubectl get pods | grep api":   {{Program: "kubectl", Area: "kube"}},
		"kubectl get pods && psql -l":        {{Program: "kubectl", Area: "kube"}, {Program: "psql", Area: "pg"}},
		"psql -l; psql -c 'select 1'":        {{Program: "psql", Area: "pg"}},
		"aws s3 ls s3://b":                   {{Program: "aws", Area: "s3"}},
		"aws --profile p s3api list-buckets": {{Program: "aws", Area: "s3"}},
		"mc ls local/b":                      {{Program: "mc", Area: "s3"}},
		"openssl s_client -connect x:443":    {{Program: "openssl", Area: "cert", Builtin: true}},
		"redis-cli -h r info":                {{Program: "redis-cli", Area: "redis"}},
		"gh pr list":                         {{Program: "gh", Area: "github"}},
		"argocd app diff shop":               {{Program: "argocd", Area: "argocd"}},

		"aws ec2 describe-instances": nil,
		"openssl x509 -in a.pem":     nil,
		"mc /tmp":                    nil,
		"git status":                 nil,
		"echo psql":                  nil,
	} {
		if got := nudgeOf(commands(line)); !slices.Equal(got, want) {
			t.Errorf("nudgeOf(%q) = %+v, want %+v", line, got, want)
		}
	}
}

// The agent hears of rta's tools for a program once a session, and only
// where rta's server, as its CLI starts it, offers them: an area built into
// rta, or one whose plugin is here, and one the server's --area does not
// leave out.
func TestANudgeNeedsTheAreaAndRtasServer(t *testing.T) {
	s := nudgeSession(t, "claude", serveAs("claude"), "pg")
	reply := s.call("Bash", shell("psql -c 'select 1'"))
	if said := agent(t, reply); !strings.Contains(said, "rta · ") || !strings.Contains(said, "pg_*") ||
		!strings.Contains(said, "psql") {
		t.Fatalf("the agent was told %q, want rta's pg tools named", said)
	}
	if said := person(t, reply); said != "" {
		t.Errorf("the person was told %q of what the agent was", said)
	}
	if reply := s.call("Bash", shell("psql -l")); reply != "" {
		t.Errorf("psql again was answered %q, want the nudge once a session", reply)
	}
	if reply := s.call("Bash", shell("kubectl get pods")); reply != "" {
		t.Errorf("kubectl, whose plugin is not here, was answered %q", reply)
	}
	if said := agent(t, s.call("Bash", shell("openssl s_client -connect x:443"))); !strings.Contains(said, "cert_*") {
		t.Errorf("openssl s_client, whose area is built in, was told %q", said)
	}
	tells := s.events(activity.EventTell)
	if len(tells) != 2 || tells[0].Reason != config.RuleNudge || len(tells[0].Said) > 300 {
		t.Errorf("recorded %+v, want a tell per program, under 300 characters", tells)
	}

	if reply := nudgeSession(t, "claude", nil, "pg").call("Bash", shell("psql -l")); reply != "" {
		t.Errorf("with no rta server registered, psql was answered %q", reply)
	}

	narrowed := nudgeSession(t, "claude", serveAs("claude", "--area", "kube", "--area=cert,vault"), "pg", "kube")
	if reply := narrowed.call("Bash", shell("psql -l")); reply != "" {
		t.Errorf("psql, whose area the server's --area leaves out, was answered %q", reply)
	}
	if said := agent(t, narrowed.call("Bash", shell("kubectl get pods"))); !strings.Contains(said, "kube_*") {
		t.Errorf("kubectl, in the server's --area, was told %q", said)
	}
	if said := agent(t, narrowed.call("Bash", shell("openssl s_client -connect x:443"))); !strings.Contains(said, "cert_*") {
		t.Errorf("openssl, in a comma list of --area, was told %q", said)
	}
}

// Claude Code reads a project's .mcp.json and a directory's own entry from
// where the session started, which is the project's root as often as the
// directory a call runs in.
func TestANudgeReadsTheProjectsRegistrationFromItsSubdirectories(t *testing.T) {
	s := nudgeSession(t, "claude", nil, "pg")
	root := s.cwd
	writeFile(t, filepath.Join(root, ".git", "HEAD"), []byte("ref: refs/heads/main\n"))
	writeFile(t, filepath.Join(root, ".mcp.json"),
		[]byte(`{"mcpServers": {"rta": {"command": "rta", "args": ["mcp", "serve", "--as", "claude"]}}}`))
	s.cwd = filepath.Join(root, "web")
	if err := os.Mkdir(s.cwd, 0o700); err != nil {
		t.Fatal(err)
	}
	if said := agent(t, s.call("Bash", shell("psql -l"))); !strings.Contains(said, "pg_*") {
		t.Errorf("from a subdirectory of a project that registers rta, psql was told %q", said)
	}
}

func TestCodexIsNudgedWhereItsConfigStartsRta(t *testing.T) {
	s := nudgeSession(t, "codex", serveAs("codex"), "kube")
	if said := agent(t, s.call("Bash", shell("kubectl get pods"))); !strings.Contains(said, "kube_*") {
		t.Errorf("codex was told %q, want rta's kube tools named", said)
	}
}

// A project's own .codex/config.toml starts rta for Codex once the user's
// config trusts the project, and not before: Codex ignores an untrusted
// project's layers, so naming rta's tools there names tools the agent lacks.
func TestCodexIsNudgedWhereATrustedProjectStartsRta(t *testing.T) {
	for _, trusted := range []bool{false, true} {
		s := nudgeSession(t, "codex", nil, "pg")
		root := s.cwd
		writeFile(t, filepath.Join(root, ".git", "HEAD"), []byte("ref: refs/heads/main\n"))
		writeFile(t, filepath.Join(root, ".codex", "config.toml"),
			[]byte("[mcp_servers.rta]\ncommand = \"rta\"\nargs = [\"mcp\", \"serve\", \"--as\", \"codex\"]\n"))
		if trusted {
			writeFile(t, filepath.Join(os.Getenv("HOME"), ".codex", "config.toml"),
				[]byte("[projects."+strconv.Quote(root)+"]\ntrust_level = \"trusted\"\n"))
		}
		s.cwd = filepath.Join(root, "web")
		if err := os.Mkdir(s.cwd, 0o700); err != nil {
			t.Fatal(err)
		}
		said := agent(t, s.call("Bash", shell("psql -l")))
		if got := strings.Contains(said, "pg_*"); got != trusted {
			t.Errorf("in a project trusted %v, psql was told %q", trusted, said)
		}
	}
}

// Copilot CLI and Antigravity show the agent nothing a hook says before a
// call, so the nudge is neither said nor recorded there.
func TestNoNudgeWhereTheAgentCannotHearIt(t *testing.T) {
	for _, cli := range []string{"copilot", "antigravity"} {
		s := nudgeSession(t, cli, serveAs(cli), "pg")
		c, _ := Find(cli)
		if reply := s.call("Bash", shell("psql -l")); reply != c.Reply {
			t.Errorf("%s: psql was answered %q", cli, reply)
		}
		if tells := s.events(activity.EventTell); len(tells) != 0 {
			t.Errorf("%s: recorded %+v, want no tell", cli, tells)
		}
	}
}

func TestABrokenClientConfigGivesNoNudge(t *testing.T) {
	s := nudgeSession(t, "claude", nil, "pg")
	writeFile(t, filepath.Join(os.Getenv("HOME"), ".claude.json"), []byte("{"))
	if reply := s.call("Bash", shell("psql -l")); reply != "" {
		t.Errorf("with .claude.json unreadable, psql was answered %q", reply)
	}
}
