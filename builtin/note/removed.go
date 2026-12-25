package note

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/itemstore"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// keptFor is how long a removed note is kept, as the texts say it.
var keptFor = format.CountOf(int(itemstore.RemovedKept/(24*time.Hour)), "day")

const (
	removedID = "note.removed"
	restoreID = "note.restore"
)

func removedCapability() plugin.Capability {
	return plugin.Capability{
		ID: removedID, Title: "Removed notes", Summary: "The notes that were removed and can still be put back",
		Keywords: []string{"deleted", "trash", "undo"},
		Safety:   plugin.Read, Idempotent: true,
		// An agent has no use for what somebody threw away, and would read it as
		// part of the notebook.
		HumanOnly: true,
		// Nor does the dashboard: a removed note leaves every tile, and a tile of
		// what was removed would bring it back to the one screen always open.
		NoPreview: true,
		Description: "What `note.rm` took out of the notebook, the last one first, and how long each is still " +
			"kept: " + keptFor + " from its removal, and " + strconv.Itoa(itemstore.MaxRemoved) + " notes at most, " +
			"the oldest dropped first. The next change to the notebook is what drops one, so a note past its time " +
			"is listed, and can be put back, until then. `note.restore` puts one back, and `note.rm` with `purge` " +
			"destroys one now.",
		Actions: []plugin.Action{
			{Key: "R", Label: "restore", Target: restoreID, Source: plugin.ActionRow},
		},
		Run: runRemoved,
	}
}

func restoreCapability() plugin.Capability {
	return plugin.Capability{
		ID: restoreID, Summary: "Put removed notes back where they were",
		Keywords: []string{"deleted", "undelete", "undo", "recover"},
		Safety:   plugin.Write, HumanOnly: true, Flash: true,
		Description: "The undo for `note.rm`, for one id or several, all or none. A note comes back as it was, under " +
			"the id it had: under its parent where that is still there, at the top where it is not. The sub-notes " +
			"that moved up when it went come back under it, except one that was moved somewhere else since.",
		Inputs: []plugin.Field{
			{Name: "id", Type: plugin.StringSlice, Positional: true, Required: true,
				Help: "id of a removed note, or several", Suggest: suggestRemovedIDs},
		},
		Run: runRestore,
	}
}

// removedIndex is index among the notes that were removed and are still kept.
func removedIndex(s itemstore.Store, id int) (int, bool) {
	i := slices.IndexFunc(s.Removed, func(r itemstore.Removed) bool { return r.ID == id })
	return max(i, 0), i >= 0
}

// takeKept takes the removed note id out of what is kept.
func takeKept(s *itemstore.Store, id int) itemstore.Removed {
	i, _ := removedIndex(*s, id)
	kept := s.Removed[i]
	s.Removed = slices.Delete(s.Removed, i, i+1)
	return kept
}

func runRemove(_ context.Context, req plugin.Request) (view.View, error) {
	ids, verr := namedIDs(req, "note.rm")
	if verr != nil {
		return nil, verr
	}
	// Held across the whole load-decide-save below — see itemstore.Lock.
	unlock, err := itemstore.Lock(storeFile)
	if err != nil {
		return nil, err
	}
	defer unlock()
	s, err := load()
	if err != nil {
		return nil, err
	}
	purge := req.Bool("purge")
	for _, id := range ids {
		// --purge also finishes off a note removed earlier, which is the one
		// case a note can be absent from every list and still be here.
		if _, kept := removedIndex(s, id); kept && purge {
			continue
		}
		if _, verr := find(req.Surface(), s, id); verr != nil {
			return nil, verr
		}
	}
	r := removal{
		purge: purge, dryRun: req.DryRun, now: time.Now(),
		// The footer of the TUI has one line of the screen's width for it, and
		// the way back is what has to be read there: what the note was, and what
		// moves with it, was on the page that asked, a key before.
		brief: req.Surface() == plugin.SurfaceTUI && !req.DryRun && !purge && len(ids) == 1,
	}
	lines := make([]string, 0, len(ids))
	for _, id := range ids {
		lines = append(lines, r.take(&s, id))
	}
	body := strings.Join(lines, "\n")
	if !purge {
		between := " — "
		if len(ids) > 1 {
			between = "\n"
		}
		body += between + wayBack(req, ids, r.now)
	}
	if !req.DryRun {
		if err := save(s); err != nil {
			return nil, err
		}
	}
	return view.Text{Body: body}, nil
}

