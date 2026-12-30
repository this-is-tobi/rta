package app

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A read that names an environment and no target in it runs on every target
// the environment holds for that plugin, one section each.
//
// `ohmlab` is the environment and `ohmlab/crowdsec` is one target of it, which
// is how the dashboard already reads a bare name: one panel per connection. A
// call that said `rta cnpg list` with ohmlab switched on, or `--profile ohmlab`,
// used to be refused for holding five cnpg connections, and the person who had
// chosen the environment was sent to type the list back.
//
// What keeps this from being a guess is what it is allowed to be:
//
//   - **Reads only.** A write or a destructive call names its target, as it
//     always did: a change that goes to every connection of an environment
//     because one word was left out is the mistake the refusal exists for.
//   - **A person's command line only.** An agent's grant names one connection
//     and the MCP surface never reaches this code; the TUI's forms ask which.
//   - **Each target is its own call.** Its own fence, its own credential, its
//     own forward, opened and closed around it, and a failure in one is a
//     warning on the page that the others still fill, with a non-zero exit so a
//     script cannot take a partial answer for a whole one.
//   - **Said on the page.** The sections are titled with the target, so what
//     ran where is in the output and in a pipe. They are in the order the
//     environment lists its targets, whichever answered first.
//
// Not for a call that typed a connection of its own (`--host`), which has said
// where it goes, nor one that left the environment (`--no-profile`).

// fanOutTargets is the targets a call fans out to, or nil when it does not.
func fanOutTargets(cmd *cobra.Command, c plugin.Capability, values map[string]any, opts *globalOpts) []string {
	if c.Safety != plugin.Read || !plugin.Profilable(c) || noProfile(cmd) {
		return nil
	}
	explicit := ""
	if f := cmd.Flags().Lookup("profile"); f != nil {
		explicit = strings.TrimSpace(f.Value.String())
	}
	if strings.Contains(explicit, "/") {
		return nil
	}
	if _, stated, verr := adHocConnection(cmd, c, explicit); verr != nil || stated {
		return nil
	}
	name := explicit
	if name == "" {
		name = profile.Active()
	}
	if name == "" {
		return nil
	}
	cfg, err := opts.loadedConfig()
	if err != nil {
		return nil
	}
	p, ok := cfg.Profiles[config.RefName(name)]
	if !ok {
		return nil
	}
	ns := plugin.Namespace(c.ID)
	if !p.Ambiguous(ns) {
		return nil
	}
	if typedWhatTargetsSet(p, c, ns, values) {
		return nil
	}
	return profile.InstanceRefs(p, name, ns)
}

// typedWhatTargetsSet is whether the call typed a value for an input that the
// targets state themselves — `--host`, `--namespace` — or that a forward fills.
// One typed value would then go to every target in place of what each says, N
// calls to one place, and that is the call that has to name its target.
func typedWhatTargetsSet(p config.Profile, c plugin.Capability, ns string, values map[string]any) bool {
	for _, f := range c.Inputs {
		if _, typed := values[f.Name]; !typed {
			continue
		}
		key := f.Config
		if key == "" {
			key = f.Name
		}
		for _, label := range p.Instances(ns) {
			_, conn, _ := p.ForInstance(ns, label)
			if _, set := conn.Set[key]; set {
				return true
			}
			if (conn.Kube != "" || conn.SSH != "") && (f.Name == "host" || f.Name == "port") {
				return true
			}
		}
	}
	return false
}

// runFanOut runs the capability once for each target and renders what came
// back as one page.
func runFanOut(ctx context.Context, cmd *cobra.Command, c plugin.Capability, values, piped map[string]any,
	opts *globalOpts, renderOpts cli.Options, targets []string,
) error {
	page := view.Sections{}
	failed := 0
	var done atomic.Int32
	answered := whileWaiting(ctx, cmd, opts, renderOpts, func() string {
		return fmt.Sprintf("%d of %d targets answered", done.Load(), len(targets))
	})
	defer answered()
	answers := runOnTargets(ctx, cmd, c, values, piped, opts, targets, &done)
	answered()
	for i, answer := range answers {
		target, v, verr := targets[i], answer.view, answer.verr
		if verr != nil {
			failed++
			w := *verr
			w.Message = target + ": " + w.Message
			// The input that target's refusal names is one of the call made for
			// it, and the page is every target's: no input is the page's to fix.
			w.Input = ""
			page.Warnings = append(page.Warnings, w)
		}
		// A failure that carried its answer is that target's section all the
		// same, as the single call draws it before its refusal.
		if v != nil {
			page.Items = append(page.Items, view.Section{Title: target, View: v})
		}
	}
	if len(page.Items) == 0 && saidCancelled(ctx, cmd, c, renderOpts) {
		return Rendered(&page.Warnings[0])
	}
	said := "the page says which and why"
	if opts.sarif {
		if err := writeSARIF(cmd, c, opts.version, page.Items, page.Warnings); err != nil {
			return err
		}
		// The log has them too, where there is one, and is a file for a host to read.
		for i := range page.Warnings {
			_ = refuse(cmd, &page.Warnings[i], renderOpts)
		}
		said = "each is named above"
	} else if err := cli.Render(cmd.OutOrStdout(), page, renderOpts); err != nil {
		return err
	}
	if failed == 0 {
		return judged(cmd, c, page.Items, nil, renderOpts)
	}
	partial := &view.Error{
		Code:    "core.profile.fanout.failed",
		Message: fmt.Sprintf("%d of %d targets failed", failed, len(targets)),
		Hint:    said + "; name one to run it alone, for example `--profile " + targets[0] + "`",
	}
	// Of the targets that answered. What the page warns of, one that did not, is what
	// partial says.
	return judged(cmd, c, page.Items, refuseRun(ctx, cmd, c, partial, renderOpts), renderOpts)
}

