package app

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// described is everything a command says of itself and everything it takes, so
// that two trees can be held to have the same one.
func described(cmd *cobra.Command) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\nuse %q\nshort %q\nlong %q\nexample %q\naliases %q\ngroup %q\nhidden %t\nannotations %v\n",
		cmd.CommandPath(), cmd.Use, cmd.Short, cmd.Long, cmd.Example, cmd.Aliases, cmd.GroupID, cmd.Hidden, cmd.Annotations)
	cmd.InheritedFlags()
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		_, completed := cmd.GetFlagCompletionFunc(f.Name)
		fmt.Fprintf(&b, "flag %s %s %q %q %s hidden %t %v completed %t\n",
			f.Name, f.Shorthand, f.Usage, f.DefValue, f.Value.Type(), f.Hidden, f.Annotations, completed)
	})
	return b.String()
}

// everyDescription is described of cmd and all under it.
func everyDescription(cmd *cobra.Command) string {
	said := described(cmd)
	for _, sub := range cmd.Commands() {
		said += everyDescription(sub)
	}
	return said
}

func commandNamed(t *testing.T, root *cobra.Command, words []string) *cobra.Command {
	t.Helper()
	cmd, rest, err := root.Find(words)
	if err != nil || len(rest) > 0 {
		t.Fatalf("`%s` is no command: %v", strings.Join(words, " "), err)
	}
	return cmd
}

// A line that names a capability is answered over the commands of that
// capability's plugin alone, and each of those is the one the whole tree has: a
// pass over the tree that decided something of a command by what else is there
// would answer the same line in two ways.
func TestTheCommandsOfALineAreTheOnesOfTheWholeTree(t *testing.T) {
	full, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	refusing, _ := partly(t)
	for _, reg := range []*registry.Registry{full, refusing} {
		whole := NewRoot(reg, "test")
		for _, c := range reg.Capabilities() {
			words := c.Words()
			root := NewRoot(reg, "test", ForLine(append(slices.Clone(words), "anything")))
			if got, want := described(root), described(whole); got != want {
				t.Fatalf("the root of `%s` is\n%s\nwant\n%s", strings.Join(words, " "), got, want)
			}
			got := everyDescription(commandNamed(t, root, words[:1]))
			want := everyDescription(commandNamed(t, whole, words[:1]))
			if got != want {
				t.Fatalf("the commands of `%s` are\n%s\nwant\n%s", strings.Join(words, " "), got, want)
			}
		}
	}
}

// answerOver answers a line over root with what cmd would have been run with, in place
// of running it.
func answerOver(t *testing.T, root *cobra.Command, words, line []string, unread error) string {
	t.Helper()
	cmd := commandNamed(t, root, words)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		fmt.Fprintf(cmd.OutOrStdout(), "ran %s with %q\n", cmd.CommandPath(), args)
		cmd.Flags().Visit(func(f *pflag.Flag) { fmt.Fprintf(cmd.OutOrStdout(), "  %s is %s\n", f.Name, f.Value) })
		return nil
	}
	var stdout, stderr bytes.Buffer
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetArgs(line)
	err := Execute(context.Background(), root, "test", "", unread)
	return fmt.Sprintf("%s---\n%s---\n%v, exit %d", &stdout, &stderr, err, ExitCode(err))
}

// What a line is answered with is the same whichever tree it is answered over,
// the refusals and the help that name other commands included.
func TestALineIsAnsweredAsOverTheWholeTree(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	// One of each plugin, the first that names other commands in its own text where
	// there is one: its help is the answer that looks outside its plugin.
	chosen := map[string]plugin.Capability{}
	for _, c := range reg.Capabilities() {
		ns := plugin.Namespace(c.ID)
		if _, ok := chosen[ns]; !ok || capabilityRef.MatchString(c.Description) && !capabilityRef.MatchString(chosen[ns].Description) {
			chosen[ns] = c
		}
	}
	for _, c := range chosen {
		words := c.Words()
		for _, after := range [][]string{
			nil, {"--help"}, {"--help=true"}, {"-h"}, {"-yh"}, {"help"}, {"--bogus"}, {"-Z"}, {"--detail"},
			{"--yes", "--dry-run", "one"}, {"one", "two", "three", "four", "five", "six"}, {"list"},
			{"-o", "json"}, {"-o", "nope"}, {"-o", "sarif"}, {"-osarif"}, {"--output=sarif", "one"},
			{"--profile", "nowhere"}, {"--no-profile"}, {"--version"}, {"--", "--help"},
		} {
			line := append(slices.Clone(words), after...)
			got := answerOver(t, NewRoot(reg, "test", ForLine(line)), words, line, nil)
			want := answerOver(t, NewRoot(reg, "test"), words, line, nil)
			if got != want {
				t.Errorf("`rta %s` answers\n%s\nand over the whole tree\n%s", strings.Join(line, " "), got, want)
			}
		}
		// And over a config that does not parse, which the root and Execute speak of.
		for _, after := range [][]string{nil, {"--help"}, {"--bogus"}} {
			line := append(slices.Clone(words), after...)
			unread := view.Errorf("config.invalid", "parsing config.yaml: no")
			got := answerOver(t, NewRoot(reg, "test", ForLine(line)), words, line, unread)
			want := answerOver(t, NewRoot(reg, "test"), words, line, unread)
			if got != want || !strings.Contains(got, "running on the defaults") {
				t.Errorf("over a config that does not parse, `rta %s` answers\n%s\nand over the whole tree\n%s", strings.Join(line, " "), got, want)
			}
		}
	}
}

// Everything that is not one capability's command is about the tree, and has all
// of it: a group, whose refusals name what is under it and elsewhere, a word that
// is none, which is looked for everywhere, completion, and a line that begins with
// a flag, whose first word is not known without reading the flags.
func TestALineThatNamesNoCapabilityHasTheWholeTree(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	everything := len(NewRoot(reg, "test").Commands())
	for _, line := range []string{
		"", "--help", "--version", "help kv get", "kv", "kv --help", "kv nope", "kv ls", "nope", "nope get", "audit kube",
		"doctor", "explain kv.get", "mcp serve", "kv exec token -- true", "completion zsh", "__complete kv get ",
		"--yes kv get token", "-o json gen uuid", "kv.get token", "audit.kube rbac", "audit kube.rbac", "kv get --help", "gen uuid -yh",
		"gen uuid -o sarif",
	} {
		if n := len(NewRoot(reg, "test", ForLine(strings.Fields(line))).Commands()); n != everything {
			t.Errorf("`rta %s` is answered over %d commands, want all %d", line, n, everything)
		}
	}
	if n := len(NewRoot(reg, "test", ForLine([]string{"gen", "uuid"})).Commands()); n >= everything {
		t.Errorf("`rta gen uuid` is answered over all %d commands", n)
	}
}
