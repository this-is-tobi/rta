package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// noDispense satisfies go-plugin's PluginSet without providing a client.
//
// go-plugin requires a plugin set to negotiate the handshake, but its
// Dispense path returns an `any` the caller type-asserts — a shape that turns
// a protocol mismatch into a panic at the assertion rather than an error at
// the boundary. rta takes the raw *grpc.ClientConn off GRPCClient and builds
// its own typed stub, so this type exists only to be present and refuses to
// hand anything back.
type noDispense struct {
	goplugin.NetRPCUnsupportedPlugin
}

func (noDispense) GRPCServer(*goplugin.GRPCBroker, *grpc.Server) error { return nil }

func (noDispense) GRPCClient(context.Context, *goplugin.GRPCBroker, *grpc.ClientConn) (any, error) {
	// An error, not (nil, nil). go-plugin's Dispense hands its result back as
	// an `any` that the caller type-asserts, so a nil would surface as a
	// panic at some unrelated assertion rather than as a failure here. rta
	// never calls Dispense — it takes the raw connection off GRPCClient and
	// builds its own typed stub — and this says so at the one place somebody
	// would otherwise wire up a second, subtly different client path.
	return nil, fmt.Errorf("rta dials PluginService directly and does not dispense; see internal/pluginhost")
}

// call runs one capability in the plugin process.
//
// A transport failure and an operation failure are kept apart all the way to
// the caller. The plugin returns its own failures inside CallResponse, with a
// code and a hint a person can act on; a gRPC error means the process died,
// the deadline passed, or the two sides disagree about what exists. Folding
// them together would put "the plugin crashed" and "that host is not
// resolvable" in front of the user in the same words.
func (c *Client) call(ctx context.Context, id string, req plugin.Request) (view.View, error) {
	stub, err := c.live(ctx)
	if err != nil {
		return nil, liveError(id, err)
	}
	// **The bound is on what the host receives, not on what it is shown.**
	// go-plugin lifts gRPC's own limit on a message to the largest there is, and
	// a plugin that answered with 100 MB took the server to 1.68 GB before
	// anything could look at the size: the answer is held whole in the
	// transport's buffer and again at every step that follows. A limit given to
	// the call is handed to gRPC, which refuses a message over it from the
	// length its header declares, before any of it is read.
	var opts []grpc.CallOption
	if limit := req.ResultLimit(); limit > 0 {
		opts = append(opts, grpc.MaxCallRecvMsgSize(limit))
	}
	resp, err := stub.Call(ctx, callRequest(id, req), opts...)
	if err != nil {
		if verr := overLimit(id, req.ResultLimit(), err); verr != nil {
			return nil, verr
		}
		return nil, c.transportError(ctx, id, err)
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

// reworded is verr, what the host says in place of err, with the answer err carried
// beside it, if it did (plugin.AnsweredError).
func reworded(err error, verr *view.Error) error {
	var answered *plugin.AnsweredError
	if errors.As(err, &answered) {
		return &plugin.AnsweredError{View: answered.View, Err: verr}
	}
	return verr
}

// mostUnasked is the most the host reads of what a plugin answers when nobody
// made a call: its declaration, what fills a form and what completes a box.
//
// go-plugin lifts gRPC's limit for these as it does for a call, and there is no
// surface to give them one of its own. A declaration is read of a plugin that
// nobody has decided to trust yet, and the other two ask while somebody types, so
// without this a plugin took the host's memory before any call was made. The
// largest declaration in use is a few kilobytes.
const mostUnasked = 16 << 20

// unasked is the option each of those three is asked with.
func unasked() grpc.CallOption { return grpc.MaxCallRecvMsgSize(mostUnasked) }

// overLimit is the refusal of an answer gRPC would not receive for being over
// limit, with its size from the message gRPC gives ("received message larger
// than max (104857600 vs. 8388608)"), or nil for any other failure.
func overLimit(id string, limit int, err error) *view.Error {
	size, over := receivedOver(err)
	if limit <= 0 || !over {
		return nil
	}
	return plugin.ResultTooLarge(id, size, limit)
}

// receivedOver reports whether err is gRPC refusing a message for its size, and
// that size, 0 where the message does not say.
func receivedOver(err error) (size int, over bool) {
	if status.Code(err) != codes.ResourceExhausted {
		return 0, false
	}
	msg := status.Convert(err).Message()
	if !strings.Contains(msg, "larger than max") {
		return 0, false
	}
	if _, after, found := strings.Cut(msg, "("); found {
		size, _ = strconv.Atoi(strings.SplitN(after, " ", 2)[0])
	}
	return size, true
}

// failure is the plugin's own failure of a call to capability id, as the
// caller reads it.
//
// An Error with neither a code nor a message is how a plugin built on an
// older SDK answers a call that worked, when its handler returned a nil
// *view.Error as its error: the SDK read that as a failure and sent an Error
// with nothing in it, and the view with it was dropped. Decoded as it stood,
// it reached the caller as ERROR and not one word more, so it is named here
// for what it is. The view is not on the wire and cannot be recovered; a
// build on a current SDK reads such an error as none (plugin.Failure).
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
			WithHint("a plugin built on an older rta SDK answers a call that worked this way, when its handler " +
				"returns a nil *view.Error as its error — " + next + ", and its author can rebuild it on a current SDK")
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
		// What the operator trusted for the server the call reaches, which the
		// host filled (trusting); never the coordinate that says which server
		// that is, which stays the host's (Request.Coordinate).
		Trusted: req.Trusted(),
	}
}

