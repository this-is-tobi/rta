package net

import (
	"cmp"
	"context"
	"encoding/binary"
	"fmt"
	stdnet "net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// ---- net.traffic ----
//
// net.overview says how much goes over the network and net.listen who waits for a
// connection. Neither says who is talking, to whom and how much of it is theirs, which is
// the question of a slow line, a bill, and a program that should not be calling anybody.
//
// **The kernel is asked what it has counted, and no packet is looked at.** Each connection
// has its two counters, kept whether or not anybody reads them, and they are given to every
// account: no root, no capture, and nothing of what was said. Two readings a little apart
// are the rates.
//
// The two systems count differently. macOS counts for a program as well as for a connection,
// UDP and QUIC with it, and tells of every account's; Linux counts TCP alone, and says whose
// a connection is by an account's number, the program only for the caller's own. What is not
// counted is said to be, never shown as nothing.

// trafficRefresh is how often a dashboard tile of net.traffic is run again, a floor an
// operator's file can lengthen: a run reads every socket of every program, twice.
const trafficRefresh = 30 * time.Second

// tally is how much went in and out.
type tally struct{ in, out uint64 }

// talk is one connection of this machine, a UDP socket that has a peer among them.
type talk struct {
	proto       string
	local, peer netip.AddrPort
	// via is the interface it goes through.
	via string
	// state is TCP's, as macOS spells it, "" where there is none.
	state string
	pid   int32
	// program is a name for pid where the system gives one with the connection, and account
	// whose it is where it does not.
	program, account string
	// counted is whether the system says how much went over it.
	counted bool
	tally
}

func (t talk) key() string {
	return t.proto + " " + t.local.String() + " " + t.peer.String() + " " + strconv.Itoa(int(t.pid))
}

// who is the address at the other end. The interface an address of a link is on is told apart
// from it, for the address to be one that can be asked about.
func (t talk) who() netip.Addr { return t.peer.Addr().WithZone("") }

// reading is what there was at one moment.
type reading struct {
	talks []talk
	// listens are the ports something waits for a connection on, as "tcp/8080": a connection
	// at one of them was opened by the other side.
	listens map[string]bool
	// programs are the counters of whole programs, by pid, nil where there are none. They
	// hold what a connection that has ended since carried.
	programs map[int32]counter
}

// counter is what a whole program has carried, under the name the system gives it.
type counter struct {
	name string
	tally
}

func listensOn(proto string, port uint16) string { return proto + "/" + strconv.Itoa(int(port)) }

// readTraffic reads twice, every apart: a seam, since who talks on a machine is the machine's.
var readTraffic = readTrafficHere

// nameOf is the program behind a pid, a seam for the same reason.
var nameOf = processName

// lookUpPeer asks the resolver for the name of an address.
var lookUpPeer = func(ctx context.Context, ip string) string {
	names, err := stdnet.DefaultResolver.LookupAddr(ctx, ip)
	if err != nil || len(names) == 0 {
		return ""
	}
	return strings.TrimSuffix(names[0], ".")
}

// flow is a connection with its rates, and whose it is.
type flow struct {
	talk
	inbound         bool
	inRate, outRate float64
}

// talker is a program, all its processes together, or an account's programs that have no name.
type talker struct {
	name            string
	pids            []int32
	peers           []netip.Addr
	talks           int
	counted         bool
	inRate, outRate float64
	tally
}

func runTraffic(ctx context.Context, req plugin.Request) (view.View, error) {
	every := time.Duration(max(req.Int("seconds"), 1)) * time.Second
	before, after, err := readTraffic(ctx, every)
	if err != nil {
		return nil, view.Errorf("net.traffic.read", "reading the connections of this machine: %v", err)
	}
	flows, talkers := measure(ctx, before, after, every)
	limit := req.Int("limit")
	wanted := strings.TrimSpace(req.String("program"))
	if wanted != "" {
		limit = 0
		flows = slices.DeleteFunc(flows, func(f flow) bool { return !f.is(wanted) })
		talkers = slices.DeleteFunc(talkers, func(t talker) bool { return !t.is(wanted) })
	}
	shown := flows
	if limit > 0 {
		shown = flows[:min(limit, len(flows))]
	}
	var names map[netip.Addr]string
	if req.Bool("names") {
		names = namesOf(ctx, shown)
	}

	return view.Sections{Items: []view.Section{
		{ID: "summary", Title: "summary", View: trafficSummary(flows, talkers, every)},
		{ID: "programs", Title: "programs", View: talkersTable(talkers, wanted)},
		{ID: "connections", Title: "connections", View: flowsTable(shown, len(flows), names)},
	}}, nil
}

// is whether a program is the one asked for: by a part of its name, whatever its case, or by
// a pid.
func (t talker) is(wanted string) bool {
	if pid, err := strconv.ParseInt(wanted, 10, 32); err == nil {
		return pid > 0 && slices.Contains(t.pids, int32(pid))
	}
	return strings.Contains(strings.ToLower(t.name), strings.ToLower(wanted))
}

func (f flow) is(wanted string) bool {
	return talker{name: f.program, pids: []int32{f.pid}}.is(wanted)
}

// measure is what was said between two readings, the most first: by connection, and by
// program. One that was not there before was opened since, and all it carried is of now.
func measure(ctx context.Context, before, after reading, every time.Duration) ([]flow, []talker) {
	was := map[string]tally{}
	for _, t := range before.talks {
		was[t.key()] = t.tally
	}
	names := map[int32]string{}
	flows := make([]flow, 0, len(after.talks))
	by := map[string]*talker{}
	of := func(program string, pid int32) *talker {
		w := by[program]
		if w == nil {
			w = &talker{name: program}
			by[program] = w
		}
		if !slices.Contains(w.pids, pid) {
			w.pids = append(w.pids, pid)
		}
		return w
	}
	for _, t := range after.talks {
		t.program = programName(ctx, t, names)
		f := flow{talk: t, inbound: after.listens[listensOn(t.proto, t.local.Port())]}
		f.inRate, f.outRate = rates(was[t.key()], t.tally, every)
		flows = append(flows, f)
	}
	inorder.By(flows, func(a, b flow) int {
		return cmp.Or(mostFirst(a.inRate+a.outRate, b.inRate+b.outRate, a.tally, b.tally), cmp.Compare(a.key(), b.key()))
	})
	// In that order, for the peers a program is shown with to be those it says the most to.
	for _, f := range flows {
		w := of(f.program, f.pid)
		w.talks++
		w.counted = w.counted || f.counted
		if !slices.Contains(w.peers, f.who()) {
			w.peers = append(w.peers, f.who())
		}
		w.add(f.tally, f.inRate, f.outRate)
	}
	// Where the system counts a program itself that is the figure, since it has what a
	// connection that was opened and closed in between carried as well: one that asks, hangs up
	// and asks again has none when it is looked at, and may be the one that talks the most.
	if after.programs != nil {
		for _, w := range by {
			w.tally, w.inRate, w.outRate, w.counted = tally{}, 0, 0, true
		}
		for pid, now := range after.programs {
			if in, out := rates(before.programs[pid].tally, now.tally, every); in+out > 0 {
				of(programName(ctx, talk{pid: pid, program: now.name}, names), pid).counted = true
			}
		}
		for pid, now := range after.programs {
			if w := by[programName(ctx, talk{pid: pid, program: now.name}, names)]; w != nil {
				in, out := rates(before.programs[pid].tally, now.tally, every)
				of(w.name, pid).add(now.tally, in, out)
			}
		}
	}

	talkers := make([]talker, 0, len(by))
	for _, w := range by {
		talkers = append(talkers, *w)
	}
	inorder.By(talkers, func(a, b talker) int {
		return cmp.Or(mostFirst(a.inRate+a.outRate, b.inRate+b.outRate, a.tally, b.tally), cmp.Compare(a.name, b.name))
	})
	return flows, talkers
}

func (w *talker) add(t tally, in, out float64) {
	w.in, w.out = w.in+t.in, w.out+t.out
	w.inRate, w.outRate = w.inRate+in, w.outRate+out
}

func mostFirst(a, b float64, was, is tally) int {
	return cmp.Or(cmp.Compare(b, a), cmp.Compare(is.in+is.out, was.in+was.out))
}

// rates is how fast was became is. A counter that went back is another's: a pid or a port that
// was given again.
func rates(was, is tally, every time.Duration) (in, out float64) {
	if is.in < was.in || is.out < was.out {
		was = tally{}
	}
	return float64(is.in-was.in) / every.Seconds(), float64(is.out-was.out) / every.Seconds()
}

// programName is the name of the program t is of, each pid looked up once.
func programName(ctx context.Context, t talk, names map[int32]string) string {
	if t.pid == 0 {
		if t.account != "" {
			return "of " + t.account
		}
		return "unknown"
	}
	name, ok := names[t.pid]
	if !ok {
		name = cmp.Or(nameOf(ctx, t.pid), t.program, "pid "+strconv.Itoa(int(t.pid)))
		names[t.pid] = name
	}
	return name
}

// namesOf asks for the names of the peers of flows, a few at a time and for two seconds in all:
// a name is a convenience, and an address without one is still the answer.
func namesOf(ctx context.Context, flows []flow) map[netip.Addr]string {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	const inFlight = 32
	var ips []netip.Addr
	out := map[netip.Addr]string{}
	for _, f := range flows {
		ip := f.who()
		if _, listed := out[ip]; !listed {
			out[ip] = ""
			ips = append(ips, ip)
		}
	}
	names := make([]string, len(ips))
	gate := make(chan struct{}, inFlight)
	var wg sync.WaitGroup
	for i, ip := range ips {
		wg.Go(func() {
			gate <- struct{}{}
			defer func() { <-gate }()
			names[i] = lookUpPeer(ctx, ip.String())
		})
	}
	wg.Wait()
	for i, ip := range ips {
		out[ip] = names[i]
	}
	return out
}

func trafficSummary(flows []flow, talkers []talker, every time.Duration) view.KeyValue {
	var in, out float64
	for _, t := range talkers {
		in, out = in+t.inRate, out+t.outRate
	}
	peers := map[netip.Addr]bool{}
	uncounted := 0
	for _, f := range flows {
		peers[f.who()] = true
		if !f.counted {
			uncounted++
		}
	}
	talking := fmt.Sprintf("%s, %s to %s", format.CountOf(len(talkers), "program"),
		format.CountOf(len(flows), "connection"), format.CountOf(len(peers), "address"))
	switch {
	case len(talkers) == 0:
		talking = "nothing"
	case len(flows) == 0:
		talking = format.CountOf(len(talkers), "program") + ", whose connections have ended"
	}
	page := view.KeyValue{
		Pairs: []view.Pair{
			{Key: "in", Value: format.Bytes(int64(in)) + "/s", Figure: "rx_bytes_per_second"},
			{Key: "out", Value: format.Bytes(int64(out)) + "/s", Figure: "tx_bytes_per_second"},
			{Key: "talking", Value: talking + ", over " + format.Duration(every)},
		},
		Numbers: map[string]float64{"rx_bytes_per_second": in, "tx_bytes_per_second": out, "connections": float64(len(flows))},
	}
	if uncounted > 0 {
		page.Pairs = append(page.Pairs, view.Pair{Key: "not counted",
			Value: format.CountOf(uncounted, "connection") + ", of which the system does not say how much went over"})
	}
	return page
}

func talkersTable(talkers []talker, wanted string) view.Table {
	t := view.Table{Empty: "nothing is talking to another machine", Columns: []view.Column{
		{Name: "Program", Kind: view.KindName, Role: view.RoleTitle},
		{Name: "In/s", Kind: view.KindBytes}, {Name: "Out/s", Kind: view.KindBytes},
		{Name: "Received", Kind: view.KindBytes}, {Name: "Sent", Kind: view.KindBytes},
		{Name: "Connections", Kind: view.KindNumber}, {Name: "Peers", Priority: 1},
	}}
	if wanted != "" {
		t.Empty = "nothing called " + plugin.ListedName(wanted) + " is talking to another machine"
	}
	for _, w := range talkers {
		// Two, and how many more: a browser has fifty, and the table below has them all.
		peers := make([]string, 0, 3)
		for _, ip := range w.peers[:min(2, len(w.peers))] {
			peers = append(peers, ip.String())
		}
		if more := len(w.peers) - len(peers); more > 0 {
			peers = append(peers, fmt.Sprintf("+%d", more))
		}
		t.Add(view.Name(w.name), perSecond(w.inRate, w.counted), perSecond(w.outRate, w.counted),
			bytesOf(w.in, w.counted), bytesOf(w.out, w.counted), view.Count(w.talks), view.Plain(strings.Join(peers, ", ")))
	}
	t.Total = len(t.Rows)
	return t
}

func flowsTable(flows []flow, total int, names map[netip.Addr]string) view.Table {
	t := view.Table{Empty: "no connection to another machine", Columns: []view.Column{
		{Name: "Program", Kind: view.KindName}, {Name: "Peer", Role: view.RoleTitle}, {Name: "Port", Kind: view.KindNumber},
		{Name: "In/s", Kind: view.KindBytes}, {Name: "Out/s", Kind: view.KindBytes},
		{Name: "Received", Kind: view.KindBytes}, {Name: "Sent", Kind: view.KindBytes},
		{Name: "Opened", Priority: 1}, {Name: "State", Kind: view.KindStatus, Priority: 2}, {Name: "Proto", Priority: 3},
		{Name: "Via", Priority: 4}, {Name: "PID", Kind: view.KindNumber, Priority: 5},
	}}
	if names != nil {
		t.Columns = slices.Insert(t.Columns, 2, view.Column{Name: "Name"})
	}
	for _, f := range flows {
		opened := "here"
		if f.inbound {
			opened = "there, to port " + strconv.Itoa(int(f.local.Port()))
		}
		pid := view.Plain("")
		if f.pid != 0 {
			pid = view.Count(f.pid)
		}
		row := []view.Cell{view.Name(f.program), view.Plain(f.who().String()), view.Count(f.peer.Port()),
			perSecond(f.inRate, f.counted), perSecond(f.outRate, f.counted), bytesOf(f.in, f.counted), bytesOf(f.out, f.counted),
			view.Plain(opened), stateCell(f.state), view.Plain(f.proto), view.Plain(f.via), pid}
		if names != nil {
			row = slices.Insert(row, 2, view.Plain(names[f.who()]))
		}
		t.Add(row...)
	}
	t.Total = total
	return t
}

// stateCell is TCP's state in words. Only one of them is somebody's to look at: a connection
// that is asked for and not answered is a host that is down or a firewall that says nothing.
func stateCell(state string) view.Cell {
	switch state {
	case "", "Established":
		return view.Status(strings.ToLower(state), view.GradePlain)
	case "SynSent":
		return view.Status("warn — not answered yet", view.GradeWarn)
	}
	return view.Status("closing", view.GradeInfo)
}

func perSecond(n float64, counted bool) view.Cell {
	if !counted {
		return view.Plain("not counted")
	}
	return view.Size(format.Bytes(int64(n))+"/s", int64(n))
}

func bytesOf(n uint64, counted bool) view.Cell {
	if !counted {
		return view.Plain("not counted")
	}
	return view.Bytes(n)
}

// ---- macOS ----

// parseNettop reads what `nettop -L 2` printed: a header, a line for each program with those of
// its sockets under it, and all of it again. Its columns are the ones asked for, a name, an
// interface, a state and two counters, and a name may hold a comma.
func parseNettop(out string) ([]reading, error) {
	var all []reading
	var pid int32
	var program string
	for line := range strings.Lines(out) {
		line = strings.TrimSuffix(line, "\n")
		if strings.HasPrefix(line, ",interface,state,bytes_in,bytes_out") {
			all = append(all, reading{listens: map[string]bool{}, programs: map[int32]counter{}})
			continue
		}
		f := strings.Split(line, ",")
		if len(f) < 6 || len(all) == 0 {
			continue
		}
		now := &all[len(all)-1]
		cut := len(f) - 5
		name, via, state := strings.Join(f[:cut], ","), f[cut], f[cut+1]
		in, errIn := strconv.ParseUint(f[cut+2], 10, 64)
		sent, errOut := strconv.ParseUint(f[cut+3], 10, 64)
		counted := errIn == nil && errOut == nil

		proto, sides, _ := strings.Cut(name, " ")
		here, there, isSocket := strings.Cut(sides, "<->")
		if !isSocket || !slices.Contains([]string{"tcp4", "tcp6", "udp4", "udp6", "quic4", "quic6"}, proto) {
			// A program, "Brave Browser He.68833": its name cut short, and its pid.
			dot := strings.LastIndexByte(name, '.')
			n, err := strconv.ParseInt(name[dot+1:], 10, 32)
			if dot < 0 || err != nil {
				return nil, fmt.Errorf("nettop printed a line that is no program and no socket: %q", format.Clip(line, 80))
			}
			pid, program = int32(n), name[:dot]
			now.programs[pid] = counter{program, tally{in, sent}}
			continue
		}
		proto = proto[:len(proto)-1]
		local, okLocal := nettopAddress(here)
		if state == "Listen" {
			now.listens[listensOn(proto, local.Port())] = true
			continue
		}
		peer, okPeer := nettopAddress(there)
		if !okLocal || !okPeer || !isPeer(peer) {
			continue
		}
		now.talks = append(now.talks, talk{proto: proto, local: local, peer: peer, via: via, state: state,
			pid: pid, program: program, counted: counted, tally: tally{in, sent}})
	}
	if len(all) != 2 {
		return nil, fmt.Errorf("nettop gave %s, not the two asked for", format.CountOf(len(all), "reading"))
	}
	return all, nil
}

// nettopAddress reads "192.0.2.1:443" and "2001:db8::1.443", and a * for any address or port.
func nettopAddress(s string) (netip.AddrPort, bool) {
	at := strings.LastIndexAny(s, ".:")
	if at < 0 {
		return netip.AddrPort{}, false
	}
	host, portText := s[:at], s[at+1:]
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil && portText != "*" {
		return netip.AddrPort{}, false
	}
	ip := netip.IPv4Unspecified()
	if host != "*" {
		if ip, err = netip.ParseAddr(host); err != nil {
			return netip.AddrPort{}, false
		}
	}
	return netip.AddrPortFrom(ip.Unmap(), uint16(port)), true
}

// isPeer is whether an address is somebody: a socket that waits for whoever comes has none.
func isPeer(a netip.AddrPort) bool {
	return a.Port() != 0 && a.Addr().IsValid() && !a.Addr().IsUnspecified()
}

// ---- Linux ----

// How a socket is asked for and told of, from linux/inet_diag.h and linux/tcp.h.
const (
	diagInfo = 2
	// diagSocket is the length of an inet_diag_msg, whose attributes come after it.
	diagSocket = 72
	// ackedAt and receivedAt are where in a tcp_info its counters are (Linux 4.1).
	ackedAt    = 120
	receivedAt = 128
)

// tcpStates are the kernel's numbers of the states, as macOS spells them.
var tcpStates = map[byte]string{1: "Established", 2: "SynSent", 3: "SynReceived", 4: "FinWait1", 5: "FinWait2",
	8: "CloseWait", 9: "LastAck", 10: "Listen", 11: "Closing"}

// diagTalk reads one socket of an answer of sock_diag. uid is whose it is.
func diagTalk(msg []byte) (t talk, uid uint32, ok bool) {
	if len(msg) < diagSocket {
		return talk{}, 0, false
	}
	const v4 = 2
	address := func(port, ip []byte) netip.AddrPort {
		a, _ := netip.AddrFromSlice(ip[:16])
		if msg[0] == v4 {
			a, _ = netip.AddrFromSlice(ip[:4])
		}
		return netip.AddrPortFrom(a.Unmap(), binary.BigEndian.Uint16(port))
	}
	t = talk{proto: "tcp", state: tcpStates[msg[1]], local: address(msg[4:], msg[8:]), peer: address(msg[6:], msg[24:])}
	uid = binary.NativeEndian.Uint32(msg[64:])
	for attrs := msg[diagSocket:]; len(attrs) >= 4; {
		size, kind := int(binary.NativeEndian.Uint16(attrs)), binary.NativeEndian.Uint16(attrs[2:])
		if size < 4 || size > len(attrs) {
			break
		}
		if info := attrs[4:size]; kind == diagInfo && len(info) >= receivedAt+8 {
			t.counted = true
			t.out = binary.NativeEndian.Uint64(info[ackedAt:])
			t.in = binary.NativeEndian.Uint64(info[receivedAt:])
		}
		// Each begins at a multiple of four.
		attrs = attrs[min((size+3)&^3, len(attrs)):]
	}
	return t, uid, true
}
