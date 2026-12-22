package sys

import "github.com/shirou/gopsutil/v4/disk"

// listMounts reads the mount table, which on Linux is a file of /proc the
// kernel writes from its own memory: no filesystem is asked anything, so one
// that does not answer is listed like the others. all is every mount, and
// without it the ones backed by a block device or by ZFS, which leaves the
// network filesystems out.
var listMounts = disk.PartitionsWithContext
