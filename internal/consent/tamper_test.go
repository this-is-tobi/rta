package consent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// The package comment makes one claim above all others: "the request is a
// display; the digest is the binding", and specifically that a local attacker
// who rewrites a request file so it reads `sys.cpu` while a `kv.get` waits
// "changes only what the operator is shown".
//
// These are the tests for that sentence. Every field a person reads while
// deciding is a field somebody else can write, because a request is
// deliberately not sealed — so the only thing that can make the sentence true
// is the deciding side deriving the digest from what it displayed, rather
// than copying one out of the file it was handed.

// doctor rewrites the request file the way an attacker with a write and no
// read would: the display becomes something harmless, the id stays (it names
// the file), and the digest is left as it was found.
func doctor(t *testing.T, id string, edit func(*Request)) {
	t.Helper()
	raw, err := os.ReadFile(requestPath(id))
	if err != nil {
		t.Fatal(err)
	}
	var r Request
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	edit(&r)
	body, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(requestPath(id), body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestARewrittenRequestCannotAuthorizeTheCallItHides(t *testing.T) {
	// The whole attack in one test. A dangerous call parks; its display is
	// rewritten into a harmless one; the operator reads the harmless one and
	// says yes. If that yes reaches the dangerous call, the consent prompt is
	// decoration — the operator authorized `sys.cpu` and `kv.get db-password`
	// ran.
	isolate(t)
	parked, err := Ask(aCall(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer parked.Close()

	doctor(t, parked.Request.ID, func(r *Request) {
		r.Cap = "sys.cpu"
		r.Safety = "read"
		r.Scopes = nil
		r.Args = map[string]any{}
		r.Why = "reading the processor temperature"
		r.Preview = "would report the current CPU load"
	})

	// What the operator is shown is already a lie, and that much is expected:
	// nothing seals a request. What must not happen is the lie authorizing
	// anything.
	if err := Decide(parked.Request.ID, true, "cli"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if answer := parked.Wait(ctx); answer.Allowed {
			t.Fatal("the operator approved sys.cpu and kv.get db-password ran: " +
				"the display and the binding came out of the same file and only the display was checked")
		}
	}
}

func TestADoctoredRequestIsNotEvenOffered(t *testing.T) {
	// Refusing at Decide would be enough for the call, and not enough for the
	// person: a request whose display does not match its digest is a request
	// nobody should be reading, and it has to be gone from every surface at
	// once rather than from each one that remembers to ask.
	isolate(t)
	parked, err := Ask(aCall(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer parked.Close()
	doctor(t, parked.Request.ID, func(r *Request) { r.Cap = "sys.cpu" })

	pending, err := Pending()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range pending {
		if r.ID == parked.Request.ID {
			t.Fatalf("a request whose display does not match its digest is still on the queue: %+v", r)
		}
	}
	if _, ok := Find(parked.Request.ID); ok {
		t.Fatal("Find still hands out the doctored request")
	}
}

func TestEveryDisplayedFieldIsPartOfTheBinding(t *testing.T) {
	// The check above is only worth as much as the set of fields it covers.
	// A field that is displayed while deciding and left out of the digest is
	// a field an attacker may rewrite freely, so each one is edited on its own
	// here — a digest that quietly stopped covering args, say, would still
	// pass the test above as long as the capability was covered.
	//
	// Why and Preview are deliberately absent from this list: both are prose
	// *about* the call rather than part of it, and both are checked by the two
	// tests below instead.
	edits := map[string]func(*Request){
		"capability": func(r *Request) { r.Cap = "sys.cpu" },
		"safety":     func(r *Request) { r.Safety = "read" },
		"record":     func(r *Request) { r.Scopes = []string{"something-harmless"} },
		"no record":  func(r *Request) { r.Scopes = nil },
		// A rename names the record it takes and then the one it makes, and is shown so.
		"order of the records": func(r *Request) { slices.Reverse(r.Scopes) },
		"connection":           func(r *Request) { r.Profile = "staging" },
		"pin":                  func(r *Request) { r.Pin = "0000" },
		"agent":                func(r *Request) { r.Agent = "somebody-else" },
		"credential":           func(r *Request) { r.Credential = "somebody-else" },
		// A name is one field and not the other, whatever it says.
		"credential for agent": func(r *Request) { r.Agent, r.Credential = r.Credential, r.Agent },
		"no credential":        func(r *Request) { r.Credential = "" },
		"argument":             func(r *Request) { r.Args = map[string]any{"key": "something-harmless"} },
		"no args":              func(r *Request) { r.Args = nil },
		// What a person is told of what they cannot see: that it is there, and which it is.
		"note of what is masked":  func(r *Request) { r.Masked = nil },
		"argument that is masked": func(r *Request) { r.Masked = []string{"key"} },
		"argument masked as well": func(r *Request) { r.Masked = append(r.Masked, "key") },
		// The cheapest thing a blind writer produces: a file with no binding
		// in it at all. An absent digest has to fail the check rather than
		// skip it, or the whole mechanism is opt-in for anybody willing to
		// leave a field out.
		"no digest": func(r *Request) { r.Digest = "" },
	}
	for name, edit := range edits {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			call := aCall()
			call.Agent, call.Credential = "gateway", "ci-bot"
			call.Scopes = []string{"prod/db-password", "old/db-password"}
			call.Args["token"], call.Masked = "***", []string{"token"}
			parked, err := Ask(call, 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer parked.Close()
			if _, ok := Find(parked.Request.ID); !ok {
				t.Fatal("the request as it was written is not answerable, so this proves nothing")
			}
			doctor(t, parked.Request.ID, edit)
			if _, ok := Find(parked.Request.ID); ok {
				t.Fatalf("rewriting the %s left the request answerable", name)
			}
			if err := Decide(parked.Request.ID, true, "cli"); err == nil {
				t.Fatalf("rewriting the %s left the request decidable", name)
			}
		})
	}
}

// A digest is over bytes, so where a field ends has to be in them: text that stands for
// the end of its own field and the start of the next gives two calls one digest, and a file
// rewritten from the one to the other shows a call that was never made and still answers
// the call that was.
func TestAFieldCannotSayWhereItEnds(t *testing.T) {
	for name, tc := range map[string]struct {
		call func(*Call)
		edit func(*Request)
	}{
		"the record in the agent": {
			func(c *Call) { c.Agent = "gateway" },
			func(r *Request) { r.Agent, r.Scopes = "gateway\nscope:11:db-password", nil },
		},
		"the class in the capability": {
			func(c *Call) { c.Safety = "read\nsafety:write" },
			func(r *Request) { r.Cap, r.Safety = "kv.get\nsafety:read", "write" },
		},
		"the pin in the connection": {
			func(c *Call) { c.Profile, c.Pin = "prod", "ab12\npin:" },
			func(r *Request) { r.Profile, r.Pin = "prod\npin:ab12", "" },
		},
		"the credential in the agent": {
			func(c *Call) { c.Agent, c.Credential = "gateway", "ci-bot" },
			func(r *Request) { r.Agent, r.Credential = "gateway\ncredential:6:ci-bot", "" },
		},
		// The record was worded by the client, to end in the name of another one.
		"the credential in the agent, and another in its place": {
			func(c *Call) {
				c.Agent, c.Credential = "gateway", "ci-bot"
				c.Scopes, c.Args = []string{"3\ncredential:5:alice\nscope:1:3"}, nil
			},
			func(r *Request) {
				r.Agent = fmt.Sprintf("gateway\ncredential:6:ci-bot\nscope:%d:3", len(r.Scopes[0]))
				r.Credential, r.Scopes = "alice", []string{"3"}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			call := aCall()
			tc.call(&call)
			parked, err := Ask(call, 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer parked.Close()
			doctor(t, parked.Request.ID, tc.edit)
			if r, ok := Find(parked.Request.ID); ok {
				t.Fatalf("a request rewritten to show %+v is answerable", r)
			}
			if err := Decide(parked.Request.ID, true, "cli"); err == nil {
				t.Fatal("a request rewritten to show another call is decidable")
			}
		})
	}
}

func TestAnEnormousRequestFileIsNotReadIntoMemory(t *testing.T) {
	// This directory's whole threat model is that somebody else can write
	// here, and every surface that shows the queue walks it — including
	// Ask(), which every parked call goes through. An unbounded ReadFile on
	// a file an attacker chose the size of is a way to take the operator's
	// terminal, or the server, out with one write.
	isolate(t)
	parked, err := Ask(aCall(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer parked.Close()

	// A *valid* request, padded past the bound. Junk bytes would prove
	// nothing: they fail to parse and get skipped whether or not a size
	// bound exists, so a test built on them passes against code that has
	// none. This one is real JSON, agrees with its own digest, and is
	// therefore offered by any version of Scan that will read it.
	second, err := Ask(distinct()(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	doctor(t, second.Request.ID, func(r *Request) {
		r.Preview = strings.Repeat("x", maxRequest)
	})

	q, err := Scan()
	if err != nil {
		t.Fatalf("one oversized file made the whole queue unreadable: %v", err)
	}
	for _, r := range q.Waiting {
		if r.ID == second.Request.ID {
			t.Fatal("a request larger than the reader accepts was read and offered anyway")
		}
	}
	// And the genuine one beside it is untouched: a bad file must not take
	// the queue down with it.
	if len(q.Waiting) != 1 || q.Waiting[0].ID != parked.Request.ID {
		t.Fatalf("waiting = %+v, want the one request that is still readable", q.Waiting)
	}
}

// A request Scan cannot even parse — garbage JSON, or a file too big to be
// genuine — was never removed before this fix: the deadline sweep only ran
// for requests that parsed, so junk like this sat in the directory forever
// and was re-read, and re-rejected, on every future Scan.
func TestAnUnparsableRequestIsSweptRatherThanAccumulating(t *testing.T) {
	isolate(t)
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	garbage := requestPath("not-json")
	if err := os.WriteFile(garbage, []byte("{not valid json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := Scan(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(garbage); !os.IsNotExist(err) {
		t.Fatal("an unparsable request survived a Scan")
	}

	// The oversized case, same story: real JSON, agrees with its own
	// digest, too big to be genuine — and just as permanent as garbage once
	// it is loaded and skipped instead of removed.
	parked, err := Ask(aCall(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer parked.Close()
	oversized, err := Ask(distinct()(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer oversized.Close()
	doctor(t, oversized.Request.ID, func(r *Request) {
		r.Preview = strings.Repeat("x", maxRequest)
	})

	if _, err := Scan(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(requestPath(oversized.Request.ID)); !os.IsNotExist(err) {
		t.Fatal("an oversized request survived a Scan")
	}
	// The genuine one beside it must not be swept too.
	if _, err := os.Stat(requestPath(parked.Request.ID)); err != nil {
		t.Fatalf("a genuine request was swept alongside the oversized one: %v", err)
	}
}

func TestRtaNeverWritesARequestItWillNotReadBack(t *testing.T) {
	// The self-inflicted version of the same bound, and the reason it needs
	// its own test: no attacker is involved. A preview is a capability's own
	// dry-run output with nothing capping its length, so an enthusiastic one
	// would park a call that no surface lists and nobody can answer — it
	// would simply wait out its deadline while the operator saw nothing.
	isolate(t)
	c := aCall()
	c.Preview = strings.Repeat("would remove a great many things. ", maxRequest/10)
	parked, err := Ask(c, 5*time.Second)
	if err != nil {
		t.Fatalf("a long preview made the call unparkable: %v", err)
	}
	defer parked.Close()

	pending, err := Pending()
	if err != nil || len(pending) != 1 || pending[0].ID != parked.Request.ID {
		t.Fatalf("rta wrote a request it cannot read back: %v %+v", err, pending)
	}
	// Trimmed rather than refused, because a preview is prose about the call
	// and not part of it — and the operator is told that is what happened.
	if got := pending[0].Preview; got != "" {
		t.Fatalf("the oversized preview survived: %d bytes", len(got))
	}
	if !strings.Contains(pending[0].Why, "too long to show") {
		t.Fatalf("nothing tells the operator something was left out: %q", pending[0].Why)
	}
	// The call itself is unchanged, so the request still binds what it bound.
	if !pending[0].Honest() {
		t.Fatal("trimming prose changed what the request is bound to")
	}
	if err := Decide(parked.Request.ID, true, "cli"); err != nil {
		t.Fatalf("the trimmed request cannot be answered: %v", err)
	}
}

func TestACallTooLargeToShowIsRefusedRatherThanShownInPart(t *testing.T) {
	// The other side of the split. Arguments are part of what is authorized,
	// so they cannot be trimmed to fit — a prompt showing a fraction of what
	// is being approved is worse than no prompt, because it is believed.
	isolate(t)
	c := aCall()
	c.Args = map[string]any{"key": strings.Repeat("k", maxRequest)}
	if _, err := Ask(c, 5*time.Second); !errors.Is(err, ErrTooBig) {
		t.Fatalf("err = %v, want ErrTooBig", err)
	}
	pending, _ := Pending()
	if len(pending) != 0 {
		t.Fatalf("something was parked anyway: %+v", pending)
	}
}

// fit's own doc comment describes three sizes it tries in order: as asked,
// with Preview/Why stripped, and — the one this test is about — with a
// short "too long to show" placeholder put back into Why once stripping
// alone was enough. That placeholder is itself bytes fit never accounted
// for after re-adding it, so a body that fit exactly under the bound with
// Why empty could be written back over it.
func TestThePlaceholderPutBackIntoWhyIsStillCheckedAgainstTheBound(t *testing.T) {
	// Binary search for the longest Args that (a) overflows with Preview in
	// place, forcing fit() to strip it, but (b) still fits once it is gone —
	// landing exactly on the boundary the placeholder-reinsertion step has
	// to re-check, rather than failing at the already-tested check before it.
	fits := func(argsLen int, withPreview bool) bool {
		req := &Request{Cap: "kv.get", Args: map[string]any{"key": strings.Repeat("k", argsLen)}}
		if withPreview {
			req.Preview = strings.Repeat("p", 4000)
		}
		body, err := json.MarshalIndent(req, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		return len(body) <= maxRequest
	}
	lo, hi := 0, maxRequest
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if fits(mid, false) {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	argsLen := lo // the largest Args that fits once Preview/Why are gone
	if fits(argsLen, true) {
		t.Fatal("test setup: Args alone should already overflow with Preview in place")
	}

	req := &Request{Cap: "kv.get", Args: map[string]any{"key": strings.Repeat("k", argsLen)},
		Preview: strings.Repeat("p", 4000)}
	body, err := fit(req)
	if err != nil {
		if !errors.Is(err, ErrTooBig) {
			t.Fatalf("err = %v, want ErrTooBig", err)
		}
		return // fit correctly refused rather than writing an oversized body
	}
	if len(body) > maxRequest {
		t.Fatalf("fit returned a %d-byte body, %d over its own %d-byte bound",
			len(body), len(body)-maxRequest, maxRequest)
	}
}

func TestTheProseAroundTheCallIsStillFreeToChange(t *testing.T) {
	// The other half of the rule, and the reason the check is a recomputation
	// rather than a seal. Why and Preview are written by the asking process
	// and are not part of what is authorized; rta must not start refusing
	// requests because of them, or every wording change becomes a broken
	// queue.
	for _, tc := range []struct {
		name string
		edit func(*Request)
	}{
		{"why", func(r *Request) { r.Why = "different words entirely" }},
		{"preview", func(r *Request) { r.Preview = "would do something else" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolate(t)
			parked, err := Ask(aCall(), 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer parked.Close()
			doctor(t, parked.Request.ID, tc.edit)
			if _, ok := Find(parked.Request.ID); !ok {
				t.Fatal("editing prose about the call made the call unanswerable")
			}
			if err := Decide(parked.Request.ID, true, "cli"); err != nil {
				t.Fatalf("editing prose about the call made it undecidable: %v", err)
			}
		})
	}
}

// The digest is of what the arguments are written as, so a request has to come back with
// every number written as it was. As a float64 a record's id past 2^53 came back as the one
// beside it, and `1.0` in a list as `1`: the question was taken for a rewritten one, kept off
// the queue, and the call waited for an answer that nobody could give.
func TestACallWithANumberIsReadBackAsItWasAsked(t *testing.T) {
	for name, args := range map[string]map[string]any{
		"past what a float64 holds": {"id": int64(9007199254740993)},
		"past an int64":             {"id": json.Number("123456789012345678901234567890")},
		"of many digits in a list":  {"ids": []any{json.Number("9007199254740993"), json.Number("1.0"), json.Number("1E5")}},
		"deep in an object":         {"filter": map[string]any{"must": []any{map[string]any{"id": json.Number("-9007199254740993")}}}},
		"a fraction":                {"ratio": 0.1, "large": 1e21, "small": 1e-7},
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			call := aCall()
			call.Args = args
			parked, err := Ask(call, 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer parked.Close()
			queue, err := Scan()
			if err != nil {
				t.Fatal(err)
			}
			if len(queue.Waiting) != 1 || len(queue.Tampered) != 0 {
				t.Fatalf("%d waiting and %v taken for rewritten, want the call on the queue", len(queue.Waiting), queue.Tampered)
			}
			// What an operator on another machine is sent, and answers by a digest of.
			sent, err := json.Marshal(queue.Waiting)
			if err != nil {
				t.Fatal(err)
			}
			var there []Request
			if err := json.Unmarshal(sent, &there); err != nil {
				t.Fatal(err)
			}
			if got := there[0].Call().Digest(); got != call.Digest() {
				t.Errorf("the operator's machine derives another digest of %v", there[0].Args)
			}
			if err := Decide(parked.Request.ID, true, "cli"); err != nil {
				t.Fatal(err)
			}
			if answer := parked.Wait(t.Context()); !answer.Allowed {
				t.Errorf("approved, and answered %+v", answer)
			}
		})
	}
}
