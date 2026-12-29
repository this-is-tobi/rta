package net

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	stdnet "net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/this-is-tobi/rta/builtin/internal/noanswer/noanswertest"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// nameserver answers on the loopback, over UDP and TCP, with what its reply makes
// of each question, and keeps the questions.
type nameserver struct {
	addr string
	mu   sync.Mutex
	seen []string
}

// asked is each question this server got, "A example.test.", once whatever number
// of times it came.
func (s *nameserver) asked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Compact(slices.Clone(s.seen))
}

// serveDNS starts a nameserver. What reply returns is sent as it is, one datagram or
// one framed message each; msg is the query with its answer's header set.
func serveDNS(t *testing.T, reply func(msg dnsmessage.Message, overTCP bool) [][]byte) *nameserver {
	t.Helper()
	pc, ln := bothPorts(t)
	s := &nameserver{addr: pc.LocalAddr().String()}
	answers := func(query []byte, overTCP bool) [][]byte {
		var msg dnsmessage.Message
		if err := msg.Unpack(query); err != nil || len(msg.Questions) != 1 {
			t.Errorf("a query that cannot be read: %v", err)
			return nil
		}
		q := msg.Questions[0]
		s.mu.Lock()
		s.seen = append(s.seen, typeName(q.Type)+" "+q.Name.String())
		s.mu.Unlock()
		msg.Response, msg.RecursionAvailable, msg.Additionals = true, true, nil
		return reply(msg, overTCP)
	}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			for _, a := range answers(buf[:n], false) {
				_, _ = pc.WriteTo(a, from)
			}
		}
	}()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			var size [2]byte
			_, _ = io.ReadFull(conn, size[:])
			query := make([]byte, binary.BigEndian.Uint16(size[:]))
			_, _ = io.ReadFull(conn, query)
			for _, a := range answers(query, true) {
				_, _ = conn.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(a))), a...))
			}
			_ = conn.Close()
		}
	}()
	return s
}

// bothPorts is one port of the loopback over UDP and over TCP. The system picks one
// that is free over UDP, and somebody else can have the other.
func bothPorts(t *testing.T) (stdnet.PacketConn, stdnet.Listener) {
	t.Helper()
	for range 20 {
		pc, err := stdnet.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		if ln, err := stdnet.Listen("tcp", pc.LocalAddr().String()); err == nil {
			t.Cleanup(func() { _ = pc.Close(); _ = ln.Close() })
			return pc, ln
		}
		_ = pc.Close()
	}
	t.Fatal("no port is free over both UDP and TCP")
	return nil, nil
}

func typeName(asked dnsmessage.Type) string {
	for name, code := range dnsCodes {
		if code == asked {
			return name
		}
	}
	return asked.String()
}

// packed is msg as it is sent.
func packed(t *testing.T, msg dnsmessage.Message) []byte {
	t.Helper()
	out, err := msg.Pack()
	if err != nil {
		t.Errorf("packing an answer: %v", err)
	}
	return out
}

func rr(name string, code dnsmessage.Type, body dnsmessage.ResourceBody) dnsmessage.Resource {
	return dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(name), Type: code,
		Class: dnsmessage.ClassINET, TTL: 300}, Body: body}
}

func aRecord(name string, last byte) dnsmessage.Resource {
	return rr(name, dnsmessage.TypeA, &dnsmessage.AResource{A: [4]byte{10, 9, 8, last}})
}

func alias(name, of string) dnsmessage.Resource {
	return rr(name, dnsmessage.TypeCNAME, &dnsmessage.CNAMEResource{CNAME: dnsmessage.MustNewName(of)})
}

// serveZone is a nameserver that knows these records, by the name they are under in
// lower case, and follows an alias it was not asked for as a resolver does. A name it
// has no entry for does not exist.
func serveZone(t *testing.T, zone map[string][]dnsmessage.Resource) *nameserver {
	return serveDNS(t, func(msg dnsmessage.Message, _ bool) [][]byte {
		q := msg.Questions[0]
		at := strings.ToLower(q.Name.String())
		for hops := 0; hops < 9; hops++ {
			held, exists := zone[at]
			if !exists {
				msg.RCode = dnsmessage.RCodeNameError
				break
			}
			next := ""
			for _, r := range held {
				if r.Header.Type == q.Type || r.Header.Type == dnsmessage.TypeCNAME {
					msg.Answers = append(msg.Answers, r)
				}
				if c, ok := r.Body.(*dnsmessage.CNAMEResource); ok && q.Type != dnsmessage.TypeCNAME {
					next = c.CNAME.String()
				}
			}
			if next == "" {
				break
			}
			at = next
		}
		return [][]byte{packed(t, msg)}
	})
}

// ask is `net dns` of name, of this server where one is given.
func ask(t *testing.T, s *nameserver, name, rtype string, more map[string]any) (view.View, *view.Error) {
	t.Helper()
	values := map[string]any{"name": name, "type": rtype, "timeout": "10s"}
	if s != nil {
		values["resolver"] = s.addr
	}
	for k, v := range more {
		values[k] = v
	}
	v, err := runDNS(t.Context(), req(values))
	if err != nil {
		return nil, view.AsError(err, "net.test")
	}
	return v, nil
}

// answerRows is each row of a table as one line.
func answerRows(t *testing.T, v view.View, verr *view.Error) []string {
	t.Helper()
	if verr != nil {
		t.Fatalf("%s: %s", verr.Code, verr.Message)
	}
	var out []string
	for _, row := range v.(view.Table).Rows {
		out = append(out, strings.Join(row, " "))
	}
	return out
}

