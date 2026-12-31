package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/handover"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// `rta kv exec` and `rta kv headers` hand entries of the store to a program: in
// the environment of one rta becomes, or as the HTTP headers one asks for.
//
// Commands and not capabilities, so that neither is ever a tool over MCP: one runs
// a program, which no agent may ask rta to do, and the other's answer is a secret
// for a program and not for whoever reads the call. They sit under `kv`, where the
// secrets are and where the deny rules an AI client is given (`Bash(rta kv:*)`)
// already hold them.

// attachProgramCommands adds the two to `rta kv`.
func attachProgramCommands(group *cobra.Command, opts *globalOpts) {
	if group == nil {
		return
	}
	group.AddCommand(newKVExecCommand(opts), newKVHeadersCommand())
}

// program is what a command line ends as when rta is to become another program.
//
// It travels as an error, up to main, because of what has to be over by then: the
// command's own deferred calls, the plugins, whose processes would be left behind
// by an rta that is no longer there to stop them, and the signal handling.
type program struct {
	path      string
	args, env []string
}

func (p *program) Error() string { return "about to run " + p.path }

// execve is syscall.Exec, a var so a test can see what would be run.
var execve = syscall.Exec

// BecomeProgram turns this process into the program err asks for, and returns the
// status rta ends with where there is none, or it does not start. rta becomes the
// program rather than starting it, so no process stays behind holding the values, the
// program has the terminal, the signals and the parent it would have had without rta,
// and its exit code is its own.
//
// A ^C that came before that was meant for the program as well. Nothing after the store was
// opened looks for one, nor does the read of an exposed entry, so the program ran all the
// same, with the values in its environment.
func BecomeProgram(root *cobra.Command, err error, interrupts *Interrupts) (status int) {
	var next *program
	if !errors.As(err, &next) {
		return ExitCode(err)
	}
	if status, asked := interrupts.AskedToStop(); asked {
		return status
	}
	cause := execve(next.path, next.args, next.env)
	failed := view.Errorf("kv.exec.failed", "starting %s: %v", textclean.Record(next.path), cause)
	switch {
	case errors.Is(cause, syscall.ENOEXEC):
		failed = failed.WithHint("a script needs a first line that names its interpreter, such as `#!/bin/sh`")
	case errors.Is(cause, syscall.E2BIG):
		failed = failed.WithHint("a program's environment holds little: give a large value as a file, with `" +
			plugin.SurfaceCLI.Call("kv.get", plugin.Arg{Name: "key", Value: plugin.Placeholder("key"), Positional: true},
				plugin.Arg{Name: "out", Value: plugin.Placeholder("file")}) + "`")
	}
	RenderTopLevelError(root.ErrOrStderr(), root, failed)
	return ExitCode(failed)
}

func newKVExecCommand(opts *globalOpts) *cobra.Command {
	return &cobra.Command{
		Use:         "exec [var=]<key>... -- <command>...",
		Annotations: outputExempt(),
		Short:       "Run a command with entries of the store in its environment",
		Long: "Runs a command with the entries you name in its environment, each under the variable its key gives " +
			"(api-token as API_TOKEN), the one chosen when it was exposed, or the one you write before it. " +
			"rta becomes the command, so its output, its exit code and its signals are its own.\n\n" +
			"At a terminal it reads any entry, and asks for the passphrase when the store is locked. With nobody there " +
			"— a cron job, a service, a server an MCP client starts — it reads the entries you exposed (`rta kv expose`) " +
			"and no others, even when the store would open by itself.\n\n" +
			"The command is not given what opens the store, nor an exposed entry you did not name.",
		Args: func(cmd *cobra.Command, args []string) error {
			_, _, err := execLine(cmd, args)
			return err
		},
		ValidArgsFunction: func(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
			if inCommandLine() {
				return nil, cobra.ShellCompDirectiveDefault
			}
			return keysNotGiven(cmd, args), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			wanted, line, err := execLine(cmd, args)
			if err != nil {
				return err
			}
			// Before the store is read: a mistyped command would otherwise cost a
			// passphrase first.
			path, verr := lookUp(line[0])
			if verr != nil {
				return verr
			}
			given, from, verr := assign(cmd, wanted, line)
			if verr != nil {
				return verr
			}
			if opts.dryRun {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "would run "+shellJoin(line)+" with "+format.And(from))
				return err
			}
			return &program{path: path, args: line, env: kv.Environment(os.Environ(), given)}
		},
	}
}

