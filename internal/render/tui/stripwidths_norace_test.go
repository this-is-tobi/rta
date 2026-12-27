//go:build !race

// One goroutine draws one line some thousands of times here: the race detector finds
// nothing in that, and takes many times as long to say so. strip_test.go draws it under
// the detector.

package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
)

// One line, inside the terminal, at every width, whatever is selected and however many
// calls wait; and what is not on it is counted.
func TestTheStripFitsAndCountsWhatItLeavesOut(t *testing.T) {
	long := []waitingCall{{agent: "claude", call: "kv.set " + strings.Repeat("x", 120), would: strings.Repeat("y ", 90)}}
	made := board(t, 80, 40, nil, troubled()...)
	// Answers that stay current for as long as the widths take: one that is older than its
	// tile's interval is drawn with another mark, which a machine with much to do gets to.
	for k, r := range made.tileRaw {
		r.at = r.at.Add(time.Hour)
		made.tileRaw[k] = r
	}
	for width := 10; width <= 220; width++ {
		m := sizedModel(t, made, width, 40)
		for _, calls := range [][]waitingCall{nil, oneCall(), long, append(oneCall(), oneCall()...)} {
			m := learn(t, m, calls)
			for sel := range m.tiles {
				m.selected = sel
				s := m.strip()
				if strings.Contains(s.line, "\n") || lipgloss.Width(s.line) > width {
					t.Fatalf("%d columns, %d calls, tile %d: %d cells: %q", width, len(calls), sel, lipgloss.Width(s.line), plain(s.line))
				}
				if width < 60 {
					continue
				}
				if len(calls) == 0 && !strings.HasPrefix(plain(s.line), " ● relay.deploy.list 2 failed") {
					t.Fatalf("%d columns, tile %d: the worst of it is not said first: %q", width, sel, plain(s.line))
				}
				shown := strings.Count(plain(s.line), " ● ")
				if len(calls) > 0 {
					shown--
				}
				for _, f := range strings.Split(plain(s.line), " · ") {
					var n int
					if _, err := fmt.Sscanf(strings.TrimSpace(f), "+%d", &n); err == nil {
						shown += n
					}
				}
				if shown != len(m.stripItems()) {
					t.Fatalf("%d columns, %d calls, tile %d: %d of %d things are shown or counted: %q", width, len(calls), sel, shown, len(m.stripItems()), plain(s.line))
				}
			}
		}
	}
}
