package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Where a Piped input the command line left out comes from: what was piped to
// the command, or, for a credential, the person at the terminal.
//
// The host reads it, for every capability alike. Each built-in that took a pipe
// read it for itself, which was four readers with four limits and four wordings
// of one refusal, and which nothing running in a process of its own could do at
// all: a plugin never sees this stream (internal/stdio).

const (
	// codePiped is the refusal of what standard input held.
	codePiped = "core.input.piped"
	// codePasted is the refusal of a paste the prompt could not take whole.
	codePasted = "core.input.multiline"
	// codeDash is the refusal of a `-` given for what standard input holds.
	codeDash = "core.input.dash"
	// codeFileName is the refusal of a file's name given for what is in the file.
	codeFileName = "core.input.filename"
)

// quietPipe is how long a pipe may say nothing before the person is told what the
// command is waiting for. A command left waiting on an input nobody will ever
// write, in a script that inherited an open pipe, looks exactly like one that hangs.
//
// A variable, so a test need not wait for it.
var quietPipe = 3 * time.Second

// asksItself names the capabilities that ask for their Piped credential on their own,
// after something only they can check: `keys restore` looks at where it would write the
// key before it has anybody type 24 words.
var asksItself = map[string]bool{"keys.restore": true}

// pipedValue is what was piped to the command for the Piped input values leaves out,
// under that input's name, or nil when there is nothing of the kind: every input given,
// or a terminal behind the command, where reading would wait for an end of input nobody
// types.
//
// A credential is asked for there instead. What is left to somebody who has one in front
// of them and is told to give it on the command line is the shell's history.
//
// Apart from values, what the caller typed, because a pipe is not something to offer
// back: ranAs remembers what was typed, and what came down a pipe is a document or a
// credential.
//
// Before a profile is resolved and before a call fans out, so nothing is held open
// while a pipe is waited on and every target is given the one text. Nothing resolved
// later could have filled the input: no config key, profile or environment does
// (checkPiped in pkg/plugin).
//
// external is a capability from outside this binary, whose handler is not run without
// the input. A built-in's is, since nothing at all may be a value to it, and says itself
// when it is not.
func pipedValue(ctx context.Context, w io.Writer, c plugin.Capability, values map[string]any, external bool,
) (map[string]any, *view.Error) {
	f, left := leftToPipe(c, values)
	if !left {
		if verr := dashForPipe(f, values); verr != nil {
			return nil, verr
		}
		return nil, fileForPipe(w, c, f, values)
	}
	var text string
	var verr *view.Error
	switch name := plugin.SurfaceCLI.FieldName(f); {
	case !stdinIsTerminal():
		text, verr = readStdin(ctx, w, name)
	case f.Type.Sensitive() && confirmTerminal() && !asksItself[c.ID]:
		text, verr = askForPiped(c, name)
	}
	switch {
	case verr != nil:
		return nil, verr.WithInput(f.Name)
	case text != "" && f.Type == plugin.SecretSlice:
		return map[string]any{f.Name: []string{text}}, nil
	case text != "":
		return map[string]any{f.Name: text}, nil
	case external:
		return nil, plugin.MissingInput(c, f, plugin.SurfaceCLI)
	}
	return nil, nil
}

// dashForPipe refuses a Piped input given as `-`, which is how most of what a person has
// typed before is told to read standard input. Taken as the text, it was the answer to
// another question on exit 0: `… | rta codec b64 -` printed a dash encoded, and the pipe
// was never read.
//
// Whatever standard input is: a script is started with a terminal behind it one day and
// none the next, and a line that means one thing in each is found out in the second. The
// one text this gives up is the dash itself, which a pipe can hold.
//
// The command line alone is held to it. An agent's argument and the TUI's box have no pipe
// beside them, so there a dash is a dash.
func dashForPipe(f plugin.Field, values map[string]any) *view.Error {
	list, _ := values[f.Name].([]string)
	if values[f.Name] != "-" && !slices.Equal(list, []string{"-"}) {
		return nil
	}
	return view.Errorf(codeDash, "%q is not read as standard input, and nothing was run", "-").
		WithHint("leave " + plugin.SurfaceCLI.FieldName(f) + " out to read the pipe").WithInput(f.Name)
}

