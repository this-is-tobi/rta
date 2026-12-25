package note

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/itemstore"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// keptFor is how long a removed note is kept, as the texts say it.
var keptFor = format.CountOf(int(itemstore.RemovedKept/(24*time.Hour)), "day")

// removedIndex is index among the notes that were removed and are still kept.
func removedIndex(s itemstore.Store, id int) (int, bool) {
	i := slices.IndexFunc(s.Removed, func(r itemstore.Removed) bool { return r.ID == id })
	return max(i, 0), i >= 0
}

func runRemove(_ context.Context, req plugin.Request) (view.View, error) {
	ids, verr := namedIDs(req.Surface(), req)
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
	now := time.Now()
	lines := make([]string, 0, len(ids)+1)
	for _, id := range ids {
		lines = append(lines, takeOut(&s, id, purge, req.DryRun, now))
	}
	body := strings.Join(lines, "\n")
	if !purge {
		between := " — "
		if len(ids) > 1 {
			between = "\n"
		}
		body += between + "kept until " + dayOf(now.Add(itemstore.RemovedKept), now)
	}
	if !req.DryRun {
		if err := save(s); err != nil {
			return nil, err
		}
	}
	return view.Text{Body: body}, nil
}

// takeOut removes note id from s, or purges it, and says so. In a dry run too,
// where s is a copy nobody saves: what is said of a note named after its parent
// in one call depends on the parent having gone first.
func takeOut(s *itemstore.Store, id int, purge, dryRun bool, now time.Time) string {
	if _, live := index(*s, id); !live {
		i, _ := removedIndex(*s, id)
		r := s.Removed[i]
		s.Removed = slices.Delete(s.Removed, i, i+1)
		if dryRun {
			return fmt.Sprintf("would purge the removed note %d: %s", id, r.Title)
		}
		// Without its title, which went out of every answer with the removal:
		// an agent that names an id nobody listed to it learns nothing of what
		// was in the note.
		return fmt.Sprintf("purged note %d — it was removed %s, and is gone now", id, format.Ago(r.RemovedAt))
	}
	it, movedUp := removeNote(s, id)
	if !purge {
		s.Removed = append(s.Removed, itemstore.Removed{Item: it, RemovedAt: now})
	}
	verb, went, end := "remove", "moved up", ""
	if purge {
		verb, end = "purge", " — it is gone now"
	}
	if dryRun {
		verb, went = "would "+verb, "would move up"
		if purge {
			end = " — no restore"
		}
	} else {
		verb += "d"
	}
	line := fmt.Sprintf("%s note %d: %s", verb, id, it.Title)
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
