package aicli

import (
	"path/filepath"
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
		{still, own + "/opencode.json " + own + "/opencode.jsonc " + project},
		{machineIn(t, map[string]string{"XDG_CONFIG_HOME": "/cfg", "OPENCODE_CONFIG": "/srv/mine.json"}),
			"/cfg/opencode/opencode.json /cfg/opencode/opencode.jsonc /srv/mine.json " + project},
		{machineIn(t, map[string]string{"XDG_CONFIG_HOME": "/cfg", "OPENCODE_CONFIG_DIR": "/dir"}),
			"/dir/opencode.json /dir/opencode.jsonc " + project},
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
