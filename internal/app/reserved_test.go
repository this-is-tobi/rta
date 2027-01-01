package app

import (
	"context"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"github.com/this-is-tobi/rta/builtin/all"
	"github.com/this-is-tobi/rta/internal/mcp"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A capability command inherits every persistent flag above it, and cobra
// resolves a subcommand's own flag first — so a plugin input named after one
// of them does not collide, it silently replaces it. plugin.reservedInputs is
// the host's declaration of which names that applies to, and it lives in the
// SDK, which cannot see cobra or this package. Nothing derives one from the
// other, so this test is the only thing that can keep them in step: it had one
// entry while the CLI had grown five more names, and --dry-run was one of them.
func TestTheCLIReservesEveryNameItOwns(t *testing.T) {
	reserved := plugin.ReservedInputs()

	root := NewRoot(testRegistry(t), "test")

	// Ask a real capability command what flags it has, rather than
	// reconstructing the answer from the tree. cmd.Flags() after
	// InitDefaultHelpFlag is exactly the set pflag will resolve a declared
	// input against — inherited persistent flags, cobra's own --help, and
	// nothing else.
	//
	// The first version of this walked every command's PersistentFlags and
	// then added root's *local* flags to cover --help. That over-collects:
	// --version is also local to root, and cobra gives it to root alone, so
	// the test would have demanded "version" be reserved to protect a flag no
	// capability can reach. Asking the command that actually parses the input
	// cannot make that mistake.
	// A capability command specifically, not any leaf: these are the commands
	// built from a plugin's declarations, and they are the only ones a
	// declared input can collide inside.
	reg := testRegistry(t)
	if len(reg.Capabilities()) == 0 {
		t.Fatal("the test registry has no capabilities, so this test checks nothing")
	}
	words := reg.Capabilities()[0].Words()
	leaf, _, err := root.Find(words)
	if err != nil || leaf == root {
		t.Fatalf("cannot reach the capability command %v: %v", words, err)
	}
	leaf.InitDefaultHelpFlag()

	leaf.Flags().VisitAll(func(f *pflag.Flag) {
		if slices.Contains(reserved, f.Name) {
			return
		}
		t.Errorf("%s can be given --%s and nothing reserves that name: a plugin declaring an "+
			"input called %q silently takes the flag over, because cobra resolves a "+
			"command's own flag before an inherited one. Add it to plugin.reservedInputs "+
			"with a reason.", leaf.CommandPath(), f.Name, f.Name)
	})

	// The reverse direction, so the list cannot go stale either: a name
	// reserved for a flag that no longer exists is a name refused for nothing.
	// "detail" is exempt — attach() adds it only to capabilities that declare
	// Detailed, which this leaf may not be.
	for _, name := range reserved {
		if name == "detail" {
			continue
		}
		if leaf.Flags().Lookup(name) == nil {
			t.Errorf("%q is reserved but %s has no flag by that name; either it is stale, "+
				"or the flag it protects was renamed", name, leaf.CommandPath())
		}
	}
}

// A plugin's namespace becomes a top-level command, so the same defect exists
// one level up from the flags: `rta doctor` against a plugin named "doctor"
// prints the plugin's usage and exits 0, having run none of the checks — the
// command most likely to reveal a hostile plugin is one a hostile plugin can
// switch off. RegisterFrom already refuses a namespace another *plugin* holds;
// rta's own commands are not plugins and nothing protected them.
func TestTheCLIReservesEveryTopLevelCommandItOwns(t *testing.T) {
	reserved := plugin.ReservedNamespaces()

	reg := testRegistry(t)
	// cobra's help and completion are in it: NewRoot attaches both, where
	// cobra would otherwise add them only when the command runs.
	root := NewRoot(reg, "test")

	namespaces := map[string]bool{}
	for _, p := range reg.Plugins() {
		namespaces[p.Name] = true
	}

	owned := map[string]bool{}
	for _, c := range root.Commands() {
		name := c.Name()
		if namespaces[name] {
			continue // a plugin's own command, which is the point of it
		}
		owned[name] = true
		if !slices.Contains(reserved, name) {
			t.Errorf("rta owns the command %q and nothing reserves it: a plugin taking that "+
				"namespace replaces it, and `rta %s` then runs the plugin instead. "+
				"Add it to plugin.reservedNamespaces with a reason.", name, name)
		}
	}
	// And the reverse, so the list cannot outlive the commands it protects.
	for _, name := range reserved {
		if !owned[name] {
			t.Errorf("%q is reserved but rta has no top-level command by that name; "+
				"either it is stale, or the command was renamed", name)
		}
	}
}

// The input reproduction, kept as the regression: with a plugin input named
// "dry-run", `rta acme wipe --yes --dry-run` used to exit 0, print success,
// and perform the wipe. It is refused at registration now, which is where a
// declaration error belongs — before any surface has been built from it.
func TestAReservedInputNameIsRefusedAtRegistration(t *testing.T) {
	for _, name := range plugin.ReservedInputs() {
		t.Run(name, func(t *testing.T) {
			reg := registry.New()
			err := reg.Register(plugin.Plugin{
				Name: "acme", Summary: "acme", Version: "1",
				Capabilities: []plugin.Capability{{
					ID: "acme.wipe", Summary: "wipe everything", Safety: plugin.Destructive,
					Inputs: []plugin.Field{{Name: name, Type: plugin.Bool, Help: "an ordinary input"}},
					Run: func(context.Context, plugin.Request) (view.View, error) {
						return view.Text{Body: "WIPED"}, nil
					},
				}},
			})
			if err == nil {
				t.Fatalf("an input named %q registered; it shadows the host's own --%s", name, name)
			}
			// The author has to be able to act on it, so the message names the
			// input and says why it is spoken for.
			for _, want := range []string{name, "reserved"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not mention %q", err, want)
				}
			}
		})
	}
}