// wayBack says until when notes just removed can be put back, and how whoever
// is told can have it done. An agent cannot, and is told whom to ask; what its
// dry run says is read by the operator it would be asking, on the page that
// asks them to approve the call.
func wayBack(req plugin.Request, ids []int, now time.Time) string {
	sf := req.Surface()
	said := "restorable until " + dayOf(now.Add(itemstore.RemovedKept), now)
	// Past what is kept, the first ones named have already been dropped.
	if len(ids) > itemstore.MaxRemoved {
		said = "the last " + strconv.Itoa(itemstore.MaxRemoved) + " are " + said
	}
	how, call := "with", plugin.SurfaceCLI.Call(restoreID, idsArg(ids))
	// A line naming every note of a long list is a line nobody reads or types.
	if len(ids) > mostNamed {
		how, call = "from", plugin.SurfaceCLI.Call(removedID)
	}
	switch {
	case sf == plugin.SurfaceTUI:
		return said + " from " + sf.CapabilityName(removedID)
	case sf != plugin.SurfaceMCP:
		return said + " " + how + " `" + call + "`"
	case req.DryRun:
		return said
	}
	return said + ": " + plugin.AskOperator(strings.TrimPrefix(call, "rta "))
}

// mostNamed is how many notes a call spelled in an answer names one by one.
const mostNamed = 10

// removal is one call of note.rm: what it does to each note it names, and how it
// says so.
type removal struct {
	purge, dryRun, brief bool
	now                  time.Time
}

// take removes note id from s, or purges it, and says so. In a dry run too,
// where s is a copy nobody saves: what is said of a note named after its parent
// in one call depends on the parent having gone first.
func (r removal) take(s *itemstore.Store, id int) string {
	if _, live := index(*s, id); !live {
		kept := takeKept(s, id)
		if r.dryRun {
			return fmt.Sprintf("would purge the removed note %d: %s", id, kept.Title)
		}
		// Without its title, which went out of every answer with the removal:
		// an agent that names an id nobody listed to it learns nothing of what
		// was in the note.
		return fmt.Sprintf("purged note %d — it was removed %s, and is gone now", id, format.Ago(kept.RemovedAt))
	}
	it, movedUp := removeNote(s, id)
	if !r.purge {
		s.Removed = append(s.Removed, itemstore.Removed{Item: it, RemovedAt: r.now})
	}
	verb, went, end := "remove", "moved up", ""
	if r.purge {
		verb, end = "purge", " — it is gone now"
	}
	if r.dryRun {
		verb, went = "would "+verb, "would move up"
		if r.purge {
			end = " — no restore"
		}
	} else {
		verb += "d"
	}
	line := verb + " note " + strconv.Itoa(id)
	if r.brief {
		return line
	}
	line += ": " + it.Title
	if movedUp > 0 {
		line += " (" + format.CountOf(movedUp, "sub-note") + " " + went + ")"
	}
	return line + end
}

// removeNote takes note id out of the notes in s and hands its sub-notes to its
// parent, each noted as moved up from it (itemstore.Item.MovedUpFrom). The note
// is looked up afresh each time, so a call removing several can name a note and
// its sub-note in either order.
func removeNote(s *itemstore.Store, id int) (removed itemstore.Item, movedUp int) {
	i, _ := index(*s, id)
	// A note an old rm left as its own parent has no parent to hand its
	// sub-notes up to but itself, which is going: they go to the top, or
	// they were left under a note that was no longer there.
	if s.Items[i].Parent == id {
		s.Items[i].Parent = 0
	}
	removed = s.Items[i]
	// Sub-notes move up to the removed note's parent — never silently
	// orphaned or deleted along with it.
	for j := range s.Items {
		if s.Items[j].Parent != id {
			continue
		}
		s.Items[j].Parent = removed.Parent
		s.Items[j].MovedUpFrom = append(s.Items[j].MovedUpFrom, id)
		// A store an edit put in a cycle before edit refused one: the
		// removed note's parent can be its own sub-note, and moving
		// that sub-note up would make it its own parent, or one of a
		// smaller cycle. The top is where it is seen.
		if reaches(*s, removed.Parent, s.Items[j].ID) {
			s.Items[j].Parent = 0
		}
		movedUp++
	}
	s.Items = slices.Delete(s.Items, i, i+1)
	return removed, movedUp
}

func runRemoved(_ context.Context, req plugin.Request) (view.View, error) {
	s, err := load()
	if err != nil {
		return nil, err
	}
	sf := req.Surface()
	t := view.Table{Columns: []view.Column{
		{Name: "ID", Kind: view.KindNumber, Role: view.RoleID},
		{Name: "Removed", Kind: view.KindTimestamp},
		{Name: "Kept For", Kind: view.KindDuration},
		{Name: "Note", Role: view.RoleTitle},
	}, Empty: "Nothing removed — " + sf.CapabilityName("note.rm") + " keeps what it removes here for " + keptFor +
		", until " + sf.CapabilityName(restoreID) + " puts it back or " + sf.InputName("purge") + " destroys it"}
	now := time.Now()
	for _, r := range slices.Backward(s.Removed) {
		left := max(r.KeptUntil().Sub(now), 0)
		said := format.Left(left)
		// Past its time and still in the file, which no read changes.
		if left == 0 {
			said = "until a change"
		}
		t.Add(view.Count(r.ID), view.Ago(r.RemovedAt), view.Duration(said, left), view.Plain(r.Title))
	}
	t.Total = len(t.Rows)
	return t, nil
}

