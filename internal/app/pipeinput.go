package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"golang.org/x/term"

	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Where a Piped input the command line left out comes from: what was piped to
// the command.
//
// The host reads it, for every capability alike. Each built-in that took a pipe
// read it for itself, which was four readers with four limits and four wordings
// of one refusal, and which nothing running in a process of its own could do at
// all: a plugin never sees this stream (internal/stdio).

// codePiped is the refusal of what standard input held.
const codePiped = "core.input.piped"

// quietPipe is how long a pipe may say nothing before the person is told what the
// command is waiting for. A command left waiting on an input nobody will ever
// write, in a script that inherited an open pipe, looks exactly like one that hangs.
//
// A variable, so a test need not wait for it.
var quietPipe = 3 * time.Second

// pipedValue is what was piped to the command for the Piped input values leaves out,
// under that input's name, or nil when there is nothing of the kind to read: every
// input given, or a terminal behind the command, where reading would wait for an end
// of input nobody types.
//
// Apart from values, what the caller typed, because a pipe is not something to offer
// back: ranAs remembers what was typed, and what came down a pipe is a document or a
// credential.
//
// Before a profile is resolved and before a call fans out, so nothing is held open
// while a pipe is waited on and every target is given the one text. Nothing resolved
// later could have filled the input: no config key, profile or environment does
// (checkPiped in pkg/plugin).
func pipedValue(ctx context.Context, w io.Writer, c plugin.Capability, values map[string]any) (map[string]any, *view.Error) {
	f, left := leftToPipe(c, values)
	if !left || stdinIsTerminal() {
		return nil, nil
	}
	name := plugin.SurfaceCLI.InputName(f.Name)
	if f.Positional {
		name = plugin.SurfaceCLI.ArgumentName(f.Name)
	}
	text, err := readPiped(ctx, stdio.Real(), plugin.MaxPiped, func() {
		fmt.Fprintf(w, "reading %s from standard input\n", name)
	})
	switch {
	case errors.Is(err, errPipeTooLarge):
		return nil, view.Errorf(codePiped, "standard input holds more than the %s rta reads for %s",
			format.Bytes(plugin.MaxPiped), name).WithInput(f.Name)
	case err != nil:
		return nil, view.Errorf(codePiped, "reading %s from standard input: %v", name, err)
	case text == "":
		return nil, nil
	}
	return map[string]any{f.Name: text}, nil
}

// leftToPipe is the Piped input of c, and whether values leaves it out. Given empty is
// left out, as it is to every check of what a call must carry (plugin.Missing).
func leftToPipe(c plugin.Capability, values map[string]any) (plugin.Field, bool) {
	i := slices.IndexFunc(c.Inputs, func(f plugin.Field) bool { return f.Piped })
	if i < 0 {
		return plugin.Field{}, false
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
