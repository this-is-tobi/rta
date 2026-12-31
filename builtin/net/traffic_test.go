package net

import (
	"context"
	"encoding/binary"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// nettopSaid is two readings of a machine in every kind of line nettop prints: names with a
// comma and with a dot, both families, a zone, QUIC, a port that waits, sockets with no peer,
// and one whose counters are left empty.
const nettopSaid = `,interface,state,bytes_in,bytes_out,
sshd.77,,,300,3000,
tcp4 *:22<->*:*,,Listen,,,
tcp4 192.0.2.10:22<->203.0.113.5:50123,en0,Established,300,3000,
Browser, Inc. v1.2 He.4242,,,1000,100,
tcp6 2001:db8::10.51000<->2001:db8::1.443,en0,Established,900,50,
quic4 192.0.2.10:63376<->198.51.100.7:443,en0,,100,50,
mDNSResponder.500,,,99,98,
udp4 *:5353<->*:*,en0,,99,98,
,interface,state,bytes_in,bytes_out,
sshd.77,,,300,5000,
tcp4 *:22<->*:*,,Listen,,,
tcp4 192.0.2.10:22<->203.0.113.5:50123,en0,Established,300,5000,
Browser, Inc. v1.2 He.4242,,,9000,300,
tcp6 2001:db8::10.51000<->2001:db8::1.443,en0,Established,4900,150,
tcp6 fe80::10%en0.57511<->fe80::1%en0.54614,en0,SynSent,,,
quic4 192.0.2.10:63376<->198.51.100.7:443,en0,,100,50,
mDNSResponder.500,,,99,98,
udp4 *:5353<->*:*,en0,,99,98,
udp6 *.*<->*.*,,,,,
`

// onAMachine has net.traffic read these two readings, two seconds apart, on a machine that has
// these programs.
func onAMachine(t *testing.T, before, after reading, programs map[int32]string) {
	t.Helper()
	oldRead, oldName, oldPeer := readTraffic, nameOf, lookUpPeer
	t.Cleanup(func() { readTraffic, nameOf, lookUpPeer = oldRead, oldName, oldPeer })
	readTraffic = func(context.Context, time.Duration) (reading, reading, error) { return before, after, nil }
	nameOf = func(_ context.Context, pid int32) string { return programs[pid] }
	lookUpPeer = func(context.Context, string) string {
		t.Error("a resolver was asked, and nobody wanted a name")
		return ""
	}
}

func onAMac(t *testing.T) {
	t.Helper()
	all, err := parseNettop(nettopSaid)
	if err != nil {
		t.Fatal(err)
	}
	onAMachine(t, all[0], all[1], map[int32]string{77: "sshd", 4242: "Browser, Inc. v1.2 Helper"})
}

// trafficPage is the three parts of the answer to these inputs, with the declared defaults.
func trafficPage(t *testing.T, values map[string]any) (view.KeyValue, view.Table, view.Table) {
	t.Helper()
	in := map[string]any{"seconds": 2, "limit": 15}
	for k, v := range values {
		in[k] = v
	}
	page, err := runTraffic(t.Context(), req(in))
	if err != nil {
		t.Fatal(err)
	}
	items := page.(view.Sections).Items
	return items[0].View.(view.KeyValue), items[1].View.(view.Table), items[2].View.(view.Table)
}

func column(t *testing.T, tbl view.Table, name string) []string {
	t.Helper()
	at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == name })
	if at < 0 {
		t.Fatalf("no column %q", name)
	}
	var out []string
	for _, row := range tbl.Rows {
		out = append(out, row[at])
	}
	return out
}

func wantColumn(t *testing.T, tbl view.Table, name string, want ...string) {
	t.Helper()
	if got := column(t, tbl, name); !slices.Equal(got, want) {
		t.Errorf("%s: got %q, want %q", name, got, want)
	}
}

func pairOf(t *testing.T, kv view.KeyValue, key string) string {
	t.Helper()
	for _, p := range kv.Pairs {
		if p.Key == key {
			return p.Value
		}
	}
	return ""
}

