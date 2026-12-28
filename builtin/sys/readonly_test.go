package sys

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/this-is-tobi/rta/internal/render/cli"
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

// aContainer is a container run with a read-only root, and a read-only volume that
// is less full than it. Its root is an overlay, whose figures are those of the disk
// of the host.
func aContainer() ([]disk.PartitionStat, map[string]*disk.UsageStat) {
	return []disk.PartitionStat{
		{Device: "/dev/vdb", Mountpoint: "/models", Fstype: "ext4", Opts: []string{"ro", "relatime"}},
		{Device: "overlay", Mountpoint: "/", Fstype: "overlay", Opts: []string{"ro", "relatime"}},
	}, map[string]*disk.UsageStat{
		"/models": withInodes(statfsReading(100<<20, 20<<20, 80<<20), 1000, 10),
		"/":       withInodes(statfsReading(500<<20, 470<<20, 30<<20), 1000, 20),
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

// The fullest disk is the one that pages somebody, so it is looked for among those
// that fill up, by bytes and by inodes alike, and wherever in the list they are.
func TestTheFullestDiskIsOneThatCanBeWrittenTo(t *testing.T) {
	onKernel(t, "linux")
	noReadsUnderWay(t)
	for _, order := range []string{"listed before", "listed after"} {
		readingDisks(t, func() ([]disk.PartitionStat, map[string]*disk.UsageStat) {
			parts, readings := aHostWithImages()
			withInodes(readings["/mnt/installer"], 1000, 0)
			if order == "listed after" {
				slices.Reverse(parts)
			}
			return parts, readings
		})
		f := calm()
		f.disk = fullestDisk(context.Background())
		if d := f.disk; d.err != nil || d.mount != "/" || d.readOnly || d.inodes.mount != "/" || d.inodes.percent != 10 {
			t.Errorf("an image %s: fullest disk = %+v, want / at 40%% with 10%% of its inodes used", order, d)
		}
		if _, page := rowsOf(t, f); page["status"] != "ok" || page["disk"] != "ok — 40% of / (200.0 of 500.0 GiB)" {
			t.Errorf("an image %s: status = %q, disk = %q", order, page["status"], page["disk"])
		}
	}
}

// A container run with a read-only root has no disk to fill, and that is not a disk
// that could not be read. The fullest is shown with its size and graded by nothing,
// and no number beside it is one of a disk that fills up.
func TestAHostThatWritesToNoDiskSaysSo(t *testing.T) {
	onKernel(t, "linux")
	noReadsUnderWay(t)
	readingDisks(t, aContainer)
	f := calm()
	f.disk = fullestDisk(context.Background())
	for tile, want := range map[bool]string{true: "500.0 GiB read-only", false: "/ is read-only (470.0 of 500.0 GiB)"} {
		kv, ok := f.page(tile)
		if !ok {
			t.Fatalf("tile %v: no page", tile)
		}
		if p := pairIn(kv, "disk"); p.Value != want || p.Status != view.GradePlain || p.Figure != "" {
			t.Errorf("tile %v: disk = %+v, want %q graded by nothing and with no figure", tile, p, want)
		}
		if got := pairIn(kv, "status").Value; got != "ok" {
			t.Errorf("tile %v: status = %q, want ok", tile, got)
		}
		for _, name := range []string{"disk_percent", "disk_free_bytes", "disk_inodes_percent"} {
			if n, there := kv.Numbers[name]; there {
				t.Errorf("tile %v: numbers[%s] = %v for a disk that does not fill up", tile, name, n)
			}
		}
		if kv.Numbers["disk_used_bytes"] != 470*gib || kv.Numbers["disk_total_bytes"] != 500*gib {
			t.Errorf("tile %v: numbers = %v, want the sizes the line says", tile, kv.Numbers)
		}
	}
}

// A mount that does not answer is a warning beside a read-only disk as it is beside
// one that is fine.
func TestAReadOnlyDiskDoesNotHideAMountThatIsLost(t *testing.T) {
	f := calm()
	f.disk = diskFact{mount: "/", used: 470 * gib, total: 500 * gib, percent: 94, readOnly: true,
		lostMounts: lostMounts{silent: []string{"/mnt/nas"}}}
	for tile, want := range map[bool][2]string{
		true:  {"warn — mount did not answer", "warn — 500.0 GiB read-only"},
		false: {"warn — /mnt/nas did not answer", "warn — /mnt/nas did not answer · / is read-only (470.0 of 500.0 GiB)"},
	} {
		kv, _ := f.page(tile)
		if status, disk := pairIn(kv, "status").Value, pairIn(kv, "disk").Value; status != want[0] || disk != want[1] {
			t.Errorf("tile %v: status = %q and disk = %q, want %q", tile, status, disk, want)
		}
	}

	// As wide as a size gets, it is still one line of a tile.
	f.disk.total = 1023 * gib
	kv, _ := f.page(true)
	var out bytes.Buffer
	if err := cli.Render(&out, kv, cli.Options{Format: cli.Pretty, NoColor: true, Width: 35}); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(out.String(), "\n"); lines != len(kv.Pairs) {
		t.Errorf("%d rows drew %d lines in a 35-cell tile:\n%s", len(kv.Pairs), lines, out.String())
	}
}
