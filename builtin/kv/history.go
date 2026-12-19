package kv

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/itemstore"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// maxRevisions is how much of its past an entry keeps.
//
// Bounded because every revision is a full copy of a value inside the same
// encrypted document, and a certificate bundle rotated weekly for a year
// would otherwise be fifty copies of itself behind one key. Five is enough
// for the accident this exists for — a rotation that broke something, a
// paste over the wrong key, an edit saved half-done — and small enough that
// the store stays the size of its secrets rather than of their history.
const maxRevisions = 5

// revision is what an entry was before a write replaced it.
//
// A flat copy rather than the entry itself, so that a revision cannot carry
// revisions of its own: the chain lives on the live entry, in order, and
// restoring one of them pushes the current value onto that same chain —
// which is what makes a restore undoable by the same mechanism.
type revision struct {
	Value       []byte    `json:"value"`
	Description string    `json:"description,omitempty"`
	Kind        string    `json:"kind,omitempty"`
	Filename    string    `json:"filename,omitempty"`
	Origin      string    `json:"origin,omitempty"`
	Created     time.Time `json:"created"`
	Updated     time.Time `json:"updated"`
	Retired     time.Time `json:"retired"`
}

// removedEntry is an entry `kv rm` took out of the listing, kept whole —
// revisions included — until somebody restores it or purges it.
type removedEntry struct {
	entry
	RemovedAt time.Time `json:"removed_at"`
}

// retired returns the revisions a replacement of e should carry: e itself,
// on top of whatever e already kept, capped.
func (e entry) retired(now time.Time) []revision {
	r := revision{
		Value: e.Value, Description: e.Description, Kind: e.Kind, Filename: e.Filename,
		Origin: e.origin(), Created: e.Created, Updated: e.Updated, Retired: now,
	}
	out := append([]revision{r}, e.Previous...)
	if len(out) > maxRevisions {
		out = out[:maxRevisions]
	}
	return out
}

func historyCapability() plugin.Capability {
	return plugin.Capability{
		ID: "kv.history", Summary: "What a key held before, and when each value was replaced",
		Safety: plugin.Read, Idempotent: true,
		Description: "Every write over an existing key keeps what it replaced — the last " +
			strconv.Itoa(maxRevisions) + " values, inside the same encrypted store — and `kv.rm` " +
			"keeps the whole entry aside rather than destroying it. This lists that past: kind, " +
			"size, description, when each value was set and when it was replaced. Never the values " +
			"themselves, which is what keeps it a Read; `kv.restore` brings one back.",
		Inputs: unlockFields([]plugin.Field{
			{Name: "key", Type: plugin.String, Positional: true, Required: true, Help: "key to look back on",
				Suggest: suggestKeys},
		}...),
		Run: runHistory,
	}
}

func runHistory(ctx context.Context, req plugin.Request) (view.View, error) {
	key := req.String("key")
	s, verr := load(ctx, req)
	if verr != nil {
		return nil, verr
	}
	e, live := s.Entries[key]
	head := "current"
	if !live {
		r, removed := s.Removed[key]
		if !removed {
			return nil, notFound(req.Surface(), s, key, callOn(req.Surface(), "kv.history"))
		}
		e, head = r.entry, "removed "+itemstore.Age(r.RemovedAt)
	}
	t := view.Table{Columns: []view.Column{
		{Name: "Revision"},
		{Name: "Kind"},
		{Name: "Size", Kind: view.KindBytes},
		{Name: "Description"},
		{Name: "Set", Kind: view.KindDuration},
		{Name: "Replaced", Kind: view.KindDuration},
		{Name: "Source"},
	}}
	t.Add(view.Plain(head), view.Plain(e.Kind), view.Bytes(len(e.Value)),
		view.Plain(e.Description), itemstore.AgeCell(e.Updated), view.Plain(""), view.Plain(e.origin()))
	for i, r := range e.Previous {
		t.Add(view.Plain(strconv.Itoa(i+1)), view.Plain(r.Kind), view.Bytes(len(r.Value)),
			view.Plain(r.Description), itemstore.AgeCell(r.Updated), itemstore.AgeCell(r.Retired), view.Plain(r.Origin))
	}
	t.Total = len(t.Rows)
	return t, nil
}

func restoreCapability() plugin.Capability {
	return plugin.Capability{
		ID: "kv.restore", Summary: "Bring back a removed key, or an earlier value of one",
		// A removed key is a deleted one to whoever is looking for it.
		Keywords: []string{"deleted"},
		Safety:   plugin.Write, NeedsGrant: true, Scope: "key",
		Description: "With no `revision`, a key `kv.rm` removed comes back exactly as it was, " +
			"history included. With one, the key's current value is replaced by that earlier " +
			"one — the number `kv.history` lists, 1 being the most recent — and the value being " +
			"replaced joins the history in turn, so a restore is itself undoable.\n\n" +
			"A removed key whose name has since been reused is refused rather than merged: " +
			"rename the live one first, or purge the removed one.",
		Inputs: unlockFields([]plugin.Field{
			{Name: "key", Type: plugin.String, Positional: true, Required: true, Help: "key to restore",
				Suggest: suggestKeys},
			{Name: "revision", Type: plugin.Int,
				Help: "an earlier value to restore, as `kv.history` numbers them; omit to restore a removed key"},
		}...),
		Run: runRestore,
	}
}