func TestTrafficRanksProgramsAndConnectionsByWhatWentOverThemBetweenTwoReadings(t *testing.T) {
	onAMac(t)
	summary, programs, talks := trafficPage(t, nil)

	wantColumn(t, programs, "Program", "Browser, Inc. v1.2 Helper", "sshd")
	wantColumn(t, programs, "In/s", "3.9 KiB/s", "0 B/s")
	wantColumn(t, programs, "Out/s", "100 B/s", "1000 B/s")
	wantColumn(t, programs, "Received", "8.8 KiB", "300 B")
	wantColumn(t, programs, "Connections", "3", "1")
	wantColumn(t, programs, "Peers", "2001:db8::1, 198.51.100.7, +1", "203.0.113.5")

	wantColumn(t, talks, "Peer", "2001:db8::1", "203.0.113.5", "198.51.100.7", "fe80::1")
	wantColumn(t, talks, "In/s", "2.0 KiB/s", "0 B/s", "0 B/s", "not counted")
	wantColumn(t, talks, "Opened", "here", "there, to port 22", "here", "here")
	wantColumn(t, talks, "State", "established", "established", "", "warn — not answered yet")
	wantColumn(t, talks, "Proto", "tcp", "tcp", "quic", "tcp")
	wantColumn(t, talks, "Port", "443", "50123", "443", "54614")
	wantColumn(t, talks, "PID", "4242", "77", "4242", "4242")
	wantColumn(t, talks, "Via", "en0", "en0", "en0", "en0")

	if got := pairOf(t, summary, "talking"); got != "2 programs, 4 connections to 4 addresses, over 2s" {
		t.Errorf("talking: %q", got)
	}
	if got := pairOf(t, summary, "not counted"); !strings.HasPrefix(got, "1 connection, ") {
		t.Errorf("a connection with no counters is not told of: %q", got)
	}
	// 8000 more bytes in for the browser, 200 and 2000 out for the two.
	if in, out := summary.Numbers["rx_bytes_per_second"], summary.Numbers["tx_bytes_per_second"]; in != 4000 || out != 1100 {
		t.Errorf("the rates are %v in and %v out", in, out)
	}
}

func TestTrafficOfOneProgramIsAllOfItsConnections(t *testing.T) {
	for wanted, want := range map[string]int{"BROWSER": 3, "4242": 3, "sshd": 1, " sshd ": 1, "42": 0, "nothing": 0} {
		onAMac(t)
		summary, programs, talks := trafficPage(t, map[string]any{"program": wanted, "limit": 1})
		if len(talks.Rows) != want || talks.Total != want {
			t.Errorf("%q: %d connections of %d, want %d", wanted, len(talks.Rows), talks.Total, want)
		}
		if got := len(programs.Rows); got != min(want, 1) {
			t.Errorf("%q: %d programs", wanted, got)
		}
		if want == 0 && (pairOf(t, summary, "talking") != "nothing, over 2s" || !strings.Contains(programs.Empty, wanted)) {
			t.Errorf("%q: nothing found reads %q and %q", wanted, pairOf(t, summary, "talking"), programs.Empty)
		}
	}
}

func TestTrafficListsTheBusiestConnectionsAndSaysHowManyThereAre(t *testing.T) {
	for limit, want := range map[int]int{2: 2, 0: 4, 4: 4, 9: 4} {
		onAMac(t)
		_, _, talks := trafficPage(t, map[string]any{"limit": limit})
		if len(talks.Rows) != want || talks.Total != 4 {
			t.Errorf("limit %d: %d rows of %d", limit, len(talks.Rows), talks.Total)
		}
	}
}

// A name asked for is a name the resolver sees asked, so only the addresses that are shown are
// asked for, each of them once.
func TestTrafficAsksForTheNamesOfTheAddressesItShows(t *testing.T) {
	peer, other := netip.MustParseAddrPort("198.51.100.7:443"), netip.MustParseAddrPort("198.51.100.8:443")
	of := func(port uint16, to netip.AddrPort, in uint64) talk {
		return talk{proto: "tcp", local: netip.AddrPortFrom(netip.MustParseAddr("192.0.2.10"), port), peer: to, pid: 1, counted: true, tally: tally{in: in}}
	}
	zoned := of(4, netip.MustParseAddrPort("[fe80::1%en0]:443"), 7)
	onAMachine(t, reading{}, reading{talks: []talk{of(1, peer, 9), of(2, peer, 8), zoned, of(3, other, 1)}}, map[int32]string{1: "curl"})
	asked := make(chan string, 9)
	lookUpPeer = func(ctx context.Context, ip string) string {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("a resolver that says nothing would be waited for")
		}
		asked <- ip
		if ip == "fe80::1" {
			return "router.example"
		}
		return map[string]string{"198.51.100.7": "peer.example"}[ip]
	}

	_, _, talks := trafficPage(t, map[string]any{"names": true, "limit": 3})

	close(asked)
	var got []string
	for ip := range asked {
		got = append(got, ip)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"198.51.100.7", "fe80::1"}) {
		t.Errorf("asked for %q", got)
	}
	wantColumn(t, talks, "Name", "peer.example", "peer.example", "router.example")
}

