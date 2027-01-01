package pluginhost

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/frames"
	"github.com/this-is-tobi/rta/internal/tunnel"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// call runs one capability in the plugin process.
//
// A transport failure and an operation failure are kept apart all the way to
// the caller. The plugin returns its own failures inside CallResponse, with a
// code and a hint a person can act on; an error beside it means the process died,
// the deadline passed, or the two sides disagree about what exists. Folding
// them together would put "the plugin crashed" and "that host is not
// resolvable" in front of the user in the same words.
func (c *Client) call(ctx context.Context, id string, req plugin.Request) (view.View, error) {
	p, err := c.live(ctx)
	if err != nil {
		return nil, c.liveError(id, req.Surface(), err)
	}
	if req.Tunnel() != plugin.TunnelNone {
		// The plugin itself is what logs in through the forward, and it goes on for a while
		// after an rta that does not wait for it.
		done, err := through(p.kill)
		if err != nil {
			return nil, c.liveError(id, req.Surface(), err)
		}
		defer done()
	}
	// **The bound is on what the host receives, not on what it is shown.** A
	// plugin that answered with 100 MB took the server to 1.68 GB before anything
	// could look at the size: the answer is held whole as it arrives and again at
	// every step that follows. So the limit goes with the call, and an answer over
	// it is refused from the length its frame declares, before any of it is held.
	resp, err := p.Call(ctx, callRequest(id, req), req.ResultLimit())
	if err != nil {
		var over *frames.TooLargeError
		if errors.As(err, &over) {
			return nil, plugin.ResultTooLarge(id, over.Size, over.Most)
		}
		if req.Tunnel() != plugin.TunnelNone {
			settle(p, err)
		}
		return nil, transportError(ctx, p, id, err)
	}
	d, asks := c.policy(), c.Declared.Needs
	kept := Confined() || d.Strict
	if e := resp.GetError(); e != nil {
		failed := d.ungiven(id, req.Surface(), asks, kept, failure(id, req.Surface(), e))
		if resp.GetAnswered() != nil {
			v := d.withoutKubeconfig(id, req.Surface(), asks, kept, wire.ViewFromProto(resp.GetAnswered()))
			return nil, &plugin.AnsweredError{View: v, Err: failed}
		}
		return nil, failed
	}
	return d.withoutKubeconfig(id, req.Surface(), asks, kept, wire.AnswerFromProto(resp)), nil
}

// through is tunnel.Through, but for a test of what it is told.
var through = tunnel.Through

// settle waits until the plugin is done with a call through a forward, err being what came of
// it in place of an answer.
//
// **A forward is closed once the call it was opened for has returned.** What stops a
// statement is said to the database over a connection of its own, through the same
// forward: closed at once, it took that with it, and the database went on with a statement
// that nobody waited for any more. A call without one comes back at once, as the plugin
// needs nothing of rta to finish.
//
// An rta that closes ends the call and the connection together, and the call may see either
// of the two first. The plugin finishes all the same, and its process is over when it has.
func settle(p process, err error) {
	until := time.Now().Add(frames.Grace)
	var stopped *frames.StoppedError
	if errors.As(err, &stopped) && stopped.Settled(frames.Grace) {
		return
	}
	if !p.alive() {
		p.gone(time.Until(until))
	}
}

// reworded is verr, what the host says in place of err, with the answer err carried
// beside it, if it did (plugin.AnsweredError).
func reworded(err error, verr *view.Error) error {
	var answered *plugin.AnsweredError
	if errors.As(err, &answered) {
		return &plugin.AnsweredError{View: answered.View, Err: verr}
	}
	return verr
}

// mostDeclared is the most the host reads of a declaration, ten times the largest in
// use.
//
// It is read of a plugin that nobody has decided to trust yet, and what it costs is not
// its size: two bytes on the wire are a capability, and hundreds once it is decoded, so
// the 16 MiB this once was took 3.6 GiB.
const mostDeclared = 512 << 10

// mostUnasked is the most the host reads of what else a plugin answers when nobody
// made a call: what fills a form and what completes a box. Both ask while somebody
// types, and there is no surface to give them a limit of its own.
const mostUnasked = 16 << 20

