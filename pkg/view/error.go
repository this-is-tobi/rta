package view

import (
	"errors"
	"fmt"
	"strings"
)

// Error is the first-class error contract. Renderers show Message and a
// styled Hint; JSON output emits it structurally; AI agents get a stable
// Code they can branch on and a Hint they can act on.
type Error struct {
	// Code is stable and namespaced, e.g. "pg.conn.refused".
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
	// Input names the declared input this error is about, by its Field.Name,
	// when one input is the thing to change: "agent" for a grant that names
	// none, "passphrase" for one the store refused, "url" for a request no
	// URL parser takes. Message and Hint say it in the words of whoever reads
	// them; this says it to whatever acts on it, which words cannot do — a
	// form reopens on that box with the reason under it (the TUI), and an
	// agent knows which argument to send again (MCP).
	//
	// About one input or none. A refusal of two that conflict, of a
	// combination, of stored state, of the connection, of a network that did
	// not answer, names none: there is no one box that holds the fix, and a
	// form reopened on one of them would point at the wrong half.
	//
	// A name the capability does not declare names nothing: a plugin's error
	// crosses the wire holding whatever its handler wrote, so every surface
	// that acts on it asks plugin.Capability.ErrorInput first.
	Input     string `json:"input,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
	// Refusal separates "you may not ask this" from "the work broke", and
	// only the error's author knows which happened — by the time an error
	// reaches the host it is one opaque value, which is why the MCP bridge
	// used to seal every surface gate's no as an execution failure.
	//
	// Set it (via Refusef) on policy gates only: a handler declining the
	// call because of who is asking or from where — a localOnly capability
	// probed over MCP, a credential-minting verb an agent may never hold.
	// Not on validation ("this argument is malformed") and not on failures
	// ("the connection dropped"): a refusal is about the caller's standing,
	// and an operator grepping the ledger for refusals is asking what their
	// agent tried that policy would not let it do.
	Refusal bool `json:"refusal,omitempty"`
	// Advisory marks a warning that sits beside a complete answer rather than
	// accounting for a missing part of it. Warnings exist so a partial answer
	// says it is partial (every kind carries them: WarningsOf), and a surface
	// heads a page carrying one as partial — which a listing whose every row
	// is there, carrying something a person should know about those rows,
	// is not: grant list beside a grant bound to a replaced plugin build, or
	// beside a server running another build of rta, read "partial" above a
	// roster missing nothing.
	//
	// Only on a warning, and only by its author, who alone knows whether
	// what it says is a gap. It changes how a surface heads the answer, not
	// whether the warning is shown: every format still carries it, coded.
	Advisory bool `json:"advisory,omitempty"`
	// Presented is the chain a server presented, leaf first and DER, when
	// this error is its TLS check failing with no CA the operator named as the
	// judge: what the host remembers, so the operator can trust that server on
	// first use (internal/tlstrust). Set by plugin.Service's Refusal, which
	// alone holds the handshake, and empty on every other error.
	//
	// Never in any output: a certificate is no secret, but it is the host's
	// to read, and a page of base64 under an agent's refusal is an answer
	// nobody asked for, in the one channel that costs a model its context.
	Presented [][]byte `json:"-"`
	// Absent is what a glance says in place of this failure, "" for one that is a
	// failure wherever it is read. It is for a question that has nothing to be about
	// where rta runs, and that a person never asked: a repository's overview in a
	// folder that is none, a cluster's on a machine with no kubeconfig. A dashboard
	// opens on such a tile as often as not, and a red badge there says that something
	// is broken where nothing is.
	//
	// A sentence, saying what is not here and what would fill the tile in. It is drawn
	// muted, and only for a tile that was given nothing to ask about: one with an input
	// or a connection of its own asked about something in particular, and there the
	// failure is a mistake worth its badge. Everywhere else this is the error it is,
	// Message and Hint, since whoever ran the command did ask.
	//
	// Not for a service that does not answer or a credential it refuses, which are
	// broken however few people asked. In no output: it is a screen's to say.
	Absent string `json:"-"`
}

func (e *Error) Error() string { return e.Message }

// WithPresented returns a copy of the error carrying the chain a server
// presented (Presented).
//
//go:noinline
func (e *Error) WithPresented(chain [][]byte) *Error {
	c := *e
	c.Presented = chain
	return &c
}

// WithAbsent returns a copy of the error with the sentence a glance says in its
// place (Absent).
//
//go:noinline
func (e *Error) WithAbsent(sentence string) *Error {
	c := *e
	c.Absent = sentence
	return &c
}

// CredentialRefused reports whether the service understood the call and refused
// the credential that came with it, which is the one failure a dashboard is
// right to stop repeating: the same credential gets the same answer, and a
// wrong password asked for every few seconds is how an account on a database
// that locks is locked. A timeout, a refused connection, an unreachable host and
// a rate limit are not this, and a tile that stopped asking after two of them
// would be hiding an outage.
//
// It is a reading of the code and nothing else, because the code is what
// crosses the wire from a plugin and is stable. A code ending in `.auth.failed`
// says the account was not accepted (`pg.auth.failed`), and one ending in
// `.denied` says the account is known and may not do this (`pg.denied`,
// `mysql.database.denied`). The rule holds in both directions. A code that ends
// so says that and nothing else, so a file the operating system will not let rta
// read is `.unreadable` and never `.denied`; and a refusal of a credential ends
// so and no other way, since a code that ends otherwise is never taken for one
// and its tile keeps asking.
//
// A credential that is not there is not a refusal and ends in neither: no token
// is configured, a login plugin is not installed or failed before there was a
// request to refuse, a passphrase is not given. The tile has nothing to stop
// asking about, and it is right to ask again the moment the person has set it. A policy refusal (Refusal) is about who is asking, not
// about a credential, whatever its code ends in.
func (e *Error) CredentialRefused() bool {
	return e != nil && !e.Refusal &&
		(strings.HasSuffix(e.Code, ".auth.failed") || strings.HasSuffix(e.Code, ".denied"))
}

func (*Error) isView() {}

// Errorf builds a coded Error with a formatted message and no hint.
//
// Never inlined, and neither is anything else here that makes an Error. An Error
// is a large struct on the heap and these are short, so the compiler wrote all
// of it out at every call: thousands of copies, half a megabyte of rta, to spare
// a call on the way to a failure, which nobody waits for.
//
//go:noinline
func Errorf(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// Refusef builds a policy refusal: an Error marked Refusal, for the gates
// that decline a call over who is asking rather than over what went wrong.
// A separate constructor rather than a chained setter so that the policy
// gates are one grep away: `view.Refusef` lists every place a handler says
// no to a caller's standing.
//
//go:noinline
func Refusef(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...), Refusal: true}
}

// WithHint returns a copy of the error carrying an actionable next step.
//
//go:noinline
func (e *Error) WithHint(hint string) *Error {
	c := *e
	c.Hint = hint
	return &c
}

// WithInput returns a copy of the error naming the declared input it is about
// (Input), or naming none for "".
//
//go:noinline
func (e *Error) WithInput(name string) *Error {
	c := *e
	c.Input = name
	return &c
}

// AsError extracts a *view.Error from err, wrapping foreign errors under the
// given fallback code so every failure leaving the host is coded.
func AsError(err error, fallbackCode string) *Error {
	if err == nil {
		return nil
	}
	// Through wrapping: a handler that annotates a view.Error with %w on its
	// way out still returned a coded error, and a caller branching on the
	// code must see it rather than the fallback.
	//
	// Not through to a nil one: errors.As finds a *view.Error that is nil as
	// readily as any other, and an error of the handler's own wrapping one —
	// fmt.Errorf("listing: %w", err) around a helper's nil *view.Error — is a
	// failure its wrapper's words describe. Handed on as the nil pointer it
	// found, it reached every surface as a failure with no code and no
	// message, the wrapper's words dropped. An err that is itself a nil
	// *view.Error stays the nil it is, as it always has here.
	var ve *Error
	if errors.As(err, &ve) {
		if ve != nil {
			return ve
		}
		//nolint:errorlint // the error itself is the question, not anything it wraps
		if self, ok := err.(*Error); ok && self == nil {
			return nil
		}
	}
	return &Error{Code: fallbackCode, Message: err.Error()}
}
