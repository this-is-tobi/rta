package aicli

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The order is what says which of two entries a person has: the last file with a
// server's name in it has the whole of it.
func TestOpenCodesFilesAreInTheOrderItLayersThem(t *testing.T) {
	c := clientNamed(t, "opencode")
	at := func(env Env) string {
		var files []string
		for _, f := range c.FilesIn(env, "/work/here") {
			files = append(files, f.At)
		}
		return strings.Join(files, " ")
	}
	// The settings of its terminal come after all of them, and nothing is layered on those.
	project := strings.Join([]string{
		"/opencode.json", "/opencode.jsonc", "/work/opencode.json", "/work/opencode.jsonc", "/work/here/opencode.json", "/work/here/opencode.jsonc",
		"/.opencode/opencode.json", "/.opencode/opencode.jsonc", "/work/.opencode/opencode.json", "/work/.opencode/opencode.jsonc",
		"/work/here/.opencode/opencode.json", "/work/here/.opencode/opencode.jsonc",
	}, " ")
	still := machineIn(t, nil)
	own := filepath.Join(still.Home, ".config", "opencode")
	for _, tc := range []struct {
		env  Env
		want string
	}{
		{still, own + "/opencode.json " + own + "/opencode.jsonc " + project + " " + own + "/cli.json"},
		{machineIn(t, map[string]string{"XDG_CONFIG_HOME": "/cfg", "OPENCODE_CONFIG": "/srv/mine.json"}),
			"/cfg/opencode/opencode.json /cfg/opencode/opencode.jsonc /srv/mine.json " + project + " /cfg/opencode/cli.json"},
		{machineIn(t, map[string]string{"XDG_CONFIG_HOME": "/cfg", "OPENCODE_CONFIG_DIR": "/dir"}),
			"/dir/opencode.json /dir/opencode.jsonc " + project + " /dir/cli.json"},
	} {
		if got := at(tc.env); got != tc.want {
			t.Errorf("reads\n%s\nwant\n%s", got, tc.want)
		}
	}
	if got := c.DataIn(machineIn(t, map[string]string{"XDG_DATA_HOME": "/data"})); got != "/data/opencode" {
		t.Errorf("writes in %q", got)
	}
}

// It refuses an empty value, and says what it was given.
func TestOpenCodeIsNotHandedAValueItWouldRefuse(t *testing.T) {
	add := clientNamed(t, "opencode").MCP.Add
	for what, s := range map[string]Server{
		"an empty variable": {Command: "svc", Env: []string{"MODE=1", "EMPTY="}},
		"an empty header":   {URL: "https://x/mcp", Sent: []string{"X-Team: "}},
		// It asks no command for them, and called without them the server refuses it.
		"headers from a command": {URL: "https://x/mcp", Headers: "print them"},
	} {
		if got := add(ScopeUser, "svc", s); got != nil {
			t.Errorf("%s: %q", what, got)
		}
	}
	got := add(ScopeUser, "svc", Server{URL: "https://x/mcp", Sent: []string{"X-Team: a=b", "Authorization: Bearer {env:X}"}})
	want := []string{"mcp", "add", "svc", "--global", "--url", "https://x/mcp", "--header", "X-Team=a=b", "--header", "Authorization=Bearer {env:X}"}
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// What it has not is not made up from what the others have.
func TestOpenCodeReportsNothingToRta(t *testing.T) {
	if c := clientNamed(t, "opencode"); c.Hooks != nil || c.Plan != nil || c.NoHistory != "" {
		t.Errorf("a page would list it as one that reports: %+v", c)
	}
}

// What goes over every file and is not read is found by its place alone: one variable, a
// directory for the whole machine, and on macOS the first of two files a profile puts there.
func TestWhatGoesOverOpenCodesFilesIsFound(t *testing.T) {
	c := clientNamed(t, "opencode")
	env := machineIn(t, map[string]string{"OPENCODE_CONFIG_CONTENT": "{}"})
	env.Root, env.User = t.TempDir(), "ada"
	want := func(variable string, files ...string) {
		t.Helper()
		for i := range files {
			files[i] = filepath.Join(env.Root, files[i])
		}
		if v, found := c.UnreadIn(env); v != variable || !slices.Equal(found, files) {
			t.Errorf("found %q and %q, want %q and %q", v, found, variable, files)
		}
	}
	write := func(name string) {
		t.Helper()
		path := filepath.Join(env.Root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want("OPENCODE_CONFIG_CONTENT")
	env.Getenv = func(string) string { return "" }
	want("")

	dir := "/etc/opencode"
	if runtime.GOOS == "darwin" {
		dir = "/Library/Application Support/opencode"
	}
	if err := os.MkdirAll(filepath.Join(env.Root, dir), 0o755); err != nil {
		t.Fatal(err)
	}
	want("") // nothing is in it
	write(dir + "/agents/build.md")
	want("", dir)
	// One that cannot be looked in may hold anything. The superuser looks in all of them.
	if closed := filepath.Join(env.Root, dir); os.Geteuid() != 0 {
		if err := os.Chmod(closed, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(closed, 0o700) })
		want("", dir)
	}
	if runtime.GOOS != "darwin" {
		return
	}
	const all, hers = "/Library/Managed Preferences/ai.opencode.managed.plist", "/Library/Managed Preferences/ada/ai.opencode.managed.plist"
	write("/Library/Managed Preferences/bob/ai.opencode.managed.plist")
	want("", dir)
	write(all)
	want("", dir, all)
	write(hers)
	want("", dir, hers)
	env.User = ""
	want("", dir, all)
}