func runRestore(_ context.Context, req plugin.Request) (view.View, error) {
	sf := req.Surface()
	ids, verr := namedIDs(req, restoreID)
	if verr != nil {
		return nil, verr
	}
	// Held across the whole load-decide-save below — see itemstore.Lock.
	unlock, err := itemstore.Lock(storeFile)
	if err != nil {
		return nil, err
	}
	defer unlock()
	s, err := load()
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, live := index(s, id); live {
			return nil, view.Errorf("note.restore.live", "note %d is in the notebook, not removed", id).
				WithHint("`" + sf.Call("note.show", idArg(id)) + "` shows it").WithInput("id")
		}
		if _, kept := removedIndex(s, id); !kept {
			return nil, view.Errorf("note.notfound", "no removed note with id %d", id).
				WithHint(sf.CapabilityName(removedID) + " lists the ones that can be put back").WithInput("id")
		}
	}
	verb := "restored"
	if req.DryRun {
		verb = "would restore"
	}
	gone := putBack(&s, ids)
	lines := make([]string, 0, len(ids))
	for _, id := range ids {
		i, _ := index(s, id)
		it := s.Items[i]
		var where []string
		switch {
		case it.Parent != 0:
			where = append(where, fmt.Sprintf("under note %d", it.Parent))
		case gone[id] != 0:
			where = append(where, fmt.Sprintf("at the top, since note %d is not there", gone[id]))
		}
		if n := len(itemstore.Children(s, id)); n > 0 {
			where = append(where, format.CountOf(n, "sub-note")+" under it")
		}
		line := fmt.Sprintf("%s note %d: %s", verb, id, it.Title)
		if len(where) > 0 {
			line += " — " + strings.Join(where, ", ")
		}
		lines = append(lines, line)
	}
	if !req.DryRun {
		if err := save(s); err != nil {
			return nil, err
		}
	}
	return view.Text{Body: strings.Join(lines, "\n")}, nil
}

// putBack takes the removed notes ids back into the notes of s, and says which
// of them had a parent that is not there, by the id of that parent.
//
// All of them first, then who is under whom, so that a note and its parent
// named in one call find each other in either order. A place that would close a
// circle is not taken: what is around a note can have been moved since it went,
// and two notes each under the other are in no list.
func putBack(s *itemstore.Store, ids []int) (gone map[int]int) {
	was := make(map[int]int, len(ids))
	for _, id := range ids {
		it := takeKept(s, id).Item
		was[id], it.Parent = it.Parent, 0
		// Among the others in the order they were written, which is the order a
		// list without due dates is read in.
		at := slices.IndexFunc(s.Items, func(other itemstore.Item) bool { return other.ID > id })
		if at < 0 {
			at = len(s.Items)
		}
		s.Items = slices.Insert(s.Items, at, it)
	}
	gone = map[int]int{}
	for _, id := range ids {
		i, _ := index(*s, id)
		parent := was[id]
		switch _, live := index(*s, parent); {
		case parent == 0:
		case live && !reaches(*s, parent, id):
			s.Items[i].Parent = parent
		case !live:
			gone[id] = parent
			// As a sub-note its parent's removal moved up: it goes back under
			// that one if that one is put back later.
			s.Items[i].MovedUpFrom = append(s.Items[i].MovedUpFrom, parent)
		}
	}
	for _, id := range ids {
		for i := range s.Items {
			if goesBackUnder(&s.Items[i], id) && !reaches(*s, id, s.Items[i].ID) {
				s.Items[i].Parent = id
			}
		}
		// A sub-note removed after it moved up is under it again as well, for
		// when it is put back itself.
		for i := range s.Removed {
			if goesBackUnder(&s.Removed[i].Item, id) {
				s.Removed[i].Parent = id
			}
		}
	}
	return gone
}

// goesBackUnder reports whether it was under note id until that one was removed,
// and drops that from what it was moved up from, with everything further up:
// whatever was removed over id is id's to go back under.
func goesBackUnder(it *itemstore.Item, id int) bool {
	at := slices.Index(it.MovedUpFrom, id)
	if at < 0 {
		return false
	}
	it.MovedUpFrom = it.MovedUpFrom[:at]
	return true
}
