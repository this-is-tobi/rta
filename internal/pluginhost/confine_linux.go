package pluginhost

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/paths"
)

// Linux confines a plugin only when the operator asks, with `confine: strict`
// (config.Config.Confine), and then with Landlock, the kernel's unprivileged
// allow list.
//
// Not by default, and the reason is the model, not the mechanism. macOS
// confines every plugin with a deny list over `(allow default)` (denyset.go
// argues why a deny list there), and Landlock has no deny: it is an allow list,
// additive, fixed for the life of the process. So strict is the stricter
// model and not the same one — a plugin may reach the system, a temporary
// directory of its own, its own binary, the directories on its PATH outside the home directory and the
// credential locations `rta plugin access add` gave it, and nothing else of the
// home directory — and it is the
// operator's to turn on, on a server that runs plugins it does not otherwise
// watch, where tools are the system's.
//
// The mechanism is what once ruled Landlock out, and no longer does. The design
// before this one confined the rta process itself, through go-landlock's
// all-threads path, which returns ENOTSUP in a cgo binary — and `go install`
// builds one by default. A Landlock domain belongs to a thread and survives
// execve, so the plugin is started through rta itself (`rta __confine`,
// ConfineMain) on one locked thread that restricts itself and then becomes the
// plugin: no other thread is involved, cgo or not.

// confined reports whether this platform confines every plugin. Linux does so
// only under strict, which DenySet.Strict carries for one launch.
const confined = false

// dataVolume is macOS's: Linux has no directory that is there under two names without a link.
const dataVolume = ""

func profile(DenySet) string { return "" }

// wrap starts the plugin through the shim when the deny set asks for strict
// confinement, and runs the command unchanged otherwise. The policy is on the
// command line, as the macOS profile is: stdin belongs to the plugin protocol,
// and an environment variable would be inherited by everything the plugin
// spawns.
func wrap(d DenySet, name string, args []string) (string, []string) {
	if !d.Strict {
		return name, args
	}
	argv := append([]string{ConfineCommand}, strictPolicy(d, name)...)
	argv = append(argv, "--", name)
	return d.Shim, append(argv, args...)
}

func available() error { return nil }

// Confined reports whether this platform confines every plugin process: false
// on Linux, where only `confine: strict` does (Strict).
func Confined() bool { return confined }

// Strict reports whether plugins here are confined strictly, and with which
// Landlock ABI, for `rta doctor`; the error is why they would not start.
func Strict() (on bool, abi int, err error) {
	on, err = strictAsked()
	if !on || err != nil {
		return on, 0, err
	}
	abi = landlockABI()
	if abi < 1 {
		return true, 0, errNoLandlock
	}
	return true, abi, nil
}

// errNoLandlock is the refusal of a launch strict confinement cannot hold.
var errNoLandlock = errors.New("confine: strict needs Landlock (Linux 5.13 or later, with landlock among the " +
	"kernel's security modules), and this kernel has none — no plugin starts under it; remove `confine: strict` " +
	"to run plugins unconfined")

// strictAsked reads whether the operator asked for strict confinement. A
// configuration that does not load is refused rather than read as not asking:
// it may be the very file that asks. So is a confine: strict is not.
func strictAsked() (bool, error) {
	cfg, err := config.Load()
	if err != nil {
		return false, fmt.Errorf("the configuration does not load, so whether plugins are to be confined "+
			"strictly is not known, and none starts: %w", err)
	}
	on, verr := cfg.StrictConfinement()
	if verr != nil {
		return false, fmt.Errorf("%s, so whether plugins are to be confined strictly is not known, and none "+
			"starts — %s: %w", verr.Message, verr.Hint, verr)
	}
	return on, nil
}

