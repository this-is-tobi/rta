package publicnet

import (
	"context"
	"errors"
	stdnet "net"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/testenv"
)

func TestOnlyAPublicAddressIsNotRefused(t *testing.T) {
	blocked := []string{
		"127.0.0.1",        // loopback
		"127.53.0.1",       // loopback, not just 127.0.0.1 itself
		"::1",              // loopback, IPv6
		"0.0.0.0",          // unspecified
		"::",               // unspecified, IPv6
		"10.0.0.1",         // RFC 1918
		"172.16.0.1",       // RFC 1918
		"172.31.255.255",   // RFC 1918, top of the 172.16/12 block
		"192.168.1.1",      // RFC 1918
		"169.254.169.254",  // link-local: the cloud metadata address
		"169.254.0.1",      // link-local, general
		"fe80::1",          // link-local, IPv6
		"fc00::1",          // unique local, IPv6 (RFC 4193)
		"::ffff:127.0.0.1", // loopback, IPv4-mapped IPv6
		"::ffff:10.1.2.3",  // RFC 1918, IPv4-mapped IPv6

		// Not private to Go's IsPrivate, and just as unreachable from outside:
		// shared address space holds Alibaba Cloud's metadata service and
		// every Tailscale node.
		"100.100.100.200", // RFC 6598: Alibaba Cloud's instance metadata
		"100.64.0.1",      // RFC 6598, bottom of 100.64.0.0/10
		"100.127.255.254", // RFC 6598, top of it
		"0.1.2.3",         // "this network", 0.0.0.0/8
		"192.0.0.192",     // IETF protocol assignments, Oracle's classic metadata
		"198.18.0.1",      // benchmarking, 198.18.0.0/15
		"240.0.0.1",       // reserved, 240.0.0.0/4
		"255.255.255.255", // broadcast
		"168.63.129.16",   // public by its number: Azure's platform, to its machines alone
		"239.255.255.250", // multicast, beyond the link-local block
		"ff05::1",         // multicast, IPv6, beyond the link-local scope
		"fec0::1",         // site-local, IPv6 (deprecated, still routed by some stacks)

		// An IPv4 address carried inside an IPv6 one, which a translator on
		// the way hands to the IPv4 network it names.
		"64:ff9b::a9fe:a9fe",   // NAT64 of 169.254.169.254
		"64:ff9b::a00:1",       // NAT64 of 10.0.0.1
		"64:ff9b:1::a9fe:a9fe", // local-use NAT64 (RFC 8215), whatever it embeds
		"2002:a9fe:a9fe::1",    // 6to4 of 169.254.169.254
		"2002:7f00:1::1",       // 6to4 of 127.0.0.1
		"::a9fe:a9fe",          // IPv4-compatible 169.254.169.254
		"::ffff:0:a9fe:a9fe",   // IPv4-translated (SIIT) 169.254.169.254
		"::ffff:0:7f00:1",      // IPv4-translated (SIIT) 127.0.0.1

		// Teredo carries its client's IPv4 address with every bit inverted,
		// behind the server's: a relay delivers to 169.254.169.254 here.
		"2001:0:4136:e378:8000:63bf:5601:5601", // Teredo client 169.254.169.254
		"2001:0:4136:e378:8000:63bf:80ff:fffe", // Teredo client 127.0.0.1
		"2001:0:4136:e378:8000:63bf:f5ff:fffe", // Teredo client 10.0.0.1
	}
	for _, s := range blocked {
		ip := stdnet.ParseIP(s)
		if ip == nil {
			t.Fatalf("test bug: %q does not parse as an IP", s)
		}
		if !new(Guard).refuses(ip) {
			t.Errorf("new(Guard).refuses(%s) = false, want true", s)
		}
	}

	allowed := []string{
		"8.8.8.8",              // public
		"1.1.1.1",              // public
		"93.184.216.34",        // public (example.com, historically)
		"2001:4860:4860::8888", // public, IPv6
		"169.253.255.255",      // just outside 169.254.0.0/16
		"172.32.0.1",           // just outside 172.16.0.0/12
		"100.63.255.255",       // just below 100.64.0.0/10
		"100.128.0.1",          // just above it
		"168.63.129.15",        // beside Azure's platform
		"168.63.129.17",        // on its other side
		"64:ff9b::808:808",     // NAT64 of 8.8.8.8, public
		"2002:808:808::1",      // 6to4 of 8.8.8.8, public
		"::ffff:0:808:808",     // IPv4-translated (SIIT) 8.8.8.8, public

		"2001:0:4136:e378:8000:63bf:f7f7:f7f7", // Teredo client 8.8.8.8, public
	}
	for _, s := range allowed {
		ip := stdnet.ParseIP(s)
		if ip == nil {
			t.Fatalf("test bug: %q does not parse as an IP", s)
		}
		if new(Guard).refuses(ip) {
			t.Errorf("new(Guard).refuses(%s) = true, want false", s)
		}
	}
}

