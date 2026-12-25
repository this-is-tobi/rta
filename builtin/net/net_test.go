package net

import (
	"context"
	"errors"
	stdnet "net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func req(values map[string]any) plugin.Request {
	return plugin.NewRequest(values, false, false)
}

func TestPluginIsValid(t *testing.T) {
	if err := Plugin().Validate(); err != nil {
		t.Fatal(err)
	}
}

// The file input splits by blast radius, not by capability family, and the
// split is the whole fix: on the four that write, an MCP caller choosing the
// path turned "allowlist net.hosts.add and grant one hostname" into "append a
// line to any file this process can write". On the two that read, it is the
// ordinary sysadmin job the flag exists for — looking into a container's or a
// chroot's hosts file — and stays open. Pinned per capability because a
// future writer added to this plugin has to make the same choice on purpose.
func TestOnlyTheWritingFileCapabilitiesHideTheirPathFromMCP(t *testing.T) {
	want := map[string]bool{
		"net.hosts.list":    false,
		"net.hosts.add":     true,
		"net.hosts.toggle":  true,
		"net.hosts.rm":      true,
		"net.resolver.list": false,
		"net.resolver.set":  true,
	}
	seen := map[string]bool{}
	for _, c := range Plugin().Capabilities {
		for _, f := range c.Inputs {
			if f.Name != "file" {
				continue
			}
			seen[c.ID] = true
			local, classified := want[c.ID]
			if !classified {
				t.Errorf("%s declares a file input nobody has classified", c.ID)
				continue
			}
			if f.Local != local {
				t.Errorf("%s file input Local = %v, want %v", c.ID, f.Local, local)
			}
		}
	}
	for id := range want {
		if !seen[id] {
			t.Errorf("%s no longer declares a file input", id)
		}
	}
}

// The host is the caller's choice on all three of these, and what comes back
// — a banner, an open/closed map, whatever a written payload provokes —
// arrives in an agent's context the same way http.get's response does. A
// future capability that dials a caller-chosen destination has to make the
// same choice on purpose, the same reason net.hosts's Local split is pinned
// above.
// destinationFields is every input name this plugin uses to spell "the
// remote address the caller is choosing" — every capability here that
// declares one of them is naming a destination, not describing this
// machine. Written as a positive assertion over the declaration rather than
// a list of capability IDs, so a capability added later that reaches for
// "host" or "name" the same way net.probe and net.dns already do is checked
// the day it ships, instead of shipping ungated the way net.dns, net.trace
// and net.ping once did while net.probe sat right beside them, gated.
var destinationFields = map[string]bool{"host": true, "name": true}

func TestEveryCallerChosenDestinationNeedsAGrantScopedToItself(t *testing.T) {
	found := 0
	for _, c := range Plugin().Capabilities {
		for _, f := range c.Inputs {
			if !destinationFields[f.Name] || f.Local || !f.Required {
				continue
			}
			found++
			// A read asks for the grant through NeedsGrant; a write or a
			// destructive one needs it by its class (grant.Required).
			if !c.NeedsGrant && c.Safety == plugin.Read {
				t.Errorf("%s: input %q is a caller-chosen destination but the capability declares no NeedsGrant",
					c.ID, f.Name)
			}
			if c.Scope != f.Name {
				t.Errorf("%s.Scope = %q, want %q — the destination field itself", c.ID, c.Scope, f.Name)
			}
		}
	}
	if found < 5 {
		t.Fatalf("found only %d destination fields — this plugin has fewer capabilities than expected, "+
			"or the field-name convention changed and this test no longer sees them", found)
	}
}

// A reversed range is a different mistake from a port that does not exist, and
// both used to be "out of bounds": `8010-8000` is two valid ports in the wrong
// order, and the sentence sent the reader to check the numbers.
func TestParsePortsSaysWhichWayAnInvalidRangeIsWrong(t *testing.T) {
	for spec, want := range map[string]string{
		"8010-8000": "runs backwards",
		"0":         "not within the ports 1 to 65535",
		"70000":     "not within the ports 1 to 65535",
		"1-70000":   "not within the ports 1 to 65535",
	} {
		_, err := parsePorts(spec)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("parsePorts(%q) = %v, want an error saying %q", spec, err, want)
		}
	}
}

