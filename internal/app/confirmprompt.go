package app

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/this-is-tobi/rta/internal/charset"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/internal/waitline"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The question a destructive command asks a person at a terminal.
//
// On this surface it used to be a refusal: `rta note rm 6` exited 3 with
// "re-run with --yes", and did not say what it would have removed, so the
// person typed the command again with a flag to confirm something they had
// not been shown. Worse, the refusal came before anything was looked up, so
// `rta note rm 99` asked for confirmation of a note that was not there and
// said so only on the second try.
//
// What the old rule protected was the script: a command that waits on a
// question nobody is there to answer hangs a pipeline, and one that answers
// itself is no confirmation. That holds, and is kept — the question is asked
// only when standard input and standard error are both a terminal, which is
// when a person is typing; anywhere else, in a script, a pipe, cron, an
// agent's shell, nothing is asked and the command exits 3 without --yes as it
// always did, which is a question and not a failure. Nothing here makes a
// confirmation easier for anything that is not at a keyboard, and nothing
// gives an agent a way it lacked: with a shell it can pass --yes already.
//
// The order is the point. The target is found first — a capability that cannot
// find what it was asked to act on says so and asks nothing — then shown as the
// capability's own dry run states it ("would remove note 6: past"), the same
// line --dry-run prints and the TUI shows before enter, and only then asked.
// A confirmation of an intention is a formality; of an outcome it is a decision.
//
// A plugin from outside this binary is shown what it will be run with and not
// what it says it would do: its dry run is its own claim, and a claim that
// lies is the one thing that must not run before anyone has said yes. The TUI
// holds the same line (internal/render/tui/confirm.go).

// confirmTerminal says whether a person is there to ask. A variable, as isTTY
// is, so a test can say whether there is one.
var confirmTerminal = func() bool {
	return term.IsTerminal(int(stdio.Real().Fd())) && stderrIsTerminal()
}

// questionTerminal is the size of the terminal a question is put on (stdio.QuestionSize). A
// variable, so a test can say one.
var questionTerminal = stdio.QuestionSize

// questionOptions is renderOptions for what a person is shown over a question.
func questionOptions(cmd *cobra.Command, noColor bool) cli.Options {
	return overQuestion(renderOptions(cmd, cli.Pretty, noColor))
}

// overQuestion is o for what stands over a question (cli.Options.Question), on the
// terminal the question is put on: COLUMNS may name a wider one, and the answer may be on
// its way to a pipe, which has no width.
func overQuestion(o cli.Options) cli.Options {
	cols, _ := questionTerminal()
	if o.Width <= 0 || o.Width > cols {
		o.Width = cols
	}
	o.Question = true
	o.Spell = spelledOut(true)
	return o
}

// saysACall reports whether what c answers says what an agent wrote, a call it made or the
// grant that is made of one, beside rta's own words.
//
// **It is read as the question is.** A dry run is what a person is sent to where the question
// does not fit in the window, and a receipt says what was issued. Drawn as any other answer,
// a record with spaces enough in it put a note at the edge of the window, under the question
// that marked the same row as going on.
//
// These two groups and no other: the consent they are about is the person's to give, and a
// record there is an agent's to spell. The answer of another command is read, not agreed to.
func saysACall(c plugin.Capability) bool {
	switch plugin.Namespace(c.ID) {
	case "agent", "grant":
		return true
	}
	return false
}

// answerOf is o for v, an answer of c: laid out as a question is where it says a call
// (saysACall) at a terminal. A list and a page of lists are drawn as they are anywhere: a cell
// is held in its column, and the count a question takes breaks a row of a grid in two.
func answerOf(c plugin.Capability, v view.View, o cli.Options) cli.Options {
	if o.Format != cli.Pretty || !o.Screen || !saysACall(c) {
		return o
	}
	switch v.(type) {
	case view.Text, view.KeyValue:
		return overQuestion(o)
	}
	return o
}

