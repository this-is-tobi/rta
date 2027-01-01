package plugintrust

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	digestA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	digestB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	// digestC and digestD share an 8-character prefix and diverge after it —
	// two real, distinct digests a short prefix cannot tell apart, which is
	// exactly the fixture an ambiguous-prefix test needs and digestA/digestB
	// (no shared prefix at all) cannot provide.
	digestC = "cafe000011111111111111111111111111111111111111111111111111111111"
	digestD = "cafe000022222222222222222222222222222222222222222222222222222222"
)

// isolated points the record at a directory of its own, so nothing here can
// read or write the developer's own list of what may run on their machine.
func isolated(t *testing.T) {
	t.Helper()
	t.Setenv("RTA_SYSTEM_DIR", "")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
}

func TestTrustRoundTrips(t *testing.T) {
	isolated(t)
	if Load().Trusts(digestA) {
		t.Fatal("an empty record trusted something")
	}
	if verr := Add(digestA, "pg", "/usr/local/bin/rta-plugin-pg"); verr != nil {
		t.Fatal(verr)
	}
	s := Load()
	if !s.Trusts(digestA) {
		t.Error("what was just trusted is not trusted")
	}
	if s.Trusts(digestB) {
		t.Error("trusting one artifact trusted another")
	}
	e := s.Entries()
	if len(e) != 1 || e[0].Label() != "pg" || e[0].At.IsZero() {
		t.Errorf("entry = %+v, want the name and the moment recorded", e)
	}
}

// The empty digest is the load-bearing zero value: every failure path in
// Identify hands back an empty Identity, and a caller that could not hash a
// file must not get "yes" by default.
func TestTheEmptyDigestIsNeverTrusted(t *testing.T) {
	isolated(t)
	if verr := Add("", "", ""); verr == nil {
		t.Error("an artifact with no digest was accepted")
	}
	if Load().Trusts("") {
		t.Error("the empty digest is trusted")
	}
	// Even with entries present — the check is on the argument, not on the
	// record being empty.
	if verr := Add(digestA, "pg", ""); verr != nil {
		t.Fatal(verr)
	}
	if Load().Trusts("") {
		t.Error("the empty digest is trusted once something else is")
	}
}

// It is a list of what this machine will execute. Nobody else's business to
// read on a shared box, and nobody else's business at all to write.
func TestTheRecordIsNotWorldReadable(t *testing.T) {
	isolated(t)
	if verr := Add(digestA, "pg", ""); verr != nil {
		t.Fatal(verr)
	}
	info, err := os.Stat(Path())
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("mode = %04o, want 0600", perm)
	}
}

// Trusting the same artifact twice is a person re-running a command after
// moving a binary, not an error to teach them about.
func TestTrustingTwiceRefreshesRatherThanDuplicates(t *testing.T) {
	isolated(t)
	for _, path := range []string{"/opt/one/rta-plugin-pg", "/opt/two/rta-plugin-pg"} {
		if verr := Add(digestA, "pg", path); verr != nil {
			t.Fatal(verr)
		}
	}
	e := Load().Entries()
	if len(e) != 1 {
		t.Fatalf("entries = %d, want one per artifact", len(e))
	}
	if e[0].Path != "/opt/two/rta-plugin-pg" {
		t.Errorf("path = %q, want where it was last seen", e[0].Path)
	}
}

// An operator taking a plugin back has a name in their head, and every digest
// that name ever had is a thing they want gone.
func TestUntrustByNameTakesEveryDigestThatNameHad(t *testing.T) {
	isolated(t)
	for _, d := range []string{digestA, digestB} {
		if verr := Add(d, "pg", ""); verr != nil {
			t.Fatal(verr)
		}
	}
	if verr := Add("cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
		"s3", ""); verr != nil {
		t.Fatal(verr)
	}
	n, verr := Remove("pg")
	if verr != nil {
		t.Fatal(verr)
	}
	if n != 2 {
		t.Errorf("withdrew %d, want both of pg's artifacts", n)
	}
	s := Load()
	if s.Trusts(digestA) || s.Trusts(digestB) {
		t.Error("a withdrawn artifact is still trusted")
	}
	if s.Len() != 1 {
		t.Errorf("removing pg took %d other entries with it", 1-s.Len())
	}
}

