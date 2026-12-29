package policy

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

// chdir moves into dir for the test, so the walk-up has something to find.
func chdir(t *testing.T, dir string) {
	t.Helper()
	// t.Chdir rather than os.Chdir: the working directory is process-global,
	// the suite runs with -shuffle=on, and t.Chdir both restores it and
	// refuses to run in a parallel test — which os.Chdir would silently do.
	t.Chdir(dir)
}

// isolate points the operator-config source somewhere empty, so a policy file
// on the machine running the tests cannot change what they measure.
func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("RTA_POLICY", "")
	// Cleared too, now that the operator policy path is derived from the
	// config location: a runner with RTA_CONFIG exported would otherwise
	// point every test at a real file on that machine.
	t.Setenv("RTA_CONFIG", "")
}

func write(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, RepoFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The default must be nothing. A machine with no policy file has to behave
// exactly as it did before this package existed.
func TestNoFileConstrainsNothing(t *testing.T) {
	isolate(t)
	chdir(t, t.TempDir())
	c, verr := Load()
	if verr != nil {
		t.Fatal(verr)
	}
	if !c.Empty() {
		t.Fatalf("a machine with no policy file got a ceiling: %+v", c)
	}
}

func TestAFileIsFoundOnTheWayUp(t *testing.T) {
	isolate(t)
	root := t.TempDir()
	deep := filepath.Join(root, "a", "b", "c")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, root, "max-ttl: 15m\nnever: [pg.dump]\n")
	chdir(t, deep)

	c, verr := Load()
	if verr != nil {
		t.Fatal(verr)
	}
	if c.MaxTTL != 15*time.Minute {
		t.Errorf("MaxTTL = %v, want 15m — the walk did not reach the repository root", c.MaxTTL)
	}
	if c.Forbids("pg.dump", "", "") == "" {
		t.Error("a target the file forbids was allowed")
	}
}

// **The whole safety argument in one test.** Several files intersect, and on
// every axis the strictest wins — so a nested file can tighten and can never
// loosen, which is what makes it safe to find one by walking up from wherever
// the process happens to be.
func TestNestedFilesTightenAndNeverLoosen(t *testing.T) {
	isolate(t)
	root := t.TempDir()
	inner := filepath.Join(root, "inner")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, root, "max-ttl: 15m\nnever: [pg.dump]\n")
	// The inner file asks for *more* time and forbids something else. The
	// extra time must be ignored; the extra prohibition must be honoured.
	write(t, inner, "max-ttl: 24h\nnever: [vault.snapshot]\n")
	chdir(t, inner)

	c, verr := Load()
	if verr != nil {
		t.Fatal(verr)
	}
	if c.MaxTTL != 15*time.Minute {
		t.Errorf("MaxTTL = %v, want 15m — a nested file widened the ceiling above it", c.MaxTTL)
	}
	for _, target := range []string{"pg.dump", "vault.snapshot"} {
		if c.Forbids(target, "", "") == "" {
			t.Errorf("%s was allowed — the union of prohibitions was not taken", target)
		}
	}

	// **And the other direction, which is the half that actually distinguishes
	// the rule.** Above, the stricter file is also the last one the walk
	// visits, so "the strictest wins" and "the last one wins" give the same
	// answer and the assertion cannot tell them apart — a probe that replaced
	// the comparison with "take whatever is set" passed it. Here the *inner*
	// file is the stricter one, so only the real rule gives 5m.
	write(t, root, "max-ttl: 1h\n")
	write(t, inner, "max-ttl: 5m\n")
	c, verr = Load()
	if verr != nil {
		t.Fatal(verr)
	}
	if c.MaxTTL != 5*time.Minute {
		t.Errorf("MaxTTL = %v, want 5m — the strictest value did not win, the last one did", c.MaxTTL)
	}
}

