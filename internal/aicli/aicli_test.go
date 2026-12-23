package aicli

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// machineIn is a machine whose home is a temporary directory, with the
// variables of env set and nothing on PATH.
func machineIn(t *testing.T, env map[string]string) Env {
	t.Helper()
	return Env{Home: t.TempDir(), Getenv: func(name string) string { return env[name] }}
}

func TestAClientsDirectoryIsWhereItsVariablePutsIt(t *testing.T) {
	moved := 0
	for _, c := range Clients() {
		if c.HomeDir == "" {
			if c.HomeEnv != "" || c.MacHomeDir != "" || len(c.Configs) > 0 || len(c.Signs) > 0 {
				t.Errorf("%s has no directory and says something of one: %+v", c.Name, c)
			}
			continue
		}
		env := machineIn(t, nil)
		dir := c.HomeDir
		if runtime.GOOS == "darwin" && c.MacHomeDir != "" {
			dir = c.MacHomeDir
		}
		if got, want := c.HomeIn(env), filepath.Join(env.Home, dir); got != want {
			t.Errorf("%s keeps its files in %s, want %s", c.Name, got, want)
		}
		if got := c.HomeIn(Env{}); got != "" {
			t.Errorf("%s keeps its files in %s on a machine with no home directory", c.Name, got)
		}
		if c.HomeEnv == "" {
			continue
		}
		moved++
		there := t.TempDir()
		if got := c.HomeIn(machineIn(t, map[string]string{c.HomeEnv: there})); got != there {
			t.Errorf("%s with %s set keeps its files in %s, want %s", c.Name, c.HomeEnv, got, there)
		}
		if got := c.HomeIn(Env{Getenv: func(string) string { return there }}); got != there {
			t.Errorf("%s with %s set and no home directory keeps its files in %q, want %s", c.Name, c.HomeEnv, got, there)
		}
		wd := t.TempDir()
		t.Chdir(wd)
		if got, want := c.HomeIn(machineIn(t, map[string]string{c.HomeEnv: "elsewhere"})), filepath.Join(wd, "elsewhere"); got != want {
			t.Errorf("%s with %s a relative path keeps its files in %s, want it read from where rta runs, %s",
				c.Name, c.HomeEnv, got, want)
		}
	}
	if moved < 3 {
		t.Errorf("%d clients have a variable, want at least Claude Code, Codex and Copilot CLI", moved)
	}
}

func TestAConfigIsReadWhereItIsPlaced(t *testing.T) {
	c := &Client{HomeDir: ".thing", HomeEnv: "THING_HOME"}
	const project = "/work/here"
	still, there := machineIn(t, nil), t.TempDir()
	moved := machineIn(t, map[string]string{"THING_HOME": there})
	nowhere := machineIn(t, nil)
	nowhere.Home = ""
	for _, tc := range []struct {
		what  string
		env   Env
		place Place
		want  string
	}{
		{"in its directory", still, InHome, filepath.Join(still.Home, ".thing", "f.json")},
		{"in its directory, moved", moved, InHome, filepath.Join(there, "f.json")},
		{"beside its directory", still, BesideHome, filepath.Join(still.Home, "f.json")},
		{"beside its directory, moved", moved, BesideHome, filepath.Join(there, "f.json")},
		{"in a project", still, InProject, filepath.Join(project, "f.json")},
		{"in a project, its directory moved", moved, InProject, filepath.Join(project, "f.json")},
		{"in its directory, with no home directory", nowhere, InHome, ""},
		{"beside its directory, with no home directory", nowhere, BesideHome, ""},
		{"in a project, with no home directory", nowhere, InProject, filepath.Join(project, "f.json")},
	} {
		if got := c.PathIn(tc.env, project, Config{Path: "f.json", Place: tc.place}); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.what, got, tc.want)
		}
	}
}

// A client that follows the XDG variables is moved by them, and by its own variable
// before them, and keeps what it writes in a place of its own.
func TestADirectoryIsMovedByTheVariableOfWhatItIsIn(t *testing.T) {
	c := &Client{HomeDir: ".config/thing", HomeEnv: "THING_DIR", HomeBase: "XDG_CONFIG_HOME",
		DataDir: ".local/share/thing", DataBase: "XDG_DATA_HOME"}
	config, data, own := t.TempDir(), t.TempDir(), t.TempDir()
	still := machineIn(t, nil)
	for _, tc := range []struct {
		what       string
		env        Env
		home, data string
	}{
		{"nothing set", still, filepath.Join(still.Home, ".config", "thing"), filepath.Join(still.Home, ".local", "share", "thing")},
		{"the variables of what they are in", machineIn(t, map[string]string{"XDG_CONFIG_HOME": config, "XDG_DATA_HOME": data}),
			filepath.Join(config, "thing"), filepath.Join(data, "thing")},
		{"its own variable too", machineIn(t, map[string]string{"THING_DIR": own, "XDG_CONFIG_HOME": config, "XDG_DATA_HOME": data}),
			own, filepath.Join(data, "thing")},
		{"no home directory", Env{}, "", ""},
	} {
		if got := c.HomeIn(tc.env); got != tc.home {
			t.Errorf("%s: its files are in %q, want %q", tc.what, got, tc.home)
		}
		if got := c.DataIn(tc.env); got != tc.data {
			t.Errorf("%s: it writes in %q, want %q", tc.what, got, tc.data)
		}
	}
	if got := (&Client{HomeDir: ".thing"}).DataIn(still); got != "" {
		t.Errorf("a client with one directory writes in %q", got)
	}

	if c.Found(still) {
		t.Error("found on a machine with nothing of it")
	}
	if err := os.MkdirAll(c.DataIn(still), 0o755); err != nil {
		t.Fatal(err)
	}
	if !c.Found(still) {
		t.Error("not found where it has run and has no configuration")
	}
}