func TestUntrustByDigestPrefixTakesExactlyOne(t *testing.T) {
	isolated(t)
	for _, d := range []string{digestA, digestB} {
		if verr := Add(d, "pg", ""); verr != nil {
			t.Fatal(verr)
		}
	}
	n, verr := Remove(digestA[:12])
	if verr != nil {
		t.Fatal(verr)
	}
	if n != 1 {
		t.Fatalf("withdrew %d, want exactly the one named", n)
	}
	if !Load().Trusts(digestB) {
		t.Error("a digest prefix took an artifact it did not name")
	}
	// Short enough to be ambiguous is refused rather than guessed at: this is
	// a security control, and "a" matching every digest starting with 'a' is
	// not something to do quietly.
	if n, _ := Remove("a"); n != 0 {
		t.Errorf("a one-character prefix withdrew %d approvals", n)
	}
}

// A prefix long enough to pass the registry.MinPinLen floor can still name more
// than one real, distinct artifact once the trust store holds enough of
// them — the doc comment's "one artifact and nothing else" promise is about
// the outcome, not about the length typed. Removing both silently would be
// the same failure a one-character prefix already refuses, just reached a
// different way; refusing and naming both is what keeps the promise.
func TestUntrustByAnAmbiguousPrefixIsRefused(t *testing.T) {
	isolated(t)
	for _, d := range []string{digestC, digestD} {
		if verr := Add(d, "", ""); verr != nil {
			t.Fatal(verr)
		}
	}
	prefix := digestC[:registry.MinPinLen] // "cafe0000" — where digestC and digestD diverge
	if digestD[:registry.MinPinLen] != prefix {
		t.Fatalf("test fixture bug: digestC and digestD do not share %q", prefix)
	}

	n, verr := Remove(prefix)
	if n != 0 {
		t.Errorf("an ambiguous prefix withdrew %d approvals, want none", n)
	}
	if verr == nil {
		t.Fatal("an ambiguous prefix was accepted rather than refused")
	}
	s := Load()
	if !s.Trusts(digestC) || !s.Trusts(digestD) {
		t.Error("an ambiguous prefix removed an artifact anyway")
	}

	// The full digest is never ambiguous, collision aside, and must still
	// work even though its own 12-character prefix is shared with another
	// trusted artifact.
	n, verr = Remove(digestC)
	if verr != nil {
		t.Fatal(verr)
	}
	if n != 1 {
		t.Fatalf("withdrew %d for the full digest, want exactly one", n)
	}
	if !Load().Trusts(digestD) {
		t.Error("removing one full digest took an unrelated artifact that merely shared a prefix")
	}
}

func TestUntrustingWhatIsNotThereChangesNothing(t *testing.T) {
	isolated(t)
	if verr := Add(digestA, "pg", ""); verr != nil {
		t.Fatal(verr)
	}
	n, verr := Remove("weather")
	if verr != nil {
		t.Fatal(verr)
	}
	if n != 0 {
		t.Errorf("withdrew %d approvals for a plugin that was never trusted", n)
	}
	if !Load().Trusts(digestA) {
		t.Error("removing an unknown name dropped a real entry")
	}
}

