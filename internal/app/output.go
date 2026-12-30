package app

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/this-is-tobi/rta/internal/charset"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/waitline"
	"github.com/this-is-tobi/rta/pkg/view"
)

// renderFn is the closure each command group builds over its global options:
// render this view, or render this refusal to stderr and fail.
//
// Named because the group is no longer one function — `set` and `rm` live in
// profileset.go — and passing it is what keeps `--output` meaning the same
// thing on every subcommand.
type renderFn func(*cobra.Command, view.View, *view.Error) error

// viewRender is the renderFn a command group renders with. The profile,
// dashboard, policy and config groups each wrote it out, and the config one
// had gained a rule the others had not; a rule added to how a group renders
// now reaches every group, and a test keeps a fifth copy from being written
// (TestTheRenderOrRefuseClosureIsWrittenOnce).
//
// prettyOnBadFormat draws in pretty when the default output format names
// nothing, rather than refuse: the config commands', which are exempt from a
// broken default since fixing one is what they are for, as doctor does.
func viewRender(opts *globalOpts, prettyOnBadFormat bool) renderFn {
	return func(cmd *cobra.Command, v view.View, verr *view.Error) error {
		format, err := opts.format()
		if err != nil {
			if !prettyOnBadFormat {
				return err
			}
			format = cli.Pretty
		}
		renderOpts := renderOptions(cmd, format, opts.noColor)
		if verr != nil {
			return refuse(cmd, verr, renderOpts)
		}
		faultOf(cmd).warn(cmd)
		return cli.Render(cmd.OutOrStdout(), v, renderOpts)
	}
}

// refuse draws what a command is refused with, and marks it as drawn.
func refuse(cmd *cobra.Command, verr *view.Error, opts cli.Options) error {
	faultOf(cmd).before(cmd, verr)
	_ = drawError(cmd.ErrOrStderr(), verr, opts)
	return Rendered(verr)
}

// drawError is cli.RenderError for w, which is standard error, and drawWarning is
// cli.RenderWarning. opts are for the answer, so what they say of the terminal is what
// standard output is, and `rta x | cat` refuses on the terminal all the same. A test holds
// every refusal to these two (TestARefusalIsDrawnForStandardError).
func drawError(w io.Writer, verr *view.Error, opts cli.Options) error {
	waitline.Yield()
	opts.Spell = spelledOut(stderrIsTerminal())
	return cli.RenderError(w, verr, opts)
}

func drawWarning(w io.Writer, verr *view.Error, opts cli.Options) error {
	waitline.Yield()
	opts.Spell = spelledOut(stderrIsTerminal())
	return cli.RenderWarning(w, verr, opts)
}

// spelledOut reports whether what is written where terminal says that a person reads it as
// it comes is spelled out in ASCII (cli.Options.Spell). A pipe and a file get the bytes.
func spelledOut(terminal bool) bool { return terminal && charset.NotUTF8(os.Getenv) }

// onStderr is a line that is written to standard error past the renderer, as its terminal
// can show it.
func onStderr(line string) string {
	if stderrIsTerminal() {
		return charset.Shown(os.Getenv, line)
	}
	return line
}

