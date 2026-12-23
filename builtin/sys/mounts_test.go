package sys

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// aServerWithANAS is a host with a root at 40% and a share mounted from another
// machine, the kind of mount whose figures come over a network.
func aServerWithANAS() ([]disk.PartitionStat, map[string]*disk.UsageStat) {
	return []disk.PartitionStat{
		{Device: "/dev/nvme0n1p2", Mountpoint: "/", Fstype: "ext4"},
		{Device: "nas:/export", Mountpoint: "/mnt/nas", Fstype: "nfs4"},
	}, map[string]*disk.UsageStat{
		"/":        statfsReading(500<<20, 200<<20, 300<<20),
		"/mnt/nas": statfsReading(4000<<20, 1000<<20, 3000<<20),
	}
}

// hungMounts is a mount table some of whose mounts have stopped answering: a read
// of one of them returns when answer is called for it, and not before,
// whatever becomes of its context, as statfs does.
type hungMounts struct {
	waiting atomic.Int32
	release map[string]chan struct{}
}

// answer lets every read of mount return with its figures, those under way and
// those to come.
func (s *hungMounts) answer(mount string) {
	close(s.release[mount])
	delete(s.release, mount)
}

// hang points the package's disk reads at a machine where the mounts named do
// not answer. Call it inside a synctest bubble, and call end before the
// bubble does, or the reads still waiting are what the bubble fails on.
func hang(t *testing.T, machine func() ([]disk.PartitionStat, map[string]*disk.UsageStat), names ...string) *hungMounts {
	t.Helper()
	readingDisks(t, machine)
	noReadsUnderWay(t)
	read := usage
	s := &hungMounts{release: map[string]chan struct{}{}}
	held := map[string]chan struct{}{}
	for _, m := range names {
		s.release[m] = make(chan struct{})
		held[m] = s.release[m]
	}
	usage = func(ctx context.Context, mount string) (*disk.UsageStat, error) {
		if until, ok := held[mount]; ok {
			s.waiting.Add(1)
			<-until
			s.waiting.Add(-1)
		}
		return read(ctx, mount)
	}
	return s
}

func (s *hungMounts) end() {
	for m := range s.release {
		s.answer(m)
	}
}

// noReadsUnderWay gives a test reads of its own, so that one it leaves waiting is
// never what another test is given to wait for.
func noReadsUnderWay(t *testing.T) {
	t.Helper()
	before := mounts
	mounts = newMountReads()
	t.Cleanup(func() { mounts = before })
}

// aShare points the package's disk reads at a root at 5% and a share whose nth
// read returns once answer does, n times 10% full or with the error it gives.
func aShare(t *testing.T, answer func(n int) error) {
	t.Helper()
	readingDisks(t, func() ([]disk.PartitionStat, map[string]*disk.UsageStat) {
		parts, _ := aServerWithANAS()
		return parts, map[string]*disk.UsageStat{"/": statfsReading(100, 5, 95)}
	})
	noReadsUnderWay(t)
	read := usage
	var asked atomic.Int32
	usage = func(ctx context.Context, mount string) (*disk.UsageStat, error) {
		if mount != "/mnt/nas" {
			return read(ctx, mount)
		}
		n := asked.Add(1)
		if err := answer(int(n)); err != nil {
			return nil, err
		}
		used := 10 * uint64(n)
		return statfsReading(100, used, 100-used), nil
	}
	// The read the last page began comes back before the bubble ends.
	t.Cleanup(func() { time.Sleep(2 * lateStands) })
}

// after is an answer that takes d every time.
func after(d time.Duration) func(int) error {
	return func(int) error {
		time.Sleep(d)
		return nil
	}
}

// refresh is one run of a page as the dashboard makes it: in a goroutine of its
// own, given up on when its time is over, whether or not it came back. A page
// somebody asked for is read with a context that has no such time.
func refresh[T any](t *testing.T, run func(context.Context) T) (got T, answered bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	done := make(chan T, 1)
	go func() { done <- run(ctx) }()
	select {
	case got = <-done:
		return got, true
	case <-ctx.Done():
		return got, false
	}
}

