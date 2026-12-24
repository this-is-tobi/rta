package kv

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A store whose map is more than an agent can be handed is drawn with its folders
// closed, each with the count of its keys, and says so: it was refused, with advice
// about inputs kv.tree does not have.
func TestATreeOverTheBudgetHasItsFoldersClosed(t *testing.T) {
	setup(t)
	var keys []string
	for i := range 4 {
		for j := range 25 {
			keys = append(keys, fmt.Sprintf("team-%d/service-with-a-name/key-%02d", i, j))
		}
	}
	setKeys(t, append(keys, "alone")...)

	tree := func(budget int, folder string) view.Tree {
		v, err := runTree(context.Background(),
			req(map[string]any{"folder": folder}, false).WithSurface(plugin.SurfaceMCP).WithAnswerBudget(budget))
		if err != nil {
			t.Fatal(err)
		}
		return v.(view.Tree)
	}
	all := tree(0, "")
	if fits := tree(64<<10, ""); fmt.Sprint(fits) != fmt.Sprint(all) || len(fits.Warnings) != 0 {
		t.Errorf("a tree that fits is %+v, want it whole", fits)
	}

	got := tree(1200, "")
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > 1200 {
		t.Errorf("the tree is %d bytes", len(raw))
	}
	for _, want := range []string{`"team-3/"`, `"alone"`, `"service-with-a-name/"`, `"25 keys"`, `the \"folder\" argument`, "2 levels", "core.mcp.result.cut"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the tree does not say %s: %s", want, raw)
		}
	}
	if strings.Contains(string(raw), "key-0") {
		t.Errorf("a folder that is closed shows its keys: %s", raw)
	}

	// The folder it is narrowed to is a level of its own.
	if one := tree(4<<10, "team-0"); len(one.Warnings) != 0 || one.Roots[0].Label != "team-0/" ||
		len(one.Roots[0].Children[0].Children) != 25 {
		t.Errorf("one folder is %+v, want all of it", one)
	}
	if one := tree(900, "team-0"); len(one.Warnings) != 1 || len(one.Roots[0].Children) != 1 ||
		len(one.Roots[0].Children[0].Children) != 0 {
		t.Errorf("one folder over the budget is %+v, want what is in it closed", one)
	}
}