// **A resolver that is named is the one that answers.** Go's resolver reads the hosts
// file before it dials anything, so a name overridden there came back with the
// override and the public resolver's name on it, to somebody asking whether the two
// differ. Every machine's hosts file has localhost in it.
func TestANamedResolverIsAskedAndNotTheHostsFile(t *testing.T) {
	s := serveZone(t, map[string][]dnsmessage.Resource{"localhost.": {aRecord("localhost.", 7)}})
	v, verr := ask(t, s, "localhost", "A", nil)
	if got := answerRows(t, v, verr); !slices.Equal(got, []string{"A 10.9.8.7 5m"}) {
		t.Errorf("localhost of a server that has it at 10.9.8.7: %q", got)
	}
	if got := s.asked(); !slices.Equal(got, []string{"A localhost."}) {
		t.Errorf("the server was asked %q", got)
	}
}

// What is asked is the name typed: no domain of a search list after it, no name
// refused that a zone can hold, and an address and an internationalised name under
// the names DNS has them by.
func TestTheNameAskedForIsTheOneTyped(t *testing.T) {
	umlaut := string(rune(0xfc))
	for _, tc := range []struct{ name, rtype, want, shown string }{
		{"absent", "MX", "MX absent.", ""},
		{"absent.t.test", "TXT", "TXT absent.t.test.", ""},
		{"absent.t.test.", "NS", "NS absent.t.test.", ""},
		{"*.t.test", "A", "A *.t.test.", ""},
		{"_s._tcp.T.test", "SRV", "SRV _s._tcp.T.test.", ""},
		{"m" + umlaut + "nchen.t.test", "A", "A xn--mnchen-3ya.t.test.", "xn--mnchen-3ya.t.test."},
		{"_dmarc.M" + umlaut + "nchen.t.test", "TXT", "TXT _dmarc.xn--mnchen-3ya.t.test.", "_dmarc.xn--mnchen-3ya.t.test."},
		{"192.0.2.1", "PTR", "PTR 1.2.0.192.in-addr.arpa.", "1.2.0.192.in-addr.arpa."},
		{"2001:db8::1", "AUTO", "PTR 1.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.8.b.d.0.1.0.0.2.ip6.arpa.",
			"1.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.8.b.d.0.1.0.0.2.ip6.arpa."},
		{"1.2.0.192.in-addr.arpa", "PTR", "PTR 1.2.0.192.in-addr.arpa.", ""},
		{".", "SOA", "SOA .", ""},
	} {
		s := serveDNS(t, func(msg dnsmessage.Message, _ bool) [][]byte {
			msg.Answers = []dnsmessage.Resource{rr(msg.Questions[0].Name.String(), msg.Questions[0].Type, anyBody(msg.Questions[0].Type))}
			return [][]byte{packed(t, msg)}
		})
		v, verr := ask(t, s, tc.name, tc.rtype, map[string]any{"detail": true})
		if verr != nil {
			t.Errorf("%s %s: %s: %s", tc.name, tc.rtype, verr.Code, verr.Message)
			continue
		}
		if got := s.asked(); !slices.Equal(got, []string{tc.want}) {
			t.Errorf("%s %s asked %q, want %q alone", tc.name, tc.rtype, got, tc.want)
		}
		if got := pair(v, "asked as"); got != tc.shown {
			t.Errorf("%s %s says it was asked as %q, want %q", tc.name, tc.rtype, got, tc.shown)
		}
	}
}

// anyBody is a record's body of this type.
func anyBody(code dnsmessage.Type) dnsmessage.ResourceBody {
	n := dnsmessage.MustNewName("x.test.")
	switch code {
	case dnsmessage.TypeA:
		return &dnsmessage.AResource{}
	case dnsmessage.TypeMX:
		return &dnsmessage.MXResource{MX: n}
	case dnsmessage.TypeTXT:
		return &dnsmessage.TXTResource{TXT: []string{"x"}}
	case dnsmessage.TypeNS:
		return &dnsmessage.NSResource{NS: n}
	case dnsmessage.TypeSRV:
		return &dnsmessage.SRVResource{Target: n}
	case dnsmessage.TypeSOA:
		return &dnsmessage.SOAResource{NS: n, MBox: n}
	}
	return &dnsmessage.PTRResource{PTR: n}
}

// pair is a value of the query section of a detail page, "" for one it does not have.
func pair(v view.View, key string) string {
	for _, p := range v.(view.Sections).Items[0].View.(view.KeyValue).Pairs {
		if p.Key == key {
			return p.Value
		}
	}
	return ""
}