func diskTable(t *testing.T, values map[string]any) func(context.Context) view.Table {
	return func(ctx context.Context) view.Table {
		v, err := runDisk(ctx, plugin.NewRequest(values, false, false))
		if err != nil {
			t.Errorf("sys disk: %v", err)
			return view.Table{}
		}
		return v.(view.Table)
	}
}

// statfs takes no context: on a share whose server has gone it returns when the
// server does, and the goroutine that called it keeps a thread of the process
// until then. A dashboard asks again every few seconds, so each refresh left one
// more of them behind, for as long as the share was gone, and drew nothing.
func TestAMountThatDoesNotAnswerIsAskedOnceHoweverOftenThePageIsRead(t *testing.T) {
	for name, page := range map[string]func(t *testing.T) func(context.Context) bool{
		"overview": func(*testing.T) func(context.Context) bool {
			return func(ctx context.Context) bool { return fullestDisk(ctx).mount == "/" }
		},
		"disk": func(t *testing.T) func(context.Context) bool {
			read := diskTable(t, nil)
			return func(ctx context.Context) bool { return slices.Equal(mountsOf(read(ctx)), []string{"/"}) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gone := hang(t, aServerWithANAS, "/mnt/nas")
				defer gone.end()
				for i := range 5 {
					drawn, answered := refresh(t, page(t))
					if !answered {
						t.Errorf("refresh %d was held by the mount that does not answer", i+1)
					} else if !drawn {
						t.Errorf("refresh %d lost the root, which answers", i+1)
					}
					time.Sleep(5 * time.Second)
				}
				if n := gone.waiting.Load(); n != 1 {
					t.Errorf("%d reads of /mnt/nas are waiting after five refreshes, want the first alone", n)
				}
			})
		})
	}
}

// The page is drawn from the mounts that answer, and says which did not: a disk
// row that left it out would read as a host whose every disk is well.
func TestTheOverviewSaysWhichMountDidNotAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gone := hang(t, aServerWithANAS, "/mnt/nas")
		defer gone.end()
		fact, answered := refresh(t, fullestDisk)
		if !answered {
			t.Fatal("the overview was held by the mount that does not answer")
		}
		f := calm()
		f.disk = fact
		keys, rows := rowsOf(t, f)
		if len(keys) != 7 {
			t.Errorf("rows %v, want all seven", keys)
		}
		if want := "warn — /mnt/nas did not answer · 40% of / (200.0 of 500.0 GiB)"; rows["disk"] != want {
			t.Errorf("disk = %q, want %q", rows["disk"], want)
		}
		if want := "warn — /mnt/nas did not answer"; rows["status"] != want {
			t.Errorf("status = %q, want %q", rows["status"], want)
		}
		if got := f.numbers()["disk_percent"]; got != 40 {
			t.Errorf("disk_percent = %v, want the 40 of the mount that answered", got)
		}
	})
}

// A mount is a warning when it does not answer, and a full disk a failure: the
// failure is what the row leads with, and the mount is still named.
func TestAMountThatDoesNotAnswerDoesNotHideAFullDisk(t *testing.T) {
	f := calm()
	f.disk = diskFact{mount: "/", used: 470 * gib, total: 500 * gib, free: 30 * gib, percent: 94,
		lostMounts: lostMounts{silent: []string{"/mnt/nas"}}}
	_, rows := rowsOf(t, f)
	if want := "fail — 94% of /, 30.0 GiB free (470.0 of 500.0 GiB) · /mnt/nas did not answer"; rows["disk"] != want {
		t.Errorf("disk = %q, want %q", rows["disk"], want)
	}
	if want := "fail — 94% of /"; rows["status"] != want {
		t.Errorf("status = %q, want %q", rows["status"], want)
	}
	f.disk.percent, f.disk.silent = 85, []string{"/mnt/nas", "/mnt/media"}
	_, rows = rowsOf(t, f)
	if want := "warn — 2 mounts did not answer"; rows["status"] != want {
		t.Errorf("status = %q, want %q", rows["status"], want)
	}
}

// With no mount answering there is no figure to draw, and the reason is the
// silence and not a machine without filesystems.
func TestAHostWhoseOnlyMountDoesNotAnswerSaysSo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gone := hang(t, func() ([]disk.PartitionStat, map[string]*disk.UsageStat) {
			parts, readings := aServerWithANAS()
			return parts[:1], readings
		}, "/")
		defer gone.end()
		fact, _ := refresh(t, fullestDisk)
		f := calm()
		f.disk = fact
		_, rows := rowsOf(t, f)
		if want := "could not be read — / did not answer within 2s"; rows["disk"] != want {
			t.Errorf("disk = %q, want %q", rows["disk"], want)
		}
	})
}