func TestParsePorts(t *testing.T) {
	tests := []struct {
		spec    string
		want    []int
		wantErr bool
	}{
		{"22,80,443", []int{22, 80, 443}, false},
		{"8000-8002", []int{8000, 8001, 8002}, false},
		{"80, 22 ,80", []int{22, 80}, false}, // dedup + sort + spaces
		{"1-3,2", []int{1, 2, 3}, false},
		{"abc", nil, true},
		{"10-5", nil, true},
		{"0", nil, true},
		{"70000", nil, true},
		// Seven bytes that used to buy 65,535 goroutines and ~180 MiB before
		// the first dial, from a grant-free MCP read.
		{"1-65535", nil, true},
		// And the shape a cap on the *result* would miss: each part is
		// individually legal and within the cap, and the dedup map hides the
		// repetition, so only counting before expanding bounds the CPU.
		{"1-4096,1-4096", nil, true},
	}
	for _, tt := range tests {
		got, err := parsePorts(tt.spec)
		if tt.wantErr {
			if err == nil {
				t.Errorf("parsePorts(%q): want error", tt.spec)
			}
			continue
		}
		if err != nil {
			t.Errorf("parsePorts(%q): %v", tt.spec, err)
			continue
		}
		if len(got) != len(tt.want) {
			t.Errorf("parsePorts(%q) = %v, want %v", tt.spec, got, tt.want)
			continue
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("parsePorts(%q) = %v, want %v", tt.spec, got, tt.want)
				break
			}
		}
	}
}

func TestPortScan(t *testing.T) {
	// Open a real listener; scan it plus a port that is almost surely closed.
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	openPort := ln.Addr().(*stdnet.TCPAddr).Port

	v, err := runPort(context.Background(), req(map[string]any{
		"host":    "127.0.0.1",
		"ports":   strconv.Itoa(openPort) + ",1",
		"timeout": "2s",
	}))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	states := map[string]string{}
	for _, row := range tbl.Rows {
		states[row[0]] = row[1]
	}
	if states[strconv.Itoa(openPort)] != "open" {
		t.Errorf("listener port reported %q", states[strconv.Itoa(openPort)])
	}
	if states["1"] != "closed" {
		t.Errorf("port 1 reported %q", states["1"])
	}
}

// A scan looks its host up once and tries every port at what it resolved to.
// Each port's dial looked the name up again, inside that port's timeout: up
// to 4096 queries for one call, and a resolver slow to answer the first of
// them failed the first wave of ports in the lookup while the later ones were
// answered from its cache, so a port nobody had reached read "closed" in a
// table whose other rows said the name resolved.
func TestAScanLooksItsHostUpOnceAndTriesEveryPortAtWhatItResolvedTo(t *testing.T) {
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	open := ln.Addr().(*stdnet.TCPAddr).Port

	var lookups atomic.Int32
	old := lookupPortHost
	lookupPortHost = func(_ context.Context, host string) ([]stdnet.IPAddr, error) {
		lookups.Add(1)
		if host != "scan-me.invalid" {
			return nil, &stdnet.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		}
		return []stdnet.IPAddr{{IP: stdnet.ParseIP("127.0.0.1")}}, nil
	}
	t.Cleanup(func() { lookupPortHost = old })

	v, err := runPort(context.Background(), req(map[string]any{
		"host": "scan-me.invalid", "ports": strconv.Itoa(open) + ",1-100", "timeout": "2s",
	}))
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	states := map[string]string{}
	for _, row := range v.(view.Table).Rows {
		states[row[0]] = row[1]
	}
	if states[strconv.Itoa(open)] != "open" || states["1"] != "closed" {
		t.Errorf("port %d = %q and port 1 = %q, want the listener open and the rest closed",
			open, states[strconv.Itoa(open)], states["1"])
	}
	if n := lookups.Load(); n != 1 {
		t.Errorf("the host was looked up %d times for one scan, want once", n)
	}
}

// Each address a name resolves to is tried in turn, as the dialler tried them
// for the name: a service on one family alone, `localhost` bound to ::1 or to
// 127.0.0.1, answers on either.
func TestAPortIsOpenWhenAnyAddressOfTheHostAnswers(t *testing.T) {
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	open := ln.Addr().(*stdnet.TCPAddr).Port

	old := lookupPortHost
	lookupPortHost = func(context.Context, string) ([]stdnet.IPAddr, error) {
		// localhost as a resolver gives it, ::1 first. The listener is on
		// 127.0.0.1 alone, so ::1 refuses at once, or fails at once on a
		// runner with no IPv6 loopback.
		return []stdnet.IPAddr{{IP: stdnet.ParseIP("::1")}, {IP: stdnet.ParseIP("127.0.0.1")}}, nil
	}
	t.Cleanup(func() { lookupPortHost = old })

	v, err := runPort(context.Background(), req(map[string]any{
		"host": "two-addresses.invalid", "ports": strconv.Itoa(open), "timeout": "2s",
	}))
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if got := v.(view.Table).Rows[0][1]; got != "open" {
		t.Errorf("port %d = %q, want open: the second address answers", open, got)
	}
}