// failure is the plugin's own failure of a call to capability id, as the
// caller reads it.
//
// An Error with neither a code nor a message is none the SDK sends, which codes
// and words every failure of a handler (plugin.HandlerFailure): it is from a
// plugin that speaks the protocol itself, in another language, and left both
// out. Decoded as it stood, it reached the caller as ERROR and not one word
// more, so it is named here for what it is.
//
// The hint names the upgrade for the reader on sf: an agent is handed the
// command as the operator's to run, since it has no terminal to run it in,
// and at a terminal it is the plugin's own upgrade, since a bare `rta plugin
// upgrade` is refused for naming neither a plugin nor --all.
func failure(id string, sf plugin.Surface, e *rtav1.Error) *view.Error {
	if e.GetCode() == "" && e.GetMessage() == "" {
		upgrade := "plugin upgrade " + plugin.Namespace(id)
		next := "`rta " + upgrade + "` moves it to the build its index now claims"
		if sf == plugin.SurfaceMCP {
			next = plugin.AskOperator(upgrade) + ", which moves it to the build its index now claims"
		}
		return view.Errorf("plugin.error.empty", "the plugin serving %s reported a failure and said nothing about it", id).
			WithHint("a failure has a code and a message, which the plugin's author has to give it — " + next)
	}
	return wire.ErrorFromProto(e)
}

// notText refuses a call one of whose inputs holds bytes that are not text, which the
// connection to a plugin cannot carry: a file piped to an input that takes a text, most
// of all (plugin.Field.Piped). Left to the transport, the refusal was about talking to
// the plugin and named no input. A built-in is handed the bytes as they are.
func notText(inputs []plugin.Field, req plugin.Request) *view.Error {
	values := req.Values()
	for _, f := range inputs {
		held := true
		switch v := values[f.Name].(type) {
		case string:
			held = utf8.ValidString(v)
		case []string:
			held = !slices.ContainsFunc(v, func(s string) bool { return !utf8.ValidString(s) })
		}
		if !held {
			return view.Errorf("core.input.text", "%s is not text: it holds bytes no text does", req.Surface().FieldName(f)).
				WithHint("encode it before it is given, " + req.Surface().CapabilityName("codec.b64") + " for one").
				WithInput(f.Name)
		}
	}
	return nil
}

// ownConnection refuses a file that is descriptor 3 of whoever opens it. In a plugin that is
// its connection to rta (frames.Pair), where a read waits for the rta that waits for the
// plugin. ksh writes the first <(command) of a line as that one.
func ownConnection(inputs []plugin.Field, req plugin.Request) *view.Error {
	values := req.Values()
	for _, f := range inputs {
		named, _ := values[f.Name].(string)
		if f.Type != plugin.Path || named == "" {
			continue
		}
		if path := filepath.Clean(named); path != "/dev/fd/3" && path != "/proc/self/fd/3" {
			continue
		}
		return view.Errorf("core.input.descriptor", "%s names %s, which in a plugin is its own connection to rta",
			req.Surface().FieldName(f), named).
			WithHint("hand it over as another one, `/dev/fd/4` with `4<file` at the end of the line, or name a file").
			WithInput(f.Name)
	}
	return nil
}

// callRequest is what the plugin is sent for one call of capability id.
func callRequest(id string, req plugin.Request) *rtav1.CallRequest {
	return &rtav1.CallRequest{
		CapabilityId: id,
		Values:       wire.ValuesToProto(req.Values()),
		DryRun:       req.DryRun,
		Yes:          req.Yes,
		Surface:      wire.SurfaceToProto(req.Surface()),
		// The profile's name and the kind of forward opened on it, so the
		// plugin can name the connection again once the call is over; the
		// name alone, which is the operator's configuration and not a
		// secret, and nothing else about the profile (Request.Profile).
		Profile: req.Profile(),
		Tunnel:  wire.TunnelToProto(req.Tunnel()),
		// The caller closes the forward once the call has returned, and one that
		// was stopped returns when the plugin is done with it (settle).
		TunnelStays: req.TunnelStays(),
		// What the operator trusted for the server the call reaches, which the
		// host filled (trusting); never the coordinate that says which server
		// that is, which stays the host's (Request.Coordinate).
		Trusted: req.Trusted(),
	}
}

func (c *Client) prefill(ctx context.Context, id string, req plugin.Request) (map[string]any, error) {
	p, err := c.live(ctx)
	if err != nil {
		return nil, c.liveError(id, req.Surface(), err)
	}
	resp, err := p.Prefill(ctx, &rtav1.PrefillRequest{
		CapabilityId: id,
		Values:       wire.ValuesToProto(req.Values()),
		Trusted:      req.Trusted(),
	}, mostUnasked)
	if err != nil {
		return nil, transportError(ctx, p, id, err)
	}
	if e := resp.GetError(); e != nil {
		return nil, failure(id, req.Surface(), e)
	}
	return wire.ValuesFromProto(resp.GetValues()), nil
}