// execLine splits `kv exec`'s arguments at the `--` into the entries and the
// command.
func execLine(cmd *cobra.Command, args []string) ([]handover.Entry, []string, error) {
	dash := cmd.ArgsLenAtDash()
	switch {
	case dash < 0:
		return nil, nil, errors.New("missing -- <command> — usage: " + cmd.UseLine())
	case dash == 0:
		return nil, nil, errors.New("missing <key> — usage: " + cmd.UseLine())
	case dash == len(args):
		return nil, nil, errors.New("missing <command> after -- — usage: " + cmd.UseLine())
	}
	var wanted []handover.Entry
	for _, word := range args[:dash] {
		w, ok := handover.ParseEntry(word)
		if !ok {
			return nil, nil, fmt.Errorf("%s is no var=key: a variable is letters, digits and _, "+
				"and does not start with a digit", textclean.Record(word))
		}
		wanted = append(wanted, w)
	}
	return wanted, args[dash:], nil
}

// lookUp is the program a command line names, as the shell would find it, but for
// one in a directory the PATH has relative to the current one: what is there is
// whoever's directory this is to say.
func lookUp(name string) (string, *view.Error) {
	path, err := exec.LookPath(name)
	if errors.Is(err, exec.ErrDot) {
		for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
			if !filepath.IsAbs(dir) {
				continue
			}
			if found, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
				return found, nil
			}
		}
	}
	switch {
	case err == nil:
		return path, nil
	case errors.Is(err, exec.ErrDot):
		if !strings.Contains(path, "/") {
			path = "./" + path
		}
		return "", view.Errorf("kv.exec.command", "%s is only at %s, and a directory the PATH gives from the current one is not searched",
			textclean.Record(name), textclean.Record(path)).WithHint("write `" + plugin.ShellWord(path) + "` to run that one")
	case handover.IsValue(name):
		return "", view.Errorf("kv.exec.command", "a value stands where the command goes, and is on the command line for anybody to read").
			WithHint("the command comes first after the --. Have a new value issued, since this one has been on a command line")
	case strings.Contains(name, "/"):
		return "", view.Errorf("kv.exec.command", "%s cannot be run: %v", textclean.Record(name), errors.Unwrap(err))
	}
	return "", view.Errorf("kv.exec.command", "no command %s on the PATH", textclean.Record(name)).
		WithHint("a service, and a server a client starts, have a short PATH: give the command's whole path")
}

// assign reads the wanted entries and gives each its variable. from says, for a
// person, which entry each variable comes from.
func assign(cmd *cobra.Command, wanted []handover.Entry, line []string) (given map[string][]byte, from []string, verr *view.Error) {
	entries, verr := kv.HandOver(cmd.Context(), wantedKeys(wanted), func(key string) string {
		return cmd.CommandPath() + " " + plugin.ShellWord(kv.ExecWord(key)) + " -- " + shellJoin(line)
	})
	if verr != nil {
		return nil, nil, verr
	}
	given, keyOf := map[string][]byte{}, map[string]string{}
	for _, w := range wanted {
		variable := w.Variable
		if variable == "" {
			variable = entries[w.Key].Variable
		}
		if other, taken := keyOf[variable]; taken && other != w.Key {
			return nil, nil, view.Errorf("kv.env.collision", "%s and %s both become %s", textclean.Record(other), textclean.Record(w.Key), variable).
				WithHint("name the variable of one, as in `" + plugin.ShellWord("OTHER_NAME="+w.Key) + "`")
		} else if taken {
			continue
		}
		value := entries[w.Key].Value
		if slices.Contains(value, 0) {
			return nil, nil, view.Errorf("kv.exec.value", "the value of %s holds a NUL byte, which no variable can", textclean.Record(w.Key)).
				WithHint("give it as a file: `" + plugin.SurfaceCLI.Call("kv.get",
					plugin.Arg{Name: "key", Value: w.Key, Positional: true},
					plugin.Arg{Name: "out", Value: plugin.Placeholder("file")}) + "`")
		}
		given[variable], keyOf[variable] = value, w.Key
		from = append(from, variable+" from "+textclean.Record(w.Key))
	}
	return given, from, nil
}

func wantedKeys(wanted []handover.Entry) []string {
	keys := make([]string, len(wanted))
	for i, w := range wanted {
		keys[i] = w.Key
	}
	return keys
}

// keysNotGiven completes an entry, but for the ones the line has. A word that
// names a variable is left alone: the shell completes whole words.
func keysNotGiven(cmd *cobra.Command, args []string) []cobra.Completion {
	return slices.DeleteFunc(kv.CompleteKeys(cmd.Context()), func(c cobra.Completion) bool {
		key, _, _ := strings.Cut(c, "\t")
		return slices.Contains(args, key)
	})
}

