package app

import (
	"context"
	"errors"
	"io"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Execute runs the command line root was given and writes what it fails with.
//
// This is the whole of what the library that styled help used to be asked for
// besides the help (see help.go): a version flag, and an error nobody coded
// drawn in a box. Taking help back meant taking those, because that library
// installs its own help function inside the call that runs the command, after
// anything the tree set, with no way to say no — so a help of our own and its
// Execute cannot both be there. They are four lines and a fallback.
//
// version and commit are the build's. The commit is shown short, as `git log
// --oneline` shows it, when it is known.
//
// unread is what the configuration did not load with, nil when it did: said once,
// by what the command does with it, and here when nothing has (configFault).
func Execute(ctx context.Context, root *cobra.Command, version, commit string, unread error) error {
	root.Version = versionLine(version, commit)
	ctx, fault := withConfigFault(ctx, unread)
	err := root.ExecuteContext(ctx)
	// Before the ways out below, one of which is to become another program.
	var failed *view.Error
	if errors.As(err, &failed) {
		fault.before(root, failed)
	} else {
		fault.warn(root)
	}
	if err == nil {
		return nil
	}
	if next := (*program)(nil); errors.As(err, &next) {
		return err
	}
	say := func() {
		if w := root.ErrOrStderr(); !RenderTopLevelError(w, root, err) {
			renderUncoded(w, root, err)
		}
	}
	// A server's standard error may be a pipe that is full and that nobody reads (mcp.Log),
	// and one whose session failed stayed up for it. A pager holds its pipe as long as the
	// person reads, so what any other command says is waited for.
	if shutdownOwned.Load() && !stderrIsTerminal() {
		shutdown.LastWords(say)
	} else {
		say()
	}
	return err
}

func versionLine(version, commit string) string {
	const short = 7
	if len(commit) >= short {
		return version + " (" + commit[:short] + ")"
	}
	return version
}

// renderUncoded draws an error nothing coded the way the rest of the line it
// stands with is drawn, and in prose whatever --output says: it is a failure
// inside cobra or the runtime, with no code to branch on and no place in a
// machine-readable format's schema, which is exactly why docs/20-using/10-cli.md
// gives it the exit a usage mistake has and no structure. A usage mistake is
// not one of these — it is coded at the place it is found (CodeUsage).
func renderUncoded(w io.Writer, root *cobra.Command, err error) {
	opts := topLevelRenderOptions(root)
	opts.Format = cli.Pretty
	_ = drawError(w, &view.Error{Message: err.Error()}, opts)
}
