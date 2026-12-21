package tui

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/theme"
)

// A group of the ? overlay names part of a pane, so it is drawn as a pane's
// name and not as a table's heading, which is muted.
func TestAGroupOfTheKeysOverlayIsNamedAsAPaneIs(t *testing.T) {
	blocks := helpBlocks([]hintItem{{display: "q", label: "quit", group: groups[0]}}, 3, 40)
	if len(blocks) != 1 || len(blocks[0]) < 2 {
		t.Fatalf("one key of one group gave %q", blocks)
	}
	if got, want := blocks[0][0], theme.PanelTitle.Render(groups[0].String()); !strings.Contains(got, want) {
		t.Errorf("the group is drawn %q, want %q", got, want)
	}
}
