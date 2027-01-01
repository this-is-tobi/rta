package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// Failed is a plugin somebody approved and rta could not start: the artifact
// is where it was, its digest is trusted, and the launch ended before the
// plugin said what it declares.
//
// Not Untrusted, and kept apart from it: nothing here waits on a decision.
// An untrusted plugin is a decision nobody has made, said once at startup and
// carried to every surface that lists plugins. This one is a decision that
// was made and has stopped working, and its failure mode was the opposite of
// that gate's — loud at startup, on every command, with nothing in the words
// about how to make it stop, and then absent from `rta plugin list` and `rta
// doctor`, which listed only what had loaded. A plugin that stopped running
// looked, in the one place an operator goes to see what is installed, exactly
// like one that had never been.
type Failed struct {
	Name   string
	Path   string
	Digest string
	// Reason is what the launch said, without the path it opens with, on one
	// line: how the process ended and the last thing it wrote.
	Reason string
	// Remedy is the command that takes the plugin out of the way, as a
	// sentence a hint can carry, and "" when none can: a plugin the system
	// root provides is not the operator's to remove, and rta's words about it
	// must not offer a command that cannot work. For a launch refused with a
	// code it is that refusal's own hint instead — a TMPDIR that does not exist
	// stops every plugin, and withdrawing this one's approval fixes none.
	Remedy string
}

// Short is the digest as a person quotes it.
func (f Failed) Short() string { return Untrusted{Digest: f.Digest}.Short() }

// Failed lists the plugins discovery found, trusted, and could not start.
func (h *Host) Failed() []Failed {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Failed(nil), h.failed...)
}

// failedToStart records a plugin that did not start and returns the problem
// LoadInto reports for it.
//
// **The way out is in the message.** A plugin that fails to start is
// reported by every command that loads it, and the report named the file and what the
// process wrote and stopped there, so an operator who wanted only for it to
// stop had to know that approving an artifact is the thing that makes rta
// launch it, and that `rta plugin untrust` is the inverse. The hint says so,
// with the one command for where the plugin lives: `untrust` for one on
// $PATH, `remove` for one rta installed, nothing for one the system root
// provides.
//
// A refusal that is already coded is left as it is. Those are the machine's, a
// TMPDIR that cannot hold what is made in it, or are about a build rta does not run
// any more (older), and they stop every plugin they stop in the same words, which
// ReportLoadProblems says once for all of them; a hint naming this plugin would make
// each cause its own and bring back the dozen copies of one sentence. The plugin is
// recorded all the same, so the inventory still shows it did not start — beside that
// refusal's own hint and not the command that withdraws this plugin, which would have
// the operator untrust twelve plugins for a TMPDIR, or for want of an upgrade.
func (h *Host) failedToStart(f Found, id Identity, err error) error {
	failed, coded := unstarted(f, id, err)
	h.mu.Lock()
	h.failed = append(h.failed, failed)
	h.mu.Unlock()

	if coded {
		return fmt.Errorf("plugin %s: %w", f.Name, err)
	}
	cause := view.Errorf("plugin.start", "%s", err.Error())
	if failed.Remedy != "" {
		cause = cause.WithHint(failed.Remedy)
	}
	return fmt.Errorf("plugin %s: %w", f.Name, cause)
}

// unstarted is what is kept of a launch that ended with err, and whether that is a refusal
// with a code of its own.
func unstarted(f Found, id Identity, err error) (failed Failed, coded bool) {
	failed = Failed{
		Name: f.Name, Path: id.Path, Digest: id.Digest,
		Reason: reasonOf(id.Path, err), Remedy: remedyFor(f),
	}
	var refusal *view.Error
	if coded = errors.As(err, &refusal); coded {
		failed.Remedy = refusal.Hint
	}
	return failed, coded
}

// Try starts the plugin of c once more, beside the process its calls go to, has it say
// what it declares, and ends it again. It returns what a load says of a plugin that did
// not start, and nil for one that did or that runs already.
//
// **A load starts none that rta remembers** (describeOnly), so a plugin that does not run
// any more is registered as every other, and the call that needs it is where that comes
// out: one built on an SDK too old for this rta, or one whose library the system has
// dropped. This is for whoever is asked before that whether the plugins work.
//
// Beside it and not for it, since nobody is about to call it: a plugin left running here
// would be one more process for each of them, for as long as rta runs. What ctx cancelled
// is no failure of the plugin's, and is not returned as one.
func (c *Client) Try(ctx context.Context) *Failed {
	c.mu.Lock()
	if c.host == nil || c.proc != nil && c.proc.alive() {
		c.mu.Unlock()
		return nil
	}
	found := c.found
	id, deny, err := c.toStart()
	c.mu.Unlock()
	if err == nil {
		err = c.host.try(ctx, id, deny, c.args, c.raw)
	}
	if err == nil || ctx.Err() != nil {
		return nil
	}
	failed, _ := unstarted(found, c.Identity, err)
	return &failed
}

// try starts the plugin id, holds what it declares to known, and ends it.
func (h *Host) try(ctx context.Context, id Identity, deny DenySet, args []string, known *rtav1.Plugin) error {
	// Never past a forced exit that has begun, as live says.
	shutdown.Hold()()
	launching, over, err := h.launches.begin(ctx)
	if err != nil {
		return err
	}
	defer over()
	c, err := h.launch(launching, id, deny, args)
	if err != nil {
		return err
	}
	c.Close()
	return changed(id, known, c.raw)
}

// remedyFor is the sentence that says how to stop rta launching a plugin,
// by where the plugin was found.
func remedyFor(f Found) string {
	dir := filepath.Dir(f.Path)
	switch {
	case dir == filepath.Clean(ManagedBin()):
		return "`rta plugin rm " + f.Name + "` uninstalls it"
	case SystemBin() != "" && dir == filepath.Clean(SystemBin()):
		return ""
	}
	return "`rta plugin untrust " + f.Name + "` stops rta launching it"
}

// reasonOf is err's words on one line, led by what happened rather than where:
// the path the launch message opens with is the artifact's, which the row it
// goes in already carries.
func reasonOf(path string, err error) string {
	text := strings.TrimPrefix(err.Error(), path+" ")
	text = strings.Join(strings.Fields(strings.ReplaceAll(text, "\n", " — ")), " ")
	text, rest := format.Head(text, reasonLength)
	if rest > 0 {
		text += "…"
	}
	return text
}

// reasonLength bounds Failed.Reason: it goes into a table cell and a row of
// `rta doctor`, and the full words were said at startup.
const reasonLength = 240