func TestANameThatDoesNotComeIsNotWaitedFor(t *testing.T) {
	onAMac(t)
	lookUpPeer = func(ctx context.Context, _ string) string { <-ctx.Done(); return "" }
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	page, err := runTraffic(ctx, req(map[string]any{"seconds": 1, "names": true}))
	if err != nil {
		t.Fatal(err)
	}
	wantColumn(t, page.(view.Sections).Items[2].View.(view.Table), "Name", "", "", "", "")
}

func TestTrafficSaysWhatItCouldNotRead(t *testing.T) {
	onAMac(t)
	readTraffic = func(context.Context, time.Duration) (reading, reading, error) {
		return reading{}, reading{}, errors.New("no such luck")
	}
	_, err := runTraffic(t.Context(), req(map[string]any{"seconds": 1}))
	if got := view.AsError(err, ""); got == nil || got.Code != "net.traffic.read" || !strings.Contains(got.Message, "no such luck") {
		t.Errorf("got %v", err)
	}
}

// ---- what lies between two readings ----

func tcpTalk(pid int32, port uint16, in, out uint64) talk {
	return talk{proto: "tcp", local: netip.AddrPortFrom(netip.MustParseAddr("192.0.2.10"), port),
		peer: netip.MustParseAddrPort("198.51.100.7:443"), pid: pid, counted: true, tally: tally{in, out}}
}

func TestWhatWentOverAConnection(t *testing.T) {
	for name, c := range map[string]struct {
		before  []talk
		after   talk
		in, out float64
	}{
		"that was there":                       {[]talk{tcpTalk(1, 1, 100, 10)}, tcpTalk(1, 1, 300, 50), 100, 20},
		"that is new is all of it":             {[]talk{tcpTalk(1, 2, 100, 10)}, tcpTalk(1, 1, 300, 50), 150, 25},
		"that says nothing":                    {[]talk{tcpTalk(1, 1, 300, 50)}, tcpTalk(1, 1, 300, 50), 0, 0},
		"whose port was given again":           {[]talk{tcpTalk(1, 1, 9000, 10)}, tcpTalk(1, 1, 300, 50), 150, 25},
		"whose port another program has now":   {[]talk{tcpTalk(2, 1, 100, 10)}, tcpTalk(1, 1, 300, 50), 150, 25},
		"that has received less and sent more": {[]talk{tcpTalk(1, 1, 200, 60)}, tcpTalk(1, 1, 300, 50), 150, 25},
	} {
		onAMachine(t, reading{}, reading{}, nil)
		flows, _ := measure(t.Context(), reading{talks: c.before}, reading{talks: []talk{c.after}}, 2*time.Second)
		if len(flows) != 1 || flows[0].inRate != c.in || flows[0].outRate != c.out {
			t.Errorf("one %s: %+v", name, flows)
		}
	}
}

// Where the system counts a program itself, one that asks, hangs up and asks again has no
// connection when it is looked at, and may be what the line is slow for.
func TestAProgramWhoseConnectionsHaveEndedIsListedForWhatTheyCarried(t *testing.T) {
	before := reading{programs: map[int32]counter{1: {"poller", tally{500, 0}}, 2: {"idle", tally{900, 0}}, 3: {"poller", tally{70, 0}}}}
	after := reading{programs: map[int32]counter{1: {"poller", tally{2500, 40}}, 2: {"idle", tally{900, 0}}, 3: {"poller", tally{70, 0}}}}
	onAMachine(t, before, after, map[int32]string{})
	// More than once, since what a map is read in is another order each time.
	for range 20 {
		summary, programs, talks := trafficPage(t, nil)
		wantColumn(t, programs, "Program", "poller")
		wantColumn(t, programs, "In/s", "1000 B/s")
		wantColumn(t, programs, "Received", "2.5 KiB")
		wantColumn(t, programs, "Connections", "0")
		if len(talks.Rows) != 0 || pairOf(t, summary, "talking") != "1 program, whose connections have ended, over 2s" {
			t.Fatalf("%d connections, talking %q", len(talks.Rows), pairOf(t, summary, "talking"))
		}
	}
	for wanted, want := range map[string]int{"1": 1, "3": 1, "2": 0} {
		if _, programs, _ := trafficPage(t, map[string]any{"program": wanted}); len(programs.Rows) != want {
			t.Errorf("pid %s: %d programs", wanted, len(programs.Rows))
		}
	}
}

