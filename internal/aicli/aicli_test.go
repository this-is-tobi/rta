package aicli

import (
	"os"
	"path/filepath"
	"runtime"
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
