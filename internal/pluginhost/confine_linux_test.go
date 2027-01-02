package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// confining is d as strict confines with it here, the test binary being the shim (TestMain).
func confining(t *testing.T, d DenySet) DenySet {
	t.Helper()
	if landlockABI() < 1 {
		t.Skip("this kernel has no Landlock")
	}
	d.Strict, d.Shim = true, os.Args[0]
	return d
}

// flagged is the paths policy gives after flag.
func flagged(policy []string, flag string) []string {
	var out []string
	for i := 0; i+1 < len(policy); i += 2 {
		if policy[i] == flag {
			out = append(out, policy[i+1])
		}
	}
	return out
}

// A strict plugin reaches the system, TMPDIR, its own binary, the tools on its
// PATH and what it was granted — and of the home directory nothing else: not
// a PATH entry inside it, not the directory its binary sits in.
func TestTheStrictPolicyAllowsWhatAPluginNeedsAndNothingElseOfHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	kube := filepath.Join(home, ".kube")
	bin := filepath.Join(home, "bin")
	for _, dir := range []string{kube, bin} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	plugin := filepath.Join(bin, "rta-plugin-demo")
	if err := os.WriteFile(plugin, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":/usr/bin:"+home+":relative")

	policy := strictPolicy(DenySet{Strict: true, Readable: []string{kube}}, plugin)
	rx, ro, rw := flagged(policy, "--rx"), flagged(policy, "--ro"), flagged(policy, "--rw")
	for _, want := range []struct {
		in   []string
		path string
	}{{rx, "/usr"}, {rx, plugin}, {rx, "/usr/bin"}, {ro, "/proc"}, {ro, kube}, {rw, "/dev/null"}} {
		if !slices.Contains(want.in, want.path) {
			t.Errorf("the policy does not allow %s: %q", want.path, policy)
		}
	}
	for _, p := range append(append(rx, ro...), rw...) {
		if p == home || p == bin || p == "relative" || p == os.TempDir() {
			t.Errorf("the policy allows %s, which hands the plugin the home directory or everybody's temporary one: %q", p, policy)
		}
	}
}

// The temporary directory a strict plugin gets is the one made for its launch,
// on its policy and as its TMPDIR, in place of the one it inherited.
func TestAStrictLaunchGetsATemporaryDirectoryOfItsOwn(t *testing.T) {
	cmd := exec.Command("/opt/rta/rta", ConfineCommand, "--rx", "/usr", "--", "/usr/bin/true")
	cmd.Env = []string{"PATH=/usr/bin", "TMPDIR=/tmp"}
	confineLaunch(cmd, DenySet{Strict: true}, "/tmp/rta-sock-1")
	if want := []string{"/opt/rta/rta", ConfineCommand, "--rw", "/tmp/rta-sock-1", "--rx", "/usr", "--", "/usr/bin/true"}; !slices.Equal(cmd.Args, want) {
		t.Errorf("args = %q, want %q", cmd.Args, want)
	}
	if want := []string{"PATH=/usr/bin", "TMPDIR=/tmp/rta-sock-1"}; !slices.Equal(cmd.Env, want) {
		t.Errorf("env = %q, want %q", cmd.Env, want)
	}
	plain := exec.Command("/usr/bin/true")
	confineLaunch(plain, DenySet{}, "/tmp/rta-sock-2")
	if len(plain.Args) != 1 {
		t.Errorf("an unconfined launch was given a policy: %q", plain.Args)
	}
}

// Strict starts the plugin through rta, with the policy before the command;
// anything else runs the command as it is.
func TestAStrictLaunchGoesThroughTheShim(t *testing.T) {
	name, argv := wrap(DenySet{Strict: true, Shim: "/opt/rta/rta"}, "/usr/bin/true", []string{"serve"})
	if name != "/opt/rta/rta" || argv[0] != ConfineCommand {
		t.Fatalf("a strict launch runs %s %q, want the shim", name, argv)
	}
	if i := slices.Index(argv, "--"); i < 0 || !slices.Equal(argv[i+1:], []string{"/usr/bin/true", "serve"}) {
		t.Errorf("the command after the policy is %q", argv)
	}
	if name, argv := wrap(DenySet{}, "/usr/bin/true", []string{"serve"}); name != "/usr/bin/true" || !slices.Equal(argv, []string{"serve"}) {
		t.Errorf("an unconfined launch runs %s %q", name, argv)
	}
}

