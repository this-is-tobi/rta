package pluginhost

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Confinement on macOS is sandbox-exec wrapping the plugin's argv.
//
// sandbox-exec is documented as deprecated and has been since 10.8. It is
// also what Chrome, Firefox and every Homebrew sandbox actually use, it ships
// on every supported macOS, and the alternative is nothing. Deprecated and
// working beats undeprecated and absent; if Apple removes it, this returns an
// error and the platform joins Linux in reporting itself unconfined, which is
// a one-line change and an honest one.

const confined = true

// dataVolume is where macOS has the volume with everything of the person's on it, which it
// shows at the root of the machine as well: /Users is a second name of a directory there. No
// link leads from one to the other, so nothing that follows links finds them to be the same.
const dataVolume = "/System/Volumes/Data"

// spelled is p as a rule of the profile names it: as it is, between quotes.
//
// **Not %q, which writes a string for Go.** That has an escape for what it would not print, a
// no-break space, a zero width joiner in an emoji, a tab, and the profile's language has none:
// it leaves the backslash out and reads the letters after it, so the rule named a path that is
// not there, and the folder it was for was open. What cannot stand between the quotes as it is,
// validate has refused.
func spelled(p string) string { return `"` + p + `"` }

// spelledSignIn is the rule for a path of NoSignIn: the file, or every file of its directory,
// there now or later, that is called so. The directory is named, and not made a part of the
// expression, so that it is spelled as every other is, whatever is in its name. Both are
// compared in either case where the file system does: a file that a plugin makes in capitals
// is the one that the client opens there (TestNoPluginMakesASignInInCapitals).
func spelledSignIn(p string) string {
	if !aicli.Several(p) {
		return "(subpath " + spelled(p) + ")"
	}
	parts := strings.Split(filepath.Base(p), "*")
	for i, part := range parts {
		parts[i] = regexp.QuoteMeta(part)
	}
	return "(require-all (subpath " + spelled(filepath.Dir(p)) + `) (regex #"/` + strings.Join(parts, "[^/]*") + `$"))`
}