func TestForbidsCoversTheAxesItClaims(t *testing.T) {
	c := Ceiling{
		Never:        []string{"pg.dump", "vault"},
		NeverProfile: []string{"prod"},
		RequireScope: []string{"kv.get"},
	}
	for _, tc := range []struct {
		name                   string
		target, scope, profile string
		forbidden              bool
	}{
		{"a forbidden capability", "pg.dump", "", "", true},
		{"a capability inside a forbidden namespace", "vault.kv.get", "x", "", true},
		{"a namespace grant on a forbidden namespace", "vault", "", "", true},
		// The reverse containment: "pg" is not itself in Never, but it
		// reaches "pg.dump", which is — a namespace grant must not walk
		// through a forbidden capability inside it.
		{"a namespace grant containing a forbidden capability", "pg", "", "", true},
		{"an ordinary capability", "kv.set", "k", "", false},
		{"a forbidden connection", "pg.query", "", "prod", true},
		// The ceiling names the environment, and an instance is inside it:
		// `never-profile: [prod]` that let `prod/analytics` through would be
		// bypassable by one slash.
		{"an instance of a forbidden connection", "pg.query", "", "prod/analytics", true},
		{"another connection", "pg.query", "", "staging", false},
		{"an instance of another connection", "pg.query", "", "staging/analytics", false},
		// The "every secret at once" grant, which is the pressure folder
		// scopes exist to relieve — refused here, and the scoped one allowed.
		{"an unscoped grant where a record is required", "kv.get", "", "", true},
		{"the same grant with a record", "kv.get", "db-password", "", false},
		{"the same grant with a folder", "kv.get", "prod/", "", false},
		// The reverse containment for require-scope: an unscoped namespace
		// grant on "kv" also reaches "kv.get", so it must be refused too.
		{"a namespace grant containing a scope-required capability", "kv", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			why := c.Forbids(tc.target, tc.scope, tc.profile)
			if (why != "") != tc.forbidden {
				t.Errorf("Forbids = %q, want forbidden=%v", why, tc.forbidden)
			}
		})
	}
}

// Forbids used to derive a target's namespace with its own hand-rolled copy
// of plugin.Namespace rather than calling it, and the two disagreed on a
// leading-dot target: plugin.Namespace(".vault") is "" (Cut splits at the
// dot, which sits at index 0, into an empty prefix), while the hand-rolled
// version's `i > 0` check treated that same index 0 as "no dot found" and
// returned the string unchanged.
//
// An empty Never entry is what turns that disagreement into two different
// verdicts to tell apart: the hand-rolled version never produced "" for any
// input, so it never matched such an entry, while plugin.Namespace does for
// exactly the leading-dot case this covers. An ordinary capability or
// namespace entry cannot show the same difference — both versions derive a
// "kv.get"-shaped target identically and disagree only here.
func TestForbidsUsesPluginNamespaceNotAHandRolledCopy(t *testing.T) {
	c := Ceiling{Never: []string{""}}
	if why := c.Forbids(".vault", "", ""); why == "" {
		t.Fatal("a leading-dot target was not forbidden by an empty Never entry — " +
			"Forbids is not deriving its namespace the way plugin.Namespace does")
	}
}

// A policy that cannot be parsed is not a policy, and must not read as an
// absent one — that is the failure this whole package is written against.
// The subtract-only property this package rests on is an argument about
// authority, and it does not reach availability. A hostile repository ships
// this file, Load walks up to 64 parents to find it, and Ceiling() is
// deliberately uncached — so every gated call re-reads it. Unguarded, 510
// bytes aimed at any declared []string field here cost 37.8 seconds and
// 34.7 GB before the decoder gave up on a type mismatch, which means the
// mismatch is not a defense: the memory is committed before the error.
//
// Asserting the refusal is *fast* is the point. A slow refusal is the same
// wall reached by a longer route.
func TestAPolicyBombIsRefusedBeforeItIsDecoded(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("a0: &a0 [x, x, x, x, x, x, x, x, x, x]\n")
	for i := 1; i < 6; i++ {
		fmt.Fprintf(&b, "a%d: &a%d [", i, i)
		for j := range 10 {
			if j > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "*a%d", i-1)
		}
		b.WriteString("]\n")
	}
	// Aimed at a field Ceiling actually declares: an anchor chain sitting in
	// keys it ignores is skipped cheaply, so a bomb in an undeclared key
	// would prove nothing.
	fmt.Fprintf(&b, "never: [*a5, *a5, *a5, *a5, *a5, *a5, *a5, *a5, *a5, *a5]\n")
	write(t, dir, b.String())
	chdir(t, dir)

	done := make(chan *view.Error, 1)
	go func() {
		_, verr := Load()
		done <- verr
	}()
	select {
	case verr := <-done:
		if verr == nil {
			t.Fatal("an alias-expansion bomb loaded as a policy")
		}
		if verr.Code != "policy.malformed" {
			t.Fatalf("want policy.malformed, got %s: %s", verr.Code, verr.Message)
		}
	// A guard against a hang, not a measure of speed: refusing the bomb takes
	// microseconds, and what says it was refused is the code above. Two
	// seconds was a stall of a loaded runner away from a failure for a
	// refusal that had in fact been fast.
	case <-time.After(10 * time.Second):
		t.Fatal("Load did not return within 10s — it expanded the bomb instead of refusing it")
	}
}