// A write must never rewrite a record it could not read.
//
// Load is deliberately fail-closed — an unreadable record trusts nothing —
// and read() failing open in the same direction is the opposite mistake: an
// empty list handed to a caller that writes it back with one entry in it,
// destroying every prior approval and reporting success. A hand-edited file,
// a file another user owns in a writable directory, or a future format change
// would each have done it silently.
func TestAWriteRefusesToClobberAnUnreadableRecord(t *testing.T) {
	for _, tc := range []struct {
		name  string
		write func(t *testing.T, path string)
	}{
		{"corrupt", func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"truncated", func(t *testing.T, path string) {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolated(t)
			tc.write(t, Path())
			before, err := os.ReadFile(Path())
			if err != nil {
				t.Fatal(err)
			}
			if verr := Add(digestA, "pg", ""); verr == nil {
				t.Fatal("a write over an unreadable record was accepted")
			}
			after, err := os.ReadFile(Path())
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Errorf("the record was rewritten anyway:\n%q\n%q", before, after)
			}
			if _, verr := Remove("pg"); verr == nil {
				t.Error("a removal over an unreadable record was accepted")
			}
		})
	}

	// An absent file is not a failure: that is a machine with nothing
	// trusted yet, and the first `rta plugin trust` has to work.
	t.Run("absent", func(t *testing.T) {
		isolated(t)
		if verr := Add(digestA, "pg", ""); verr != nil {
			t.Fatalf("the first approval on a clean machine failed: %v", verr)
		}
		if !Load().Trusts(digestA) {
			t.Error("the first approval did not take")
		}
	})
}

// The dangerous direction is a lost untrust: an approval that resurrects
// itself is the one outcome a revocation must not have.
func TestConcurrentWritesDoNotResurrectAWithdrawnApproval(t *testing.T) {
	isolated(t)
	for _, d := range []string{digestA, digestB} {
		if verr := Add(d, "pg", ""); verr != nil {
			t.Fatal(verr)
		}
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = Remove(digestA[:12])
	}()
	go func() {
		defer wg.Done()
		_ = Add("dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd", "s3", "")
	}()
	wg.Wait()

	s := Load()
	if s.Trusts(digestA) {
		t.Error("a withdrawn approval came back")
	}
	if !s.Trusts(digestB) {
		t.Error("an unrelated approval was lost")
	}
}

// Trusting one artifact under two names must not lose the first.
//
// One file can sit on $PATH twice — a copy, a symlink, a rename during a
// migration — and each is discovered under its own name. Recording only the
// most recent one made `rta plugin untrust <the other name>` answer "nothing
// trusted is called that", while the artifact stayed trusted and kept
// executing on the next `rta`, including the one a tab press runs.
//
// The failure direction is what makes it worth a field: the operator is told
// the revocation did not happen, which is the opposite of the truth about the
// approval, and they are told it about the exact name they typed.
func TestAnArtifactIsWithdrawnByAnyNameItWasTrustedUnder(t *testing.T) {
	isolated(t)
	for _, name := range []string{"weather", "forecast"} {
		if verr := Add(digestA, name, "/opt/bin/rta-plugin-"+name); verr != nil {
			t.Fatal(verr)
		}
	}
	e := Load().Entries()
	if len(e) != 1 {
		t.Fatalf("entries = %d, want one per artifact", len(e))
	}
	if !e[0].Knows("weather") || !e[0].Knows("forecast") {
		t.Errorf("names = %v, want both", e[0].Names)
	}
	if e[0].Label() != "forecast" {
		t.Errorf("label = %q, want the most recent name", e[0].Label())
	}

	n, verr := Remove("weather")
	if verr != nil {
		t.Fatal(verr)
	}
	if n != 1 {
		t.Fatalf("withdrew %d under the older name, want the artifact", n)
	}
	if Load().Trusts(digestA) {
		t.Error("the artifact is still trusted after being withdrawn by a name it carried")
	}
}