// suggest completes one input.
//
// Every failure is swallowed into "no suggestions", which is the contract
// Suggest already has for built-ins — it returns []string and nothing else.
// A dead plugin process while somebody is typing in a form should leave them
// typing, not raise a dialog over their input; the next real call will report
// the process is gone, with the context to explain it.
func (c *Client) suggest(ctx context.Context, id, field string, req plugin.Request) []string {
	// This does start the process if it is not running, and the first version
	// deliberately did not — on the reasoning that Suggest fires on a
	// keystroke and should never stall a shell for a launch. That
	// reasoning was about a *crashed* plugin. Once declarations are cached,
	// "no process yet" became the ordinary state rather than the exceptional
	// one, so refusing to start meant an external plugin's completions never
	// worked until something else had happened to launch it — and, since the
	// process is nil until then, it dereferenced one. A launch is about
	// 10 ms, which a shell spends on tab without anybody noticing.
	//
	// Every failure still yields no suggestions rather than an error. That is
	// this RPC's whole contract: a completion that cannot answer must slow
	// nobody down, and one that pops a dialog over somebody's half-typed
	// command is worse than one that does not appear.
	p, err := c.live(ctx)
	if err != nil {
		return nil
	}
	resp, err := p.Suggest(ctx, &rtav1.SuggestRequest{
		CapabilityId: id,
		Field:        field,
		Values:       wire.ValuesToProto(req.Values()),
		// Carried across, so a plugin can tell a keystroke from a caller.
		// Without it every external plugin's Suggest saw SurfaceUnknown —
		// which pkg/plugin documents as an in-process caller inside the trust
		// boundary — and the rule that anything which would prompt or take a
		// visible moment must not run on this path had no way to be obeyed.
		Surface: wire.SurfaceToProto(req.Surface()),
		Trusted: req.Trusted(),
	}, mostUnasked)
	if err != nil {
		return nil
	}
	return resp.GetValues()
}

// liveError is what a call says when no process could be had for it.
//
// A coded refusal from the launch is passed on as itself, its hint with it:
// a TMPDIR that cannot hold a plugin's directory (tempDir) was folded into
// plugin.gone, which reads as a plugin that died, and the one line that said
// what to change lost the hint that said how. The hint of one names commands, which
// are the operator's to run where it is an agent that reads it.
func (c *Client) liveError(id string, sf plugin.Surface, err error) *view.Error {
	var verr *view.Error
	if errors.As(err, &verr) {
		passed := *verr
		passed.Message = id + ": " + verr.Message
		if passed.Code == CodeOlder {
			passed.Hint = newerBuild(c.Identity.Path, sf)
		}
		return &passed
	}
	return view.Errorf("plugin.gone", "%s: %v", id, err)
}

// transportError turns a call that got no answer from p into something a person can
// read.
//
// Cancellation is reported as cancellation rather than as a plugin fault: a
// user pressing esc on a slow run, or a TUI abandoning a tile refresh, is the
// most common way this function is ever reached, and "the plugin failed" is
// the wrong thing to tell somebody about their own keystroke.
func transportError(ctx context.Context, p process, id string, err error) *view.Error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return view.Errorf("plugin.canceled", "%s was stopped before it finished", id)
	}
	// A process that dies under a call takes the connection with it, and that is
	// seen first: how it ended and its last words are there once it has been
	// collected, a few scheduler turns later. So a connection that ended, and only
	// that, is waited on, for as long as a close is (killTimeout): it is over the
	// moment the process is, and a plugin that hung up and went on running is waited
	// on until rta has ended it.
	var ended *frames.GoneError
	within := time.Duration(0)
	if errors.As(err, &ended) {
		within = killTimeout
	}
	if p.gone(within) {
		// With what it said on its way out, a panic's first lines among it:
		// its stderr reaches no terminal (lastWords), so this is the one
		// place its author reads why.
		return view.Errorf("plugin.gone", "the plugin serving %s stopped while it was running%s", id, p.told()).
			WithHint("it is restarted on the next call; this one is reported rather than retried, " +
				"because a call that died part-way may already have done what it was asked")
	}
	return view.Errorf("plugin.transport", "talking to the plugin serving %s: %v", id, err)
}
