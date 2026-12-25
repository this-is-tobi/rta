package agent

import (
	"github.com/this-is-tobi/rta/builtin/internal/agentcall"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// approvedKey is the key an approval's receipt opens with.
const approvedKey = "approved"

// barHolds is how long a receipt the footer of the interface shows as it is, its key with it. A
// longer one is "agent.approve done" there.
const barHolds = 120

// once is what an approval gives that issues nothing beside it.
const once = " once"

// approved is the line an approval's receipt opens with. A page names the call there and says
// under it what was given. The interface has a line in its footer for the whole of it, and
// "approved note.add" read there the same after a yes to one call as after one that stands for
// a day: so on it the line says whose call it was and what was given, once, until when or
// which role. beside is what else there is to know, and the first thing to go where a record
// the agent chose is too long for the line, after the record.
func approved(sf plugin.Surface, r consent.Request, given, beside string) view.Pair {
	named := agentcall.Named(r.Cap, r.Scopes)
	if sf != plugin.SurfaceTUI {
		return view.Pair{Key: approvedKey, Value: named}
	}
	whose := ""
	if who := r.Who(); who != "" {
		whose = who + "'s "
	}
	said := ""
	for _, said = range []string{
		whose + named + given + beside,
		whose + r.Cap + " (request " + r.ID + ")" + given + beside,
		"request " + r.ID + given + beside,
		"request " + r.ID + given,
	} {
		if len(approvedKey)+1+len(said) <= barHolds {
			break
		}
	}
	return view.Pair{Key: approvedKey, Value: said}
}

// lasting is given for a call that grants for it were issued with: on what it asked for and for
// who asked, so there is no more to name than how long.
func lasting(issued []grant.Grant) string { return ", and " + forTheNext(issued[0]) }

// forTheNext is how long g stands and until when: the window as it was typed is worth
// remembering, and the hour is what somebody looks at the clock for.
func forTheNext(g grant.Grant) string {
	return "for the next " + format.Duration(g.Expires.Sub(g.Issued)) + " (until " + format.Clock(g.Expires) + ")"
}

// withRole is given for a call that a whole role was issued in answer to, by what the receipt
// of the role says of it.
func withRole(role string, issued view.View) string {
	if until := receiptPair(issued, "until"); until != "" {
		return ", and issued role " + role + " until " + until
	}
	return ", and issued role " + role
}

// receiptPair is what the receipt of an issued role says under key, "" where it says nothing.
func receiptPair(issued view.View, key string) string {
	s, _ := issued.(view.Sections)
	for _, item := range s.Items {
		kv, ok := item.View.(view.KeyValue)
		if item.ID != "role" || !ok {
			continue
		}
		for _, p := range kv.Pairs {
			if p.Key == key {
				return p.Value
			}
		}
	}
	return ""
}

// cappedFrom is said of a window that why cut short, asked being what was typed. Which ceiling
// it was is a page's to say.
func cappedFrom(asked, why string) string {
	if why == "" {
		return ""
	}
	return ", capped from the " + asked + " you asked for"
}
