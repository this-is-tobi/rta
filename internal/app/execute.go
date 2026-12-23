package app

import (
	"context"
	"errors"
	"io"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/render/cli"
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
// reported is what the start-up report has already said of the configuration
// (ReportConfigError), nil when it had nothing to say.
func Execute(ctx context.Context, root *cobra.Command, version, commit string, reported error) error {
	root.Version = versionLine(version, commit)
	if reported != nil {
		ctx = context.WithValue(ctx, reportedKey{}, view.AsError(reported, "config.invalid"))
	}
	err := root.ExecuteContext(ctx)
	if err == nil {
		return nil
	}
	if next := (*program)(nil); errors.As(err, &next) {
		return err
	}
	var failed *view.Error
	if errors.As(err, &failed) && saidAtStart(ctx, failed, topLevelRenderOptions(root).Format) {
		return err
	}
	if w := root.ErrOrStderr(); !RenderTopLevelError(w, root, err) {
		renderUncoded(w, root, err)
	}
	return err
}

// reportedKey is where the context of a command holds what the start-up report
// said.
type reportedKey struct{}

// saidAtStart reports whether a refusal stands on the terminal already, in the
// start-up report. The report has to be made, since most commands need nothing of
// the configuration and run without it; one that does need it then fails with the
// same words, right under them.
//
// Only where the refusal would be drawn as the report was: in a format a script
// reads it is the command's answer, and the report is not one.
func saidAtStart(ctx context.Context, failed *view.Error, format cli.Format) bool {
	if ctx == nil || format != cli.Pretty {
		return false
	}
	said, _ := ctx.Value(reportedKey{}).(*view.Error)
	return said != nil && failed.Code == said.Code && failed.Message == said.Message && failed.Hint == said.Hint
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
	_ = cli.RenderError(w, &view.Error{Message: err.Error()}, opts)
}