// A refusal names the kind of address it refused, the embedded one included:
// a Tailscale peer or a NAT64 gateway refused as "loopback, private, or
// link-local" sends somebody checking for the wrong thing.
func TestABlockedAddressSaysWhyItIsRefused(t *testing.T) {
	for ip, want := range map[string]string{
		"100.100.100.200":                      "shared address space (RFC 6598)",
		"64:ff9b::a9fe:a9fe":                   "the NAT64 form of 169.254.169.254, a link-local address",
		"127.0.0.1":                            "a loopback address",
		"::ffff:0:a9fe:a9fe":                   "the IPv4-translated form of 169.254.169.254, a link-local address",
		"2001:0:4136:e378:8000:63bf:80ff:fffe": "the Teredo form of 127.0.0.1, a loopback address",
	} {
		msg := (&Blocked{Host: "name.example", IP: stdnet.ParseIP(ip)}).Error()
		if !strings.Contains(msg, want) {
			t.Errorf("refusing %s said %q, want it to name %q", ip, msg, want)
		}
	}
}

// An address typed as the host is refused as itself. "127.0.0.1 resolves to
// 127.0.0.1" described a lookup that never happened.
func TestABlockedAddressTypedAsTheHostIsNotSaidToResolve(t *testing.T) {
	msg := (&Blocked{Host: "127.0.0.1", IP: stdnet.ParseIP("127.0.0.1")}).Error()
	if strings.Contains(msg, "resolves") || !strings.Contains(msg, "127.0.0.1 is a loopback address") {
		t.Errorf("refusing a literal address said %q", msg)
	}
}

// dial's own two halves, isolated from the request layer above: a
// dial to the address ThroughProxy marked is let through whatever it
// is, and every other dial still goes through the real blocklist.
func TestADialTrustsOnlyTheMarkedAddress(t *testing.T) {
	ctx := context.WithValue(context.Background(), trustedProxyKey{}, "127.0.0.1:1")
	_, err := new(Guard).dial(ctx, "tcp", "127.0.0.1:1")
	var blocked *Blocked
	if errors.As(err, &blocked) {
		t.Fatalf("a dial to the marked proxy address was refused as blocked: %v", err)
	}
	if err == nil {
		t.Fatal("want a connection error (nothing listens on port 1), got nil")
	}

	if _, err = new(Guard).dial(context.Background(), "tcp", "127.0.0.1:1"); !errors.As(err, &blocked) {
		t.Fatalf("an unmarked loopback dial was not refused as blocked: %v", err)
	}
	if _, err = new(Guard).dial(ctx, "tcp", "127.0.0.1:2"); !errors.As(err, &blocked) {
		t.Fatalf("a dial to another address than the marked one was not refused as blocked: %v", err)
	}
}

// The transport connects by the guard's own dial, so a caller that asks nothing first is
// held to it as well.
func TestTheTransportConnectsByTheGuardsDial(t *testing.T) {
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(stdhttp.ResponseWriter, *stdhttp.Request) {
		t.Error("a loopback address was reached")
	}))
	defer srv.Close()
	guard := &Guard{Proxy: func(*stdhttp.Request) (*url.URL, error) { return nil, nil }}
	resp, err := (&stdhttp.Client{Transport: guard.Transport()}).Get(srv.URL)
	if err == nil {
		_ = resp.Body.Close()
	}
	var blocked *Blocked
	if !errors.As(err, &blocked) {
		t.Errorf("%v, want it refused as a loopback address", err)
	}
}