// renderOptions is what a command draws its result with. Every render path
// in this package builds its options here, and a test holds it to that
// (TestRenderOptionsAreBuiltInOnePlace).
//
// They were spelled out at each path, and the copies drifted. Screen, what an
// empty result's sentence waits for (cli.Options.Screen), reached five paths
// and not the other nine, so any of those nine whose view came to carry one
// would have drawn headings over nothing on a terminal. Notes, where csv
// says a table is one page of more or could not read part of what it lists,
// reached only the capability runner, so every other command's csv kept
// both to itself.
//
// Colour, width and Screen follow stdout, the stream the result is written
// to: a terminal gets output shaped for a person, a pipe or a file bytes that
// do not depend on who ran the command. A nil cmd — a failure reported before
// a command was found — has no stderr of its own to put a note on.
//
// The characters follow the locale instead (charset.ASCIIOnly), whichever stream
// it is: LC_ALL=C says the session cannot show a box, and a CI log captured
// under it cannot either.
func renderOptions(cmd *cobra.Command, format cli.Format, noColor bool) cli.Options {
	screen := isTTY()
	o := cli.Options{Format: format, NoColor: noColor || !screen, Width: termWidth(), Screen: screen,
		ASCII: charset.ASCIIOnly(os.Getenv), Spell: spelledOut(screen), HiddenHint: "--wide shows all",
		Pictures: cli.Pictures{Rows: pictureRows()}}
	if cmd != nil {
		o.Notes = cmd.ErrOrStderr()
		// Read off the command, and not handed in beside noColor: every caller
		// that draws a result has the command, so the flag reaches all of
		// them, renderOptionsFor's root included, without a parameter
		// threaded through each.
		if wide := cmd.Flag("wide"); wide != nil {
			o.Wide = wide.Value.String() == "true"
		}
		if wrap := cmd.Flag("no-trunc"); wrap != nil {
			o.Wrap = wrap.Value.String() == "true"
		}
		o.Columns = columnsAsked(cmd)
		// A command that is run for its preview (confirmByPreview) draws what a
		// question will stand under.
		if _, asked := cmd.OutOrStdout().(*previewDraft); asked {
			o = overQuestion(o)
		}
	}
	return o
}

// columnsAsked is the choice --columns makes, for every table of an answer,
// or nil where it names nothing.
func columnsAsked(cmd *cobra.Command) *cli.ColumnChoice {
	f := cmd.Flag("columns")
	if f == nil {
		return nil
	}
	list, ok := f.Value.(pflag.SliceValue)
	if !ok || len(list.GetSlice()) == 0 {
		return nil
	}
	return &cli.ColumnChoice{Only: map[string][]string{cli.AllTables: list.GetSlice()}}
}

// HonourNoColor makes NO_COLOR mean what no-color.org says it means: set to
// anything that is not empty, colour is off. The colour library every surface
// draws through reads it as a Go boolean (colorprofile's envNoColor,
// strconv.ParseBool), so NO_COLOR=yes, =0 or =false kept the colour on in a
// result, the help and the TUI. Run once in main before anything reads it,
// the value spelled "1" reaches every reader in this process.
//
// colorOptions keeps --no-color out of the environment so that plugins do not
// inherit a choice the flag made for rta alone; this adds nothing a child did
// not already inherit, since only a value the person set is respelled, and a
// child that reads the variable either way reads "1" as they meant it.
func HonourNoColor() {
	if os.Getenv("NO_COLOR") != "" {
		_ = os.Setenv("NO_COLOR", "1")
	}
}

// invalidOutputDefault names where the default came from, in the words
// somebody would search for it by: the variable, or the key and the file it is
// in — a drop-in may state it, and naming config.yaml then sent the reader to
// a file without the key. The precedence is config.Load's — the environment
// over the file.
func invalidOutputDefault(value string) *view.Error {
	if os.Getenv("RTA_OUTPUT") != "" {
		return &view.Error{Code: CodeOutputInvalid,
			Message: fmt.Sprintf("RTA_OUTPUT is %q, which is not an output format", value),
			Hint: "RTA_OUTPUT takes " + formatNames() +
				" — unset it for pretty, or pass -o for one command"}
	}
	return &view.Error{Code: CodeOutputInvalid,
		Message: fmt.Sprintf("output: %q in %s is not an output format", value, config.Where("output", "")),
		Hint: "output: takes " + formatNames() +
			" — remove the key for pretty, or pass -o for one command"}
}

// formatNames is cli.Formats without the descriptions, as a sentence, so a
// refusal lists the formats that are accepted rather than a copy of them.
func formatNames() string { return inWords(cli.Formats()) }

// inWords is formats, each with its description behind a tab, as a list in a sentence.
func inWords(formats []string) string {
	names := make([]string, len(formats))
	for i, f := range formats {
		names[i], _, _ = strings.Cut(f, "\t")
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

// renderView is viewRender's success half, for a command with no refusal of
// its own to draw.
func renderView(cmd *cobra.Command, opts *globalOpts, v view.View) error {
	format, err := opts.format()
	if err != nil {
		return err
	}
	return cli.Render(cmd.OutOrStdout(), v,
		renderOptions(cmd, format, opts.noColor))
}