// A mount whose device or server is gone can fail at once, or within the time a
// page waits, and not be silent at all. Nothing can be read from it either, so
// the overview says so: it said ok beside a stale share.
func TestTheOverviewSaysWhichMountIsGone(t *testing.T) {
	for _, tc := range []struct {
		name  string
		takes time.Duration
		err   error
	}{
		{"a stale handle", 0, syscall.ESTALE},
		{"a FUSE filesystem whose program ended", 0, syscall.ENOTCONN},
		{"a disk pulled out", 0, syscall.EIO},
		{"a server that is down, given up on by its mount", 3 * time.Second, syscall.ETIMEDOUT},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				aShare(t, func(int) error {
					time.Sleep(tc.takes)
					return tc.err
				})
				f := calm()
				f.disk = fullestDisk(context.Background())
				_, rows := rowsOf(t, f)
				if want := "warn — /mnt/nas cannot be read · 5% of / (5.0 of 100.0 KiB)"; rows["disk"] != want {
					t.Errorf("disk = %q, want %q", rows["disk"], want)
				}
				if want := "warn — /mnt/nas cannot be read"; rows["status"] != want {
					t.Errorf("status = %q, want %q", rows["status"], want)
				}
				tbl := diskTable(t, nil)(context.Background())
				if want := "/mnt/nas cannot be read (" + tc.err.Error() + ")"; len(tbl.Warnings) != 1 || tbl.Warnings[0].Hint != want {
					t.Errorf("warnings %+v, want one that says %q", tbl.Warnings, want)
				}
			})
		})
	}
}

// What the system does not let this account ask, and a mount that left between
// the listing and the question, say nothing of the disks: an account without
// privileges has such mounts for good, and a warning that never goes is one
// nobody reads.
func TestAMountThisAccountMayNotAskIsNoWarning(t *testing.T) {
	for _, err := range []error{syscall.EACCES, syscall.EPERM, syscall.ENOENT} {
		t.Run(err.Error(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				aShare(t, func(int) error { return err })
				f := calm()
				f.disk = fullestDisk(context.Background())
				_, rows := rowsOf(t, f)
				if want := "ok — 5% of / (5.0 of 100.0 KiB)"; rows["disk"] != want {
					t.Errorf("disk = %q, want %q", rows["disk"], want)
				}
				tbl := diskTable(t, nil)(context.Background())
				if want := "could not be statted: /mnt/nas"; len(tbl.Warnings) != 1 || tbl.Warnings[0].Hint != want {
					t.Errorf("warnings %+v, want one that says %q", tbl.Warnings, want)
				}
			})
		})
	}
}

// Said once for all of them, by what holds for each: a mount that is gone did
// answer, and one that is silent cannot be read either.
func TestMountsLostInTwoWaysAreCountedTogether(t *testing.T) {
	f := calm()
	f.disk = diskFact{mount: "/", used: 40 * gib, total: 100 * gib, percent: 40,
		lostMounts: lostMounts{silent: []string{"/mnt/nas"},
			gone: []mountAnswer{{part: disk.PartitionStat{Mountpoint: "/media/usb"}, err: syscall.EIO}}}}
	_, rows := rowsOf(t, f)
	if want := "warn — 2 mounts cannot be read"; rows["status"] != want {
		t.Errorf("status = %q, want %q", rows["status"], want)
	}
	if got := f.diskRow(true).headline; got != "mount cannot be read" {
		t.Errorf("the tile's headline = %q, want what holds for both", got)
	}
	f.disk.gone = nil
	if got := f.diskRow(true).headline; got != "mount did not answer" {
		t.Errorf("the tile's headline = %q, want the silence", got)
	}
}