// A tagged single value where Ceiling declares a list panics the decoder, and one
// that is missing where the tag was given another meaning the parser before it.
// A policy is a file a cloned repository can ship: every gated call made in it
// would end in a stack trace. The crash is the file's refusal instead.
func TestAPolicyThatCrashesTheDecoderIsRefused(t *testing.T) {
	for _, policy := range []string{"never: !x pg.dump\n", "%TAG !! !x\n---\nnever: !!str\n"} {
		_, verr := Parse("p.yaml", []byte(policy))
		if verr == nil || verr.Code != "policy.malformed" || !strings.Contains(verr.Message, "crashes the YAML decoder") {
			t.Errorf("%q: %v, want policy.malformed saying the decoder crashed", policy, verr)
		}
	}
}

// A bound written after a `---` line was dropped while the file still looked
// like it constrained, as one under a misspelled key would be.
func TestAPolicyOfTwoDocumentsIsRefused(t *testing.T) {
	_, verr := Parse("p.yaml", []byte("max-ttl: 1h\n---\nnever: [kv.get]\n"))
	if verr == nil || verr.Code != "policy.malformed" || !strings.Contains(verr.Message, "second document on line 2") {
		t.Fatalf("a policy of two documents: %v, want policy.malformed naming the line of the second", verr)
	}
}

// Brackets alone do what aliases do, and to the parser: a policy that nests
// deeper than any policy does is refused before either has read it.
func TestAPolicyThatNestsTooDeepIsRefused(t *testing.T) {
	_, verr := Parse("p.yaml", []byte("never: "+strings.Repeat("[", 20_000)))
	if verr == nil || verr.Code != "policy.malformed" || !strings.Contains(verr.Message, "more than 1000 deep") {
		t.Fatalf("a policy of brackets: %v, want policy.malformed naming the limit", verr)
	}
}

// Every gated call reads the policy again, and a cloned repository chooses what
// is in it: whatever that is, a file of a size rta takes is read or refused for
// what its length costs, and refused in a sentence. One that YAML has no reading
// of cost gigabytes in the refusal alone, which wrote the file out.
func TestAPolicyCostsWhatItsLengthDoes(t *testing.T) {
	var roles strings.Builder
	for i := range 9_000 {
		fmt.Fprintf(&roles, "  r%d: {grants: [a]}\n", i)
	}
	for name, c := range map[string]struct{ policy, says string }{
		"a list never closed":     {"never: [" + strings.Repeat("1,", 125_000), "[1:8] the list that [ opens here is not closed with ]"},
		"a row of signs":          {strings.Repeat("@", 250_000), "'@' is a reserved character"},
		"blanks after a text":     {"never: |\n  " + strings.Repeat("x", 250_000) + strings.Repeat("\n", 1000), "blank lines"},
		"thousands of empty tags": {"never: [" + strings.Repeat("!!int,", 40_000) + "]", ""},
		"thousands of roles":      {"roles:\n" + roles.String(), ""},
	} {
		t.Run(name, func(t *testing.T) {
			if len(c.policy) > maxPolicyFile {
				t.Fatalf("%d bytes is more than a policy may be", len(c.policy))
			}
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			_, verr := Parse("p.yaml", []byte(c.policy))
			runtime.ReadMemStats(&after)
			if got := after.TotalAlloc - before.TotalAlloc; got > 512<<20 {
				t.Errorf("allocated %d MiB for %d KiB", got>>20, len(c.policy)>>10)
			}
			switch {
			case c.says == "":
				if verr != nil {
					t.Errorf("refused: %.300v", verr)
				}
			case verr == nil || verr.Code != "policy.malformed" || !strings.Contains(verr.Message, c.says) || len(verr.Message) > 600:
				t.Errorf("answered %.700v, want policy.malformed saying %s", verr, c.says)
			}
		})
	}
}

