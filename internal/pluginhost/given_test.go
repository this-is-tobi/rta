package pluginhost

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// confinedCommand runs name the way a plugin with d is run on this machine: under the
// profile on macOS, and through the shim with the strict policy on Linux.
func confinedCommand(t *testing.T, d DenySet, name string, args ...string) (string, error) {
	t.Helper()
	name, args = wrap(confining(t, d), name, args)
	out, err := exec.Command(name, args...).CombinedOutput() //nolint:gosec // the sandbox of this platform, on files of the test's own
	return string(out), err
}

// What was given is read wherever it is, and nothing beside it is, for each way in which one
// location can lie in another. The gate in front of a call and the kernel are asked the same
// of every file: a gate that says yes to what the kernel refuses hands a plugin a call that
// fails under a hint of its own.
func TestWhatWasGivenIsReadWhereverItIsAndNothingBesideItIs(t *testing.T) {
	kube, ssh, aws, npm, netrc := plugin.NeedKubeconfig, plugin.NeedSSH, plugin.NeedAWS, plugin.NeedNPM, plugin.NeedNetrc
	for name, tc := range map[string]struct {
		files      []string
		links      map[string]string // the link, and where it leads
		kubeconfig string
		given      []plugin.Need
		reads      []string
		refused    []string
	}{
		"a kubeconfig in ~/.aws, given": {[]string{".aws/kube.yaml", ".aws/credentials"}, nil, ".aws/kube.yaml", []plugin.Need{kube},
			[]string{".aws/kube.yaml"}, []string{".aws/credentials"}},
		"a kubeconfig in ~/.aws, and ~/.aws given": {[]string{".aws/kube.yaml", ".aws/credentials"}, nil, ".aws/kube.yaml", []plugin.Need{aws},
			[]string{".aws/credentials"}, []string{".aws/kube.yaml"}},
		"a kubeconfig in ~/.ssh, both given": {[]string{".ssh/kube.yaml", ".ssh/id"}, nil, ".ssh/kube.yaml", []plugin.Need{kube, ssh},
			[]string{".ssh/kube.yaml", ".ssh/id"}, nil},
		"a kubeconfig in ~/.ssh, neither given": {[]string{".ssh/kube.yaml", ".ssh/id", ".kube/config"}, nil, ".ssh/kube.yaml", nil,
			nil, []string{".ssh/kube.yaml", ".ssh/id", ".kube/config"}},
		"further down": {[]string{".aws/clusters/a/kube.yaml", ".aws/clusters/a/token", ".aws/credentials"}, nil, ".aws/clusters/a/kube.yaml",
			[]plugin.Need{kube}, []string{".aws/clusters/a/kube.yaml"}, []string{".aws/clusters/a/token", ".aws/credentials"}},
		"~/.aws kept elsewhere": {[]string{"dot/aws/kube.yaml", "dot/aws/credentials"}, map[string]string{".aws": "dot/aws"}, ".aws/kube.yaml",
			[]plugin.Need{kube}, []string{".aws/kube.yaml", "dot/aws/kube.yaml"}, []string{".aws/credentials", "dot/aws/credentials"}},
		"one file for two needs": {[]string{".npmrc"}, nil, ".npmrc", []plugin.Need{kube}, []string{".npmrc"}, nil},
		"the same, the other":    {[]string{".npmrc"}, nil, ".npmrc", []plugin.Need{npm}, []string{".npmrc"}, nil},
		"the same, neither":      {[]string{".npmrc"}, nil, ".npmrc", []plugin.Need{aws}, nil, []string{".npmrc"}},
		// What a plugin that was given ~/.kube can make of it, for the launch after.
		"a link in the place of ~/.kube": {[]string{".ssh/id", ".ssh/config"}, map[string]string{".kube": ".ssh"}, "", []plugin.Need{kube},
			nil, []string{".kube/id", ".kube/config", ".ssh/id"}},
		// Which macOS finds for ~/.ssh, and Linux for nothing.
		"a link in capitals": {[]string{".ssh/id"}, map[string]string{".kube": ".SSH"}, "", []plugin.Need{kube},
			nil, []string{".kube/id", ".ssh/id"}},
		"a link into a location": {[]string{".ssh/kube/config", ".ssh/id"}, map[string]string{".kube": ".ssh/kube"}, "", []plugin.Need{kube},
			nil, []string{".kube/config", ".ssh/kube/config", ".ssh/id"}},
		"a link to the file beside": {[]string{".aws/credentials"}, map[string]string{".aws/kube.yaml": ".aws/credentials"}, ".aws/kube.yaml",
			[]plugin.Need{kube}, nil, []string{".aws/kube.yaml", ".aws/credentials"}},
		"a link to another need's file": {[]string{".npmrc"}, map[string]string{".netrc": ".npmrc"}, "", []plugin.Need{netrc},
			nil, []string{".netrc", ".npmrc"}},
		"a link to one that was given too": {[]string{".npmrc"}, map[string]string{".netrc": ".npmrc"}, "", []plugin.Need{netrc, npm},
			[]string{".netrc", ".npmrc"}, nil},
		"a link to anywhere else": {[]string{"work/kube/config", "work/kube/token"}, map[string]string{".kube": "work/kube"}, "", []plugin.Need{kube},
			[]string{".kube/config", "work/kube/token"}, nil},
		// What no plugin is given, by the name of a location that this one was.
		"rta's own in ~/.ssh": {[]string{".ssh/rta.key", ".ssh/id"}, nil, "", []plugin.Need{ssh},
			[]string{".ssh/id"}, []string{".ssh/rta.key"}},
		"a kubeconfig that is rta's own": {[]string{".local/share/rta/grants.json"}, nil, ".local/share/rta/grants.json", []plugin.Need{kube},
			nil, []string{".local/share/rta/grants.json"}},
		"a kubeconfig that is a sign-in": {[]string{".codex/auth.json"}, nil, ".codex/auth.json", []plugin.Need{kube},
			nil, []string{".codex/auth.json"}},
	} {
		t.Run(name, func(t *testing.T) {
			home := signedInHome(t)
			t.Setenv("RTA_KV_IDENTITY", filepath.Join(home, ".ssh", "rta.key"))
			t.Setenv("KUBECONFIG", "")
			if tc.kubeconfig != "" {
				t.Setenv("KUBECONFIG", filepath.Join(home, tc.kubeconfig))
			}
			for _, f := range tc.files {
				writeFile(t, "held", home, f)
			}
			for link, to := range tc.links {
				if err := os.Symlink(filepath.Join(home, to), filepath.Join(home, link)); err != nil {
					t.Fatal(err)
				}
			}
			d, err := ResolveAllowing(tc.given, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range slices.Concat(tc.reads, tc.refused) {
				want, at := slices.Contains(tc.reads, f), filepath.Join(home, f)
				if got := d.readable(at); got != want {
					t.Errorf("the gate says that a call may name ~/%s: %t, want %t", f, got, want)
				}
				out, err := confinedCommand(t, d, "/bin/cat", at)
				if got := err == nil && out == "held"; got != want {
					t.Errorf("a plugin reads ~/%s: %t, want %t (%v: %s)", f, got, want, err, out)
				}
			}
		})
	}
}

// The names of what is beside it are not the plugin's either.
func TestALocationIsNotListedForWhatWasGivenInIt(t *testing.T) {
	home := signedInHome(t)
	t.Setenv("KUBECONFIG", writeFile(t, "held", home, ".aws", "kube.yaml"))
	d, err := ResolveAllowing([]plugin.Need{plugin.NeedKubeconfig}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := confinedCommand(t, d, "/bin/ls", filepath.Join(home, ".aws")); err == nil {
		t.Errorf("a plugin lists ~/.aws: %s", out)
	}
	with := d
	with.Through = []string{filepath.Join(home, ".aws")}
	if specHash(d) == specHash(with) {
		t.Error("a link that is read left the process's hash as it was")
	}
}

// A location that is a link to /dev/null holds nothing to keep from anybody, and is how a
// program is told to read no file, KUBECONFIG=/dev/null as well as the name of a link to it.
// Denied by where it leads, it is what every program a plugin starts is given for its input.
func TestALocationThatLeadsToNothingIsKeptFromNobody(t *testing.T) {
	for _, what := range []string{"KUBECONFIG", "KUBECONFIG a link", ".netrc", ".npmrc", ".aws", ".codex/auth.json", "rta's own"} {
		t.Run(what, func(t *testing.T) {
			home := signedInHome(t)
			t.Setenv("KUBECONFIG", "")
			link := filepath.Join(home, what)
			switch what {
			case "KUBECONFIG":
				t.Setenv("KUBECONFIG", os.DevNull)
			case "KUBECONFIG a link":
				link = filepath.Join(home, "nokube")
				t.Setenv("KUBECONFIG", link)
			case "rta's own":
				link = filepath.Join(home, "nokey")
				t.Setenv("RTA_KV_IDENTITY", link)
			}
			if what != "KUBECONFIG" {
				if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(os.DevNull, link); err != nil {
					t.Fatal(err)
				}
			}
			d, err := Resolve()
			if err != nil {
				t.Fatal(err)
			}
			if out, err := confinedCommand(t, d, "/bin/sh", "-c", "echo x > /dev/null && cat < /dev/null && echo started"); err != nil || !strings.Contains(out, "started") {
				t.Errorf("a plugin cannot open %s: %v %s", os.DevNull, err, out)
			}
			// The link keeps its place: what stood there told a program to read nothing.
			if what == "KUBECONFIG" || runtime.GOOS == "linux" {
				return
			}
			if out, err := confinedCommand(t, d, "/bin/sh", "-c", `rm "`+link+`"`); err == nil {
				t.Errorf("a plugin removed the link: %s", out)
			}
		})
	}
}