// What no name holds is said to be none, and is not sent: the server would read what
// signs in with a URL pasted for a name, and "no records" was said of a name nobody
// had been asked about.
func TestWhatIsNoNameIsRefusedBeforeItIsSent(t *testing.T) {
	s := serveZone(t, nil)
	for name, bad := range map[string]string{
		"a URL": "https://ana@git.test/x", "an empty label": "a..test", "a dot in front": ".test", "a blank inside": "a b.test",
		"a long label": strings.Repeat("a", 64) + ".test", "a long name": strings.Repeat("a.", 127) + "a",
		"a character that reorders text": "a" + string(rune(0x202e)) + "b.test",
		"a slash of another script":      "a" + string(rune(0xff0f)) + "b.test",
	} {
		_, verr := ask(t, s, bad, "A", nil)
		if verr == nil || verr.Code != "net.dns.badname" || verr.Input != "name" || !strings.Contains(verr.Hint, "xn--") {
			t.Errorf("%s: %+v, want net.dns.badname with its hint", name, verr)
		}
	}
	// Four labels of digits are a name to DNS, and one that is never there.
	if _, verr := ask(t, s, "192.0.2.1", "MX", nil); verr == nil || verr.Code != "net.dns.badtype" || verr.Input != "type" ||
		!strings.Contains(verr.Hint, "PTR") {
		t.Errorf("the MX of an address: %+v, want net.dns.badtype", verr)
	}
	if got := s.asked(); len(got) != 0 {
		t.Errorf("the server was asked %q", got)
	}
}

// An alias's record is the name in it. Go's resolver gives the end of the chain it
// leads to, or its first step, by which of three answers came first, so a name whose
// CDN chains two aliases pointed at one or the other from a run to the next.
func TestACNAMEIsTheRecordOfTheNameAsked(t *testing.T) {
	s := serveZone(t, map[string][]dnsmessage.Resource{
		"www.test.": {alias("www.test.", "a.test.")}, "a.test.": {alias("a.test.", "b.test.")}, "b.test.": {aRecord("b.test.", 1)},
	})
	for range 5 {
		v, verr := ask(t, s, "WWW.test", "CNAME", nil)
		if got := answerRows(t, v, verr); !slices.Equal(got, []string{"CNAME a.test. 5m"}) {
			t.Fatalf("the CNAME of www.test: %q", got)
		}
	}
	if got := s.asked(); !slices.Equal(got, []string{"CNAME WWW.test."}) {
		t.Errorf("the server was asked %q", got)
	}
	// The address behind it is what the A record is asked for.
	v, verr := ask(t, s, "www.test", "auto", nil)
	if got := answerRows(t, v, verr); !slices.Equal(got, []string{"A 10.9.8.1 5m", "CNAME a.test. 5m"}) {
		t.Errorf("the address of www.test: %q", got)
	}
}

// What the system's resolver gives for an alias is some name of its chain, and is
// not called the record of the one asked about. A name with none has no such row.
func TestTheSystemsResolverSaysWhatANameIsAnAliasOf(t *testing.T) {
	s := serveZone(t, map[string][]dnsmessage.Resource{
		"www.test.": {alias("www.test.", "a.test.")}, "a.test.": {alias("a.test.", "b.test.")}, "b.test.": {aRecord("b.test.", 1)},
	})
	r := &stdnet.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (stdnet.Conn, error) {
		return (&stdnet.Dialer{}).DialContext(ctx, network, s.addr)
	}}
	for name, want := range map[string][]string{"www.test.": {"alias of a.test.", "alias of b.test."}, "b.test.": {""}} {
		got := ""
		if err := lookup(t.Context(), r, "CNAME", name, func(rtype, value string) { got += rtype + " " + value }); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(want, got) {
			t.Errorf("%s: %q, want one of %q", name, got, want)
		}
	}
}

// **A server that did not find out has said nothing of the name**, whatever was asked
// for. Only an address was told so: for every other type the search list was tried
// next, and what came of that was "no MX records".
func TestAServerThatFailsIsNotNoRecords(t *testing.T) {
	for code, said := range map[dnsmessage.RCode]string{
		dnsmessage.RCodeServerFailure: "SERVFAIL", dnsmessage.RCodeRefused: "REFUSED",
		dnsmessage.RCodeNotImplemented: "NOTIMP", dnsmessage.RCodeFormatError: "FORMERR", 9: "error 9",
	} {
		s := serveDNS(t, func(msg dnsmessage.Message, _ bool) [][]byte {
			msg.RCode = code
			return [][]byte{packed(t, msg)}
		})
		for _, rtype := range append([]string{"auto"}, dnsTypes...) {
			_, verr := ask(t, s, "sf.test", rtype, nil)
			if verr == nil || verr.Code != "net.dns.failed" || !strings.Contains(verr.Message, said) || !strings.Contains(verr.Message, s.addr) {
				t.Errorf("%s of a server that says %s: %+v", rtype, said, verr)
			}
		}
	}
	// A server that holds zones and looks nothing up names other servers instead.
	s := serveDNS(t, func(msg dnsmessage.Message, _ bool) [][]byte {
		msg.RecursionAvailable = false
		msg.Authorities = []dnsmessage.Resource{rr("test.", dnsmessage.TypeNS, &dnsmessage.NSResource{NS: dnsmessage.MustNewName("ns.test.")})}
		return [][]byte{packed(t, msg)}
	})
	if _, verr := ask(t, s, "elsewhere.test", "A", nil); verr == nil || verr.Code != "net.dns.failed" {
		t.Errorf("a server that names other servers: %+v, want net.dns.failed", verr)
	}
}