// profile renders the SBPL policy.
//
// (allow default) first, then deny forms, because SBPL is last-match-wins:
// the denials must come after the blanket allow or they are overridden by it.
// That ordering is the whole security property of this string, which is also
// why validate() refuses any path that could close a form early — see
// denyset.go.
func profile(d DenySet) string {
	var b strings.Builder
	b.WriteString("(version 1)\n(allow default)\n")
	// The credential locations first, since what no plugin is given is denied over a
	// location that this one was.
	b.WriteString(readForms(d.readRules()))
	if len(d.Through) > 0 {
		b.WriteString("(allow file-read*\n")
		for _, link := range d.Through {
			b.WriteString("  (literal " + spelled(link) + ")\n")
		}
		b.WriteString(")\n")
	}
	if len(d.NoAccess)+len(d.NoSignIn) > 0 {
		b.WriteString("(deny file-read* file-write*\n")
		for _, p := range d.NoAccess {
			b.WriteString("  (subpath " + spelled(p) + ")\n")
		}
		for _, p := range d.NoSignIn {
			b.WriteString("  " + spelledSignIn(p) + "\n")
		}
		b.WriteString(")\n")
	}
	if len(d.NoWrite) > 0 {
		b.WriteString("(deny file-write*\n")
		for _, p := range d.NoWrite {
			b.WriteString("  (subpath " + spelled(p) + ")\n")
		}
		b.WriteString(")\n")
	}
	// The kernel asks this of a name that is made, a directory moved to it and a
	// link among them, and never of the directory that something is made in, so
	// what is there already goes on being written in.
	if len(d.NoMake) > 0 {
		b.WriteString("(deny file-write-create\n")
		for _, p := range d.NoMake {
			b.WriteString("  (literal " + spelled(p) + ")\n")
		}
		b.WriteString(")\n")
	}
	// An app that is opened is started by launchd and is no child of whoever asked, so not
	// one of these rules holds for it, and one that runs already does what an Apple event
	// asks with the access it has itself. A job is handed to launchd by no plugin either:
	// macOS keeps that from a confined program that no rule allows it to, the first line
	// here included (TestNoPluginHasAnotherProgramStarted).
	b.WriteString("(deny lsopen appleevent-send)\n")
	// A disk image is a directory with what is in it, put over another without a
	// change to either, and there is no name to deny that by.
	b.WriteString("(deny file-mount)\n")
	// The system remembers what changed in every directory, and tells whoever may see that
	// the directory is there: the names of the files made in rta's own and removed since,
	// from before the plugin started too. It asks no rule about any of them, so nobody is
	// let ask it.
	b.WriteString("(deny mach-lookup (global-name \"com.apple.FSEvents\"))\n")
	var unread strings.Builder
	for _, p := range d.NoRead {
		unread.WriteString("  (subpath " + spelled(p) + ")\n")
	}
	// **A rule that names a path stops applying when the path stops having
	// that name.** Renaming is the operation that does it, and in SBPL a
	// rename needs unlink permission on what is being renamed — so this is the
	// verb that makes every rule above hold: without it `mv ~/.ssh ~/x`
	// succeeds and every key is readable one command later, at a path no rule
	// mentions. The whole read-denied tier was worth nothing.
	//
	// Two kinds of filter, deliberately. `subpath` over the read-denied set,
	// so nothing inside it can be moved out either. `literal` over the names on
	// the way, because those directories must stay put while everything
	// inside them stays ordinary — `~` is on that list, and denying writes
	// under a subpath rooted there would deny most of what a plugin does.
	//
	// NoAccess, NoSignIn and NoWrite need neither: file-write* already contains
	// file-write-unlink.
	if unread.Len() > 0 || len(d.NoMove) > 0 {
		b.WriteString("(deny file-write-unlink\n" + unread.String())
		for _, p := range d.NoMove {
			b.WriteString("  (literal " + spelled(p) + ")\n")
		}
		b.WriteString(")\n")
	}
	// And a clone of one of them is all that is in it under a name with no rule,
	// where a file in it is asked about by no name. What is denied for reading is
	// cloned by nobody already.
	if len(d.NoMove) > 0 {
		b.WriteString("(deny file-clone\n")
		for _, p := range d.NoMove {
			b.WriteString("  (literal " + spelled(p) + ")\n")
		}
		b.WriteString(")\n")
	}
	// Last, because SBPL is last-match-wins and this one has to win over the
	// tier1 denial above it: reads of the artifact's own directory, and
	// nothing else — the write verbs are not named, so those denials stand.
	// DenySet.Own says why a process needs this at all.
	if len(d.Own) > 0 {
		b.WriteString("(allow file-read*\n")
		for _, p := range d.Own {
			b.WriteString("  (subpath " + spelled(p) + ")\n")
		}
		b.WriteString(")\n")
	}
	if way := d.wayToOwn(); len(way) > 0 {
		b.WriteString("(allow file-read-metadata\n")
		for _, p := range way {
			b.WriteString("  (literal " + spelled(p) + ")\n")
		}
		b.WriteString(")\n")
	}
	return b.String()
}

// wayToOwn is the denied directories that Own lies in, each of which a plugin may see to
// be there, and neither list nor open.
//
// A program that is a script has an interpreter, and Node's looks at every directory on the
// way to the script, for links, before it reads it: told that it may not, it ends there. So
// no plugin in TypeScript started, installed or found on $PATH, since rta runs a copy of its
// own of the one as of the other.
func (d DenySet) wayToOwn() []string {
	var way []string
	for _, own := range d.Own {
		for p := filepath.Dir(own); slices.ContainsFunc(d.NoAccess, func(denied string) bool { return inside(p, denied) }); p = filepath.Dir(p) {
			way = append(way, p)
			// Where a configuration directory is the root itself, there is no way out of it.
			if p == filepath.Dir(p) {
				break
			}
		}
	}
	return dedupe(way)
}

