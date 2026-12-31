package pluginhost

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// rtaEnds lets go of the copy in dir as the end of the rta that started a
// plugin from it does.
func rtaEnds(t *testing.T, dir string) {
	t.Helper()
	heldMu.Lock()
	defer heldMu.Unlock()
	f := held[dir]
	if f == nil {
		t.Fatalf("nothing holds %s", dir)
	}
	_ = f.Close()
	delete(held, dir)
}

// daysPass makes dir as old as one last touched two days ago.
func daysPass(t *testing.T, dir string) {
	t.Helper()
	then := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(dir, then, then); err != nil {
		t.Fatal(err)
	}
}

func stagedDir(t *testing.T) (Identity, string) {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	id, _ := pathPlugin(t)
	exe, err := stage(id)
	if err != nil {
		t.Fatal(err)
	}
	return id, filepath.Dir(exe)
}

// A plugin runs for as long as the rta that started it, days for an MCP
// server, and its copy is as old as its last start all that time. No sweep
// takes it while the rta runs, and the next one does once it has ended.
func TestTheCopyARunningRtaStartedIsNotSwept(t *testing.T) {
	_, dir := stagedDir(t)
	daysPass(t, dir)
	if got := StaleCopies(); len(got) != 0 {
		t.Errorf("StaleCopies() = %v, want none: the copy is in use", got)
	}
	Sweep()
	if RemoveStale(dir) {
		t.Error("RemoveStale took a copy that is in use")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("a copy in use was swept: %v", err)
	}

	rtaEnds(t, dir)
	if got := StaleCopies(); len(got) != 1 || got[0] != dir {
		t.Errorf("StaleCopies() = %v, want %s alone", got, dir)
	}
	Sweep()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("a copy nobody uses was kept: %v", err)
	}
}

// A sweep judges every copy before it removes the first, and one that is
// started in between, even by an rta that has ended by then, is not stale any
// more.
func TestACopyStartedSinceItWasJudgedIsNotRemoved(t *testing.T) {
	id, dir := stagedDir(t)
	rtaEnds(t, dir)
	daysPass(t, dir)
	judged := untouched(ManagedRun())
	if len(judged) != 1 {
		t.Fatalf("untouched = %v, want the one copy", judged)
	}
	if _, err := stage(id); err != nil {
		t.Fatal(err)
	}
	rtaEnds(t, dir)
	if RemoveStale(judged[0]) {
		t.Error("a copy that was started since it was judged was removed")
	}
}

// Another sweep and another launch can both come in between a sweep's look at a
// directory and its claim on it. What it claimed then is gone, and what has the
// name is a copy made a moment ago.
func TestACopyMadeAgainSinceItWasOpenedIsNotRemoved(t *testing.T) {
	_, dir := stagedDir(t)
	rtaEnds(t, dir)
	daysPass(t, dir)
	turn := flock
	t.Cleanup(func() { flock = turn })
	flock = func(fd, how int) error {
		if err := os.Rename(dir, dir+".gone"); err != nil {
			t.Error(err)
		}
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Error(err)
		}
		return turn(fd, how)
	}
	if RemoveStale(dir) {
		t.Error("the copy that took the name was removed for the one that had it")
	}
}

// A launch that waited for a sweep to be done with the copy finds it gone, and
// makes it again rather than running from a name that is no longer there.
func TestALaunchThatWaitedForASweepMakesTheCopyAgain(t *testing.T) {
	id, dir := stagedDir(t)
	rtaEnds(t, dir)
	turn := flock
	t.Cleanup(func() { flock = turn })
	swept := false
	flock = func(fd, how int) error {
		if how&syscall.LOCK_SH != 0 && !swept {
			swept = true
			if err := os.RemoveAll(dir); err != nil {
				t.Error(err)
			}
		}
		return turn(fd, how)
	}
	exe, err := stage(id)
	if err != nil {
		t.Fatal(err)
	}
	if !swept || !matches(exe, id.Digest) {
		t.Fatalf("the launch would run %s, which is not the plugin", exe)
	}
	daysPass(t, dir)
	if got := StaleCopies(); len(got) != 0 {
		t.Errorf("StaleCopies() = %v: what is held is the directory that went", got)
	}
}

// Somebody who empties the directory by hand while rta runs gets the copy made
// again at the next start, and held again.
func TestACopyRemovedByHandIsMadeAndHeldAgain(t *testing.T) {
	id, dir := stagedDir(t)
	if err := os.RemoveAll(ManagedRun()); err != nil {
		t.Fatal(err)
	}
	exe, err := stage(id)
	if err != nil {
		t.Fatal(err)
	}
	if !matches(exe, id.Digest) {
		t.Fatal("the copy was not made again")
	}
	daysPass(t, dir)
	if got := StaleCopies(); len(got) != 0 {
		t.Errorf("StaleCopies() = %v, want none: the copy is in use", got)
	}
}

// On a filesystem without flock(2) a plugin starts all the same, and old copies
// are swept by their age.
func TestCopiesAreMadeAndSweptWhereTheFilesystemHasNoFlock(t *testing.T) {
	turn := flock
	t.Cleanup(func() { flock = turn })
	flock = func(int, int) error { return syscall.ENOTSUP }
	_, dir := stagedDir(t)
	Sweep()
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("a copy made today was swept: %v", err)
	}
	daysPass(t, dir)
	Sweep()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("an old copy was kept: %v", err)
	}
}

// locked takes dir for itself, as a process that a plugin left behind can.
func locked(t *testing.T, dir string) (release func()) {
	t.Helper()
	f, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	return func() { _ = f.Close() }
}

