package mcp

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/notify"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/internal/textclean/glyph"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The two halves of the agent record that live on this surface: what gets written
// down about a call, and what happens when the gate refuses one and there
// is somebody who could say yes.

// refusedBy marks the entry refused, naming the gate in rta's own
// vocabulary — the code and the message in their own fields, because the
// code is what a later reader (or a SIEM rule) matches exactly and the
// message is what a person understands, and gluing them into one string
// made matching the stable half depend on the wording of the other.
func refusedBy(e *row, verr *view.Error) {
	if e == nil || verr == nil {
		return
	}
	e.Outcome, e.Code, e.Reason = agentlog.Refused, agentlog.Clip(verr.Code, maxCode), agentlog.Clip(e.kept(verr.Message), maxReason)
}

// row is the entry of a call while the call is being made, and what of the call the entry
// does not hold as it was sent.
//
// **A sentence about a call repeats what the call sent.** The gate names the record it has no
// grant for, a fence and a handler the value they refused, and such a sentence is kept beside
// the record and the argument that are kept masked. In a sentence there is no telling where
// an address with a / in its password ends, and there is no need to: the row knows the value.
type row struct {
	agentlog.Entry
	takes plugin.Capability
	holds map[string]any
	// at is when it is written, for a call that is refused.
	at rowPlace
	// paid is the tokens it cost before the call ran, for one that is paced.
	paid int
}

// sent tells the row what the call holds: the arguments it was sent with, or will run with.
// They are read once there is a sentence to keep, which there is of no call that ran.
func (e *row) sent(c plugin.Capability, values map[string]any) { e.takes, e.holds = c, values }

// maskedText is a value a call sent with a credential in it, and how it is kept.
type maskedText struct{ sent, kept string }

func (e *row) masked() []maskedText {
	secret := secretInputs(e.takes)
	var out []maskedText
	for name, v := range e.holds {
		if !secret[name] {
			out = append(out, maskedIn(v)...)
		}
	}
	// The longest first, so that one that holds another is not left with half of it.
	inorder.By(out, func(a, b maskedText) int {
		return cmp.Or(cmp.Compare(len(b.sent), len(a.sent)), cmp.Compare(a.sent, b.sent))
	})
	return out
}

// maskedIn is each string of a value that is not kept as it was sent.
func maskedIn(v any) []maskedText {
	switch t := v.(type) {
	case string:
		if kept := maskedString(t); kept != t {
			return []maskedText{{t, kept}}
		}
	case []string:
		var out []maskedText
		for _, s := range t {
			out = append(out, maskedIn(s)...)
		}
		return out
	case []any:
		var out []maskedText
		for _, s := range t {
			out = append(out, maskedIn(s)...)
		}
		return out
	}
	return nil
}

// kept is a sentence about the call as the row keeps it: without the credentials in what the
// call sent, and without any other.
func (e *row) kept(said string) string { return textclean.Credentials(e.withoutSent(said)) }

// withoutSent is said with what the call sent put as the row keeps it, in each spelling a
// sentence quotes a value in.
func (e *row) withoutSent(said string) string {
	for _, m := range e.masked() {
		said = strings.ReplaceAll(said, m.sent, m.kept)
		for _, quote := range []func(string) string{glyph.Quote, strconv.Quote} {
			said = strings.ReplaceAll(said, quote(m.sent), quote(m.kept))
		}
	}
	return said
}

// recordMasked reports whether a record the call names is kept masked, and so cannot be
// handed on as the name it is.
func (e *row) recordMasked() bool {
	return slices.ContainsFunc(e.masked(), func(m maskedText) bool { return slices.Contains(e.Records, m.kept) })
}

// maxReason and maxCode bound what a handler's error may put in a row. A
// message that echoes an argument echoes whatever size the caller chose,
// and the record must stay readable at its end whatever a caller sends.
const (
	maxReason = 1 << 10
	maxCode   = 128
)

// noted adds a sentence to the entry's Note, after what is there: two things can be
// true of one call that only the operator is told, and neither replaces the other.
//
// Every note a call can get once it has waited for an answer goes through here: an
// assignment would drop which call the approval went to, and the rows of the others
// say only that it went to one.
func noted(e *row, more string) {
	if e.Note != "" {
		more = e.Note + "; " + more
	}
	e.Note = agentlog.Clip(more, maxReason)
}