// Several types are asked for in turn, and the last one's answer was the one read: a
// name whose addresses could not be looked up had no records when its CNAME was a miss.
func TestOneTypeThatFailedLeavesTheRecordsUnknown(t *testing.T) {
	s := serveDNS(t, func(msg dnsmessage.Message, _ bool) [][]byte {
		if msg.Questions[0].Type == dnsmessage.TypeA {
			msg.RCode = dnsmessage.RCodeServerFailure
		}
		return [][]byte{packed(t, msg)}
	})
	_, verr := ask(t, s, "half.test", "auto", nil)
	if verr == nil || verr.Code != "net.dns.failed" || !strings.Contains(verr.Message, "SERVFAIL") {
		t.Errorf("A failed, AAAA and CNAME missed: %+v, want net.dns.failed", verr)
	}

	// Beside a type that has records it is a row of its own, as wide as theirs.
	s = serveDNS(t, func(msg dnsmessage.Message, _ bool) [][]byte {
		switch q := msg.Questions[0]; q.Type {
		case dnsmessage.TypeA:
			msg.Answers = []dnsmessage.Resource{aRecord(q.Name.String(), 1)}
		case dnsmessage.TypeAAAA:
			msg.RCode = dnsmessage.RCodeServerFailure
		}
		return [][]byte{packed(t, msg)}
	})
	v, verr := ask(t, s, "half.test", "auto", nil)
	if got := answerRows(t, v, verr); len(got) != 2 || got[0] != "A 10.9.8.1 5m" || !strings.Contains(got[1], "SERVFAIL") {
		t.Errorf("A has a record and AAAA failed: %q", got)
	} else if table := v.(view.Table); len(table.Rows[1]) != len(table.Columns) {
		t.Errorf("a row of %d cells under %d columns", len(table.Rows[1]), len(table.Columns))
	}
}

// There is no such name, and the name has no such record: two answers, a code each,
// and neither is the other's sentence.
func TestANameThatIsNotThereAndOneWithoutTheRecordAreToldApart(t *testing.T) {
	s := serveZone(t, map[string][]dnsmessage.Resource{
		"here.test.": {aRecord("here.test.", 1)}, "dangling.test.": {alias("dangling.test.", "gone.test.")},
		"www.test.": {alias("www.test.", "here.test.")},
	})
	for _, tc := range []struct{ name, rtype, code, says string }{
		{"gone.test", "MX", "net.dns.nxdomain", "gone.test does not exist, says " + s.addr},
		{"gone.test", "auto", "net.dns.nxdomain", "gone.test does not exist, says " + s.addr},
		{"192.0.2.1", "auto", "net.dns.norecords", "192.0.2.1 has no PTR record, says " + s.addr},
		{"here.test", "MX", "net.dns.norecords", "here.test exists and has no MX records, says " + s.addr},
		{"here.test", "SOA", "net.dns.norecords", "here.test exists and has no SOA records, says " + s.addr},
		{"dangling.test", "A", "net.dns.norecords", "dangling.test is an alias of gone.test., which does not exist"},
		{"www.test", "MX", "net.dns.norecords", "www.test is an alias of here.test., and " + s.addr + " gives no MX records for that"},
	} {
		_, verr := ask(t, s, tc.name, tc.rtype, nil)
		if verr == nil || verr.Code != tc.code || verr.Message != tc.says || verr.Hint == "" {
			t.Errorf("%s %s: %+v, want %s: %s", tc.name, tc.rtype, verr, tc.code, tc.says)
		}
	}
	// An agent's tool has no resolver to name.
	_, err := runDNS(t.Context(), req(map[string]any{"name": "gone.test", "type": "A", "resolver": s.addr, "timeout": "10s"}).
		WithSurface(plugin.SurfaceMCP))
	if verr := view.AsError(err, "net.test"); verr.Code != "net.dns.nxdomain" || !strings.Contains(verr.Hint, "ask the operator") {
		t.Errorf("an agent reads %s, hint %q", verr.Code, verr.Hint)
	}
}

// Every type as a zone file writes it, and how long it may be kept for in a column of
// its own, in seconds to a program.
func TestEachRecordIsWrittenAsAZoneFileWritesItWithItsTTL(t *testing.T) {
	n := dnsmessage.MustNewName
	s := serveZone(t, map[string][]dnsmessage.Resource{"z.test.": {
		aRecord("z.test.", 1),
		rr("z.test.", dnsmessage.TypeAAAA, &dnsmessage.AAAAResource{AAAA: [16]byte{10: 0xff, 0xff, 1, 2, 3, 4}}),
		rr("z.test.", dnsmessage.TypeMX, &dnsmessage.MXResource{Pref: 10, MX: n("mx.test.")}),
		rr("z.test.", dnsmessage.TypeNS, &dnsmessage.NSResource{NS: n("ns_1.test.")}),
		rr("z.test.", dnsmessage.TypeTXT, &dnsmessage.TXTResource{TXT: []string{"v=spf1 ", "-all"}}),
		rr("z.test.", dnsmessage.TypeSRV, &dnsmessage.SRVResource{Priority: 1, Weight: 5, Port: 81, Target: n("p.test.")}),
		rr("z.test.", dnsmessage.TypeSOA, &dnsmessage.SOAResource{NS: n("ns.test."), MBox: n("admin.test."), Serial: 7, Refresh: 1, Retry: 2, Expire: 3, MinTTL: 4}),
		rr("z.test.", typeCAA, &dnsmessage.UnknownResource{Type: typeCAA, Data: []byte("\x80\x05issueca.test; a=\"b\"")}),
	}})
	for rtype, want := range map[string]string{
		"A": "10.9.8.1", "AAAA": "::ffff:1.2.3.4", "MX": "10 mx.test.", "NS": "ns_1.test.", "TXT": "v=spf1 -all",
		"SRV": "1 5 81 p.test.", "SOA": "ns.test. admin.test. 7 1 2 3 4", "CAA": `128 issue "ca.test; a=\"b\""`,
	} {
		v, verr := ask(t, s, "z.test", rtype, nil)
		if got := answerRows(t, v, verr); !slices.Equal(got, []string{rtype + " " + want + " 5m"}) {
			t.Errorf("%s: %q, want %q", rtype, got, want)
			continue
		}
		if table := v.(view.Table); table.Columns[2].Kind != view.KindDuration || table.Values[0][2] != "300" {
			t.Errorf("%s: the TTL is %+v, valued %q", rtype, table.Columns[2], table.Values[0])
		}
	}
}