// A record written before names were a list keeps its label.
//
// Dropping it would reintroduce, as an upgrade, the very miss the list exists
// to remove: every already-trusted plugin would stop answering to the name it
// was trusted under, which is the name in the operator's head.
func TestALegacyRecordKeepsTheNameItWasTrustedUnder(t *testing.T) {
	isolated(t)
	legacy := `{"trusted":[{"digest":"` + digestA + `","name":"pg","path":"/usr/local/bin/rta-plugin-pg","at":"2026-01-02T03:04:05Z"}]}`
	if err := os.MkdirAll(filepath.Dir(Path()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	e := Load().Entries()
	if len(e) != 1 || e[0].Label() != "pg" {
		t.Fatalf("entries = %+v, want the legacy name read as a label", e)
	}
	n, verr := Remove("pg")
	if verr != nil {
		t.Fatal(verr)
	}
	if n != 1 {
		t.Errorf("withdrew %d, want the legacy entry", n)
	}
}

// Allowing a credential location round-trips, and attaches to the artifact
// rather than to the name.
func TestAllowRoundTripsAgainstTheDigest(t *testing.T) {
	isolated(t)
	if verr := Add(digestA, "cnpg", "/usr/local/bin/rta-plugin-cnpg"); verr != nil {
		t.Fatal(verr)
	}
	if got := Load().Allowed(digestA); len(got) != 0 {
		t.Errorf("a freshly trusted artifact is allowed %v — trust is not a grant", got)
	}
	if verr := Allow(digestA, []string{"kubeconfig"}); verr != nil {
		t.Fatal(verr)
	}
	if got := Load().Allowed(digestA); len(got) != 1 || got[0] != "kubeconfig" {
		t.Errorf("Allowed = %v, want [kubeconfig]", got)
	}
	if got := Load().Allowed(digestB); len(got) != 0 {
		t.Errorf("allowing one artifact allowed another: %v", got)
	}
}

// **Allowing bytes that are not even allowed to run is a record that means
// nothing**, and it would outlive the reason it was written: the artifact
// could be trusted later, by somebody who never saw this decision, and arrive
// with a credential grant already attached.
func TestAllowingAnUntrustedArtifactIsRefused(t *testing.T) {
	isolated(t)
	verr := Allow(digestA, []string{"kubeconfig"})
	if verr == nil {
		t.Fatal("an untrusted artifact was allowed a credential location")
	}
	if verr.Code != "plugin.access.untrusted" {
		t.Errorf("code = %s, want plugin.access.untrusted", verr.Code)
	}
	if got := Load().Allowed(digestA); len(got) != 0 {
		t.Errorf("the refusal still wrote something: %v", got)
	}
}

// **Re-trusting the same bytes must not silently revoke.** `rta plugin trust`
// on an artifact already trusted is a refresh — somebody moved the binary, or
// typed the command twice — and dropping the grant there would take a
// permission away with nothing said, at the moment the operator was
// reaffirming the artifact rather than reconsidering it.
func TestTrustingAgainKeepsWhatWasAllowed(t *testing.T) {
	isolated(t)
	if verr := Add(digestA, "cnpg", "/old/path"); verr != nil {
		t.Fatal(verr)
	}
	if verr := Allow(digestA, []string{"kubeconfig"}); verr != nil {
		t.Fatal(verr)
	}
	if verr := Add(digestA, "cnpg", "/new/path"); verr != nil {
		t.Fatal(verr)
	}
	if got := Load().Allowed(digestA); len(got) != 1 || got[0] != "kubeconfig" {
		t.Errorf("Allowed = %v after re-trusting the same bytes, want it kept", got)
	}
}

// And withdrawing trust takes the grant with it: the record is gone, so there
// is nothing left to be allowed. Trusting the artifact again starts from
// nothing, which is the same answer a rebuild gets.
func TestUntrustingTakesTheGrantWithIt(t *testing.T) {
	isolated(t)
	if verr := Add(digestA, "cnpg", "/p"); verr != nil {
		t.Fatal(verr)
	}
	if verr := Allow(digestA, []string{"kubeconfig"}); verr != nil {
		t.Fatal(verr)
	}
	if _, verr := Remove("cnpg"); verr != nil {
		t.Fatal(verr)
	}
	if verr := Add(digestA, "cnpg", "/p"); verr != nil {
		t.Fatal(verr)
	}
	if got := Load().Allowed(digestA); len(got) != 0 {
		t.Errorf("Allowed = %v after untrust and re-trust, want nothing carried over", got)
	}
}

// Allow states the whole grant rather than adding to it, so a location can be
// taken away without taking all of them.
func TestAllowReplacesRatherThanAccumulates(t *testing.T) {
	isolated(t)
	if verr := Add(digestA, "many", "/p"); verr != nil {
		t.Fatal(verr)
	}
	if verr := Allow(digestA, []string{"kubeconfig", "ssh"}); verr != nil {
		t.Fatal(verr)
	}
	if verr := Allow(digestA, []string{"ssh"}); verr != nil {
		t.Fatal(verr)
	}
	got := Load().Allowed(digestA)
	if len(got) != 1 || got[0] != "ssh" {
		t.Errorf("Allowed = %v, want only what the second call stated", got)
	}
	if verr := Allow(digestA, nil); verr != nil {
		t.Fatal(verr)
	}
	if got := Load().Allowed(digestA); len(got) != 0 {
		t.Errorf("Allowed = %v after withdrawing everything", got)
	}
}

// systemRecord writes a trusted.json the way an image build leaves one: under
// the system root, one entry per installed artifact, and points rta at it.
func systemRecord(t *testing.T, entries ...Entry) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("RTA_SYSTEM_DIR", root)
	data, err := json.Marshal(file{Trusted: entries})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "trusted.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// What the image trusted runs, what the operator trusted runs, and each
// entry says which of the two said so. The operator's record is never
// written by reading the image's.
func TestTheSystemRecordIsReadUnderTheOperators(t *testing.T) {
	isolated(t)
	systemRecord(t, Entry{Digest: digestA, Name: "kube", Path: "/usr/local/lib/rta/plugins/bin/rta-plugin-kube"})
	if verr := Add(digestB, "pg", "/home/me/bin/rta-plugin-pg"); verr != nil {
		t.Fatal(verr)
	}
	s := Load()
	if !s.Trusts(digestA) || !s.Trusts(digestB) {
		t.Fatalf("trusts A=%v B=%v, want both", s.Trusts(digestA), s.Trusts(digestB))
	}
	for _, e := range s.Entries() {
		if (e.Digest == digestA) != e.System {
			t.Errorf("entry %s System=%v, want the image's marked and the operator's not", e.Short(), e.System)
		}
	}
	f, verr := read()
	if verr != nil {
		t.Fatal(verr)
	}
	if len(f.Trusted) != 1 || f.Trusted[0].Digest != digestB {
		t.Fatalf("the operator's record holds %+v, want only what the operator trusted", f.Trusted)
	}
}

// An unreadable system record costs the image's plugins and nothing of the
// operator's — each file fails closed on its own.
func TestABrokenSystemRecordCostsOnlyTheImagesPlugins(t *testing.T) {
	isolated(t)
	root := systemRecord(t)
	if err := os.WriteFile(filepath.Join(root, "trusted.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if verr := Add(digestB, "pg", "/home/me/bin/rta-plugin-pg"); verr != nil {
		t.Fatal(verr)
	}
	if s := Load(); s.Trusts(digestA) || !s.Trusts(digestB) {
		t.Fatalf("trusts A=%v B=%v, want only the operator's", s.Trusts(digestA), s.Trusts(digestB))
	}
}

// A credential grant is the operator's decision and lives in the operator's
// record: allowing an image-trusted artifact copies its entry there with the
// grant on it, so `access rm` and untrust can find it later, and the image's
// record is not touched.
func TestAllowingAnImageTrustedArtifactWritesTheOperatorsRecord(t *testing.T) {
	isolated(t)
	root := systemRecord(t, Entry{Digest: digestA, Name: "kube"})
	before, _ := os.ReadFile(filepath.Join(root, "trusted.json"))
	if verr := Allow(digestA, []string{"kubeconfig"}); verr != nil {
		t.Fatal(verr)
	}
	s := Load()
	if got := s.Allowed(digestA); len(got) != 1 || got[0] != "kubeconfig" {
		t.Fatalf("Allowed = %v, want the grant", got)
	}
	for _, e := range s.Entries() {
		if e.Digest == digestA && e.System {
			t.Error("the allowed entry still reads as the image's; the operator's copy should win")
		}
	}
	after, _ := os.ReadFile(filepath.Join(root, "trusted.json"))
	if string(before) != string(after) {
		t.Error("allowing rewrote the system record")
	}
	if verr := Allow(digestB, []string{"kubeconfig"}); verr == nil || verr.Code != "plugin.access.untrusted" {
		t.Fatalf("allowing an artifact nobody trusted: %v, want plugin.access.untrusted", verr)
	}
}

// The image may trust an artifact and nothing more. A credential grant is
// the operator's, for a file on their machine the image has never seen, and
// an allow line in the system record answered it for every user of the image
// at once — read by the sandbox as if the operator had typed it.
func TestTheSystemRecordCannotCarryAnAllow(t *testing.T) {
	isolated(t)
	systemRecord(t, Entry{Digest: digestA, Name: "kube", Allow: []string{"kubeconfig", "ssh"}})
	s := Load()
	if !s.Trusts(digestA) {
		t.Fatal("the image's trust was dropped with its allow")
	}
	if got := s.Allowed(digestA); len(got) != 0 {
		t.Fatalf("Allowed = %v, want nothing the operator did not allow", got)
	}
	// And the operator's own grant starts from nothing, not from the image's.
	if verr := Allow(digestA, []string{"kubeconfig"}); verr != nil {
		t.Fatal(verr)
	}
	if got := Load().Allowed(digestA); !slices.Equal(got, []string{"kubeconfig"}) {
		t.Fatalf("Allowed = %v, want only the operator's grant", got)
	}
}

// The image's trust is the image's to withdraw: untrust names it as such
// instead of reporting that nothing matched, and preview says the same.
// A name nobody holds is still not an error.
func TestUntrustOfAnImageTrustedArtifactIsRefused(t *testing.T) {
	isolated(t)
	systemRecord(t, Entry{Digest: digestA, Name: "kube"})
	for _, which := range []string{"kube", digestA, digestA[:12]} {
		if _, verr := Remove(which); verr == nil || verr.Code != "plugin.untrust.system" {
			t.Errorf("Remove(%q): %v, want plugin.untrust.system", which, verr)
		}
		if _, verr := PreviewRemove(which); verr == nil || verr.Code != "plugin.untrust.system" {
			t.Errorf("PreviewRemove(%q): %v, want plugin.untrust.system", which, verr)
		}
	}
	if n, verr := Remove("nobody"); verr != nil || n != 0 {
		t.Fatalf("Remove of a name nobody holds: %d, %v — want 0 and no error", n, verr)
	}
	if s := Load(); !s.Trusts(digestA) {
		t.Fatal("a refused untrust still took the trust away")
	}
}

// A withdrawal that succeeds can leave the artifact loading: trusting or
// allowing an artifact the image trusts writes the operator a copy, Remove
// takes the copy, and the image's entry is still underneath. SystemTrusted
// is how a surface finds that out before saying "it will not load again".
func TestSystemTrustedNamesWhatAWithdrawalLeavesLoading(t *testing.T) {
	isolated(t)
	systemRecord(t, Entry{Digest: digestA, Name: "kube"})
	if verr := Add(digestA, "kube", "/usr/local/lib/rta/plugins/bin/rta-plugin-kube"); verr != nil {
		t.Fatal(verr)
	}
	if verr := Add(digestB, "pg", "/home/me/bin/rta-plugin-pg"); verr != nil {
		t.Fatal(verr)
	}
	if n, verr := Remove("kube"); verr != nil || n != 1 {
		t.Fatalf("Remove(kube) = %d, %v — want the operator's copy withdrawn", n, verr)
	}
	if !Load().Trusts(digestA) {
		t.Fatal("the fixture is wrong: the image's entry should still trust it")
	}
	for _, which := range []string{"kube", digestA, digestA[:12]} {
		if got := SystemTrusted(which); len(got) != 1 || got[0].Digest != digestA {
			t.Errorf("SystemTrusted(%q) = %v, want the image's entry", which, got)
		}
	}
	for _, which := range []string{"pg", digestB, "nobody"} {
		if got := SystemTrusted(which); len(got) != 0 {
			t.Errorf("SystemTrusted(%q) = %v, want nothing: the image does not trust it", which, got)
		}
	}
}

// A record that is written is one that reads. The approval that no longer fits is
// refused, where the operator is standing, and every other one goes on.
func TestARecordIsNeverWrittenTooLargeToReadBack(t *testing.T) {
	isolated(t)
	// One long name stands for the three thousand approvals that fill a record.
	full := file{Trusted: []Entry{{Digest: digestA, Names: []string{"pg", strings.Repeat("n", maxTrustFile-1000)}}}}
	if verr := write(full); verr != nil {
		t.Fatal(verr)
	}
	var verr *view.Error
	added := 0
	for ; verr == nil && added < 10; added++ {
		verr = Add(fmt.Sprintf("f%063x", added), "redis", "/data/plugins/store/redis/x/rta-plugin-redis")
	}
	if verr == nil || verr.Code != "plugin.trust.full" || added < 2 {
		t.Fatalf("after %d more approvals: %v, want plugin.trust.full once it is full", added, verr)
	}
	if got := Load().Len(); got != added {
		t.Errorf("%d approvals read back, want the %d that were given", got, added)
	}
	if n, verr := Remove(digestA); verr != nil || n != 1 {
		t.Errorf("an approval cannot be taken back out of a full record: %d, %v", n, verr)
	}
}

// The machine this was found on held 820 approvals.
func TestAThousandApprovalsAreRead(t *testing.T) {
	isolated(t)
	var f file
	for n := range 1000 {
		digest := fmt.Sprintf("%064x", n)
		f.Trusted = append(f.Trusted, Entry{Digest: digest, Names: []string{"pg"},
			Path: "/home/somebody/.local/share/rta/plugins/store/pg/" + digest + "/rta-plugin-pg", At: time.Unix(0, 0).UTC()})
	}
	if verr := write(f); verr != nil {
		t.Fatal(verr)
	}
	if got := Load().Len(); got != 1000 {
		t.Errorf("%d approvals read, want a thousand", got)
	}
}

// Withdraw takes whole digests and nothing else: a name, or the start of a digest,
// is another artifact's as well. What only the system root trusts is no refusal.
func TestWithdrawTakesWholeDigestsAndLeavesTheSystemRoot(t *testing.T) {
	isolated(t)
	systemRecord(t, Entry{Digest: digestD, Names: []string{"pg"}})
	for _, d := range []string{digestA, digestB, digestC} {
		if verr := Add(d, "pg", "/bin/rta-plugin-pg"); verr != nil {
			t.Fatal(verr)
		}
	}
	if verr := Withdraw("pg", digestA[:20], digestB, digestD); verr != nil {
		t.Fatal(verr)
	}
	s := Load()
	if !s.Trusts(digestA) || s.Trusts(digestB) || !s.Trusts(digestC) || !s.Trusts(digestD) {
		t.Errorf("left %+v, want all but %s", s.Entries(), digestB[:8])
	}
}

// What an artifact declared goes with the last approval of it and not before: an approval
// after that is of what it declares then. A digest is no path, whoever wrote the record.
func TestWhatAnArtifactDeclaredGoesWithItsApproval(t *testing.T) {
	const beside = "../trusted"
	for _, c := range []struct {
		name     string
		withdraw func() *view.Error
		left     []string
	}{
		{"untrust by name", func() *view.Error { _, verr := Remove("pg"); return verr }, []string{digestB, digestC, beside}},
		{"untrust by digest", func() *view.Error { _, verr := Remove(digestC); return verr }, []string{digestA, digestB, beside}},
		{"a copy that leaves the store", func() *view.Error { return Withdraw(digestA, digestB, digestD) }, []string{digestB, digestC, beside}},
		{"a preview", func() *view.Error { _, verr := PreviewRemove("pg"); return verr }, []string{digestA, digestB, digestC, digestD, beside}},
	} {
		t.Run(c.name, func(t *testing.T) {
			isolated(t)
			systemRecord(t, Entry{Digest: digestB, Names: []string{"pg"}})
			if err := os.MkdirAll(filepath.Dir(DeclarationPath(digestA)), 0o700); err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(file{Trusted: []Entry{
				{Digest: digestA, Names: []string{"pg"}}, {Digest: digestB, Names: []string{"pg"}},
				{Digest: digestC, Names: []string{"s3"}}, {Digest: beside, Names: []string{"pg"}},
			}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(Path(), data, 0o600); err != nil {
				t.Fatal(err)
			}
			all := []string{digestA, digestB, digestC, digestD, beside}
			for _, digest := range all {
				if err := os.WriteFile(DeclarationPath(digest), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if verr := c.withdraw(); verr != nil {
				t.Fatal(verr)
			}
			// digestD was approved by nobody, so only what names it takes it.
			want := c.left
			if c.name != "a copy that leaves the store" && !slices.Contains(want, digestD) {
				want = append(want, digestD)
			}
			for _, digest := range all {
				_, err := os.Stat(DeclarationPath(digest))
				if kept := err == nil; kept != slices.Contains(want, digest) {
					t.Errorf("what %.10s declared is kept: %v", digest, kept)
				}
			}
		})
	}
}

// A record that does not read trusts nothing, and says so to whoever would clear away
// what belongs to the approvals in it. One that is not there was read.
func TestARecordThatDoesNotReadIsToldFromNone(t *testing.T) {
	isolated(t)
	if _, whole := LoadWhole(); !whole {
		t.Error("with no record at all, one is missing")
	}
	root := systemRecord(t, Entry{Digest: digestA})
	if s, whole := LoadWhole(); !whole || !s.Trusts(digestA) {
		t.Errorf("whole is %v and %+v is trusted", whole, s.Entries())
	}
	for _, path := range []string{filepath.Join(root, "trusted.json"), Path()} {
		if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, whole := LoadWhole(); whole {
			t.Errorf("%s does not read, and nothing says so", path)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

// A record that somebody wrote without indenting is larger when rta writes it, and
// taking an approval out of it is never refused for that.
func TestAnApprovalCanBeTakenOutOfACompactRecord(t *testing.T) {
	isolated(t)
	var f file
	for n := range 7000 {
		f.Trusted = append(f.Trusted, Entry{Digest: fmt.Sprintf("%064x", n), Names: []string{"pg"}})
	}
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if indented, _ := json.MarshalIndent(f, "", "  "); len(data) > maxTrustFile || len(indented) <= maxTrustFile {
		t.Fatalf("%d bytes compact and %d indented, want the limit of %d between them", len(data), len(indented), maxTrustFile)
	}
	if err := os.WriteFile(Path(), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if n, verr := Remove(f.Trusted[0].Digest); verr != nil || n != 1 {
		t.Fatalf("Remove = %d, %v", n, verr)
	}
	if got := Load().Len(); got != 6999 {
		t.Errorf("%d approvals are left, want 6999", got)
	}
}