// failedBy is refusedBy's sibling for the other outcome: the call was
// allowed and the work broke.
func failedBy(e *row, verr *view.Error) {
	if e == nil || verr == nil {
		return
	}
	e.Outcome, e.Code, e.Reason = agentlog.Failed, agentlog.Clip(verr.Code, maxCode), agentlog.Clip(e.kept(verr.Message), maxReason)
}

// maxClientName bounds what a caller may write into every one of its own
// ledger rows. Long enough for "some-editor-extension 1.2.3-beta.4", short
// enough that a client cannot inflate the operator's record — the string is
// repeated on every entry, so an unbounded one is a disk-filling primitive
// handed out at the handshake.
const maxClientName = 64

// clientName is the name and version the caller announced for itself, cleaned
// and bounded.
//
// **Everything about this string is the client's claim**, so it is treated the
// way every other view of foreign data is: run through textclean.Terminal,
// because it is read back by a person on a terminal and an MCP client is free
// to call itself "\x1b]8;;http://evil\x07vault\x1b]8;;\x07". Truncated rather
// than refused — a hostile clientInfo is not a reason to fail a call, it is a
// reason for the record to be readable afterwards.
//
// It authorizes nothing. See agentlog.Entry.Client.
func clientName(req *sdk.CallToolRequest) string { return implementationName(req.ClientInfo()) }

// implementationName is the client's announced name and version, cleaned for
// a terminal and bounded, from the handshake or from a call.
func implementationName(info *sdk.Implementation) string {
	if info == nil {
		return ""
	}
	name := textclean.Terminal(strings.TrimSpace(info.Name))
	if v := textclean.Terminal(strings.TrimSpace(info.Version)); name != "" && v != "" {
		name += " " + v
	}
	if len(name) > maxClientName {
		// Cut on a rune boundary: a byte-slice through a multi-byte character
		// puts invalid UTF-8 into a sealed file, where it stays forever.
		for len(name) > maxClientName {
			_, size := utf8.DecodeLastRuneInString(name)
			name = name[:len(name)-size]
		}
		name += "…"
	}
	return name
}

// maxCredentialName mirrors maxClientName: a token's own label crosses a
// trust boundary (an operator's file over the static-token path, an external
// IdP's subject claim over the OIDC one) into a sealed, permanent log, so it
// gets the same bound rather than a second, unexamined assumption that it is
// well-behaved.
const maxCredentialName = 64

// credentialSuffixLen is how many bytes of a hash of the *full* value are
// appended, as hex, when credentialName has to cut a name down to
// maxCredentialName. A plain byte-slice truncation — the same one
// clientName uses — is fine for a client's self-reported display name,
// which authorizes nothing; it is not fine here, where two different real
// identities (most plausibly two long OIDC subjects) sharing the same
// 64-byte prefix would otherwise be written into the sealed audit trail as
// the byte-identical Credential value, silently merging two people into one
// row of the record.
const credentialSuffixLen = 5

