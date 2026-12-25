package pluginhost

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The location of another need, where it lies inside one the plugin was given, is kept from
// it by the gate as by the policy. A kubeconfig that was given is read wherever it is, and
// what is beside it in a location that was not, is not.
func TestStrictRefusesACallNamingWhatThePluginWasNotGiven(t *testing.T) {
	ssh, aws := t.TempDir(), t.TempDir()
	key, cluster := filepath.Join(ssh, "id_ed25519"), filepath.Join(ssh, "cluster.yaml")
	credentials, other := filepath.Join(aws, "credentials"), filepath.Join(aws, "cluster.yaml")
	for _, f := range []string{key, cluster, credentials, other} {
		if err := os.WriteFile(f, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d := DenySet{Strict: true, Readable: append(withTarget(ssh), withTarget(other)...),
		NoRead: append(withTarget(cluster), withTarget(aws)...)}
	for path, refused := range map[string]bool{key: false, cluster: true, other: false, credentials: true} {
		if got := !d.readable(path); got != refused {
			t.Errorf("%s: refused = %v, want %v", path, got, refused)
		}
	}
}

// KUBECONFIG=/dev/null is how kubectl is told to read no file, and holds nothing to keep from
// a plugin, which every program it starts is given for its input.
func TestAKubeconfigThatIsNoFileIsKeptFromNobody(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("KUBECONFIG", os.DevNull)
	d, err := ResolveAllowing(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(d.NoRead, os.DevNull) || strings.Contains(Tier2Path(plugin.NeedKubeconfig), os.DevNull) || needFor(os.DevNull) != "" {
		t.Errorf("%s is a credential location: %q", os.DevNull, d.NoRead)
	}
	if d, err = ResolveAllowing([]plugin.Need{plugin.NeedKubeconfig}, nil); err != nil || d.Kubeconfig != os.DevNull {
		t.Errorf("a plugin given the kubeconfig is started with %q, want the variable as it is (%v)", d.Kubeconfig, err)
	}
}

// The need a refused file is asked for by, from where the file is.
func TestTheNeedOfAFileIsTheOneWhoseLocationItIsIn(t *testing.T) {
	home := t.TempDir()
	kubeconfig := filepath.Join(t.TempDir(), "k3s.yaml")
	t.Setenv("HOME", home)
	t.Setenv("KUBECONFIG", kubeconfig)
	// A location that is a link, asked for by the name of either end, and a link into one.
	aws, into := filepath.Join(home, "dot", "aws"), filepath.Join(home, "key")
	writeFile(t, "x", aws, "credentials")
	writeFile(t, "x", home, ".ssh", "id_ed25519")
	for link, to := range map[string]string{filepath.Join(home, ".aws"): aws, into: filepath.Join(home, ".ssh", "id_ed25519")} {
		if err := os.Symlink(to, link); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]plugin.Need{
		filepath.Join(home, ".aws", "credentials"): plugin.NeedAWS, filepath.Join(aws, "credentials"): plugin.NeedAWS, into: plugin.NeedSSH,
		kubeconfig: plugin.NeedKubeconfig, filepath.Join(home, ".kube", "config"): plugin.NeedKubeconfig,
		filepath.Join(home, ".ssh", "id_ed25519"): plugin.NeedSSH, filepath.Join(home, "certs", "ca.pem"): "", kubeconfig + ".bak": "",
	} {
		if got := needFor(path); got != want {
			t.Errorf("%s is asked for by %q, want %q", path, got, want)
		}
	}
}

// The gate in front of a strict plugin reads a file a call names the way the
// policy behind it does. A store's key kept inside a granted location is
// carved out of what the plugin may read, so a call naming it is refused before
// the plugin is sent it, as plugin.confine.file, while the file beside it, which
// the plugin may read, passes. Whether rta's own file is one the deny set names
// or one the macOS profile cannot spell (Unnamed), it is rta's either way.
func TestStrictRefusesACallNamingRtasOwnFileInsideAGrantedLocation(t *testing.T) {
	granted := t.TempDir()
	key := filepath.Join(granted, "rta.key")
	beside := filepath.Join(granted, "known_hosts")
	for _, f := range []string{key, beside} {
		if err := os.WriteFile(f, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	named := DenySet{Strict: true, Readable: withTarget(granted), NoAccess: withTarget(key)}
	unnamed := DenySet{Strict: true, Readable: withTarget(granted), Unnamed: []string{key}}
	inputs := []plugin.Field{{Name: "file", Type: plugin.Path}}
	for _, c := range []struct {
		label   string
		d       DenySet
		path    string
		refused bool
	}{
		{"the file beside the key", named, beside, false},
		{"the key the deny set names", named, key, true},
		{"the key the profile cannot name", unnamed, key, true},
	} {
		req := plugin.NewRequest(map[string]any{"file": c.path}, false, false).WithSurface(plugin.SurfaceCLI)
		verr := c.d.namedFile("demo.restore", inputs, req)
		if (verr != nil) != c.refused {
			t.Errorf("%s: refused = %v, want %v (%v)", c.label, verr != nil, c.refused, verr)
			continue
		}
		if verr != nil && verr.Code != "plugin.confine.file" {
			t.Errorf("%s: refused as %s, want plugin.confine.file", c.label, verr.Code)
		}
	}
}