// raw is a record as its bytes, for what dnsmessage has no way to write.
func raw(name string, code dnsmessage.Type, data string) dnsmessage.Resource {
	return rr(name, code, &dnsmessage.UnknownResource{Type: code, Data: []byte(data)})
}

// The mailbox of a zone is an address with its @ written as a dot, so jane.doe@z.test is
// the label "jane.doe" before the name z.test, and a service on a network is named in
// words. Go's own reader refuses both, and one such mailbox had the zone's whole SOA
// answered with "the server's answer cannot be read".
func TestADotInsideALabelIsWrittenAsAZoneFileWritesIt(t *testing.T) {
	const jane, times = "\x08jane.doe", "\x00\x00\x00\x07\x00\x00\x00\x01\x00\x00\x00\x02\x00\x00\x00\x03\xff\xff\xff\xff"
	// 0xc00c points at the question, which is z.test.
	const zone = "\xc0\x0c"
	s := serveZone(t, map[string][]dnsmessage.Resource{"z.test.": {
		raw("z.test.", dnsmessage.TypeSOA, "\x02ns"+zone+jane+zone+times),
		raw("z.test.", dnsmessage.TypePTR, "\x0bPrinter 2.0\x04_ipp\x04_tcp"+zone),
		raw("z.test.", dnsmessage.TypeMX, "\x00\x14"+jane+"\x00"),
		raw("z.test.", dnsmessage.TypeMX, "\x00\x05\x00"),
		raw("z.test.", dnsmessage.TypeSRV, "\x00\x02\x00\x01\x00\x50"+zone),
		raw("z.test.", dnsmessage.TypeSRV, "\x00\x01\x00\x02\x01\xbb"+jane+zone),
		raw("z.test.", dnsmessage.TypeNS, "\x03a\\.\x00"),
	}})
	for rtype, want := range map[string][]string{
		"SOA": {`SOA ns.z.test. jane\.doe.z.test. 7 1 2 3 4294967295 5m`},
		"PTR": {`PTR Printer\0322\.0._ipp._tcp.z.test. 5m`},
		"MX":  {`MX 5 . 5m`, `MX 20 jane\.doe. 5m`},
		"SRV": {`SRV 1 2 443 jane\.doe.z.test. 5m`, `SRV 2 1 80 z.test. 5m`},
		"NS":  {`NS a\\\.. 5m`},
	} {
		v, verr := ask(t, s, "z.test", rtype, nil)
		if got := answerRows(t, v, verr); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", rtype, got, want)
		}
	}
}

// What a server says a name is, is followed no further than a name goes.
func TestANameThatEndsNowhereCannotBeRead(t *testing.T) {
	long := strings.Repeat("\x3f"+strings.Repeat("a", 63), 4)
	for what, data := range map[string]string{
		"nothing":                     "",
		"a label without its end":     "\x05ab",
		"no root at the end":          "\x02ab",
		"half a pointer":              "\x02ab\xc0",
		"a pointer to itself":         "\xc0\x24",
		"a pointer past the end":      "\xff\xff",
		"a kind of label nobody uses": "\x41" + strings.Repeat("a", 65) + "\x00",
		"more than a name can hold":   long + "\x00",
		"bytes after it":              "\x02ab\x00\x00",
	} {
		s := serveZone(t, map[string][]dnsmessage.Resource{"z.test.": {raw("z.test.", dnsmessage.TypeNS, data)}})
		if v, verr := ask(t, s, "z.test", "NS", nil); verr == nil || verr.Code != "net.dns.failed" || !strings.Contains(verr.Message, "cannot be read") {
			t.Errorf("%s: %+v, %+v, want an answer that cannot be read", what, v, verr)
		}
	}
}

// Mail goes to the lowest preference first, and that is the order they are read in,
// whichever a server sends first. Records of no rank stay as they were sent.
func TestMailExchangersComeInTheOrderTheyAreTried(t *testing.T) {
	mx := func(pref uint16, host string) dnsmessage.Resource {
		return rr("z.test.", dnsmessage.TypeMX, &dnsmessage.MXResource{Pref: pref, MX: dnsmessage.MustNewName(host)})
	}
	s := serveZone(t, map[string][]dnsmessage.Resource{"z.test.": {mx(20, "c."), mx(5, "b."), mx(5, "a."), aRecord("z.test.", 9), aRecord("z.test.", 1)}})
	v, verr := ask(t, s, "z.test", "MX", nil)
	if got := answerRows(t, v, verr); !slices.Equal(got, []string{"MX 5 b. 5m", "MX 5 a. 5m", "MX 20 c. 5m"}) {
		t.Errorf("the mail exchangers: %q", got)
	}
	v, verr = ask(t, s, "z.test", "A", nil)
	if got := answerRows(t, v, verr); !slices.Equal(got, []string{"A 10.9.8.9 5m", "A 10.9.8.1 5m"}) {
		t.Errorf("the addresses: %q", got)
	}
}

