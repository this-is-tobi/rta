//go:build !race

// Without the race detector, which allocates for itself, so that the bytes counted here
// would be its own as much as the search's.

package tui

import (
	"runtime"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A key typed in the line of a search, and a step to the next match, cost what they do on
// a short page however long the page is: the lines are not given to the pane again, which
// copies every one of them and measures it.
func TestASearchCostsNoMoreOnALongPage(t *testing.T) {
	says := map[int]string{50: "refused", 120: "refused", 250: "refused"}
	spent := func(m Model, keys ...tea.KeyPressMsg) uint64 {
		const times = 20
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for i := range times {
			next, _ := m.Update(keys[i%len(keys)])
			m = next.(Model)
			_ = m.paneView()
		}
		runtime.ReadMemStats(&after)
		return (after.TotalAlloc - before.TotalAlloc) / times
	}
	inSections := func(n int) view.View {
		page := pageWithNoList()
		page.Items[0].View = facts(n, says)
		return page
	}
	aList := func(n int) view.View {
		page := machinePage()
		page.Items[2].View = saying(saying(graded("disk", n, "failed"), 50, "refused"), 250, "refused")
		return page
	}
	const linesAlone = 10_000 * 16 // a slice of them, which is a string's header each
	// A step between two rows of a list moves the cursor, and costs what that does.
	list := searchFor(t, machineOn(t, aList(10_000), 80, 24), "refused")
	short := searchFor(t, machineOn(t, aList(300), 80, 24), "refused")
	if few, many := spent(short, pressFor("backspace"), pressFor("d")), spent(list, pressFor("backspace"), pressFor("d")); many > few+linesAlone/4 {
		t.Errorf("a page with a list: a key typed allocates %d bytes on 10,000 rows and %d on 300", many, few)
	}
	if step, down := spent(list, pressFor("down"), pressFor("up")), spent(press(t, list, "esc"), pressFor("down"), pressFor("up")); step > down+linesAlone {
		t.Errorf("a page with a list: a step allocates %d bytes, and one of the cursor %d", step, down)
	}
	for of, page := range map[string]func(n int) view.View{
		"a text": func(n int) view.View { return lined(n, says) }, "fields": func(n int) view.View { return facts(n, says) }, "sections": inSections,
	} {
		short := lookFor(t, readingPage(t, page(300), 80, 24), "refused")
		long := lookFor(t, readingPage(t, page(10_000), 80, 24), "refused")
		for name, keys := range map[string][]string{"a key typed": {"backspace", "d"}, "a step": {"down", "up"}} {
			pressed := []tea.KeyPressMsg{pressFor(keys[0]), pressFor(keys[1])}
			few, many := spent(short, pressed...), spent(long, pressed...)
			if many > few+linesAlone/4 {
				t.Errorf("%s: %s allocates %d bytes on 10,000 lines and %d on 300: the lines alone are %d", of, name, many, few, linesAlone)
			}
		}
	}
}