// With nothing left to draw, the reason names each mount and what became of it.
func TestAHostWhoseEveryMountIsLostSaysHow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gone := hang(t, aServerWithANAS, "/")
		defer gone.end()
		read := usage
		usage = func(ctx context.Context, mount string) (*disk.UsageStat, error) {
			if mount == "/mnt/nas" {
				return nil, syscall.EIO
			}
			return read(ctx, mount)
		}
		fact, _ := refresh(t, fullestDisk)
		want := "/ did not answer within 2s; /mnt/nas cannot be read (" + syscall.EIO.Error() + ")"
		if fact.err == nil || fact.err.Error() != want {
			t.Errorf("fullest disk = %+v, want %q", fact, want)
		}
	})
}

// The table names the mounts that did not answer apart from the ones the system
// refused: the first is a server to look at and the second a permission.
func TestTheDiskTableNamesTheMountsThatDidNotAnswerApart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gone := hang(t, func() ([]disk.PartitionStat, map[string]*disk.UsageStat) {
			parts, readings := aServerWithANAS()
			return append(parts, disk.PartitionStat{Device: "/dev/sdb1", Mountpoint: "/media/usb", Fstype: "exfat"}), readings
		}, "/mnt/nas")
		defer gone.end()
		tbl, answered := refresh(t, diskTable(t, nil))
		if !answered {
			t.Fatal("the table was held by the mount that does not answer")
		}
		if len(tbl.Warnings) != 1 {
			t.Fatalf("warnings %+v, want one", tbl.Warnings)
		}
		w := tbl.Warnings[0]
		if !strings.HasPrefix(w.Message, "2 mount points could not be read") {
			t.Errorf("message %q does not count both", w.Message)
		}
		if want := "/mnt/nas did not answer within 2s; could not be statted: /media/usb"; w.Hint != want {
			t.Errorf("hint = %q, want %q", w.Hint, want)
		}
	})
}

// However many mounts are gone, a page waits for them together: a host with ten
// shares of one dead server would otherwise wait ten times over, past the time
// the page is given.
func TestThePageWaitsForItsMountsTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var shares []string
		for _, n := range strings.Split("abcdefghij", "") {
			shares = append(shares, "/mnt/"+n)
		}
		gone := hang(t, func() ([]disk.PartitionStat, map[string]*disk.UsageStat) {
			parts, readings := aServerWithANAS()
			for _, m := range shares {
				parts = append(parts, disk.PartitionStat{Device: "nas:" + m, Mountpoint: m, Fstype: "nfs4"})
			}
			return parts, readings
		}, shares...)
		defer gone.end()
		began := time.Now()
		if _, answered := refresh(t, fullestDisk); !answered || time.Since(began) != tilePatience {
			t.Errorf("a page with ten mounts gone took %s, want the %s one takes", time.Since(began), tilePatience)
		}
		// Known by now to be silent, so the next page has nothing to wait for.
		began = time.Now()
		if _, answered := refresh(t, fullestDisk); !answered || time.Since(began) != 0 {
			t.Errorf("the page after it took %s, want no wait for reads already overdue", time.Since(began))
		}
	})
}

// A mount that is only slow is read, and a page that asks while another page's
// read of it is under way is given that read's answer: a dashboard with both
// tiles asks twice within a moment, and neither may call a healthy disk silent.
func TestTwoPagesAtOnceShareTheReadOfASlowMount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		slow := hang(t, aServerWithANAS, "/mnt/nas")
		facts := make(chan diskFact, 2)
		for range 2 {
			go func() { facts <- fullestDisk(context.Background()) }()
			time.Sleep(tilePatience / 4)
		}
		if n := slow.waiting.Load(); n != 1 {
			t.Errorf("%d reads of /mnt/nas at once, want one", n)
		}
		slow.answer("/mnt/nas")
		for range 2 {
			if f := <-facts; f.err != nil || len(f.silent) != 0 || f.mount != "/" {
				t.Errorf("fullest disk = %+v, want / with every mount read", f)
			}
		}
	})
}

// A mount that comes back is read again: what was remembered of it is that a
// read is under way, and nothing of its silence.
func TestAMountThatAnswersAgainIsReadAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gone := hang(t, aServerWithANAS, "/mnt/nas")
		if f := fullestDisk(context.Background()); !slices.Equal(f.silent, []string{"/mnt/nas"}) {
			t.Fatalf("silent = %v, want /mnt/nas", f.silent)
		}
		gone.answer("/mnt/nas")
		synctest.Wait()
		if f := fullestDisk(context.Background()); len(f.silent) != 0 {
			t.Errorf("silent = %v once it answers again, want none", f.silent)
		}
		if got := mountsOf(diskTable(t, nil)(context.Background())); !slices.Equal(got, []string{"/", "/mnt/nas"}) {
			t.Errorf("sys disk lists %v, want both", got)
		}
	})
}

