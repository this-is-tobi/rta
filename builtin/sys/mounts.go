package sys

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
)

// partitions and usage are how sys reads the mount table and a filesystem's
// figures, vars so a test can hand it the table of a platform it is not
// running on, and the readings that go with it.
var (
	partitions = listMounts
	usage      = disk.UsageWithContext
)

// mounts is every read of a filesystem's figures this process has under way.
// One for the process rather than one per page: the overview and the disk table
// are two tiles of one dashboard, and what they must not both do is ask the
// same mount.
var mounts = newMountReads()

// tilePatience is how long a page drawn on a clock waits for the mounts it
// asked. A filesystem that is there answers from memory, so this is the time a
// far server is given to answer over a network, and it is short because the rest
// of the page is waiting with it: the page has its own deadline, and a page
// drawn past it is not drawn at all.
const tilePatience = 2 * time.Second

// askedPatience is how long a page somebody asked for waits. Longer, because it
// can be the only chance a slow share has: a run at a terminal is a process that
// ends with its page, so an answer that comes later is nobody's. Not for as long
// as it takes, because the mounts that do answer are waiting with it.
const askedPatience = 10 * time.Second

// patience is how long the page that ctx is the context of waits for its mounts.
// One redrawn on a clock, a tile or a refresh, is the one that has a deadline: a
// run somebody asked for has none, on any surface.
func patience(ctx context.Context) time.Duration {
	if _, clocked := ctx.Deadline(); clocked {
		return tilePatience
	}
	return askedPatience
}

// lateStands is how long an answer slower than a tile waits is given for its
// mount: long enough to reach the next page of a dashboard, and of somebody who
// asks again on being told of the silence, and short enough that a disk that
// filled up since is not called fine for long.
const lateStands = time.Minute

// noAnswer is what a mount said within the time a page had for it: nothing.
type noAnswer struct{ within time.Duration }

func (e noAnswer) Error() string { return fmt.Sprintf("did not answer within %s", e.within) }

// mountReads asks filesystems for their figures without being held by one that
// does not answer, and never asks a mount again while it is still being asked.
//
// **statfs cannot be called off.** It takes no context, whatever the name of
// the function around it says, and on a mount whose other end has gone — a
// share whose server is down, a FUSE filesystem whose program is stopped — it
// returns when that end does, which may be never. The goroutine that called it
// keeps a thread of this process until then, and nothing this process does
// gives it back. So a read that hangs is made to cost one thread and no more:
// it stays here as the read of its mount, whoever asks next is given that one
// to wait for, and a read already overdue is reported at once. It leaves when
// it returns, so a mount that answers again is read again.
//
// **A mount that answers late is slow and not silent.** Over a slow link every
// read can take longer than a tile waits, and thrown away because the page had
// gone, none of the answers was ever shown: a share that answers each time it
// is asked was reported as not answering for good. So figures that came late are
// what the mount says from then on, without a wait, while it is asked again.
// They go when the next read returns, or after lateStands, so that those of a
// mount that has since gone do not hide that it has.
//
// **A read that failed late is not an answer.** A share whose server has gone
// can be mounted so that every read of it gives up by itself in the end, and
// that says no more than the silence before it did. It is not kept: the next
// page asks again, and is told of a mount that does not answer.
type mountReads struct {
	mu    sync.Mutex
	asked map[mountID]*mountRead
	late  map[mountID]*mountRead
}

// mountID tells one mount from another. The device and the type as well as the
// place: a share unmounted under a read of it leaves the read waiting, and the
// disk mounted there next is not the one that is silent.
type mountID struct{ device, mountpoint, fstype string }

// mountRead is one statfs call. stat and err are set before done is closed and
// not read before.
type mountRead struct {
	since time.Time
	done  chan struct{}
	stat  *disk.UsageStat
	err   error
}

func newMountReads() *mountReads {
	return &mountReads{asked: map[mountID]*mountRead{}, late: map[mountID]*mountRead{}}
}