// readForms is rules as the profile has them, a form for each run of them that say the same.
//
// A location that was given and cannot be spelled is no rule, and is what the one around it
// is, if there is any: refused, which is the side to be wrong on. ResolveAllowing has held the
// others to validate.
func readForms(rules []readRule) string {
	var b strings.Builder
	open := ""
	for _, r := range rules {
		if r.given && validate([]string{r.at}) != nil {
			continue
		}
		verb := "deny"
		if r.given {
			verb = "allow"
		}
		if verb != open {
			if open != "" {
				b.WriteString(")\n")
			}
			b.WriteString("(" + verb + " file-read*\n")
			open = verb
		}
		b.WriteString("  (subpath " + spelled(r.at) + ")\n")
	}
	if open != "" {
		b.WriteString(")\n")
	}
	return b.String()
}

// wrap returns the argv that runs cmd under the deny set.
//
// Inline -p, never -f. A profile written to a temp file and unlinked after
// cmd.Start() loses the race 200 times out of 200, because Start returns
// after fork+exec and before sandbox-exec has opened the file — and under a
// fail-closed rule that is 100% spawn failure on the one platform this
// decision relies on. Leaving the file behind instead trades that for a
// world-readable description of what rta protects, plus a cleanup problem on
// every crash. Inline has neither.
//
// The profile is an argument, not an environment variable and not stdin:
// stdin belongs to the plugin protocol, and an environment
// variable would be inherited by everything the plugin itself spawns.
func wrap(d DenySet, name string, args []string) (string, []string) {
	argv := append([]string{"-p", profile(d), name}, args...)
	return "/usr/bin/sandbox-exec", argv
}

// available reports whether this machine can actually confine, so that a
// missing sandbox-exec is a clear refusal at spawn time rather than an
// exec failure that reads as "plugin not found".
func available() error {
	if _, err := exec.LookPath("/usr/bin/sandbox-exec"); err != nil {
		return fmt.Errorf("/usr/bin/sandbox-exec is not available, so a plugin cannot be confined: %w", err)
	}
	return nil
}

// Confined reports whether this platform confines plugin processes, so that
// `rta doctor` can say so per machine rather than implying a guarantee that
// holds on one OS out of three.
func Confined() bool { return confined }

// Strict reports whether the configuration asks for strict confinement, which
// is a Linux setting: macOS confines every plugin with the deny list whatever
// it says, so the answer is for `rta doctor` to say so, and nothing here
// changes with it.
//
// A confine: that is not strict is an error here too, though nothing it says
// changes a launch on this platform: the same file stops every plugin on
// Linux, and a setting somebody believes in is one doctor says is not read.
//
// A file that does not load answers not strict and no error: nothing here
// starts differently for it, and the config row is where doctor says why.
func Strict() (on bool, abi int, err error) {
	if cfg, lerr := config.Load(); lerr == nil {
		var verr *view.Error
		if on, verr = cfg.StrictConfinement(); verr != nil {
			return false, 0, verr
		}
	}
	return on, 0, nil
}

// strictReady has nothing to fill in on macOS (Strict).
func strictReady(*DenySet, bool) error { return nil }

// strictAllows has no policy to judge by on macOS, where no launch is strict
// (Strict).
func (DenySet) strictAllows(string, string) bool { return true }

// needsTemp is false for the reason confineLaunch does nothing.
func needsTemp(*exec.Cmd, DenySet) bool { return false }

// confineLaunch is a strict launch's own temporary directory, which macOS,
// confining with a deny list, has no rule to add for.
func confineLaunch(*exec.Cmd, DenySet, string) {}

// ConfineMain is the Linux shim (ConfineCommand), which nothing starts here:
// a command line that names it on macOS was not written by rta.
func ConfineMain([]string) {
	fmt.Fprintln(os.Stderr, "rta: "+ConfineCommand+" confines a plugin on Linux, and this is macOS")
	os.Exit(70)
}