// What strict asks of the configuration is held to: asked, a launch is ready
// with the shim on a kernel that has Landlock and refused on one that has not.
func TestStrictInTheConfigurationIsWhatTheLaunchGets(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	d, err := Resolve()
	if err != nil || d.Strict {
		t.Fatalf("with nothing asked, Resolve = strict %v, %v", d.Strict, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("confine: strict\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err = Resolve()
	switch {
	case landlockABI() < 1:
		if !errors.Is(err, errNoLandlock) {
			t.Errorf("strict on a kernel without Landlock = %v, want the refusal", err)
		}
	case err != nil || !d.Strict || d.Shim == "":
		t.Errorf("strict with Landlock = strict %v, shim %q, %v", d.Strict, d.Shim, err)
	default:
		// Cut short, as while it is saved, it asks for nothing, and a process that starts
		// after a strict one is strict all the same.
		if err := os.Truncate(filepath.Join(dir, "config.yaml"), 0); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if d, err = d.again("/usr/bin/true", nil, nil); err != nil || !d.Strict || d.Shim == "" {
				t.Errorf("after a strict one = strict %v, shim %q, %v", d.Strict, d.Shim, err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("confine: [strict\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(); err == nil {
		t.Error("a configuration that does not load let a launch through without saying whether it is strict")
	}
	// A word strict is not was read as not asking, and every plugin ran with
	// this user's full access: it may be the very file that asks.
	for _, word := range []string{"Strict", "stric", "true", "landlock"} {
		if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("confine: "+word+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if d, err := Resolve(); err == nil || !strings.Contains(err.Error(), "none starts") {
			t.Errorf("confine: %s let a launch through, strict %v, %v", word, d.Strict, err)
		}
	}
}

// The shim confines for real: under it, a shell reads and writes what the
// policy names, and is refused a file beside them it does not name — the
// same file it reads unconfined.
func TestTheShimConfinesWhatItStarts(t *testing.T) {
	if landlockABI() < 1 {
		t.Skip("this kernel has no Landlock")
	}
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("hunter2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	allowed := t.TempDir()
	script := "cat " + secret + "; echo written > " + allowed + "/f && cat " + allowed + "/f"
	args := []string{ConfineCommand}
	for _, p := range systemExec {
		args = append(args, "--rx", p)
	}
	args = append(args, "--rw", "/dev/null", "--rw", allowed, "--", "/bin/sh", "-c", script)
	out, _ := exec.Command(os.Args[0], args...).CombinedOutput() //nolint:gosec // the test binary, as the shim
	if strings.Contains(string(out), "hunter2") || !strings.Contains(string(out), "Permission denied") {
		t.Errorf("the confined shell read a file the policy does not name:\n%s", out)
	}
	if !strings.Contains(string(out), "written") {
		t.Errorf("the confined shell could not write where the policy allows:\n%s", out)
	}
	plain, err := exec.Command("/bin/sh", "-c", "cat "+secret).CombinedOutput()
	if err != nil || !strings.Contains(string(plain), "hunter2") {
		t.Fatalf("the file is not readable unconfined either, so the test proves nothing: %v %s", err, plain)
	}
}

// A plugin under strict is called through the shim as any other is: its connection
// reaches it past the policy, which is set in the process the shim then becomes. It has
// a temporary directory of its own for as long as it runs.
func TestAPluginIsCalledThroughTheShim(t *testing.T) {
	if landlockABI() < 1 {
		t.Skip("this kernel has no Landlock")
	}
	bin, tmp, dir := hello(t), t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("RTA_DATA_DIR", filepath.Join(dir, "data"))
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("confine: strict\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := New()
	t.Cleanup(h.CloseAll)
	c, err := h.Open(context.Background(), bin)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := greetWith(t, c, "world"); err != nil || v.(view.Text).Body != "Hello, world!" {
		t.Errorf("a call answered %v, %v", v, err)
	}
	proc := fmt.Sprintf("/proc/%d/", commandOf(c).Process.Pid)
	if status, err := os.ReadFile(proc + "status"); err != nil || !strings.Contains(string(status), "NoNewPrivs:\t1") {
		t.Errorf("it is not confined: %v\n%s", err, status)
	}
	left := leftovers(t, tmp)
	if len(left) != 1 {
		t.Fatalf("it has %v in TMPDIR, want a directory of its own", left)
	}
	environ, err := os.ReadFile(proc + "environ")
	if err != nil || !slices.Contains(strings.Split(string(environ), "\x00"), "TMPDIR="+filepath.Join(tmp, left[0])) {
		t.Errorf("its TMPDIR is not that directory: %v\n%q", err, environ)
	}
	h.CloseAll()
	if left := leftovers(t, tmp); len(left) != 0 {
		t.Errorf("closed, it left %v", left)
	}
}

// tree makes each of files under root, a name ending in / as a directory and
// one holding " -> " as a link to what follows it, and returns root.
func tree(t *testing.T, files ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, f := range files {
		name, target, link := strings.Cut(f, " -> ")
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		var err error
		switch {
		case link:
			err = os.Symlink(target, p)
		case strings.HasSuffix(name, "/"):
			err = os.MkdirAll(p, 0o700)
		default:
			err = os.WriteFile(p, []byte(name), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// A directory strict allows is allowed whole only when nothing it is to leave
// out lies inside it. Otherwise each entry is allowed in its place, as deep
// as the path down to what is left out, and that and a link leading to it are
// not; the one link that leads elsewhere is allowed as it stands.
func TestCarvingAllowsADirectoryWithoutWhatLiesInsideIt(t *testing.T) {
	root := tree(t, "hostname", "ssl/ca.pem", "rta/README", "rta/config/config.yaml", "rta/tokens/tokens",
		"in -> rta/tokens/tokens", "out -> ssl")
	off := []string{filepath.Join(root, "rta/config"), filepath.Join(root, "rta/tokens/tokens")}
	want := []string{"hostname", "out", "rta/README", "ssl"}
	for i, w := range want {
		want[i] = filepath.Join(root, w)
	}
	if got := carve(root, off); !slices.Equal(got, want) {
		t.Errorf("carve = %q, want %q", got, want)
	}
	if got := carve(root, nil); !slices.Equal(got, []string{root}) {
		t.Errorf("with nothing to leave out, carve = %q, want the directory whole", got)
	}
	for _, gone := range []string{filepath.Join(root, "rta/config"), filepath.Join(root, "rta/config/config.yaml"),
		filepath.Join(root, "missing")} {
		if got := carve(gone, off); got != nil {
			t.Errorf("carve(%s) = %q, want nothing: it is left out, inside what is, or not there", gone, got)
		}
	}
}

// A Kubernetes secret is mounted as a link to a file under `..data`, itself a
// link to a directory named by its timestamp. Every way into the file is left
// out: the link a server is started with, the link to the directory, and the
// directory itself.
func TestCarvingLeavesOutASecretMountedTheKubernetesWay(t *testing.T) {
	root := tree(t, "tokens/..2026_10_31_14_00_00.1/tokens", "tokens/..data -> ..2026_10_31_14_00_00.1",
		"tokens/tokens -> ..data/tokens", "hostname")
	named := filepath.Join(root, "tokens/tokens")
	if got := carve(root, withTarget(named)); !slices.Equal(got, []string{filepath.Join(root, "hostname")}) {
		t.Errorf("carve = %q, want only the hostname: nothing of the mounted secret", got)
	}
}

// The home directory is left out of the system's directories, where a
// service account's home often is, and rta's own state out of a location a
// plugin was granted, where the operator may keep the store's key.
func TestTheStrictPolicyCarvesRtasOwnAndTheHomeDirectoryOutOfWhatItAllows(t *testing.T) {
	granted := tree(t, "id_ed25519", "known_hosts", "rta.key")
	key := filepath.Join(granted, "rta.key")
	t.Setenv("HOME", t.TempDir())
	policy := strictPolicy(DenySet{Strict: true, NoAccess: []string{key}, Readable: []string{granted}}, "/bin/sh")
	ro := flagged(policy, "--ro")
	for _, want := range []string{filepath.Join(granted, "id_ed25519"), filepath.Join(granted, "known_hosts")} {
		if !slices.Contains(ro, want) {
			t.Errorf("the policy does not allow %s beside the key: %q", want, ro)
		}
	}
	if slices.Contains(ro, granted) || slices.Contains(ro, key) {
		t.Errorf("the policy allows the key, or the directory holding it whole: %q", ro)
	}
	opt := tree(t, "service/.ssh/id_ed25519", "share/zoneinfo")
	if got := carve(opt, withTarget(filepath.Join(opt, "service"))); !slices.Equal(got,
		[]string{filepath.Join(opt, "share")}) {
		t.Errorf("a system directory holding the home directory carves to %q, want everything but it", got)
	}
}

// besideSystem makes root one of the system's directories for one test.
func besideSystem(t *testing.T, root string) {
	t.Helper()
	was := systemExec
	t.Cleanup(func() { systemExec = was })
	systemExec = append(slices.Clone(was), root)
}

// A kubeconfig is where the operator says, and k3s has its own under /etc: a credential
// location is kept out of the system's directories until the plugin is given it, and what
// lies beside it there is read as before. So is one on the PATH, and one inside a location
// of another need that the plugin was given.
func TestTheStrictPolicyKeepsWhatWasNotGivenOutOfTheSystemsDirectories(t *testing.T) {
	system := tree(t, "hosts", "rancher/k3s/k3s.yaml", "rancher/k3s/registries.yaml")
	kubeconfig := filepath.Join(system, "rancher/k3s/k3s.yaml")
	besideSystem(t, system)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", system)
	t.Setenv("SSL_CERT_FILE", "")
	t.Setenv("SSL_CERT_DIR", "")
	policy := strictPolicy(DenySet{Strict: true, NoRead: []string{kubeconfig}}, "/bin/sh")
	for i := 1; i < len(policy); i += 2 {
		if inside(kubeconfig, policy[i]) {
			t.Errorf("%s %s allows a kubeconfig the plugin was not given", policy[i-1], policy[i])
		}
	}
	for _, want := range []string{"hosts", "rancher/k3s/registries.yaml"} {
		if !slices.Contains(flagged(policy, "--rx"), filepath.Join(system, want)) {
			t.Errorf("%s, which is beside it, is not allowed: %q", want, policy)
		}
	}
	piped := flagged(strictPolicy(DenySet{Strict: true, NoRead: []string{"/proc/1/fd/63", "/dev/zero"}}, "/bin/sh"), "--ro")
	if !slices.Contains(piped, "/proc") {
		t.Errorf("a kubeconfig that is a pipe of the shell's costs the plugin what it reads about itself: %q", piped)
	}
	own := flagged(strictPolicy(DenySet{Strict: true, NoAccess: []string{"/proc/1/fd/63"}}, "/bin/sh"), "--ro")
	if !slices.Contains(own, "/proc") {
		t.Errorf("a file of rta's own that is a pipe of the shell's costs the plugin the same: %q", own)
	}
	given := strictPolicy(DenySet{Strict: true, Readable: []string{kubeconfig}}, "/bin/sh")
	if !slices.Contains(flagged(given, "--ro"), kubeconfig) {
		t.Errorf("one the plugin was given is not allowed: %q", given)
	}

	ssh := tree(t, "id_ed25519", "cluster.yaml")
	cluster := filepath.Join(ssh, "cluster.yaml")
	d := DenySet{Strict: true, Readable: []string{ssh}, NoRead: []string{cluster}}
	ro := flagged(strictPolicy(d, "/bin/sh"), "--ro")
	if slices.Contains(ro, ssh) || slices.Contains(ro, cluster) || !slices.Contains(ro, filepath.Join(ssh, "id_ed25519")) {
		t.Errorf("a kubeconfig in the location of another need: %q", ro)
	}
	// The other way round, a file given by its own need inside a location that was not.
	d = DenySet{Strict: true, Readable: []string{cluster}, NoRead: []string{ssh}}
	if ro := flagged(strictPolicy(d, "/bin/sh"), "--ro"); !slices.Contains(ro, cluster) || slices.Contains(ro, ssh) {
		t.Errorf("a kubeconfig that was given, in a location that was not: %q", ro)
	}
}

// A location that a link leads into a folder with more entries than an exec takes is not left
// out of it: the plugin starts, reads what else is there, and the set says what it is not kept
// from. home-manager makes ~/.npmrc a link into /nix/store, and with that one no plugin of the
// machine was started by the kernel.
func TestALocationAmongTooManyEntriesStopsNoPlugin(t *testing.T) {
	home := signedInHome(t)
	// Long names, and long ones above them, for few files: the kernel counts the bytes of each
	// path. More of them than the 6 MiB that it takes at the most, however large a stack the
	// machine that runs this allows.
	deep := filepath.Join(strings.Repeat("a", 200), strings.Repeat("b", 200), strings.Repeat("c", 200))
	store := filepath.Join(tree(t, filepath.Join(deep, "hosts")), deep)
	for i := range 9000 {
		if err := os.WriteFile(filepath.Join(store, fmt.Sprintf("%05d-%s", i, strings.Repeat("x", 240))), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	npmrc := writeFile(t, "a token", store, "zz-npmrc")
	near := writeFile(t, "clusters", store, "rancher", "k3s.yaml")
	small := tree(t, "beside", "kube/config")
	// As many as an /etc has.
	for i := range 500 {
		if err := os.WriteFile(filepath.Join(small, fmt.Sprintf("%05d-%s", i, strings.Repeat("x", 100))), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	besideSystem(t, store)
	besideSystem(t, small)
	link := filepath.Join(home, ".npmrc")
	if err := os.Symlink(npmrc, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", near+":"+filepath.Join(small, "kube", "config"))
	t.Setenv("RTA_CONFIG", writeFile(t, "confine: strict\n", home, ".config", "rta", "config.yaml"))
	d, err := Resolve()
	if err != nil {
		if landlockABI() < 1 {
			t.Skip("this kernel has no Landlock")
		}
		t.Fatal(err)
	}
	if want := []Crowded{{near, near, store}, {link, npmrc, store}}; !slices.Equal(d.Crowded, want) {
		t.Errorf("not kept back: %+v, want %+v", d.Crowded, want)
	}
	if out, err := confinedCommand(t, d, "/bin/cat", filepath.Join(store, "hosts")); err != nil {
		t.Errorf("a plugin does not start, or reads nothing of the folder: %v %.200s", err, out)
	}
	// One that is among some hundreds is kept back all the same.
	if out, err := confinedCommand(t, d, "/bin/cat", filepath.Join(small, "kube", "config")); err == nil {
		t.Errorf("a plugin reads a kubeconfig it was not given: %s", out)
	}
	with := d
	with.Crowded = nil
	if specHash(d) == specHash(with) {
		t.Error("what is not kept back left the process's hash as it was")
	}
	if _, err := confinedCommand(t, with, "/bin/true"); err == nil {
		t.Error("a policy that names every entry starts a plugin, so this test proves nothing")
	}
}

// The home directory is no location among others: a folder of the system's that holds it is
// named entry by entry however many there are, and never allowed whole.
func TestTheHomeDirectoryIsLeftOutHoweverManyAreBesideIt(t *testing.T) {
	users := tree(t, "ana/notes", "app/readme")
	for i := range 2500 {
		if err := os.WriteFile(filepath.Join(users, fmt.Sprintf("%05d-%s", i, strings.Repeat("x", 240))), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	home := filepath.Join(users, "ana")
	t.Setenv("HOME", home)
	besideSystem(t, users)
	kube := filepath.Join(users, "app", "readme")
	d := DenySet{Strict: true, NoRead: []string{kube}}
	if d.Crowded = crowded(d.allowances()); len(d.Crowded) != 0 {
		t.Errorf("what is beside the home directory costs nothing more to leave out, and is not: %+v", d.Crowded)
	}
	if policy := strictPolicy(d, "/bin/sh"); slices.Contains(policy, users) || slices.Contains(policy, home) || slices.Contains(policy, kube) {
		t.Error("the policy allows the home directory, or a location beside it")
	}
}

// The set a plugin is launched under, from the variable to the kernel: a shell under it is
// refused the kubeconfig without the access, reads what is beside it, and reads it with the
// access.
func TestTheShimRefusesAKubeconfigOfTheSystemsWithoutTheAccess(t *testing.T) {
	if landlockABI() < 1 {
		t.Skip("this kernel has no Landlock")
	}
	system := tree(t, "hosts", "rancher/k3s/k3s.yaml")
	kubeconfig := filepath.Join(system, "rancher/k3s/k3s.yaml")
	if err := os.WriteFile(kubeconfig, []byte("clusters: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	besideSystem(t, system)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("RTA_CONFIG", filepath.Join(home, "rta", "config.yaml"))
	t.Setenv("RTA_DATA_DIR", filepath.Join(home, "data"))
	t.Setenv("KUBECONFIG", kubeconfig)
	for name, tc := range map[string]struct {
		given []plugin.Need
		reads bool
	}{"without the access": {nil, false}, "with it": {[]plugin.Need{plugin.NeedKubeconfig}, true}} {
		t.Run(name, func(t *testing.T) {
			d, err := ResolveAllowing(tc.given, nil)
			if err != nil {
				t.Fatal(err)
			}
			d.Strict = true
			args := append(append([]string{ConfineCommand}, strictPolicy(d, "/bin/sh")...), "--", "/bin/sh", "-c",
				"cat "+filepath.Join(system, "hosts")+"; cat "+kubeconfig)
			out, _ := exec.Command(os.Args[0], args...).CombinedOutput() //nolint:gosec // the test binary, as the shim
			if !strings.Contains(string(out), "hosts") {
				t.Errorf("the confined shell could not read beside the kubeconfig:\n%s", out)
			}
			if got := strings.Contains(string(out), "clusters: []"); got != tc.reads {
				t.Errorf("the confined shell read the kubeconfig: %v, want %v\n%s", got, tc.reads, out)
			}
		})
	}
}

// The shim holds a carved location for real: a shell started under the policy
// reads beside the store's key in the location it was granted, and is refused
// the key.
func TestTheShimRefusesRtasOwnInsideAGrantedLocation(t *testing.T) {
	if landlockABI() < 1 {
		t.Skip("this kernel has no Landlock")
	}
	granted := tree(t, "known_hosts", "rta.key")
	key := filepath.Join(granted, "rta.key")
	if err := os.WriteFile(key, []byte("hunter2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	policy := strictPolicy(DenySet{Strict: true, NoAccess: []string{key}, Readable: []string{granted}}, "/bin/sh")
	script := "cat " + filepath.Join(granted, "known_hosts") + "; cat " + key
	args := append(append([]string{ConfineCommand}, policy...), "--", "/bin/sh", "-c", script)
	out, _ := exec.Command(os.Args[0], args...).CombinedOutput() //nolint:gosec // the test binary, as the shim
	if !strings.Contains(string(out), "known_hosts") {
		t.Errorf("the confined shell could not read beside the key:\n%s", out)
	}
	if strings.Contains(string(out), "hunter2") || !strings.Contains(string(out), "Permission denied") {
		t.Errorf("the confined shell read the store's key in a granted location:\n%s", out)
	}
}

// `rta mcp serve --token-file /dev/fd/9` is a file of rta's own under /proc, which is allowed
// whole all the same: what another process has open is not for a confined one, by any name.
func TestAStrictPluginStartsBesideAnOpenFileOfRtas(t *testing.T) {
	d := confining(t, DenySet{})
	token := filepath.Join(t.TempDir(), "tokens")
	if err := os.WriteFile(token, []byte("held"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	open := fmt.Sprintf("/proc/%d/fd/%d", os.Getpid(), f.Fd())
	if out, err := exec.Command("/bin/cat", open).CombinedOutput(); err != nil || string(out) != "held" {
		t.Fatalf("a program that is not confined reads it: %v: %s", err, out)
	}
	d.NoAccess = []string{open, token}
	if out, err := confinedCommand(t, d, "/bin/cat", "/proc/self/status"); err != nil || !strings.Contains(out, "Name:") {
		t.Errorf("a plugin does not read what the system says of itself: %v: %s", err, out)
	}
	if out, err := confinedCommand(t, d, "/bin/cat", open); err == nil || strings.Contains(out, "held") {
		t.Errorf("a plugin reads the open file of rta's: %s", out)
	}
}
