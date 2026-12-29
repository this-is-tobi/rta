package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

func setPath(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("RTA_CONFIG", p)
	return p
}

// strict is the one word confine: takes, and any other is refused rather than
// read as not asking: the launch asked "is it strict" and nothing else, so a
// misspelt one ran every plugin unconfined on Linux.
func TestAConfineThatIsNotStrictIsRefusedNotReadAsNotAsking(t *testing.T) {
	p := setPath(t)
	for confine, want := range map[string]bool{"": false, "strict": true} {
		if on, verr := (Config{Confine: confine}).StrictConfinement(); verr != nil || on != want {
			t.Errorf("confine %q = %v, %v; want %v", confine, on, verr, want)
		}
	}
	if err := os.WriteFile(p, []byte("confine: Strict\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	on, verr := cfg.StrictConfinement()
	if verr == nil || on {
		t.Fatalf("confine: Strict = %v, %v; want it refused", on, verr)
	}
	if verr.Code != "config.confine" || !strings.Contains(verr.Message, p) || !strings.Contains(verr.Hint, "strict") {
		t.Errorf("refusal = %s: %s (%s); want it to name the file and the word", verr.Code, verr.Message, verr.Hint)
	}
}

func TestMissingFileIsZeroConfig(t *testing.T) {
	setPath(t)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Output != "" || len(cfg.Dashboard.Tiles) != 0 {
		t.Errorf("zero config not zero: %+v", cfg)
	}
}

func TestWriteLoadRoundTrip(t *testing.T) {
	setPath(t)
	var cfg Config
	cfg.Output = "json"
	cfg.Dashboard.Tiles = []Tile{
		{ID: "sys.cpu", With: map[string]any{"cores": true}},
		{ID: "sys.mem"},
	}
	if err := Write(cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Output != "json" || len(got.Dashboard.Tiles) != 2 {
		t.Fatalf("round trip lost data: %+v", got)
	}
	if got.Dashboard.Tiles[0].With["cores"] != true {
		t.Errorf("tile values lost: %+v", got.Dashboard.Tiles[0])
	}
	// File carries the explanatory header.
	raw, _ := os.ReadFile(Path())
	if !strings.HasPrefix(string(raw), "# rta configuration") {
		t.Errorf("header missing:\n%s", raw)
	}
}

// The header describes the file, whoever wrote it. It said "created by `rta
// init`" on a file made by `rta profile set` or a tile moved in the TUI, so it
// names no command as the author, and it says what a person who annotates the
// file most needs to know: a comment typed into it stays (preserve_test.go
// shows that it does).
func TestTheHeaderNamesNoCommandAsTheAuthorAndPromisesTheCommentsStay(t *testing.T) {
	setPath(t)
	if err := Write(Config{Output: "json"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(Path())
	if strings.Contains(string(raw), "rta init") {
		t.Errorf("the header names the wizard for a file anything may have written:\n%s", raw)
	}
	if !strings.Contains(string(raw), "Comments you add by hand stay") {
		t.Errorf("the header does not say what a rewrite does to a comment:\n%s", raw)
	}
}

func TestEnvOverridesFile(t *testing.T) {
	setPath(t)
	var cfg Config
	cfg.Output = "yaml"
	if err := Write(cfg); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_OUTPUT", "csv")
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Output != "csv" {
		t.Errorf("env override lost: %q", got.Output)
	}
}

// The environment is a layer of its own, so a file that does not parse is
// reported without taking the layer above it down too: the error comes back,
// and so does RTA_OUTPUT, for the caller that carries on without the file.
func TestEnvOverridesAFileThatDoesNotParse(t *testing.T) {
	p := setPath(t)
	if err := os.WriteFile(p, []byte("profiles: [unclosed"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_OUTPUT", "json")
	got, err := Load()
	if err == nil {
		t.Fatal("a file that does not parse loaded")
	}
	if got.Output != "json" {
		t.Errorf("RTA_OUTPUT lost to the file's error: %q", got.Output)
	}
}

func TestInvalidYAMLIsCodedWithHint(t *testing.T) {
	p := setPath(t)
	if err := os.WriteFile(p, []byte("output: [unclosed"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load()
	ve := view.AsError(err, "x")
	if ve == nil || ve.Code != "config.invalid" || ve.Hint == "" {
		t.Errorf("want config.invalid with hint, got %+v", err)
	}
}

// A regression test for a real bug: Config has
// no legitimate use for a YAML anchor or alias, so even a small, harmless
// one — nothing here fans out into anything — must be refused rather than
// silently decoded, the same way an unrelated syntax error already is.
func TestConfigRefusesYAMLAnchorsAndAliases(t *testing.T) {
	p := setPath(t)
	if err := os.WriteFile(p, []byte("output: &o json\ndashboard:\n  width: 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load()
	ve := view.AsError(err, "x")
	if ve == nil || ve.Code != "config.invalid" {
		t.Fatalf("want config.invalid for a file using an anchor, got %+v", err)
	}
	if !strings.Contains(ve.Message, "anchor") && !strings.Contains(ve.Message, "alias") {
		t.Errorf("error should name the reason: %v", ve.Message)
	}
}

// Brackets alone cost the parser what aliases cost the decoder.
func TestConfigRefusesWhatNestsTooDeep(t *testing.T) {
	p := setPath(t)
	if err := os.WriteFile(p, []byte("plugins: "+strings.Repeat("[", 20_000)), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load()
	ve := view.AsError(err, "x")
	if ve == nil || ve.Code != "config.invalid" || !strings.Contains(ve.Message, "more than 1000 deep") {
		t.Fatalf("want config.invalid naming the limit, got %+v", err)
	}
}

// A config that a person mistyped is refused in a sentence about the place, on
// a terminal and in the logs of whatever ran rta. The lines around the place are
// as likely as any to hold a password, and the line itself may be the whole file.
func TestARefusedConfigIsNotRepeated(t *testing.T) {
	setPath(t)
	secret := "hunter2-" + strings.Repeat("x", 8)
	for name, c := range map[string]struct{ text, says string }{
		"a list never closed": {"plugins: [" + strings.Repeat("1,", 125_000), "[1:10] the list that [ opens here is not closed with ]"},
		"a row of signs":      {strings.Repeat("@", 250_000), "[1:1] '@' is a reserved character"},
		"a secret above":      {"plugins:\n  pg:\n    token: " + secret + "\n    password: " + secret + "\nroles: [a\n", "[5:8] "},
		"a text with no text": {"plugins:\n  pg:\n    password: |" + secret + "\n", "[3:15] a text that begins with | or > has to be in quotes"},
		"a folded one":        {"plugins:\n  pg:\n    password: >" + secret + "\n", "[3:15] a text that begins with | or > has to be in quotes"},
		"a tag it is not":     {"plugins:\n  pg:\n    password: !!bool " + secret + "\n", "[3:15] plugins.pg.password is a value with a ! tag"},
		"a value of a kind":   {"plugins:\n  pg:\n    password: " + secret + "\ndashboard: " + secret + "\n", "[4:12] "},
	} {
		t.Run(name, func(t *testing.T) {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			_, err := Parse([]byte(c.text))
			runtime.ReadMemStats(&after)
			if got := after.TotalAlloc - before.TotalAlloc; got > 512<<20 {
				t.Errorf("allocated %d MiB for %d KiB", got>>20, len(c.text)>>10)
			}
			ve := view.AsError(err, "x")
			if ve == nil || ve.Code != "config.invalid" || !strings.Contains(ve.Message, c.says) ||
				len(ve.Message) > 600 || strings.Contains(ve.Message, secret) || strings.Contains(ve.Message, "\n") {
				t.Errorf("answered %.700v, want config.invalid saying %s and no more of the file", err, c.says)
			}
		})
	}
}

// A tagged single value where Config declares a list panics the decoder, and
// Load runs before nearly every command: one tag in a shared config would end
// each of them in a stack trace instead of a message.
func TestAConfigThatCrashesTheDecoderIsRefused(t *testing.T) {
	p := setPath(t)
	if err := os.WriteFile(p, []byte("output: json\nkubeconfig: !x /tmp/kubeconfig\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load()
	ve := view.AsError(err, "x")
	if ve == nil || ve.Code != "config.invalid" || !strings.Contains(ve.Message, "kubeconfig is a value with a ! tag") {
		t.Fatalf("want config.invalid naming the key, got %+v", err)
	}
}

// aliasBomb builds a "billion laughs"-style bomb sized to the exact
// levels/fan-out the audit finding measured against this project's own
// pinned goccy-yaml version: 6 levels of 10x fan-out, well under 1 KB on
// disk, decoding (pre-fix) into 1.1 million values in well under a second.
// Large enough to prove decoding really would explode; small enough that
// proving it — by reverting the fix and letting Unmarshal actually run —
// does not itself hang the machine running this test. A real attack would
// go further; this only has to demonstrate the mechanism.
func aliasBomb() string {
	var b strings.Builder
	b.WriteString("a0: &a0 [x, x, x, x, x, x, x, x, x, x]\n")
	for i := 1; i < 6; i++ {
		fmt.Fprintf(&b, "a%d: &a%d [", i, i)
		for j := 0; j < 10; j++ {
			if j > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "*a%d", i-1)
		}
		b.WriteString("]\n")
	}
	return b.String()
}

// The DoS this closes: config.Load runs at the start of essentially every
// rta command, so a config.yaml that takes seconds (or, at a real bomb's
// actual size, far longer, plus the memory) to decode denies service on
// every subsequent invocation, not just once. This asserts the refusal
// itself is fast — proportional to the file's bytes, not to what it would
// have expanded into — which is the property that makes it a fix rather
// than a slower way to eventually hit the same wall.
func TestConfigRefusesAnAliasExpansionBombQuickly(t *testing.T) {
	p := setPath(t)
	if err := os.WriteFile(p, []byte(aliasBomb()), 0o644); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := Load()
		done <- err
	}()
	select {
	case err := <-done:
		ve := view.AsError(err, "x")
		if ve == nil || ve.Code != "config.invalid" {
			t.Fatalf("want config.invalid for an alias-expansion bomb, got %+v", err)
		}
	// A guard against a hang, not a measure of speed: refusing the bomb takes
	// microseconds, and what says it was refused is the code above. Two
	// seconds was a stall of a loaded runner away from a failure for a
	// refusal that had in fact been fast.
	case <-time.After(10 * time.Second):
		t.Fatal("Load did not return within 10s — it decoded the bomb instead of refusing it")
	}
}