// documentationIPs is n addresses of one family from the ranges kept for
// documentation, which nothing answers on.
func documentationIPs(v6 bool, n int) []stdnet.IPAddr {
	ips := make([]stdnet.IPAddr, n)
	for i := range ips {
		ips[i] = stdnet.IPAddr{IP: stdnet.IPv4(192, 0, 2, byte(i+1))}
		if v6 {
			ips[i] = stdnet.IPAddr{IP: stdnet.ParseIP("2001:db8::" + strconv.Itoa(i+1))}
		}
	}
	return ips
}

// accepted is the connection a stand-in address that answers hands back.
func accepted() (stdnet.Conn, error) {
	c, other := stdnet.Pipe()
	_ = other.Close()
	return c, nil
}

// A port's timeout is shared among a name's addresses as net.Dialer shares it
// when it dials the name: what is left, split among the addresses not yet
// tried, and at least two seconds to each while that much is left. At
// net.port's 1s minimum and its 2s default, the first address has the whole
// timeout, as it had when the scan dialled by name; an even split would give
// each of four addresses a quarter, and a 300ms round trip or a lost SYN
// would read "no answer" on an open port.
func TestAPortsTimeoutIsSharedAmongTheHostsAddressesAsTheDiallerSharesIt(t *testing.T) {
	for name, tc := range map[string]struct {
		timeout time.Duration
		addrs   int
		refuse  bool            // each address refuses at once rather than saying nothing
		want    []time.Duration // the share each address tried was given, in order
	}{
		"1s among four addresses":                {time.Second, 4, false, []time.Duration{time.Second}},
		"2s among four addresses":                {2 * time.Second, 4, false, []time.Duration{2 * time.Second}},
		"5s among four: the last goes without":   {5 * time.Second, 4, false, []time.Duration{2 * time.Second, 2 * time.Second, time.Second}},
		"10s among four: an even split":          {10 * time.Second, 4, false, []time.Duration{2500 * time.Millisecond, 2500 * time.Millisecond, 2500 * time.Millisecond, 2500 * time.Millisecond}},
		"1s among four that refuse: each has it": {time.Second, 4, true, []time.Duration{time.Second, time.Second, time.Second, time.Second}},
	} {
		t.Run(name, func(t *testing.T) {
			now := time.Now()
			var shares []time.Duration
			d := portDialer{
				now: func() time.Time { return now },
				dial: func(ctx context.Context, _, _ string) (stdnet.Conn, error) {
					until, _ := ctx.Deadline()
					shares = append(shares, until.Sub(now))
					if tc.refuse {
						return nil, errors.New("connection refused")
					}
					// Nothing answered: the address's share is spent, on the
					// clock the dialer reads rather than on the test's.
					now = until
					return nil, os.ErrDeadlineExceeded
				},
			}
			if got := d.answers(context.Background(), documentationIPs(false, tc.addrs), 443, tc.timeout); got.state == portOpen {
				t.Fatal("open, with no address answering")
			}
			if !slices.Equal(shares, tc.want) {
				t.Errorf("the addresses were given %v, want %v", shares, tc.want)
			}
		})
	}
}

// answersWithin is d.answers at ips with a minute's timeout, failing the test
// rather than hanging it once the call has waited 30s: a dialer waiting out a
// delay or a timeout it had no need to is what the tests using it are about.
func answersWithin(t *testing.T, d portDialer, ips []stdnet.IPAddr) bool {
	t.Helper()
	done := make(chan bool, 1)
	go func() { done <- d.answers(context.Background(), ips, 443, time.Minute).state == portOpen }()
	select {
	case open := <-done:
		return open
	case <-time.After(30 * time.Second):
		t.Fatal("still dialling after 30s, waiting on an address family it had no need to")
		return false
	}
}

// The other address family is raced, as net.Dialer races it for a name: a
// name whose IPv6 route drops packets is open at its IPv4 address. Tried in
// turn, the AAAA addresses would hold the whole timeout and the A address
// would never be tried.
func TestAPortIsOpenAtTheOtherFamilyWhileTheFirstSaysNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		fallbackDelay time.Duration
		first         func(context.Context) (stdnet.Conn, error)
	}{
		// The delay is the dialler's 300ms in production; what is pinned
		// here is that the other family is tried while the first still
		// waits, not how long it waits first.
		"the first family says nothing": {0, func(ctx context.Context) (stdnet.Conn, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}},
		// A first family that has failed sends the dialler to the other at
		// once, with no delay left to wait out: an hour here, so waiting it
		// out fails the test.
		"the first family refuses": {time.Hour, func(context.Context) (stdnet.Conn, error) {
			return nil, errors.New("connection refused")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			var v4 atomic.Bool
			d := portDialer{
				now:           func() time.Time { return start },
				fallbackDelay: tc.fallbackDelay,
				dial: func(ctx context.Context, _, address string) (stdnet.Conn, error) {
					host, _, _ := stdnet.SplitHostPort(address)
					if stdnet.ParseIP(host).To4() == nil {
						return tc.first(ctx)
					}
					v4.Store(true)
					return accepted()
				},
			}
			ips := append(documentationIPs(true, 2), documentationIPs(false, 1)...)
			if open := answersWithin(t, d, ips); !open || !v4.Load() {
				t.Errorf("open = %v, IPv4 tried = %v: want the IPv4 address's answer", open, v4.Load())
			}
		})
	}
}