func runRestore(ctx context.Context, req plugin.Request) (view.View, error) {
	if verr := refuseSilentIdentity(req); verr != nil {
		return nil, verr
	}
	unlock, verr := lockStore()
	if verr != nil {
		return nil, verr
	}
	defer unlock()
	s, verr := load(ctx, req)
	if verr != nil {
		return nil, verr
	}
	key := req.String("key")
	n := req.Int("revision")
	now := time.Now()
	sf := req.Surface()

	if n == 0 {
		r, removed := s.Removed[key]
		if !removed {
			if _, live := s.Entries[key]; live {
				return nil, view.Errorf("kv.restore.live", "%s is in the store, not removed", textclean.Record(key)).
					WithHint("`" + sf.Call("kv.history", keyArg(key)) + "` lists its earlier values; " +
						sf.InputName("revision") + " brings one back")
			}
			return nil, notFound(req.Surface(), s, key, restoreRetry(req.Surface(), n))
		}
		if _, live := s.Entries[key]; live {
			return nil, view.Errorf("kv.restore.taken", "%s was removed and then set again", textclean.Record(key)).
				WithHint("`" + sf.Call("kv.rename", keyArg(key), plugin.Arg{Name: "new-name", Value: plugin.Placeholder("other"), Positional: true}) +
					"` frees the name, or `" + sf.Call("kv.rm", keyArg(key), plugin.Arg{Name: "purge", Value: true}) +
					"` drops the removed one")
		}
		if req.DryRun {
			return view.Text{Body: fmt.Sprintf("would restore %s (%s, removed %s)", textclean.Record(key), r.Kind,
				itemstore.Age(r.RemovedAt))}, nil
		}
		s.Entries[key] = r.entry
		delete(s.Removed, key)
		if verr := save(ctx, req, s); verr != nil {
			return nil, verr
		}
		return view.Text{Body: fmt.Sprintf("restored %s (%s) — as it was when removed, history included", textclean.Record(key), r.Kind)}, nil
	}

	e, live := s.Entries[key]
	if !live {
		if _, removed := s.Removed[key]; removed {
			return nil, view.Errorf("kv.restore.removed", "%s is removed", textclean.Record(key)).
				WithHint("`" + sf.Call("kv.restore", keyArg(key)) + "`, with no revision, brings it back first")
		}
		return nil, notFound(req.Surface(), s, key, restoreRetry(req.Surface(), n))
	}
	if n < 0 || n > len(e.Previous) {
		return nil, view.Errorf("kv.restore.norevision", "%s has %s, not a revision %d", textclean.Record(key),
			format.CountOf(len(e.Previous), "earlier value"), n).
			WithHint("`" + sf.Call("kv.history", keyArg(key)) + "` numbers them").WithInput("revision")
	}
	r := e.Previous[n-1]
	if req.DryRun {
		return view.Text{Body: fmt.Sprintf("would restore revision %d of %s (%s, set %s)", n, textclean.Record(key), r.Kind,
			itemstore.Age(r.Updated))}, nil
	}
	s.Entries[key] = entry{
		Value: r.Value, Description: r.Description, Kind: r.Kind, Filename: r.Filename,
		Origin: "revision:" + strconv.Itoa(n), Created: e.Created, Updated: now,
		Previous: e.retired(now),
	}
	if verr := save(ctx, req, s); verr != nil {
		return nil, verr
	}
	return view.Text{Body: fmt.Sprintf("restored revision %d of %s (%s) — the value it replaced is revision 1 now",
		n, textclean.Record(key), r.Kind)}, nil
}

// removedTable lists what kv.rm set aside, for kv.list given removed. sf is
// the surface asking, for the names its empty sentence gives.
func removedTable(sf plugin.Surface, s store) view.View {
	names := make([]string, 0, len(s.Removed))
	for k := range s.Removed {
		names = append(names, k)
	}
	sort.Strings(names)
	t := view.Table{Columns: []view.Column{
		{Name: "Key", Kind: view.KindName},
		{Name: "Kind"},
		{Name: "Size", Kind: view.KindBytes},
		{Name: "Description"},
		{Name: "Removed", Kind: view.KindDuration},
	}, Empty: "Nothing removed — " + sf.CapabilityName("kv.rm") + " keeps what it removes here until " +
		sf.CapabilityName("kv.restore") + " brings it back or " + sf.InputName("purge") + " drops it."}
	for _, k := range names {
		r := s.Removed[k]
		t.Add(view.Name(k), view.Plain(r.Kind), view.Bytes(len(r.Value)), view.Plain(r.Description),
			itemstore.AgeCell(r.RemovedAt))
	}
	t.Total = len(t.Rows)
	return t
}
