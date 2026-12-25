package net

import (
	"context"
	"fmt"
	"math"
	"time"

	probing "github.com/prometheus-community/pro-bing"

	"github.com/this-is-tobi/rta/builtin/internal/noanswer"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	// pingEvery is how far apart the probes are sent, ping's own second.
	pingEvery = time.Second
	// pingGrace is how long the last probe is waited for once it is sent.
	pingGrace = 5 * time.Second
)

// pingRun is what a ping was asked for: how many probes, within how long, and
// whether to draw them.
type pingRun struct {
	count   int
	timeout time.Duration
	graph   bool
}

// reply is one probe that was answered: which one it was, counted from 0, and
// how long the answer took.
type reply struct {
	seq int
	rtt time.Duration
}

// roomFor is how long count probes take, sent one after another, with the wait
// for the last.
func roomFor(count int) time.Duration { return time.Duration(count)*pingEvery + pingGrace }

// pingTimeout is the timeout the caller or the configuration gave, or else room
// for every probe that was asked for. It has no fixed default: ten seconds
// stopped a run of thirty probes at the tenth, whoever had set nothing.
func pingTimeout(req plugin.Request, count int) time.Duration {
	if given := req.Duration("timeout"); given > 0 {
		return given
	}
	return roomFor(count)
}

func runPing(ctx context.Context, req plugin.Request) (view.View, error) {
	host := req.String("host")
	if verr := dottedNumber(host); verr != nil {
		return nil, verr
	}
	pinger, err := probing.NewPinger(host)
	if err != nil {
		return nil, namingHost(resolveFailed("net.ping.resolve", req.Surface(), host, noanswer.Cause(ctx, host, err)), err)
	}
	run := pingRun{count: req.Int("count"), graph: req.Bool("graph")}
	run.timeout = pingTimeout(req, run.count)
	pinger.Count, pinger.Timeout, pinger.Interval = run.count, run.timeout, pingEvery
	// Unprivileged UDP ping works without root on macOS and (with sysctl
	// ping_group_range) on Linux.
	pinger.SetPrivileged(false)
	var replies []reply
	pinger.OnRecv = func(p *probing.Packet) { replies = append(replies, reply{seq: p.Seq, rtt: p.Rtt}) }

	if err := pinger.RunWithContext(ctx); err != nil {
		return nil, view.Errorf("net.ping.failed", "pinging %s: %v", host, err).
			WithHint("on Linux, unprivileged ping may need: sysctl -w net.ipv4.ping_group_range=\"0 2147483647\"")
	}
	stats := pinger.Statistics()
	if stats.PacketsRecv == 0 {
		return nil, view.Errorf("net.ping.unreachable", "%s: no reply to %d probes", host, stats.PacketsSent).
			WithHint("host may be down, or ICMP may be filtered")
	}
	return pingView(req.Surface(), host, stats, replies, run), nil
}

// pingView is a run that was answered: its figures, or its replies as a line
// over the seconds they were sent in.
func pingView(surface plugin.Surface, host string, stats *probing.Statistics, replies []reply, run pingRun) view.View {
	var warnings []view.Error
	if stats.PacketsSent < run.count {
		// Said beside the figures, since they are of the probes that were sent
		// and "0% loss" of a run cut short reads as all of them having come back.
		warnings = append(warnings, view.Error{Code: "net.ping.cut",
			Message: fmt.Sprintf("the %s timeout stopped this after %d of the %s asked for",
				format.Duration(run.timeout), stats.PacketsSent, format.CountOf(run.count, "probe")),
			Hint: surface.InputTo("timeout", format.Duration(roomFor(run.count))) + " leaves room for all of them"})
	}
	if run.graph {
		// A point for every probe that was sent, a gap for one that was never
		// answered: a graph of the answers alone draws a line straight over
		// what was lost, and moves everything after it to the left.
		points, seconds := make([]float64, stats.PacketsSent), make([]string, stats.PacketsSent)
		for seq := range points {
			points[seq], seconds[seq] = math.NaN(), format.Duration(time.Duration(seq)*pingEvery)
		}
		for _, r := range replies {
			if r.seq < len(points) {
				points[r.seq] = float64(r.rtt.Microseconds()) / 1000
			}
		}
		return view.Chart{Kind: view.ChartLine, Unit: "ms", Labels: seconds, Warnings: warnings,
			Series: []view.Series{{Name: "rtt " + host, Points: points}}}
	}
	return view.KeyValue{Warnings: warnings, Pairs: []view.Pair{
		{Key: "host", Value: fmt.Sprintf("%s (%s)", host, stats.IPAddr)},
		{Key: "sent/recv", Value: fmt.Sprintf("%d/%d (%.0f%% loss)", stats.PacketsSent, stats.PacketsRecv, stats.PacketLoss)},
		{Key: "min", Value: stats.MinRtt.Round(time.Microsecond).String()},
		{Key: "avg", Value: stats.AvgRtt.Round(time.Microsecond).String()},
		{Key: "max", Value: stats.MaxRtt.Round(time.Microsecond).String()},
		{Key: "stddev", Value: stats.StdDevRtt.Round(time.Microsecond).String()},
	}}
}
