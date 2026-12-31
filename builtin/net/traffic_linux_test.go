package net

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"strings"
	"syscall"
	"testing"

	psnet "github.com/shirou/gopsutil/v4/net"
	"golang.org/x/sys/unix"
)

// The two offsets into tcp_info are the kernel's, and a test of made-up messages would hold to a
// wrong one as well: a connection of this test's own, which says so many bytes each way, is
// what the kernel is asked about.
func TestTheKernelCountsAConnectionOfOurOwn(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	client, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	server, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	for _, c := range []struct {
		from, to net.Conn
		n        int
	}{{client, server, 1234}, {server, client, 77}} {
		if _, err := c.from.Write(make([]byte, c.n)); err != nil {
			t.Fatal(err)
		}
		if _, err := c.to.Read(make([]byte, 4096)); err != nil {
			t.Fatal(err)
		}
	}

	talks, err := tcpTalks()
	if err != nil {
		t.Fatal(err)
	}
	found, waits := talk{}, false
	for _, k := range talks {
		if k.local.String() == client.LocalAddr().String() {
			found = k
		}
		waits = waits || k.state == "Listen" && k.local.String() == ln.Addr().String()
	}
	// What was sent is counted once the other side has said that it came, which its answer does,
	// and the kernel has the opening of a connection for one byte.
	if !found.counted || found.in != 77 || found.out != 1234+1 || found.state != "Established" || found.peer.String() != ln.Addr().String() {
		t.Errorf("the kernel says %+v of a connection that sent 1234 bytes and received 77", found)
	}
	if !waits {
		t.Error("the port that waits for a connection is not among the sockets")
	}
}

func TestWhatStaysInsideAMachineIsNoTraffic(t *testing.T) {
	own, peer := netip.MustParseAddrPort("192.0.2.10:8080"), netip.MustParseAddrPort("198.51.100.7:443")
	k := func(state string, local, peer netip.AddrPort) talk {
		return talk{proto: "tcp", state: state, local: local, peer: peer, account: "somebody"}
	}
	from := netip.MustParseAddrPort("192.0.2.10:51000")
	mine, theirs := k("Established", from, peer), k("Established", netip.MustParseAddrPort("192.0.2.10:51001"), peer)
	out, listens := placed([]talk{
		k("Listen", own, netip.MustParseAddrPort("0.0.0.0:0")),
		k("Established", from, own),
		k("Established", netip.MustParseAddrPort("127.0.0.1:51000"), netip.MustParseAddrPort("127.0.0.1:8080")),
		mine, theirs,
	}, map[string]int32{ends(mine): 42}, map[netip.Addr]string{own.Addr(): "eth0"})
	if len(out) != 2 || !listens["tcp/8080"] || len(listens) != 1 {
		t.Fatalf("got %+v, waiting at %v", out, listens)
	}
	if out[0].pid != 42 || out[0].account != "" || out[0].via != "eth0" {
		t.Errorf("a connection of a program that is known: %+v", out[0])
	}
	if out[1].pid != 0 || out[1].account != "somebody" {
		t.Errorf("a connection of another account's: %+v", out[1])
	}
}

func TestAUDPSocketWithAPeerIsATalkNobodyCounts(t *testing.T) {
	old := socketTable
	t.Cleanup(func() { socketTable = old })
	peer := psnet.Addr{IP: "198.51.100.7", Port: 53}
	talks, waits, server := udp("192.0.2.10", 40000), udp("0.0.0.0", 53), tcp("ESTABLISHED", "::ffff:192.0.2.10", 40001)
	talks.Raddr, talks.Uids, waits.Raddr, server.Raddr = peer, []int32{4_000_000}, psnet.Addr{IP: "0.0.0.0"}, peer
	socketTable = func(context.Context, string) ([]psnet.ConnectionStat, error) {
		return []psnet.ConnectionStat{talks, waits, server}, nil
	}
	pids, out, err := socketOwners(t.Context())
	if err != nil || len(out) != 1 {
		t.Fatalf("got %+v, %v", out, err)
	}
	if out[0].proto != "udp" || out[0].counted || out[0].account != "account 4000000" || out[0].peer.String() != "198.51.100.7:53" {
		t.Errorf("got %+v", out[0])
	}
	if pids["tcp 192.0.2.10:40001 198.51.100.7:53"] != 42 || len(pids) != 2 {
		t.Errorf("the pids are %v", pids)
	}
}

func TestARefusalOfTheKernelSaysWhatIsMissing(t *testing.T) {
	refused := func(errno syscall.Errno) string {
		return diagRefusal(binary.NativeEndian.AppendUint32(nil, uint32(-int32(errno)))).Error() //nolint:gosec // as the kernel writes it
	}
	if got := refused(unix.ENOENT); !strings.Contains(got, "tcp_diag") {
		t.Errorf("got %q", got)
	}
	if got := refused(unix.EPERM); !strings.Contains(got, "not permitted") {
		t.Errorf("got %q", got)
	}
	if got := diagRefusal(nil).Error(); got == "" {
		t.Error("nothing is said")
	}
}