// One address inside is enough, in whatever place the resolver put it.
func TestAHostIsRefusedForAnyOfItsAddresses(t *testing.T) {
	public, inside := stdnet.IPAddr{IP: stdnet.ParseIP("93.184.216.34")}, stdnet.IPAddr{IP: stdnet.ParseIP("10.0.0.1")}
	for _, ips := range [][]stdnet.IPAddr{{inside, public}, {public, inside}, {public, public, inside}} {
		var blocked *Blocked
		if err := new(Guard).judge("both.example", ips, false); !errors.As(err, &blocked) || !blocked.IP.Equal(inside.IP) {
			t.Errorf("%v: %v, want it refused for %v", ips, err, inside.IP)
		}
	}
	if err := new(Guard).judge("both.example", []stdnet.IPAddr{public, inside}, true); err != nil {
		t.Errorf("a person's own network: %v", err)
	}
	if err := new(Guard).judge("one.example", []stdnet.IPAddr{public}, false); err != nil {
		t.Errorf("a public address: %v", err)
	}
}

// A name with two addresses is served on one of them more often than on both,
// and the guard dials the addresses it validated, in order, until one answers.
func TestDialValidatedFallsBackToTheNextAddress(t *testing.T) {
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(stdhttp.ResponseWriter, *stdhttp.Request) {}))
	defer srv.Close()
	_, port, _ := stdnet.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))

	nothingListens := stdnet.ParseIP("::1")
	conn, err := dialValidated(context.Background(), &stdnet.Dialer{}, "tcp",
		[]stdnet.IPAddr{{IP: nothingListens}, {IP: stdnet.ParseIP("127.0.0.1")}}, port)
	if err != nil {
		t.Fatalf("the second address answers: %v", err)
	}
	_ = conn.Close()

	if _, err := dialValidated(context.Background(), &stdnet.Dialer{}, "tcp", []stdnet.IPAddr{{IP: nothingListens}}, port); err == nil {
		t.Error("no address answers and the dial did not fail")
	}
	if _, err := dialValidated(context.Background(), &stdnet.Dialer{}, "tcp", nil, port); err == nil {
		t.Error("no address at all and the dial did not fail")
	}
}

// ::1 is the IPv6 loopback and nothing else: the IPv4-compatible reading that
// takes the last 32 bits of an address in ::/96 for an IPv4 one made it 0.0.0.1,
// which is in "this network" and is refused, so the flag that allows a loopback
// address refused the loopback address `localhost` resolves to on most machines.
func TestOwnNetworkAllowsExactlyTheIPv6Loopback(t *testing.T) {
	for ip, want := range map[string]struct{ blocked, own string }{
		"::1":                {blocked: "a loopback address", own: ""},
		"127.0.0.1":          {blocked: "a loopback address", own: ""},
		"::":                 {blocked: "the unspecified address", own: "the unspecified address"},
		"::2":                {blocked: "IPv4-compatible", own: "IPv4-compatible"},
		"::a9fe:a9fe":        {blocked: "link-local", own: "link-local"},
		"::ffff:0:a9fe:a9fe": {blocked: "link-local", own: "link-local"},
	} {
		parsed := stdnet.ParseIP(ip)
		if got := Reason(parsed, false); !strings.Contains(got, want.blocked) {
			t.Errorf("%s refused as %q, want %q", ip, got, want.blocked)
		}
		got := Reason(parsed, true)
		if want.own == "" && got != "" || !strings.Contains(got, want.own) {
			t.Errorf("%s with the flag: %q, want %q", ip, got, want.own)
		}
	}
}

// The reason a refusal gives is the one that refused: under the flag an address
// is turned away for what the flag does not cover, and "a private address" said
// of the one AWS serves metadata at over IPv6 contradicted the hint that offered
// the flag for private addresses.
func TestARefusalUnderTheFlagNamesWhatTheFlagDoesNotCover(t *testing.T) {
	for ip, cloud := range map[string]string{
		"fd00:ec2::254":      "AWS",
		"fd20:ce::254":       "Google Cloud",
		"fd00:c1::a9fe:a9fe": "Oracle Cloud",
		"fd00:42::42":        "Scaleway",
	} {
		e := &Blocked{Host: ip, IP: stdnet.ParseIP(ip), Own: true}
		if got := e.Error(); !strings.Contains(got, cloud+" serves instance metadata") || strings.Contains(got, "private") {
			t.Errorf("the refusal said %q", got)
		}
	}
	if got := Reason(stdnet.ParseIP("168.63.129.16"), true); !strings.Contains(got, "Azure") {
		t.Errorf("Azure's platform with the flag: %q", got)
	}
	// A machine of one's own in the network of any of these clouds is beside the metadata service.
	for _, ip := range []string{"fd20:ce::253", "fd00:c1::1", "fd00:42::1"} {
		if got := Reason(stdnet.ParseIP(ip), true); got != "" {
			t.Errorf("%s is refused as %s", ip, got)
		}
	}
}