// Every directory's files come before those of the next one down, and one a variable
// names is there only when the variable is set.
func TestTheFilesOfASessionAreInTheOrderTheClientLayersThem(t *testing.T) {
	c := &Client{HomeDir: ".config/thing", Configs: []Config{
		{Path: "a.json"}, {Path: "b.json"}, {Env: "THING_FILE"},
		{Path: "a.json", Place: InProject, Above: true}, {Path: "b.json", Place: InProject, Above: true},
		{Path: ".thing/a.json", Place: InProject, Above: true},
		{Path: "one.json", Place: InProject},
	}}
	at := func(env Env, dir string) []string {
		var out []string
		for _, f := range c.FilesIn(env, dir) {
			out = append(out, f.At)
		}
		return out
	}
	same := func(what string, got, want []string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s:\n%q\nwant\n%q", what, got, want)
		}
	}
	env := machineIn(t, map[string]string{"THING_FILE": "/srv/thing.json"})
	home := filepath.Join(env.Home, ".config", "thing")
	same("in a project", at(env, "/work/here"), []string{filepath.Join(home, "a.json"), filepath.Join(home, "b.json"), "/srv/thing.json",
		"/a.json", "/b.json", "/work/a.json", "/work/b.json", "/work/here/a.json", "/work/here/b.json",
		"/.thing/a.json", "/work/.thing/a.json", "/work/here/.thing/a.json", "/work/here/one.json"})
	env.Getenv = nil
	same("in no directory", at(env, ""), []string{filepath.Join(home, "a.json"), filepath.Join(home, "b.json")})
	for _, f := range c.FilesIn(env, home) {
		if f.At == filepath.Join(home, "a.json") && f.Place != InHome {
			t.Error("the user's own file is a project's, seen from its directory")
		}
	}
	if n := len(at(env, home)); n != len(slices.Compact(slices.Sorted(slices.Values(at(env, home))))) {
		t.Errorf("a file is there twice: %q", at(env, home))
	}
}

// A directory two clients keep says nothing of either by itself.
func TestAClientIsFoundByItsCommandItsDirectoryOrItsSigns(t *testing.T) {
	plain, signed := &Client{Bin: "thing", HomeDir: ".thing"}, &Client{Bin: "thing", HomeDir: ".thing", Signs: []string{"a", "b"}}
	env := machineIn(t, nil)
	if plain.Found(env) || signed.Found(env) {
		t.Error("found on a machine with nothing of it")
	}
	onPath := env
	onPath.LookPath = func(name string) (string, error) { return "/bin/" + name, nil }
	if !plain.Found(onPath) || !signed.Found(onPath) {
		t.Error("not found, with its command on PATH")
	}
	if err := os.MkdirAll(filepath.Join(env.Home, ".thing"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !plain.Found(env) {
		t.Error("not found, with its directory there")
	}
	if signed.Found(env) {
		t.Error("found by a directory another client keeps, with none of its signs in it")
	}
	if err := os.MkdirAll(filepath.Join(env.Home, ".thing", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !signed.Found(env) {
		t.Error("not found, with one of its signs there")
	}
}

// A path is written from ~ when it is under the home directory, and whole when
// it is not: "~/../other" is no path a person can use.
func TestAPathIsShownFromTheHomeItIsUnder(t *testing.T) {
	home := filepath.Join(string(filepath.Separator), "home", "me")
	for _, tc := range []struct{ home, path, want string }{
		{home, filepath.Join(home, ".thing", "f"), "~/.thing/f"},
		{home, home, "~"},
		{home, home + "-other/f", home + "-other/f"},
		{home, "/srv/f", "/srv/f"},
		{"", "/srv/f", "/srv/f"},
		{"", "f", "f"},
	} {
		if got := (Env{Home: tc.home}).Shown(tc.path); got != tc.want {
			t.Errorf("with the home %q, %s is shown as %s, want %s", tc.home, tc.path, got, tc.want)
		}
	}
}
