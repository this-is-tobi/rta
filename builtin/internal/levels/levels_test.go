package levels

import (
	"fmt"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// wide is a tree of deep levels with three branches at each, and counts what it built.
type wide struct {
	deep, builds, nodes int
}

func (w *wide) build(n int, room *Room) view.Tree {
	w.builds++
	return view.Tree{Roots: w.level(1, n, room)}
}

func (w *wide) level(at, last int, room *Room) []view.Node {
	if at > last || at > w.deep || room.Spent() {
		return nil
	}
	var out []view.Node
	for i := range 3 {
		w.nodes++
		out = append(out, view.Node{Label: fmt.Sprintf("branch-%d/", i), Detail: "3 entries", Children: w.level(at+1, last, room)})
	}
	room.Take(out)
	return out
}

func TestATreeThatFitsIsBuiltOnceAndWhole(t *testing.T) {
	for _, budget := range []int{0, 1 << 20} {
		w := &wide{deep: 4}
		tree, shown := Fit(budget, 9, w.build)
		if want, _ := Fit(0, 9, (&wide{deep: 4}).build); shown != 9 || weight(tree) != weight(want) {
			t.Errorf("a budget of %d shows %d of 9 levels, %d bytes of %d", budget, shown, weight(tree), weight(want))
		}
		if w.builds != 1 {
			t.Errorf("a tree that fits %d was built %d times", budget, w.builds)
		}
	}
}

// The levels shown are the most that fit: with the warning, the tree is within the
// budget, and with one level more it is not.
func TestATreeOverTheBudgetIsAsManyLevelsAsFit(t *testing.T) {
	for _, budget := range []int{2 << 10, 5 << 10, 20 << 10, 80 << 10} {
		tree, shown := Fit(budget, 12, (&wide{deep: 9}).build)
		tree.Warnings = []view.Error{Cut(shown, strings.Repeat("h", 100))}
		if got := weight(tree); got > budget {
			t.Errorf("%d levels weigh %d, over the %d there is", shown, got, budget)
		}
		if more, _ := Fit(0, shown+1, (&wide{deep: 9}).build); weight(more)+warningRoom <= budget {
			t.Errorf("a budget of %d shows %d levels, and %d weigh %d", budget, shown, shown+1, weight(more))
		}
		if whole, _ := Fit(0, shown, (&wide{deep: 9}).build); fmt.Sprint(whole.Roots) != fmt.Sprint(tree.Roots) {
			t.Errorf("the %d levels shown are not the tree of %d levels", shown, shown)
		}
	}
}

// What a tree over its budget costs is a few budgets and not the tree.
func TestABuildStopsOnceItsBudgetIsSpent(t *testing.T) {
	all := &wide{deep: 11}
	Fit(0, 11, all.build)
	w := &wide{deep: 11}
	Fit(4<<10, 11, w.build)
	if w.nodes > all.nodes/100 {
		t.Errorf("%d nodes were built for an answer of 4 KiB, of the %d there are", w.nodes, all.nodes)
	}
}

// There is no smaller tree than one level, so it is handed back whole, and the surface
// says of it what it says of any answer it cannot cut.
func TestAFirstLevelOverTheBudgetIsHandedBackWhole(t *testing.T) {
	flat := func(_ int, room *Room) view.Tree {
		var out []view.Node
		for i := range 500 {
			out = append(out, view.Node{Label: fmt.Sprintf("entry-%03d", i)})
		}
		room.Take(out)
		return view.Tree{Roots: out}
	}
	for _, asked := range []int{1, 3} {
		if tree, shown := Fit(1<<10, asked, flat); shown != 1 || len(tree.Roots) != 500 {
			t.Errorf("asked for %d levels: %d shown, with %d entries of 500", asked, shown, len(tree.Roots))
		}
	}
}

// What a branch leaves out is drawn in a word and sent as a warning, which weighs more.
func TestTheRoomTakenIsNeverMoreThanTheTreeWeighs(t *testing.T) {
	nodes := []view.Node{{Label: "a"}, {Label: "b/", Detail: "\"quoted\""}, {Label: view.CutLabel, Detail: "3 more"}}
	room := &Room{left: 1 << 10}
	room.Take(nodes)
	if took, weighs := 1<<10-room.left, weight(view.Tree{Roots: nodes}); took > weighs {
		t.Errorf("%d bytes were taken for a tree of %d", took, weighs)
	}
}
