package aicli

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Where each client keeps what it signed in with, under a home directory no variable moves
// anything out of. One that is dropped from an entry is a credential nothing else in rta
// takes for one.
func TestWhereAClientKeepsItsSignIn(t *testing.T) {
	want := map[string]string{
		"claude":   ".claude/.credentials.json .config/anthropic/credentials",
		"copilot":  ".copilot/config.json .copilot/mcp-oauth-config .copilot/mcp-secrets .copilot/providers.json",
		"codex":    ".codex/auth.json .codex/.credentials.json",
		"gemini":   ".gemini/oauth_creds.json .gemini/gemini-credentials.json .gemini/mcp-oauth-tokens.json .gemini/a2a-oauth-tokens.json",
		"opencode": ".local/share/opencode/auth.json .local/share/opencode/mcp-auth.json .local/share/opencode/opencode.db .local/share/opencode/opencode-*.db",
		"grok":     ".grok/auth.json .grok/mcp_credentials.json",
	}
	all := SignIns(Env{Home: "/home/ada"})
	for _, c := range Clients() {
		var at []string
		for _, f := range c.SignIn {
			if named := c.PathIn(Env{Home: "/home/ada"}, "", f); f.Env == "" {
				at = append(at, named)
			} else if named != "" {
				t.Errorf("%s says %s with nothing in it", f.Env, named)
			}
			if in := at[len(at)-1] + DatabaseLog; f.Database != slices.Contains(all, in) && f.Env == "" {
				t.Errorf("%s is a database %t, and what is beside one is among them %t", at[len(at)-1], f.Database, !f.Database)
			}
		}
		var wanted []string
		for _, name := range strings.Fields(want[c.Name]) {
			wanted = append(wanted, path.Join("/home/ada", name))
		}
		if !slices.Equal(at, wanted) {
			t.Errorf("%s keeps its sign-in in %v, want %v", c.Name, at, wanted)
		}
		for _, file := range at {
			if !slices.Contains(all, file) {
				t.Errorf("%s is left out of what the clients keep: %v", file, all)
			}
		}
	}
	if got := SignIns(Env{}); len(got) != 0 {
		t.Errorf("without a home directory the sign-ins are at %v", got)
	}
}

// A variable that moves a client's directory moves what it signs in with from then on, and
// what it signed in with before is still where it was.
func TestASignInThatMovedIsInBothPlaces(t *testing.T) {
	got := SignIns(Env{Home: "/home/ada", Getenv: func(name string) string {
		return map[string]string{"CODEX_HOME": "/work/codex", "XDG_DATA_HOME": "/work/data", "CLAUDE_CONFIG_DIR": "/work/claude"}[name]
	}})
	for _, at := range []string{"/work/codex/auth.json", "/home/ada/.codex/auth.json", "/work/data/opencode/auth.json", "/work/claude/.credentials.json",
		"/home/ada/.config/anthropic/credentials"} {
		if !slices.Contains(got, at) {
			t.Errorf("%s is not among %v", at, got)
		}
	}
	for i, at := range got {
		if slices.Contains(got[:i], at) || strings.HasPrefix(at, "/work/claude/.config") {
			t.Errorf("%s is there twice, or was never moved: %v", at, got)
		}
	}
}