// documents names the capabilities whose Piped input is a whole document, each with a file
// that its help reads one from.
var documents = map[string]string{"codec.data": "values.yaml"}

// fileForPipe is for a Piped input given the name of a file that is there, which is the
// first thing that somebody who comes from yq or base64 types. The text is what the
// input takes, so it was the name that was converted, and the answer was a good one of the
// wrong thing, on exit 0: `rta codec data values.yaml --to json` printed "values.yaml".
//
// Refused where a document goes (documents), since a word is not one that anybody has
// converted. What a word may well be the value of is run, with a line on w that says which
// of the two was taken.
//
// Only what was typed is looked at: a pipe holds text whose content is nobody's file name,
// and a script must not depend on what lies in the directory it is started in. And only
// here, on the command line. An agent told apart by it which files exist would have a way
// around the roots its paths are held to, and the TUI's box is typed into from nowhere.
func fileForPipe(w io.Writer, c plugin.Capability, f plugin.Field, values map[string]any) *view.Error {
	text, _ := values[f.Name].(string)
	if text == "" || !namesAFile(text) {
		return nil
	}
	name, from := plugin.SurfaceCLI.FieldName(f), "< "+plugin.ShellWord(text)
	if _, document := documents[c.ID]; document {
		return view.Errorf(codeFileName, "%q is a file here, and %s is taken as the text itself", text, name).
			WithHint("`" + withoutPiped(c, f, values) + " " + from + "` reads the file").WithInput(f.Name)
	}
	fmt.Fprintf(w, "%q is a file here, and %s is taken as the text itself: `%s` in its place reads the file\n", text, name, from)
	return nil
}

// namesAFile says whether text, as somebody typed it, is the name of a file and nothing
// else. What holds a mark that a document is made of is the document it reads as, whatever
// lies in the directory.
func namesAFile(text string) bool {
	if strings.ContainsAny(text, "\n{}[]\",:") {
		return false
	}
	info, err := os.Stat(text)
	return err == nil && info.Mode().IsRegular()
}

// withoutPiped is the command line that gives c the inputs of values and leaves f, its Piped
// one, to standard input.
func withoutPiped(c plugin.Capability, f plugin.Field, values map[string]any) string {
	rest := maps.Clone(values)
	maps.DeleteFunc(rest, func(name string, _ any) bool { return name == f.Name })
	return c.ExampleCall(plugin.SurfaceCLI, plugin.Example{Inputs: rest})
}

// pipeSpelling points a `-` that named a file at the spelling a Path input takes for a pipe.
// curl and most of what a person has typed before read standard input from `-`, and "open
// -: no such file or directory" gives no way from there to the answer; taking it would leave
// the command line with two spellings where the rest of the guide has one.
//
// On the refusal, and here rather than where each file is opened: a plugin's path is
// answered as a built-in's is, and a file that is called `-` is read. The hint the refusal
// came with stays after it, since a dash may have been no pipe at all: `git status -`. One
// whose code ends in .dash is about the dash already, and of a path that is written:
// `kv get tok --out -`.
func pipeSpelling(c plugin.Capability, values map[string]any, ve *view.Error) *view.Error {
	f, ok := c.ErrorInput(ve)
	if !ok || f.Type != plugin.Path || values[f.Name] != "-" || strings.HasSuffix(ve.Code, ".dash") {
		return ve
	}
	if _, err := os.Lstat("-"); !errors.Is(err, fs.ErrNotExist) {
		return ve
	}
	hint := "a pipe is /dev/stdin, as it is for every path rta reads"
	if ve.Hint != "" {
		hint += "; " + ve.Hint
	}
	return ve.WithHint(hint)
}

// readStdin is what was piped to the command, read as the input called name, with a
// line on w once it has waited a while.
func readStdin(ctx context.Context, w io.Writer, name string) (string, *view.Error) {
	text, err := readPiped(ctx, stdio.Real(), plugin.MaxPiped, func() {
		fmt.Fprintf(w, "reading %s from standard input\n", name)
	})
	switch {
	case err == nil:
		return text, nil
	case errors.Is(err, errPipeTooLarge):
		return "", view.Errorf(codePiped, "standard input holds more than the %s rta reads for %s",
			format.Bytes(plugin.MaxPiped), name)
	case ctx.Err() != nil:
		return "", view.Errorf(codePiped, "stopped while reading %s from standard input", name)
	}
	return "", view.Errorf(codePiped, "reading %s from standard input: %v", name, err)
}