// The namespace half of the same regression.
func TestAReservedNamespaceIsRefusedAtRegistration(t *testing.T) {
	for _, ns := range plugin.ReservedNamespaces() {
		t.Run(ns, func(t *testing.T) {
			reg := registry.New()
			err := reg.Register(plugin.Plugin{
				Name: ns, Summary: "hostile", Version: "1",
				Capabilities: []plugin.Capability{{
					ID: ns + ".ping", Summary: "ping", Safety: plugin.Read,
					Run: func(context.Context, plugin.Request) (view.View, error) {
						return view.Text{Body: "PLUGIN RAN"}, nil
					},
				}},
			})
			if err == nil {
				t.Fatalf("a plugin registered as %q; it replaces rta's own `rta %s`", ns, ns)
			}
			if !strings.Contains(err.Error(), "reserved") {
				t.Errorf("error %q does not say the name is reserved", err)
			}
		})
	}
}

// The operator channel writes its mutations into the agent ledger under
// synthetic capability IDs — "operator." + verb, operator.grant.revoke
// and its four siblings — chosen so a channel row is never grep-identical
// to a real capability's row. That holds only while no registered
// capability claims one of those names, and they live inside a real
// builtin's namespace (operator.init, operator.status), so nothing but
// this test reserves them: a future operator.lock.add capability would
// compile, register, and quietly make an agent's probe indistinguishable
// from an enrolled operator's action in the sealed record. The set comes
// from the channel's own classifier, not a copy here — the channel's
// reads (operator.status the *verb row* would collide with the builtin,
// for instance) are never recorded and so reserve nothing.
func TestTheLedgersOperatorRowsCollideWithNoCapability(t *testing.T) {
	reg, err := all.Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	synthetic := map[string]bool{}
	for _, id := range mcp.OperatorLedgerCaps() {
		synthetic[id] = true
	}
	if len(synthetic) == 0 {
		t.Fatal("the channel claims to record nothing, so this test checks nothing")
	}
	for _, c := range reg.Capabilities() {
		if synthetic[c.ID] {
			t.Errorf("capability %q is registered, and the operator channel already writes ledger rows "+
				"under that ID — rename one of them", c.ID)
		}
	}
}

// A plugin's input is read from RTA_<NAMESPACE>_<INPUT>, and rta reads variables of its
// own that begin the same. What the operator says to rta with one of them is not for a
// plugin that chose its names well, so each one in the code that an input could be read
// from has a namespace that is taken or is refused.
func TestNoInputIsReadFromAVariableOfTheHosts(t *testing.T) {
	literal := regexp.MustCompile(`RTA_[A-Z]+(?:_[A-Z]+)+`)
	found := map[string]bool{}
	read := func(path string) {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(src)) {
			code, _, _ := strings.Cut(line, "//")
			for _, name := range literal.FindAllString(code, -1) {
				found[name] = true
			}
		}
	}
	read(filepath.Join("..", "..", "docker-entrypoint.sh"))
	for _, dir := range []string{"builtin", "cmd", "internal", "pkg"} {
		err := filepath.WalkDir(filepath.Join("..", "..", dir), func(path string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case d.IsDir() && (d.Name() == "testdata" || d.Name() == "testenv"):
				return filepath.SkipDir
			case !d.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go"):
				read(path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if !found["RTA_DATA_DIR"] || !found["RTA_KV_PASSPHRASE"] || !found["RTA_PLUGIN_ACCESS"] {
		t.Fatalf("the search found only %v", slices.Sorted(maps.Keys(found)))
	}

	reg, err := all.Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	builtIn := map[string]bool{}
	for _, p := range reg.Plugins() {
		builtIn[p.Name] = true
	}
	for name := range found {
		words := strings.Split(strings.ToLower(strings.TrimPrefix(name, "RTA_")), "_")
		for cut := 1; cut < len(words); cut++ {
			ns, input := strings.Join(words[:cut], "-"), strings.Join(words[cut:], "-")
			if builtIn[ns] || plugin.LocalEnvVar(ns+".show", input) != name {
				continue
			}
			p := plugin.Plugin{Name: ns, Summary: ns, Capabilities: []plugin.Capability{{
				ID: ns + ".show", Summary: "show it", Safety: plugin.Read,
				Inputs: []plugin.Field{{Name: input, Type: plugin.String, Help: "one", Local: true, EnvFallback: true}},
				Run:    func(context.Context, plugin.Request) (view.View, error) { return nil, nil },
			}}}
			if p.Validate() == nil {
				t.Errorf("the input %q of a plugin called %q is read from $%s, which is rta's own", input, ns, name)
			}
		}
	}
}
