package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// unwrapped is what a drawn report says with its line breaks and its padding
// taken out, to look for a sentence that the width broke: at a space, or inside a
// path longer than its column.
func unwrapped(drawn string) string { return strings.Join(strings.Fields(drawn), "") }

// A warning is the row doctor is run for, and its advice stands at its end. On a
// narrow screen the row was cut to its first words, which are the path, and said
// neither what was wrong nor what to run.
func TestDoctorSaysTheWholeOfARowThatNeedsReading(t *testing.T) {
	t.Setenv("RTA_OUTPUT", "")
	t.Setenv("COLUMNS", "60")
	reg := testRegistry(t)
	out, _, err := runWith(t, reg, "", "doctor")
	if err != nil {
		t.Fatal(err)
	}
	said := unwrapped(out)
	read := 0
	for _, r := range doctorTable(t.Context(), reg, false).Rows {
		if r[1] == "ok" {
			continue
		}
		read++
		if !strings.Contains(said, unwrapped(r[2])) {
			t.Errorf("%s %s is not said whole on a 60-column screen: want %q in\n%s", r[0], r[1], r[2], out)
		}
	}
	if read == 0 {
		t.Fatal("no row of this machine needs reading, so nothing was checked")
	}
}

// What is fine is one line that names it, so that the rows above are the ones to
// read. --detail and every format a program reads have the rows themselves.
func TestDoctorFoldsTheChecksThatPassed(t *testing.T) {
	t.Setenv("RTA_OUTPUT", "")
	reg := testRegistry(t)
	pretty, _, err := runWith(t, reg, "", "doctor")
	if err != nil {
		t.Fatal(err)
	}
	report := doctorTable(t.Context(), reg, false)
	_, passed := toRead(report)
	if len(passed) == 0 {
		t.Fatal("nothing passed on this machine, so nothing was checked")
	}
	if want := passedLine(passed); !strings.Contains(unwrapped(pretty), unwrapped(want)) {
		t.Errorf("doctor does not say %q:\n%s", want, pretty)
	}
	for _, line := range strings.Split(pretty, "\n") {
		if f := strings.Fields(line); strings.HasPrefix(line, "capabilities") && len(f) > 1 && f[1] == "ok" {
			t.Errorf("doctor still lists a check that passed: %q", line)
		}
	}
	if head, _, ok := strings.Cut(pretty, format.Count(len(passed), "check", "checks")+" passed: "); !ok || !strings.HasSuffix(head, "\n\n") {
		t.Errorf("the line under the table reads as more of its last row:\n%s", pretty)
	}

	detail, _, err := runWith(t, reg, "", "doctor", "--detail")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detail, "\ncapabilities") || strings.Contains(detail, "checks passed") {
		t.Errorf("doctor --detail folds the checks that passed:\n%s", detail)
	}
	asJSON, _, err := runWith(t, reg, "", "doctor", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Rows [][]string `json:"rows"`
	}
	if err := json.Unmarshal([]byte(asJSON), &got); err != nil {
		t.Fatal(err)
	}
	var statuses []string
	for _, r := range got.Rows {
		statuses = append(statuses, r[1])
	}
	if !strings.Contains(strings.Join(statuses, " "), "ok") {
		t.Errorf("-o json lost the checks that passed: %v", statuses)
	}
}

// A check can have two rows, and one that passed beside one that did not has not
// passed. Its name in the folded line would say that it had.
func TestACheckIsSaidToHavePassedOnlyWhenEveryRowOfItDid(t *testing.T) {
	shown, passed := toRead(view.Table{Rows: rowsOf(
		"config:warn", "kv store:info", "data:ok", "config:ok", "locks:ok", "locks:ok"), Total: 6})
	if got := checks(shown.Rows); got != "config kv store" {
		t.Errorf("the rows to read are %q, want the two that did not pass", got)
	}
	if shown.Total != 2 {
		t.Errorf("Total = %d over 2 rows, which reads as a list that was cut", shown.Total)
	}
	if got := strings.Join(passed, ","); got != "data,locks" {
		t.Errorf("passed = %q, want data and locks, each once", got)
	}
	if got, want := passedLine([]string{"data"}), "1 check passed: data; --detail lists it"; got != want {
		t.Errorf("one check: %q, want %q", got, want)
	}
}

// On a machine with nothing to read there is no table to draw, and an empty one
// would say that doctor had checked nothing.
func TestDoctorDrawsNoTableWhenEverythingPassed(t *testing.T) {
	shown, passed := toRead(view.Table{Rows: rowsOf("data:ok", "locks:ok"), Total: 2})
	views := doctorPage(shown, passed, "all ok")
	if len(views) != 1 {
		t.Fatalf("a machine with nothing to read is drawn as %d parts, want the lines alone", len(views))
	}
	text, ok := views[0].(view.Text)
	if !ok || !strings.HasPrefix(text.Body, "2 checks passed: data, locks") || !strings.HasSuffix(text.Body, "\nall ok") {
		t.Errorf("drawn as %#v, want what passed and then the verdict", views[0])
	}
}

func TestAPathUnderTheHomeIsShownFromTheHome(t *testing.T) {
	const home = "/home/ada"
	cases := []struct{ name, detail, want string }{
		{"at the start", "/home/ada/.local/share/rta", "~/.local/share/rta"},
		{"twice", "/home/ada/rta is open; chmod 700 /home/ada/rta", "~/rta is open; chmod 700 ~/rta"},
		{"in brackets", "found (/home/ada/bin/rta)", "found (~/bin/rta)"},
		{"in a command", "`/home/ada/bin/rta mcp serve`", "`~/bin/rta mcp serve`"},
		{"the home itself", "started in /home/ada", "started in ~"},
		{"the home and a comma", "in /home/ada, not a repository", "in ~, not a repository"},
		{"another account", "/home/adam/rta", "/home/adam/rta"},
		{"under another root", "/mnt/home/ada/rta", "/mnt/home/ada/rta"},
		// A shell does not expand a ~ inside quotes, nor after a flag's =.
		{"quoted", "chmod 700 '/home/ada/a b'", "chmod 700 '/home/ada/a b'"},
		{"a flag's value", "--path=/home/ada/x", "--path=/home/ada/x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := fromHome(home, tc.detail); got != tc.want {
				t.Errorf("fromHome(%q) = %q, want %q", tc.detail, got, tc.want)
			}
		})
	}
	const mounted = "mounted on / and on /home/ada/x"
	for _, none := range []string{"", "/", "//", "relative"} {
		if got := fromHome(none, mounted); got != mounted {
			t.Errorf("with the home %q: %q, want the paths as they were", none, got)
		}
	}
}

// The command a row ends on is there to be copied, and a directory with a space
// in its name was two arguments to it.
func TestTheChmodDoctorPrintsRunsAsItIs(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, tc := range []struct{ dir, want string }{
		{"rta", "chmod 700 ~/rta"},
		{"my data", "chmod 700 '" + filepath.Join(home, "my data") + "'"},
	} {
		dir := filepath.Join(home, tc.dir)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("RTA_DATA_DIR", dir)
		got := report(t)["data"]
		if got[0] != "warn" || !strings.HasSuffix(got[1], tc.want) {
			t.Errorf("data row = %q %q, want a warning that ends in %q", got[0], got[1], tc.want)
		}
	}
}
