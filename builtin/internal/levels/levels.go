// Package levels answers with as many levels of a tree as the surface hands on.
//
// **A tree over what an agent can be given was walked whole, built whole and then
// refused**, with the advice to ask for fewer levels. A tree of fewer levels is a whole
// answer: each branch it does not open says how much is in it. So the capability takes
// the advice itself, and says that it did.
//
// Whole levels, and not as many branches as fit: a tree that is open to the bottom in its
// first branches and closed in the rest reads as though the rest were empty of what the
// first ones have.
package levels

import (
	"fmt"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Room is what is left of a budget while a tree is built, so that a walk can stop once
// what it found is over it. It counts no more than the nodes will weigh, so a tree that
// fits is never stopped. A nil Room has no end.
type Room struct{ left int }

// Take counts nodes that are part of the tree. Their children are not counted with
// them: whoever built those has.
func (r *Room) Take(nodes []view.Node) {
	if r == nil {
		return
	}
	for _, n := range nodes {
		if n.Label == view.CutLabel {
			// Sent as a warning, with more words than it is drawn with.
			r.left -= len(n.Detail)
			continue
		}
		r.left -= len(`{"label":""}`) + len(n.Label)
		if n.Detail != "" {
			r.left -= len(`"detail":"",`) + len(n.Detail)
		}
	}
}

// Spent is whether the tree is over its budget already, whatever is still to be found.
func (r *Room) Spent() bool { return r != nil && r.left < 0 }

// warningRoom is what the warning that a tree was cut is given of the budget.
const warningRoom = 512

// Fit is the tree build makes of as many levels as budget holds, asked at the most, and
// how many those are. A budget of 0 holds any tree.
//
// All of them are tried first, so a tree that fits is built once. After that it is twice
// the levels that fit, or halfway to the fewest that do not, whichever is less: a tree is
// known by building it, and one try per level built a folder nested hundreds deep, or a
// key with a thousand slashes, that many times over. asked is no measure of either, since
// it is what the caller typed. build hands back what it had when the room was spent.
//
// A tree whose first level alone is over the budget is handed back with that level whole,
// for the surface to refuse as it does any answer it cannot cut: there is no smaller
// tree, and what to change is the surface's to say.
func Fit(budget, asked int, build func(levels int, room *Room) view.Tree) (view.Tree, int) {
	if budget <= 0 || asked <= 1 {
		return build(asked, nil), asked
	}
	room := &Room{left: budget}
	if whole := build(asked, room); !room.Spent() && weight(whole) <= budget {
		return whole, asked
	}
	best, shown, over := build(1, nil), 1, asked
	for shown+1 < over {
		n := shown + min(shown, (over-shown)/2)
		room = &Room{left: budget}
		if next := build(n, room); room.Spent() || weight(next)+warningRoom > budget {
			over = n
		} else {
			best, shown = next, n
		}
	}
	return best, shown
}

// weight is what a tree weighs as a surface sends it.
func weight(t view.Tree) int {
	m, err := view.ToMap(t)
	if err != nil {
		return 0
	}
	raw, err := view.Marshal(m)
	if err != nil {
		return 0
	}
	return len(raw)
}

// Cut is the warning of a tree that shows fewer levels than there are to show. hint is
// how to see the rest.
//
// The code is the one a table cut for the same reason has: whoever reads one of them
// needs no second rule for the other.
func Cut(shown int, hint string) view.Error {
	return view.Error{Code: "core.mcp.result.cut",
		Message: fmt.Sprintf("showing %s of the tree: more is too large for one tool result", format.CountOf(shown, "level")),
		Hint:    hint}
}
