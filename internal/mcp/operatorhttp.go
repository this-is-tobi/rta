package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The operator channel's HTTP face: two POST routes beside the MCP handler,
// mounted only when the server was started with a roster. It is deliberately
// not MCP — builtin/agent's package doc closed that door with "the right
// answer is not 'with permission' but 'not here'": admin verbs on the
// agent's own channel would make the boundary a string match on a role
// claim, so the operator path is a different gate entirely. MCP callers
// never see these routes in tools/list, and these routes never run
// capabilities.
//
// It also deliberately sits outside the bearer wall. Its authentication is
// the envelope signature — stronger than possession of any bearer, and the
// only mechanism here, so an operator needs no agent token and an agent's
// token opens nothing: /challenge hands out proofs of nothing, and /call
// verifies an ed25519 signature over a nonce this process minted. What is
// shared with the bearer wall is the refusal discipline: an unauthenticated
// caller learns nothing from a refusal beyond its status code, and the real
// reason goes to stderr.
//
// Every verb — reads, grant mutations, consent answers — rides the same
// envelope. The mutations also land in the agent ledger, attributed
// operator:<label> — see mutationEntry for which and why — so the sealed
// file that shows an approved call also shows who approved it. Reads leave
// only the stderr line naming label, fingerprint and verb.

// OperatorConfig assembles an operator handler.
type OperatorConfig struct {
	Roster operator.Roster
	// URL is this server's canonical identity — the exact string operators
	// put in their remotes.yaml, from --operators-url. Every envelope's
	// signature covers it (operator.Verify reconstructs the message from
	// *this* value, never from anything a caller sent), which is what stops
	// a hostile server the operator also talks to from relaying their
	// signed calls here: an envelope aimed elsewhere names elsewhere.
	URL string
	// Version and Agent answer the status verb: the server's build and the
	// --as name its grants match against. Agent is also what the grant,
	// consent and lock verbs answer for: the grants naming it, the calls
	// parked under it, and the locks on it.
	Version string
	Agent   string
	// Stderr is where refusal reasons and the per-call operator log line go;
	// nil discards both.
	Stderr io.Writer
	// NonceTTL overrides the challenge lifetime; zero means operator.NonceTTL.
	// It exists for tests, like RemoteOptions.ShutdownGrace.
	NonceTTL time.Duration
	// Prepare and Revoke implement the grant-mutation verbs, wired from the
	// app layer out of builtin/grant — the kv.Reveal pattern: "this server
	// mutates grants for operators" is a line somebody typed, never a
	// transitive import. nil leaves the verb unoffered, refused post-auth
	// with a message naming what the server was started without. Both are
	// built with Agent and act on that agent's grants alone, as Pending and
	// Answer act on its parked calls.
	Prepare func(spec operator.IssueSpec, label string) (operator.Prepared, *view.Error)
	Revoke  func(spec operator.RevokeSpec, write bool) (operator.RevokeOutcome, *view.Error)
	// LetsOn says which of the calls that wait for an answer a grant lets on:
	// the lines that name them while it is not issued, and by after, once it
	// is, which of them no longer wait. In two steps because a call is off the
	// queue a moment after the grant that covers it is written, so what waits
	// has to be read before that. Wired like Prepare, whose drafts it is asked
	// about; nil leaves both verbs saying nothing of the queue.
	//
	// Asked only with Consent (letsOn): what it answers is the queue, down to
	// the arguments an agent sent. locked is whether this server holds the calls
	// of an agent, or of the credential one came with, to a lock: it knows of
	// locks whose file is gone (lockdown.Pin), and a call that one holds goes on
	// by no grant.
	LetsOn func(g grant.Grant, locked func(agent, credential string) bool) (would string, after func(context.Context) (string, []view.Error))
	// Pending and Answer implement the consent verbs, wired the same way
	// from builtin/agent: listing the queue and answering one parked call,
	// each attributed to the enrolled operator the envelope verified.
	Pending func() (operator.ConsentList, *view.Error)
	Answer  func(spec operator.AnswerSpec, label string) (operator.AnswerOutcome, *view.Error)
	// Artifact is the registry's lookup of the plugin answering for a
	// namespace now (registry.Artifact), wired from the app layer: the
	// grant.list verb judges each grant's plugin build against it and sends
	// the verdict beside the grant (operator.GrantList.Artifacts). nil sends
	// none, which the operator's roster shows as unknown — the answer a
	// server older than the verdict gives.
	Artifact func(namespace string) (string, bool)
	// Consent says whether this process itself parks calls (--consent).
	// The consent verbs refuse without it, and the gate is load-bearing
	// rather than tidy: the queue on disk is machine-global — several
	// servers, one operator's attention — while a roster is one server's
	// trust decision. Without this, enrolling an operator on any server of
	// this uid would quietly make them an answerer for every co-resident
	// server's questions, under this process's policy context instead of
	// the asking server's. The stage-3 security review's one held finding.
	Consent bool
}

