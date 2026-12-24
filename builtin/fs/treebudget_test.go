package fs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// linked is a tree of ten directories of ten, each holding six links, so that what a
// walk looked at is counted by the targets it asked to be told (Request.LinkTarget).
func linked(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for i := range 10 {
		for j := range 10 {
			dir := filepath.Join(root, fmt.Sprintf("area-%d", i), fmt.Sprintf("project-%d", j))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			for k := range 6 {
				if err := os.Symlink("elsewhere", filepath.Join(dir, fmt.Sprintf("link-%d", k))); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	return root
}

// looked runs fs.tree under a budget and counts the links its walk read.
func looked(t *testing.T, budget int, values map[string]any) (view.View, int) {
	t.Helper()
	n := 0
	req := plugin.NewRequest(values, false, false).WithSurface(plugin.SurfaceMCP).WithAnswerBudget(budget).
		WithLinkTargets(func(_, target string) string { n++; return target })
	v, err := runTree(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return v, n
}

// A tree too large to hand to an agent is the tree of fewer levels, which says of each
// directory it does not open how much is in it, and that it is not all that was asked
// for. The walk stops where the answer is full and does not see the rest first.
func TestATreeOverTheBudgetIsTheTreeOfFewerLevels(t *testing.T) {
	root := linked(t)
	ask := func(depth int) map[string]any { return map[string]any{"path": root, "depth": depth, "limit": 500} }

	v, read := looked(t, 8<<10, ask(5))
	got := v.(view.Tree)
	// All five levels are tried and then three, which is every link twice for a walk
	// that does not stop.
	if read > 450 {
		t.Errorf("the walks read %d links for an answer that shows none of the 600", read)
	}
	if len(got.Warnings) != 1 || got.Warnings[0].Code != "core.mcp.result.cut" ||
		!strings.Contains(got.Warnings[0].Message, "2 levels") || !strings.Contains(got.Warnings[0].Hint, `"path"`) {
		t.Errorf("the tree says %+v of what it left out", got.Warnings)
	}
	fewer, _ := looked(t, 0, ask(2))
	if !reflect.DeepEqual(got.Roots, fewer.(view.Tree).Roots) {
		t.Errorf("it is not the tree of two levels:\n%+v\n%+v", got.Roots, fewer)
	}
	if project := got.Roots[0].Children[0].Children[0]; project.Detail != "6 entries" {
		t.Errorf("a directory that was not opened says %q", project.Detail)
	}

	whole, read := looked(t, 1<<20, ask(5))
	unbounded, _ := looked(t, 0, ask(5))
	if read != 600 || !reflect.DeepEqual(whole, unbounded) {
		t.Errorf("a tree that fits was walked for %d links, want 600 once, and is the one with no budget: %v",
			read, reflect.DeepEqual(whole, unbounded))
	}
}

// The page beside the tree counts what the tree shows and not what a walk that was given
// up had seen.
func TestTheDetailOfACutTreeIsAboutTheTreeShown(t *testing.T) {
	root := linked(t)
	v, _ := looked(t, 12<<10, map[string]any{"path": root, "depth": 5, "limit": 500, "detail": true})
	page := map[string]view.View{}
	for _, s := range v.(view.Sections).Items {
		page[s.ID] = s.View
	}
	if w := page["tree"].(view.Tree).Warnings; len(w) != 1 {
		t.Errorf("the tree has the warnings %+v, want the one that it was cut", w)
	}
	said := fmt.Sprint(page["summary"], page["not-shown"])
	for _, want := range []string{"110 directories · 0 files", "2 levels", "600 entries in 100 directories"} {
		if !strings.Contains(said, want) {
			t.Errorf("the page does not say %q: %s", want, said)
		}
	}

	// A budget that the rest of the page takes whole is not one without an end.
	v, _ = looked(t, besideTheTree, map[string]any{"path": root, "depth": 5, "limit": 500, "detail": true})
	for _, s := range v.(view.Sections).Items {
		if tree, ok := s.View.(view.Tree); ok && len(tree.Warnings) != 1 {
			t.Errorf("with no room for a tree, all of it is shown: %d warnings", len(tree.Warnings))
		}
	}
}
