package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/view"
)

// theFault is what the YAML library says of brokenConfig, the words that are to be
// on the terminal once.
const (
	brokenConfig = "profiles: [unclosed\n"
	theFault     = "is not closed with ]"
)

// brokenHome is a machine whose config read while a grant, a lock and a note were made, and
// does not since. switched has the environment prod on.
func brokenHome(t *testing.T, switched bool) {
	t.Helper()
	savedTerminal := stderrIsTerminal
	t.Cleanup(func() { stderrIsTerminal = savedTerminal })
	stderrIsTerminal = func() bool { return false }

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("RTA_DATA_DIR", filepath.Join(home, "data"))
	t.Setenv("RTA_SYSTEM_DIR", filepath.Join(home, "system"))
	path := filepath.Join(home, "config", "config.yaml")
	t.Setenv("RTA_CONFIG", path)
	t.Setenv("RTA_KV_PASSPHRASE", "")
	t.Setenv("RTA_KV_IDENTITY", "")
	t.Chdir(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("profiles:\n  prod:\n    plugins:\n      http:\n        set:\n          timeout: 3s\n" +
		"roles:\n  dev:\n    ttl: 8h\n    grants:\n      - kv.get db\n")
	made := [][]string{
		{"grant", "allow", "kv.get", "db", "--agent", "claude", "--ttl", "1h"},
		{"lock", "add", "codex", "--note", "x"},
		{"note", "add", "one"},
	}
	if switched {
		made = append(made, []string{"use", "prod"})
	}
	for _, line := range made {
		if _, stderr, err := answered(t, line...); err != nil {
			t.Fatalf("rta %s: %v\n%s", strings.Join(line, " "), err, stderr)
		}
	}
	write(brokenConfig)
}

// answered is what a process given line writes, and what it ends with.
func answered(t *testing.T, line ...string) (stdout, stderr string, err error) {
	t.Helper()
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	SetInstalled(reg)
	t.Cleanup(func() { SetInstalled(nil) })
	reading, cfgErr := config.Read()
	root := NewRoot(reg, "test", WithReading(reading, cfgErr), ForLine(line))
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(line)
	err = Execute(context.Background(), root, "test", "", cfgErr)
	return out.String(), errOut.String(), err
}

func refusedUnder(err error) string {
	var verr *view.Error
	if errors.As(err, &verr) {
		return verr.Code
	}
	return ""
}

// overAFault is one line over a config that does not parse: what it exits with and the code
// it is refused under, none for one that is answered, and the badge the fault is said
// under, none where the answer itself says it.
type overAFault struct {
	line  string
	exit  int
	code  string
	badge string
}

const inTheAnswer = ""

func overFaults() []overAFault {
	return []overAFault{
		// What needs nothing of the config is answered.
		{"codec b64 hi", 0, "", "WARN"},
		{"codec b64 hi -o json", 0, "", "WARN"},
		{"note list", 0, "", "WARN"},
		{"note rm 1 --dry-run", 0, "", "WARN"},
		{"explain", 0, "", "WARN"},
		{"plugin list", 0, "", "WARN"},
		// A page of help, which cobra draws.
		{"", 0, "", "WARN"},
		{"--help", 0, "", "WARN"},
		{"config --help", 0, "", "WARN"},
		{"profile", 0, "", "WARN"},
		// A mistake that is another one.
		{"note rm 1", 3, CodeConfirmRequired, "WARN"},
		{"note show 9", 1, "note.notfound", "WARN"},
		{"note list --nope", 2, CodeUsage, "WARN"},
		{"nope", 2, CodeUsage, "WARN"},
		{"explain nope", 1, "core.capability.unknown", "WARN"},
		// Consent that names no environment stands and is given; what is about an
		// environment or a role, which only the config says the content of, is refused.
		{"grant list", 0, "", "WARN"},
		{"grant allow kv.get other --agent claude", 0, "", "WARN"},
		{"grant revoke kv.get db", 0, "", "WARN"},
		{"grant allow http.get --profile prod --agent claude", 1, "config.invalid", "ERROR"},
		{"grant allow http.get --profile prod --agent claude -o json", 1, "config.invalid", inTheAnswer},
		{"grant roles", 1, "config.invalid", "ERROR"},
		{"grant issue dev --agent claude", 1, "config.invalid", "ERROR"},
		// A lock never asks the config.
		{"lock list", 0, "", "WARN"},
		{"lock add claude --note z", 0, "", "WARN"},
		{"lock rm codex", 0, "", "WARN"},
		{"policy show", 0, "", "WARN"},
		// The hooks' state is read from what is on disk; what they answer with is the
		// config's to say.
		{"hook status", 0, "", "WARN"},
		{"hook rules", 1, "config.invalid", "ERROR"},
		{"hook rules -o json", 1, "config.invalid", inTheAnswer},
		{"hook rules check -- ls", 1, "config.invalid", "ERROR"},
		{"hook rules set secret tell", 1, "config.invalid", "ERROR"},
		// A call that names an environment does not fall back to the base connection.
		{"http get http://127.0.0.1:9 --profile prod", 1, "config.invalid", "ERROR"},
		{"http get http://127.0.0.1:9 --profile prod -o json", 1, "config.invalid", inTheAnswer},
		{"note list --profile prod", 1, "config.invalid", "ERROR"},
		// The commands about the config.
		{"config", 1, "config.invalid", "ERROR"},
		{"config -o json", 1, "config.invalid", inTheAnswer},
		{"config path", 0, "", "WARN"},
		{"config check", 1, "core.config.check", inTheAnswer},
		{"config check -o json", 1, "core.config.check", inTheAnswer},
		{"config set output json", 1, "config.invalid", "ERROR"},
		{"config unset output", 1, "config.invalid", "ERROR"},
		{"dashboard list", 1, "config.invalid", "ERROR"},
		{"dashboard add net.overview", 1, "config.invalid", "ERROR"},
		{"profile list", 1, "config.invalid", "ERROR"},
		{"profile show prod", 1, "config.invalid", "ERROR"},
		{"profile set prod --note y", 1, "config.invalid", "ERROR"},
		{"profile rm prod --yes", 1, "config.invalid", "ERROR"},
		{"use", 1, "config.invalid", "ERROR"},
		{"use prod", 1, "config.invalid", "ERROR"},
		{"use --off", 1, "config.invalid", "ERROR"},
		{"doctor", 1, "core.doctor.failed", inTheAnswer},
		{"doctor -o json", 1, "core.doctor.failed", inTheAnswer},
		{"mcp serve --as probe --http 127.0.0.1:0", 2, CodeUsage, "WARN"},
	}
}

// With an environment switched on, no call runs on the base connection because the file
// that says what the environment is does not parse.
func overFaultsSwitchedOn() []overAFault {
	return []overAFault{
		{"http get http://127.0.0.1:9", 1, "config.invalid", "ERROR"},
		{"http get http://127.0.0.1:9 -o json", 1, "config.invalid", inTheAnswer},
		{"http get http://127.0.0.1:9 --dry-run --no-profile", 0, "", "WARN"},
		{"grant list", 0, "", "WARN"},
		{"lock list", 0, "", "WARN"},
	}
}

// What a config that does not parse stops, and what it does not, is no matter of how the
// fault is worded: a grant, a lock and an environment are held to over it, and every
// line keeps its status and the code a script reads.
func TestAConfigThatDoesNotParseRefusesWhatItIsAskedFor(t *testing.T) {
	check := func(t *testing.T, switched bool, tc overAFault) {
		t.Run(fmt.Sprintf("%s,switched=%t", tc.line, switched), func(t *testing.T) {
			brokenHome(t, switched)
			_, stderr, err := answered(t, strings.Fields(tc.line)...)
			if ExitCode(err) != tc.exit || refusedUnder(err) != tc.code {
				t.Errorf("exit %d under %q, want %d under %q\n%s", ExitCode(err), refusedUnder(err), tc.exit, tc.code, stderr)
			}
		})
	}
	for _, tc := range overFaults() {
		check(t, false, tc)
	}
	for _, tc := range overFaultsSwitchedOn() {
		check(t, true, tc)
	}
}

// A refusal over the config changes nothing it was asked to, and what is answered over it
// is done.
func TestWhatIsAnsweredOverAConfigThatDoesNotParseIsDone(t *testing.T) {
	brokenHome(t, false)
	for _, line := range []string{
		"grant allow http.get --profile prod --agent claude", "grant issue dev --agent claude", "lock add claude --note z",
	} {
		_, _, _ = answered(t, strings.Fields(line)...)
	}
	grants, _, err := answered(t, "grant", "list", "-o", "json")
	if err != nil || !strings.Contains(grants, "kv.get") || strings.Contains(grants, "http.get") || strings.Contains(grants, "prod") {
		t.Errorf("the grants that stand: %v\n%s", err, grants)
	}
	locks, _, err := answered(t, "lock", "list", "-o", "json")
	if err != nil || !strings.Contains(locks, "codex") || !strings.Contains(locks, "claude") {
		t.Errorf("the locks that stand: %v\n%s", err, locks)
	}
}

var badgeBefore = regexp.MustCompile(`(?s)(ERROR|WARN) \S+ [^\n]*?`)

// saidUnder is the badge of the block text says the fault in, "" where it is in none.
func saidUnder(text string) string {
	before, _, found := strings.Cut(text, theFault)
	if !found {
		return ""
	}
	all := badgeBefore.FindAllStringSubmatch(before, -1)
	if len(all) == 0 {
		return ""
	}
	return all[len(all)-1][1]
}

// rowsAlone is a table as -o json writes it without its records, which are its rows a
// second time under the names of the columns.
func rowsAlone(t *testing.T, stdout string) string {
	t.Helper()
	var answer map[string]any
	if json.Unmarshal([]byte(stdout), &answer) != nil {
		return stdout
	}
	delete(answer, "records")
	left, err := json.Marshal(answer)
	if err != nil {
		t.Fatal(err)
	}
	return string(left)
}

// A config that does not parse is one thing wrong, so it is said once whatever the line
// asks for: as what the command goes on in spite of, with what it goes on on, or as what the
// command is refused for, and by the answer alone where the answer is about it.
func TestAConfigThatDoesNotParseIsSaidOnce(t *testing.T) {
	check := func(t *testing.T, switched bool, tc overAFault) {
		t.Run(fmt.Sprintf("%s,switched=%t", tc.line, switched), func(t *testing.T) {
			brokenHome(t, switched)
			stdout, stderr, _ := answered(t, strings.Fields(tc.line)...)
			if n := strings.Count(rowsAlone(t, stdout)+stderr, theFault); n != 1 {
				t.Errorf("said %d times:\n%s\n---\n%s", n, stdout, stderr)
			}
			if got := saidUnder(stderr); got != tc.badge {
				t.Errorf("said under %q, want %q:\n%s", got, tc.badge, stderr)
			}
			if goesOn := strings.Contains(stderr, "running on the defaults"); goesOn != (tc.badge == "WARN") {
				t.Errorf("says it runs on the defaults: %t, for a line whose fault is under %q:\n%s", goesOn, tc.badge, stderr)
			}
			if tc.badge == "WARN" && (!strings.HasPrefix(stderr, "WARN") || !strings.Contains(stderr, "rta config edit")) {
				t.Errorf("the warning is not above what the line is refused for, or lost the way to the fix:\n%s", stderr)
			}
			if n := strings.Count(stderr, "HINT"); tc.exit == 0 && n != 1 {
				t.Errorf("%d hints over one fault:\n%s", n, stderr)
			}
			if tc.badge == inTheAnswer && slices.Contains(strings.Fields(tc.line), "json") && !json.Valid([]byte(stderr)) {
				t.Errorf("a program is handed more than the refusal it reads:\n%s", stderr)
			}
		})
	}
	for _, tc := range overFaults() {
		check(t, false, tc)
	}
	for _, tc := range overFaultsSwitchedOn() {
		check(t, true, tc)
	}
}

// The warning is above what it is about: a person who reads that a call ran on the
// defaults after a page of its answer has read the page wrong.
func TestTheFaultIsSaidBeforeTheAnswerThatRanOverIt(t *testing.T) {
	brokenHome(t, false)
	for _, line := range []string{"note list", "grant list", "plugin list", "explain", "config path", "codec b64 hi -o json", "policy show"} {
		reg, err := NewRegistry()
		if err != nil {
			t.Fatal(err)
		}
		reading, cfgErr := config.Read()
		args := strings.Fields(line)
		root := NewRoot(reg, "test", WithReading(reading, cfgErr), ForLine(args))
		var both bytes.Buffer
		root.SetOut(&both)
		root.SetErr(&both)
		root.SetArgs(args)
		if err := Execute(context.Background(), root, "test", "", cfgErr); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if !strings.HasPrefix(both.String(), "WARN") {
			t.Errorf("`rta %s` answers before it says what it ran over:\n%s", line, both.String())
		}
	}
}

// On Linux a config that does not load stops every plugin, which is told of as that: what is
// wrong with the file is said once for the whole line, and not here as well.
func TestPluginsStoppedByAConfigThatDoesNotLoadAreNamedWithoutItsFault(t *testing.T) {
	brokenHome(t, false)
	_, unread := config.Read()
	stopped := func(name string) error {
		return fmt.Errorf("plugin %s: %w", name, fmt.Errorf("whether plugins are to be confined strictly is not known, and none starts: %w", unread))
	}
	var out bytes.Buffer
	ReportLoadProblems(&out, []error{stopped("pg"), stopped("s3")}, unread, nil)
	want := "ERROR config.invalid plugins pg, s3: whether plugins are to be confined strictly is not known, and none starts\n"
	if out.String() != want {
		t.Errorf("said:\n%s\nwant:\n%s", out.String(), want)
	}
}

// The server names what it refuses for the fault, in the warning that says the fault. It reads
// the file for itself, so a file that has stopped reading since rta started is told of too, and
// one that has come to read since leaves the ordinary warning: the plugins and their
// settings were loaded without it.
func TestTheServerSaysWhatItRefusesOverAConfigThatDoesNotParse(t *testing.T) {
	line := []string{"mcp", "serve", "--as", "probe", "--http", "127.0.0.1:0", "--oidc-audience", "x"}
	const refuses = "a call to a plugin that profiles govern is refused"
	serve := func(unread error) string {
		reg, err := NewRegistry()
		if err != nil {
			t.Fatal(err)
		}
		root := NewRoot(reg, "test", WithReading(config.Reading{}, unread))
		var errOut bytes.Buffer
		root.SetOut(&bytes.Buffer{})
		root.SetErr(&errOut)
		root.SetArgs(line)
		_ = Execute(context.Background(), root, "test", "", unread)
		return strings.Join(strings.Fields(errOut.String()), " ")
	}
	brokenHome(t, false)
	_, unread := config.Read()
	for name, said := range map[string]string{"since the start": serve(unread), "since": serve(nil)} {
		if strings.Count(said, refuses) != 1 || strings.Count(said, theFault) != 1 || strings.Count(said, "WARN") != 1 {
			t.Errorf("a file that does not read %s: %s", name, said)
		}
	}
	if err := os.WriteFile(config.Path(), []byte("output: pretty\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if said := serve(unread); strings.Contains(said, refuses) || strings.Count(said, theFault) != 1 || !strings.HasPrefix(said, "WARN config.invalid running on the defaults: ") {
		t.Errorf("a file that has come to read: %s", said)
	}
}

// The command that puts the file right does not end on the fault it put right, and one that left it
// says so.
func TestConfigEditSaysTheFaultOnlyWhereItLeavesIt(t *testing.T) {
	brokenHome(t, false)
	opened := editing(t, func(string) string { return "output: pretty\n" })
	if _, stderr, err := answered(t, "config", "edit"); err != nil || stderr != "" {
		t.Errorf("%v, over a file that reads now:\n%s", err, stderr)
	}
	if len(*opened) != 1 {
		t.Fatalf("the editor was opened %d times", len(*opened))
	}
	if err := os.WriteFile(config.Path(), []byte(brokenConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	editing(t, leave)
	if _, stderr, err := answered(t, "config", "edit"); err != nil || saidUnder(stderr) != "WARN" {
		t.Errorf("%v, over a file that still does not:\n%s", err, stderr)
	}
}

// A person who is asked to say yes is told first that the call runs on the defaults: what it would
// remove may not be what the config says.
func TestTheFaultIsSaidBeforeAQuestion(t *testing.T) {
	brokenHome(t, false)
	for _, line := range []string{"note rm 1", "grant allow kv --agent claude"} {
		prompts := askedOf(t, "n", nil)
		_, stderr, err := answered(t, strings.Fields(line)...)
		if len(*prompts) != 1 || ExitCode(err) != 3 {
			t.Fatalf("`rta %s` asks %d times, exit %d\n%s", line, len(*prompts), ExitCode(err), stderr)
		}
		if !strings.HasPrefix(stderr, "WARN") || strings.Count(stderr, theFault) != 1 {
			t.Errorf("`rta %s` asks before it is said:\n%s", line, stderr)
		}
	}
}

// The warning is drawn in colour on a terminal, and as plain text where the stream it is on is
// none or the line says --no-color, which a mistake ahead of the flag has kept from being read.
func TestTheFaultIsColouredAsTheLineAsks(t *testing.T) {
	brokenHome(t, false)
	onATerminal(t)
	args := os.Args
	t.Cleanup(func() { os.Args = args })
	for _, tc := range []struct {
		line     string
		terminal bool
		colour   bool
	}{
		{"note list", true, true},
		{"note list", false, false},
		{"note list --no-color", true, false},
		{"note list --nope --no-color", true, false},
	} {
		stderrIsTerminal = func() bool { return tc.terminal }
		line := strings.Fields(tc.line)
		os.Args = append([]string{"rta"}, line...)
		_, stderr, _ := answered(t, line...)
		warning, _, _ := strings.Cut(stderr, "HINT")
		if !strings.Contains(warning, theFault) || strings.Contains(warning, "\x1b[") != tc.colour {
			t.Errorf("`rta %s`, on a terminal %t: %q", tc.line, tc.terminal, warning)
		}
	}
}
