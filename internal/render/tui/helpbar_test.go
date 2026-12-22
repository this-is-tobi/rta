package tui

import (
	"strings"
	"testing"
)

// A footer too short for everything still says how to leave. Esc and q ranked
// below the screen's own actions and navigation, so at fifty columns the plugin
// pane's bar was full before it reached them and dropped both, ending in "…"
// on a screen that did not say how to get out of it. One way out is enough: esc
// where there is a screen to go back to, q where there is none.
func TestANarrowFooterAlwaysSaysHowToLeave(t *testing.T) {
	for _, width := range []int{60, 50, 40, 30} {
		m, _ := realModel(t, width, 30)
		cold := footerOf(m.dashboardView(), footerMaxLines)
		if !strings.Contains(cold, "q quit") {
			t.Errorf("the search bar at %d columns does not say how to quit:\n%s", width, cold)
		}
		m.selected = 1
		if bar := footerOf(m.dashboardView(), footerMaxLines); !strings.Contains(bar, "q quit") {
			t.Errorf("the dashboard at %d columns does not say how to quit:\n%s", width, bar)
		}
		if bar := footerOf(m.pluginsView(), footerMaxLines); !strings.Contains(bar, "esc back") {
			t.Errorf("plugins at %d columns does not say how to go back:\n%s", width, bar)
		}
	}
}

// And the way to the rest of the keys outlasts the screen's own: a bar that
// ended in "…" at forty columns left out the one key that lists what it
// dropped.
func TestANarrowDashboardFooterKeepsHelp(t *testing.T) {
	for _, width := range []int{60, 50, 40} {
		m, _ := realModel(t, width, 30)
		if bar := footerOf(m.dashboardView(), footerMaxLines); !strings.Contains(bar, "? help") {
			t.Errorf("the dashboard at %d columns dropped \"? help\":\n%s", width, bar)
		}
	}
}

// A confirmation outlasts how to leave, so a save is never silent, and both
// fit: the flash is cut to a line and the bar has two.
func TestANarrowFooterKeepsTheFlashAndHowToLeave(t *testing.T) {
	const long = "saved profile proj1-staging — covers pg, s3 and vault, and the switch lapses in 8h"
	for _, width := range []int{80, 60, 40} {
		m, _ := realModel(t, width, 30)
		m.selected = 1
		m.flash = long
		bar := footerOf(m.dashboardView(), footerMaxLines)
		if !strings.Contains(bar, "✓ saved profile") || !strings.Contains(bar, "q quit") {
			t.Errorf("at %d columns the flash and \"q quit\" did not both survive:\n%s", width, bar)
		}
	}
}

// A bar that ends in "…" points at keys it cannot show, and "? help" is how
// they are found: it stays wherever the screen answers it. The plugin pane's
// bar at forty columns kept its own actions and dropped it.
func TestABarThatDroppedKeysStillOffersHelp(t *testing.T) {
	m, _ := realModel(t, 100, 40)
	for screen := modeDashboard; screen <= modeConfirm; screen++ {
		n := m
		n.mode = screen
		if !n.helpOffered(screen) {
			continue
		}
		for width := 80; width >= 30; width -= 10 {
			bar := barAt(n, screen, width)
			if strings.Contains(bar, "…") && !strings.Contains(bar, "? help") {
				t.Errorf("%s at %d columns dropped keys and \"? help\" with them:\n%s", screenName(screen), width, bar)
			}
		}
	}
}

// While the filter box holds the keyboard the bar names what the box answers.
// It went on offering "q quit", "/ filter" and "esc back" over a box where q
// and / are letters of the query and esc clears it instead of leaving. What
// leaves is ctrl+c, which the command list has.
func TestTheCatalogueBarNamesWhatTheFilterBoxAnswers(t *testing.T) {
	m, _ := realModel(t, 100, 30)
	m.mode = modeBrowse
	m = press(t, m, "/")
	bar := footerOf(m.browseView(), footerMaxLines)
	for _, want := range []string{"esc clear", "enter apply", "ctrl+k commands"} {
		if !strings.Contains(bar, want) {
			t.Errorf("the bar over the filter box lacks %q:\n%s", want, bar)
		}
	}
	keys := plainFooter(m)
	if !strings.Contains(keys, "ctrl+c quit") {
		t.Errorf("the filter box does not offer the key that quits:\n%s", keys)
	}
	for _, gone := range []string{"q quit", "/ filter", "esc back", "? help"} {
		if strings.Contains(keys, gone) {
			t.Errorf("the filter box still offers %q:\n%s", gone, keys)
		}
	}

	if m = press(t, m, "q"); m.mode != modeBrowse || m.list.FilterValue() != "q" {
		t.Errorf("q while filtering did not type into the box: mode %v, query %q", m.mode, m.list.FilterValue())
	}
}

// The arrows on the profiles panes move the cursor between the rows the other
// keys act on, so they are "select", as on every other list. They said
// "scroll", the word for a page of text with nothing to pick.
func TestTheProfilePanesCallTheArrowsSelect(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	for _, screen := range []mode{modeProfiles, modeProfilePlugins} {
		bar := plain(fitHintBar(120, footerMaxLines, m.footerItems(screen)...))
		if !strings.Contains(bar, "↑↓ select") || strings.Contains(bar, "scroll") {
			t.Errorf("%s calls its arrows something else:\n%s", screenName(screen), bar)
		}
	}
}

// With no environment configured the profiles pane offers what can be done:
// make one, leave. It offered to select, use, configure and delete nothing.
func TestAnEmptyProfilesPaneOffersOnlyWhatCanBeDone(t *testing.T) {
	m, _ := realModel(t, 100, 30)
	m.profiles = nil
	bar := plain(fitHintBar(m.width, footerMaxLines, m.footerItems(modeProfiles)...))
	for _, want := range []string{"n new", "esc back", "q quit"} {
		if !strings.Contains(bar, want) {
			t.Errorf("the bar lacks %q:\n%s", want, bar)
		}
	}
	for _, gone := range []string{"use", "configure", "delete", "select"} {
		if strings.Contains(bar, gone) {
			t.Errorf("the bar offers %q over nothing:\n%s", gone, bar)
		}
	}
}

// An environment that holds no plugin offers the same: make one, leave.
func TestAnEnvironmentWithNoPluginOffersOnlyWhatCanBeDone(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	m.profileOpen = m.profiles[0].name
	row, _ := m.openProfile()
	row.conns = nil
	for i := range m.profiles {
		if m.profiles[i].name == m.profileOpen {
			m.profiles[i] = row
		}
	}
	bar := plain(fitHintBar(120, footerMaxLines, m.footerItems(modeProfilePlugins)...))
	for _, want := range []string{"n new", "esc back", "q quit"} {
		if !strings.Contains(bar, want) {
			t.Errorf("the bar lacks %q:\n%s", want, bar)
		}
	}
	for _, gone := range []string{"configure", "credential", "delete"} {
		if strings.Contains(bar, gone) {
			t.Errorf("the bar offers %q over nothing:\n%s", gone, bar)
		}
	}
}