// A share over a slow link can take longer than a page waits every time it is
// asked, and every read of it still comes back. Its answer was thrown away with
// the page that had given up on it, so it was never once shown, and each page
// waited to say so.
func TestAMountSlowerThanAPageWaitsIsShownFromTheNextPageOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		aShare(t, after(tilePatience+time.Second))
		if f, _ := refresh(t, fullestDisk); !slices.Equal(f.silent, []string{"/mnt/nas"}) {
			t.Fatalf("silent = %v, want /mnt/nas before its first answer", f.silent)
		}
		for page := 2; page < 6; page++ {
			time.Sleep(10 * time.Second)
			began := time.Now()
			if f, _ := refresh(t, fullestDisk); len(f.silent) != 0 || f.percent != float64(10*(page-1)) {
				t.Errorf("page %d: %+v, want the answer to the page before it", page, f)
			}
			tbl, _ := refresh(t, diskTable(t, nil))
			if got := mountsOf(tbl); !slices.Equal(got, []string{"/", "/mnt/nas"}) {
				t.Errorf("page %d: sys disk lists %v with %+v, want both mounts", page, got, tbl.Warnings)
			}
			if waited := time.Since(began); waited != 0 {
				t.Errorf("page %d waited %s for a mount whose answer is here", page, waited)
			}
		}
	})
}

// A late answer is given for a mount that is slow. One that has gone since is
// silent whatever it said last.
func TestALateAnswerIsNotGivenForAMountThatHasGoneSince(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gone := make(chan struct{})
		defer close(gone)
		aShare(t, func(n int) error {
			if n > 1 {
				<-gone
			}
			time.Sleep(tilePatience + time.Second)
			return nil
		})
		refresh(t, fullestDisk)
		time.Sleep(lateStands)
		if f, _ := refresh(t, fullestDisk); len(f.silent) != 0 || f.percent != 10 {
			t.Errorf("%+v within %s of its last answer, want that answer", f, lateStands)
		}
		time.Sleep(tilePatience)
		if f, _ := refresh(t, fullestDisk); !slices.Equal(f.silent, []string{"/mnt/nas"}) {
			t.Errorf("silent = %v once its last answer is older than %s, want /mnt/nas", f.silent, lateStands)
		}
	})
}

// A share whose server has gone can be mounted so that each read of it gives up by
// itself in the end. That is no answer: kept like one, the failure stood for the
// share in every page to come, one that has it back included.
func TestAMountWhoseReadsFailLateIsSilentOnEveryPage(t *testing.T) {
	for _, fails := range []time.Duration{tilePatience + time.Second, 45 * time.Second, lateStands + 10*time.Second} {
		t.Run(fails.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				aShare(t, func(int) error {
					time.Sleep(fails)
					return syscall.ETIMEDOUT
				})
				for page := range 40 {
					if f, _ := refresh(t, fullestDisk); !slices.Equal(f.silent, []string{"/mnt/nas"}) {
						t.Fatalf("page %d: %+v, want /mnt/nas silent", page+1, f)
					}
					time.Sleep(5 * time.Second)
				}
			})
		})
	}
}

// And what it had said before it failed goes with the failure, however little
// time ago that was.
func TestAMountThatFailsLateIsNotGivenItsLastFigures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		aShare(t, func(n int) error {
			time.Sleep(tilePatience + time.Second)
			if n > 1 {
				return syscall.ETIMEDOUT
			}
			return nil
		})
		refresh(t, fullestDisk)
		time.Sleep(5 * time.Second)
		if f, _ := refresh(t, fullestDisk); len(f.silent) != 0 || f.percent != 10 {
			t.Fatalf("%+v after a late answer, want that answer", f)
		}
		time.Sleep(5 * time.Second)
		if f, _ := refresh(t, fullestDisk); !slices.Equal(f.silent, []string{"/mnt/nas"}) {
			t.Errorf("%+v once a read of it failed, want /mnt/nas silent", f)
		}
	})
}