// Most connections say nothing in two seconds, and the ones to look at are then those that have
// carried the most.
func TestConnectionsThatSayNothingAreInTheOrderOfWhatTheyHaveCarried(t *testing.T) {
	quiet := []talk{tcpTalk(1, 1, 10, 0), tcpTalk(2, 2, 0, 900), tcpTalk(3, 3, 400, 0)}
	onAMachine(t, reading{talks: quiet}, reading{talks: quiet}, map[int32]string{1: "a", 2: "b", 3: "c"})
	_, programs, talks := trafficPage(t, nil)
	wantColumn(t, programs, "Program", "b", "c", "a")
	wantColumn(t, talks, "PID", "2", "3", "1")
}

func TestAProgramIsAllItsProcessesTogether(t *testing.T) {
	onAMachine(t, reading{}, reading{talks: []talk{tcpTalk(1, 1, 100, 0), tcpTalk(2, 2, 300, 0), tcpTalk(3, 3, 500, 0)}},
		map[int32]string{1: "worker", 2: "worker", 3: "other"})
	_, programs, _ := trafficPage(t, nil)
	wantColumn(t, programs, "Program", "other", "worker")
	wantColumn(t, programs, "Received", "500 B", "400 B")
	wantColumn(t, programs, "Connections", "1", "2")
	wantColumn(t, programs, "Peers", "198.51.100.7", "198.51.100.7")
}

// On Linux whose a socket is comes with it, and the program only for the caller's own.
func TestASocketOfAnotherAccountIsListedUnderThatAccount(t *testing.T) {
	theirs, udp := tcpTalk(0, 1, 100, 0), tcpTalk(0, 2, 0, 0)
	theirs.account = "postgres"
	udp.proto, udp.counted = "udp", false
	onAMachine(t, reading{}, reading{talks: []talk{theirs, udp, tcpTalk(9, 3, 50, 0)}}, nil)
	summary, programs, talks := trafficPage(t, nil)
	wantColumn(t, programs, "Program", "of postgres", "pid 9", "unknown")
	wantColumn(t, programs, "Received", "100 B", "50 B", "not counted")
	wantColumn(t, talks, "PID", "", "9", "")
	if got := pairOf(t, summary, "not counted"); got != "1 connection, of which the system does not say how much went over" {
		t.Errorf("not counted: %q", got)
	}
	if _, programs, _ = trafficPage(t, map[string]any{"program": "0"}); len(programs.Rows) != 0 {
		t.Error("what has no pid that is known answers to the pid 0")
	}
}

func TestStatesAreSaidInWords(t *testing.T) {
	for state, want := range map[string]string{"": "", "Established": "established", "SynSent": "warn — not answered yet",
		"FinWait2": "closing", "CloseWait": "closing", "TimeWait": "closing"} {
		if got := stateCell(state).Text; got != want {
			t.Errorf("%s: %q, want %q", state, got, want)
		}
	}
}

func TestTrafficFitsAnOrdinaryTerminal(t *testing.T) {
	onAMac(t)
	page, err := runTraffic(t.Context(), req(map[string]any{"seconds": 2, "limit": 15}))
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := cli.Render(&out, page, cli.Options{Width: 80}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Browser, Inc. v1.2 Helper", "3.9 KiB/s", "2001:db8::1"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q at 80 columns:\n%s", want, out.String())
		}
	}
}

// ---- reading what macOS prints ----

func TestNettopIsRefusedRatherThanHalfRead(t *testing.T) {
	once, _, _ := strings.Cut(nettopSaid[1:], "\n,interface")
	for name, out := range map[string]string{
		"nothing": "", "one reading of two": "," + once + "\n", "a third": nettopSaid + "," + once,
		"a line of another kind":     nettopSaid + "warning: this, is, new, to, us,\n",
		"a program with no pid":      nettopSaid + "sshd,,,1,2,\n",
		"a name that ends in no pid": nettopSaid + "some.helper,,,1,2,\n",
		"a pid with no program":      nettopSaid + "77,,,1,2,\n",
	} {
		if _, err := parseNettop(out); err == nil {
			t.Errorf("%s was taken for two readings", name)
		}
	}
}

func TestAddressesAsNettopSpellsThem(t *testing.T) {
	for text, want := range map[string]string{
		"192.0.2.1:443": "192.0.2.1:443", "2001:db8::1.443": "[2001:db8::1]:443", "fe80::1%en0.22": "[fe80::1%en0]:22",
		"::ffff:192.0.2.1.80": "192.0.2.1:80", "*:22": "0.0.0.0:22", "*.*": "0.0.0.0:0", "2001:db8::1.*": "[2001:db8::1]:0",
	} {
		if got, ok := nettopAddress(text); !ok || got.String() != want {
			t.Errorf("%s: %s, %v, want %s", text, got, ok, want)
		}
	}
	for _, text := range []string{"", "443", "192.0.2.1:https", "192.0.2.1:70000", "host.example:443", "192.0.2.1:"} {
		if got, ok := nettopAddress(text); ok {
			t.Errorf("%q was read as %s", text, got)
		}
	}
}

