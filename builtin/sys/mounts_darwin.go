package sys

import (
	"context"

	"github.com/shirou/gopsutil/v4/disk"
	"golang.org/x/sys/unix"
)

// getfsstat is a var so a test can stand in for the kernel's mount table.
var getfsstat = unix.Getfsstat

// listMounts is the mount table as the kernel holds it, every mount whatever
// all says: macOS keeps no list of the filesystems that are storage.
//
// **MNT_NOWAIT is why this is not gopsutil's PartitionsWithContext**, which
// asks with MNT_WAIT: every mounted filesystem is then made to refresh its
// figures before the call returns, so the list of the mounts hung on the one
// share whose server was down, before any mount had been asked anything, and
// there was no telling which. The names and the types asked for here never go
// out of date, and the figures are asked for one mount at a time (mountReads).
//
// Of the flags of a mount, only that it is read-only is handed on, as the option
// Linux writes for it (neverFills).
func listMounts(context.Context, bool) ([]disk.PartitionStat, error) {
	n, err := getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil, err
	}
	table := make([]unix.Statfs_t, n)
	if n, err = getfsstat(table, unix.MNT_NOWAIT); err != nil {
		return nil, err
	}
	// Fewer than counted when a mount went away in between.
	parts := make([]disk.PartitionStat, 0, n)
	for i := range table[:n] {
		m := &table[i]
		var opts []string
		if m.Flags&unix.MNT_RDONLY != 0 {
			opts = []string{"ro"}
		}
		parts = append(parts, disk.PartitionStat{
			Device:     unix.ByteSliceToString(m.Mntfromname[:]),
			Mountpoint: unix.ByteSliceToString(m.Mntonname[:]),
			Fstype:     unix.ByteSliceToString(m.Fstypename[:]),
			Opts:       opts,
		})
	}
	return parts, nil
}