// A run at a terminal is a process of its own, and an answer that comes after it
// ended is nobody's: held to a tile's wait, no run ever listed a share that
// needs longer.
func TestAPageSomebodyAskedForWaitsLongerThanATile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		aShare(t, after(tilePatience+time.Second))
		for run := range 2 {
			noReadsUnderWay(t)
			tbl := diskTable(t, nil)(context.Background())
			if got := mountsOf(tbl); !slices.Equal(got, []string{"/", "/mnt/nas"}) || len(tbl.Warnings) != 0 {
				t.Errorf("run %d of sys disk lists %v with %+v, want both mounts", run+1, got, tbl.Warnings)
			}
			noReadsUnderWay(t)
			if f := fullestDisk(context.Background()); len(f.silent) != 0 || f.mount != "/mnt/nas" {
				t.Errorf("run %d of the overview has %+v, want the share, which is the fullest", run+1, f)
			}
		}
	})
}

// It is not held by a mount that never answers all the same, and says how long
// it was that it waited.
func TestAPageSomebodyAskedForIsNotHeldByASilentMount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gone := hang(t, aServerWithANAS, "/", "/mnt/nas")
		defer gone.end()
		began := time.Now()
		f := fullestDisk(context.Background())
		if waited := time.Since(began); waited != askedPatience {
			t.Errorf("waited %s, want %s", waited, askedPatience)
		}
		if want := "/, /mnt/nas did not answer within 10s"; f.err == nil || f.err.Error() != want {
			t.Errorf("fullest disk = %+v, want %q", f, want)
		}
		tbl := diskTable(t, nil)(context.Background())
		if want := "/, /mnt/nas did not answer within 10s"; len(tbl.Warnings) != 1 || tbl.Warnings[0].Hint != want {
			t.Errorf("warnings %+v, want one that says %q", tbl.Warnings, want)
		}
	})
}

// Once a mount answers in time again every page shows its own moment's figures,
// and not those of the read the page before it began.
func TestAMountThatIsQuickAgainIsReadAnewByEveryPage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		aShare(t, func(n int) error {
			if n == 1 {
				time.Sleep(tilePatience + time.Second)
			}
			return nil
		})
		for page, want := range []float64{5, 10, 30, 40} {
			if f, _ := refresh(t, fullestDisk); f.percent != want {
				t.Errorf("page %d: %+v, want %v%%", page+1, f, want)
			}
			time.Sleep(10 * time.Second)
		}
	})
}

// A read under way is anybody's who asks while it lasts, so the page that began
// it giving up does not take the answer from the one that joined it.
func TestGivingUpOnASlowMountDoesNotCostTheOtherPageItsAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		readingDisks(t, aServerWithANAS)
		noReadsUnderWay(t)
		read := usage
		usage = func(ctx context.Context, mount string) (*disk.UsageStat, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(tilePatience / 2):
				return read(ctx, mount)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), tilePatience/4)
		defer cancel()
		go fullestDisk(ctx)
		synctest.Wait()
		tbl := diskTable(t, nil)(context.Background())
		if got := mountsOf(tbl); !slices.Equal(got, []string{"/", "/mnt/nas"}) {
			t.Errorf("sys disk lists %v with %+v, want both mounts", got, tbl.Warnings)
		}
	})
}

// Nothing is kept of a read that returned: the figures of the next page are the
// ones of its own moment.
func TestEveryPageReadsTheMountsThatAnswerAnew(t *testing.T) {
	parts, readings := aServerWithANAS()
	readingDisks(t, func() ([]disk.PartitionStat, map[string]*disk.UsageStat) { return parts, readings })
	noReadsUnderWay(t)
	if f := fullestDisk(context.Background()); f.percent != 40 {
		t.Fatalf("fullest disk = %+v, want the root at 40%%", f)
	}
	readings["/"] = statfsReading(500<<20, 450<<20, 50<<20)
	if f := fullestDisk(context.Background()); f.percent != 90 {
		t.Errorf("fullest disk = %+v once the root filled up, want it at 90%%", f)
	}
}

