package pluginhost

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// linkedHome is signedInHome with each link of links made in it, a name to what it leads to,
// where HOME is that directory.
func linkedHome(t *testing.T, links map[string]string) string {
	t.Helper()
	home := signedInHome(t)
	for at, to := range links {
		at = filepath.Join(home, at)
		if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(strings.ReplaceAll(to, "HOME", home), at); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

// A path is followed as the kernel follows it, and each name that is looked up on the way is
// one that a plugin could put something else at.
func TestAPathIsFollowedAsTheKernelDoes(t *testing.T) {
	for what, c := range map[string]struct {
		links     map[string]string
		path, end string
		names     []string // below the home directory, in the order they are looked up
	}{
		"nothing there":            {nil, "a/b", "a/b", []string{"a", "a/b"}},
		"a link":                   {map[string]string{"a": "b"}, "a/f", "b/f", []string{"a", "b", "b/f"}},
		"a link from the root":     {map[string]string{"x/a": "HOME/b"}, "x/a/f", "b/f", []string{"x", "x/a", "b", "b/f"}},
		"one to another":           {map[string]string{"a": "d/b", "d/b": "../r"}, "a/f", "r/f", []string{"a", "d", "d/b", "r", "r/f"}},
		"one to nothing":           {map[string]string{"a": "gone/b"}, "a", "gone/b", []string{"a", "gone", "gone/b"}},
		"up from where one led":    {map[string]string{"a": "d/now/../f", "d/now": "../r/v1"}, "a", "r/f", []string{"a", "d", "d/now", "r", "r/v1", "r/f"}},
		"the directory it is in":   {map[string]string{"a": "./b/./"}, "a/f", "b/f", []string{"a", "b", "b/f"}},
		"one that leads to itself": {map[string]string{"a": "a"}, "a/f", "a/f", []string{"a"}},
		"two that lead in a round": {map[string]string{"a": "b", "b": "a"}, "a/f", "a/f", []string{"a", "b"}},
	} {
		t.Run(what, func(t *testing.T) {
			home := linkedHome(t, c.links)
			end, names := looked{}.follow(filepath.Join(home, c.path))
			if end != filepath.Join(home, c.end) {
				t.Errorf("it leads to %s, want %s", end, filepath.Join(home, c.end))
			}
			if len(names) > 2*maxLinks {
				t.Errorf("%d names were looked up for it: a round of links is given up", len(names))
			}
			var below []string
			for _, name := range dedupe(names) {
				if rel, err := filepath.Rel(home, name); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
					below = append(below, rel)
				} else if !inside(home, name) {
					t.Errorf("%s is no name on the way", name)
				}
			}
			if !slices.Equal(below, c.names) {
				t.Errorf("the names on the way are %q, want %q", below, c.names)
			}
			if !slices.Contains(names, home) || !slices.Contains(names, filepath.Dir(home)) || slices.Contains(names, "/") {
				t.Errorf("the names above the home directory are not those from under the root: %q", names)
			}
		})
	}
}

// Every path of one deny set is followed by what was found first: a link that is made anew
// while the set is put together is not one thing to a rule and another to the next.
func TestANameIsLookedAtOnceInOneResolve(t *testing.T) {
	home := linkedHome(t, map[string]string{"a": "one"})
	look := looked{}
	first, _ := look.follow(filepath.Join(home, "a", "f"))
	if err := os.Remove(filepath.Join(home, "a")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("two", filepath.Join(home, "a")); err != nil {
		t.Fatal(err)
	}
	if again, _ := look.follow(filepath.Join(home, "a", "g")); filepath.Dir(again) != filepath.Dir(first) {
		t.Errorf("one resolve had a lead to %s and to %s", filepath.Dir(first), filepath.Dir(again))
	}
	if fresh, _ := (looked{}).follow(filepath.Join(home, "a", "g")); fresh != filepath.Join(home, "two", "g") {
		t.Errorf("the next resolve has it lead to %s", fresh)
	}
}

// What is on the way to what no plugin writes is neither made nor moved, and what is on the
// way to a credential location is not moved and may be made: a plugin may be there to run
// ssh-keygen. No path that has a rule of its own is there a second time.
func TestTheNamesOnTheWayAreNeitherMadeNorMoved(t *testing.T) {
	home := linkedHome(t, map[string]string{".codex": "dot/codex", "dot/codex": "../real/codex", ".docker": "dot/docker", "dot/docker": "../real/docker"})
	system := filepath.Join(home, "opt", "rta")
	t.Setenv("RTA_SYSTEM_DIR", system)
	t.Setenv("RTA_KV_IDENTITY", filepath.Join(home, ".ssh", "rta.txt"))
	d, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(d.NoWrite, []string{system}) {
		t.Errorf("not written: %q, want %s", d.NoWrite, system)
	}
	for name, want := range map[string]struct{ made, moved bool }{
		"": {true, true}, ".config": {true, true}, ".local": {true, true}, ".local/share": {true, true}, "opt": {true, true},
		".codex": {true, true}, "dot": {true, true}, "dot/codex": {true, true}, "real": {true, true}, "real/codex": {true, true},
		".docker": {false, true}, "dot/docker": {false, true}, "real/docker": {false, true},
		// A credential location is denied its moving by its own rule, and is on the way to the key in it.
		".ssh": {true, false}, ".aws": {false, false},
		".config/rta": {false, false}, "real/codex/auth.json": {false, false}, "opt/rta": {false, false},
	} {
		at := filepath.Join(home, name)
		if got := slices.Contains(d.NoMake, at); got != want.made {
			t.Errorf("~/%s is among what is not made: %t, want %t", name, got, want.made)
		}
		if got := slices.Contains(d.NoMove, at); got != want.moved {
			t.Errorf("~/%s is among what is not moved: %t, want %t", name, got, want.moved)
		}
	}
}

// A link on the way whose name the profile cannot spell is one that a plugin may replace, so
// what it leads to is reported as left out and not said to be denied. Where rta's own state is
// reached by one, there is no launch.
func TestANameOnTheWayThatTheProfileCannotSpell(t *testing.T) {
	const quoted = `the "work" box`
	in := func(name string) map[string]string {
		return map[string]string{name: quoted + "/" + name, quoted + "/" + name: "HOME/plain/" + name}
	}
	for name, env := range map[string][2]string{
		"codex": {"CODEX_HOME", "auth.json"}, "clusters": {"KUBECONFIG", ""}, "key": {"RTA_KV_IDENTITY", ""},
	} {
		home := linkedHome(t, in(name))
		at := filepath.Join(home, name)
		t.Setenv(env[0], at)
		at = filepath.Join(at, env[1])
		d, err := Resolve()
		if err != nil {
			t.Fatalf("%s: a name on the way stopped every plugin: %v", env[0], err)
		}
		if !slices.Contains(d.Unnamed, at) {
			t.Errorf("%s: %s is not reported: %q", env[0], at, d.Unnamed)
		}
		for _, set := range [][]string{d.NoAccess, d.NoRead, d.NoSignIn, d.NoMake, d.NoMove} {
			if slices.ContainsFunc(set, func(p string) bool { return strings.Contains(p, "plain") || strings.Contains(p, quoted) }) {
				t.Errorf("%s: it is in the profile all the same: %q", env[0], set)
			}
		}
		t.Setenv(env[0], "")
	}
	for name, env := range map[string]string{"data": "RTA_DATA_DIR", "plugins": "RTA_SYSTEM_DIR"} {
		home := linkedHome(t, in(name))
		t.Setenv(env, filepath.Join(home, name))
		if _, err := Resolve(); err == nil {
			t.Errorf("%s was left out of the profile", env)
		}
		t.Setenv(env, "")
	}
	// Where a home directory keeps ssh's own is not a place that a variable says.
	linkedHome(t, in(".ssh"))
	if _, err := Resolve(); err == nil {
		t.Error("~/.ssh was left out of the profile")
	}
	if _, err := ResolveAllowing([]plugin.Need{plugin.NeedSSH}, nil); err != nil {
		t.Errorf("a plugin given ~/.ssh was stopped by the way to it: %v", err)
	}
}

// Every set that the profile is written from is held to what it can spell: one path in one of
// them that closes a form early opens all the others.
func TestAPathThatCouldCloseAPolicyFormIsRefusedInEverySet(t *testing.T) {
	// What no rule of the profile is written from, or what readForms and Launching hold to it.
	apart := []string{"Own", "Unnamed", "SignIns", "Readable", "Named", "pathsNamed", "kubeconfigs"}
	sets := reflect.TypeFor[DenySet]()
	for i := range sets.NumField() {
		field := sets.Field(i)
		if field.Type != reflect.TypeFor[[]string]() || slices.Contains(apart, field.Name) {
			continue
		}
		var d DenySet
		reflect.ValueOf(&d).Elem().Field(i).Set(reflect.ValueOf([]string{"/fine", `/x")(allow default)("`}))
		if d.spellable() == nil {
			t.Errorf("a path in %s closes the form it is in", field.Name)
		}
	}
}

// A process is started on the first call to a plugin whose declaration was cached, which can be
// days into a server, and again after one has died. It is held to what is on the disk by then,
// with what its operator gave it and nothing more.
func TestAProcessIsHeldToWhatIsThereWhenItStarts(t *testing.T) {
	bin := hello(t)
	home := signedInHome(t)
	ssh := filepath.Join(home, ".ssh")
	makeFolder(t, ssh)
	needs := []plugin.Need{plugin.NeedSSH}
	asked, err := ResolveAllowing(needs, []string{writeFile(t, "{}", home, "work", "named.yaml")})
	if err != nil {
		t.Fatal(err)
	}
	if again, err := asked.again(bin, asked.granted, asked.pathsNamed); err != nil || !reflect.DeepEqual(again, asked) || len(again.Named) == 0 {
		t.Errorf("made again with nothing changed it is %+v (%v), want %+v", again, err, asked)
	}
	first := New()
	t.Cleanup(first.CloseAll)
	if _, err := first.OpenAllowing(t.Context(), bin, needs); err != nil {
		t.Fatal(err)
	}
	h := New()
	t.Cleanup(h.CloseAll)
	c, err := h.OpenAllowing(t.Context(), bin, needs)
	if err != nil {
		t.Fatal(err)
	}
	if c.client != nil {
		t.Fatal("the declaration was not cached, so this process was started with its set")
	}
	for _, when := range []string{"on its first call", "after it died"} {
		file := writeFile(t, "{}", home, "dot", when+".yaml")
		link(t, file, filepath.Join(home, ".config", "rta", when+".yaml"))
		t.Setenv("RTA_KV_IDENTITY", filepath.Join(home, ".config", "rta", when+".yaml"))
		if _, err := c.live(t.Context()); err != nil {
			t.Fatal(err)
		}
		if d := c.policy(); !slices.Contains(d.NoAccess, file) || slices.Contains(d.NoRead, ssh) {
			t.Errorf("started %s it is denied %v and %v, want %s among the first and not %s", when, d.NoAccess, d.NoRead, file, ssh)
		}
		reap(c.cmd)
		for end := time.Now().Add(10 * time.Second); !c.client.Exited() && time.Now().Before(end); {
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// `rta plugin access rm` says that the next process does not have what was taken back, and one
// that is given a path is given it by the next process as well.
func TestAProcessIsGivenWhatTheRecordSaysWhenItStarts(t *testing.T) {
	bin := hello(t)
	home := signedInHome(t)
	ssh := filepath.Join(home, ".ssh")
	makeFolder(t, ssh)
	dir := t.TempDir()
	link(t, bin, filepath.Join(dir, BinaryName("hello")))
	t.Setenv("PATH", dir)
	id, err := Identify(bin)
	if err != nil {
		t.Fatal(err)
	}
	trusted := func(verr *view.Error) {
		t.Helper()
		if verr != nil {
			t.Fatal(verr)
		}
	}
	before, after := writeFile(t, "{}", home, "work", "before.yaml"), writeFile(t, "{}", home, "work", "after.yaml")
	trusted(plugintrust.Add(id.Digest, "hello", id.Path))
	trusted(plugintrust.AllowPaths(id.Digest, []string{before}))
	first := New()
	t.Cleanup(first.CloseAll)
	if _, err := first.Open(t.Context(), bin); err != nil {
		t.Fatal(err)
	}
	h := New()
	t.Cleanup(h.CloseAll)
	if problems := h.LoadInto(t.Context(), registry.New()); len(problems) != 0 {
		t.Fatal(problems)
	}
	c := h.Loaded()[0]
	if c.client != nil {
		t.Fatal("the declaration was not cached, so this process was started as it was loaded")
	}
	c.Declared.Needs = []plugin.Need{plugin.NeedSSH}
	for _, now := range []struct {
		needs []string
		paths []string
		reads bool
	}{
		{[]string{string(plugin.NeedSSH)}, []string{before}, true},
		{nil, []string{before, after}, false},
		// What the artifact does not declare it is not given, whatever the record has.
		{[]string{string(plugin.NeedAWS)}, nil, false},
		{[]string{string(plugin.NeedSSH)}, []string{after}, true},
	} {
		trusted(plugintrust.Allow(id.Digest, now.needs))
		trusted(plugintrust.AllowPaths(id.Digest, now.paths))
		d, err := c.again(id)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(d.NoRead, ssh) == now.reads || !slices.Equal(d.pathsNamed, now.paths) && len(d.pathsNamed)+len(now.paths) > 0 {
			t.Errorf("given %v and %v, it is denied %v and named %v", now.needs, now.paths, d.NoRead, d.pathsNamed)
		}
		if len(now.needs) > 0 && !now.reads && len(d.granted) != 0 {
			t.Errorf("it is given %v, which it does not declare", d.granted)
		}
	}
	if _, err := c.live(t.Context()); err != nil {
		t.Fatal(err)
	}
	if d := c.policy(); slices.Contains(d.NoRead, ssh) || !slices.Equal(d.pathsNamed, []string{after}) {
		t.Errorf("the process that was started then is denied %v and named %v", d.NoRead, d.pathsNamed)
	}
	whole, err := os.ReadFile(plugintrust.Path())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, string(whole[:len(whole)/2]), plugintrust.Path())
	if d, err := c.again(id); err == nil {
		t.Errorf("over a record that does not read one is started that is given %v", d.granted)
	}
	writeFile(t, string(whole), plugintrust.Path())
	if _, err := c.again(id); err != nil {
		t.Errorf("with the record whole again none is started: %v", err)
	}
	if _, verr := plugintrust.Remove(id.Digest); verr != nil {
		t.Fatal(verr)
	}
	if _, err := c.again(id); err == nil {
		t.Error("one is started that is not trusted any more")
	}
}

// The configuration says which file is a kubeconfig, and one that is being saved says nothing for
// a moment. The process that was started in it read the file that the first was denied, and ran on.
func TestALaterProcessIsDeniedWhatWasAKubeconfig(t *testing.T) {
	bin := hello(t)
	home := signedInHome(t)
	kube, other := writeFile(t, "{}", home, "work", "clusters.yaml"), writeFile(t, "{}", home, "work", "other.yaml")
	odd := writeFile(t, "{}", home, "work", `quoted".yaml`)
	for how, spoil := range map[string]func(string) error{
		"cut short":   func(f string) error { return os.Truncate(f, 0) },
		"taken away":  os.Remove,
		"broken":      func(f string) error { return os.WriteFile(f, []byte("kubeconfig: ["), 0o600) },
		"another one": func(f string) error { return os.WriteFile(f, []byte("kubeconfig: ["+other+"]\n"), 0o600) },
	} {
		folder := filepath.Dir(kube) + "/."
		config := writeFile(t, "kubeconfig: ["+kube+", '"+odd+"', "+folder+"]\n", home, ".config", "rta", "config.yaml")
		d, err := Resolve()
		if err != nil {
			t.Fatal(err)
		}
		if err := spoil(config); err != nil {
			t.Fatal(err)
		}
		for _, when := range []string{"next", "one after that"} {
			d, err = d.again(bin, nil, nil)
			if how == "broken" && err != nil && runtime.GOOS == "linux" {
				break // Whether it asks for strict is not known there, and none starts.
			}
			if err != nil {
				t.Fatalf("%s: the %s does not start: %v", how, when, err)
			}
			if slices.Contains(d.NoRead, filepath.Dir(kube)) {
				t.Errorf("%s: a folder that was named by mistake is still denied to the %s", how, when)
			}
			if !slices.Contains(d.NoRead, kube) || !slices.Contains(d.Unnamed, odd) || slices.Contains(d.NoRead, other) != (how == "another one") {
				t.Errorf("%s: the %s is denied %v, and not %v", how, when, d.NoRead, d.Unnamed)
			}
		}
		given, err := d.again(bin, []plugin.Need{plugin.NeedKubeconfig}, nil)
		if err != nil && how != "broken" {
			t.Fatal(err)
		}
		if slices.Contains(given.NoRead, kube) || slices.Contains(given.Readable, kube) || strings.Contains(given.Kubeconfig, kube) {
			t.Errorf("%s: one that is given the kubeconfig has the old one in %+v", how, given)
		}
	}
}