// Every address of both families is tried before a port reads closed, and
// the second family as soon as the first has failed.
func TestAPortIsClosedOnlyOnceEveryAddressHasFailed(t *testing.T) {
	var mu sync.Mutex
	var tried []string
	d := portDialer{
		now:           time.Now,
		fallbackDelay: time.Hour,
		dial: func(_ context.Context, _, address string) (stdnet.Conn, error) {
			mu.Lock()
			defer mu.Unlock()
			tried = append(tried, address)
			return nil, errors.New("connection refused")
		},
	}
	ips := append(documentationIPs(true, 2), documentationIPs(false, 2)...)
	if answersWithin(t, d, ips) {
		t.Fatal("open, with every address refusing")
	}
	want := []string{"[2001:db8::1]:443", "[2001:db8::2]:443", "192.0.2.1:443", "192.0.2.2:443"}
	if !slices.Equal(tried, want) {
		t.Errorf("tried %v, want each family in the resolver's order, the first first: %v", tried, want)
	}
}

func TestPortBadSpec(t *testing.T) {
	_, err := runPort(context.Background(), req(map[string]any{"host": "x", "ports": "nope", "timeout": "1s"}))
	ve := view.AsError(err, "x")
	if ve.Code != "net.port.badspec" || ve.Hint == "" {
		t.Errorf("want coded badspec error with hint, got %+v", ve)
	}
}

// A refusal an agent reads names the argument and the tool it has, never the
// flag or the command line a terminal has: an example of `rta net hosts add
// 127.0.0.1 api.local` is one it can only guess its way back from.
func TestARefusalOverMCPNamesArgumentsAndTools(t *testing.T) {
	mcp := func(values map[string]any) plugin.Request { return req(values).WithSurface(plugin.SurfaceMCP) }
	for name, tc := range map[string]struct {
		run  plugin.Handler
		req  plugin.Request
		want string
	}{
		"a bad address": {runHostsAdd, mcp(map[string]any{"ip": "nope", "hostname": []string{"a"}}),
			`the address goes in the "ip" argument and the names in the "hostname" argument`},
		"no hostname": {runHostsAdd, mcp(map[string]any{"ip": "127.0.0.1"}),
			`give the "hostname" argument the names to point at 127.0.0.1`},
		"a bad port list": {runPort, mcp(map[string]any{"host": "x", "ports": "nope", "timeout": "1s"}),
			`the "ports" argument takes a list such as 22,80,8000-8010`},
		"nothing to send": {runSend, mcp(map[string]any{"host": "x", "port": 1, "data": " "}),
			"give it in the \"data\" argument, or use the `net_probe` tool to listen without speaking"},
	} {
		_, err := tc.run(context.Background(), tc.req)
		ve := view.AsError(err, "x")
		if err == nil || ve.Hint != tc.want {
			t.Errorf("%s: hint %q, want %q", name, ve.Hint, tc.want)
		}
	}
}

// The resolver is Local, so an agent is never sent to a resolver argument its
// tool does not take — and every surface reads a sentence, where naming the
// input after "another" read "another the "type" argument".
func TestANameWithNoRecordsIsAskedAgainInTheCallersTerms(t *testing.T) {
	types := "(" + strings.Join(dnsTypes, ", ") + ")"
	for sf, want := range map[plugin.Surface]string{
		plugin.SurfaceCLI: "try another record type in --type " + types + ", or another resolver in --resolver",
		plugin.SurfaceMCP: `try another record type in the "type" argument ` + types +
			" — which resolver answers is the operator's to change",
		plugin.SurfaceTUI: "try another record type in the type box " + types + ", or another resolver in the resolver box",
	} {
		if got := anotherQuestion(sf); got != want {
			t.Errorf("over %q: %q, want %q", sf, got, want)
		}
	}
}