// SOA and CAA are not among what the system's resolver can be asked for, and to a
// question for the CNAME it gives another record of the chain, so the first
// nameserver this machine has is asked instead, and the page says which one that is.
func TestSOAWithoutAResolverIsAskedOfThisMachinesNameserver(t *testing.T) {
	s := serveZone(t, map[string][]dnsmessage.Resource{
		"z.test.":     {rr("z.test.", dnsmessage.TypeSOA, anyBody(dnsmessage.TypeSOA))},
		"www.z.test.": {alias("www.z.test.", "a.z.test.")}, "a.z.test.": {alias("a.z.test.", "z.test.")},
	})
	old := resolvConf
	t.Cleanup(func() { resolvConf = old })
	resolvConf = filepath.Join(t.TempDir(), "resolv.conf")
	holds := func(conf string) {
		if err := os.WriteFile(resolvConf, []byte(conf), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	holds("search home\nnameserver " + s.addr + "\nnameserver 192.0.2.1\n")
	v, verr := ask(t, nil, "z.test", "SOA", map[string]any{"detail": true})
	if verr != nil || pair(v, "resolver") != s.addr+", this machine's first nameserver" || pair(v, "records") != "1" {
		t.Errorf("the SOA of z.test: %+v, %v", v, verr)
	}
	if got := s.asked(); !slices.Equal(got, []string{"SOA z.test."}) {
		t.Errorf("the nameserver was asked %q", got)
	}
	v, verr = ask(t, nil, "www.z.test", "CNAME", nil)
	if got := answerRows(t, v, verr); !slices.Equal(got, []string{"CNAME a.z.test. 5m"}) {
		t.Errorf("the CNAME of www.z.test: %q", got)
	}
	// Every other type is the system's resolver's to answer, and so is auto, which must
	// not tell a nameserver of a name only the hosts file or a VPN has.
	for _, rtype := range []string{"A", "AUTO"} {
		if server, label, verr := serverFor(plugin.SurfaceCLI, "", rtype); server != "" || label != "system" || verr != nil {
			t.Errorf("%s is asked of %q, %q, %v", rtype, server, label, verr)
		}
	}
	holds("search home\n")
	for _, conf := range []string{resolvConf, filepath.Join(t.TempDir(), "none")} {
		resolvConf = conf
		_, verr := ask(t, nil, "z.test", "CAA", nil)
		if verr == nil || verr.Code != "net.dns.noserver" || verr.Input != "resolver" || !strings.Contains(verr.Message, conf) {
			t.Errorf("no nameserver in %s: %+v, want net.dns.noserver", conf, verr)
		}
	}
	if _, _, verr := serverFor(plugin.SurfaceMCP, "", "CAA"); verr == nil || verr.Input != "" || !strings.Contains(verr.Hint, "the operator's") {
		t.Errorf("an agent is told %+v", verr)
	}
}

// A name with no record of the type is there, and so is an alias of one that is not.
// Whoever asks is told apart what a server says from there being none that said it.
func TestOnlyTheServerSaysThatThereIsNoSuchName(t *testing.T) {
	s := serveZone(t, map[string][]dnsmessage.Resource{
		"bare.test.": {aRecord("bare.test.", 1)}, "dangling.test.": {alias("dangling.test.", "gone.test.")},
	})
	old := resolvConf
	t.Cleanup(func() { resolvConf = old })
	resolvConf = filepath.Join(t.TempDir(), "resolv.conf")
	if _, err := NoSuchName(t.Context(), "gone.test"); err == nil || !strings.Contains(err.Error(), resolvConf) {
		t.Errorf("no nameserver to ask: %v", err)
	}
	if err := os.WriteFile(resolvConf, []byte("nameserver "+s.addr+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"bare.test": false, "dangling.test": false, "gone.test": true} {
		if gone, err := NoSuchName(t.Context(), name); gone != want || err != nil {
			t.Errorf("%s: gone is %v, %v, want %v", name, gone, err, want)
		}
	}
	refuses := serveDNS(t, func(msg dnsmessage.Message, _ bool) [][]byte {
		msg.RCode = dnsmessage.RCodeRefused
		return [][]byte{packed(t, msg)}
	})
	if err := os.WriteFile(resolvConf, []byte("nameserver "+refuses.addr+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if gone, err := NoSuchName(t.Context(), "gone.test"); gone || err == nil || !strings.Contains(err.Error(), refuses.addr) {
		t.Errorf("a server that refuses: gone is %v, %v", gone, err)
	}
}

// An answer that does not fit in a datagram is flagged as cut and has none of its
// records, or some of them, and is asked for again over TCP.
func TestAnAnswerThatWasCutIsAskedForOverTCP(t *testing.T) {
	const many = 300
	serve := func(broken string) *nameserver {
		return serveDNS(t, func(msg dnsmessage.Message, overTCP bool) [][]byte {
			if overTCP && broken == "nothing" {
				return nil
			}
			name := msg.Questions[0].Name.String()
			msg.Truncated = !overTCP || broken == "cut again"
			msg.Answers = []dnsmessage.Resource{aRecord(name, 0)}
			for i := 1; overTCP && i < many; i++ {
				msg.Answers = append(msg.Answers, aRecord(name, byte(i)))
			}
			if overTCP && broken == "another question" {
				msg.ID++
			}
			return [][]byte{packed(t, msg)}
		})
	}
	v, verr := ask(t, serve(""), "many.test", "A", nil)
	if got := answerRows(t, v, verr); len(got) != many {
		t.Errorf("%d records, want the %d the server has", len(got), many)
	}
	for how, said := range map[string]string{"cut again": "cut short", "nothing": "hung up", "another question": "not asked"} {
		if _, verr := ask(t, serve(how), "many.test", "A", nil); verr == nil || verr.Code != "net.dns.failed" || !strings.Contains(verr.Message, said) {
			t.Errorf("%s over TCP: %+v, want it to say %q", how, verr, said)
		}
	}
}

// Whatever reaches the port is read, and only what repeats the number and the
// question is believed. A server that sends nothing else is not read for as long as
// the caller would wait.
func TestAnAnswerToAnotherQuestionIsNotBelieved(t *testing.T) {
	wrong := func(msg dnsmessage.Message) [][]byte {
		msg.Answers = []dnsmessage.Resource{aRecord(msg.Questions[0].Name.String(), 66)}
		number, query, name, code := msg, msg, msg, msg
		number.ID++
		query.Response = false
		name.Questions = []dnsmessage.Question{{Name: dnsmessage.MustNewName("other.test."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}}
		code.Questions = []dnsmessage.Question{{Name: msg.Questions[0].Name, Type: dnsmessage.TypeAAAA, Class: dnsmessage.ClassINET}}
		none := msg
		none.Questions = nil
		return [][]byte{packed(t, number), packed(t, query), packed(t, name), packed(t, code), packed(t, none), []byte("not DNS"), {}}
	}
	s := serveDNS(t, func(msg dnsmessage.Message, _ bool) [][]byte {
		strays := wrong(msg)
		msg.Answers = []dnsmessage.Resource{aRecord(msg.Questions[0].Name.String(), 1), aRecord("other.test.", 67)}
		return append(strays, packed(t, msg))
	})
	v, verr := ask(t, s, "z.test", "A", nil)
	if got := answerRows(t, v, verr); !slices.Equal(got, []string{"A 10.9.8.1 5m"}) {
		t.Errorf("the answer after seven that are not: %q", got)
	}

	flood := serveDNS(t, func(msg dnsmessage.Message, _ bool) [][]byte {
		return slices.Repeat(wrong(msg), dnsStrays)
	})
	if _, verr := ask(t, flood, "z.test", "A", nil); verr == nil || verr.Code != "net.dns.failed" || !strings.Contains(verr.Message, "not asked") {
		t.Errorf("a server that answers other questions: %+v, want it to say so before the timeout", verr)
	}
}

// A datagram that was lost is sent again, and is not a server that does not answer.
func TestAQuestionThatWasLostIsSentAgain(t *testing.T) {
	lost := false
	s := serveDNS(t, func(msg dnsmessage.Message, _ bool) [][]byte {
		if !lost {
			lost = true
			return nil
		}
		msg.Answers = []dnsmessage.Resource{aRecord(msg.Questions[0].Name.String(), 1)}
		return [][]byte{packed(t, msg)}
	})
	v, verr := ask(t, s, "z.test", "A", nil)
	if got := answerRows(t, v, verr); len(got) != 1 {
		t.Errorf("the answer to the second one: %q", got)
	}
}

// The timeout ends a wait over TCP as it does one over UDP, a message half sent among
// them, and so does the caller leaving.
func TestAnAnswerThatStopsComingEndsWithTheTimeout(t *testing.T) {
	pc, ln := bothPorts(t)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			_, _ = conn.Write([]byte{0xff, 0xff, 1, 2, 3})
		}
	}()
	go func() {
		buf := make([]byte, 4096)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			var msg dnsmessage.Message
			if msg.Unpack(buf[:n]) != nil {
				continue
			}
			msg.Response, msg.Truncated, msg.Additionals = true, true, nil
			_, _ = pc.WriteTo(packed(t, msg), from)
		}
	}()
	s := &nameserver{addr: ln.Addr().String()}
	_, verr := ask(t, s, "slow.test", "A", map[string]any{"timeout": "300ms"})
	if verr == nil || verr.Code != "net.dns.failed" {
		t.Fatalf("a message that never ends: %+v, want net.dns.failed", verr)
	}
	noanswertest.Told(t, verr.Message, "resolving A slow.test: no answer from the resolver within 300ms")

	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, cancel)
	_, err := runDNS(ctx, req(map[string]any{"name": "slow.test", "type": "A", "resolver": s.addr, "timeout": "30s"}))
	if err == nil || !strings.Contains(err.Error(), context.Canceled.Error()) {
		t.Errorf("a call that was cancelled: %v", err)
	}
}

// What a server sends is anybody's, and is read as that: aliases that go round, a
// record shorter than it says it is, and names holding what a terminal acts on.
func TestAnAnswerMadeToHarmIsReadAsText(t *testing.T) {
	s := serveDNS(t, func(msg dnsmessage.Message, _ bool) [][]byte {
		switch q := msg.Questions[0]; q.Name.String() {
		case "ring.test.":
			msg.Answers = []dnsmessage.Resource{alias("ring.test.", "a.test."), alias("a.test.", "ring.test.")}
		case "short.test.":
			msg.Answers = []dnsmessage.Resource{rr("short.test.", typeCAA, &dnsmessage.UnknownResource{Type: typeCAA, Data: []byte("\x00\xffissue")})}
		case "missing.test.":
			msg.Answers = []dnsmessage.Resource{aRecord("missing.test.", 1), aRecord("missing.test.", 2)}
			out := packed(t, msg)
			return [][]byte{out[:len(out)-3]}
		default:
			msg.Answers = []dnsmessage.Resource{alias(q.Name.String(), "a\x1b[31m \\\u202eb.test.")}
		}
		return [][]byte{packed(t, msg)}
	})
	if _, verr := ask(t, s, "ring.test", "A", nil); verr == nil || verr.Code != "net.dns.norecords" {
		t.Errorf("aliases that go round: %+v", verr)
	}
	for name, rtype := range map[string]string{"short.test": "CAA", "missing.test": "A"} {
		if _, verr := ask(t, s, name, rtype, nil); verr == nil || verr.Code != "net.dns.failed" || !strings.Contains(verr.Message, "cannot be read") {
			t.Errorf("%s: %+v, want an answer that cannot be read", name, verr)
		}
	}
	const clean = `a\027[31m\032\\\226\128\174b.test.`
	v, verr := ask(t, s, "z.test", "CNAME", nil)
	if got := answerRows(t, v, verr); !slices.Equal(got, []string{"CNAME " + clean + " 5m"}) {
		t.Errorf("a name holding an escape: %q", got)
	}
	if _, verr := ask(t, s, "z.test", "A", nil); verr == nil || !strings.Contains(verr.Message, clean) {
		t.Errorf("an alias holding an escape: %+v", verr)
	}
}

// Whatever the bytes are, reading them ends, and what comes out of them is text: a TXT
// record's is the one value handed on as it came, for the renderer to clean.
func FuzzADNSAnswer(f *testing.F) {
	name := dnsmessage.MustNewName("z.test.")
	for code := range map[dnsmessage.Type]bool{dnsmessage.TypeA: true, dnsmessage.TypeMX: true, dnsmessage.TypeSOA: true, typeCAA: true} {
		body := anyBody(code)
		if code == typeCAA {
			body = &dnsmessage.UnknownResource{Type: typeCAA, Data: []byte("\x00\x05issueca.test")}
		}
		msg := dnsmessage.Message{Header: dnsmessage.Header{ID: 1, Response: true, RecursionAvailable: true},
			Questions: []dnsmessage.Question{{Name: name, Type: code, Class: dnsmessage.ClassINET}},
			Answers:   []dnsmessage.Resource{alias("z.test.", "a.test."), rr("a.test.", code, body)}}
		seed, err := msg.Pack()
		if err != nil {
			f.Fatal(err)
		}
		f.Add(seed, uint16(code))
	}
	f.Fuzz(func(t *testing.T, msg []byte, code uint16) {
		sameAsDnsmessage(t, msg)
		ex := dnsExchange{id: 1, question: dnsmessage.Question{Name: name, Type: dnsmessage.Type(code), Class: dnsmessage.ClassINET}}
		got, err := ex.read(msg)
		if err != nil && (len(got.records) > 0 || got.alias != "") {
			t.Errorf("a failure with an answer beside it: %+v, %v", got, err)
		}
		for _, r := range got.records {
			if ex.question.Type != dnsmessage.TypeTXT && textclean.Terminal(r.value) != r.value {
				t.Errorf("a value a terminal acts on: %q", r.value)
			}
		}
		if textclean.Terminal(got.alias) != got.alias {
			t.Errorf("a name a terminal acts on: %q", got.alias)
		}
	})
}

// sameAsDnsmessage compares what is made of each record with a name in it with what
// dnsmessage reads there, for every one that it reads.
func sameAsDnsmessage(t *testing.T, msg []byte) {
	t.Helper()
	var p dnsmessage.Parser
	if _, err := p.Start(msg); err != nil || p.SkipAllQuestions() != nil {
		return
	}
	for {
		theirs := p
		rh, err := p.AnswerHeader()
		if err != nil {
			return
		}
		data, err := p.UnknownResource()
		if err != nil {
			return
		}
		r, err := theirs.Answer()
		if err != nil {
			continue
		}
		want := ""
		switch r := r.Body.(type) {
		case *dnsmessage.CNAMEResource:
			want = nameText(r.CNAME)
		case *dnsmessage.NSResource:
			want = nameText(r.NS)
		case *dnsmessage.PTRResource:
			want = nameText(r.PTR)
		case *dnsmessage.MXResource:
			want = fmt.Sprintf("%d %s", r.Pref, nameText(r.MX))
		case *dnsmessage.SRVResource:
			want = fmt.Sprintf("%d %d %d %s", r.Priority, r.Weight, r.Port, nameText(r.Target))
		case *dnsmessage.SOAResource:
			want = fmt.Sprintf("%s %s %d %d %d %d %d", nameText(r.NS), nameText(r.MBox), r.Serial, r.Refresh, r.Retry, r.Expire, r.MinTTL)
		default:
			continue
		}
		// dnsmessage reads past the end of a record into the next, and passes over what a
		// record has after its last field. Neither is a record a server means to send.
		if got, _, ok := namedValue(msg, data.Data, rh.Type); ok && got != want {
			t.Errorf("%v is %q, and dnsmessage reads %q", rh.Type, got, want)
		}
	}
}
