package app

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// ownPaths are the flags and arguments of rta's own commands that take a path. A
// capability's say so by their type.
var ownPaths = map[string]bool{
	"rta mcp install --root":          true,
	"rta mcp serve --root":            true,
	"rta mcp serve --operators":       true,
	"rta mcp serve --token-file":      true,
	"rta plugin access add --path":    true,
	"rta plugin access rm --path":     false, // the paths named for the plugin, which rta knows
	"rta plugin new --dir":            true,
	"rta plugin new --rta-source":     true,
	"rta plugin manifest --platform":  true,
	"rta plugin manifest --checksums": true,
	"rta plugin manifest --index":     true,
	"rta hook rules check --read":     true,
	"rta plugin dev [0]":              true,
	"rta plugin index add [1]":        true,
}

func offersFiles(directive cobra.ShellCompDirective) bool {
	return directive&cobra.ShellCompDirectiveNoFileComp == 0
}

// defaultDirective is what cobra answers for a flag or an argument with no
// completion of its own.
func defaultDirective(cmd *cobra.Command) cobra.ShellCompDirective {
	for ; cmd != nil; cmd = cmd.Parent() {
		if d := cmd.CompletionOptions.DefaultShellCompDirective; d != nil {
			return *d
		}
	}
	return cobra.ShellCompDirectiveDefault
}

// File names after a flag say that it takes one, so they are offered after a flag or
// an argument that takes a path and after no other, on every command there is.
func TestFileNamesAreOfferedWhereAPathIsTakenAndNowhereElse(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	root := NewRoot(reg, "test")
	paths := map[string]bool{}
	for where, takes := range ownPaths {
		paths[where] = takes
	}
	most := map[string]int{}
	for _, c := range reg.Capabilities() {
		cmd, _, err := root.Find(strings.Split(c.ID, "."))
		if err != nil {
			t.Fatalf("%s: %v", c.ID, err)
		}
		at := 0
		for _, f := range c.Inputs {
			if f.Positional {
				paths[cmd.CommandPath()+argAt(at)] = f.Type == plugin.Path
				at++
			} else {
				paths[cmd.CommandPath()+" --"+f.Name] = f.Type == plugin.Path
			}
		}
		most[cmd.CommandPath()] = at
	}
	flags, offered := 0, 0
	check := func(where string, directive cobra.ShellCompDirective) {
		if offersFiles(directive) != paths[where] {
			t.Errorf("%s takes a path: %v, and is offered file names: %v", where, paths[where], offersFiles(directive))
		}
		if offersFiles(directive) {
			offered++
		}
		delete(paths, where)
	}
	for _, cmd := range everyCommand(root) {
		cmd.SetContext(t.Context())
		visit := func(f *pflag.Flag) {
			if f.NoOptDefVal != "" {
				return // a switch, which nothing follows
			}
			flags++
			directive := defaultDirective(cmd)
			if fn, ok := cmd.GetFlagCompletionFunc(f.Name); ok {
				_, directive = fn(cmd, nil, "")
			}
			check(cmd.CommandPath()+" --"+f.Name, directive)
		}
		cmd.LocalFlags().VisitAll(visit)
		if cmd.HasSubCommands() && cmd.ValidArgsFunction == nil {
			continue
		}
		for at := range max(most[cmd.CommandPath()], 2) {
			directive := defaultDirective(cmd)
			if cmd.ValidArgsFunction != nil {
				_, directive = cmd.ValidArgsFunction(cmd, make([]string, at), "")
			}
			check(cmd.CommandPath()+argAt(at), directive)
		}
	}
	if flags < 400 || offered < 20 {
		t.Errorf("%d flags walked, and files offered %d times: the walk no longer reaches the tree", flags, offered)
	}
	for where, takes := range paths {
		if takes {
			t.Errorf("%s is listed as taking a path, and no command has it", where)
		}
	}
}

func argAt(n int) string { return " [" + string(rune('0'+n)) + "]" }

// The same through the command a shell calls, for a flag every command inherits, one
// with no completion of its own and one that takes a path.
func TestTheShellIsToldWhetherToListFiles(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	for line, files := range map[string]bool{
		"sys ps --columns":        false,
		"lock add agent --ttl":    false,
		"kv nothing-of-the-kind":  false,
		"mcp serve --operators":   true,
		"fs hash":                 true,
		"http post x --data-file": true,
	} {
		out, _, err := runWith(t, reg, "", append(append([]string{"__complete"}, strings.Fields(line)...), "")...)
		if err != nil {
			t.Errorf("%s: %v", line, err)
		}
		if got := strings.Contains(out, "\n:0\n") || strings.HasPrefix(out, ":0\n"); got != files {
			t.Errorf("%s: file names offered: %v, want %v\n%s", line, got, files, out)
		}
	}
}
