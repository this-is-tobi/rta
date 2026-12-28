package sys

import (
	"context"
	"slices"
	"testing"

	"github.com/shirou/gopsutil/v4/disk"
	"golang.org/x/sys/unix"
)

// getfsstat asked to wait has every mounted filesystem refresh its figures
// before it returns, so the list of the mounts itself hung on the one that did
// not answer, before any was asked for its size. What it says of a mount beside its
// names is whether it can be written to.
func TestTheMountsAreListedWithoutAskingThem(t *testing.T) {
	table := []unix.Statfs_t{
		mounted("/dev/disk3s1s1", "/", "apfs"),
		mounted("//guest@nas/films", "/Volumes/films", "smbfs"),
	}
	table[0].Flags = unix.MNT_RDONLY | unix.MNT_LOCAL | unix.MNT_JOURNALED
	table[1].Flags = unix.MNT_NOSUID | unix.MNT_NODEV
	old := getfsstat
	t.Cleanup(func() { getfsstat = old })
	getfsstat = func(buf []unix.Statfs_t, flags int) (int, error) {
		if flags != unix.MNT_NOWAIT {
			t.Errorf("the mounts were listed with flags %#x, which waits for every one of them", flags)
		}
		if buf == nil {
			return len(table), nil
		}
		return copy(buf, table), nil
	}
	got, err := listMounts(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	want := []disk.PartitionStat{
		{Device: "/dev/disk3s1s1", Mountpoint: "/", Fstype: "apfs", Opts: []string{"ro"}},
		{Device: "//guest@nas/films", Mountpoint: "/Volumes/films", Fstype: "smbfs"},
	}
	if !slices.EqualFunc(got, want, func(a, b disk.PartitionStat) bool {
		return a.Device == b.Device && a.Mountpoint == b.Mountpoint && a.Fstype == b.Fstype &&
			slices.Equal(a.Opts, b.Opts)
	}) {
		t.Errorf("mounts = %+v, want %+v", got, want)
	}
}

// A mount that went away between the count and the listing leaves entries of
// the buffer unfilled, and none of them is a mount.
func TestAMountGoneBetweenTheCountAndTheListIsNotListed(t *testing.T) {
	old := getfsstat
	t.Cleanup(func() { getfsstat = old })
	getfsstat = func(buf []unix.Statfs_t, _ int) (int, error) {
		if buf == nil {
			return 2, nil
		}
		return copy(buf, []unix.Statfs_t{mounted("/dev/disk3s1s1", "/", "apfs")}), nil
	}
	got, err := listMounts(context.Background(), false)
	if err != nil || len(got) != 1 {
		t.Errorf("mounts = %+v, %v, want the root alone", got, err)
	}
}

func mounted(device, on, fstype string) unix.Statfs_t {
	var s unix.Statfs_t
	copy(s.Mntfromname[:], device)
	copy(s.Mntonname[:], on)
	copy(s.Fstypename[:], fstype)
	return s
}