// refusalOf is answerOf for what c refuses with, which is on standard error.
func refusalOf(c plugin.Capability, o cli.Options) cli.Options {
	if o.Format != cli.Pretty || !stderrIsTerminal() || !saysACall(c) {
		return o
	}
	return overQuestion(o)
}

// onRows is a line of a question as it stands on the terminal the question is put on.
func onRows(line string) string {
	cols, _ := questionTerminal()
	return textclean.Rows(charset.Shown(os.Getenv, line), cols, charset.ASCIIOnly(os.Getenv))
}

// previewDraft is where a command is drawn that is run for its preview (confirmByPreview),
// which is how the options it draws with know that a question will stand under it.
type previewDraft struct{ bytes.Buffer }

// askLine writes prompt where a person will see it and reads the line they
// answer with, from the real standard input — never os.Stdin, which is
// /dev/null once main has claimed it (internal/stdio). The prompt goes to
// standard error, so a result piped onward is not preceded by a question. An
// end of input is an error, which the caller reads as no.
//
// A variable, so a test can answer without a terminal.
var askLine = func(ctx context.Context, prompt string) (string, error) {
	defer shutdown.PromptingWithContext()()
	fmt.Fprint(os.Stderr, prompt)
	return readLineOrDone(ctx, bufio.NewReader(stdio.Real()).ReadString)
}