// A plugin can lock the directory it runs from, and only its own launches are
// refused for it: they come back, and those of other plugins do not wait.
func TestACopyThatIsKeptLockedIsRefusedAndHangsNobody(t *testing.T) {
	id, dir := stagedDir(t)
	rtaEnds(t, dir)
	release := locked(t, dir)
	defer release()

	refused := make(chan error, 1)
	go func() {
		_, err := stage(id)
		refused <- err
	}()
	other := filepath.Join(ManagedRun(), "other")
	start := time.Now()
	for range 10 {
		if err := holdCopy(other); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if took := time.Since(start); took > holdWait/2 {
		t.Errorf("another plugin's launch took %s beside it", took)
	}
	select {
	case err := <-refused:
		if err == nil {
			t.Error("a copy that somebody else has locked was started")
		}
	case <-time.After(20 * holdWait):
		t.Fatal("the launch never came back")
	}

	release()
	if _, err := stage(id); err != nil {
		t.Errorf("once it is let go of: %v", err)
	}
	rtaEnds(t, dir)
	rtaEnds(t, other)
}

// A sweep that is at it when a launch comes is waited for.
func TestALaunchWaitsForTheSweepThatIsRemovingItsCopy(t *testing.T) {
	id, dir := stagedDir(t)
	rtaEnds(t, dir)
	release := locked(t, dir)
	time.AfterFunc(50*time.Millisecond, release)
	if _, err := stage(id); err != nil {
		t.Errorf("a launch did not wait 50 ms: %v", err)
	}
	rtaEnds(t, dir)
}

func storedBuild(t *testing.T) (Identity, string) {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	dir := filepath.Join(ManagedStore(), "hello", "digest")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return Identity{Path: filepath.Join(dir, "rta-plugin-hello"), Digest: "digest"}, dir
}

// free reports whether a removal by another rta may take dir, and lets go of it.
func free(dir string) bool {
	release, ok := take(dir)
	release()
	return ok
}

func opened(t *testing.T, id Identity) {
	t.Helper()
	if err := holdStored(id); err != nil {
		t.Fatal(err)
	}
}

// A stored build is held from the moment it is opened until the rta that opened
// it ends, however often it is opened.
func TestAStoredBuildIsHeldUntilTheRtaThatOpenedItEnds(t *testing.T) {
	id, dir := storedBuild(t)
	if !free(dir) {
		t.Fatal("a build nobody has opened is not free")
	}
	opened(t, id)
	opened(t, id)
	if free(dir) {
		t.Error("a build that is open was free to take")
	}
	rtaEnds(t, dir)
	if !free(dir) {
		t.Error("a build is still held after the rta that opened it ended")
	}
}

// A build taken out and placed again under a name this rta held is held anew: the
// hold it had was on the directory that is gone.
func TestABuildPlacedAgainIsHeldAgain(t *testing.T) {
	id, dir := storedBuild(t)
	opened(t, id)
	if err := os.Rename(dir, dir+".gone"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if !free(dir) {
		t.Fatal("the new directory is held by nothing yet")
	}
	opened(t, id)
	if free(dir) {
		t.Error("the build placed again is not held")
	}
	rtaEnds(t, dir)
}

// Only the operator's own store is cleared, so only a build of it is held: a
// plugin on $PATH lies in a directory that is not rta's to lock.
func TestAPluginOutsideTheStoreIsNotHeld(t *testing.T) {
	storedBuild(t)
	dir := t.TempDir()
	opened(t, Identity{Path: filepath.Join(dir, "rta-plugin-hello")})
	if !free(dir) {
		t.Error("a directory on $PATH was locked")
	}
}

// A build that is gone is nobody's, and is refused where it is opened: what it
// declares may still be in the cache.
func TestABuildThatIsGoneIsFreeAndIsNotOpened(t *testing.T) {
	id, dir := storedBuild(t)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := holdStored(id); err == nil || held[dir] != nil {
		t.Errorf("opened, with %v", err)
	}
	if !free(dir) {
		t.Error("a directory that is not there was held")
	}
}

// What cannot be looked at may be anybody's, and is not taken.
func TestABuildThatCannotBeLookedAtIsNotFree(t *testing.T) {
	_, dir := storedBuild(t)
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, dir); err != nil {
		t.Fatal(err)
	}
	if free(dir) {
		t.Error("a directory that cannot be opened was free to take")
	}
}

// A plugin that locks the store's directory it runs from is refused, and the rta
// that opens it comes back.
func TestABuildThatIsKeptLockedIsRefused(t *testing.T) {
	id, dir := storedBuild(t)
	release := locked(t, dir)
	refused := make(chan error, 1)
	go func() { refused <- holdStored(id) }()
	select {
	case err := <-refused:
		if err == nil {
			t.Error("a build that somebody else has locked was opened")
		}
	case <-time.After(20 * holdWait):
		t.Fatal("opening it never came back")
	}
	release()
	opened(t, id)
	rtaEnds(t, dir)
}

// On a filesystem without flock(2) no other rta sees a hold, which is what a
// server's record is to say, and this one still knows what it has open itself.
func TestWithoutFlockAHoldIsKnownToItsOwnRtaAlone(t *testing.T) {
	id, dir := storedBuild(t)
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	id.Path = filepath.Join(real, "rta-plugin-hello")
	if !Holds() {
		t.Error("an rta that has opened nothing says it cannot hold")
	}
	opened(t, id)
	if !Holds() {
		t.Error("a hold that others see is said not to be")
	}
	rtaEnds(t, real)

	turn := flock
	t.Cleanup(func() { flock = turn })
	flock = func(int, int) error { return syscall.ENOTSUP }
	opened(t, id)
	if Holds() {
		t.Error("a hold that nobody can see is said to be one")
	}
	if _, ok := ClaimStored(dir); ok {
		t.Error("a build this rta has open was free for it to remove")
	}
	rtaEnds(t, real)
}
