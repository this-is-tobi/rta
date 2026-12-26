package pluginhost

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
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
	apart := []string{"Own", "Unnamed", "SignIns", "Readable", "Named"}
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