func (c *Client) prefill(ctx context.Context, id string, req plugin.Request) (map[string]any, error) {
	stub, err := c.live(ctx)
	if err != nil {
		return nil, liveError(id, err)
	}
	resp, err := stub.Prefill(ctx, &rtav1.PrefillRequest{
		CapabilityId: id,
		Values:       wire.ValuesToProto(req.Values()),
		Trusted:      req.Trusted(),
	}, unasked())
	if err != nil {
		return nil, c.transportError(ctx, id, err)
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
	// keystroke and should never stall a shell for a handshake. That
	// reasoning was about a *crashed* plugin. Once declarations are cached,
	// "no process yet" became the ordinary state rather than the exceptional
	// one, so refusing to start meant an external plugin's completions never
	// worked until something else had happened to launch it — and, since the
	// stub is nil until then, it dereferenced one. The handshake is about
	// 40 ms, which a shell spends on tab without anybody noticing.
	//
	// Every failure still yields no suggestions rather than an error. That is
	// this RPC's whole contract: a completion that cannot answer must slow
	// nobody down, and one that pops a dialog over somebody's half-typed
	// command is worse than one that does not appear.
	stub, err := c.live(ctx)
	if err != nil {
		return nil
	}
	resp, err := stub.Suggest(ctx, &rtav1.SuggestRequest{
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
	}, unasked())
	if err != nil {
		return nil
	}
	return resp.GetValues()
}

// liveError is what a call says when no process could be had for it.
//
// A coded refusal from the launch is passed on as itself, its hint with it:
// a TMPDIR too long for the plugin's socket (socketDir) was folded into
// plugin.gone, which reads as a plugin that died, and the one line that said
// what to change lost the hint that said how.
func liveError(id string, err error) *view.Error {
	var verr *view.Error
	if errors.As(err, &verr) {
		passed := *verr
		passed.Message = id + ": " + verr.Message
		return &passed
	}
	return view.Errorf("plugin.gone", "%s: %v", id, err)
}

// transportError turns a gRPC failure into something a person can read.
//
// Cancellation is reported as cancellation rather than as a plugin fault: a
// user pressing esc on a slow run, or a TUI abandoning a tile refresh, is the
// most common way this function is ever reached, and "the plugin failed" is
// the wrong thing to tell somebody about their own keystroke.
func (c *Client) transportError(ctx context.Context, id string, err error) *view.Error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return view.Errorf("plugin.canceled", "%s was stopped before it finished", id)
	}
	c.mu.Lock()
	client, cmd, words := c.client, c.cmd, c.words
	c.mu.Unlock()
	// A process that died under the call closed the connection the call was on
	// before go-plugin could hear that it had: it learns of an exit once the
	// process's output has been read to its end and the process collected, a
	// few scheduler turns after the connection broke, and a call that read its
	// error in between was reported as a plugin that could not be talked to,
	// with none of how it ended or what it said, for about one call in eight
	// of those that raced a kill. Unavailable is what a closed connection is,
	// so that, and only that, waits for go-plugin to hear, as long as a close
	// waits on it (killTimeout): it ends the moment it has, and a plugin that is
	// alive and answered Unavailable is the one that pays the whole of it.
	if client != nil && status.Code(err) == codes.Unavailable {
		waitForExit(client, killTimeout)
	}
	if client != nil && client.Exited() {
		// With what it said on its way out, a panic's first lines among it:
		// its stderr reaches no terminal (lastWords), so this is the one
		// place its author reads why.
		return view.Errorf("plugin.gone", "the plugin serving %s stopped while it was running: %v%s",
			id, err, words.told(exitStatus(client, cmd))).
			WithHint("it is restarted on the next call; this one is reported rather than retried, " +
				"because a call that died part-way may already have done what it was asked")
	}
	return view.Errorf("plugin.transport", "talking to the plugin serving %s: %v", id, err)
}
