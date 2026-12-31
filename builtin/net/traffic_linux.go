package net

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	stdnet "net"
	"net/netip"
	"os/user"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// readTrafficHere asks the kernel for its TCP sockets twice (sock_diag, which is what ss reads),
// and once for whose they are and for the UDP sockets with a peer, which come from /proc.
func readTrafficHere(ctx context.Context, every time.Duration) (before, after reading, err error) {
	if before.talks, err = tcpTalks(); err != nil {
		return before, after, err
	}
	select {
	case <-ctx.Done():
		return before, after, ctx.Err()
	case <-time.After(every):
	}
	now, err := tcpTalks()
	if err != nil {
		return before, after, err
	}
	pids, udp, err := socketOwners(ctx)
	if err != nil {
		return before, after, err
	}
	at := interfacesByAddress()
	before.talks, _ = placed(before.talks, pids, at)
	after.talks, after.listens = placed(append(now, udp...), pids, at)
	return before, after, nil
}

// placed is talks with whose each is and the interface it goes through, by the pids of
// socketOwners and the addresses of this machine, without those that stay inside it, and the
// ports among them that wait for a connection.
func placed(talks []talk, pids map[string]int32, at map[netip.Addr]string) (out []talk, listens map[string]bool) {
	listens = map[string]bool{}
	for _, t := range talks {
		if t.state == "Listen" {
			listens[listensOn(t.proto, t.local.Port())] = true
			continue
		}
		// To an address of this machine is over the loopback, whatever the address.
		if _, own := at[t.peer.Addr()]; own || t.peer.Addr().IsLoopback() || !isPeer(t.peer) {
			continue
		}
		t.pid, t.via = pids[ends(t)], at[t.local.Addr().WithZone("")]
		if t.pid != 0 {
			t.account = ""
		}
		out = append(out, t)
	}
	return out, listens
}

// ends are what tells a connection from every other.
func ends(t talk) string { return t.proto + " " + t.local.String() + " " + t.peer.String() }

// socketOwners is the pid behind each socket the caller may look into, and the UDP sockets that
// have a peer, whose bytes nobody counts.
func socketOwners(ctx context.Context) (map[string]int32, []talk, error) {
	conns, err := socketTable(ctx, "inet")
	if err != nil {
		return nil, nil, fmt.Errorf("reading the socket table: %w", err)
	}
	pids := map[string]int32{}
	var udp []talk
	for _, c := range conns {
		if !hasPeer(c.Raddr) {
			continue
		}
		t := talk{proto: "tcp", pid: c.Pid}
		if c.Type == syscall.SOCK_DGRAM {
			t.proto = "udp"
		}
		local, errLocal := netip.ParseAddr(c.Laddr.IP)
		peer, errPeer := netip.ParseAddr(c.Raddr.IP)
		if errLocal != nil || errPeer != nil {
			continue
		}
		t.local = netip.AddrPortFrom(local.Unmap(), uint16(c.Laddr.Port)) //nolint:gosec // a port
		t.peer = netip.AddrPortFrom(peer.Unmap(), uint16(c.Raddr.Port))   //nolint:gosec // a port
		pids[ends(t)] = c.Pid
		if t.proto == "udp" {
			if len(c.Uids) > 0 {
				t.account = accountNamed(uint32(c.Uids[0])) //nolint:gosec // the number of an account
			}
			udp = append(udp, t)
		}
	}
	return pids, udp, nil
}

// interfacesByAddress is the interface that has each address of this machine.
func interfacesByAddress() map[netip.Addr]string {
	out := map[netip.Addr]string{}
	ifs, _ := stdnet.Interfaces() //nolint:errcheck // a column less
	for _, i := range ifs {
		addrs, _ := i.Addrs() //nolint:errcheck // as above
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				out[p.Addr().Unmap()] = i.Name
			}
		}
	}
	return out
}

func accountNamed(uid uint32) string {
	id := strconv.FormatUint(uint64(uid), 10)
	if u, err := user.LookupId(id); err == nil {
		return u.Username
	}
	return "account " + id
}

// tcpTalks dumps the TCP sockets of both families but the ones that are closed and wait out
// their time, which are nobody's any more.
func tcpTalks() ([]talk, error) {
	accounts := map[uint32]string{}
	var out []talk
	for _, family := range []byte{unix.AF_INET, unix.AF_INET6} {
		if err := diagDump(family, func(msg []byte) {
			t, uid, ok := diagTalk(msg)
			if !ok {
				return
			}
			if accounts[uid] == "" {
				accounts[uid] = accountNamed(uid)
			}
			t.account = accounts[uid]
			out = append(out, t)
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// diagDump asks the kernel for the TCP sockets of a family with their tcp_info, and hands over
// the message of each.
func diagDump(family byte, each func(msg []byte)) error {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, unix.NETLINK_SOCK_DIAG)
	if err != nil {
		return fmt.Errorf("asking the kernel for its sockets: %w", err)
	}
	defer func() { _ = unix.Close(fd) }()
	// The kernel answers at once or not at all.
	if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Sec: 5}); err != nil {
		return fmt.Errorf("asking the kernel for its sockets: %w", err)
	}

	const request = unix.SizeofNlMsghdr + 56
	const timeWait, closed = 6, 7
	req := make([]byte, request)
	binary.NativeEndian.PutUint32(req, request)
	binary.NativeEndian.PutUint16(req[4:], unix.SOCK_DIAG_BY_FAMILY)
	binary.NativeEndian.PutUint16(req[6:], unix.NLM_F_REQUEST|unix.NLM_F_DUMP)
	body := req[unix.SizeofNlMsghdr:]
	body[0], body[1], body[2] = family, unix.IPPROTO_TCP, 1<<(diagInfo-1)
	binary.NativeEndian.PutUint32(body[4:], 0xfff&^(1<<timeWait|1<<closed))
	if err := unix.Sendto(fd, req, 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return fmt.Errorf("asking the kernel for its sockets: %w", err)
	}

	buf := make([]byte, 64<<10)
	for {
		n, _, err := unix.Recvfrom(fd, buf, 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return fmt.Errorf("reading the kernel's sockets: %w", err)
		}
		msgs, err := syscall.ParseNetlinkMessage(buf[:n])
		if err != nil {
			return fmt.Errorf("reading the kernel's sockets: %w", err)
		}
		for _, m := range msgs {
			switch m.Header.Type {
			case unix.NLMSG_DONE:
				return nil
			case unix.NLMSG_ERROR:
				return diagRefusal(m.Data)
			case unix.SOCK_DIAG_BY_FAMILY:
				each(m.Data)
			}
		}
	}
}

// diagRefusal is why the kernel did not list its sockets.
func diagRefusal(data []byte) error {
	if len(data) < 4 {
		return errors.New("the kernel refused to list its sockets")
	}
	errno := unix.Errno(-int32(binary.NativeEndian.Uint32(data))) //nolint:gosec // an errno, negated
	if errno == unix.ENOENT {
		return errors.New("the kernel has not loaded what lists its TCP sockets, the module tcp_diag")
	}
	return fmt.Errorf("the kernel refused to list its sockets: %w", errno)
}
