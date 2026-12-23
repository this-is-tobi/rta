package hook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/plans"
	"github.com/this-is-tobi/rta/internal/textclean"
)

// mon is a Monday morning in a zone of its own, so that the times a line
// prints do not depend on the machine's.
var mon = time.Date(2026, 12, 21, 10, 0, 0, 0, time.FixedZone("here", 3600))

// claudeStatus is a Claude Code status line payload with invented values, and
// limits as its rate_limits when there are any.
func claudeStatus(t *testing.T, limits map[string]any) []byte {
	t.Helper()
	p := map[string]any{
		"session_id":     "s1",
		"model":          map[string]any{"id": "claude-opus-5-5", "display_name": "Opus"},
		"cost":           map[string]any{"total_cost_usd": 0.01234},
		"context_window": map[string]any{"used_percentage": 8},
	}
	if limits != nil {
		p["rate_limits"] = limits
	}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func limit(used float64, resets time.Time) map[string]any {
	return map[string]any{"used_percentage": used, "resets_at": resets.Unix()}
}

// twoWindows is a plan five hours and a week long, a quarter and two fifths
// used.
func twoWindows(now time.Time) map[string]any {
	return map[string]any{"five_hour": limit(23.5, now.Add(2*time.Hour)), "seven_day": limit(41.2, now.Add(72*time.Hour))}
}

// statusEnv is an environment of the test's own, with vars as its extra
// variables, given in pairs.
func statusEnv(t *testing.T, vars ...string) func(string) string {
	t.Helper()
	env := map[string]string{"HOME": t.TempDir()}
	for i := 0; i+1 < len(vars); i += 2 {
		env[vars[i]] = vars[i+1]
	}
	return func(k string) string { return env[k] }
}

// statusOf runs the status line as the CLI would, and answers what it printed.
func statusOf(t *testing.T, env func(string) string, now time.Time, stdin []byte, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if code := statusLineWithin(context.Background(), time.Second, parseRequest(args), bytes.NewReader(stdin), &out, env, now); code != 0 {
		t.Fatalf("statusLineWithin(%q) = %d, want 0", args, code)
	}
	if strings.Count(out.String(), "\n") > 1 {
		t.Fatalf("the status line printed more than one line: %q", out.String())
	}
	return out.String()
}

// visible is how many columns a printed line takes: its runes, less its
// colours.
func visible(line string) int {
	return utf8.RuneCountInString(textclean.Terminal(strings.TrimSuffix(line, "\n")))
}

func TestStatusLineShowsThePlanAndRecordsIt(t *testing.T) {
	dir, _ := isolated(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("COLUMNS", "200")
	out := receive(t, bytes.NewReader(claudeStatus(t, twoWindows(time.Now()))), "claude", "statusline", "--data", dir)
	if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") {
		t.Fatalf("want one line, got %q", out)
	}
	for _, want := range []string{"Opus", "5h", "24%", "week", "41%"} {
		if !strings.Contains(out, want) {
			t.Errorf("the line %q does not say %q", out, want)
		}
	}
	snaps, err := plans.Load(dir)
	if err != nil || len(snaps) != 1 {
		t.Fatalf("plans.Load = %v, %v; want one snapshot", snaps, err)
	}
	s := snaps[0]
	if s.CLI != "claude" || s.Source != plans.SourceStatusLine || s.Root != filepath.Join(home, ".claude") || len(s.Windows) != 2 {
		t.Errorf("snapshot = %+v", s)
	}
}

func TestStatusLineFitsTheWidth(t *testing.T) {
	out := statusOf(t, statusEnv(t, "COLUMNS", "40"), mon, claudeStatus(t, twoWindows(mon)), "claude", "statusline", "--data", t.TempDir())
	if w := visible(out); w > 40 {
		t.Errorf("the line takes %d columns of 40: %q", w, out)
	}
	for _, want := range []string{"5h", "24%"} {
		if !strings.Contains(out, want) {
			t.Errorf("the line %q lost %q", out, want)
		}
	}
}

func TestStatusLineFitsWhenTheWidthIsUnknown(t *testing.T) {
	payload := claudeStatus(t, twoWindows(mon))
	wide := statusOf(t, statusEnv(t, "COLUMNS", "500"), mon, payload, "claude", "statusline", "--data", t.TempDir())
	if visible(wide) <= 80 {
		t.Fatalf("the whole line fits 80 columns, which tests nothing: %q", wide)
	}
	for _, columns := range []string{"", "0", "wide", "-3"} {
		out := statusOf(t, statusEnv(t, "COLUMNS", columns), mon, payload, "claude", "statusline", "--data", t.TempDir())
		if w := visible(out); w > 80 || w == 0 {
			t.Errorf("COLUMNS=%q: the line takes %d columns: %q", columns, w, out)
		}
	}
}

func TestAntigravityStatusLineUsesItsOwnWidth(t *testing.T) {
	payload, err := os.ReadFile(filepath.Join("..", "plans", "testdata", "antigravity-statusline.json"))
	if err != nil {
		t.Fatal(err)
	}
	payload = bytes.Replace(payload, []byte(`"terminal_width": 111`), []byte(`"terminal_width": 40`), 1)
	out := statusOf(t, statusEnv(t, "COLUMNS", "500"), mon, payload, "antigravity", "statusline", "--data", t.TempDir())
	if w := visible(out); w > 40 || w == 0 {
		t.Errorf("the line takes %d columns of the payload's 40: %q", w, out)
	}
	if strings.Contains(out, "example.invalid") {
		t.Errorf("the line shows the account's email: %q", out)
	}
}

func TestTheStatusLineRecordsNoEmailAndNoTitle(t *testing.T) {
	payload, err := os.ReadFile(filepath.Join("..", "plans", "testdata", "antigravity-statusline.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	statusOf(t, statusEnv(t, "COLUMNS", "200"), mon, payload, "antigravity", "statusline", "--data", dir)
	totals := plans.TotalsFile(dir, mon)
	if _, err := os.Stat(totals); err != nil {
		t.Fatalf("the session's totals were not kept: %v", err)
	}
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, private := range []string{"example.invalid", "Tidy the build"} {
			if bytes.Contains(data, []byte(private)) {
				t.Errorf("%s holds %q", path, private)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestStatusLineColoursByTheUsageBands(t *testing.T) {
	// Graded as printed: 79.6 reads 80%, and is drawn as the warning it reads.
	for used, want := range map[float64]string{10: "\x1b[32m10%", 85: "\x1b[33m85%", 95: "\x1b[31m95%",
		79.6: "\x1b[33m80%", 89.6: "\x1b[31m90%"} {
		limits := map[string]any{"five_hour": limit(used, mon.Add(time.Hour))}
		out := statusOf(t, statusEnv(t, "COLUMNS", "200"), mon, claudeStatus(t, limits), "claude", "statusline", "--data", t.TempDir())
		if !strings.Contains(out, want) {
			t.Errorf("%v%% used: want %q in %q", used, want, out)
		}
	}
}

func TestStatusLineWithoutColourWhenNoColor(t *testing.T) {
	limits := map[string]any{"five_hour": limit(95, mon.Add(time.Hour))}
	out := statusOf(t, statusEnv(t, "COLUMNS", "200", "NO_COLOR", "1"), mon, claudeStatus(t, limits), "claude", "statusline", "--data", t.TempDir())
	if strings.Contains(out, "\x1b") || !strings.Contains(out, "95%") {
		t.Errorf("NO_COLOR: %q", out)
	}
}

func TestStatusLineMarksARuleOfTwoSession(t *testing.T) {
	dir := t.TempDir()
	legs := func(untrusted, secret bool) {
		t.Helper()
		if err := updateState(dir, "claude", "s1", time.Second, func(s *State, _ bool) error {
			s.Untrusted, s.Secret = nil, nil
			if untrusted {
				s.Untrusted = &Leg{Kind: "web", At: mon}
			}
			if secret {
				s.Secret = &Leg{Kind: "read", At: mon}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	line := func() string {
		return statusOf(t, statusEnv(t, "COLUMNS", "200", "NO_COLOR", "1"), mon, claudeStatus(t, twoWindows(mon)), "claude", "statusline", "--data", dir)
	}
	if out := line(); strings.Contains(out, "rule of two") {
		t.Errorf("a session with no state is marked: %q", out)
	}
	legs(true, false)
	if out := line(); strings.Contains(out, "rule of two") {
		t.Errorf("a session with one leg is marked: %q", out)
	}
	legs(true, true)
	if out := line(); !strings.Contains(out, "rule of two") {
		t.Errorf("a session with both legs is not marked: %q", out)
	}
	narrow := statusOf(t, statusEnv(t, "COLUMNS", "30", "NO_COLOR", "1"), mon, claudeStatus(t, twoWindows(mon)), "claude", "statusline", "--data", dir)
	if !strings.Contains(narrow, "rule of two") {
		t.Errorf("a narrow line lost the mark: %q", narrow)
	}
	// Narrower than the first window and the mark together, the mark is
	// what stays.
	for _, cols := range []string{"14", "12"} {
		out := statusOf(t, statusEnv(t, "COLUMNS", cols, "NO_COLOR", "1"), mon, claudeStatus(t, twoWindows(mon)), "claude", "statusline", "--data", dir)
		if !strings.Contains(out, "rule of two") || visible(out) > 14 {
			t.Errorf("%s columns: %q", cols, out)
		}
	}
}

func TestStatusLineWithoutPlanFiguresShowsTheRest(t *testing.T) {
	out := statusOf(t, statusEnv(t, "COLUMNS", "200", "NO_COLOR", "1"), mon, claudeStatus(t, nil), "claude", "statusline", "--data", t.TempDir())
	if out != "Opus · ctx 8% · $0.01 est.\n" {
		t.Errorf("got %q", out)
	}
}

func TestAStatusWithoutWindowsKeepsTheLastSnapshot(t *testing.T) {
	dir := t.TempDir()
	env := statusEnv(t, "COLUMNS", "200")
	statusOf(t, env, mon, claudeStatus(t, twoWindows(mon)), "claude", "statusline", "--data", dir)
	// A session's first line comes before the first answer, which is what
	// carries the plan's figures.
	statusOf(t, env, mon.Add(2*time.Minute), claudeStatus(t, nil), "claude", "statusline", "--data", dir)
	snaps, err := plans.Load(dir)
	if err != nil || len(snaps) != 1 || len(snaps[0].Windows) != 2 {
		t.Fatalf("plans.Load = %+v, %v; want the two windows kept", snaps, err)
	}
}

func TestAResetOnAnotherDayNamesTheDay(t *testing.T) {
	today := time.Date(2026, 12, 21, 16, 40, 0, 0, mon.Location())
	friday := time.Date(2026, 12, 25, 9, 0, 0, 0, mon.Location())
	later := time.Date(2027, 1, 20, 9, 0, 0, 0, mon.Location())
	limits := map[string]any{"five_hour": limit(20, today), "seven_day": limit(30, friday), "spend_limit": limit(40, later)}
	out := statusOf(t, statusEnv(t, "COLUMNS", "300", "NO_COLOR", "1"), mon, claudeStatus(t, limits), "claude", "statusline", "--data", t.TempDir())
	for _, want := range []string{"↻16:40", "↻Fri 09:00", "↻Jan 20"} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in %q", want, out)
		}
	}
	past := map[string]any{"five_hour": limit(97, mon.Add(-time.Hour)), "seven_day": limit(30, friday)}
	out = statusOf(t, statusEnv(t, "COLUMNS", "300", "NO_COLOR", "1"), mon, claudeStatus(t, past), "claude", "statusline", "--data", t.TempDir())
	if !strings.Contains(out, "5h reset") || strings.Contains(out, "97%") || strings.Contains(out, "↻09:00") {
		t.Errorf("a window past its reset: %q", out)
	}
}

func TestStatusLineNeverFailsTheCLI(t *testing.T) {
	dir, _ := isolated(t)
	if out := receive(t, strings.NewReader("garbage"), "claude", "statusline", "--data", dir); strings.Count(out, "\n") > 1 {
		t.Errorf("a payload that is not JSON: %q", out)
	}
	if out := receive(t, bytes.NewReader(claudeStatus(t, twoWindows(time.Now()))), "copilot", "statusline", "--data", dir); out != "" {
		t.Errorf("a CLI with no status line printed %q", out)
	}
	file := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	out := statusOf(t, statusEnv(t, "COLUMNS", "200"), mon, claudeStatus(t, twoWindows(mon)), "claude", "statusline", "--data", filepath.Join(file, "data"))
	if !strings.Contains(out, "5h") {
		t.Errorf("a data directory that cannot be written stopped the line: %q", out)
	}
}

func TestStatusLineRunsThePersonsOwnLineFirst(t *testing.T) {
	out := statusOf(t, statusEnv(t, "COLUMNS", "200", "NO_COLOR", "1"), mon, claudeStatus(t, twoWindows(mon)),
		"claude", "statusline", "--data", t.TempDir(), "--also", `read -r payload; case "$payload" in *Opus*) printf mine;; esac`)
	if !strings.HasPrefix(out, "mine · ") || !strings.Contains(out, "5h") {
		t.Errorf("got %q", out)
	}
}

func TestThePersonsOwnLineKeepsItsColoursOnly(t *testing.T) {
	out := statusOf(t, statusEnv(t, "COLUMNS", "200", "NO_COLOR", "1"), mon, claudeStatus(t, twoWindows(mon)),
		"claude", "statusline", "--data", t.TempDir(), "--also", `printf '\033[35mmine\033]0;title\007\033[2J\nsecond'`)
	if !strings.HasPrefix(out, "\x1b[35mmine") || !strings.Contains(out, "\x1b[0m · ") {
		t.Errorf("the person's colours are lost or left on: %q", out)
	}
	for _, bad := range []string{"\x1b]", "\x07", "\x1b[2J", "second", "title"} {
		if strings.Contains(out, bad) {
			t.Errorf("the line carries %q: %q", bad, out)
		}
	}
	reset := statusOf(t, statusEnv(t, "COLUMNS", "200", "NO_COLOR", "1"), mon, claudeStatus(t, twoWindows(mon)),
		"claude", "statusline", "--data", t.TempDir(), "--also", `printf '\033[35mmine\033[0m'`)
	if !strings.HasPrefix(reset, "\x1b[35mmine\x1b[0m · ") {
		t.Errorf("a line that resets its own colours: %q", reset)
	}
}

func TestAlsoIsCutAtItsDeadline(t *testing.T) {
	for _, also := range []string{"sleep 5", "(sleep 5; echo late) & printf early"} {
		start := time.Now()
		out := statusOf(t, statusEnv(t, "COLUMNS", "200", "NO_COLOR", "1"), mon, claudeStatus(t, twoWindows(mon)),
			"claude", "statusline", "--data", t.TempDir(), "--also", also)
		if took := time.Since(start); took > 1500*time.Millisecond {
			t.Errorf("--also %q held the line %v", also, took)
		}
		if !strings.Contains(out, "5h") || strings.HasPrefix(out, " · ") || strings.Contains(out, "late") {
			t.Errorf("--also %q: %q", also, out)
		}
	}
}

// A person's own line that takes a second or more — one that adds up their
// usage, or asks git about a large repository — is what they had before rta
// wrapped it, and is waited for.
func TestASlowOwnLineIsWaitedFor(t *testing.T) {
	var out bytes.Buffer
	statusLineWithin(context.Background(), 2*time.Second, parseRequest([]string{"claude", "statusline", "--data", t.TempDir(),
		"--also", "sleep 1; printf mine"}), bytes.NewReader(claudeStatus(t, twoWindows(mon))), &out,
		statusEnv(t, "COLUMNS", "200", "NO_COLOR", "1"), mon)
	if !strings.HasPrefix(out.String(), "mine · ") {
		t.Errorf("got %q", out.String())
	}
}

// The CLI cancels a run its next one overtakes: what the person's command
// started goes with it, rather than run on behind every update.
func TestACancelledLineLeavesNothingRunning(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Once the command has written its pid, and not after a time: a busy machine takes
	// as long as it takes to start a shell.
	cancelled := make(chan time.Time, 1)
	go func() {
		for ctx.Err() == nil {
			if data, err := os.ReadFile(pidFile); err == nil && bytes.HasSuffix(data, []byte("\n")) {
				cancelled <- time.Now()
				cancel()
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	var out bytes.Buffer
	statusLineWithin(ctx, 20*time.Second, parseRequest([]string{"claude", "statusline", "--data", t.TempDir(),
		"--also", "echo $$ > " + pidFile + "; exec sleep 30"}), bytes.NewReader(claudeStatus(t, twoWindows(mon))), &out,
		statusEnv(t, "COLUMNS", "200", "NO_COLOR", "1"), mon)
	ended := time.Now()
	select {
	case at := <-cancelled:
		if took := ended.Sub(at); took > 5*time.Second {
			t.Errorf("a cancelled line took %v", took)
		}
	default:
		t.Fatal("the line ended before it was cancelled")
	}
	if out.Len() != 0 {
		t.Errorf("a cancelled line printed %q", out.String())
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("the command never ran: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("pid %q: %v", data, err)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Errorf("the person's command is still running after the line was cancelled (kill 0: %v)", err)
	}
}

func TestStatusLineStripsControlCharacters(t *testing.T) {
	payload := bytes.Replace(claudeStatus(t, twoWindows(mon)), []byte(`"display_name":"Opus"`), []byte(`"display_name":"Op\u001b[31mus\u0007\n4.5\tmax"`), 1)
	out := statusOf(t, statusEnv(t, "COLUMNS", "200", "NO_COLOR", "1"), mon, payload, "claude", "statusline", "--data", t.TempDir())
	for i := 0; i < len(out)-1; i++ {
		if out[i] < 0x20 {
			t.Fatalf("byte %#x at %d in %q", out[i], i, out)
		}
	}
	if !strings.HasPrefix(out, "Opus 4.5 max · ") {
		t.Errorf("got %q", out)
	}
}

// A tab in the person's own line is a space, so that the width rta measures is
// the width the terminal draws.
func TestThePersonsOwnLineTakesTheWidthItIsMeasuredAt(t *testing.T) {
	out := statusOf(t, statusEnv(t, "COLUMNS", "200", "NO_COLOR", "1"), mon, claudeStatus(t, twoWindows(mon)),
		"claude", "statusline", "--data", t.TempDir(), "--also", `printf 'my\tline'`)
	if !strings.HasPrefix(out, "my line · ") {
		t.Errorf("got %q", out)
	}
}

func TestStatusLineCommandIsSpelledLikeTheHooks(t *testing.T) {
	claude, _ := Find("claude")
	p := Params{Binary: "/opt/my tools/rta", DataDir: "/data/rta"}
	want := "'/opt/my tools/rta' hook claude statusline --data /data/rta"
	if got := claude.StatusLineCommand(p, ""); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := claude.StatusLineCommand(p, "x y"); got != want+" --also 'x y'" {
		t.Errorf("with --also: %q", got)
	}
	if parseRequest([]string{"claude", "statusline", "--also", "x y"}).also != "x y" {
		t.Error("--also is not read back")
	}
}
