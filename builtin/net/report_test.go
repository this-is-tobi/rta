package net

import (
	"context"
	"errors"
	stdnet "net"
	"reflect"
	"slices"
	"strings"
	"testing"

	psnet "github.com/shirou/gopsutil/v4/net"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// useSockets is a machine whose socket table is conns. They name no process, so that
// none of the machine the test runs on is looked up.
func useSockets(t *testing.T, err error, conns ...psnet.ConnectionStat) {
	t.Helper()
	was := socketTable
	t.Cleanup(func() { socketTable = was })
	for i := range conns {
		conns[i].Pid = 0
	}
	socketTable = func(context.Context, string) ([]psnet.ConnectionStat, error) { return conns, err }
}

// What this machine exposes was nowhere on the page somebody opens to look at its
// network, and nothing said there was another command to ask. The section is
// net.listen's own answer, whoever asks, so an agent that reads the report and one that
// calls net.listen are told the same.
func TestTheReportSaysWhatThisMachineListensOn(t *testing.T) {
	hostsFixture(t, "192.0.2.7 build.test\n")
	useSockets(t, nil, tcp("LISTEN", "0.0.0.0", 5432), tcp("LISTEN", "127.0.0.1", 6379),
		udp("*", 5353), tcp("ESTABLISHED", "192.168.1.79", 50123))
	for _, s := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI, plugin.SurfaceMCP} {
		page := reportOf(t, calm(), cards(), s)
		if got, want := sectionsOf(page), []string{"summary", "listen", "interfaces", "hosts"}; !slices.Equal(got, want) {
			t.Fatalf("on surface %v the sections are %v, want %v", s, got, want)
		}
		alone, err := Plugin().Capability("net.listen").Run(t.Context(), req(nil).WithSurface(s))
		if err != nil {
			t.Fatal(err)
		}
		section := page.Items[1]
		if section.Title != "listening" || !reflect.DeepEqual(section.View, alone) {
			t.Errorf("on surface %v the section %q is %+v, want what net.listen answers: %+v", s, section.Title, section.View, alone)
		}
		if rows := alone.(view.Table).Rows; len(rows) != 3 || rows[1][3] != reachAll {
			t.Errorf("on surface %v net.listen lists %v, want the three sockets that listen", s, rows)
		}
	}
}

// The report runs net.listen for a caller nobody gave anything, and in place of a gate:
// it has to be a read that anybody who may ask for the report may ask for alone. The
// two are kept from a remote caller together, whose machine this is not.
func TestWhatTheReportEmbedsIsFreeToItsReader(t *testing.T) {
	declared := Plugin()
	report := declared.Capability("net.overview")
	for _, id := range []string{"net.listen", "net.hosts.list"} {
		c := declared.Capability(id)
		if c.Safety != plugin.Read || c.NeedsGrant || c.HumanOnly || c.Reveals {
			t.Errorf("%s takes somebody's leave, and the report would give it without: %+v", id, c)
		}
		if c.HostSpecific != report.HostSpecific {
			t.Errorf("%s and the report are not kept from the same callers", id)
		}
	}
}

// A machine that cannot say what it listens on still has a route, interfaces and a hosts
// file, and the page says which part is missing.
func TestTheReportSurvivesASocketTableThatCannotBeRead(t *testing.T) {
	hostsFixture(t, "192.0.2.7 build.test\n")
	useSockets(t, errors.New("denied"))
	page := reportOf(t, calm(), cards(), plugin.SurfaceMCP)
	if got, want := sectionsOf(page), []string{"summary", "interfaces", "hosts"}; !slices.Equal(got, want) {
		t.Errorf("the sections are %v, want %v", got, want)
	}
	if len(page.Warnings) != 1 || page.Warnings[0].Code != "net.listen.enumerate" {
		t.Errorf("the page does not say why it lists nothing: %+v", page.Warnings)
	}
}

// interfacesOf is the tree's node of the interfaces that are up, and its children's
// labels.
func interfacesOf(t *testing.T, ifs ifacesFact) (view.Node, []string) {
	t.Helper()
	roots := ifs.tree().Roots
	if len(roots) == 0 || roots[0].Label != "interfaces" {
		t.Fatalf("the tree does not open with the interfaces that are up: %+v", roots)
	}
	var labels []string
	for _, n := range roots[0].Children {
		labels = append(labels, n.Label)
	}
	return roots[0], labels
}