// credentialName is which bearer credential authenticated this call, over
// HTTP — a static token's label or an OIDC subject — or "" over stdio, where
// there is no bearer identity on the wire to name. Neither built-in verifier
// can hand back an empty UserID for an authenticated call (LoadTokenFile
// rejects an empty label, OIDCVerifier rejects an empty --oidc-subject), so
// "" here means stdio and nothing else. See agentlog.Entry.Credential.
func credentialName(ctx context.Context) string {
	info := auth.TokenInfoFromContext(ctx)
	if info == nil || info.UserID == "" {
		return ""
	}
	name := textclean.Terminal(strings.TrimSpace(info.UserID))
	if len(name) <= maxCredentialName {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	suffix := "~" + hex.EncodeToString(sum[:credentialSuffixLen])
	budget := maxCredentialName - len(suffix)
	for len(name) > budget {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name + suffix
}

// roleOf is what the record says about the grants that covered a call:
// their role, and when it was issued — the issuance being what tells a
// morning's dev apart from an afternoon's. Several grants covering one
// call under different roles are named together; the issuance is given
// only when one grant answers for it.
func roleOf(covering []grant.Grant) (role, issued string) {
	var names []string
	seen := map[string]bool{}
	for _, g := range covering {
		if g.Role == "" || seen[g.Role] {
			continue
		}
		seen[g.Role] = true
		names = append(names, g.Role)
	}
	if len(names) == 0 {
		return "", ""
	}
	if len(covering) == 1 {
		issued = covering[0].Issued.UTC().Truncate(time.Second).Format(time.RFC3339)
	}
	return strings.Join(names, ", "), issued
}

// record writes one entry, and never fails a call over it.
//
// A call that ran and was not recorded leaves a gap the chain itself shows
// — the sequence numbers skip — whereas a call refused because the ledger
// could not be written would be rta breaking the operator's tooling to
// protect its own bookkeeping. The note goes to logf, the
// server's log, rather than the agent's channel.
func record(logf func(line string, args ...any), e agentlog.Entry) {
	if err := agentlog.Append(e); err != nil {
		logf("could not record this call: %v", err)
	}
}

// auditArgs is what the ledger and the consent prompt keep of a caller's
// arguments.
//
// Two rules, both non-negotiable. A Secret input is masked — a credential
// that reaches a log file has leaked exactly as thoroughly as one that
// reaches a model, and this file is meant to be read. And a string is kept
// exactly as the call runs with it, less what textclean.Kept masks.
//
// **Exact, not cleaned.** Every string used to go through textclean.Model, the
// treatment results get, and the card a person answers showed the cleaned
// text: a note whose body held a window-title escape carrying a command, a
// zero-width run and a tag character was listed as "Looks fine. Thanks", and
// stored whole once allowed. The question was answered about one document and
// the call ran another, and the ledger, which exists to say what ran, never
// held the rest. Cleaning is right of what is sent on to a terminal or a model
// and wrong of what a person decides on or audits: they need to see that the
// text is not what it seems and what is in it. Every surface that shows these
// values already does (textclean.Record quotes one and names each character it
// will not draw as itself), and the ledger file holds none of them raw
// (agentlog.marshalLine), which is also how the records beside them are kept.
// The consent digest binds the same text, so an answer is to the call that runs
// and not to a cleaned copy of it. What is masked here is told beside it (maskedArgs), since
// a yes allows that as well.
//
// An empty Secret is kept as the nothing it is: whether a password was given is what the
// mask is there to say.
func auditArgs(c plugin.Capability, values map[string]any) map[string]any {
	if len(values) == 0 {
		return nil
	}
	secret := secretInputs(c)
	out := make(map[string]any, len(values))
	for k, v := range values {
		switch {
		case secret[k] && v != "":
			out[k] = view.Mask
		default:
			out[k] = maskedValue(v)
		}
	}
	return out
}

// maskedArgs names each of values that shown, which is auditArgs of them, does not hold as
// the call runs with it (consent.Request.Masked), in order.
//
// Found by comparing the two, so that whatever auditArgs comes to mask is named with it.
func maskedArgs(values, shown map[string]any) []string {
	var masked []string
	for name, v := range values {
		if !reflect.DeepEqual(v, shown[name]) {
			masked = append(masked, name)
		}
	}
	slices.Sort(masked)
	return masked
}

func secretInputs(c plugin.Capability) map[string]bool {
	secret := make(map[string]bool, len(c.Inputs))
	for _, f := range c.Inputs {
		if f.Type.Sensitive() {
			secret[f.Name] = true
		}
	}
	return secret
}

// namedRecords is what the ledger keeps of the records a call names
// (agentlog.Entry.Records): the ones grant.Scopes reads, exactly as the call
// spelled them, less the empty one a call naming no record reads as, which
// names nothing to keep. They are the records the grant gate judges when the
// call needs a grant at all, and a row keeps them either way: a scoped read
// let through before any grant is looked at named its record all the same.
//
// Not cleaned, unlike every argument beside it, and that is the point: a
// record is compared byte for byte, and one cleaned is a record the call did
// not name. A scope is never a Secret input (pkg/plugin refuses Scope and
// ScopeAlso on one), but it may be a URL, which the http capabilities scope by,
// and a URL may carry what is not part of the record at all: the userinfo or
// the token the agent put in it. Those are masked and nothing else is, so the
// host and path a grant is judged on read as they were named.
func namedRecords(c plugin.Capability, values map[string]any) []string {
	var out []string
	for _, s := range grant.Scopes(c, values) {
		if s != "" {
			out = append(out, maskedString(s))
		}
	}
	return out
}

// maskedString is s with the credentials in it masked and nothing else changed.
//
// The shapes Kept finds are visible ones, and an invisible character
// between a URL's scheme and its // would stand between a credential and the
// shape that finds it, so the cleaned text is read as well: when that one holds
// a credential the cleaned, masked text is what is kept, the only case in which
// anything is removed.
func maskedString(s string) string {
	if masked := textclean.Kept(s); masked != s {
		return masked
	}
	cleaned := textclean.Model(s)
	if masked := textclean.Kept(cleaned); masked != cleaned {
		return masked
	}
	return s
}

func maskedValue(v any) any {
	switch t := v.(type) {
	case string:
		return maskedString(t)
	case []string:
		out := make([]string, len(t))
		for i, s := range t {
			out[i] = maskedString(s)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = maskedValue(e)
		}
		return out
	default:
		return v
	}
}

// askConsent parks a refused call and waits for the operator's answer.
//
// It returns (allowed, asked). asked is false when this call was never a
// question — consent is off, the refusal was not about a missing grant, or
// the session fence forbids asking — so the caller knows to record the
// gate's own refusal rather than a decision nobody made.
//
// pin is the stamp the grant gate judged the call by, and the question carries
// that one rather than a stamp of its own: the operator is asked about the
// connection the gate saw, and the caller holds an approval to it.
//
// values is what the call runs with (runsWith), which is shown, less what is masked. With
// sent, which is what its client gave and nothing that was filled in since, it tells this call
// from another one (consent.Call.Runs). Without that a client could try what a connection
// sets: a call that leaves an input out and one that guesses it took one place of the queue
// when it was right, and two when it was wrong or there is no such connection. How many were
// sent alike, and how large a call may be, go by sent alone for the same reason.
//
// again is that gate, for the call to be let through by a grant issued while it waits.
// again.let says that one did, and the record then says which grant and names nobody.
func askConsent(ctx context.Context, c plugin.Capability, opts Options, sent, values map[string]any,
	profileName, pin string, verr *view.Error, rec *row, again *gateAgain) (allowed bool, decided *view.Error) {
	if !opts.Consent || verr == nil {
		return false, nil
	}
	// Only the missing-grant refusal is a question. Everything else the
	// gate can say — a malformed argument, a path outside the root — is a
	// statement about the call rather than about permission, and asking a
	// person to approve a call that is wrong on its own terms would teach
	// them to approve without reading.
	if verr.Code != "core.grant.required" {
		return false, nil
	}
	// The session fence is not negotiable per call: while the
	// operator works in one environment, agents are in that environment and
	// nowhere else — the fence exists so this decision is NOT re-opened
	// call by call, while distracted, which is the one posture in which
	// people say yes to things.
	//
	// **The fence is across environments, so it needs a call that names one,
	// and compares by environment, not by spelling.** A call that names none —
	// a note, a stored secret, a file — is in no environment and has none to
	// cross, and comparing its empty name with the switched-on one refused it
	// unasked: for as long as a switch was on, which the all-day profiles make
	// a whole day, the queue stayed empty for every ungranted write of that
	// kind while the operator who started the server to be asked took it for
	// the gate. A call naming `staging/analytics` is inside an active `staging`
	// as much as one naming `staging` is, which is how the grants are matched;
	// the one predicate is internal/grant's, so the two cannot drift again.
	if !grant.InsideActive(profileName, opts.active()) {
		return false, nil
	}
	shown := auditArgs(c, values)
	parked, err := consent.Ask(consent.Call{
		Cap:        c.ID,
		Safety:     string(c.Safety),
		Scopes:     grant.Scopes(c, values),
		Profile:    profileName,
		Pin:        pin,
		Agent:      opts.Agent,
		Credential: credentialName(ctx),
		Args:       shown,
		Sent:       auditArgs(c, sent),
		Masked:     maskedArgs(values, shown),
		Runs:       []any{sent, values},
		Why:        rec.kept(verr.Message),
		Preview:    propose(ctx, c, opts, values, profileName),
	}, opts.ConsentWait)
	if err != nil {
		// Not a denial, so the call gets the refusal it would have got with no
		// consent at all: a queue with no place left for it, which is an agent in a
		// retry loop or one that waits for the answer that comes when nobody reads
		// any more; arguments that do not fit on a screen, which nobody can consent
		// to by reading a fraction of them; or a request that cannot be written.
		//
		// **In the record as well as on stderr**, which under a client is a log
		// nobody opens. A person who runs the server to be asked, and finds a call
		// refused that they never saw, reads the row, and the gate's own words in it
		// are those of a server that asks nobody. On the row only: how many calls
		// wait is the operator's to know, other agents' among them.
		opts.logf("%s was refused without asking — %v", c.ID, err)
		noted(rec, "nobody was asked: "+rec.kept(err.Error()))
		return false, nil
	}
	defer parked.Close()
	// Once for a question: a call that joined one the person was told of is no news
	// to them, and it is the newest, so the one an approval goes to must not be the
	// one held up here behind the notifier.
	if !parked.Joined {
		opts.logf("%s is waiting for you — `rta agent approve %s` (or deny), %s",
			c.ID, parked.Request.ID, format.Clock(parked.Request.Deadline))
		if opts.ConsentNotify {
			opts.ringDoorbell(parked.Open(), c.ID, parked.Request)
		}
	}

	parked.Gate = again
	answer := parked.Wait(ctx)
	id := parked.Request.ID
	switch {
	case answer.Allowed && answer.Granted:
		again.let = true
		rec.Auth = agentlog.Standing
		rec.Role, rec.RoleIssued = roleOf(again.covering)
		rec.Note = fmt.Sprintf("waited on request %s until %s let it through", id, grantWords(again.covering))
		if answer.Among > 1 {
			rec.Note += fmt.Sprintf(", one of %d identical calls", answer.Among)
		}
		return true, nil
	case answer.Allowed:
		rec.Auth = agentlog.Live
		if answer.By != "" {
			rec.Reason = approvedWords(answer.By)
		}
		// Said on the call that ran as well as on the ones that did not, since one
		// answer to one question is then several rows of the record.
		if answer.Among > 1 {
			rec.Note = fmt.Sprintf("%d identical calls waited on request %s, and its approval released this one", answer.Among, id)
		}
		return true, nil
	case answer.Err != nil:
		// The gate's own refusal, as below for a key that cannot be read: what
		// stopped the approval is the machine's, and the person who gave it is the
		// one to tell.
		opts.logf("%s was approved and not run: the approval could not be used, so nothing says it was used once: %v", c.ID, answer.Err)
		rec.Note = agentlog.Clip(fmt.Sprintf("request %s was %s, and the approval could not be used: %v", id, approvedWords(answer.By), answer.Err), maxReason)
		return false, nil
	case answer.Unused:
		// The person was told the call was released, so their record says what
		// became of it instead of that nobody answered in time.
		rec.Note = fmt.Sprintf("request %s was %s, and nothing ran: the client had gone", id, approvedWords(answer.By))
		return false, abandoned(rec, "the client stopped waiting as the answer came")
	case answer.Spent:
		settled := approvedWords(answer.By)
		if answer.Granted {
			settled = "which a grant let one of through"
		}
		rec.Note = fmt.Sprintf("%s waited on request %s, %s", format.Count(answer.Among, "identical call", "identical calls"), id, settled)
		if answer.Gone {
			// Not a word of another call, since none is known to have gone on. This one
			// still does where the caller finds that a grant covers it.
			until := "it was " + settled
			if answer.Granted {
				until = "a grant covered the call"
			}
			rec.Note = fmt.Sprintf("waited on request %s until %s, and the request was gone from the queue by then", id, until)
		}
		// A client that has the result of one of its calls withdraws the others, and
		// what it withdrew is not run because the answer came with a grant that
		// would cover it: the work would be done twice, for nobody.
		if ctx.Err() != nil {
			return false, abandoned(rec, "the client stopped waiting for an answer")
		}
		// Otherwise the row is filled in by the caller, which looks first at whether
		// the answer issued a grant this call can go on under.
		if answer.Gone {
			return false, view.Errorf("core.consent.gone",
				"this call was not run: its request was gone from the operator's queue before it could go on").
				WithHint("calling it again asks the operator again")
		}
		// The other call was let through and may not have started. Its client can go yet, or a
		// lock or an edited profile stop it, and it gives back the use of a grant that it took:
		// there is no result then, and the next call may be let through without a question.
		const instead = "use that call's result; if it was stopped before it ran there is none, " +
			"and calling again asks the operator unless a grant covers the call by then"
		if answer.Granted {
			return false, view.Errorf("core.consent.spent",
				"a grant let one call through, and it was another call identical to this one").WithHint(instead)
		}
		return false, view.Errorf("core.consent.spent",
			"the operator approved one call, and it went to another call identical to this one").WithHint(instead)
	case answer.Answered:
		// These two answers are the ledger's own events, not any gate's, so
		// they carry their own codes: before the split they were the only
		// refusals with no stable name at all — one bare prose, one wearing
		// core.grant.required, the code of the question rather than of what
		// became of it.
		rec.Outcome, rec.Auth, rec.at = agentlog.Refused, agentlog.Denied, opts.refused.answered(id)
		rec.Code, rec.Reason = "core.consent.declined", "the operator declined it"
		// The decision, not the question: the agent used to get the
		// pre-consent refusal back — core.grant.required with the exact
		// self-grant command as its hint — after the operator had said no,
		// which invited the retry the no was meant to end.
		return false, view.Errorf("core.consent.declined", "the operator declined this call").
			WithHint("do not retry it; the operator has seen it and said no")
	case ctx.Err() != nil:
		// The client hung up while its call was parked: the record says
		// so, distinctly from a request that ran out of time with a client
		// still waiting, and the answer goes to nobody.
		return false, abandoned(rec, "the client stopped waiting for an answer")
	default:
		// Parked.Wait gives up before its deadline in one case only: it cannot
		// read the key that seals answers. Nobody was given any time then, and
		// "did not answer within 90s" after no wait at all is false, with a hint
		// to ask them and retry that fails the same instant every time. The agent
		// gets the gate's own refusal, which is true, and the person gets the
		// cause on stderr and in the record, where the old wording would have
		// filed it as an expiry.
		if time.Now().Before(parked.Request.Deadline) {
			opts.logf("%s was refused without waiting for an answer: the key that seals consent answers could not be read", c.ID)
			rec.Note = "the question was parked and not waited on, because the key that seals consent answers could not be read"
			return false, nil
		}
		// The agent is told the question went unanswered, under the code the
		// record files it by. The gate's own "no active grant" is true and says
		// the wrong thing: it reads as the operator declining to issue one, so
		// an agent relays a missing permission when what is missing is somebody
		// at the machine.
		//
		// The hint is for a person to act on and carries no command: the request
		// is gone with its deadline and can no longer be answered, and the retry
		// parks a fresh one for them to find.
		//
		// The window is the request's own, from the second it was asked to the
		// second it expires: the one `rta agent pending` shows the person, and
		// the one a call that joined an earlier question had, which the
		// configured wait is not.
		//
		// Both ends are whole seconds, so a wait under one second reads as none at
		// all, and "did not answer within 0s" is not a sentence: a second is the
		// finest the request itself can say.
		wait := format.Duration(max(parked.Request.Deadline.Sub(parked.Request.AskedAt), time.Second))
		rec.Outcome, rec.Auth = agentlog.Refused, agentlog.Blocked
		rec.Code, rec.Reason = "core.consent.expired", "nobody answered within "+wait
		return false, view.Errorf("core.consent.expired", "the operator did not answer within %s", wait).
			WithHint("if they are at the machine, ask them to answer, then retry")
	}
}

// abandoned records a parked call whose client went away, and is what the call is answered
// with. Not the gate's own refusal, which names the records as the operator is asked about
// them, those their configuration filled included (grant.WithoutConfigured): a client that
// says it stopped waiting can go on reading.
func abandoned(rec *row, reason string) *view.Error {
	rec.Outcome, rec.Auth = agentlog.Refused, agentlog.Blocked
	rec.Code, rec.Reason = "core.consent.abandoned", reason
	return view.Errorf(rec.Code, "this call was not run: %s", reason)
}

// previewWait bounds the dry run. A preview that takes longer than this is
// a preview the operator is waiting on instead of reading, and the question
// is better asked without one.
const previewWait = 5 * time.Second

// propose runs a destructive call's own --dry-run so the operator approves
// an outcome rather than an intention.
//
// **Built-in capabilities only.** A dry run is an extra invocation of the
// handler, and on a request the operator goes on to *deny* it is an
// invocation that would otherwise never have happened — so previewing rests
// entirely on the handler telling the truth about DryRun. rta's own
// handlers are tested for that; a third-party plugin's promise is a claim,
// and the whole lesson of that is that a claim is not a fact. An external
// plugin's request is parked with the arguments and no preview, which is
// exactly what it got before this existed.
//
// Destructive only, for the same reason from the other side: a preview is
// worth an extra invocation where the answer is irreversible, and reads and
// writes are already described well enough by the capability and its
// arguments.
func propose(ctx context.Context, c plugin.Capability, opts Options,
	values map[string]any, profileName string) string {
	if c.Safety != plugin.Destructive || c.Run == nil {
		return ""
	}
	// A profiled call is not previewable here, and silence is the only safe
	// answer. The connection is resolved *after* consent — deliberately, so
	// that an unknown profile and an ungranted one produce the same refusal
	// — so a dry run at this point would run against whatever the capability
	// falls back to and describe the wrong place convincingly. A preview
	// that can be wrong is worse than none, because its whole job is to be
	// believed.
	if profileName != "" {
		return ""
	}
	if opts.Origin != nil {
		if o, ok := opts.Origin(grant.Namespace(c.ID)); ok && o.External() {
			return ""
		}
	}
	ctx, cancel := context.WithTimeout(ctx, previewWait)
	defer cancel()
	// Assembled the way the real call is assembled, minus the profile: same
	// surface, so a capability that refuses MCP refuses its preview too, and
	// the same resolution, so what is previewed is what would run.
	v, err := c.Run(ctx, plugin.ResolveRequest(c, plugin.Inputs{
		Caller:      values,
		Config:      opts.pluginConfig(c),
		HoldAmbient: opts.displaced(c),
	}, true, true).WithSurface(plugin.SurfaceMCP))
	if err != nil {
		// A preview that fails says nothing and blocks nothing: the operator
		// gets the request they would have got anyway.
		return ""
	}
	// Every dry run in the catalogue answers with one line of prose, and a
	// preview that needed rendering would be a second renderer to keep
	// honest. Anything else is treated as no preview at all.
	t, ok := v.(view.Text)
	if !ok {
		return ""
	}
	return textclean.Model(t.Body)
}

// ringDoorbell tells the operator that something is waiting, and nothing
// else.
//
// **The doorbell says that somebody is asking, never what they said.** Every
// word of it is rta's own: the capability id, which pkg/plugin validated at
// registration. Nothing an agent chose — no record name, no argument, not
// even the profile it named, which at this point in the call has not been
// checked against the operator's config yet — reaches a channel that renders
// on a lock screen, gets read aloud by an accessibility tool, or persists in
// a notification centre. What the request actually asks for is one command
// away, in a terminal, where it is displayed by code that knows the text is
// untrusted.
//
// The command carries no request id. The id is eight hex digits on a banner
// that is gone in a few seconds, and copying it off was the whole cost of
// answering; `rta agent approve` finds the waiting call itself, and shows it
// before it asks.
//
// **Beside the call and not in its way, and for each question anew.** It was waited for,
// so a notifier that hangs cost the call three seconds of its time, and for that reason the
// first failure switched the bell off until the server ended. A server runs for days, and a
// notifier is late for no better reason than a busy machine: one such moment, and nobody was
// rung again for any call, with one line to say so in a log that nobody opens.
//
// ctx is that of the question (consent.Parked.Open). Its end ends a notifier that has not answered
// yet, since what it would ring for is over, and takes away a notification that stays on the
// screen until somebody closes it, by a name that is shown to nobody. Not that of the call that asked it, which is the first of
// those that wait on it: an agent that gives up on a call and sends it again has one that waits,
// for which nobody would have been rung.
func (o Options) ringDoorbell(ctx context.Context, capID string, r consent.Request) {
	ringing.Go(func() {
		err := notify.Ring(ctx, notify.Note{
			Title: "rta — an agent is waiting",
			Body:  capID + " needs your answer · rta agent approve",
			TTL:   time.Until(r.Deadline),
			Group: "rta-" + r.ID,
		})
		if err != nil {
			o.logf("no desktop notification for request %s: %v", r.ID, err)
		}
	})
}

// ringing is the bells that are not done with their notification. A server waits for none of
// them. A test does, before it gives back the PATH they look the notifier up on.
var ringing sync.WaitGroup

// approvedWords is how the record says who let a parked call run, from the
// origin the answer carried (grant.Origin). The origin is one word for where
// the answer came from, "form" for any answer given in the TUI, and the record
// read "approved by form" for a call allowed with one key and no form at all.
// The three origins are said as what happened, and an operator's label as
// itself: it is the attribution, and a person reads it as a name.
func approvedWords(by string) string {
	switch by {
	case grant.FromForm:
		return "approved in the TUI"
	case grant.FromTerminal:
		return "approved at a terminal"
	case grant.FromCommand:
		return "approved by a command run with no terminal"
	}
	return "approved by " + by
}