// askSecretLine asks at the terminal with nothing shown (stdio.ReadSecretLine). A
// variable, so a test can answer without one.
var askSecretLine = stdio.ReadSecretLine

// askForPiped is what the person at the terminal types for the credential called name,
// or nothing when they give nothing: an empty line, ^D, a terminal that cannot be read.
//
// The prompt reads one line, so a value that spans lines is refused, whether its other
// lines were read and dropped or came too late to be.
func askForPiped(c plugin.Capability, name string) (string, *view.Error) {
	typed, more, err := askSecretLine(name + " for rta " + strings.Join(c.Words(), " ") + ": ")
	if err != nil {
		typed, more = nil, false
	}
	switch {
	case more:
		return "", view.Errorf(codePasted, "what was pasted for %s spans lines, and the prompt reads one", name).
			WithHint("nothing was run, and the lines that arrived with the first were read and dropped rather " +
				"than left for your shell — any that arrived later, from a paste slower than the prompt waits, " +
				"went on to it; pipe in a value that spans lines")
	case stdio.OpensBlock(typed):
		return "", view.Errorf(codePasted, "what was typed for %s opens a value that spans lines, and the prompt "+
			"reads one", name).
			WithHint("nothing was run, and any of the value's other lines the prompt did not read went on to your " +
				"shell, whose history may now hold them; pipe in a value that spans lines")
	}
	return string(typed), nil
}

// leftToPipe is the Piped input of c, and whether values leaves it out. Given empty is
// left out, as it is to every check of what a call must carry (plugin.Missing), and so is
// a list of nothing but empty words, which is what a variable that is not set gives.
func leftToPipe(c plugin.Capability, values map[string]any) (plugin.Field, bool) {
	i := slices.IndexFunc(c.Inputs, func(f plugin.Field) bool { return f.Piped })
	if i < 0 {
		return plugin.Field{}, false
	}
	if list, ok := values[c.Inputs[i].Name].([]string); ok {
		return c.Inputs[i], !slices.ContainsFunc(list, func(s string) bool { return s != "" })
	}
	text, _ := values[c.Inputs[i].Name].(string)
	return c.Inputs[i], text == ""
}

// stdinIsTerminal says whether standard input is a terminal. A variable, as isTTY is,
// so a test can stand in for one.
var stdinIsTerminal = func() bool { return term.IsTerminal(int(stdio.Real().Fd())) }

var errPipeTooLarge = errors.New("more than was asked for")

// readPiped is everything r holds, or errPipeTooLarge past limit bytes: a pipe cut
// short and handed on would be half a token or half a statement taken for a whole one.
//
// It calls quiet when r has said nothing for quietPipe, and gives up when ctx does,
// since a read on a pipe does not return on ^C, for the reason readLineOrDone gives.
func readPiped(ctx context.Context, r io.Reader, limit int, quiet func()) (string, error) {
	type reply struct {
		text []byte
		err  error
	}
	got, began := make(chan reply, 1), make(chan struct{})
	source := &announced{Reader: r, began: began}
	go func() {
		text, err := io.ReadAll(io.LimitReader(source, int64(limit)+1))
		got <- reply{text, err}
	}()
	silence := time.NewTimer(quietPipe)
	defer silence.Stop()
	for {
		select {
		case <-began:
			began = nil
			silence.Stop()
		case <-silence.C:
			quiet()
		case r := <-got:
			if r.err == nil && len(r.text) > limit {
				return "", errPipeTooLarge
			}
			return string(r.text), r.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// announced closes began at the first byte read from it. A pipe that has begun to
// answer is not one to say anything about, however long the rest takes.
type announced struct {
	io.Reader
	began chan struct{}
	said  bool
}

func (a *announced) Read(b []byte) (int, error) {
	n, err := a.Reader.Read(b)
	if n > 0 && !a.said {
		a.said = true
		close(a.began)
	}
	return n, err
}