// ask returns what each mount of parts said, in their order. All are asked
// before any is waited for, so a page with ten silent mounts waits as long as a
// page with one.
func (r *mountReads) ask(ctx context.Context, parts []disk.PartitionStat) []mountAnswer {
	reads := make([]*mountRead, len(parts))
	for i, p := range parts {
		reads[i] = r.read(ctx, p)
	}
	answers := make([]mountAnswer, len(parts))
	for i, p := range parts {
		answers[i].part = p
		answers[i].stat, answers[i].err = reads[i].wait(ctx)
	}
	return answers
}

// mountAnswer is one mount and its figures, or why there are none: noAnswer, the
// caller's own context ending, or what the system said.
type mountAnswer struct {
	part disk.PartitionStat
	stat *disk.UsageStat
	err  error
}

// read is what a page is given to wait for: the read of p under way, begun now
// when there is none, or the last one when its figures came late.
func (r *mountReads) read(ctx context.Context, p disk.PartitionStat) *mountRead {
	id := mountID{device: p.Device, mountpoint: p.Mountpoint, fstype: p.Fstype}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.asked[id] == nil {
		r.asked[id] = r.begin(ctx, id)
	}
	if late := r.late[id]; late != nil {
		return late
	}
	return r.asked[id]
}

// begin asks the mount id for its figures.
//
// Its context is not the caller's: the read is anybody's who asks while it
// lasts, and the first to ask giving up is no reason for the second to get
// nothing.
func (r *mountReads) begin(ctx context.Context, id mountID) *mountRead {
	m := &mountRead{since: time.Now(), done: make(chan struct{})}
	statfs, ctx := usage, context.WithoutCancel(ctx)
	go func() {
		m.stat, m.err = statfs(ctx, id.mountpoint)
		r.returned(id, m)
	}()
	return m
}

// returned takes in the answer of a read of id: its waiters have it, and when it
// is figures that came late, so do the pages to come (mountReads).
func (r *mountReads) returned(id mountID, m *mountRead) {
	r.mu.Lock()
	defer r.mu.Unlock()
	close(m.done)
	delete(r.asked, id)
	delete(r.late, id)
	if m.err != nil || time.Since(m.since) < tilePatience {
		return
	}
	r.late[id] = m
	time.AfterFunc(lateStands, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.late[id] == m {
			delete(r.late, id)
		}
	})
}

// wait returns the read's answer once it has one, or noAnswer when it has been
// under way for as long as the caller has patience: since it began and not since
// this caller asked, so a mount already known to be silent costs the next page
// nothing.
func (m *mountRead) wait(ctx context.Context) (*disk.UsageStat, error) {
	within := patience(ctx)
	overdue := time.NewTimer(within - time.Since(m.since))
	defer overdue.Stop()
	select {
	case <-m.done:
		return m.stat, m.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-overdue.C:
	}
	// Both can be ready at once, on a machine that was suspended or had no time
	// for this process, and an answer that is here is not a silence.
	select {
	case <-m.done:
		return m.stat, m.err
	default:
		return nil, noAnswer{within}
	}
}

// silent reports whether a is a mount that did not answer, as opposed to one
// the system refused to read or one the caller stopped waiting for.
func (a mountAnswer) silent() bool { return errors.As(a.err, new(noAnswer)) }

// goneErrors is what statfs says of a mount whose device or server is no longer
// there, once it does say something: a stale handle, a pulled-out disk, a FUSE
// filesystem whose program ended, a share whose client gave up on its server.
//
// The ones that mean it, and not every error but a refusal of permission: a
// filesystem that does not know the question or has no room for its answer says
// so each time it is asked, and what is wrong with it is nothing somebody can
// go and look at.
var goneErrors = []error{
	syscall.EIO, syscall.ENXIO, syscall.ENODEV, syscall.ESTALE, syscall.ENOTCONN,
	syscall.ETIMEDOUT, syscall.ECONNREFUSED, syscall.ECONNRESET, syscall.ECONNABORTED,
	syscall.EHOSTDOWN, syscall.EHOSTUNREACH, syscall.ENETDOWN, syscall.ENETUNREACH,
}

// gone reports whether a is a mount whose device or server is no longer there.
func (a mountAnswer) gone() bool {
	return slices.ContainsFunc(goneErrors, func(gone error) bool { return errors.Is(a.err, gone) })
}

// lostMounts is the mounts nothing can be read from: the silent ones, and the
// ones that are gone, each with what the system said of it. Not the ones this
// account may not ask, which are as they always were.
type lostMounts struct {
	silent []string
	gone   []mountAnswer
}