// A laptop brings up a dozen ports nothing is plugged into, each of them four lines under
// the one that is the network. They are one line that names a few and counts the rest;
// one that is down, or has an address or a byte to its name, is told as it was.
func TestInterfacesThatAreUpAndIdleAreOneLine(t *testing.T) {
	ifs := cards()
	ifs.list = append(ifs.list,
		card("anpi0", stdnet.FlagUp, 0), card("anpi1", stdnet.FlagUp, 0), card("en1", stdnet.FlagUp, 0),
		card("bridge0", stdnet.FlagUp, 512),
		card("en2", stdnet.FlagUp, 0), card("en3", stdnet.FlagUp, 0),
		card("utun9", stdnet.FlagUp, 0, "10.8.0.2/32"),
		card("gif0", 0, 0),
	)
	up, labels := interfacesOf(t, ifs)
	if want := []string{"lo0", "en0", "utun9", "bridge0", "5 others"}; !slices.Equal(labels, want) {
		t.Fatalf("the interfaces are %v, want %v", labels, want)
	}
	if up.Detail != "9 up" {
		t.Errorf("the heading counts %q, want every interface that is up", up.Detail)
	}
	line := up.Children[len(up.Children)-1]
	if want := "up, no address or traffic: anpi0, anpi1, en1 and 2 more"; line.Detail != want || len(line.Children) != 0 {
		t.Errorf("the line of the others is %+v, want %q", line, want)
	}
	down := ifs.tree().Roots[1]
	if down.Label != "inactive" || len(down.Children) != 1 || len(down.Children[0].Children) == 0 {
		t.Errorf("what is down is told as %+v, want gif0 as it was", down)
	}
}

// Few enough to name are named, all of them.
func TestTheLineOfIdleInterfacesNamesAFewWhole(t *testing.T) {
	for _, tc := range []struct {
		names []string
		label string
		want  string
	}{
		{[]string{"en1"}, "1 other", "up, no address or traffic: en1"},
		{[]string{"en1", "en2", "en3"}, "3 others", "up, no address or traffic: en1, en2 and en3"},
		{[]string{"en1", "en2", "en3", "en4"}, "4 others", "up, no address or traffic: en1, en2, en3 and 1 more"},
	} {
		ifs := cards()
		for _, name := range tc.names {
			ifs.list = append(ifs.list, card(name, stdnet.FlagUp, 0))
		}
		up, _ := interfacesOf(t, ifs)
		if line := up.Children[len(up.Children)-1]; line.Label != tc.label || line.Detail != tc.want {
			t.Errorf("%v are told as %q — %q, want %q — %q", tc.names, line.Label, line.Detail, tc.label, tc.want)
		}
	}
}

// "No address or traffic" is something the system said of each one it is said of. Where
// it gave no counters, or refused the addresses, nothing is known to be missing, and the
// interface keeps its place.
func TestAnInterfaceNobodyCouldReadIsNotCalledIdle(t *testing.T) {
	uncounted := card("wg0", stdnet.FlagUp, 0)
	uncounted.counters = nil
	refused := card("wg1", stdnet.FlagUp, 0)
	refused.addrErr = errors.New("denied")
	ifs := cards()
	ifs.list = append(ifs.list, uncounted, refused)
	up, labels := interfacesOf(t, ifs)
	if want := []string{"lo0", "en0", "wg0", "wg1"}; !slices.Equal(labels, want) {
		t.Fatalf("the interfaces are %v, want %v", labels, want)
	}
	var said bool
	for _, n := range up.Children[3].Children {
		said = said || n.Label == "addr" && n.Detail == view.CouldNotRead("denied")
	}
	if !said {
		t.Errorf("wg1 does not say that its addresses could not be read: %+v", up.Children[3])
	}
}

// Both texts say where the report starts and that it holds the sockets, which is what
// somebody looking for them reads.
func TestTheOverviewSaysItsDetailListsTheSockets(t *testing.T) {
	c := Plugin().Capability("net.overview")
	for name, text := range map[string]string{"description": c.Description, "agent text": c.Agent} {
		_, detail, found := strings.Cut(text, "`detail`")
		if !found || !strings.Contains(detail, "listens on") {
			t.Errorf("the %s does not say that the detail lists what this machine listens on: %q", name, text)
		}
	}
}
