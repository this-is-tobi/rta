package net

import (
	"context"
	"fmt"
	stdnet "net"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// failsWith is a dial that ends as the system's own does, with errno inside the
// error the dialler makes of it.
func failsWith(errno syscall.Errno) error {
	return &stdnet.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", errno)}
}

// silenced is a dial nobody answered, as the dialler reports one: its deadline
// passed.
var silenced = &stdnet.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}

// scansWith makes net.port dial through answer, by address, and resolve every
// host to ips, for one test.
func scansWith(t *testing.T, ips []stdnet.IPAddr, answer func(address string) error) {
	t.Helper()
	oldDial, oldLookup := scanDialer, lookupPortHost
	t.Cleanup(func() { scanDialer, lookupPortHost = oldDial, oldLookup })
	lookupPortHost = func(context.Context, string) ([]stdnet.IPAddr, error) { return ips, nil }
	scanDialer = portDialer{
		now: time.Now,
		dial: func(_ context.Context, _, address string) (stdnet.Conn, error) {
			if err := answer(address); err != nil {
				return nil, err
			}
			return accepted()
		},
	}
}

// states is what a scan of ports answered, one "port state" for each row.
func states(t *testing.T, ports string) ([]string, view.Table) {
	t.Helper()
	v, err := runPort(context.Background(), req(map[string]any{"host": "scan-me.invalid", "ports": ports, "timeout": "1s"}))
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	table := v.(view.Table)
	var out []string
	for _, row := range table.Rows {
		out = append(out, row[0]+" "+row[1])
	}
	return out, table
}

// A refusal and a silence are the two answers a scan is run for: a service that
// is down on a host that is there, or a packet nothing answered. One word stood
// for both, so a port behind a firewall read as one with nothing on it.
func TestAPortSaysWhetherItRefusedOrNobodyAnswered(t *testing.T) {
	scansWith(t, documentationIPs(false, 1), func(address string) error {
		switch _, port, _ := stdnet.SplitHostPort(address); port {
		case "22":
			return nil
		case "80":
			return failsWith(syscall.ECONNREFUSED)
		}
		return silenced
	})
	got, table := states(t, "22,80,443")
	if want := []string{"22 open", "80 closed", "443 no answer"}; !slices.Equal(got, want) {
		t.Errorf("the scan says %q, want %q", got, want)
	}
	// A port that refused is closed and nothing is wrong with it; one nothing answered
	// for may be behind a firewall, and that is for somebody to look at.
	for i, want := range []string{"ok", "info", "warn"} {
		if grade := table.Value(i, 1); grade != want {
			t.Errorf("row %d is graded %q, want %q", i, grade, want)
		}
	}
	if len(table.Warnings) != 0 {
		t.Errorf("a scan where every port was tried warns: %v", table.Warnings)
	}
}

// A host has several addresses, and the port has one state: the best any of them
// gave. An address with no route from here is not the answer of the one that
// refused, nor the silence of one that was tried.
func TestTheStateOfAPortIsTheMostAnyAddressSaid(t *testing.T) {
	const v6, v4 = "[2001:db8::1]:443", "192.0.2.1:443"
	refused, unrouted := failsWith(syscall.ECONNREFUSED), failsWith(syscall.ENETUNREACH)
	for name, tc := range map[string]struct {
		six, four error
		want      string
	}{
		"one accepts, one refuses":         {refused, nil, "443 open"},
		"one refuses, one says nothing":    {silenced, refused, "443 closed"},
		"the same, the other way round":    {refused, silenced, "443 closed"},
		"no route to one, a silent other":  {unrouted, silenced, "443 no answer"},
		"no route to one, one that is not": {unrouted, refused, "443 closed"},
	} {
		t.Run(name, func(t *testing.T) {
			ips := append(documentationIPs(true, 1), documentationIPs(false, 1)...)
			scansWith(t, ips, func(address string) error { return map[string]error{v6: tc.six, v4: tc.four}[address] })
			if got, _ := states(t, "443"); !slices.Equal(got, []string{tc.want}) {
				t.Errorf("the scan says %q, want %q", got, tc.want)
			}
		})
	}
}

// A machine with no route to the host has no answer about its ports: a table of
// them said they were closed.
func TestAScanThatNeverLeftThisMachineIsAnError(t *testing.T) {
	scansWith(t, documentationIPs(false, 2), func(string) error { return failsWith(syscall.ENETUNREACH) })
	_, err := runPort(context.Background(), req(map[string]any{"host": "scan-me.invalid", "ports": "22,80", "timeout": "1s"}))
	ve := view.AsError(err, "x")
	if err == nil || ve.Code != "net.port.unreachable" {
		t.Fatalf("the scan answered %+v, want net.port.unreachable", ve)
	}
	if want := "no port of scan-me.invalid could be tried: " + syscall.ENETUNREACH.Error(); ve.Message != want {
		t.Errorf("the refusal says %q, want %q", ve.Message, want)
	}
	if !strings.Contains(ve.Hint, "`rta net overview`") {
		t.Errorf("the hint %q does not say where the route is shown", ve.Hint)
	}
}

// One port that could not be tried is neither closed nor silent, and its row
// says so with the reason beside the table: a router or a firewall answering for
// the host, or this machine out of ports of its own.
func TestAPortThatCouldNotBeTriedIsSaidToBe(t *testing.T) {
	scansWith(t, documentationIPs(false, 1), func(address string) error {
		if strings.HasSuffix(address, ":22") {
			return nil
		}
		return failsWith(syscall.EHOSTUNREACH)
	})
	got, table := states(t, "22,80,443")
	if want := []string{"22 open", "80 unreachable", "443 unreachable"}; !slices.Equal(got, want) {
		t.Errorf("the scan says %q, want %q", got, want)
	}
	if len(table.Warnings) != 1 {
		t.Fatalf("the warnings are %v, want the one that says why", table.Warnings)
	}
	w := table.Warnings[0]
	if want := fmt.Sprintf("2 ports could not be tried: %s", syscall.EHOSTUNREACH.Error()); w.Code != "net.port.unreachable" || w.Message != want {
		t.Errorf("the warning is %s %q, want net.port.unreachable %q", w.Code, w.Message, want)
	}
}
