package itemstore

import (
	"slices"
	"time"
)

const (
	// RemovedKept is how long a removed item stays in the store. The slip this
	// is for is noticed in days, and the file is plain JSON: what somebody threw
	// away should not be in it for good.
	RemovedKept = 30 * 24 * time.Hour

	// MaxRemoved is how many removed items are kept, whatever their age: room
	// for a whole list removed in one go, which is the accident with most to
	// lose, and a bound on what a caller adding and removing in a loop can leave
	// in a file that every read parses.
	MaxRemoved = 500
)

// Removed is an item taken out of the store's lists and kept whole.
//
// Beside Items and not a mark on one of them, so that a reader that has never
// heard of it cannot show a removed item as a live one: every list, search,
// count and completion walks Items. An older build drops the field when it
// saves, which loses what was removed and nothing that was not.
type Removed struct {
	Item
	RemovedAt time.Time `json:"removedAt"`
}

// KeptUntil is when a removed item is old enough for the next write to drop it.
func (r Removed) KeptUntil() time.Time { return r.RemovedAt.Add(RemovedKept) }

// settle drops the removed items that are too old or too many, oldest first,
// and what the others still say of them. It is Save's, so that every write is
// the one that finds them and no writer can forget to look.
func (s *Store) settle(now time.Time) {
	// A slice of its own: the caller of Save still holds the old one.
	kept := make([]Removed, 0, len(s.Removed))
	for _, r := range s.Removed {
		if now.Before(r.KeptUntil()) {
			kept = append(kept, r)
		}
	}
	// In the order they were removed, which is the order they are written in.
	kept = kept[max(len(kept)-MaxRemoved, 0):]
	there := make(map[int]bool, len(kept))
	for _, r := range kept {
		there[r.ID] = true
	}
	gone := func(id int) bool { return !there[id] }
	for i := range s.Items {
		s.Items[i].MovedUpFrom = slices.DeleteFunc(s.Items[i].MovedUpFrom, gone)
	}
	for i := range kept {
		kept[i].MovedUpFrom = slices.DeleteFunc(kept[i].MovedUpFrom, gone)
	}
	s.Removed = kept
}