// NewOperatorHandler builds the channel's handler, to be mounted by Serve
// under /operator/v1/. Patterns carry the full path because the mount does
// not strip the prefix.
func NewOperatorHandler(cfg OperatorConfig) http.Handler {
	h := &operatorHandler{cfg: cfg, nonces: operator.NewNonces(cfg.NonceTTL), locks: lockdown.NewPin(), reads: map[string]time.Time{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /operator/v1/challenge", h.challenge)
	mux.HandleFunc("POST /operator/v1/call", h.call)
	return operatorChannel{Handler: mux, url: cfg.URL}
}

// operatorChannel is the channel's handler with the URL operators reach it at, one of the
// names Serve answers for.
type operatorChannel struct {
	http.Handler
	url string
}

type operatorHandler struct {
	cfg    OperatorConfig
	nonces *operator.Nonces
	locks  *lockdown.Pin

	mu sync.Mutex
	// reads is when each key last made each read, for goesOn.
	reads map[string]time.Time
}

// readsApart is how long a key has to leave a read alone for the next one to be logged again.
// A variable, so that a test need not wait.
var readsApart = time.Minute

// goesOn is whether a verified call is one more of a read its key keeps making.
//
// `rta agent watch` looks at the queue every three seconds for as long as it is open, and a
// dashboard at the status: a line for each buried what the log is read for, a refusal and a
// change among them. The first says that somebody looks, and it is said again once they have
// stopped for a while. One that is refused is said each time (call): a key that was locked or
// ran out while it looked is what the log is read for. No key that is not enrolled gets here,
// so neither does the map grow.
func (h *operatorHandler) goesOn(fingerprint, verb string) bool {
	if !operator.RoleRead.Allows(verb) {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now, key := time.Now(), fingerprint+" "+verb
	last, known := h.reads[key]
	h.reads[key] = now
	return known && now.Sub(last) < readsApart
}

func (h *operatorHandler) logf(format string, args ...any) {
	if h.cfg.Stderr != nil {
		fmt.Fprintf(h.cfg.Stderr, "rta: operator: "+format+"\n", args...)
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

type errorBody struct {
	Error *view.Error `json:"error"`
}

// refuse answers an unauthenticated caller: one generic body whatever
// actually failed, the real reason on stderr — the discipline Compose
// documents, for the same reason.
func (h *operatorHandler) refuse(w http.ResponseWriter, why string) {
	h.logf("request refused: %s", why)
	writeJSON(w, http.StatusUnauthorized, errorBody{
		Error: view.Errorf("core.operator.refused", "operator request refused"),
	})
}

// quoted is what a caller sent of itself, as a line of the log says it: at most n bytes
// of it, cut before it is quoted, since quoting spells some bytes with four. The caller
// chooses the text, and the listener takes a megabyte of it from anybody.
func quoted(sent string, n int) string { return strconv.Quote(agentlog.Clip(sent, n)) }

// maxClaim is the most of a fingerprint or of a verb that is logged. The real ones
// fit whole. A signature that holds bounds neither: an enrolled key signs any verb.
const maxClaim = 64

func (h *operatorHandler) challenge(w http.ResponseWriter, _ *http.Request) {
	nonce, err := h.nonces.Issue()
	if err != nil {
		h.logf("issuing a challenge: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorBody{
			Error: view.Errorf("core.operator.challenge", "this server could not mint a challenge"),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"nonce": nonce})
}

func (h *operatorHandler) call(w http.ResponseWriter, r *http.Request) {
	var env operator.Envelope
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, operator.MaxEnvelope))
	if err != nil {
		h.refuse(w, fmt.Sprintf("reading the body: %v", err))
		return
	}
	if err := json.Unmarshal(body, &env); err != nil {
		h.refuse(w, fmt.Sprintf("the body does not parse as an envelope: %v", err))
		return
	}
	// The challenge is checked first, from its own MAC, and spent only once
	// the signature has verified (operator.Nonces says why): what a
	// stranger sends costs this server a MAC and a verify, and leaves
	// nothing behind.
	if _, fresh := h.nonces.Fresh(env.Nonce); !fresh {
		h.refuse(w, fmt.Sprintf("nonce not honoured (expired, or not minted by this server) for fingerprint %s",
			quoted(env.Fingerprint, maxClaim)))
		return
	}
	id, ok := h.cfg.Roster.Verify(env, h.cfg.URL)
	if !ok {
		h.refuse(w, fmt.Sprintf("signature rejected for fingerprint %s, verb %s — a valid-looking envelope "+
			"may have been signed for a different server than %q",
			quoted(env.Fingerprint, maxClaim), quoted(env.Verb, maxClaim), h.cfg.URL))
		return
	}
	if !h.nonces.Spend(env.Nonce) {
		h.refuse(w, fmt.Sprintf("nonce already spent: a replay of a call %s (%s) made, verb %s",
			id.Label, env.Fingerprint, quoted(env.Verb, maxClaim)))
		return
	}
	// From here it is somebody, whose answer is not cut off to make room.
	defer keepConn(r.Context(), "operator "+id.Label)()
	called := func() { h.logf("%s (%s) called %s", id.Label, env.Fingerprint, quoted(env.Verb, maxClaim)) }
	goesOn := h.goesOn(env.Fingerprint, env.Verb)
	if !goesOn {
		called()
	}
	// The row is written before the response leaves, never in a defer
	// after it: a mutation the caller has seen acknowledged must already
	// be in the record, or a crash between the two acknowledges an action
	// history never shows. The bridge has the same ordering — its record
	// runs before the handler returns the result to the SDK.
	rec := h.mutationEntry(env, id.Label)
	status, answer := h.answer(env, id, rec)
	if goesOn && status != http.StatusOK {
		called()
	}
	if rec != nil {
		record(h.logf, rec.Entry)
	}
	// After the row and not in the verb: the look takes up to two seconds, and
	// in the verb the row of a grant that stands came behind those of the calls
	// it let on, or not at all from a server that stopped in between. For as
	// long as whoever asked is there, and beside every other call: nothing is
	// held here.
	if out, ok := answer.(issuedGrant); ok {
		answer = out.looked(r.Context())
	}
	writeJSON(w, status, answer)
}

// issuedGrant is VerbGrantIssue's answer up to the look at the queue, which call
// takes once the grant is on the record. after is nil where nothing is said of it.
type issuedGrant struct {
	grant grant.Grant
	after func(context.Context) (string, []view.Error)
}

func (g issuedGrant) looked(ctx context.Context) operator.IssueOutcome {
	out := operator.IssueOutcome{Grant: g.grant}
	if g.after != nil {
		out.GoesOn, out.Warnings = g.after(ctx)
	}
	return out
}

// answer runs one verified call, classifying the outcome into the wire
// answer and — when rec is non-nil — the ledger row.
func (h *operatorHandler) answer(env operator.Envelope, id operator.Identity,
	rec *row) (int, any) {
	label := id.Label
	// The frozen check sits past the signature and before everything else,
	// the role gate included: a locked operator key gets no verb at all,
	// which is what makes locking the answer to a compromised key that
	// beats editing the roster and restarting. Post-auth, so the named
	// operator is owed the real reason — including the note whoever locked
	// them wrote for exactly this moment.
	// By the key that signed as well as by the label: the one Verify checked the
	// signature with, since the envelope's fingerprint may be two keys'.
	if l, alarm := h.locks.Frozen(lockdown.KindOperator, label, id.Key); l != nil || alarm != "" {
		if alarm != "" {
			h.logf("%s", alarm)
		}
		if l != nil {
			// A lock nobody placed (Lock.Held) is not one another operator can
			// lift: it is the lock file that does not verify, which only
			// the person at the machine can look at.
			verr := lockdown.Refusal(l)
			if !l.Held() {
				verr = h.lockedKey(*l)
			}
			refusedBy(rec, verr)
			return http.StatusForbidden, errorBody{Error: verr}
		}
	}
	// Expiry sits beside the lock and shares its temperament: the roster
	// row said in advance when this enrollment stops, and the comparison
	// happens here per call, so the date takes effect on a running server
	// with no restart — the one roster edit that does. After the lock,
	// because a locked key's note is the incident context and outranks a
	// calendar; before the role gate, because an expired read key is as
	// gone as an expired full one.
	if id.Expired(time.Now()) {
		when := id.Expires.Format("2006-01-02")
		verr := view.Errorf("core.operator.expired",
			"this operator key's enrollment expired on %s", when).
			WithHint("re-enrollment is a roster edit: whoever holds the --operators file removes " +
				"or re-dates this key's line and restarts the server")
		refusedBy(rec, verr)
		return http.StatusForbidden, errorBody{Error: verr}
	}
	start := time.Now()
	res, verr := h.dispatch(env, id)
	if verr != nil {
		if rec != nil {
			// statusFor already sorts the channel's errors into "this server
			// working as configured" and "unexpected failure", and the ledger's
			// Refused/Failed split is the same line: a 4xx is a gate saying no
			// (the zero outcome, plus the reason), a 500 is a verb that was
			// allowed and whose work went wrong.
			if statusFor(verr.Code) == http.StatusInternalServerError {
				failedBy(rec, verr)
				rec.Auth = agentlog.Operator
				rec.Millis = time.Since(start).Milliseconds()
			} else {
				refusedBy(rec, verr)
			}
		}
		// Past the signature the caller is a named operator, and owed the
		// real error — this is their server misbehaving, not a stranger
		// probing it.
		return statusFor(verr.Code), errorBody{Error: verr}
	}
	if rec != nil {
		rec.Outcome, rec.Auth = agentlog.Ran, agentlog.Operator
		rec.Millis = time.Since(start).Milliseconds()
	}
	return http.StatusOK, res
}

// mutationEntry opens the ledger row for a verb that changes something,
// nil for everything else — which is the recording rule in one line. The
// channel's mutations are what the rest of the record is read against: a
// revoked grant explains the refusals after it, an issued one the calls it
// covers, an answered consent is the other half of the agent row marked
// auth=approved, and a lock explains a principal going quiet — so who did
// each belongs in the same sealed file, not only in stderr scrollback.
// Reads stay off the record because a watching dashboard polls them, and
// at one status call every few seconds a recorded poll is real history
// churned out of the ledger's retention.
//
// Opened only past Verify, so every row names an enrolled key. The route
// is reachable unauthenticated, and a stranger who could write rows by
// POSTing garbage would hold a disk-filling primitive against the one
// file that must outlive an incident. An enrolled key that is locked or
// role=read still writes its refused attempts — that is the incident
// evidence the row exists to keep, and the accepted edge of it: a key
// worth distrusting can still add rows until the roster edit that
// un-enrolls it, the same standing every bearer holder has against the
// bridge's own recording.
//
// Cap carries the verb under an "operator." prefix because the bare verb
// names collide with builtin capability IDs — grant.revoke is also a
// capability an agent can probe over MCP, and its refused row must not be
// grep-identical to an operator actually revoking.
//
// The zero outcome is the bridge's: Refused/Blocked, "refused before
// anything could authorize it", flipped only by the paths that allow.
func (h *operatorHandler) mutationEntry(env operator.Envelope, label string) *row {
	args, records, mutates := mutationArgs(env)
	if !mutates {
		return nil
	}
	// No verb takes a secret, so nothing here is one by its declaration, and what is masked is
	// what a scope that is an address holds: as a call's is, in the row's own sentence as well.
	var none plugin.Capability
	rec := &row{Entry: agentlog.Entry{
		Cap:        "operator." + env.Verb,
		Agent:      h.cfg.Agent,
		Credential: grant.FromOperatorPrefix + label,
		Outcome:    agentlog.Refused,
		Auth:       agentlog.Blocked,
		Args:       auditArgs(none, args),
	}}
	for _, record := range records {
		rec.Records = append(rec.Records, maskedString(record))
	}
	rec.sent(none, args)
	return rec
}

// mutationArgs decodes what a mutation verb asked for into the ledger's
// args column, and answers whether the verb mutates at all.
//
// It also answers the records the verb names — a grant issued or revoked on
// a scope — for the row's records (agentlog.Entry.Records), exactly as the
// payload spelled them: not cleaned, unlike the scope argument beside them,
// because a grant's scope is compared byte for byte, and cleaning drops the
// zero-width, direction and tag characters. An issue on "prod/db" and a
// zero-width space, which grants nothing on the bare key, was recorded as
// scope=prod/db, the one record it did not name; the bridge keeps a call's
// records the same way (namedRecords). A scope is never a credential and can
// hold one, in an address, and is masked where the row is made of it
// (mutationEntry), as a call's is.
//
// Decoded beside dispatch rather than threaded through it — a second
// unmarshal of a small payload buys every case staying untouched. Only
// named fields are copied, never the raw payload: the payload is
// caller-controlled JSON and a ledger line is read back by people in
// terminals and by agents grepping it, so what reaches it gets the same
// selected, cleaned treatment auditArgs gives a tool call's arguments. A
// mutation payload that does not decode still records the attempt, with
// no arguments — dispatch is about to refuse it and the row carries that
// reason.
//
// A dry-run revoke is the one mutation verb that changes nothing, and it
// is skipped for the reads' reason: it is a preview.
func mutationArgs(env operator.Envelope) (args map[string]any, records []string, mutates bool) {
	args = map[string]any{}
	switch env.Verb {
	case operator.VerbGrantRevoke:
		var spec operator.RevokeSpec
		if err := json.Unmarshal(env.Payload, &spec); err != nil {
			return nil, nil, true
		}
		if spec.DryRun {
			return nil, nil, false
		}
		if spec.All {
			args["all"] = true
		}
		// Recorded, or the row reads as the wider revoke: a revoke naming
		// no record takes back every record's grant, and the exact one only
		// the grant naming none.
		if spec.Exact {
			args["exact"] = true
		}
		putArg(args, "target", spec.Target)
		putArg(args, "scope", spec.Scope)
		records = namedRecord(spec.Scope)
		putArg(args, "profile", spec.Profile)
		putArg(args, "agent", spec.Agent)
		putArg(args, "role", spec.Role)
	case operator.VerbGrantIssue:
		var g grant.Grant
		if err := json.Unmarshal(env.Payload, &g); err != nil {
			return nil, nil, true
		}
		putArg(args, "target", g.Target)
		putArg(args, "scope", g.Scope)
		records = namedRecord(g.Scope)
		putArg(args, "profile", g.Profile)
		putArg(args, "agent", g.Agent)
	case operator.VerbConsentAnswer:
		var spec operator.AnswerSpec
		if err := json.Unmarshal(env.Payload, &spec); err != nil {
			return nil, nil, true
		}
		putArg(args, "id", spec.ID)
		args["allow"] = spec.Allow
	case operator.VerbLockAdd:
		var spec operator.LockSpec
		if err := json.Unmarshal(env.Payload, &spec); err != nil {
			return nil, nil, true
		}
		putArg(args, "kind", spec.Kind)
		putArg(args, "name", spec.Name)
		putArg(args, "note", spec.Note)
		putArg(args, "ttl", spec.TTL)
	case operator.VerbLockRm:
		var spec operator.LockRmSpec
		if err := json.Unmarshal(env.Payload, &spec); err != nil {
			return nil, nil, true
		}
		putArg(args, "kind", spec.Kind)
		putArg(args, "name", spec.Name)
	default:
		return nil, nil, false
	}
	if len(args) == 0 {
		args = nil
	}
	return args, records, true
}

// namedRecord is the records a scope names: itself, exactly, or none for
// the empty scope a grant on a whole capability carries.
func namedRecord(scope string) []string {
	if scope == "" {
		return nil
	}
	return []string{scope}
}

// OperatorLedgerCaps is every capability ID the operator channel can
// write into the agent ledger — "operator." plus each mutation verb —
// derived from mutationArgs rather than restated, so it cannot drift
// from what is actually recorded. internal/app's reservation test walks
// it against the real registry: these IDs live inside the operator
// builtin's namespace, and a capability registered under one of them
// would make an agent's probe grep-identical to an enrolled operator's
// action in the sealed record.
func OperatorLedgerCaps() []string {
	var out []string
	for _, v := range operator.Verbs() {
		if _, _, mutates := mutationArgs(operator.Envelope{Verb: v, Payload: []byte("{}")}); mutates {
			out = append(out, "operator."+v)
		}
	}
	return out
}

// putArg records one string field, skipping empties so rows stay as tight
// as the specs that made them. Exactly as it arrived, and masked where the row
// is made of it (mutationEntry): every value here crossed the network inside a
// payload rta did not write, and the row says what the operator's request
// carried, which a cleaned copy would not (see auditArgs).
func putArg(args map[string]any, key, val string) {
	if val == "" {
		return
	}
	args[key] = val
}

// statusFor sorts a dispatch refusal into its HTTP class — and, because
// answer derives the ledger's Refused/Failed split from it, into the
// record's vocabulary too: a 4xx row is Refused, a 500 is Failed. One
// classifier for both readers is deliberate; drifting apart is how a
// probe pages the on-call while its ledger row claims the work merely
// errored.
//
// The named codes are this server working as configured — a role outside
// its allowlist, a verb it does not offer, a submission failing a stated
// expectation — and a read-only monitoring key hitting them must not page
// whoever watches this server's error rate as if the server were failing.
// The vocabulary reaches into the wired packages because the verbs do:
// grant grammar, the guard's signature gate, the consent answer's tamper
// defenses all refuse through here. Anything unnamed stays 500, because
// an unexpected failure is exactly what error rates exist to surface —
// which also means a new refusal code lands there until it is named
// here: the direction that alarms rather than hides. The client is
// deliberately status-agnostic (it reads the view.Error in the body), so
// the HTTP class is for the middleboxes and dashboards that never parse
// rta's own vocabulary.
func statusFor(code string) int {
	switch code {
	// Authorization and policy saying no — the guard refusing a submitted
	// grant's signature included, and the two consent tamper defenses (a
	// rewritten queue entry, a digest that no longer matches what the
	// operator's screen showed), which refuse the answer precisely
	// because the thing being answered is not what was read.
	case "core.operator.role", "core.operator.consent", "core.operator.verb", "core.operator.guard",
		"core.operator.lock.scope", "core.lock.operator",
		"grant.policy.refused", "core.grant.guard.unsigned", "core.grant.guard.forged",
		"agent.request.tampered", "agent.answer.failed":
		return http.StatusForbidden
	// The request itself is the problem: malformed, mis-addressed, or
	// naming something that is not there to act on.
	case "core.operator.payload", "core.lock.kind", "core.lock.ttl", "core.lock.name", "core.lock.note",
		"grant.notarget", "agent.request.unknown", "agent.answer.elsewhere":
		return http.StatusBadRequest
	}
	// Families matched by prefix because they grow at their source: a new
	// checkSubmitted expectation, or a new grammar rule in the grant
	// package, is classified the day it is written instead of paging as a
	// server error until somebody notices.
	if strings.HasPrefix(code, "core.operator.issue.") ||
		strings.HasPrefix(code, "grant.agent.") ||
		strings.HasPrefix(code, "grant.exact.") ||
		strings.HasPrefix(code, "grant.scope.") {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

// lockedKey is what the operator whose key l holds is told.
func (h *operatorHandler) lockedKey(l lockdown.Lock) *view.Error {
	msg := "this operator key is locked on this server"
	if l.Note != "" {
		msg += ": " + l.Note
	}
	lift := "a person at this server's machine lifts it with `" + l.LiftCall(plugin.SurfaceCLI) + "`"
	if h.placedHere(l) {
		lift = "another full operator lifts it with `" + l.LiftCall(plugin.SurfaceCLI,
			plugin.Arg{Name: "server", Value: plugin.Placeholder("name")}) +
			"`, or a person at the machine runs it without the server"
	}
	return view.Errorf("core.lock.operator", "%s", msg).WithHint(lift)
}

func (h *operatorHandler) dispatch(env operator.Envelope, id operator.Identity) (any, *view.Error) {
	label := id.Label
	asker := lockdown.Asker{Label: label, Key: id.Key, Refused: h.lockedKey, May: h.mayLift}
	// The role gate comes before everything, the unknown-verb answer
	// included: what a read-only key may do is a closed list, and the
	// refusal names that list rather than reasoning about a verb this
	// build may never have heard of. Past the signature this is a named
	// operator owed the real reason — the roster's own restriction on
	// their key is nothing the uniform refusal body exists to withhold.
	if !id.Role.Allows(env.Verb) {
		return nil, view.Errorf("core.operator.role",
			"this key is enrolled role=read on this server — status, grant.list, consent.list and "+
				"lock.list are what that covers, and %q is not among them", env.Verb).
			WithHint("a roster line without the annotation enrolls a full operator; edit the server's " +
				"--operators file and restart it")
	}
	switch env.Verb {
	case operator.VerbStatus:
		return operator.Status{
			Version:          h.cfg.Version,
			Agent:            h.cfg.Agent,
			GuardOn:          guard.Enabled(),
			GuardFingerprint: guard.Fingerprint(),
			Operators:        h.cfg.Roster.Operators(),
		}, nil
	case operator.VerbGrantList:
		stored, verr := grant.Load()
		if verr != nil {
			return nil, verr
		}
		// This server's own agent's grants, and no other's: see the scope
		// rule above ownAgent. The rest authorize nothing here.
		grants := stored[:0]
		for _, g := range stored {
			if g.Agent == h.cfg.Agent {
				grants = append(grants, g)
			}
		}
		list := operator.GrantList{Grants: grants, Suppressed: grant.SuppressedFor(h.cfg.Agent)}
		// Judged here, by this server's registry, because the plugins that
		// answer are this server's and the operator reading the roster is
		// on another machine: the same verdict this machine's own grant
		// list marks and the gate refuses by.
		if h.cfg.Artifact != nil {
			list.Artifacts = make([]grant.ArtifactState, len(grants))
			for i, g := range grants {
				list.Artifacts[i] = g.ArtifactFrom(h.cfg.Artifact)
			}
		}
		return list, nil
	case operator.VerbGrantRevoke:
		if h.cfg.Revoke == nil {
			return nil, verbUnoffered(env.Verb)
		}
		var spec operator.RevokeSpec
		if err := json.Unmarshal(env.Payload, &spec); err != nil {
			return nil, badPayload(env.Verb, err)
		}
		return h.cfg.Revoke(spec, !spec.DryRun)
	case operator.VerbGrantPrepare:
		if h.cfg.Prepare == nil {
			return nil, verbUnoffered(env.Verb)
		}
		// Preparation is refused outright unless this machine's guard is in
		// remote mode: an issued grant must carry a signature loadAll will
		// honour, and only a remote guard honours an operator's. Said at
		// prepare time — before the operator signs anything — because "your
		// signed grant was refused" is the wrong first message for a server
		// that was simply never provisioned for issuance.
		if !guard.Remote() {
			return nil, view.Errorf("core.operator.guard",
				"this server's guard does not trust remote operators, so nothing you sign would be honoured").
				WithHint("on the server: `rta grant guard remote <roster>` enrolls the operator keys; " +
					"revocation and listing work regardless")
		}
		var spec operator.IssueSpec
		if err := json.Unmarshal(env.Payload, &spec); err != nil {
			return nil, badPayload(env.Verb, err)
		}
		draft, verr := h.cfg.Prepare(spec, label)
		if verr != nil {
			return nil, verr
		}
		draft.GoesOn, _ = h.letsOn(draft.Grant)
		return draft, nil
	case operator.VerbGrantIssue:
		// The same precheck as prepare, for the same message-quality reason:
		// a caller who skipped prepare on a never-provisioned server should
		// hear about the provisioning step, not about signatures.
		if !guard.Remote() {
			return nil, view.Errorf("core.operator.guard",
				"this server's guard does not trust remote operators, so nothing you sign would be honoured").
				WithHint("on the server: `rta grant guard remote <roster> --url <canonical>` enrolls the " +
					"operator keys; revocation and listing work regardless")
		}
		var g grant.Grant
		if err := json.Unmarshal(env.Payload, &g); err != nil {
			return nil, badPayload(env.Verb, err)
		}
		if verr := h.checkSubmitted(g, label); verr != nil {
			return nil, verr
		}
		// grant.Issue re-runs the guard's own gate: the signature must verify
		// under an enrolled key, inside the store's lock, whoever the network
		// caller was — the checks above exist for better error messages and
		// tighter invariants, not as the enforcement.
		//
		// What waits is read ahead of it: the calls the grant lets on are off
		// the queue a moment after it is written.
		_, after := h.letsOn(g)
		if verr := grant.Issue(g, true); verr != nil {
			return nil, verr
		}
		return issuedGrant{g, after}, nil
	case operator.VerbConsentList:
		if verr := h.consentOffered(); verr != nil {
			return nil, verr
		}
		if h.cfg.Pending == nil {
			return nil, verbUnoffered(env.Verb)
		}
		return h.cfg.Pending()
	case operator.VerbConsentAnswer:
		if verr := h.consentOffered(); verr != nil {
			return nil, verr
		}
		if h.cfg.Answer == nil {
			return nil, verbUnoffered(env.Verb)
		}
		var spec operator.AnswerSpec
		if err := json.Unmarshal(env.Payload, &spec); err != nil {
			return nil, badPayload(env.Verb, err)
		}
		out, verr := h.cfg.Answer(spec, label)
		if verr != nil || !spec.Allow {
			return out, verr
		}
		// From this process's own pin, which is what the released call meets next, and
		// not from the file: a pin remembers locks whose file is gone (lockdown.Pin).
		locks, alarm := h.locks.Covering(h.cfg.Agent, out.Credential)
		if alarm != "" {
			h.logf("%s", alarm)
		}
		out.Locks = locks
		return out, nil
	case operator.VerbLockList:
		locks, verr := lockdown.Load()
		if verr != nil {
			return nil, verr
		}
		mine := locks[:0]
		for _, l := range locks {
			if h.lockApplies(l) {
				mine = append(mine, l)
			}
		}
		return operator.LockList{Locks: mine}, nil
	case operator.VerbLockAdd:
		// Dispatched directly rather than wired from the app layer like the
		// grant and consent verbs, for the same reason grant.list is: locks
		// are core state with no capability behind them, so there is no
		// builtin whose absence could leave the verb half-configured.
		var spec operator.LockSpec
		if err := json.Unmarshal(env.Payload, &spec); err != nil {
			return nil, badPayload(env.Verb, err)
		}
		l, verr := lockdown.Build(spec.Kind, spec.Name, spec.Note, spec.TTL, grant.FromOperatorPrefix+label)
		if verr != nil {
			return nil, verr
		}
		// The key is this roster's to say, and never the client's: LockSpec has no
		// field for one.
		if key, enrolled := h.cfg.Roster.Keys()[l.Name]; enrolled && l.Kind == lockdown.KindOperator {
			l.Keys = []string{key}
		}
		if !h.ownAgent(l) && !l.MachineWide() && len(l.Keys) == 0 {
			return nil, lockScope(l, "lock")
		}
		l.Via = h.cfg.URL
		stands, verr := lockdown.AddAs(asker, l)
		if verr != nil {
			return nil, verr
		}
		if stands != nil {
			return nil, lockStands(*stands)
		}
		return l, nil
	case operator.VerbLockRm:
		var spec operator.LockRmSpec
		if err := json.Unmarshal(env.Payload, &spec); err != nil {
			return nil, badPayload(env.Verb, err)
		}
		kind, verr := lockdown.CheckKind(spec.Kind)
		if verr != nil {
			return nil, verr
		}
		lifted, left, verr := lockdown.RemoveAs(asker, kind, spec.Name)
		if verr != nil {
			return nil, verr
		}
		if len(lifted) == 0 && slices.ContainsFunc(left, func(l lockdown.Lock) bool { return l.Kind == kind && l.Name == spec.Name }) {
			return nil, lockScope(lockdown.Lock{Kind: kind, Name: spec.Name}, "lift")
		}
		out := operator.LockRmOutcome{Removed: len(lifted) > 0}
		key, enrolled := h.cfg.Roster.Keys()[spec.Name]
		for _, l := range left {
			if kind == lockdown.KindOperator && enrolled && l.HoldsOperator(spec.Name, key) ||
				kind != lockdown.KindOperator && l.Kind == lockdown.KindAgent && l.Name == lockdown.Everyone {
				out.Standing = append(out.Standing, l)
			}
		}
		return out, nil
	default:
		return nil, view.Errorf("core.operator.verb",
			"this server does not answer %q — its rta may be older than your client", env.Verb).
			WithHint("`rta operator status --server <name>` reports the server's version")
	}
}

// checkSubmitted holds a submitted grant to the shape prepare produced:
// attributed to the operator actually submitting it, timestamped by a clock
// this server agrees with, and within every ceiling. None of it replaces
// Issue's own signature check — it turns "refused" into a sentence naming
// which expectation broke.
func (h *operatorHandler) checkSubmitted(g grant.Grant, label string) *view.Error {
	if g.Sig == "" {
		return view.Errorf("core.operator.issue.unsigned",
			"the submitted grant carries no signature — sign what prepare returned, unchanged")
	}
	// The consumption bookkeeping is deliberately outside the signed
	// authority — the server rewrites it per counted call — which makes it
	// the one part of the struct a network caller could pre-load: a grant
	// signed with maxUses 1 arriving with Uses -1000000 would read as
	// tightly budgeted to every reviewer and spend a million times. Refused,
	// never zeroed: "sign what prepare returned, unchanged" is the contract.
	if g.Uses != 0 || len(g.Recent) != 0 || g.MaxUses < 0 {
		return view.Errorf("core.operator.issue.bookkeeping",
			"the submitted grant pre-loads its own consumption bookkeeping — sign what prepare returned, unchanged")
	}
	// The grammar checks prepare ran, re-run on submission: what they refuse
	// would be stored dead (fail closed) except the agent name, whose only
	// power is to *render* — a homoglyph agent column is exactly the
	// lookalike-row deception CheckAgent exists to kill, and one enrolled
	// operator must not be able to plant it against another's review.
	if verr := grant.CheckAgent(g.Agent); verr != nil {
		return verr
	}
	if verr := grant.CheckScope(g.Scope); verr != nil {
		return verr
	}
	if bound := guard.BoundServer(); g.Server != bound {
		return view.Errorf("core.operator.issue.server",
			"the submitted grant is bound to %q, and this server answers for %q", g.Server, bound)
	}
	// Prepare refuses another agent's grant first (grantcap.PrepareRemote);
	// this is the same rule held against a submission that skipped it. The
	// guard's signing set is the machine's, so its signature alone would
	// honour a grant for any agent here.
	if g.Agent != h.cfg.Agent {
		verr := view.Errorf("core.operator.issue.agent",
			"the submitted grant is for the agent %q, and this server answers for %q alone", g.Agent, h.cfg.Agent)
		if g.Agent != "" {
			verr = verr.WithHint("issue it through the server that runs as " + g.Agent + ", or at that machine's terminal")
		}
		return verr
	}
	if g.From != grant.FromOperatorPrefix+label {
		// The attribution is part of the signed authority, so an operator
		// cannot submit a grant prepared for — and signed by — someone else
		// and have the audit trail name the wrong person.
		return view.Errorf("core.operator.issue.from",
			"the submitted grant is attributed to %q, and this call was made by %q", g.From,
			grant.FromOperatorPrefix+label)
	}
	now := time.Now()
	if skew := now.Sub(g.Issued); skew < -2*time.Minute || skew > 2*time.Minute {
		return view.Errorf("core.operator.issue.skew",
			"the grant's issue time is %s from this server's clock — prepare, sign and submit "+
				"in one flow, and check both machines' clocks", skew.Round(time.Second)).
			WithHint("Retryable: run the command again")
	}
	if !g.Expires.After(now) {
		return view.Errorf("core.operator.issue.expired", "the submitted grant is already expired")
	}
	// The ceiling cannot rewrite a signed authority the way parseTTL clamps
	// a requested one, so anything over it is refused whole — prepare
	// already clamps, which makes this reachable only by bypassing prepare.
	// Both bounds apply, tightest first: rta's own absolute maximum, and the
	// team policy's if one stands (ClampTTL knows only the latter).
	limit := grant.MaxTTL
	if tighter, changed, _ := grant.ClampTTL(limit); changed {
		limit = tighter
	}
	if window := g.Expires.Sub(g.Issued); window > limit {
		return view.Errorf("core.operator.issue.ttl",
			"the submitted grant outlives this server's ceiling (%s allowed)", limit)
	}
	return grant.CheckCeiling(g.Target, g.Scope, g.Profile)
}

// The lock verbs act on what is this server's. The lock file is every
// server's of this account, while a roster is one server's trust decision —
// the consent verbs' reason (OperatorConfig.Consent), and it held for the
// locks too: an operator enrolled on staging lifted the lock the terminal had
// placed on prod's agent, or on one of prod's operator keys, and read every
// lock on the machine. Its own agent is a server's to lock and to lift, whoever
// placed the lock. A lock on every agent or on a credential is machine-wide, and
// it applies here as much as anywhere, so it may be placed through any server
// and is lifted only through the one that placed it, or at the terminal.
//
// So is a lock on an operator, which a server places on the operators of its
// roster. The label was the whole of what one held and of who might lift it, and
// it is one roster's word: with a `tobi` in both, whose keys differ, staging let
// go the key prod had locked. The lock holds the key (lockdown.Lock.Keys), so it
// follows the key to every server that enrolls it, and a roster that has the
// label too says nothing of it.
//
// Placing a lock replaces the one on the same principal, so it is held to the
// rule of lifting (mayLift): a lock of one second placed over the terminal's
// open-ended one ended it a second later, and was staging's to lift at once.
// On an operator it goes beside the ones placed elsewhere (lockdown.Lock.replaces).
//
// The grant file is the same kind of file, and the grant verbs answer for this
// server's own agent alone: grant.list shows the grants naming it, and
// prepare, issue and revoke refuse a grant naming another. A grant's agent is
// matched exactly, with no wildcard (grant.Grant.Agent), so a grant naming
// another agent authorizes nothing here, and listing one handed staging's
// operator a map of prod's records and agents. There is no machine-wide grant
// to carve out the way a lock on every agent is carved out above.

// ownAgent reports whether l names this server's own agent.
func (h *operatorHandler) ownAgent(l lockdown.Lock) bool {
	return l.Kind == lockdown.KindAgent && h.cfg.Agent != "" && l.Name == h.cfg.Agent
}

// holdsOurs reports whether l holds an operator of this server's roster.
func (h *operatorHandler) holdsOurs(l lockdown.Lock) bool {
	for label, key := range h.cfg.Roster.Keys() {
		if l.HoldsOperator(label, key) {
			return true
		}
	}
	return false
}

// placedHere reports whether l was placed through this server's channel.
func (h *operatorHandler) placedHere(l lockdown.Lock) bool {
	return l.Via != "" && l.Via == h.cfg.URL
}

// mayLift reports whether this server's operators may end l, by lifting it or by
// placing another over it.
func (h *operatorHandler) mayLift(l lockdown.Lock) bool {
	return h.ownAgent(l) || h.placedHere(l)
}

// lockApplies reports whether l is one this server's operators are shown: what
// it placed, and what holds here whoever placed it: a lock on its agent, on an
// operator it enrolls, or on the whole machine.
func (h *operatorHandler) lockApplies(l lockdown.Lock) bool {
	return h.placedHere(l) || h.ownAgent(l) || h.holdsOurs(l) || l.MachineWide()
}

// lockScope refuses a lock that is not this server's, to place (verb "lock") or
// to lift.
func lockScope(l lockdown.Lock, verb string) *view.Error {
	through := "that runs that agent, or that enrolls that operator"
	if verb == "lift" {
		through = "that placed it, or that runs that agent"
	}
	return view.Errorf("core.operator.lock.scope",
		"the %s %q is not this server's to %s: its operators lock its own agent and the operators of its roster, "+
			"and any lock but one on that agent is lifted only through the server that placed it",
		l.Kind, l.Name, verb).
		WithHint(verb + " it at that machine's terminal, or through the server " + through)
}

// lockStands refuses a lock placed over l, which this server's operators may not
// lift. It names who placed l and through which server, since both are theirs to
// read: only a machine-wide lock gets here, and lock.list shows those (lockApplies).
func lockStands(l lockdown.Lock) *view.Error {
	return view.Errorf("core.operator.lock.scope",
		"%s is already locked (by %s), and that lock stands: this server may not lift it, so it may not replace it either",
		l.Said(), l.PlacedBy()).
		WithHint("it holds on this server too, and `" + plugin.SurfaceCLI.Call("lock.list",
			plugin.Arg{Name: "server", Value: plugin.Placeholder("name")}) + "` shows how long it stands; " +
			"change it at that machine's terminal, or through the server it was placed through")
}

// consentOffered is the guard.Remote() precheck's reasoning one verb
// family over: a server that parks nothing has nothing its operators
// should answer, so both consent verbs refuse before touching the
// machine-global queue — which may well hold *other* servers' questions,
// and those belong to the servers that asked them (see
// OperatorConfig.Consent for the full argument).
func (h *operatorHandler) consentOffered() *view.Error {
	if h.cfg.Consent {
		return nil
	}
	return view.Errorf("core.operator.consent",
		"this server was started without --consent, so nothing parks here and there is nothing to answer").
		WithHint("`rta mcp serve --http --operators <roster> --consent` is the shape that parks and answers")
}

// letsOn is OperatorConfig.LetsOn for an operator who is shown the queue, and
// nothing for one who is not. The queue is the machine's, so a server that parks
// nothing would name through a grant the calls that consentOffered keeps from
// its operators, with what each was called with.
func (h *operatorHandler) letsOn(g grant.Grant) (string, func(context.Context) (string, []view.Error)) {
	if h.cfg.LetsOn == nil || h.consentOffered() != nil {
		return "", nil
	}
	return h.cfg.LetsOn(g, func(agent, credential string) bool {
		locks, alarm := h.locks.Covering(agent, credential)
		if alarm != "" {
			h.logf("%s", alarm)
		}
		return len(locks) > 0
	})
}

func verbUnoffered(verb string) *view.Error {
	return view.Errorf("core.operator.verb",
		"this server was started without %q — the serve command did not wire it", verb)
}

func badPayload(verb string, err error) *view.Error {
	return view.Errorf("core.operator.payload", "decoding the %s payload: %v", verb, err)
}