// add takes in a when it is one of them, and reports whether it was.
func (l *lostMounts) add(a mountAnswer) bool {
	switch {
	case a.silent():
		l.silent = append(l.silent, a.part.Mountpoint)
	case a.gone():
		l.gone = append(l.gone, a)
	default:
		return false
	}
	return true
}

func (l lostMounts) count() int { return len(l.silent) + len(l.gone) }

// how is what became of all of them. A mount that is gone did answer, so the
// silence is said only when it is true of each.
func (l lostMounts) how() string {
	if len(l.gone) > 0 {
		return "cannot be read"
	}
	return "did not answer"
}

// said names them in the few words a line has: the mount when it is one, and how
// many when they are more, which sys.disk lists.
func (l lostMounts) said() string {
	if l.count() > 1 {
		return fmt.Sprintf("%d mounts %s", l.count(), l.how())
	}
	if len(l.gone) > 0 {
		return l.gone[0].part.Mountpoint + " " + l.how()
	}
	return strings.Join(l.silent, "") + " " + l.how()
}

// reason is what became of each of them, in place of figures there are none of.
func (l lostMounts) reason(within time.Duration) error {
	var each []string
	if len(l.silent) > 0 {
		each = append(each, strings.Join(l.silent, ", ")+" "+noAnswer{within}.Error())
	}
	for _, a := range l.gone {
		each = append(each, fmt.Sprintf("%s cannot be read (%v)", a.part.Mountpoint, a.err))
	}
	return errors.New(strings.Join(each, "; "))
}

// inodeShare is how much of its inodes a filesystem of type fstype has used, in
// percent, and false for one that has no number of them to run out of.
//
// **A disk can be full with half of its bytes free.** ext4 and its like make their
// inodes when they are formatted, one for each file there will ever be, and a
// queue of small mails or a cache of small images uses them up first. Every new
// file then fails with "no space left on device", on a disk whose bytes read as
// fine.
//
// Not every count is of such a table. A Mac's own filesystems have none: macOS
// makes APFS's from the space that is left, so its share is the bytes' said again,
// and of an exFAT drive it says that it has one, used, which is 100% for good on
// every USB stick. Only the count an NFS server sends is one there. On Linux a
// filesystem that keeps no such table says zero, or that more are free than there
// are.
func inodeShare(fstype string, u *disk.UsageStat) (percent float64, counted bool) {
	if kernel == "darwin" && fstype != "nfs" || u.InodesTotal == 0 || u.InodesFree > u.InodesTotal {
		return 0, false
	}
	return u.InodesUsedPercent, true
}

// neverFills reports whether nothing can be written to p, with what its status says of
// that, and false for a filesystem that fills up as it is used.
//
// **Its share says nothing of running out of space.** An image is made the size of
// what is in it, so a mounted ISO, a DMG or a snap is full from the day it is
// mounted and for good, and graded by that it was a failure nobody could put right.
// devfs, which only a listing of everything shows, is full in the same way and
// holds nothing, which its status leaves unsaid. A filesystem of memory is none of these: it does fill up.
//
// Read off the mount table, which is in hand, and never asked of the mount: that is
// the question a dead share does not answer (mountReads). On Linux gopsutil says
// "ro" where the mount or the filesystem under it is, so one the kernel made
// read-only after an error is among them. Nothing can be written to it either, and
// the table does not say which of the two it was.
func neverFills(p disk.PartitionStat) (said string, never bool) {
	switch {
	case p.Fstype == "devfs":
		return "", true
	case slices.Contains(p.Opts, "ro"):
		return "read-only", true
	}
	return "", false
}

// mountedOnUse reports whether p is an autofs mount point: a place where a
// filesystem is mounted when somebody first asks for it.
//
// Never asked for its figures, even by a listing of everything, because on Linux
// asking for them is that first use: statfs follows an automount, so reading a
// table mounted every share on it and waited for each server. No row is lost.
// With nothing mounted the point has no size, which no listing shows, and with a
// filesystem mounted the figures are that filesystem's, which has a row.
func mountedOnUse(p disk.PartitionStat) bool { return p.Fstype == "autofs" }