// A machine that was suspended finds the answer and the end of the wait there
// together, and the answer is what counts.
func TestAnAnswerThatIsHereIsNotASilence(t *testing.T) {
	m := &mountRead{since: time.Now().Add(-time.Hour), done: make(chan struct{}), stat: statfsReading(100, 40, 60)}
	close(m.done)
	for range 200 {
		if stat, err := m.wait(context.Background()); err != nil || stat != m.stat {
			t.Fatalf("a read that returned was given as %v, %v", stat, err)
		}
	}
}

// A share taken off its mount point while a read of it hangs leaves the read
// hanging. What is mounted there next is another filesystem, and is asked.
func TestWhatIsMountedInPlaceOfASilentMountIsAsked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gone := hang(t, aServerWithANAS, "/mnt/nas")
		defer gone.end()
		fullestDisk(context.Background())
		readingDisks(t, func() ([]disk.PartitionStat, map[string]*disk.UsageStat) {
			parts, readings := aServerWithANAS()
			parts[1].Device, parts[1].Fstype = "/dev/sdb1", "xfs"
			return parts, readings
		})
		if f := fullestDisk(context.Background()); len(f.silent) != 0 {
			t.Errorf("silent = %v, want the disk mounted in its place read", f.silent)
		}
	})
}

// A caller that gives up is told so at once, and what it did not wait for is
// not called silent.
func TestAPageGivenUpOnDoesNotWaitForItsMounts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gone := hang(t, aServerWithANAS, "/mnt/nas")
		defer gone.end()
		ctx, cancel := context.WithTimeout(context.Background(), tilePatience/2)
		defer cancel()
		began := time.Now()
		if f := fullestDisk(ctx); !errors.Is(f.err, context.DeadlineExceeded) {
			t.Errorf("fullest disk = %+v, want the deadline", f)
		}
		if _, err := runDisk(ctx, plugin.NewRequest(nil, false, false)); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("sys disk = %v, want the deadline", err)
		}
		if waited := time.Since(began); waited != tilePatience/2 {
			t.Errorf("waited %s, want no longer than the caller", waited)
		}
	})
}

// A tile has room for a few words and says these; which mount it is, is the
// page's to say.
func TestTheTileOfAHostWithASilentMountSaysSoInAFewWords(t *testing.T) {
	f := calm()
	f.disk.silent = []string{"/mnt/nas"}
	kv, _ := f.page(true)
	if got, want := kv.Pairs[0].Value, "warn — mount did not answer"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	if got, want := kv.Pairs[1].Value, "warn — 40% of 500.0 GiB"; got != want {
		t.Errorf("disk = %q, want %q", got, want)
	}
	var out bytes.Buffer
	if err := cli.Render(&out, kv, cli.Options{Format: cli.Pretty, NoColor: true, Width: 35}); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(out.String(), "\n"); lines != len(kv.Pairs) {
		t.Errorf("%d rows drew %d lines in a 35-cell tile:\n%s", len(kv.Pairs), lines, out.String())
	}
	f.disk.percent, f.disk.free = 94, 30*gib
	if kv, _ = f.page(true); kv.Pairs[0].Value != "fail — disk / 94%" || kv.Pairs[1].Value != "fail — / 94%, 30.0 GiB free" {
		t.Errorf("a full disk beside it reads %q and %q", kv.Pairs[0].Value, kv.Pairs[1].Value)
	}
}

// An autofs mount point is a place where something is mounted when it is first
// asked for, and asking its size is asking: on Linux a listing of every
// filesystem would mount each of them, and wait for each server.
func TestListingEveryDiskDoesNotMountWhatIsMountedOnUse(t *testing.T) {
	readingDisks(t, func() ([]disk.PartitionStat, map[string]*disk.UsageStat) {
		parts, readings := aServerWithANAS()
		return append(parts, disk.PartitionStat{Device: "systemd-1", Mountpoint: "/mnt/films", Fstype: "autofs"}), readings
	})
	read := usage
	var asked []string
	usage = func(ctx context.Context, mount string) (*disk.UsageStat, error) {
		if mount == "/mnt/films" {
			asked = append(asked, mount)
		}
		return read(ctx, mount)
	}
	tbl := diskTable(t, map[string]any{"all": true})(context.Background())
	if len(asked) != 0 {
		t.Errorf("asked %v for its size, which mounts it", asked)
	}
	if len(tbl.Warnings) != 0 {
		t.Errorf("warnings %+v, want none for a mount point nothing is mounted on", tbl.Warnings)
	}
}