// readLineOrDone is the line read, or ctx's error as soon as ctx is cancelled.
//
// A read on a terminal does not return when a signal arrives, so a question
// that waited on it alone made ^C — the natural way to say no — cost the whole
// three seconds rta gives a command to stop, and end in an error saying the
// command had not returned. Racing the read against the context lets the answer
// to ^C be the answer to anything else that is not a yes. The goroutine left
// blocked on the descriptor goes when the process does, which is what follows.
func readLineOrDone(ctx context.Context, read func(delim byte) (string, error)) (string, error) {
	type reply struct {
		line string
		err  error
	}
	got := make(chan reply, 1)
	go func() {
		line, err := read('\n')
		got <- reply{line, err}
	}()
	select {
	case r := <-got:
		return r.line, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// declinedConfirmation is what a person who answered no, or nothing, gets: the
// same exit as a script that did not say --yes, since nothing ran either way,
// and a line saying so — an empty answer is easily taken for a command that
// hung.
func declinedConfirmation(w io.Writer) error {
	fmt.Fprintln(w, onStderr("Not confirmed — nothing was changed."))
	return Rendered(&view.Error{Code: CodeConfirmRequired, Message: "not confirmed"})
}

// askToProceed asks the question and reports whether the answer was yes. Only
// "y" and "yes" are: anything else, an empty line and ^D included, is no.
func askToProceed(ctx context.Context, w io.Writer) bool {
	return askYes(ctx, w, proceedPrompt)
}

const proceedPrompt = "Go ahead? [y/N] "

// onOneScreen reports whether drawn is on the screen whole once it is written, the line the
// answer is typed on included. A terminal whose height nobody can say holds it.
//
// Counted in the rows it is laid out on (onRows), none of which is wider than the window by
// any reading. What stands over a question is laid out already, and stays as it is.
func onOneScreen(drawn string) bool {
	_, rows := questionTerminal()
	return rows <= 0 || strings.Count(onRows(drawn), "\n")+1 <= rows
}

// askYes is askToProceed for a question with its own words, for the command
// that has to say what a yes would do.
func askYes(ctx context.Context, w io.Writer, prompt string) bool {
	answer, err := askLine(ctx, onRows(prompt))
	if err != nil {
		// The question's line is still open: ^D and ^C are not a newline, and what
		// comes next would run on from the prompt.
		fmt.Fprintln(w)
		if answer == "" {
			return false
		}
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true
	}
	return false
}

// confirmCapability is runCapability's destructive gate for a person at a
// terminal: it shows what the call would do and asks. It returns nil when the
// answer was yes, and otherwise the error to end the command with, already
// printed — the capability's own, for a target that was not found, or the
// declined confirmation.
func confirmCapability(ctx context.Context, cmd *cobra.Command, c plugin.Capability, inputs plugin.Inputs,
	opts *globalOpts, renderOpts cli.Options,
) error {
	w := cmd.ErrOrStderr()
	// Whole whatever --columns narrows: the flag asks how the answer reads,
	// and a column it left out of the preview could be the one that says the
	// call is about to remove the wrong thing.
	preview := questionOptions(cmd, opts.noColor)
	preview.Columns = nil
	if opts.external != nil && opts.external(c) {
		waitline.Yield()
		fmt.Fprintln(w, onRows(c.ID+" comes from a plugin outside this binary, so rta does not run its preview before "+
			"you have said yes. It will run with:"))
		_ = cli.Render(w, inputsOnly(c, inputs.Caller), preview)
	} else {
		v, err := c.Run(ctx, plugin.ResolveRequest(c, inputs, true, false).WithSurface(plugin.SurfaceCLI))
		if err != nil {
			return refuse(cmd, view.AsError(err, c.ID+".failed"), renderOpts)
		}
		waitline.Yield()
		if v != nil {
			_ = cli.Render(w, v, preview)
		}
	}
	if !askToProceed(ctx, w) {
		return declinedConfirmation(w)
	}
	return nil
}

// confirmByPreview is the same question for a destructive command that is not a
// capability — `plugin rm`, `plugin prune`, `profile rm` — and so has no
// dry run of the registry's to run. The command is its own preview: it is run
// again with --dry-run on, its answer drawn on standard error as a capability's
// is, and then the question is asked.
//
// It reports proceed when a person said yes. With nobody to ask it reports
// neither a yes nor an error, and the caller refuses as it always did, with
// exit 3 and the flag to pass. A preview that fails — a plugin nothing manages —
// is that failure, before any question, for the reason confirmCapability finds
// the target first.
//
// A preview that finds nothing to do (opts.nothingToDo, set by the sweeps that
// can come up empty) is not drawn and not asked about: "no plugin is installed"
// followed by "Go ahead?" is a question about nothing. It proceeds, and the real
// run says the same thing to standard output and changes nothing.
func confirmByPreview(ctx context.Context, cmd *cobra.Command, opts *globalOpts, preview func() error) (bool, error) {
	if !confirmTerminal() {
		return false, nil
	}
	w := cmd.ErrOrStderr()
	stdout := cmd.OutOrStdout()
	var drawn previewDraft
	cmd.SetOut(&drawn)
	opts.dryRun, opts.nothingToDo = true, false
	err := preview()
	opts.dryRun = false
	cmd.SetOut(stdout)
	if err != nil {
		return false, err
	}
	if opts.nothingToDo {
		opts.nothingToDo = false
		return true, nil
	}
	// Again for what the command wrote by itself, past the renderer.
	_, _ = io.WriteString(w, onRows(drawn.String()))
	if !askToProceed(ctx, w) {
		return false, declinedConfirmation(w)
	}
	return true, nil
}

// inputsOnly is what a call will run with, for a confirmation that has no
// preview of its own to show: the inputs that have a value, in the order the
// capability declares them, a credential masked, and one in an address with it
// (textclean.Input).
func inputsOnly(c plugin.Capability, values map[string]any) view.View {
	var kv view.KeyValue
	for _, f := range c.Inputs {
		v, ok := values[f.Name]
		if !ok || v == nil || v == "" {
			continue
		}
		kv.Pairs = append(kv.Pairs, view.Pair{Key: f.Name, Value: textclean.Input(fmt.Sprint(v)), Status: view.GradePlain})
		if f.Type.Sensitive() {
			kv.Redacted = append(kv.Redacted, f.Name)
		}
	}
	if len(kv.Pairs) == 0 {
		return view.Text{Body: "(no inputs)"}
	}
	return kv
}