// ---- reading what Linux answers ----

// diagSaid is one message of sock_diag: a socket and its attributes.
func diagSaid(family, state byte, local, peer netip.AddrPort, uid uint32, attrs ...[]byte) []byte {
	msg := make([]byte, diagSocket)
	msg[0], msg[1] = family, state
	binary.BigEndian.PutUint16(msg[4:], local.Port())
	binary.BigEndian.PutUint16(msg[6:], peer.Port())
	copy(msg[8:24], local.Addr().AsSlice())
	copy(msg[24:40], peer.Addr().AsSlice())
	binary.NativeEndian.PutUint32(msg[64:], uid)
	for _, a := range attrs {
		msg = append(msg, a...)
	}
	return msg
}

func diagAttr(kind uint16, data []byte) []byte {
	out := make([]byte, 4, 4+len(data)+3)
	binary.NativeEndian.PutUint16(out, uint16(4+len(data))) //nolint:gosec // as short as the test makes it
	binary.NativeEndian.PutUint16(out[2:], kind)
	out = append(out, data...)
	return append(out, make([]byte, (4-len(out)%4)%4)...)
}

func tcpInfo(size int, in, out uint64) []byte {
	info := make([]byte, 256)
	binary.NativeEndian.PutUint64(info[ackedAt:], out)
	binary.NativeEndian.PutUint64(info[receivedAt:], in)
	return info[:size]
}

func TestASocketAsTheKernelTellsOfIt(t *testing.T) {
	v4, peer := netip.MustParseAddrPort("192.0.2.10:51000"), netip.MustParseAddrPort("198.51.100.7:443")
	v6, peer6 := netip.MustParseAddrPort("[2001:db8::10]:51000"), netip.MustParseAddrPort("[2001:db8::1]:443")
	mapped := func(a netip.AddrPort) netip.AddrPort {
		return netip.AddrPortFrom(netip.AddrFrom16(a.Addr().As16()), a.Port())
	}
	// Five bytes and three of padding come first, as the name of a congestion control does.
	name := diagAttr(4, []byte("cubic"))
	for what, c := range map[string]struct {
		msg         []byte
		local, peer netip.AddrPort
		state       string
		counted     bool
	}{
		"IPv4":                          {diagSaid(2, 1, v4, peer, 1000, name, diagAttr(diagInfo, tcpInfo(232, 7, 9))), v4, peer, "Established", true},
		"IPv6":                          {diagSaid(10, 8, v6, peer6, 1000, diagAttr(diagInfo, tcpInfo(136, 7, 9)), name), v6, peer6, "CloseWait", true},
		"IPv4 on a socket of both":      {diagSaid(10, 2, mapped(v4), mapped(peer), 1000, diagAttr(diagInfo, tcpInfo(232, 7, 9))), v4, peer, "SynSent", true},
		"a kernel that does not count":  {diagSaid(2, 1, v4, peer, 1000, diagAttr(diagInfo, tcpInfo(104, 0, 0))), v4, peer, "Established", false},
		"no attribute":                  {diagSaid(2, 10, v4, peer, 1000), v4, peer, "Listen", false},
		"an attribute longer than sent": {diagSaid(2, 1, v4, peer, 1000, diagAttr(diagInfo, tcpInfo(232, 7, 9))[:60]), v4, peer, "Established", false},
		"an attribute of no length":     {diagSaid(2, 1, v4, peer, 1000, make([]byte, 8)), v4, peer, "Established", false},
	} {
		got, uid, ok := diagTalk(c.msg)
		if !ok || uid != 1000 || got.local != c.local || got.peer != c.peer || got.state != c.state || got.counted != c.counted {
			t.Errorf("%s: %+v of %d, %v", what, got, uid, ok)
		}
		if want := (tally{7, 9}); c.counted && got.tally != want {
			t.Errorf("%s: counted %+v, want %+v", what, got.tally, want)
		}
	}
	if _, _, ok := diagTalk(make([]byte, diagSocket-1)); ok {
		t.Error("half a socket was read")
	}
}

func TestTrafficIsAPersonsToRead(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		if c.ID == "net.traffic" {
			if !c.HumanOnly || !c.HostSpecific || c.Safety != plugin.Read {
				t.Errorf("whom this machine talks to is offered to an agent: %+v", c)
			}
			return
		}
	}
	t.Error("no net.traffic")
}
