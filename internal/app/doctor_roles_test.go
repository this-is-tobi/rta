package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/registry"
)

// The starter policy caps grants at one hour a few lines above a commented
// eight-hour role; under it the one-passphrase day is twelve passphrases,
// and doctor is where that is said before anybody signs.
func TestDoctorSaysTheWindowARoleWillReallyGet(t *testing.T) {
	_, configDir := isolate(t)
	repo := t.TempDir()
	t.Setenv("RTA_POLICY", "")
	t.Chdir(repo)
	if err := os.WriteFile(filepath.Join(repo, ".rta-policy.yaml"), []byte("max-ttl: 1h\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "config.yaml"), []byte("roles:\n  dev:\n    ttl: 8h\n    grants: [demo.item.rm]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(t, report(t), "roles", "ok", "dev (8h, capped to 1h by ")
	if err := os.WriteFile(filepath.Join(configDir, "config.yaml"), []byte("roles:\n  dev:\n    grants: [kv.get a b]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(t, report(t), "roles", "error", `role "dev"`)
}

// Roles defined twice are said in the order of their names, the same on every
// run. They were said in the order of a map, so two runs of doctor on the same
// files gave two different rows, and a diff of its output a change where there
// was none.
func TestDoctorNamesRolesDefinedTwiceInTheSameOrderEveryTime(t *testing.T) {
	_, configDir := isolate(t)
	t.Setenv("RTA_POLICY", "")
	t.Chdir(t.TempDir())
	roles := "roles:\n"
	for _, name := range []string{"alpha", "bravo", "charlie", "delta"} {
		roles += "  " + name + ":\n    grants: [kv.get]\n"
	}
	for _, file := range []string{"config.yaml", "policy.yaml"} {
		if err := os.WriteFile(filepath.Join(configDir, file), []byte(roles), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want := `"alpha" is defined in 2 files, and ` + "`grant issue`" + ` refuses to pick; "bravo"`
	for range 20 {
		var said string
		doctorRoles(registry.New(), func(check, status, detail string) {
			if check == "roles" && status == "error" {
				said = status + ": " + detail
			}
		})
		if !strings.HasPrefix(said, "error: "+want) || strings.Index(said, `"charlie"`) > strings.Index(said, `"delta"`) {
			t.Fatalf("the roles row = %q, want the names in order", said)
		}
	}
}

// Neither a role nor a grant is read past a policy file that does not, and each of
// their rows said the policy's own sentence again: one mistake was three errors, and
// none of them what to write in its place.
func TestDoctorSaysAPolicyThatDoesNotReadOnce(t *testing.T) {
	_, configDir := isolate(t)
	t.Setenv("RTA_POLICY", "")
	t.Chdir(t.TempDir())
	if err := os.WriteFile(filepath.Join(configDir, "policy.yaml"), []byte("max-ttl: soon\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, refused := grant.Ceiling()
	if refused == nil || refused.Hint == "" {
		t.Fatalf("the policy is refused with %+v, want a hint", refused)
	}
	var said []string
	for _, r := range doctorTable(t.Context(), testRegistry(t), false).Rows {
		if r[1] == "error" {
			said = append(said, r[0]+": "+r[2])
		}
	}
	if len(said) != 1 || !strings.HasPrefix(said[0], "team policy: ") || !strings.Contains(said[0], `max-ttl "soon"`) ||
		!strings.Contains(said[0], refused.Hint) || !strings.Contains(said[0], "roles and agent grants are not known") {
		t.Errorf("doctor's errors are %q, want one that says the hint and what is not known", said)
	}
}