// What a number that is not written as an address means is up to who reads it, and the one
// who connects may not be the one who judged it. It is refused for whoever asks, whatever
// it is read as here, and a name is not taken for one.
func TestANumberThatIsNotWrittenAsAnAddressIsRefused(t *testing.T) {
	open := &Guard{Refuses: func(stdnet.IP) bool { return false }}
	for _, host := range []string{
		"012.0.0.5", "0177.0.0.1", "1.2.3.08", "127.1", "0x7f.1", "127.0x1", "127.0X1", "0X7F000001", "2130706433", "0x7f000001", "0",
		"0x", "127.0.0.1.", "127.1.", "127.1..", "1.2.3.4.5", "256.1.1.1", "host.1", "[012.0.0.5]",
	} {
		for _, ctx := range []context.Context{t.Context(), WithOwnNetwork(t.Context())} {
			var blocked *Blocked
			err := open.Check(ctx, &url.URL{Scheme: "http", Host: host + ":8080"})
			if !errors.As(err, &blocked) || blocked.IP != nil || !strings.HasPrefix(err.Error(), blocked.Host+" is a number") {
				t.Errorf("%s: %v", host, err)
			}
		}
	}
	for _, host := range []string{"127.0.0.1", "[::1]", "[::ffff:127.0.0.1]", "[fe80::1%25lo0]", "93.184.216.34"} {
		u, err := url.Parse("http://" + host + ":8080/")
		if err != nil {
			t.Fatal(err)
		}
		if err := open.Check(t.Context(), u); err != nil {
			t.Errorf("%s, an address: %v", host, err)
		}
	}
	for _, name := range []string{"host1", "1.example.com", "127.0.0.1.example.com.", "example.0xyz", "0xdeadbeef.example", "example.x1", "1a", ".", ""} {
		if numbered(name) {
			t.Errorf("%q is taken for a number", name)
		}
	}
}

// Whoever follows a redirect goes where an answer says, so each hop is judged as the first
// request was, a proxy or none in front of it.
func TestEachHopOfARedirectIsHeldToTheGuard(t *testing.T) {
	inside := httptest.NewServer(stdhttp.HandlerFunc(func(stdhttp.ResponseWriter, *stdhttp.Request) {
		t.Error("the address a redirect named was reached")
	}))
	defer inside.Close()
	var asked []string
	proxy := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		asked = append(asked, r.RequestURI)
		stdhttp.Redirect(w, r, inside.URL+"/metadata", stdhttp.StatusFound)
	}))
	defer proxy.Close()
	through, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	guard := &Guard{Proxy: func(*stdhttp.Request) (*url.URL, error) { return through, nil }}
	resp, err := (&stdhttp.Client{Transport: guard.RoundTripper()}).Get("http://93.184.216.34/start")
	if err == nil {
		_ = resp.Body.Close()
	}
	var blocked *Blocked
	if !errors.As(err, &blocked) || blocked.Host != "127.0.0.1" {
		t.Errorf("the second hop: %v, want it refused as a loopback address", err)
	}
	if len(asked) != 1 || asked[0] != "http://93.184.216.34/start" {
		t.Errorf("the proxy was asked for %q, want the first address alone", asked)
	}
}

// A guard belongs to a call and so do the connections made under it: no other call may use
// one, so none is of use once the call has ended.
func TestTheConnectionsMadeUnderAGuardCloseWithTheirClient(t *testing.T) {
	srv, left := testenv.Counted(t, stdhttp.HandlerFunc(func(stdhttp.ResponseWriter, *stdhttp.Request) {}))
	guard := &Guard{
		Refuses: func(stdnet.IP) bool { return false },
		Proxy:   func(*stdhttp.Request) (*url.URL, error) { return nil, nil },
	}
	client := &stdhttp.Client{Transport: guard.RoundTripper()}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	client.CloseIdleConnections()
	if n := left(); n != 0 {
		t.Errorf("%d connections are left open", n)
	}
}
