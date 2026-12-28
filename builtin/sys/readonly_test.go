package sys

import (
	"context"
	"slices"
	"testing"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/this-is-tobi/rta/pkg/view"
)

// aHostWithImages is a host with room on every disk it writes to, and mounts that
// are full for good beside them: an image of a disc, a snap whose every inode is a
// file of it, and the devfs of a Mac. Its /run is a filesystem of memory, which does
// fill up.
func aHostWithImages() ([]disk.PartitionStat, map[string]*disk.UsageStat) {
	return []disk.PartitionStat{
		{Device: "/dev/nvme0n1p2", Mountpoint: "/", Fstype: "ext4", Opts: []string{"rw", "relatime", "errors=remount-ro"}},
		{Device: "/dev/loop9", Mountpoint: "/mnt/installer", Fstype: "iso9660", Opts: []string{"ro", "relatime"}},
		{Device: "/dev/loop1", Mountpoint: "/snap/core/1", Fstype: "squashfs", Opts: []string{"ro", "nodev", "relatime"}},
		{Device: "devfs", Mountpoint: "/dev", Fstype: "devfs"},
		{Device: "tmpfs", Mountpoint: "/run", Fstype: "tmpfs", Opts: []string{"rw", "nosuid", "nodev"}},
	}, map[string]*disk.UsageStat{
		"/":              withInodes(statfsReading(500<<20, 200<<20, 300<<20), 1000, 900),
		"/mnt/installer": withInodes(statfsReading(4<<20, 4<<20, 0), 0, 0),
		"/snap/core/1":   withInodes(statfsReading(1<<20, 1<<20, 0), 1000, 0),
		"/dev":           statfsReading(202, 202, 0),
		"/run":           withInodes(statfsReading(2<<20, 1900<<10, 148<<10), 1000, 900),
	}
}

// A mounted image is full by construction, and a row that said "ERROR >90%" of it
// made `--fail-on fail` fail for as long as it was mounted. It keeps its row and its
// sizes, and nothing in the row is graded. What does fill up, a filesystem of memory
// among them, is graded beside it as it was.
func TestAFilesystemNothingCanBeWrittenToIsNotGraded(t *testing.T) {
	onKernel(t, "linux")
	noReadsUnderWay(t)
	readingDisks(t, aHostWithImages)
	tbl := diskTable(t, map[string]any{"all": true})(context.Background())
	if len(tbl.Columns) != 7 || len(tbl.Rows) != 5 {
		t.Fatalf("the table has columns %+v and rows %v, want no column of inodes and every mount", tbl.Columns, tbl.Rows)
	}
	for i, want := range [][]string{
		{"/", "ext4", "500.0 GiB", "200.0 GiB", "300.0 GiB", "40%", "ok"},
		{"/mnt/installer", "iso9660", "4.0 GiB", "4.0 GiB", "0 B", "—", "read-only"},
		{"/snap/core/1", "squashfs", "1.0 GiB", "1.0 GiB", "0 B", "—", "read-only"},
		{"/dev", "devfs", "202.0 KiB", "202.0 KiB", "0 B", "—", "—"},
		{"/run", "tmpfs", "2.0 GiB", "1.9 GiB", "148.0 MiB", "93%", "ERROR >90%"},
	} {
		if !slices.Equal(tbl.Rows[i], want) {
			t.Errorf("row %d = %v, want %v", i, tbl.Rows[i], want)
		}
		for col := range tbl.Columns {
			graded := tbl.Grade(i, col) != view.GradePlain
			if fills := want[5] != "—" && col >= 5; graded != fills {
				t.Errorf("%s: the cell %q is graded %q", want[0], tbl.Rows[i][col], tbl.Grade(i, col))
			}
		}
		if status := len(tbl.Columns) - 1; want[status] == "read-only" && tbl.Declared(i, status) != view.GradePlain {
			t.Errorf("%s: its status declares %q, want that it grades nothing", want[0], tbl.Declared(i, status))
		}
	}
}

// Every inode of a snap is used, and that is no host short of inodes: the column is
// there for a filesystem that can run out of them, and then an image has a dash in it.
func TestAnImageWithNoInodeLeftIsNotShortOfThem(t *testing.T) {
	onKernel(t, "linux")
	noReadsUnderWay(t)
	readingDisks(t, func() ([]disk.PartitionStat, map[string]*disk.UsageStat) {
		parts, readings := aHostWithImages()
		withInodes(readings["/"], 1000, 30)
		return parts, readings
	})
	tbl := diskTable(t, map[string]any{"all": true})(context.Background())
	at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == "Inodes%" })
	if at < 0 {
		t.Fatalf("columns = %+v, want the inodes of a root that is short of them", tbl.Columns)
	}
	for i, want := range []string{"97%", "—", "—", "—", "10%"} {
		if row := tbl.Rows[i]; len(row) != len(tbl.Columns) || row[at] != want {
			t.Errorf("row %d = %v, want inodes %s", i, row, want)
		}
	}
}
