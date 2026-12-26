package app

import (
	"runtime"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/pluginhost"
)

// The confinement row is what docs/40-plugins tells people to read instead of
// assuming what is denied, so the one readable place inside rta's own state
// has to be in the row and not only in the chapter beside it. A report
// stating a denial the launch then relaxes is drift in the direction that
// overstates what is protected.
func TestDoctorNamesTheOneReadablePlaceInsideItsOwnState(t *testing.T) {
	if !pluginhost.Confined() {
		t.Skipf("no confinement on %s, so the row says so instead", runtime.GOOS)
	}
	isolate(t)
	rows := reportFor(t, true)
	check(t, rows, "plugin confinement", "ok", "denied read+write")
	check(t, rows, "plugin confinement", "ok", "own directory under the store")
	// Reads, and the row has to say so: the write half of that denial is what
	// stopped a blind overwrite of the grant file.
	check(t, rows, "plugin confinement", "ok", "reads only")
}

// Without --detail the row is one sentence, and it must not read as a bound
// without its exception: every number stays, "everything else is readable"
// stays, and what it leaves out is said to be left out and where it is.
func TestTheConfinementSummaryKeepsTheBoundAndPointsAtTheException(t *testing.T) {
	deny := pluginhost.DenySet{NoAccess: []string{"/a", "/b"}, NoRead: []string{"/c"}, NoMove: []string{"/e", "/f"}}
	got := sandboxDetail(deny, false)
	for _, want := range []string{
		"2 paths denied read+write", "1 denied read", "2 names on the way pinned",
		"everything else is readable", "one exception", "--detail",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the summary does not say %q: %s", want, got)
		}
	}
	deny.NoSignIn = []string{"/d", "/d-*"}
	if got := sandboxDetail(deny, false); !strings.Contains(got, "4 paths denied read+write, 1 denied read") {
		t.Errorf("the summary does not count what a client signs in with: %s", got)
	}
	if strings.Contains(got, "denied write") {
		t.Errorf("the summary has plugins installed for everyone where there are none: %s", got)
	}
	deny.NoWrite = []string{"/s"}
	if got := sandboxDetail(deny, false); !strings.Contains(got, "4 paths denied read+write, 1 denied write, 1 denied read") {
		t.Errorf("the summary does not count the plugins installed for everyone: %s", got)
	}
	if got := sandboxDetail(deny, true); !strings.Contains(got, "sign in with), 1 denied write (the plugins installed for everyone), 1 denied read") {
		t.Errorf("the row does not say whose what is not written is: %s", got)
	}
	if strings.Contains(got, "certificate") {
		t.Errorf("the summary carries the reason for the exception, which is --detail's: %s", got)
	}
	if len(got) > 150 {
		t.Errorf("the summary is %d bytes, which is a paragraph and not a line: %s", len(got), got)
	}
}

// What strict could not name its way around is said once, with where it leads and what to do
// about it, and a location that is no link says nothing of leading anywhere.
func TestDoctorNamesWhatStrictDoesNotKeepBack(t *testing.T) {
	const store = "/nix/store"
	link := pluginhost.Crowded{Location: "/home/ana/.npmrc", At: store + "/x-npmrc", Folder: store}
	itself := pluginhost.Crowded{Location: store + "/y-kube.yaml", At: store + "/y-kube.yaml", Folder: store}
	rows := crowdedRows([]pluginhost.Crowded{link, itself, link}, nil)
	if len(rows) != 2 {
		t.Fatalf("%d rows for two locations: %q", len(rows), rows)
	}
	if !strings.HasPrefix(rows[0], "/home/ana/.npmrc is not kept from a plugin that may read /nix/store: it leads to /nix/store/x-npmrc, and ") ||
		!strings.HasSuffix(rows[0], "keep it as a file of its own outside /nix/store") {
		t.Errorf("the link is said as %q", rows[0])
	}
	if strings.Contains(rows[1], "leads to") {
		t.Errorf("a location that is no link is said as %q", rows[1])
	}
}

// Each of the row's counts agrees with its noun, one included: a deny set is
// the machine's, and one with a single entry of a kind said 1 paths.
func TestTheConfinementRowCountsInTheRightNumber(t *testing.T) {
	one := pluginhost.DenySet{NoAccess: []string{"/a"}, NoRead: []string{"/b"}, NoMove: []string{"/e"}}
	got := sandboxDetail(one, true)
	for _, want := range []string{
		"1 path denied read+write", "1 denied read (a credential location)", "1 name on the way pinned",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the row does not say %q: %s", want, got)
		}
	}
	// What a client signs in with is denied as rta's own state is, one that is there by a
	// part of its name among them, and counted with it.
	two := pluginhost.DenySet{NoAccess: []string{"/a"}, NoRead: []string{"/b", "/c"}, NoSignIn: []string{"/d", "/d-*"},
		NoMove: []string{"/e", "/f"}}
	got = sandboxDetail(two, true)
	for _, want := range []string{
		"3 paths denied read+write (rta's own state and what your AI clients sign in with)",
		"2 denied read (credential locations)", "2 names on the way pinned",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the row does not say %q: %s", want, got)
		}
	}
}
