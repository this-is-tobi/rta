package pluginhost

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// signedInHome is a home directory of the test's own with no client moved out of it, and
// with rta's own state in it.
func signedInHome(t *testing.T) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range aicli.Clients() {
		for _, name := range []string{c.HomeEnv, c.HomeBase, c.DataBase} {
			if name != "" {
				t.Setenv(name, "")
			}
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("RTA_DATA_DIR", filepath.Join(home, ".local", "share", "rta"))
	t.Setenv("RTA_CONFIG", filepath.Join(home, ".config", "rta", "config.yaml"))
	t.Setenv("RTA_KV_IDENTITY", "")
	return home
}

// writeFile puts text in the file at the path that parts make, with the directories it is in.
func writeFile(t *testing.T, text string, parts ...string) string {
	t.Helper()
	file := filepath.Join(parts...)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// makeFolder makes the folder that parts are the path of.
func makeFolder(t *testing.T, parts ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(parts...), 0o700); err != nil {
		t.Fatal(err)
	}
}

// link makes a link at at, in a folder that is made for it.
func link(t *testing.T, to, at string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(to, at); err != nil {
		t.Fatal(err)
	}
}

// What an AI client is signed in with is kept from every plugin, where a variable of the
// client's puts it and where it is without: with the directory it is in pinned, whatever the
// plugin was given, and as what no plugin can be given and not as a location or rta's own.
func TestNoPluginReadsWhatAnAIClientSignedInWith(t *testing.T) {
	home := signedInHome(t)
	moved, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", filepath.Join(moved, "codex"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(moved, "data"))
	files := aicli.SignIns(aicli.HostEnv())
	for _, want := range []string{
		filepath.Join(home, ".claude", ".credentials.json"), filepath.Join(home, ".config", "anthropic", "credentials"),
		filepath.Join(home, ".codex", "auth.json"), filepath.Join(moved, "codex", "auth.json"),
		filepath.Join(home, ".local", "share", "opencode", "opencode.db"), filepath.Join(moved, "data", "opencode", "opencode.db"),
	} {
		if !slices.Contains(files, want) {
			t.Fatalf("%s is not among what the clients sign in with, so this test looks for nothing: %v", want, files)
		}
	}
	for label, granted := range map[string][]plugin.Need{"nothing": nil, "every location there is a need for": plugin.Needs()} {
		d, err := ResolveAllowing(granted, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			for _, form := range withTarget(f) {
				if !slices.Contains(d.NoSignIn, form) {
					t.Errorf("a plugin given %s may read and write %s", label, form)
				}
				if !slices.Contains(d.NoMove, filepath.Dir(form)) {
					t.Errorf("a plugin given %s may rename %s, and what is in it out of its rule", label, filepath.Dir(form))
				}
				if slices.Contains(d.NoAccess, form) || slices.Contains(d.NoRead, form) || slices.Contains(d.NoSignIn, filepath.Dir(form)) {
					t.Errorf("a plugin given %s is denied %s as something else, or what is beside it", label, form)
				}
			}
		}
	}
}

// A client's directory at a path that the profile has no spelling for is left out of it and
// said, as a file of rta's own is: it is where a variable puts it, and one quote in that
// stopped every plugin.
func TestASignInThatTheProfileCannotSpellStopsNoPlugin(t *testing.T) {
	home := signedInHome(t)
	quoted := filepath.Join(home, `the "work" box`)
	t.Setenv("CODEX_HOME", quoted)
	at := writeFile(t, "x", quoted, "auth.json")
	d, err := Resolve()
	if err != nil {
		t.Fatalf("the place of a client's sign-in stopped every plugin: %v", err)
	}
	if slices.Contains(d.NoSignIn, at) || !slices.Contains(d.Unnamed, at) {
		t.Errorf("%s: denied %v, reported %v; want it left out of the profile and reported", at, d.NoSignIn, d.Unnamed)
	}
	if !slices.Contains(d.NoSignIn, filepath.Join(home, ".codex", "auth.json")) {
		t.Error("where the client keeps it without the variable went with it")
	}
	// Strict spells nothing.
	d.Strict, d.Named = true, []string{quoted}
	if d.readable(at) || !d.readable(writeFile(t, "x", quoted, "config.toml")) {
		t.Error("under strict the sign-in is readable in a named directory, or what is beside it is not")
	}
}

// A sign-in is no path to name for a plugin, and a call can hand it none, even where a
// location it was given holds one. What holds one is named, and is read without it.
func TestASignInIsNothingToNameForAPlugin(t *testing.T) {
	home := signedInHome(t)
	codex := filepath.Join(home, ".codex")
	auth := writeFile(t, "x", codex, "auth.json")
	key := writeFile(t, "x", home, ".config", "anthropic", "credentials", "main.json")
	beside := writeFile(t, "x", codex, "config.toml")
	link := filepath.Join(home, "certs")
	if err := os.Symlink(filepath.Dir(key), link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{auth, key, filepath.Dir(key), link} {
		if _, verr := CheckPath(p); verr == nil || verr.Code != "plugin.access.path" || !strings.Contains(verr.Message, "signs in with") {
			t.Errorf("%s: %v, want it refused as what a client signs in with", p, verr)
		}
	}
	d, err := ResolveAllowing(nil, []string{codex, auth})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(d.Named, []string{codex}) {
		t.Errorf("the plugin is named %v, want %s alone", d.Named, codex)
	}
	d.Strict = true
	for _, given := range []DenySet{d, {Strict: true, Readable: []string{codex}, SignIns: d.SignIns}} {
		if given.readable(auth) {
			t.Error("a call may hand the plugin the sign-in in a directory it reads")
		}
		if !given.readable(beside) {
			t.Error("a call may not hand the plugin what is beside the sign-in in a directory it reads")
		}
		if !given.givenToNone(auth) || given.givenToNone(beside) {
			t.Error("the sign-in is not told from what is beside it")
		}
	}
}

// A process is handed back from the cache by its policy's hash, and strict keeps out of it
// a sign-in that no other list of the set has.
func TestTheSpecHashTracksASignIn(t *testing.T) {
	d := DenySet{Strict: true, Named: []string{"/work"}}
	with := d
	with.SignIns = []string{"/work/auth.json"}
	if specHash(d) == specHash(with) {
		t.Error("a sign-in left the process's hash as it was")
	}
	with = d
	with.NoSignIn = []string{"/work/opencode-*.db"}
	if specHash(d) == specHash(with) {
		t.Error("a sign-in that the profile denies left the process's hash as it was")
	}
	seen := map[string]string{}
	for what, one := range map[string]DenySet{"nothing": {}, "what is not written": {NoWrite: []string{"/work"}},
		"what is not made": {NoMake: []string{"/work"}}, "what is not moved": {NoMove: []string{"/work"}}} {
		if other, there := seen[specHash(one)]; there {
			t.Errorf("a set with %s has the hash of one with %s", what, other)
		}
		seen[specHash(one)] = what
	}
}

// A place that a variable says and that no path can have, being too long for one, is on no
// disk. It was written in the profile, which the system then takes none of, so that no plugin
// started.
func TestAPathThatIsTooLongForOneStopsNoPlugin(t *testing.T) {
	home := signedInHome(t)
	long := filepath.Join(home, strings.Repeat("deeper/", unix.PathMax/7))
	t.Setenv("CODEX_HOME", long)
	t.Setenv("KUBECONFIG", filepath.Join(long, "config"))
	d, err := Resolve()
	if err != nil {
		t.Fatalf("the place of a file stopped every plugin: %v", err)
	}
	for _, at := range []string{filepath.Join(long, "auth.json"), filepath.Join(long, "config")} {
		denied := slices.Contains(d.NoRead, at) || slices.Contains(d.NoSignIn, at)
		if denied || !slices.Contains(d.Unnamed, at) {
			t.Errorf("…/%s is in the profile %t and reported %t; want it left out and reported",
				filepath.Base(at), denied, slices.Contains(d.Unnamed, at))
		}
	}
	// Where rta's own state is, rta decides, and a launch that does not deny it is none.
	t.Setenv("RTA_DATA_DIR", long)
	if _, err := Resolve(); err == nil {
		t.Error("rta's own directory was left out of the profile")
	}
}

// OpenCode has a database for each channel it is built for, and one can be a link: each is
// denied by its name, and by where it leads with what is beside it there: what was last written
// to it, and what SQLite would take back into it.
func TestEveryDatabaseOfAClientIsASignIn(t *testing.T) {
	home := signedInHome(t)
	data := filepath.Join(home, ".local", "share", "opencode")
	kept := filepath.Join(home, "synced")
	next := writeFile(t, "x", data, "opencode-next.db")
	log := writeFile(t, "x", data, "log", "opencode.log")
	writeFile(t, "x", kept, "tokens")
	writeFile(t, "x", kept, "own")
	for link, to := range map[string]string{
		filepath.Join(data, "opencode-dev-2.db"): filepath.Join(kept, "tokens"),
		filepath.Join(data, "mine"):              filepath.Join(kept, "own"),
	} {
		if err := os.Symlink(to, link); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("OPENCODE_DB", "mine")
	d, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{next, next + "-wal", filepath.Join(data, "opencode-later.db"), filepath.Join(data, "opencode-later.db-wal"),
		filepath.Join(data, "opencode-later.db-journal"), next + "-journal", filepath.Join(data, "mine-journal"),
		filepath.Join(kept, "tokens"), filepath.Join(kept, "tokens-wal"), filepath.Join(kept, "tokens-journal"),
		filepath.Join(kept, "own"), filepath.Join(kept, "own-wal"), filepath.Join(kept, "own-journal")} {
		if !d.givenToNone(at) {
			t.Errorf("%s is given to a plugin that is given what holds it", at)
		}
		if !slices.ContainsFunc(d.NoSignIn, func(file string) bool { return aicli.Within(file, at) }) {
			t.Errorf("%s is not denied: %v", at, d.NoSignIn)
		}
	}
	if d.givenToNone(log) || d.givenToNone(filepath.Join(data, "opencode.json")) {
		t.Error("what is beside a database went with it")
	}
	if _, verr := CheckPath(next); verr == nil {
		t.Errorf("%s may be named for a plugin", next)
	}
	if _, verr := CheckPath(filepath.Dir(log)); verr != nil {
		t.Errorf("a directory beside the databases may not be named: %v", verr)
	}
}
