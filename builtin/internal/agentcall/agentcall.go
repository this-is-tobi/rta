// Package agentcall is one call of the agent record as every command that reads
// the record says it: which code refused it, what that code is in words, and what
// there is to say about a number that names no call.
//
// Two plugins read the record a call at a time, `agent log` to show one and `grant
// allow --from` to issue the grant it lacked, and a call has to be the same call on
// both: a refusal one of them says a grant would have answered and the other
// refuses for another reason sends a person from one screen to the other and back.
package agentcall

import (
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Code is the code of whatever refused or broke a call. A row written before
// the code and the reason were stored apart carries them glued, "code: message",
// in the reason, and is read the same way as one that does not.
func Code(e agentlog.Entry) string {
	if e.Code != "" {
		return e.Code
	}
	if head, _, glued := strings.Cut(e.Reason, ": "); glued && looksLikeCode(head) {
		return head
	}
	return ""
}

// looksLikeCode reports whether s is a dotted lower-case identifier, which is
// what every code is and what a sentence is not.
func looksLikeCode(s string) bool {
	if !strings.Contains(s, ".") {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// unanswered are the codes of the refusals a grant would have kept from being one:
// the gate found none, or found none and put the call to a person whose answer never
// reached it. Not the call a person declined, which a grant would have let through
// as well and which somebody has already said no to.
var unanswered = []string{"core.grant.required", "core.consent.expired", "core.consent.abandoned", "core.consent.spent", "core.consent.gone"}

// WantedGrant reports whether e was refused for want of a grant: what a person who
// issues one now answers.
//
// The gate's own refusals only (agentlog.Blocked). A capability that ran and refused
// by itself is recorded with how it was let through, and the code of that refusal is
// the capability's to choose: a plugin answering core.grant.required would otherwise
// have a person issue a grant for a call that had one.
func WantedGrant(e agentlog.Entry) bool {
	return e.Outcome == agentlog.Refused && e.Auth == agentlog.Blocked && slices.Contains(unanswered, Code(e))
}

// SaysWantedGrant is WantedGrant asked of what the compact log and a call's page say
// became of a call, or of the code the detailed ones give in place of it, for a screen
// that holds those words and not the entry.
func SaysWantedGrant(result string) bool {
	return slices.ContainsFunc(unanswered, func(code string) bool { return result == RefusedFor(code) || result == code })
}

// RefusedFor is a refusal as a row says it: "refused · no grant".
func RefusedFor(code string) string {
	if words := RefusalWords(code); words != "" {
		return "refused · " + words
	}
	return "refused"
}

// RefusalWords is the reason a refusal gives, as a row says it. A code this
// does not know is shown as it is, without its core. prefix: the code is what
// a script matches on, and an unrecognised one is still more use to a person
// than a vague "refused".
func RefusalWords(code string) string {
	switch code {
	case "":
		return ""
	case "core.grant.required":
		return "no grant"
	case "core.grant.rate":
		return "grant paced out"
	case "core.grant.withdrawn":
		return "grant ended before it ran"
	case "core.mcp.badargs":
		return "bad argument"
	case "core.mcp.unknown":
		return "unknown tool"
	case "core.mcp.cancelled":
		return "cancelled"
	case "core.mcp.panic":
		return "crashed"
	case "core.mcp.underway":
		return "too many under way"
	case "core.mcp.refusals":
		// One row for many calls, each refused for a reason of its own.
		return "many at once"
	case "core.consent.declined":
		return "you declined"
	case "core.consent.spent":
		// The approval, or a grant issued while the call waited.
		return "went to an identical call"
	case "core.consent.gone":
		return "request was gone"
	case "core.consent.expired", "core.consent.abandoned":
		return "nobody answered"
	case "core.consent.moved":
		return "changed while it waited"
	case "core.profile.required":
		return "needs a profile"
	case "core.record.unwritable":
		return "record unwritable"
	}
	switch code {
	case "core.profile.secret.unavailable":
		// The two the operator is sent to this log for: a connection a grant
		// names that a call could not use, and which half of it failed is the
		// first thing the row can say. The sentence is under --detail.
		return "credential unreadable"
	case "core.profile.tunnel.unavailable":
		return "forward did not open"
	case "core.profile.moved":
		// Not "connection unusable", which the prefix below would make it:
		// the connection is fine, and the row is read by the operator who
		// approved the call and is looking for why it did not run.
		return "profile edited while it waited"
	}
	switch {
	case strings.HasPrefix(code, "core.lock."):
		return "locked"
	case strings.HasPrefix(code, "core.mcp.path."):
		return "path outside the roots"
	case strings.HasPrefix(code, "core.mcp.result."):
		return "result withheld"
	case strings.HasPrefix(code, "core.profile."):
		return "connection unusable"
	case strings.HasPrefix(code, "core.grant."):
		return "grants unreadable"
	}
	return strings.TrimPrefix(code, "core.")
}

// Named is a call as an answer names it: the capability, and each
// record it names as the gate compares it. Joined rather than trimmed: a
// trim took a no-break space off the end of the last record, so the answer
// named the bare record the operator had not answered for.
func Named(capID string, records []string) string {
	if shown := textclean.CallRecords(records); shown != "" {
		return capID + " " + shown
	}
	return capID
}

// None says why the record has no call numbered seq, which are three pieces
// of news: it was never written, it was let go of or cut off with everything
// before it, or it is gone from between two that are there. The last is what the
// chain is for, so it is sent to what reads the chain. later is whether the record
// holds a call after it, and input the name of the input the number was given as.
func None(seq int64, later bool, sf plugin.Surface, input string) *view.Error {
	lists := sf.CapabilityName("agent.log") + " lists the calls it holds"
	checks := sf.CapabilityWith("agent.log", "detail") + " checks the record and says what is gone from it"
	if !later {
		newest, err := agentlog.Read(1)
		if err != nil || len(newest) == 0 {
			return view.Errorf("agent.log.unknown", "there is no call %d — no call has arrived over MCP yet", seq).
				WithInput(input)
		}
		return view.Errorf("agent.log.unknown", "there is no call %d — the newest is %d", seq, newest[0].Seq).
			WithHint(lists).WithInput(input)
	}
	oldest, err := agentlog.ReadAfter(0, 1)
	if err == nil && len(oldest) > 0 && oldest[0].Seq > seq {
		return view.Errorf("agent.log.unknown", "call %d is not in the record any more, which starts at %d", seq, oldest[0].Seq).
			WithHint(checks).WithInput(input)
	}
	return view.Errorf("agent.log.missing", "call %d is missing from the record, which holds calls before it and after it", seq).
		WithHint(checks).WithInput(input)
}
