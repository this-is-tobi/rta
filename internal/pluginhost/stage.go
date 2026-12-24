package pluginhost

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/registry"
)

// ManagedRun is where a plugin found anywhere but in a store is run from: a
// private, content-addressed copy, one directory per digest.
func ManagedRun() string { return filepath.Join(paths.Data(), "plugins", "run") }

// ManagedStaging is where an install puts what it downloads until the store
// has it: <data>/plugins/staging, one directory per install. Beside the store,
// so that the move into it is a rename. Here because the launch has to know it
// (inStore), as it does the store.
func ManagedStaging() string { return filepath.Join(paths.Data(), "plugins", "staging") }

// stale is how long a copy nobody asked for is kept, and a download whose
// install never finished. A plugin developer rebuilds a binary on every run
// and each build is a digest of its own, so the directory would otherwise hold
// every build they ever made.
const stale = 24 * time.Hour

// inStore reports whether exe lies in a directory rta itself keeps: the
// managed store, the system root's, a download being checked, or the copies
// staged below.
//
// The download is one of them because an install starts it from there, to ask
// it what it declares. Copied first, as a plugin on $PATH is, it left that
// copy behind once the store had the plugin, and every install and upgrade
// held its size on disk twice. No confined process can write there any more
// than in the store, which is what the copy is for.
func inStore(exe string) bool {
	for _, store := range []string{ManagedStore(), SystemStore(), ManagedStaging(), ManagedRun()} {
		if Beneath(exe, store) {
			return true
		}
	}
	return false
}

// Beneath reports whether path lies below dir — below, so dir itself is not —
// in either spelling dir has: as it was named, and with every symlink in it
// resolved. An empty path or directory names nothing.
//
// **Both spellings, because the two sides of the question are not written by
// the same hand.** An artifact's path comes out of Identify with its symlinks
// resolved, since the sandbox needs the file itself, while a directory is
// whatever RTA_DATA_DIR, XDG_DATA_HOME or the home directory said, and on the
// machines people use /tmp and /var are links, as is the ~/.local a dotfiles
// manager keeps elsewhere. A prefix test on the spelling that was typed alone
// read a store reached through one as somewhere else: every plugin rta had
// installed was reported as found on $PATH, and `rta doctor` warned that the
// managed copy was shadowed, naming that very copy as the one that ran.
//
// Asked of every directory inStore names by the launch, and of the two stores
// by every screen that says where a plugin came from, so they cannot disagree
// about which artifact is which.
func Beneath(path, dir string) bool {
	if path == "" || dir == "" {
		return false
	}
	for _, form := range withTarget(dir) {
		if path != form && inside(path, form) {
			return true
		}
	}
	return false
}

// execPath is the file a launch of id runs: the artifact where it already
// sits in a directory rta keeps, and otherwise the private copy stage makes.
//
// A pure function of the identity, so the sandbox's own-directory rule and
// the process cache key — both computed before anything is launched — name
// the directory the process will actually run from.
func (id Identity) execPath() string {
	if inStore(id.Path) {
		return id.Path
	}
	return filepath.Join(ManagedRun(), id.Digest, filepath.Base(id.Path))
}

// stage makes the file execPath names, holding exactly the bytes the digest
// says, and returns it.
//
// **The digest is checked on the bytes that are then executed, not on a path
// that can change between the two.** Identify hashes a file and the launch
// ran it by name, and for a plugin found on $PATH — a directory the operator
// owns, and whatever else they run can write to — the name could be given
// other contents in between: the approval was for the bytes that were hashed
// and the process was whatever was there at exec. A plugin in rta's own store
// is out of that reach (the store is in the data directory, which a confined
// plugin may neither read nor write), so only the artifacts that are not are
// copied, and the copy is written from the descriptor the digest is computed
// over. What runs is a file in rta's private directory, mode 0700, that no
// process confined by rta can open for writing.
//
// An existing copy is reused only after being hashed again. What stays
// unclosed is a writer of rta's own data directory outside any confinement:
// the same user, who could equally edit the grants file.
func stage(id Identity) (string, error) {
	exe := id.execPath()
	if exe == id.Path {
		return exe, nil
	}
	defer sweepRun()
	// Before the look at the copy, and not after: a sweep that had judged the
	// copy old would remove it between this look and the exec.
	if err := holdCopy(filepath.Dir(exe)); err != nil {
		return "", fmt.Errorf("staging plugin %q: %w", id.Path, err)
	}
	// The hold ends with this rta. What the next sweep then judges the copy
	// by is when its directory was last touched, so a copy started again is
	// touched again.
	now := time.Now()
	_ = os.Chtimes(filepath.Dir(exe), now, now)
	if matches(exe, id.Digest) {
		return exe, nil
	}
	src, err := atomicfile.Open(id.Path)
	if err != nil {
		return "", fmt.Errorf("reading plugin %q: %w", id.Path, err)
	}
	defer func() { _ = src.Close() }()
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".stage-*")
	if err != nil {
		return "", fmt.Errorf("staging plugin %q: %w", id.Path, err)
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(tmp, h), src)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o700)
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != id.Digest {
		err = fmt.Errorf("the plugin at %s changed on disk after it was trusted (%s → %s); restart rta so it is re-read",
			id.Path, id.Short(), registry.ShortDigest(hex.EncodeToString(h.Sum(nil))))
	}
	if err == nil {
		err = os.Rename(tmp.Name(), exe)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		if matches(exe, id.Digest) {
			return exe, nil
		}
		return "", err
	}
	return exe, nil
}

// matches reports whether the file at path holds the digest.
func matches(path, digest string) bool {
	f, err := atomicfile.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return hex.EncodeToString(h.Sum(nil)) == digest
}

// sweepRun removes the copies nobody has started in a day and no rta is
// running a plugin from.
func sweepRun() {
	for _, dir := range untouched(ManagedRun()) {
		RemoveStale(dir)
	}
}

// Sweep removes what nothing will ask for again from the directories a launch
// and an install fill: the copies nobody has started in a day, and the
// downloads left by an install that was killed. For an install to call: a
// launch sweeps the copies when it makes one, which on a machine that no
// longer has a plugin on $PATH is never.
func Sweep() {
	sweepRun()
	for _, dir := range untouched(ManagedStaging()) {
		RemoveStale(dir)
	}
}

// StaleCopies names the copies Sweep would remove.
func StaleCopies() []string {
	var out []string
	for _, dir := range untouched(ManagedRun()) {
		if release, ok := claim(dir); ok {
			release()
			out = append(out, dir)
		}
	}
	return out
}

// RemoveStale removes dir, a directory Sweep or StaleCopies judged stale, and
// reports whether it did: one a launch has taken since is left as it is.
func RemoveStale(dir string) bool {
	release, ok := claim(dir)
	if !ok {
		return false
	}
	defer release()
	return os.RemoveAll(dir) == nil
}

// untouched is every directory in dir that nothing has touched in a day.
func untouched(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if info, err := e.Info(); err == nil && isStale(info) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func isStale(info os.FileInfo) bool { return time.Since(info.ModTime()) > stale }