// The system takes a `..` after a link for the directory above where the link leads, and a
// client that cleans the path first for the one above the link.
func TestASignInBehindAPathThatGoesBackUpIsWhereItIsOpened(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "disk", "now"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "disk", "now"), filepath.Join(root, "now")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	for _, at := range []struct{ name, set, file string }{
		{"CODEX_HOME", root + "/now/../f", "f/auth.json"},
		{"CODEX_HOME", root + "//now/..//./f/", "f/auth.json"},
		{"CODEX_HOME", "now/../f", "f/auth.json"},
		{"CODEX_HOME", root + "/now/..", "auth.json"},
		{"XDG_DATA_HOME", root + "/now/../data", "data/opencode/auth.json"},
		{"OPENCODE_DB", root + "/now/../own.db", "own.db-wal"},
	} {
		vars := map[string]string{at.name: at.set}
		got := SignIns(Env{Home: "/home/ada", Getenv: func(name string) string { return vars[name] }})
		for _, want := range []string{filepath.Join(root, at.file), filepath.Join(root, "disk", at.file)} {
			if !slices.Contains(got, want) {
				t.Errorf("%s=%s: %s is not among %v", at.name, at.set, want, got)
			}
		}
		written := at.set
		if !filepath.IsAbs(written) {
			written = root + "/" + written
		}
		if up := GoingBackUp(Env{Getenv: func(name string) string { return vars[name] }}); !slices.Equal(up, []string{written}) {
			t.Errorf("%s=%s: what goes back up is %v", at.name, at.set, up)
		}
	}
	vars := map[string]string{"XDG_DATA_HOME": root + "/now/../data", "OPENCODE_DB": "../now/../own.db"}
	both := []string{root + "/now/../data", root + "/disk/data/opencode/../now/../own.db"}
	if up := GoingBackUp(Env{Getenv: func(name string) string { return vars[name] }}); !slices.Equal(up, both) {
		t.Errorf("a database that is in a folder that goes back up: %v, want %v", up, both)
	}
	if up := GoingBackUp(Env{Home: "/home/ada", Getenv: func(string) string { return "/work/..data/x..y" }}); len(up) != 0 {
		t.Errorf("%v goes back up", up)
	}
	vars = map[string]string{"XDG_DATA_HOME": root, "OPENCODE_DB": "../now/../own.db"}
	got := SignIns(Env{Home: "/home/ada", Getenv: func(name string) string { return vars[name] }})
	if want := filepath.Join(root, "disk", "own.db"); slices.Contains(got, want) {
		t.Errorf("with no data folder there for the system to go up from, %s is among %v", want, got)
	}
	if err := os.Mkdir(filepath.Join(root, "opencode"), 0o700); err != nil {
		t.Fatal(err)
	}
	got = SignIns(Env{Home: "/home/ada", Getenv: func(name string) string { return vars[name] }})
	if want := filepath.Join(root, "disk", "own.db"); !slices.Contains(got, want) {
		t.Errorf("%s is not among %v", want, got)
	}
}

// The database that OpenCode's variable names is read from its data folder and not from where
// rta runs, as its source has it, and what was last written to it is beside it.
func TestTheDatabaseThatAVariableNamesIsASignIn(t *testing.T) {
	for set, want := range map[string]string{
		"/work/own.db":   "/work/own.db",
		"../own/own.db":  "/work/data/own/own.db",
		"own.db":         "/work/data/opencode/own.db",
		"./a//b/../c.db": "/work/data/opencode/a/c.db",
		"":               "",
		":memory:":       "",
		// A directory is no database, and all of it would be kept from every plugin.
		t.TempDir(): "",
	} {
		vars := map[string]string{"XDG_DATA_HOME": "/work/data", "OPENCODE_DB": set}
		with := SignIns(Env{Home: "/home/ada", Getenv: func(name string) string { return vars[name] }})
		delete(vars, "OPENCODE_DB")
		without := SignIns(Env{Home: "/home/ada", Getenv: func(name string) string { return vars[name] }})
		more := slices.DeleteFunc(slices.Clone(with), func(at string) bool { return slices.Contains(without, at) })
		var wanted []string
		if want != "" {
			wanted = []string{want, want + "-wal"}
		}
		if !slices.Equal(more, wanted) || len(with) != len(without)+len(wanted) {
			t.Errorf("OPENCODE_DB=%s adds %v, want %v and nothing left out", set, more, wanted)
		}
	}
	if got := SignIns(Env{Getenv: func(string) string { return "own.db" }}); slices.Contains(got, "own.db") {
		t.Errorf("a name with no data folder to be in is at %v", got)
	}
}

// A sign-in with a * in its last name is each file of its directory that is called so, and
// nothing else stands for something other than itself.
func TestWhatASignInHolds(t *testing.T) {
	for _, c := range []struct {
		file, at string
		want     bool
	}{
		{"/d/auth.json", "/d/auth.json", true},
		{"/d/keys", "/d/keys/one", true},
		{"/d/auth.json", "/d/auth.jsonl", false},
		{"/d/o-*.db", "/d/o-next.db", true},
		{"/d/o-*.db", "/d/o-.db", true},
		{"/d/o-*.db", "/d/o-*.db", true},
		{"/d/o-*.db", "/d/o-next.db/x", true},
		{"/d/o-*.db", "/d/o.db", false},
		{"/d/o-*.db", "/d/o-next.db-shm", false},
		{"/d/o-*.db", "/d/in/o-next.db", false},
		{"/d/o-*.db", "/other/o-next.db", false},
		{"/d/*", "/other/o-next.db", false},
		{"/a*b/auth.json", "/axb/auth.json", false},
		{"/a*b/auth.json", "/a*b/auth.json", true},
		{"/a*b/o-*.db", "/axb/o-next.db", false},
		{"/d/[o]?" + `\` + "*.db", "/d/[o]?" + `\` + "next.db", true},
		{"/d/[o]?" + `\` + "*.db", "/d/oxnext.db", false},
	} {
		if got := Within(c.file, c.at); got != c.want {
			t.Errorf("%s holds %s: %t, want %t", c.file, c.at, got, c.want)
		}
	}
}