// codeTargetStopped is a target whose read was still running when the command was stopped.
const codeTargetStopped = "core.profile.fanout.stopped"

// targetsAtOnce is how many targets of a fan-out are read at the same time: enough
// that an environment's page takes about as long as its slowest target, and few
// enough that one with thirty of them is not thirty port-forwards at once.
const targetsAtOnce = 6

// targetAnswer is what the call on one target came to.
type targetAnswer struct {
	view view.View
	verr *view.Error
}

// runOnTargets is the call on each of targets, answered in their order. done counts the
// ones that are over, refused or not.
//
// **At the same time, since nearly all of a target's time is waiting on it.** In turn,
// six databases behind port-forwards took six times what one takes, and a target that
// did not answer held up every one after it for as long as its timeout.
//
// **The first is connected before any other starts.** The targets of an environment are
// mostly of one cluster, whose credential helper may have to ask the person to sign in:
// six forwards opened together asked six times, where the first one's answer is what
// the others find kept.
//
// **The store is opened for one target at a time.** Each opening derives a key, which
// takes hundreds of megabytes on purpose, and six together would be six times that.
//
// **A panic is the caller's, once every other target has let go.** Left to the goroutine
// it is in, it ends the program there and then, and a forward another target had open
// stays open in a kubectl nobody is left to stop.
func runOnTargets(ctx context.Context, cmd *cobra.Command, c plugin.Capability, values, piped map[string]any,
	opts *globalOpts, targets []string, done *atomic.Int32,
) []targetAnswer {
	command := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	reveal := oneAtATime(kv.RevealAs(plugin.SurfaceCLI))
	answers := make([]targetAnswer, len(targets))
	gate := make(chan struct{}, targetsAtOnce)
	var wg sync.WaitGroup
	var broke sync.Once
	var broken string
	for i, target := range targets {
		gate <- struct{}{}
		connected := make(chan struct{})
		connect := sync.OnceFunc(func() { close(connected) })
		wg.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					broke.Do(func() { broken = fmt.Sprintf("%s: %v\n\n%s", target, r, debug.Stack()) })
					cancel()
				}
				connect()
				<-gate
			}()
			v, verr := runOnTarget(ctx, cmd, target, c, values, piped, opts, reveal, connect)
			if v == nil && verr != nil && errors.Is(command.Err(), context.Canceled) {
				// What it says of that is how its read ended, "kubectl failed: signal: killed",
				// which is not what is wrong with the target: nothing is known to be.
				verr = &view.Error{Code: codeTargetStopped, Message: "stopped before it answered"}
			}
			answers[i] = targetAnswer{view: v, verr: verr}
			done.Add(1)
		})
		if i == 0 {
			<-connected
		}
	}
	wg.Wait()
	if broken != "" {
		panic(broken)
	}
	return answers
}

// oneAtATime is read, with a call that comes during another made to wait for it.
func oneAtATime(read func(string) (string, *view.Error)) func(string) (string, *view.Error) {
	var mu sync.Mutex
	return func(key string) (string, *view.Error) {
		mu.Lock()
		defer mu.Unlock()
		return read(key)
	}
}

// runOnTarget is the single-target path of runCapability for a read: the
// target's connection resolved, its forward opened for this call and closed
// after it, then the run, which is runCapability's own (preparedRun, ranAs).
// A refusal can come back with a view beside it, the answer a failure carried.
// connected is called once the connection is resolved, or refused.
func runOnTarget(ctx context.Context, cmd *cobra.Command, target string, c plugin.Capability, values, piped map[string]any,
	opts *globalOpts, reveal func(string) (string, *view.Error), connected func(),
) (view.View, *view.Error) {
	bound, closeTunnel, verr := resolveNamed(ctx, cmd, target, c, values, opts, reveal)
	defer closeTunnel()
	connected()
	if verr != nil {
		return nil, verr
	}
	_, req, verr := preparedRun(ctx, c, values, piped, bound, opts)
	if verr != nil {
		return nil, verr
	}
	v, err := c.Run(ctx, req)
	return ranAs(c, v, err, values, bound, opts)
}