func newKVHeadersCommand() *cobra.Command {
	var layout string
	cmd := &cobra.Command{
		Use:         "headers <header>...",
		Annotations: outputExempt(),
		Short:       "Print HTTP headers with entries of the store in them",
		Long: "Prints the headers you write as curl takes them, `Name: value`, with each {key} replaced by that entry of " +
			"the store. It is for a program that asks a command for its headers rather than keeping a token in its settings.\n\n" +
			"The answer is one JSON object, or with `--format lines` a header to a line, which curl reads from a file " +
			"(`curl -H @file`). At a terminal any entry can be named; with nobody there, the exposed ones (`rta kv expose`) " +
			"and no others.",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !slices.Contains(headerLayouts, layout) {
				return &view.Error{Code: CodeUsage, Message: fmt.Sprintf("unknown format %q", layout),
					Hint: "--format takes " + format.Or(headerLayouts), Input: "format"}
			}
			templates, verr := headerTemplates(args)
			if verr != nil {
				return verr
			}
			headers, verr := fillHeaders(cmd, templates)
			if verr != nil {
				return verr
			}
			return writeHeaders(cmd.OutOrStdout(), headers, layout)
		},
	}
	cmd.Flags().StringVar(&layout, "format", headerLayouts[0], "layout of the answer: json for one object, lines for a header to a line")
	completeFlag(cmd, "format", func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
		return headerLayouts, cobra.ShellCompDirectiveNoFileComp
	})
	return cmd
}

var headerLayouts = []string{"json", "lines"}

// header is one header, its value a template until fillHeaders has been over it.
type header struct{ name, value string }

// headerName is a header's name as RFC 9110 has it.
var headerName = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

func headerTemplates(args []string) ([]header, *view.Error) {
	refuse := func(why string, about ...any) *view.Error {
		return &view.Error{Code: CodeUsage, Message: fmt.Sprintf(why, about...),
			Hint: "a header is written as curl takes it, with an entry of the store in braces: `rta kv headers 'Authorization: Bearer {api-token}'`"}
	}
	var out []header
	seen, entries := map[string]bool{}, 0
	for i, arg := range args {
		name, value, ok := strings.Cut(arg, ":")
		value = strings.TrimSpace(value)
		switch folded := strings.ToLower(name); {
		case !ok || !headerName.MatchString(name) || handover.IsValue(name):
			// Not repeated: with its colon forgotten, it may be a token and its scheme.
			which := "the header"
			if len(args) > 1 {
				which = fmt.Sprintf("header %d of %d", i+1, len(args))
			}
			return nil, refuse("%s does not begin with a name and a colon", which)
		case seen[folded]:
			return nil, refuse("%s is given twice", name)
		case !carriable(value):
			return nil, refuse("%s holds a line break or another character no header can carry", name)
		case strings.ContainsAny(handover.InHeader.ReplaceAllString(value, ""), "{}"):
			return nil, refuse("the braces of %s name no entry", name)
		default:
			seen[folded] = true
		}
		entries += len(handover.InHeader.FindAllString(value, -1))
		out = append(out, header{name: name, value: value})
	}
	if entries == 0 {
		return nil, refuse("no entry is named, so there is nothing to put in %s", format.Plural(len(out), "this header", "these headers"))
	}
	return out, nil
}

func fillHeaders(cmd *cobra.Command, templates []header) ([]header, *view.Error) {
	var keys []string
	for _, h := range templates {
		for _, m := range handover.InHeader.FindAllStringSubmatch(h.value, -1) {
			keys = append(keys, m[1])
		}
	}
	entries, verr := kv.HandOver(cmd.Context(), keys, func(key string) string {
		return cmd.CommandPath() + " " + plugin.ShellWord("Authorization: Bearer {"+key+"}")
	})
	if verr != nil {
		return nil, verr
	}
	for _, k := range keys {
		if verr := fitsAHeader(k, entries[k].Value); verr != nil {
			return nil, verr
		}
	}
	out := make([]header, len(templates))
	for i, h := range templates {
		out[i] = header{name: h.name, value: handover.InHeader.ReplaceAllStringFunc(h.value, func(place string) string {
			return string(entries[place[1:len(place)-1]].Value)
		})}
	}
	return out, nil
}

// carriable reports whether text can be part of a header's value.
func carriable(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsFunc(text, func(r rune) bool { return r < ' ' && r != '\t' || r == 0x7f })
}

// fitsAHeader refuses a value a header cannot carry. A line break in one would end
// the header and start another of the value's own.
func fitsAHeader(key string, value []byte) *view.Error {
	text := string(value)
	if carriable(text) {
		return nil
	}
	verr := view.Errorf("kv.headers.value", "the value of %s holds a character no header can carry", textclean.Record(key))
	if strings.TrimRight(text, "\r\n") != text {
		verr = view.Errorf("kv.headers.value", "the value of %s ends with a line break, which no header can carry", textclean.Record(key)).
			WithHint("`" + plugin.SurfaceCLI.Call("kv.set", plugin.Arg{Name: "key", Value: key, Positional: true}) +
				"` asks for the value again, and keeps what you type")
	}
	return verr
}

func writeHeaders(w io.Writer, headers []header, layout string) error {
	if layout == "lines" {
		for _, h := range headers {
			if _, err := fmt.Fprintf(w, "%s: %s\n", h.name, h.value); err != nil {
				return err
			}
		}
		return nil
	}
	object := make(map[string]string, len(headers))
	for _, h := range headers {
		object[h.name] = h.value
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(object)
}
