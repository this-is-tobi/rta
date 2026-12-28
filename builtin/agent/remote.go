package agent

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/this-is-tobi/rta/builtin/internal/agentcall"
	"github.com/this-is-tobi/rta/builtin/internal/compact"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/lockdown"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The client half of remote consent: `rta agent pending/show/approve/deny
// --server <name>`, each a signed operator call. The one deliberate
// asymmetry from the local flow, stated where it is implemented: locally a
// bare `agent approve <id>` is passphrase-free because it releases a single
// call an agent with a shell could have run directly — and that
// shell-equivalence argument does not travel. A network caller is
// precisely not the person at the machine, so every remote answer costs
// the operator key's passphrase, one-shot included.

// openRemote is one server to call as the operator, the key unlocked with the
// passphrase req carries or the person is asked for.
func openRemote(req plugin.Request, server string) (operatorid.Client, *view.Error) {
	base, verr := operatorid.ServerURL(server)
	if verr != nil {
		return operatorid.Client{}, verr
	}
	pass, verr := operatorid.PromptSecret(req, false)
	if verr != nil {
		return operatorid.Client{}, verr
	}
	signer, verr := operatorid.Unlock(pass)
	if verr != nil {
		return operatorid.Client{}, verr
	}
	return operatorid.Client{URL: base, Signer: signer}, nil
}

// remoteQueue dials one server for its parked queue, unlocking the
// operator key first. The unlocked client comes back with it so an answer
// can ride the same unlock — one passphrase, however many envelopes.
func remoteQueue(ctx context.Context, req plugin.Request, server string) (operatorid.ConsentList, operatorid.Client, *view.Error) {
	client, verr := openRemote(req, server)
	if verr != nil {
		return operatorid.ConsentList{}, operatorid.Client{}, verr
	}
	var cl operatorid.ConsentList
	if verr := client.Call(ctx, operatorid.VerbConsentList, nil, &cl); verr != nil {
		return operatorid.ConsentList{}, operatorid.Client{}, verr
	}
	return cl, client, nil
}

// remotePending is `agent pending --server <name>`: the server's queue,
// rendered through the same table the local listing uses — the operator is
// about to make the same decisions about the same rows.
func remotePending(ctx context.Context, req plugin.Request, server string) (view.View, error) {
	if req.DryRun {
		return view.Text{Body: "would read the parked queue from " + server + " as a signed " +
			"operator call — the passphrase is asked first"}, nil
	}
	cl, _, verr := remoteQueue(ctx, req, server)
	if verr != nil {
		return nil, verr
	}
	return queueOf(req, cl, server), nil
}

// queueOf is a server's queue as the caller of req reads it.
func queueOf(req plugin.Request, cl operatorid.ConsentList, server string) view.View {
	sf := req.Surface()
	table := pendingTable(sf, cl.Waiting, nil, compact.Screen(req))
	// The empty queue's sentence names the server twice, where the local
	// one names neither: the command it offers is how somebody answers the
	// next call parked here, and `rta agent approve <id>` without --server
	// answers this machine's queue, where that call is not.
	if len(table.Rows) == 0 {
		table.Empty = fmt.Sprintf("nothing is waiting on %s — a parked call appears here, and "+
			"`%s` releases it", server, sf.Call("agent.approve", plugin.Arg{Name: "id", Value: plugin.Placeholder("id"), Positional: true},
			plugin.Arg{Name: "server", Value: server}))
		if sf == plugin.SurfaceCLI {
			table.Empty += "; `rta agent watch --server " + plugin.ShellWord(server) + "` stays open and asks you about each as it comes"
		}
	}
	if len(cl.Tampered) == 0 {
		return table
	}
	return view.Sections{Items: []view.Section{
		{ID: "waiting", Title: "Waiting on " + server, View: table},
		{ID: "tampered", Title: "Kept off the queue", View: view.Text{
			Body: tamperedNote(cl.Tampered, server, sf.CapabilityName("audit.doctor"))}},
	}}
}

// tamperedNote says which of a server's parked requests were kept off its
// queue, worded for how many there are, as a count is everywhere else
// (pkg/format): a single one read "1 request(s) on lab do not describe the
// calls they are bound to".
func tamperedNote(ids []string, server, doctor string) string {
	n := len(ids)
	them := format.Plural(n, "it", "them")
	return fmt.Sprintf("%s on %s %s not describe the %s %s bound to: %s — something on that machine "+
		"rewrote %s after rta parked %s, and its %s reports it.",
		format.Count(n, "request", "requests"), server, format.Plural(n, "does", "do"),
		format.Plural(n, "call", "calls"), format.Plural(n, "it is", "they are"),
		strings.Join(ids, ", "), them, them, doctor)
}

// remoteShow is `agent show <id> --server <name>`: the request in full, so
// approving an outcome rather than an intention survives the distance.
func remoteShow(ctx context.Context, req plugin.Request, server, id string) (view.View, error) {
	if req.DryRun {
		return view.Text{Body: "would read request " + id + " from " + server + " as a signed " +
			"operator call — the passphrase is asked first"}, nil
	}
	cl, _, verr := remoteQueue(ctx, req, server)
	if verr != nil {
		return nil, verr
	}
	r, verr := findRemote(cl, server, id)
	if verr != nil {
		return nil, verr
	}
	return showView(req.Surface(), r, false, server, compact.Screen(req)), nil
}