// A port that said nothing hands over the call that speaks first, whole —
// the command line at a terminal, the tool and its arguments to an agent —
// with the request's line breaks as the escapes net.send reads.
func TestSilenceHandsOverTheCallThatSpeaksFirst(t *testing.T) {
	for sf, want := range map[plugin.Surface]string{
		plugin.SurfaceCLI: `rta net send db.local 5432 --data 'GET / HTTP/1.0\r\n\r\n'`,
		plugin.SurfaceMCP: `net_send {"data":"GET / HTTP/1.0\\r\\n\\r\\n","host":"db.local","port":5432}`,
	} {
		if got := silence(sf, "", time.Second, "db.local", 5432); !strings.HasSuffix(got, "try:\n  "+want) {
			t.Errorf("over %q: %q, want it to end with %q", sf, got, want)
		}
	}
}

func TestDNSBadType(t *testing.T) {
	_, err := runDNS(context.Background(), req(map[string]any{"name": "example.com", "type": "WAT"}))
	ve := view.AsError(err, "x")
	if ve.Code != "net.dns.badtype" || ve.Hint == "" {
		t.Errorf("want net.dns.badtype with hint, got %+v", ve)
	}
}

// The name asked about is the one the gate judged. It was trimmed first, so a
// call on " localhost" — its own record to the gate — asked the resolver
// about localhost, a name nobody granted or approved. A name or an address
// has no white space around it, so one that does is refused before anything
// is asked.
func TestDNSRefusesANameWithWhiteSpaceAroundIt(t *testing.T) {
	nbsp := string(rune(0xa0))
	for _, name := range []string{" localhost", "localhost ", "localhost" + nbsp, "127.0.0.1\t", "  "} {
		_, err := runDNS(context.Background(), req(map[string]any{"name": name, "type": "A"}))
		if ve := view.AsError(err, "x"); err == nil || ve.Code != "net.dns.badname" || ve.Hint == "" {
			t.Errorf("net.dns %q: err = %+v, want net.dns.badname with a hint", name, ve)
		}
	}
}

func TestDNSLocalhost(t *testing.T) {
	v, err := runDNS(context.Background(), req(map[string]any{"name": "localhost", "type": "A"}))
	if err != nil {
		t.Skipf("resolver unavailable: %v", err)
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) == 0 {
		t.Error("localhost resolved to nothing")
	}
}

