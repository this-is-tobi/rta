package app

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// A few command lines can do with fewer plugins than every one installed, and
// every other loads them all. The word a completion is narrowed to is never one
// of rta's own: a file named rta-plugin-doctor must not make `rta doctor`, or a
// completion below it, read only itself.
func TestAFewCommandsLoadFewerPluginsThanAreInstalled(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	complete := cobra.ShellCompRequestCmd
	for line, want := range map[string]string{
		"":                  "all",
		"completion zsh":    "none",
		complete + " pg <>": "pg",
		cobra.ShellCompNoDescRequestCmd + " pg query <>": "pg",
		complete + " pg":         "all",
		complete + " doctor <>":  "all",
		complete + " plugin <>":  "all",
		complete + " kv <>":      "none",
		complete + " kv get <>":  "none",
		complete + " note --<>":  "none",
		complete + " grant <>":   "all",
		complete + " audit <>":   "all",
		complete + " -o json <>": "all",
		complete + " <> <>":      "all",
		"pg query":               "pg",
		"pg query --profile a b": "pg",
		"pg table list":          "pg",
		"pg":                     "all",
		"pg --help":              "all",
		"pg query -h":            "all",
		"pg audit -o sarif":      "all",
		"pg --profile a query":   "pg",
		"doctor":                 "all",
		"kv env api-token":       "none",
		"kv exec k -- tool":      "none",
		"kv headers h":           "none",
		"kv list":                "none",
		"kv set a --note b":      "none",
		"kv":                     "all",
		"kv lst":                 "all",
		"kv list --help":         "all",
		"kv list -o sarif":       "all",
		"-o json kv exec k":      "all",
		"-o json kv list":        "all",
		"time at now":            "none",
		"net hosts list":         "none",
		"net hosts":              "all",
		"grant list":             "all",
		"agent pending":          "all",
		"audit web a.example":    "all",
		"explain pg.query":       "all",
		"mcp serve":              "all",
		"--version":              "none",
		"-v":                     "none",
		"--version pg":           "all",
		"no-such <>":             "no-such",
		"<> query":               "all",
	} {
		var args []string
		for _, w := range strings.Fields(line) {
			args = append(args, strings.ReplaceAll(w, "<>", ""))
		}
		load, name := pluginsReached(reg, args)
		got := name
		switch {
		case !load:
			got = "none"
		case name == "":
			got = "all"
		}
		if got != want {
			t.Errorf("rta %s loads %s, want %s", line, got, want)
		}
	}
}
