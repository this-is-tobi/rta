package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/colorprofile"
	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/charset"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/internal/waitline"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// whileWaiting says that the command is still running, until answered is called
// (internal/waitline), which has to be before anything of the answer is written. so
// is how far the command has come, or nil for one that does not know.
//
// **For a person who reads the answer where they typed the command**, and for nobody
// else. Both streams are a terminal and the answer is drawn for one: into `| less` the
// line would be drawn over the pager, and what reads -o json has no use for it. A
// terminal that cannot erase what it was sent, which says so with TERM=dumb, would
// keep a line for each second.
func whileWaiting(ctx context.Context, cmd *cobra.Command, opts *globalOpts, drawn cli.Options, so func() string) (answered func()) {
	if drawn.Format != cli.Pretty || !drawn.Screen || opts.sarif || !stderrIsTerminal() || !erases(os.Getenv("TERM")) {
		return func() {}
	}
	w := cmd.ErrOrStderr()
	profile := colorprofile.Detect(w, os.Environ())
	if opts.noColor {
		profile = colorprofile.ASCII
	}
	return waitline.Line{
		Out:  w,
		Free: drawable,
		Say: func(waited time.Duration) string {
			cols, _ := stdio.QuestionSize()
			far := ""
			if so != nil {
				far = so()
			}
			return muted(waitingWords(waited, far, cols), profile)
		},
	}.Start(ctx)
}

// whileItWorks is whileWaiting for a command that is not a capability's. The caller calls
// answered before it draws its answer, and does not return without.
func whileItWorks(cmd *cobra.Command, opts *globalOpts, so func() string) (answered func()) {
	format, err := opts.format()
	if err != nil {
		// Which is refused where the answer is drawn.
		return func() {}
	}
	return whileWaiting(cmd.Context(), cmd, opts, renderOptions(cmd, format, opts.noColor), so)
}

// drawable is stdio.Drawable, a variable for the reason stderrIsTerminal is one.
var drawable = stdio.Drawable

// refuseRun is refuse for a call of c that had begun.
func refuseRun(ctx context.Context, cmd *cobra.Command, c plugin.Capability, verr *view.Error, opts cli.Options) error {
	if saidCancelled(ctx, cmd, c, opts) {
		return Rendered(verr)
	}
	return refuse(cmd, verr, opts)
}

// saidCancelled says so in a word where a person stopped a read, and reports whether it did.
//
// What the read says to that is that its service did not answer, with a hint to check
// whether it can be reached, and neither is so. A read leaves nothing half done to be told
// of. A write may have, and what it says of that is shown, as is all that a program reads:
// the exit status is the command's own either way.
func saidCancelled(ctx context.Context, cmd *cobra.Command, c plugin.Capability, opts cli.Options) bool {
	if !errors.Is(ctx.Err(), context.Canceled) || c.Safety != plugin.Read || opts.Format != cli.Pretty || !stderrIsTerminal() {
		return false
	}
	waitline.Yield()
	// The terminal has echoed the ^C where the cursor was.
	start := "\r\x1b[K"
	if !erases(os.Getenv("TERM")) {
		start = "\n"
	}
	fmt.Fprintln(cmd.ErrOrStderr(), start+"cancelled")
	return true
}

func erases(term string) bool { return term != "" && term != "dumb" }

// waitingWords is the line for a terminal of cols columns: the longest that leaves its last
// one free, where some terminals go on to the next row. Of what does not fit, how far
// the command has come goes first, then how to leave it.
func waitingWords(waited time.Duration, far string, cols int) string {
	running, long, leave := "still running", format.FormatDuration(waited), "ctrl-c quits"
	forms := [][]string{{running, long, leave}, {running, long}, {long}}
	if far != "" {
		forms = append([][]string{{running, long, far, leave}}, forms...)
	}
	join := " · "
	if charset.ASCIIOnly(os.Getenv) {
		join = " - "
	}
	for _, form := range forms {
		if line := strings.Join(form, join); textclean.Cells(line) < cols {
			return line
		}
	}
	return ""
}

// muted is line in the grey of what is said beside an answer, in the colours the
// terminal has.
func muted(line string, profile colorprofile.Profile) string {
	if line == "" || profile <= colorprofile.ASCII {
		return line
	}
	var out strings.Builder
	_, _ = (&colorprofile.Writer{Forward: &out, Profile: profile}).WriteString(theme.Subtle.Render(line))
	return out.String()
}