// remoteAnswer is `agent approve <id> --server` and `agent deny <id>
// --server`: fetch the request, derive the digest from what this machine
// read, and send the answer inside the signed envelope.
func remoteAnswer(ctx context.Context, req plugin.Request, server, id string, allow bool) (view.View, error) {
	verb := "deny"
	if allow {
		verb = "approve"
	}
	// --ttl and --role mint standing grants, which remotely is its own
	// signed prepare-and-issue flow with its own review step — folding it
	// into an answer would skip exactly the draft check that keeps a hostile
	// server from widening what gets signed. --role was once read nowhere on
	// this path: the call was released, the answer said "this call only",
	// and the role the operator had asked for was never issued, with
	// nothing to say so. The hint names --agent because a grant.allow given
	// a server refuses to run without one.
	for _, standing := range []string{"ttl", "role"} {
		if !allow || strings.TrimSpace(req.String(standing)) == "" {
			continue
		}
		sf := req.Surface()
		how := "then `"
		if standing == "role" {
			how = "then each of the role's lines with `"
		}
		return nil, view.Errorf("agent.remote."+standing,
			"%s does not combine with %s: a standing grant is its own signed flow",
			sf.InputName(standing), sf.InputName("server")).
			WithHint("answer this call first, " + how + sf.Call("grant.allow",
				plugin.Arg{Name: "target", Value: plugin.Placeholder("target"), Positional: true},
				plugin.Arg{Name: "agent", Value: plugin.Placeholder("agent")}, plugin.Arg{Name: "ttl", Value: plugin.Placeholder("ttl")},
				plugin.Arg{Name: "server", Value: server}) + "`")
	}
	if req.DryRun {
		return view.Text{Body: "would fetch request " + id + " from " + server + " and " + verb +
			" it as a signed operator call — the passphrase is asked first"}, nil
	}
	cl, client, verr := remoteQueue(ctx, req, server)
	if verr != nil {
		return nil, verr
	}
	r, verr := findRemote(cl, server, id)
	if verr != nil {
		return nil, verr
	}
	digest, verr := boundDigest(r, server)
	if verr != nil {
		return nil, verr
	}
	// **The call is shown before a signed release leaves, as it is for a local
	// one** (confirmApprove). The digest above proves the card describes the call
	// it is bound to, and it was the one thing between the operator's passphrase
	// and the release: an id copied off a notification was approved without the
	// call ever being on a screen this person looked at. The operator key is
	// open by now, so the question costs no second passphrase. Without a
	// terminal and with --yes it is answered as it always was, for the reason
	// runApprove gives.
	if allow && !req.Yes && atTerminal(req) {
		if !confirmApprove(r, "", "", false, server, "") {
			return declinedOn(req.Surface(), r, server), nil
		}
	}
	var out operatorid.AnswerOutcome
	spec := operatorid.AnswerSpec{ID: id, Digest: digest, Allow: allow}
	if verr := client.Call(ctx, operatorid.VerbConsentAnswer, spec, &out); verr != nil {
		return nil, verr
	}
	what := agentcall.Named(out.Cap, out.Scopes)
	if allow {
		r.Cap, r.Scopes = out.Cap, out.Scopes
		pairs := []view.Pair{
			approved(req.Surface(), r, once+", on "+server, ""),
			{Key: "for", Value: "this call only, on " + server},
		}
		there := func(l lockdown.Lock) string { return l.LiftOn(req.Surface(), server, client.URL) }
		return view.KeyValue{Pairs: pairs, Warnings: lockedWarnings(req.Surface(), out.Locks, there)}, nil
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "denied", Value: what},
		{Key: "the agent", Value: "gets your answer rather than a timeout"},
	}}, nil
}

// boundDigest is what an answer to r is signed over.
//
// Derived from the fields this machine received and will act on, never
// copied from the server's own digest column. The server's Scan already
// keeps self-disagreeing files off the queue, so a mismatch here means
// the *server* sent a display that does not describe the call it binds
// — the one party the local honesty check cannot vouch for.
func boundDigest(r consent.Request, server string) (string, *view.Error) {
	digest := r.Call().Digest()
	if digest != r.Digest {
		return "", view.Errorf("agent.answer.dishonest",
			"the entry %s returned for %q does not describe the call it is bound to — refusing to answer it",
			server, r.ID).
			WithHint("the server's queue said one thing and bound another; treat that machine as suspect, unless it runs another release of rta than this one: then run the same one on both and answer again")
	}
	return digest, nil
}

// findRemote is unknownRequest's remote cousin: the same three-way answer
// — waiting, tampered, or gone — read from the fetched queue rather than
// from this machine's disk.
func findRemote(cl operatorid.ConsentList, server, id string) (consent.Request, *view.Error) {
	for _, r := range cl.Waiting {
		if r.ID == id {
			return r, nil
		}
	}
	for _, bad := range cl.Tampered {
		if bad != id {
			continue
		}
		return consent.Request{}, view.Errorf("agent.request.tampered",
			"request %q on %s does not describe the call it is bound to, so it cannot be answered", id, server).
			WithHint("something rewrote it after rta parked it — whatever can write that server's " +
				"data directory is the thing to look at")
	}
	e := view.Errorf("agent.request.unknown", "no request %q is waiting on %s", id, server).WithInput("id")
	if len(cl.Waiting) == 0 {
		return consent.Request{}, e.WithHint("nothing is waiting there — a parked call expires on its own, and the agent is told")
	}
	ids := make([]string, 0, len(cl.Waiting))
	for _, r := range cl.Waiting {
		ids = append(ids, r.ID)
	}
	sort.Strings(ids)
	return consent.Request{}, e.WithHint("waiting there right now: " + strings.Join(ids, ", "))
}
