// Package agentcall is one call of the agent record as every command that reads
// the record says it: which code refused it, what that code is in words, and what
// the call is called.
package agentcall

import (
	"strings"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/textclean"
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
	case "core.mcp.badargs":
		return "bad argument"
	case "core.mcp.unknown":
		return "unknown tool"
	case "core.mcp.cancelled":
		return "cancelled"
	case "core.mcp.panic":
		return "crashed"
	case "core.consent.declined":
		return "you declined"
	case "core.consent.spent":
		return "approval already used"
	case "core.consent.expired", "core.consent.abandoned":
		return "nobody answered"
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