// autoTypes is what makes `net dns` answer the question people mean: an
// address gets a reverse lookup, a name gets its address records.
func TestDNSAutoPicksTypesFromTheQuery(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []string
	}{
		{"example.com", []string{"A", "AAAA", "CNAME"}},
		{"1.1.1.1", []string{"PTR"}},
		{"2606:4700:4700::1111", []string{"PTR"}},
	} {
		if got := autoTypes(tc.in); !slices.Equal(got, tc.want) {
			t.Errorf("autoTypes(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestDNSAutoReverseResolvesLoopback(t *testing.T) {
	v, err := runDNS(context.Background(), req(map[string]any{"name": "127.0.0.1", "type": "auto", "timeout": "5s"}))
	if err != nil {
		t.Skipf("no reverse record for the loopback here: %v", err)
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) == 0 || tbl.Rows[0][0] != "PTR" {
		t.Errorf("reverse lookup = %v", tbl.Rows)
	}
}

// A single-type miss is a reportable failure; the auto set tolerates misses
// because asking broadly means most questions come back empty.
func TestDNSNoRecordsIsCoded(t *testing.T) {
	_, err := runDNS(context.Background(), req(map[string]any{
		"name": "no-such-host.invalid", "type": "A", "timeout": "5s",
	}))
	ve := view.AsError(err, "x")
	if ve.Code != "net.dns.failed" && ve.Code != "net.dns.norecords" {
		t.Errorf("want a coded lookup failure, got %+v", ve)
	}
	if ve.Hint == "" && ve.Code == "net.dns.norecords" {
		t.Error("a no-records answer should suggest what to try next")
	}
}

func TestDNSDetailReportsTheResolver(t *testing.T) {
	v, err := runDNS(context.Background(), req(map[string]any{
		"name": "localhost", "type": "A", "detail": true,
	}))
	if err != nil {
		t.Skipf("resolver unavailable: %v", err)
	}
	s, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("--detail should compose a page, got %s", view.TypeOf(v))
	}
	kv, ok := s.Items[0].View.(view.KeyValue)
	if !ok {
		t.Fatalf("first section = %s", view.TypeOf(s.Items[0].View))
	}
	var resolver string
	for _, p := range kv.Pairs {
		if p.Key == "resolver" {
			resolver = p.Value
		}
	}
	if resolver != "system" {
		t.Errorf("resolver = %q, want the system resolver by default", resolver)
	}
}

// resolverFor names the resolver being queried, and defaults a bare address
// to port 53 — the flag takes "1.1.1.1", not "1.1.1.1:53".
func TestResolverForLabelsAndDefaultsPort(t *testing.T) {
	if _, label := resolverFor(""); label != "system" {
		t.Errorf("no server = %q, want system", label)
	}
	if _, label := resolverFor("1.1.1.1"); label != "1.1.1.1:53" {
		t.Errorf("bare address = %q", label)
	}
	if _, label := resolverFor("9.9.9.9:5353"); label != "9.9.9.9:5353" {
		t.Errorf("explicit port = %q", label)
	}
}

func TestPingLocalhost(t *testing.T) {
	v, err := runPing(context.Background(), req(map[string]any{"host": "127.0.0.1", "count": 1, "timeout": "3s"}))
	if err != nil {
		// Unprivileged ICMP is environment-dependent; skip rather than flake.
		t.Skipf("ping unavailable in this environment: %v", err)
	}
	kv := v.(view.KeyValue)
	found := false
	for _, p := range kv.Pairs {
		if p.Key == "avg" && p.Value != "" {
			found = true
		}
	}
	if !found {
		t.Error("ping stats missing avg")
	}
}

func TestProxySummaryMasksCredentials(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://admin:hunter2@proxy.corp:3128")
	t.Setenv("https_proxy", "")
	t.Setenv("http_proxy", "")
	t.Setenv("HTTP_PROXY", "")
	t.Setenv("all_proxy", "")
	t.Setenv("ALL_PROXY", "")
	t.Setenv("no_proxy", "")
	t.Setenv("NO_PROXY", "")
	got := proxySummary()
	if strings.Contains(got, "hunter2") || strings.Contains(got, "admin") {
		t.Fatalf("proxy summary leaked credentials: %q", got)
	}
	if !strings.Contains(got, "proxy.corp:3128") {
		t.Errorf("proxy host missing: %q", got)
	}
}

// With both names set the capitals are what a call goes by, for the proxy and for what is
// called without it.
func TestProxySummaryIsOfTheNameThatIsRead(t *testing.T) {
	for _, name := range proxyEnvVars {
		t.Setenv(name, "small."+strings.ReplaceAll(name, "_", "-"))
		t.Setenv(strings.ToUpper(name), "")
	}
	t.Setenv("HTTPS_PROXY", "capital.https-proxy")
	t.Setenv("NO_PROXY", "capital.no-proxy")
	want := "https_proxy=capital.https-proxy · http_proxy=small.http-proxy · all_proxy=small.all-proxy · no_proxy=capital.no-proxy"
	if got := proxySummary(); got != want {
		t.Errorf("the summary is %q, want %q", got, want)
	}
}

func TestDNSServersParsesResolvConf(t *testing.T) {
	fixture := filepath.Join(t.TempDir(), "resolv.conf")
	content := "# comment\ndomain local\nnameserver 192.168.1.1\nnameserver 9.9.9.9\n"
	if err := os.WriteFile(fixture, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	orig := resolvConf
	resolvConf = fixture
	defer func() { resolvConf = orig }()

	if got := readDNS(); got.err != nil || !slices.Equal(got.servers, []string{"192.168.1.1", "9.9.9.9"}) {
		t.Errorf("readDNS() = %+v", got)
	}
}

// net.overview reads resolv.conf on every call, and read it whole: a file
// past what any resolv.conf holds is not one, and is read no further than
// the cap net.resolver.list holds the same file to.
func TestDNSServersReadsNoFurtherThanTheResolverCap(t *testing.T) {
	fixture := filepath.Join(t.TempDir(), "resolv.conf")
	body := strings.Repeat("#", maxResolvBytes) + "\nnameserver 192.0.2.53\n"
	if err := os.WriteFile(fixture, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	orig := resolvConf
	resolvConf = fixture
	defer func() { resolvConf = orig }()

	if got := readDNS(); got.err == nil {
		t.Errorf("readDNS() = %+v, want a file past the cap refused", got)
	}
}

// TestInfoIsWellFormed runs against the real host: shape only, values are
// machine-dependent.
func TestInfoIsWellFormed(t *testing.T) {
	v, err := runOverview(context.Background(), req(nil))
	if err != nil {
		t.Fatal(err)
	}
	kv := v.(view.KeyValue)
	keys := map[string]bool{}
	for _, p := range kv.Pairs {
		if p.Value == "" {
			t.Errorf("empty value for %q", p.Key)
		}
		keys[p.Key] = true
	}
	for _, want := range []string{"status", "route", "traffic", "dns", "hosts", "ip"} {
		if !keys[want] {
			t.Errorf("missing %q pair", want)
		}
	}
}

// The cap is a bound, not a blanket refusal: exactly maxScanPorts is fine, and
// one more is not. Without both halves, "refuse everything" would pass.
func TestTheScanCapIsABoundAndNotARefusal(t *testing.T) {
	at := strconv.Itoa(maxScanPorts)
	got, err := parsePorts("1-" + at)
	if err != nil {
		t.Fatalf("parsePorts(1-%s) = %v, want the cap to be inclusive", at, err)
	}
	if len(got) != maxScanPorts {
		t.Errorf("got %d ports, want %d", len(got), maxScanPorts)
	}
	if _, err := parsePorts("1-" + strconv.Itoa(maxScanPorts+1)); !errors.Is(err, errTooManyPorts) {
		t.Errorf("one past the cap = %v, want errTooManyPorts", err)
	}
}

// **The fan-out is the port count, not the concurrency bound.**
//
// The old loop spawned one goroutine per port and acquired the semaphore
// *inside* it, so the bound applied to the dials and every port got a live
// goroutine the instant the loop ran. The cap alone would not catch a
// reintroduction of that shape — it would just make the spike smaller — so
// this measures the fan-out directly.
//
// Against a closed loopback port, so nothing leaves the machine and every dial
// fails immediately.
func TestThePortScanDoesNotSpawnAGoroutinePerPort(t *testing.T) {
	base := runtime.NumGoroutine()
	peak := make(chan int, 1)
	done := make(chan struct{})
	go func() {
		high := 0
		for {
			select {
			case <-done:
				peak <- high
				return
			default:
			}
			if n := runtime.NumGoroutine(); n > high {
				high = n
			}
			time.Sleep(time.Millisecond)
		}
	}()

	// 2000 distinct ports, all closed. Enough that a goroutine-per-port shape
	// is unmistakable against a 1ms sampler.
	r := req(map[string]any{"host": "127.0.0.1", "ports": "1-2000", "timeout": "1s"})
	if _, err := runPort(t.Context(), r); err != nil {
		t.Fatalf("scan: %v", err)
	}
	close(done)

	// 2000 ports through a 64-worker pool: the pool's own goroutines plus the
	// test's, nowhere near one per port. The old shape peaked at the port
	// count.
	if got := <-peak - base; got > portScanWorkers*2 {
		t.Errorf("peak was %d goroutines above baseline for 2000 ports — the bound is on "+
			"the dials and the fan-out is the port count", got)
	}
}

// **Page.Run exists so the caller can decide what a failure looks like,
// rather than have the section dropped — and this dropped it.**
//
// The hosts section was folded in on `err == nil` alone, so a hosts file
// that could not be read (a --file pointing somewhere unreadable, a
// permission change on /etc/hosts) left the page with one fewer heading.
// A report missing a section reads exactly like a report whose hosts file
// was empty, and net.overview --detail is the page somebody opens to find out
// why a name resolves the way it does.
func TestTheDetailedInfoPageSaysWhenTheHostsFileCouldNotBeRead(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-hosts")
	useSockets(t, nil)

	asked := req(map[string]any{"file": missing, "detail": true})
	v := overviewPage(t.Context(), asked, Plugin(), calm(), cards())
	s, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("detailed info is %s, want Sections", view.TypeOf(v))
	}
	if len(s.Warnings) == 0 {
		t.Fatalf("an unreadable hosts file left no warning, so the page reads as complete: %+v", s.Items)
	}
	var said bool
	for _, w := range s.Warnings {
		if strings.Contains(w.Message+w.Hint, "no-such-hosts") {
			said = true
		}
	}
	if !said {
		t.Errorf("the warning does not name the file it could not read: %+v", s.Warnings)
	}
}

// **A type that could not be asked is a row; a type that answered "no such
// record" is not.**
//
// The auto path asks A, AAAA and CNAME and kept only the last error, then
// read it solely when nothing came back at all — so a name whose A record
// resolved while the AAAA lookup timed out produced a clean table with no
// sign that half the question went unanswered. A miss has to stay silent,
// though: asking broadly means asking for records that are not there.
func TestADNSTypeThatCouldNotBeAskedBecomesARow(t *testing.T) {
	types := []string{"A", "AAAA", "CNAME"}
	rows := dnsFailureRows(map[string]error{
		"AAAA":  errors.New("server misbehaving"),
		"CNAME": &stdnet.DNSError{Err: "no such host", IsNotFound: true},
	}, types)

	if len(rows) != 1 {
		t.Fatalf("rows = %v, want only the type that failed for a real reason", rows)
	}
	if rows[0][0] != "AAAA" {
		t.Errorf("row names %q, want the failed type", rows[0][0])
	}
	if !strings.Contains(rows[0][1], "misbehaving") {
		t.Errorf("row = %q, want it to say why the lookup failed", rows[0][1])
	}

	// And a clean run adds nothing, so the rows stay worth reading.
	if got := dnsFailureRows(nil, types); len(got) != 0 {
		t.Errorf("a run with no failures added %v", got)
	}
}

func counters(rows map[string][2]uint64) []gnet.IOCountersStat {
	var out []gnet.IOCountersStat
	for name, c := range rows {
		out = append(out, gnet.IOCountersStat{Name: name, BytesRecv: c[0], BytesSent: c[1]})
	}
	return out
}

// **A copy over 127.0.0.1 is not network traffic.** The row summed every
// interface, so a 20 MiB/s transfer to a local server read as 20 MiB/s of
// network, and so did everything a container host moves between its veth pairs
// and its bridge. The rates are the sum of the interfaces that are counted, and
// an interface that appeared between the two samples has nothing to be compared
// with and is left out of the sum.
func TestThroughputCountsOnlyTheInterfacesThatAreCounted(t *testing.T) {
	const mib = 1 << 20
	before := counters(map[string][2]uint64{"lo0": {0, 0}, "en0": {1000, 2000}, "en1": {5, 5}})
	after := counters(map[string][2]uint64{
		"lo0": {10 * mib, 10 * mib}, "en0": {1500, 3000}, "en1": {5, 5}, "utun9": {9 * mib, 9 * mib},
	})
	keep := func(name string) bool { return name != "lo0" }

	rx, tx := ratesOf(before, after, time.Second, keep)
	if rx != 500 || tx != 1000 {
		t.Errorf("rates = %d, %d; want 500 and 1000, the one interface that moved and is counted", rx, tx)
	}
	rx, tx = ratesOf(before, after, 500*time.Millisecond, keep)
	if rx != 1000 || tx != 2000 {
		t.Errorf("rates over half a second = %d, %d; want them per second", rx, tx)
	}
	if rx, tx = ratesOf(after, before, time.Second, keep); rx != 0 || tx != 0 {
		t.Errorf("a counter that went backwards read %d, %d; want a reset to read as nothing", rx, tx)
	}
}

// The machine's own loopback is never counted, whatever it is called there
// (lo on Linux, lo0 on macOS): it is read from the interface's flag and not
// from its name.
func TestTheLoopbackInterfaceIsNotCounted(t *testing.T) {
	ifs, err := stdnet.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	keep := countedIn(ifs)
	seen := false
	for _, in := range ifs {
		if in.Flags&stdnet.FlagLoopback != 0 {
			seen = true
			if keep(in.Name) {
				t.Errorf("%s is the loopback and is counted", in.Name)
			}
		}
	}
	if !seen {
		t.Skip("this machine has no loopback interface to ask about")
	}
	if !keep("an-interface-the-machine-does-not-list") {
		t.Error("an interface that is not known to be loopback or plumbing is not counted")
	}
}

// On Linux a bridge (docker0, br-…, virbr0, cni0) and the ends of a veth pair
// carry what a container host moves between its containers, and the same bytes
// are counted again on the interface that leaves the machine. The kernel says
// which they are in /sys/class/net, and on a machine without it nothing is.
func TestABridgeAndAVethAreContainerPlumbingAndAnEthernetIsNot(t *testing.T) {
	root := t.TempDir()
	for name, files := range map[string]map[string]string{
		"br-1a2b": {"bridge/bridge_id": "8000.0242\n"},
		"veth9f3": {"uevent": "INTERFACE=veth9f3\nDEVTYPE=veth\n"},
		"eth0":    {"uevent": "INTERFACE=eth0\n"},
		"wg0":     {"uevent": "INTERFACE=wg0\nDEVTYPE=wireguard\n"},
	} {
		for file, content := range files {
			path := filepath.Join(root, name, file)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	old := sysClassNet
	sysClassNet = root
	t.Cleanup(func() { sysClassNet = old })

	for name, want := range map[string]bool{
		"br-1a2b": true, "veth9f3": true, "eth0": false, "wg0": false, "not-there": false,
	} {
		if got := containerPlumbing(name); got != want {
			t.Errorf("containerPlumbing(%q) = %v, want %v", name, got, want)
		}
	}
}

// The throughput says what it leaves out, where there is room to: a figure that
// is lower than the sum of every interface has to be read as lower on purpose.
// The tile's row is keyed "traffic", because a key of thirty characters pushes
// every value of the tile under its key and doubles its height; the page that
// enter opens keeps the long key, and the capability's text, which an agent
// reads, says the same.
func TestThroughputNamesWhatItLeavesOut(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		if c.ID == "net.overview" && !strings.Contains(c.Description, "loopback") {
			t.Errorf("the description of %s does not say the throughput leaves out the loopback: %q", c.ID, c.Description)
		}
	}
	for _, p := range calm().summary(cards()).Pairs {
		if strings.HasPrefix(p.Key, "throughput") {
			if p.Key != throughputKey || !strings.Contains(p.Key, "loopback") {
				t.Errorf("row = %q, want %q", p.Key, throughputKey)
			}
			return
		}
	}
	t.Error("the detailed summary has no throughput row")
}