// strictReady fills in what a strict launch needs, or says why there is none:
// the kernel's Landlock, and rta's own executable to start the plugin through. A
// launch is strict that the configuration asks it of, or that comes after a strict
// one (DenySet.again).
func strictReady(d *DenySet, before bool) error {
	on, err := strictAsked()
	if err != nil || !on && !before {
		return err
	}
	if landlockABI() < 1 {
		return errNoLandlock
	}
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("confine: strict starts each plugin through rta itself, and rta cannot find its own "+
			"executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	d.Strict, d.Shim = true, self
	d.Crowded = crowded(d.allowances())
	return nil
}

// The fixed parts of the strict policy. Only those that exist are named, since
// a rule needs a file to open.
var (
	// systemExec is where a plugin's libraries, its CA bundle, its resolver
	// configuration and the tools it may run live.
	systemExec = []string{"/usr", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32", "/etc", "/opt", "/nix/store"}
	// systemRead is what the Go runtime and most programs read about
	// themselves and the machine: /proc/self, and the cgroup limits that set
	// GOMAXPROCS.
	systemRead = []string{"/proc", "/sys", "/dev/urandom", "/dev/random"}
	// systemWrite is the devices a program writes to without asking.
	systemWrite = []string{"/dev/null", "/dev/zero", "/dev/full"}
)

// allowance is a directory or a file that strict allows, by a flag of the shim's, and what is
// left out of it.
type allowance struct {
	flag, root string
	without    []string
}

// strictPolicy is the allow list for launching name under d, as the shim's
// flags: --rx for reading and executing, --ro for reading, --rw for both and
// writing. Everything not named is refused, rta's own data and configuration
// directories and the rest of the home directory among it.
//
// Each directory it allows is carved, since a directory allowed is all of it:
// the system's around what this artifact is not given (notGiven) and the home
// directory, which a server's layout puts inside them (the chart keeps the
// token file and the roster under /etc/rta, k3s its kubeconfig under
// /etc/rancher, and a service account's home is often under /opt), and a
// granted location around what of the same lies inside it, since it lies in
// the home directory by design (a kv key kept in a granted ~/.ssh).
func strictPolicy(d DenySet, name string) []string {
	var out []string
	// The binary itself and not its directory: a plugin run from the home
	// directory would otherwise be handed all of it. Not carved, since a
	// managed plugin's binary lies in rta's own store, and it is the one file
	// of it the plugin is.
	if _, err := os.Lstat(name); err == nil {
		out = append(out, "--rx", name)
	}
	for _, a := range d.allowances() {
		without := slices.DeleteFunc(slices.Clone(a.without), func(off string) bool {
			return slices.ContainsFunc(d.Crowded, func(c Crowded) bool { return c.At == off })
		})
		for _, allowed := range carve(a.root, without) {
			out = append(out, a.flag, allowed)
		}
	}
	return out
}

// homeForms is the home directory as a rule names it, or nothing where there is none.
func homeForms() []string {
	if h := paths.Home(); h != "" {
		return withTarget(h)
	}
	return nil
}

// allowances is what strict allows a plugin under d besides its own binary.
func (d DenySet) allowances() []allowance {
	home := homeForms()
	notGiven := d.notGiven()
	// The home directory first, for what naming around it leaves of the room (crowded).
	offList := slices.Concat(home, notGiven)
	// What the kernel makes up, where no file of anybody's is. A KUBECONFIG that is a pipe of
	// the shell's is under /proc by the name it leads to, and so is a file of rta's own, as in
	// `--token-file /dev/fd/9`. To carve that out would leave the plugin a rule for each process
	// of the machine and none for its own, and keep it from starting where one of those rules is
	// of a process that it may not look at. What another process has open needs no rule: the
	// kernel shows it to no program that is confined and the other one not.
	kernels := slices.DeleteFunc(slices.Concat(d.neverGiven(), home), func(off string) bool { return inside(off, "/proc") })
	var out []allowance
	add := func(flag string, without []string, paths ...string) {
		for _, p := range paths {
			out = append(out, allowance{flag, p, without})
		}
	}
	add("--rx", offList, systemExec...)
	add("--rx", offList, pathDirs(d)...)
	add("--ro", kernels, systemRead...)
	for _, granted := range d.Readable {
		add("--ro", d.notGivenInside(granted), granted)
	}
	// What the operator named, less the same: a named ~/.config holds
	// ~/.config/gcloud, which is a need's to open, never a path's.
	add("--ro", notGiven, d.Named...)
	// And the CA bundle rta hands every plugin by name (allowedEnv): a
	// corporate SSL_CERT_FILE kept outside the system's directories was
	// unreadable, and Go then verified against the system's bundle alone, so
	// the failure read "certificate signed by unknown authority" — about the
	// server — with nothing to name the setting that refused the file.
	add("--ro", notGiven, certPaths()...)
	add("--rw", kernels, systemWrite...)
	return out
}

// policyRoom is how much of a command line what is named to leave a location out may take, in
// bytes, with the pointer that the kernel counts for each argument.
//
// The kernel takes a quarter of the stack's limit for the arguments and the environment
// together, which is 2 MiB where nobody changed the 8 MiB, and starts nothing with more: tried
// with limits from 256 KiB up, where it is never less than 128 KiB and never more than 6 MiB. A
// quarter of the usual leaves the rest to the environment, and holds with half the stack.
// That is some thousands of entries. /etc has some hundreds, and /nix/store any number.
const policyRoom = 512 << 10

// crowded is what of the locations left out of allowed is not, since the folders on the way to
// it hold more entries than there is room to name (Crowded).
//
// The home directory is left out all the same: that is no one location, and what is allowed
// with it in it is every one. Where even that is too much no plugin starts, as none did.
func crowded(allowed []allowance) []Crowded {
	home := homeForms()
	named := map[[2]string]bool{}
	room := policyRoom
	var out []Crowded
	for _, a := range allowed {
		for _, off := range a.without {
			if slices.ContainsFunc(out, func(c Crowded) bool { return c.At == off }) {
				continue
			}
			for _, dir := range carvedFor(a.root, off) {
				key := [2]string{a.root, dir}
				if named[key] {
					continue
				}
				size, fits := listing(dir, room)
				if !fits && !slices.Contains(home, off) {
					out = append(out, Crowded{Location: writtenAs(off), At: off, Folder: dir})
					break
				}
				named[key] = true
				if fits {
					room -= size
				}
			}
		}
	}
	return out
}

// carvedFor is the directories that carve names entry by entry to leave off out of root, from
// root down.
func carvedFor(root, off string) []string {
	var out []string
	for dir := root; dir != off && inside(off, dir); {
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			break
		}
		out = append(out, dir)
		rest, _ := filepath.Rel(dir, off)
		next, _, _ := strings.Cut(rest, string(filepath.Separator))
		dir = filepath.Join(dir, next)
	}
	return out
}

// listing is what naming each entry of dir takes of the command line, and whether there is
// room for that. One that does not fit is not read to its end.
func listing(dir string, room int) (size int, fits bool) {
	f, err := os.Open(dir)
	if err != nil {
		return 0, true
	}
	defer func() { _ = f.Close() }()
	// A flag and a path, each with the NUL that ends it and a pointer to it.
	each := len("--rx") + 1 + len(dir) + 1 + 1 + 2*8
	for {
		names, err := f.Readdirnames(1024)
		for _, name := range names {
			size += each + len(name)
		}
		if size > room {
			return size, false
		}
		if err != nil || len(names) == 0 {
			return size, true
		}
	}
}

// writtenAs is the location that at is a form of, as the operator has it: ~/.npmrc for what it
// leads to.
func writtenAs(at string) string {
	locations := slices.Concat(tier1(), paths.OwnFiles(), signIns())
	for _, need := range tier2() {
		locations = append(locations, need...)
	}
	for _, location := range locations {
		if slices.Contains(spellings(location), at) {
			return location
		}
	}
	return at
}

// notGiven is what strict keeps out of every directory it allows but a granted location: what
// no plugin is given, and what this artifact was not of the credential locations. A
// kubeconfig is where KUBECONFIG says, and /etc/rancher/k3s/k3s.yaml was read there by a
// plugin that nobody had given one to.
func (d DenySet) notGiven() []string { return slices.Concat(d.neverGiven(), d.NoRead) }

// notGivenInside is what strict keeps out of granted, a location this artifact was given:
// what no plugin is, and what readRules has as not given inside it. One that granted lies
// inside of keeps nothing from it.
func (d DenySet) notGivenInside(granted string) []string {
	out := d.neverGiven()
	for _, other := range d.NoRead {
		if given, _ := d.givenAt(other); !given && inside(other, granted) {
			out = append(out, other)
		}
	}
	return out
}

// certPaths is where SSL_CERT_FILE and SSL_CERT_DIR point, each as given and
// where it leads: the file, and each directory of the list. Held to a named
// path's rules (CheckPath), since they are paths named for every plugin to
// read: one that is the home directory, holds it or leads to it gives nothing.
func certPaths() []string {
	var out []string
	add := func(p string) {
		if filepath.IsAbs(p) {
			if _, verr := CheckPath(p); verr == nil {
				out = append(out, withTarget(p)...)
			}
		}
	}
	add(os.Getenv("SSL_CERT_FILE"))
	for _, dir := range filepath.SplitList(os.Getenv("SSL_CERT_DIR")) {
		add(dir)
	}
	return out
}

// strictAllows is whether the policy a strict launch of exe is given lets it
// open path, judged by where both lead: the kernel follows a link before it
// looks, and a rule holds the directory its path was opened on. Read off
// strictPolicy itself, so the two cannot come to disagree. The temporary
// directory confineLaunch adds for each launch is not on it, and a file there
// is the plugin's own, never one it was refused.
func (d DenySet) strictAllows(exe, path string) bool {
	if at, err := filepath.EvalSymlinks(path); err == nil {
		path = at
	}
	policy := strictPolicy(d, exe)
	for i := 1; i < len(policy); i += 2 {
		root := policy[i]
		if at, err := filepath.EvalSymlinks(root); err == nil {
			root = at
		}
		if inside(path, root) {
			return true
		}
	}
	return false
}

// carve is the rules that allow root without anything beneath it that off
// names: root itself when nothing of off lies inside it, nothing when root
// is one of off or lies inside one, and otherwise each of its entries, carved
// the same way, with root itself left unnamed.
//
// **Landlock only allows, and a directory allowed is everything beneath
// it.** A deny list says "/etc, but not /etc/rta"; an allow list can only
// name every entry of /etc that is not /etc/rta, which is what this does, as
// deep as the path to what is left out goes. A file created in root after the
// launch is on no rule, which is the direction to be wrong in.
//
// A link is judged by where it leads, since the kernel follows it before
// Landlock looks at what it reached: one that leads to or into what is left
// out is not allowed. One that leads elsewhere is allowed and never descended
// into, so a loop of links ends, and a link to a directory that holds what is
// left out is not allowed at all, rather than carved through, for the same
// reason. That is the shape a Kubernetes secret is mounted in: the file is a
// link into `..data`, a link to a directory named by its timestamp. A
// directory that cannot be listed allows nothing.
func carve(root string, off []string) []string {
	info, err := os.Lstat(root)
	if err != nil {
		return nil
	}
	link := info.Mode()&os.ModeSymlink != 0
	at := root
	if link {
		if at, err = filepath.EvalSymlinks(root); err != nil {
			return nil
		}
	}
	if slices.ContainsFunc(off, func(o string) bool { return inside(root, o) || inside(at, o) }) {
		return nil
	}
	if !slices.ContainsFunc(off, func(o string) bool { return inside(o, root) || inside(o, at) }) {
		return []string{root}
	}
	if link || !info.IsDir() {
		return nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		out = append(out, carve(filepath.Join(root, e.Name()), off)...)
	}
	return out
}

// needsTemp reports whether this launch is given a temporary directory of its own,
// which is what confineLaunch does with one: a strict one is.
func needsTemp(cmd *exec.Cmd, d DenySet) bool {
	return d.Strict && len(cmd.Args) >= 2 && cmd.Args[1] == ConfineCommand
}

// confineLaunch gives a strict launch the one temporary directory it may use:
// the one made for it (tempDir), which goes with the process, named on the policy
// and as its TMPDIR. Not TMPDIR itself, which is
// everybody's: on a machine with no home directory rta's own state is kept in
// a private directory under it (paths.Data), and a rule beneath TMPDIR would
// hand that over with everything else there.
func confineLaunch(cmd *exec.Cmd, d DenySet, dir string) {
	if !needsTemp(cmd, d) {
		return
	}
	cmd.Args = slices.Insert(cmd.Args, 2, "--rw", dir)
	cmd.Env = append(slices.DeleteFunc(cmd.Env, func(kv string) bool { return strings.HasPrefix(kv, "TMPDIR=") }),
		"TMPDIR="+dir)
}

// pathDirs is the plugin's PATH, which it may run the system's tools from — the
// kube plugin runs kubectl — less the home directory, anything above it and
// anything in it, and anything rta's own state lies in. A tool kept in the
// home directory is part of the home directory: it is run by what reads the
// rest of it (a mise shim reads mise's own state there), and a script there
// may hold what the rest of it holds. A plugin's own binary is allowed on its
// own, wherever it was installed.
func pathDirs(d DenySet) []string {
	home := paths.Home()
	var out []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		dir = filepath.Clean(dir)
		if home != "" && (inside(home, dir) || inside(dir, home)) {
			continue
		}
		if slices.ContainsFunc(d.NoAccess, func(own string) bool { return inside(dir, own) || inside(own, dir) }) {
			continue
		}
		if !slices.Contains(out, dir) && !strings.HasPrefix(dir, "/proc") {
			out = append(out, dir)
		}
	}
	return out
}
