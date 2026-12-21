package app

import (
	"testing"

	"github.com/this-is-tobi/rta/internal/render/theme"
)

// A heading of --help names a section, and is drawn as a page's section
// headings are: the primary is for what a person can act on.
func TestAHelpHeadingIsDrawnAsASectionHeadingIs(t *testing.T) {
	got := newHelper(80).heading
	if got.GetForeground() != theme.Label || !got.GetBold() {
		t.Errorf("a --help heading is drawn in %v, bold %v", got.GetForeground(), got.GetBold())
	}
}
