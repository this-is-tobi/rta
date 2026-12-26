package audit

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// linked puts a link at path to target, spelled as it is given.
func linked(t *testing.T, path, target string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

// writtenAt is path, with body in it.
func writtenAt(t *testing.T, path, body string) string {
	t.Helper()
	writeClientFile(t, path, body)
	return path
}

// projectWith is a repository in a home of its own, work/app, with links in it by where they
// are, and the working directory of the test.
func projectWith(t *testing.T, links map[string]string) (home, project string) {
	t.Helper()
	home = fakeHome(t, nil)
	project = filepath.Join(home, "work", "app")
	if err := os.MkdirAll(filepath.Join(project, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for at, target := range links {
		linked(t, filepath.Join(project, at), target)
	}
	t.Chdir(project)
	return home, project
}

// Looking a name under /net up has the automounter call the host of that name, and a
// repository chooses where its links lead. So the way of a file is read link by link, and
// refused before the step that calls one, whatever is written in front of that or behind it.
func TestAFileOfAProjectIsNotOpenedOnAnotherHost(t *testing.T) {
	home, project := projectWith(t, map[string]string{
		"direct":        "/net/host.example/x",
		"capitals":      "/NET/host.example/x",
		"by the volume": "/System/Volumes/Data/net/host.example/x",
		"network":       "/network/Servers/host.example/x",
		"afs":           "/afs/cell.example/x",
		"a directory":   "/net/host.example/dir",
		"a link":        "missing/../direct",
		"and back":      "/net/host.example/../../etc/hosts",
		"by no name":    "/.nofollow/net/host.example/x",
		"round":         "about",
		"about":         "round",
		"near":          "/netrc/x",
		"like it":       "/network-scripts/x",
		"of the home":   "~kept",
		"further":       "../../own/../../other.example/x",
	})
	if err := os.WriteFile(filepath.Join(project, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// What a link of the person's own leads to is where they keep a file, and no further.
	linked(t, filepath.Join(home, "kept"), "/net/filer.example/me/kept")
	linked(t, filepath.Join(home, "own"), "/net/filer.example/me")
	linked(t, filepath.Join(project, "their own"), filepath.Join(home, "kept"))

	for name, want := range map[string]string{
		"direct": "/net/host.example/x is on another host", "capitals": "/NET/host.example/x is", "by the volume": "/System/Volumes/Data/net/host.example/x is",
		"network": "/network/Servers/host.example/x is", "afs": "/afs/cell.example/x is", "a directory/settings.json": "/net/host.example/dir/settings.json is",
		"a link": "/net/host.example/x is", "by no name": "/.nofollow/net/host.example/x goes by a name that macOS has", "and back": "/net/host.example/../../etc/hosts is", "round": "more links and directories",
		"further": "/net/other.example/x is",
		"near":    "", "like it": "", "file": "", "not there/x": "", "of the home": "", "their own": "", "../../kept": "", "../../own/more": "",
	} {
		err := readAnew.asksAHost(filepath.Join(project, name))
		if (err != nil) != (want != "") || isRefused(err) != (want != "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", name, err, want)
		}
	}
	for _, path := range []string{"/net/host.example/x", "/net/../net/host.example", project + "/a directory/../../file", "a directory/../file"} {
		if readAnew.asksAHost(path) == nil {
			t.Errorf("%s is opened, named as it is", path)
		}
	}
	// Whose the link is goes by the repository it is in, wherever in that the audit is run.
	if err := os.Mkdir(filepath.Join(project, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(project, "sub"))
	if readAnew.asksAHost(filepath.Join(project, "direct")) == nil {
		t.Error("from further down in the project, a link of it has a host called")
	}
	t.Chdir(project)

	// A project that is in no repository, as one out of an archive is, is somebody's all the same.
	if err := os.Remove(filepath.Join(project, ".git")); err != nil {
		t.Fatal(err)
	}
	if readAnew.asksAHost(filepath.Join(project, "direct")) == nil {
		t.Error("a link of a project in no repository has a host called")
	}
	// Wherever in it the audit is run, and wherever in it the link is.
	linked(t, filepath.Join(project, ".opencode", "plugin"), "/net/host.example/x")
	t.Chdir(filepath.Join(project, "sub"))
	for _, name := range []string{"direct", ".opencode/plugin/one.js"} {
		if readAnew.asksAHost(project+"/"+name) == nil {
			t.Errorf("%s of a project in no repository has a host called from further down", name)
		}
	}
	// And the home directory is the person's own while a client is started in it.
	t.Chdir(home)
	if err := readAnew.asksAHost(filepath.Join(home, "kept")); err != nil {
		t.Errorf("from the home directory, a link in it: %v", err)
	}
}

// A home directory can be on another host itself, and what is on that host is read there: the host is
// called for the home directory, so that nobody is told anything by a second file of it.
func TestAHomeOnAnotherHostIsReadThere(t *testing.T) {
	for home, paths := range map[string]map[string]bool{
		"/net/filer.example/me": {
			"/net/filer.example/me/.claude.json": false, "/net/filer.example/me": false, "/net/filer.example/team/x": false, "/NET/Filer.Example/x": false,
			"/System/Volumes/Data/net/filer.example/x": false,
			"/net/host.example/x":                      true, "/net/filer.example.org/x": true, "/net/filer": true, "/net/opencode.json": true, "/afs/filer.example/x": true,
			"/net": false, "/net/../etc/hosts": false,
		},
		"/Network/Servers/filer.example/Users/me": {
			"/Network/Servers/filer.example/x": false, "/Network/Servers/host.example/x": true, "/Network/Servers": false, "/Network/x": true,
		},
		"/afs/cell.example/me": {"/afs/cell.example/x": false, "/afs/host.example/x": true},
	} {
		t.Setenv("HOME", home)
		t.Chdir(t.TempDir())
		for path, refused := range paths {
			if err := readAnew.asksAHost(path); (err != nil) != refused {
				t.Errorf("with a home of %s, %s: %v, refused %v", home, path, err, refused)
			}
		}
	}
}

// Where the hosts are can be a link itself, as every directory of the root's that somebody adds is on a
// Mac. By what it leads to nobody would know them.
func TestALinkToWhereTheHostsAreIsNotFollowed(t *testing.T) {
	_, project := projectWith(t, nil)
	hosts, _ := placeOfHosts(t)
	writeClientFile(t, filepath.Join(hosts, "host.example", "x"), "")
	net := filepath.Join(filepath.Dir(hosts), "net")
	linked(t, net, hosts)
	linked(t, filepath.Join(project, "x"), filepath.Join(net, "host.example", "x"))
	hostDirs = append(slices.Clone(hostDirs), strings.ToLower(net))
	if err := readAnew.asksAHost(filepath.Join(project, "x")); !isRefused(err) {
		t.Errorf("a host is called by way of a link to where they are: %v", err)
	}
	t.Setenv("HOME", filepath.Join(net, "host.example"))
	if err := readAnew.asksAHost(filepath.Join(project, "x")); err != nil {
		t.Errorf("the host of the home directory: %v", err)
	}
}

// macOS has more names for the root directory than one. What is behind such a name is not said by
// its text, so nothing is looked up by one, and what a text does say is read without it.
func TestAPathByAnotherNameOfTheRootIsNotFollowed(t *testing.T) {
	projectWith(t, nil)
	for _, root := range []string{"/.nofollow", "/.resolve/0", "/.vol/16777232/2", "/.vol/16777232/2net", "/.VOL/1/2", "/x/../.vol/1/2"} {
		for _, path := range []string{root + "/net/host.example/x", root + "/etc/hosts"} {
			if err := readAnew.asksAHost(path); !isRefused(err) {
				t.Errorf("%s: %v, want a refusal", path, err)
			}
		}
	}
	for path, want := range map[string]string{
		"/.nofollow/home/ada/x": "/home/ada/x", "/.resolve/17/home/ada": "/home/ada", "/.vol/16777232/2/home/ada/x": "/home/ada/x",
		"/System/Volumes/Data/home/ada": "/home/ada", "/system/volumes/data/x": "/x", "/.NoFollow/x": "/x",
		"/.nofollow": "/.nofollow", "/.resolve/17": "/.resolve/17", "/.vol/1/2": "/.vol/1/2", "/System/Volumes/Data": "/System/Volumes/Data",
		"/System/Volumes/Database/x": "/System/Volumes/Database/x", "/.volumes/a/b/c": "/.volumes/a/b/c", "/home/.vol/1/2/x": "/home/.vol/1/2/x", "": "",
	} {
		if got := fromRoot(path); got != want {
			t.Errorf("%s is %s, want %s", path, got, want)
		}
	}
}

// Whose a link is goes by where it is, for whoever is somewhere else at the time: what is around
// the directory of the session can have come with what is in it, and what is in the home directory
// or in one of a client's has not.
func TestWhoseALinkIsGoesByWhereItIs(t *testing.T) {
	fakeHome(t, nil)
	claude, config := clientNamed(t, "claude").HomeDir, filepath.Dir(clientNamed(t, "opencode").HomeDir)
	asked := func(link, from, git string) error {
		root := filepath.Join(t.TempDir(), "root")
		at := filepath.Join(root, link)
		linked(t, at, "/net/host.example/x")
		wd := filepath.Join(root, from)
		if err := os.MkdirAll(wd, 0o755); err != nil {
			t.Fatal(err)
		}
		if git != "" {
			writeClientFile(t, filepath.Join(root, git, ".git", "HEAD"), "")
		}
		t.Setenv("HOME", filepath.Join(root, "me"))
		t.Chdir(wd)
		return readAnew.asksAHost(at)
	}
	for _, c := range []struct {
		link, from string
		theirs     bool
	}{
		{"me/x", "me/work/app", true},
		{"me/x", "me", true},
		{"me/notes/x", "me/work/app", true},
		{"me/work/x", "me/work/app", false},
		{"me/work/x", "me/work", false},
		{"me/work/shared/x", "me/work/app", false},
		{"me/work/app/a/b/x", "me/work/app/c/d", false},
		{"me/" + claude + "/x", "me/work/app", true},
		{"me/" + claude + "/x", "me/" + claude, true},
		{"me/" + claude + "/x", "me/" + claude + "/skills/one", true},
		{"me/" + claude + "/skills/one/a/x", "me/" + claude + "/skills/one/b", false},
		{"me/" + config + "/opencode/x", "me/" + config + "/other", true},
		{"me/" + config + "/another/x", "me/" + config + "/other", false},
		{"x", "me/work/app", true},
		{"else/x", "me/work/app", true},
		{"else/app/x", "else/app/sub", false},
		{"else/x", "else/app/sub", false},
		{"else/app/x", "me", true},
	} {
		if err := asked(c.link, c.from, ""); (err == nil) != c.theirs {
			t.Errorf("a link at %s, from %s: %v, want it to be the person's own: %v", c.link, c.from, err, c.theirs)
		}
	}
	// What is in a repository came with that, wherever it is, but for one that is the home directory
	// or a client's.
	for git, theirs := range map[string]bool{"me/notes": false, "me/" + claude + "/skills/one": false, "else/app": false, "me": true, "me/" + claude: true} {
		if err := asked(filepath.Join(git, "a", "x"), "me/work/app", git); (err == nil) != theirs {
			t.Errorf("a link in the repository %s: %v, want it to be the person's own: %v", git, err, theirs)
		}
	}
}

// The way up to a repository goes by the directory that has the hosts in it, where a .git would be a
// host's name. And a directory by its other name is not asked for where that is on a host.
func TestNoHostIsCalledOnTheWayToARepository(t *testing.T) {
	for _, dir := range []string{"/net", "/afs", "/Network/Servers"} {
		var asked int
		repositoryOf(func(path string) (fs.FileInfo, error) {
			if asked++; namesHosts(filepath.Dir(path)) {
				t.Errorf("%s is looked up", path)
			}
			return nil, fs.ErrNotExist
		}, dir+"/host.example/src/app")
		if asked < 4*len(kinDirs) {
			t.Errorf("above %s %d names were looked up", dir, asked)
		}
	}

	_, project := projectWith(t, nil)
	hosts, onHosts := placeOfHosts(t)
	onHosts()
	if err := os.MkdirAll(filepath.Join(hosts, "host.example", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	away := filepath.Join(project, ".claude")
	linked(t, away, filepath.Join(hosts, "host.example", "x"))
	if got := readAnew.spellings(away); !slices.Equal(got, []string{away}) {
		t.Errorf("a link of the project's is followed to %v", got)
	}
}

// placeOfHosts is a directory that every name in is a host's, as /net is.
func placeOfHosts(t *testing.T) (dir string, setUp func()) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	had := hostDirs
	t.Cleanup(func() { hostDirs = had })
	return dir, func() { hostDirs = append(slices.Clone(had), strings.ToLower(dir)) }
}

// filesOfClients puts a file of several clients in a home directory, each with something in it that
// the audit has to say.
func filesOfClients(t *testing.T, home, config string) {
	t.Helper()
	const servers = `{"mcpServers": {"db": {"command": "npx", "args": ["-y", "some-server"]}, "far": {"type": "http", "url": "http://mcp.example.com/x"}}}`
	for name, body := range map[string]string{
		filepath.Join(home, ".claude.json"):                           servers,
		filepath.Join(config, ".claude", "settings.json"):             `{"permissions": {"allow": ["Bash(*)"]}}`,
		filepath.Join(config, ".codex", "config.toml"):                "[mcp_servers.of-codex]\ncommand = \"npx\"\nargs = [\"-y\", \"some-server\"]\n",
		filepath.Join(config, ".config", "opencode", "opencode.json"): `{"permission": {"bash": "allow"}}`,
	} {
		writeClientFile(t, name, body)
	}
}

// filesOfAProject puts what clients read of a project in dir, a git repository.
func filesOfAProject(t *testing.T, dir string) string {
	t.Helper()
	for name, body := range map[string]string{
		".git/HEAD":              "ref: refs/heads/main\n",
		".mcp.json":              `{"mcpServers": {"of-the-project": {"command": "npx", "args": ["-y", "some-server"]}}}`,
		".claude/settings.json":  `{"permissions": {"allow": ["Bash(*)"]}}`,
		".codex/config.toml":     "[mcp_servers.of-codex-too]\ncommand = \"npx\"\nargs = [\"-y\", \"some-server\"]\n",
		"opencode.json":          `{"mcp": {"local": {"type": "local", "command": ["npx", "-y", "some-server"]}}, "skills": ["./skills"]}`,
		".opencode/agent/one.md": "---\nmode: primary\npermission:\n  bash: allow\n---\nhi",
		".opencode/plugin/a.js":  "x",
		"skills/one/SKILL.md":    "---js\n{}\n---\nhi",
		"AGENTS.md":              "hi",
		"sub/deep/x":             "",
	} {
		writeClientFile(t, filepath.Join(dir, name), body)
	}
	linked(t, filepath.Join(dir, "CLAUDE.md"), "AGENTS.md")
	linked(t, filepath.Join(dir, "GEMINI.md"), "/elsewhere/rules.md")
	return dir
}

// A home directory, a project or a directory of a client's can be on another host, each as a
// person has it there, and then the audit has as much to say as it has with all of it here: every
// row the same, and none about a name that nobody wrote. On the way up from there are the names
// that every client looks for, in the directory where each name is a host's.
func TestTheAuditSaysTheSameOfWhatIsOnAnotherHost(t *testing.T) {
	type place struct {
		home, wd string
		env      map[string]string
	}
	for name, setUp := range map[string]func(t *testing.T, here, hosts string) place{
		"the home directory": func(t *testing.T, _, hosts string) place {
			home := filepath.Join(hosts, "filer", "me")
			filesOfClients(t, home, home)
			return place{home: home, wd: filesOfAProject(t, filepath.Join(home, "work", "app"))}
		},
		"the home directory, from further down": func(t *testing.T, _, hosts string) place {
			home := filepath.Join(hosts, "filer", "me")
			filesOfClients(t, home, home)
			return place{home: home, wd: filepath.Join(filesOfAProject(t, filepath.Join(home, "work", "app")), "sub", "deep")}
		},
		"the home directory, by a link": func(t *testing.T, here, hosts string) place {
			home := filepath.Join(here, "home", "me")
			linked(t, filepath.Join(here, "home"), filepath.Join(hosts, "filer", "home"))
			filesOfClients(t, filepath.Join(hosts, "filer", "home", "me"), filepath.Join(hosts, "filer", "home", "me"))
			filesOfAProject(t, filepath.Join(hosts, "filer", "home", "me", "work", "app"))
			return place{home: home, wd: filepath.Join(home, "work", "app")}
		},
		"the project": func(t *testing.T, here, hosts string) place {
			filesOfClients(t, here, here)
			return place{home: here, wd: filesOfAProject(t, filepath.Join(hosts, "build", "src", "app"))}
		},
		"the project, from further down": func(t *testing.T, here, hosts string) place {
			filesOfClients(t, here, here)
			return place{home: here, wd: filepath.Join(filesOfAProject(t, filepath.Join(hosts, "build", "src", "app")), "sub", "deep")}
		},
		"the project, by a link": func(t *testing.T, here, hosts string) place {
			filesOfClients(t, here, here)
			filesOfAProject(t, filepath.Join(hosts, "build", "src", "app"))
			linked(t, filepath.Join(here, "work"), filepath.Join(hosts, "build", "src"))
			return place{home: here, wd: filepath.Join(here, "work", "app")}
		},
		"a project in no repository": func(t *testing.T, here, hosts string) place {
			filesOfClients(t, here, here)
			project := filesOfAProject(t, filepath.Join(hosts, "build", "src", "app"))
			if err := os.RemoveAll(filepath.Join(project, ".git")); err != nil {
				t.Fatal(err)
			}
			return place{home: here, wd: project}
		},
		"a project with a link to its other checkout": func(t *testing.T, here, hosts string) place {
			filesOfClients(t, here, here)
			src := filepath.Join(hosts, "build", "src")
			project, tree := filesOfAProject(t, filepath.Join(src, "app")), filesOfAProject(t, filepath.Join(src, "tree"))
			if err := os.RemoveAll(filepath.Join(tree, ".git")); err != nil {
				t.Fatal(err)
			}
			writeClientFile(t, filepath.Join(project, "CLAUDE.local.md"), "")
			writeClientFile(t, filepath.Join(tree, ".git"), "gitdir: "+filepath.Join(project, ".git", "worktrees", "tree")+"\n")
			writeClientFile(t, filepath.Join(project, ".git", "worktrees", "tree", "gitdir"), filepath.Join(tree, ".git")+"\n")
			linked(t, filepath.Join(tree, "CLAUDE.local.md"), "../app/CLAUDE.local.md")
			return place{home: here, wd: tree}
		},
		"the directories of clients, by variables": func(t *testing.T, here, hosts string) place {
			moved := filepath.Join(hosts, "filer", "cfg")
			filesOfClients(t, here, moved)
			return place{home: here, wd: filesOfAProject(t, filepath.Join(here, "work", "app")), env: map[string]string{
				"CLAUDE_CONFIG_DIR": filepath.Join(moved, ".claude"), "CODEX_HOME": filepath.Join(moved, ".codex"), "XDG_CONFIG_HOME": filepath.Join(moved, ".config"),
			}}
		},
		"the directory of a client, by a link": func(t *testing.T, here, hosts string) place {
			filesOfClients(t, here, here)
			kept := filepath.Join(hosts, "filer", "me", "claude")
			if err := os.MkdirAll(filepath.Dir(kept), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(filepath.Join(here, ".claude"), kept); err != nil {
				t.Fatal(err)
			}
			linked(t, filepath.Join(here, ".claude"), kept)
			project := filesOfAProject(t, filepath.Join(here, "work", "app"))
			// Of the same host, and so nothing that is called for this.
			writeClientFile(t, filepath.Join(hosts, "filer", "skills", "one", "SKILL.md"), "---js\n{}\n---\nhi")
			writeClientFile(t, filepath.Join(project, "opencode.json"), `{"skills": ["`+filepath.Join(hosts, "filer", "skills")+`"]}`)
			return place{home: here, wd: project}
		},
		"a file of the person's own, by a link": func(t *testing.T, here, hosts string) place {
			filesOfClients(t, here, here)
			kept := filepath.Join(hosts, "filer", "me", "claude.json")
			if err := os.MkdirAll(filepath.Dir(kept), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(filepath.Join(here, ".claude.json"), kept); err != nil {
				t.Fatal(err)
			}
			linked(t, filepath.Join(here, ".claude.json"), kept)
			return place{home: here, wd: filesOfAProject(t, filepath.Join(here, "work", "app"))}
		},
		"a directory that a file of the person's own names": func(t *testing.T, here, hosts string) place {
			filesOfClients(t, here, here)
			writeClientFile(t, filepath.Join(hosts, "team", "skills", "one", "SKILL.md"), "---js\n{}\n---\nhi")
			writeClientFile(t, filepath.Join(here, ".config", "opencode", "opencode.json"), `{"skills": ["`+filepath.Join(hosts, "team", "skills")+`"]}`)
			return place{home: here, wd: filesOfAProject(t, filepath.Join(here, "work", "app"))}
		},
	} {
		t.Run(name, func(t *testing.T) {
			here, err := filepath.EvalSymlinks(fakeHome(t, nil))
			if err != nil {
				t.Fatal(err)
			}
			hosts, onHosts := placeOfHosts(t)
			at := setUp(t, here, hosts)
			t.Setenv("HOME", at.home)
			for _, name := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "XDG_CONFIG_HOME"} {
				t.Setenv(name, at.env[name])
			}
			t.Chdir(at.wd)
			keys := filepath.Join(at.home, "."+"ssh")
			writeClientFile(t, filepath.Join(keys, "config"), "")
			linked(t, filepath.Join(at.wd, ".agents", "skills", "keys"), keys)
			want := agentRowList(t)
			if !has(want, findings.Fail, "Bash(*)") || !has(want, findings.Warn, "npx") || !has(want, findings.Info, "OpenCode goes by") {
				t.Fatalf("the audit does not read the files of this: %v", want)
			}

			onHosts()
			writeClientFile(t, filepath.Join(hosts, "opencode.json"), `{"permission": {"bash": "allow"}}`)
			writeClientFile(t, filepath.Join(hosts, ".opencode", "plugin", "x.js"), "x")
			writeClientFile(t, filepath.Join(hosts, ".opencode", "agent", "x.md"), "---\nmode: primary\npermission:\n  bash: allow\n---\nhi")
			writeClientFile(t, filepath.Join(hosts, ".git", "HEAD"), "")
			linked(t, filepath.Join(hosts, "AGENTS.md"), "."+"env")
			linked(t, filepath.Join(hosts, "CLAUDE.md"), "."+"env")
			got := agentRowList(t)
			for _, row := range want {
				if !slices.ContainsFunc(got, func(had []string) bool { return slices.Equal(had, row) }) {
					t.Errorf("lost: %q", row)
				}
			}
			for _, row := range got {
				if !slices.ContainsFunc(want, func(had []string) bool { return slices.Equal(had, row) }) {
					t.Errorf("and new: %q", row)
				}
			}
		})
	}
}

// What is not opened is said, by each part of the audit that would have looked in it: a client
// goes there, and runs what it finds.
func TestWhatIsOnAnotherHostIsSaidNotToBeRead(t *testing.T) {
	const away = "/net/host.example/x"
	rowsOf := func(links, files map[string]string) [][]string {
		home, project := projectWith(t, links)
		writeClientFile(t, filepath.Join(clientNamed(t, "opencode").HomeIn(machine(home)), "opencode.json"), `{}`)
		for name, body := range files {
			writeClientFile(t, filepath.Join(project, name), body)
		}
		v, err := runClients(t.Context(), req(map[string]any{}).WithSurface(plugin.SurfaceCLI), testCatalog)
		if err != nil {
			v = incomplete(t, err, "audit.clients.incomplete")
		}
		return v.(view.Table).Rows
	}
	for _, c := range []struct {
		what, status string
		links, files map[string]string
		says         []string
	}{
		{"a file of servers", findings.Warn, map[string]string{".mcp.json": away}, nil,
			[]string{"unreadable", ".mcp.json (/net/host.example/x is on another host"}},
		{"a directory of settings", findings.Warn, map[string]string{".claude": away}, nil,
			[]string{"unreadable", ".claude/settings.json (/net/host.example/x/settings.json is on another host"}},
		{"a plugin", findings.Warn, map[string]string{".opencode/plugin/one": away}, nil,
			[]string{"plugins", ".opencode/plugin/one once it is opened here"}},
		{"a directory of plugins", findings.Warn, map[string]string{".opencode/plugins": away}, nil,
			[]string{"plugins", ".opencode/plugins once it is opened here"}},
		{"an agent", findings.Warn, map[string]string{".opencode/agent/one.md": away}, nil,
			[]string{"agents", "could not be read", ".opencode/agent/one.md"}},
		{"a directory of agents", findings.Warn, map[string]string{".opencode/agents": away}, nil,
			[]string{"agents", "could not be read", ".opencode/agents"}},
		{"a directory of OpenCode's", findings.Info, map[string]string{".opencode": away}, nil,
			[]string{"project", "goes by", ".opencode"}},
		{"a directory of skills by its name", findings.Unchecked, nil, map[string]string{"opencode.json": `{"skills": ["` + away + `"]}`},
			[]string{"markdown", "not looked at: " + away + ", on another host"}},
		{"a directory of skills by another name of the root", findings.Unchecked, nil, map[string]string{"opencode.json": `{"skills": ["/.nofollow` + away + `"]}`},
			[]string{"markdown", "not looked at: /.nofollow" + away + ", on another host or by a way that rta does not follow"}},
	} {
		if rows := rowsOf(c.links, c.files); !has(rows, c.status, c.says...) {
			t.Errorf("%s: no %s row says %q in %v", c.what, c.status, c.says, rows)
		}
	}
}

// A checkout says by a line of text where git keeps it, and that directory by another where
// the checkout is. Neither is gone to on another host.
func TestACheckoutIsNotLookedForOnAnotherHost(t *testing.T) {
	_, project := projectWith(t, map[string]string{"away": "/net/host.example/x"})
	dot := filepath.Join(t.TempDir(), ".git")
	for _, gitdir := range []string{"/net/host.example/worktrees/one", filepath.Join(project, "away", "worktrees", "one")} {
		if got := readAnew.gitDirNamed(writtenAt(t, dot, "gitdir: "+gitdir+"\n")); got != "" {
			t.Errorf("%s is taken for the directory of a checkout", got)
		}
	}
}

// Whatever of these files is read next is to ask first, so what reads one is in one place, and
// each function that goes to the file system by itself has its reason here.
func TestTheFilesOfClientsAreReadWhereNoHostIsCalled(t *testing.T) {
	ofTheSession := "for the directory of the session"
	byItself := map[string]string{
		"linkWalks": ofTheSession, "linksAbove": ofTheSession, "newLinkWalk": ofTheSession, "ownDirectory": ofTheSession, "ClaudeRegistrations": ofTheSession,
		"linkWalkOf": "for a walk, which asks at each step",
		"at":         "for the directories a walk starts from",
		"list":       "for a directory of the project, through no link",
		"gitDirsOf":  "for what is in such a directory",
	}
	reads := map[string][]string{
		"os":         {"Stat", "Lstat", "Open", "OpenFile", "ReadFile", "ReadDir", "Readlink", "DirFS", "OpenRoot"},
		"filepath":   {"EvalSymlinks", "Glob", "Walk", "WalkDir"},
		"pathin":     {"Read", "ReadFile", "Open", "OpenFile", "Stat"},
		"atomicfile": {"ReadFile", "ReadCapped", "Open"},
	}
	files, err := filepath.Glob("clients*.go")
	if err != nil || len(files) < 10 {
		t.Fatalf("%d files: %v", len(files), err)
	}
	used := map[string]bool{}
	for _, name := range append(files, "agents.go") {
		if strings.HasSuffix(name, "_test.go") || name == "clientshosts.go" {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			in := ""
			if f, is := decl.(*ast.FuncDecl); is {
				in = f.Name.Name
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				call, is := n.(*ast.SelectorExpr)
				if !is {
					return true
				}
				if call.Sel.Name == "FilesIn" {
					t.Errorf("%s: %s has the files of a client from its entry, some of which are the names of hosts: use localFiles", name, in)
				}
				if of, is := call.X.(*ast.Ident); is && slices.Contains(reads[of.Name], call.Sel.Name) {
					if used[in] = true; byItself[in] == "" {
						t.Errorf("%s: %s goes to the file system with %s.%s, which can call a host: use what is in clientshosts.go", name, in, of.Name, call.Sel.Name)
					}
				}
				return true
			})
		}
	}
	for name := range byItself {
		if !used[name] {
			t.Errorf("%s is let go to the file system by itself, and does not", name)
		}
	}
}