// A key that is no text is as stray as a misspelled one, and hides none that is:
// nor do two that are read as the same number, which only the second reading of
// the file refuses.
func TestAPolicyKeyThatIsNoTextIsRefused(t *testing.T) {
	for _, policy := range []string{"1: x\nnever: [pg.dump]\n", "1: x\nnevr: [pg.dump]\n", "[a]: x\nnevr: [pg.dump]\n", "true: x\n",
		"!!float nevr: [pg.dump]\n!!float max-tll: 1h\n"} {
		if c, verr := Parse("p.yaml", []byte(policy)); verr == nil {
			t.Errorf("%q is read as %+v", policy, c)
		}
	}
}

func TestAMalformedPolicyIsAnErrorAndNotAnAbsentOne(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	write(t, dir, "max-ttl: [this is not a duration]\n")
	chdir(t, dir)
	if _, verr := Load(); verr == nil {
		t.Fatal("a malformed policy file loaded as an empty ceiling, which is the " +
			"one outcome that must not happen quietly")
	}

	write(t, dir, "max-ttl: soon\n")
	verr := func() error {
		_, v := Load()
		if v == nil {
			return nil
		}
		return v
	}()
	if verr == nil {
		t.Fatal("max-ttl that is not a duration was accepted")
	}
}

// An explicit path that is not there is somebody's mistake, and running with
// no ceiling because of it is exactly what this must not do.
func TestAnExplicitPathThatIsMissingIsRefused(t *testing.T) {
	isolate(t)
	chdir(t, t.TempDir())
	t.Setenv("RTA_POLICY", filepath.Join(t.TempDir(), "nope.yaml"))
	if _, verr := Load(); verr == nil {
		t.Fatal("RTA_POLICY naming a file that does not exist ran with no ceiling")
	}
}

// **A link to a policy that is not there is a policy that went missing.** A ceiling kept in
// a dotfiles folder, or shared between repositories, is a link here, and when what it names
// was moved the machine ran with no ceiling and nothing said so.
func TestALinkToAPolicyThatIsNotThereIsRefused(t *testing.T) {
	for name, link := range map[string]func(dir string) string{
		"the repository's":   func(dir string) string { return filepath.Join(dir, RepoFile) },
		"one further up":     func(dir string) string { return filepath.Join(filepath.Dir(dir), RepoFile) },
		"the operator's own": func(string) string { return OperatorPath() },
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			dir := filepath.Join(t.TempDir(), "project")
			at := link(dir)
			for _, d := range []string{dir, filepath.Dir(at)} {
				if err := os.MkdirAll(d, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			chdir(t, dir)
			policy := filepath.Join(t.TempDir(), "policy.yaml")
			if err := os.WriteFile(policy, []byte("never:\n  - kv.get\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(policy, at); err != nil {
				t.Fatal(err)
			}
			if c, verr := Load(); verr != nil || c.Empty() {
				t.Fatalf("a link to a policy that is there gives %+v, %v", c, verr)
			}
			if err := os.Remove(policy); err != nil {
				t.Fatal(err)
			}
			if c, verr := Load(); verr == nil || verr.Code != "policy.link.broken" {
				t.Errorf("a link that leads nowhere gives %+v, %v", c, verr)
			}
		})
	}
}

// The ceiling is written with the same units as everywhere else, a day included.
func TestMaxTTLTakesADay(t *testing.T) {
	isolate(t)
	root := t.TempDir()
	write(t, root, "max-ttl: 1d\n")
	chdir(t, root)
	c, verr := Load()
	if verr != nil {
		t.Fatal(verr)
	}
	if c.MaxTTL != 24*time.Hour {
		t.Errorf("MaxTTL = %v, want 24h", c.MaxTTL)
	}
}

// A file is judged from its bytes by the same code that loads it, so what a
// command says a file holds is what the gate will enforce, with the same
// refusals: a key nothing claims is not dropped on the way.
func TestParseReadsABufferAsLoadReadsAFile(t *testing.T) {
	c, verr := Parse("p.yaml", []byte("max-ttl: 5m\nnever: [pg.dump]\n"))
	if verr != nil {
		t.Fatal(verr)
	}
	if c.MaxTTL != 5*time.Minute || len(c.Never) != 1 || c.Never[0] != "pg.dump" || c.Where() != "p.yaml" {
		t.Errorf("parsed %+v", c)
	}
	if _, verr := Parse("p.yaml", []byte("nevr: [pg.dump]\n")); verr == nil || verr.Code != "policy.unknownkey" {
		t.Errorf("a misspelt key was read as %v, want policy.unknownkey", verr)
	}
}

// Replacing a ceiling with another is a loosening on any axis where something
// it forbade stops being forbidden, and each axis says what, so a refusal can
// name them and a person can see which line of their file was about to go.
func TestLoosensNamesEveryAxisThatWouldStopForbidding(t *testing.T) {
	standing := Ceiling{
		MaxTTL:       5 * time.Minute,
		Never:        []string{"pg.dump", "vault.snapshot", "kv.get"},
		NeverProfile: []string{"production"},
		RequireScope: []string{"kv.get"},
	}
	got := strings.Join(Loosens(standing, Ceiling{MaxTTL: time.Hour}), "\n")
	for _, want := range []string{
		"max-ttl 5m would become 1h",
		"never: pg.dump, vault.snapshot, kv.get",
		"never-profile: production",
		"require-scope: kv.get",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no line says %q:\n%s", want, got)
		}
	}
	if n := len(Loosens(standing, Ceiling{MaxTTL: time.Hour})); n != 4 {
		t.Errorf("%d loosenings, want one per axis (4):\n%s", n, got)
	}
	if got := Loosens(standing, Ceiling{}); len(got) != 4 || !strings.Contains(got[0], "max-ttl 5m would become no limit") {
		t.Errorf("a ceiling with no cap loosens max-ttl to nothing, got %q", got)
	}
}

