package net

import (
	"fmt"
	stdnet "net"
	"slices"
	"strings"
	"testing"
	"time"

	probing "github.com/prometheus-community/pro-bing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// pinged is what a run reports of sent probes, those in lost with no answer.
func pinged(sent int, lost ...int) (*probing.Statistics, []reply) {
	stats := &probing.Statistics{PacketsSent: sent, IPAddr: &stdnet.IPAddr{IP: stdnet.IPv4(192, 0, 2, 7)}}
	var replies []reply
	for seq := range sent {
		if !slices.Contains(lost, seq) {
			replies = append(replies, reply{seq: seq, rtt: time.Duration(seq+1) * time.Millisecond})
		}
	}
	stats.PacketsRecv = len(replies)
	stats.PacketLoss = 100 * float64(len(lost)) / float64(sent)
	return stats, replies
}

// A run asked for thirty probes and stopped by its timeout after ten said
// "10/10 (0% loss)", which reads as the thirty having come back.
func TestPingSaysTheTimeoutCutItShort(t *testing.T) {
	stats, replies := pinged(10)
	for _, graph := range []bool{false, true} {
		v := pingView(plugin.SurfaceCLI, "db.internal", stats, replies, pingRun{count: 30, timeout: 10 * time.Second, graph: graph})
		warnings := view.WarningsOf(v)
		if len(warnings) != 1 || warnings[0].Code != "net.ping.cut" {
			t.Fatalf("graph %v: warnings = %v, want the one that says the run was cut", graph, warnings)
		}
		for _, want := range []string{"10s", "10 of the 30 probes"} {
			if !strings.Contains(warnings[0].Message, want) {
				t.Errorf("graph %v: %q does not say %q", graph, warnings[0].Message, want)
			}
		}
		if !strings.Contains(warnings[0].Hint, "--timeout") || !strings.Contains(warnings[0].Hint, "35s") {
			t.Errorf("graph %v: the hint is %q, want the timeout that has room for all of them", graph, warnings[0].Hint)
		}
	}

	stats, replies = pinged(30, 4)
	v := pingView(plugin.SurfaceCLI, "db.internal", stats, replies, pingRun{count: 30, timeout: 35 * time.Second})
	if w := view.WarningsOf(v); len(w) != 0 {
		t.Errorf("a run that sent every probe says %v", w)
	}
}

// Left alone, the timeout has room for what was asked: a default that stops the
// run it belongs to answers another question.
func TestPingWaitsForEveryProbeItWasAskedFor(t *testing.T) {
	for count, want := range map[int]time.Duration{4: 9 * time.Second, 30: 35 * time.Second, 100: 105 * time.Second} {
		if got := pingTimeout(req(map[string]any{"count": count}), count); got != want {
			t.Errorf("%d probes are given %s, want %s", count, got, want)
		}
	}
	if got := pingTimeout(req(map[string]any{"count": 30, "timeout": "10s"}), 30); got != 10*time.Second {
		t.Errorf("a timeout somebody gave is %s, want the 10s they gave", got)
	}
}

// The plot is over time, a probe a second, so each point says which second it
// was sent in, and one that was never answered is a gap in its place: it is the
// thing a person plots a ping to see.
func TestPingGraphHasAGapWhereAProbeWasLost(t *testing.T) {
	stats, replies := pinged(5, 2)
	c, ok := pingView(plugin.SurfaceCLI, "db.internal", stats, replies, pingRun{count: 5, timeout: time.Minute, graph: true}).(view.Chart)
	if !ok {
		t.Fatal("no chart")
	}
	if want := []string{"0s", "1s", "2s", "3s", "4s"}; !slices.Equal(c.Labels, want) {
		t.Errorf("labels %q, want %q", c.Labels, want)
	}
	if got, want := fmt.Sprint(c.Series), "[{rtt db.internal [1 2 NaN 4 5]}]"; got != want {
		t.Errorf("series %s, want %s", got, want)
	}
}