// Tightening, or standing still, is not a loosening, and what a wider entry
// already covers is not dropped: `pg` in never forbids `pg.dump` too, and the
// reverse is a loosening, since a plugin's other capabilities would open.
func TestLoosensLeavesWhatIsKeptAlone(t *testing.T) {
	for name, c := range map[string]struct{ standing, next Ceiling }{
		"nothing stands":    {Ceiling{}, Ceiling{MaxTTL: time.Hour}},
		"a longer cap":      {Ceiling{MaxTTL: 2 * time.Hour}, Ceiling{MaxTTL: time.Hour}},
		"the same cap":      {Ceiling{MaxTTL: time.Hour}, Ceiling{MaxTTL: time.Hour}},
		"a cap where none":  {Ceiling{Never: []string{"pg.dump"}}, Ceiling{MaxTTL: time.Hour, Never: []string{"pg.dump"}}},
		"a wider never":     {Ceiling{Never: []string{"pg.dump"}}, Ceiling{Never: []string{"pg"}}},
		"the same profile":  {Ceiling{NeverProfile: []string{"prod"}}, Ceiling{NeverProfile: []string{"prod"}}},
		"a whole instance":  {Ceiling{NeverProfile: []string{"prod/analytics"}}, Ceiling{NeverProfile: []string{"prod"}}},
		"a wider requireSc": {Ceiling{RequireScope: []string{"kv.get"}}, Ceiling{RequireScope: []string{"kv"}}},
	} {
		if got := Loosens(c.standing, c.next); len(got) != 0 {
			t.Errorf("%s: reported %q", name, got)
		}
	}
	for name, c := range map[string]struct{ standing, next Ceiling }{
		"a narrower never":  {Ceiling{Never: []string{"pg"}}, Ceiling{Never: []string{"pg.dump"}}},
		"another profile":   {Ceiling{NeverProfile: []string{"prod"}}, Ceiling{NeverProfile: []string{"staging"}}},
		"a narrower prof":   {Ceiling{NeverProfile: []string{"prod"}}, Ceiling{NeverProfile: []string{"prod/analytics"}}},
		"another requireSc": {Ceiling{RequireScope: []string{"kv.get"}}, Ceiling{RequireScope: []string{"s3.object.get"}}},
	} {
		if got := Loosens(c.standing, c.next); len(got) != 1 {
			t.Errorf("%s: reported %q, want the one axis", name, got)
		}
	}
}
