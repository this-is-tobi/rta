package sys

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// withInodes is a reading with a count of inodes, as gopsutil makes one of
// statfs's two figures.
func withInodes(u *disk.UsageStat, total, free uint64) *disk.UsageStat {
	u.InodesTotal, u.InodesFree = total, free
	if total >= free && total > 0 {
		u.InodesUsed = total - free
		u.InodesUsedPercent = float64(u.InodesUsed) / float64(total) * 100
	}
	return u
}

// aMailServer is a host whose root is the fuller by bytes and whose /var, half
// empty, holds so many small files that it has three inodes in a hundred left.
// The share beside them has a server that counts none.
func aMailServer() ([]disk.PartitionStat, map[string]*disk.UsageStat) {
	return []disk.PartitionStat{
		{Device: "/dev/nvme0n1p2", Mountpoint: "/", Fstype: "ext4"},
		{Device: "/dev/nvme0n1p3", Mountpoint: "/var", Fstype: "ext4"},
		{Device: "nas:/export", Mountpoint: "/mnt/nas", Fstype: "nfs4"},
	}, map[string]*disk.UsageStat{
		"/":        withInodes(statfsReading(500<<20, 300<<20, 200<<20), 1000, 900),
		"/var":     withInodes(statfsReading(50<<20, 20<<20, 30<<20), 1000, 30),
		"/mnt/nas": withInodes(statfsReading(4000<<20, 1000<<20, 3000<<20), 0, 0),
	}
}

// "fail — 94% of 50.0 GiB" is a disk that is nearly full, on a host with four of
// them. A line that is not ok names the mount and says how much is left, which is
// what decides whether it is tonight's or next week's.
func TestADiskThatIsNotOKSaysWhichItIsAndWhatIsLeft(t *testing.T) {
	for _, tc := range []struct {
		name             string
		disk             diskFact
		tile, tileStatus string
		page, pageStatus string
	}{
		{"failing", diskFact{mount: "/var", used: 469 * gib / 10, total: 50 * gib, free: 31 * gib / 10, percent: 93.8},
			"fail — /var 94%, 3.1 GiB free", "fail — disk /var 94%",
			"fail — 94% of /var, 3.1 GiB free (46.9 of 50.0 GiB)", "fail — 94% of /var"},
		{"filling up", diskFact{mount: "/", used: 425 * gib, total: 500 * gib, free: 75 * gib, percent: 85},
			"warn — / 85%, 75.0 GiB free", "warn — disk / 85%",
			"warn — 85% of /, 75.0 GiB free (425.0 of 500.0 GiB)", "warn — 85% of /"},
		{"fine", diskFact{mount: "/var", used: 20 * gib, total: 50 * gib, free: 30 * gib, percent: 40},
			"ok — 40% of 50.0 GiB", "ok",
			"ok — 40% of /var (20.0 of 50.0 GiB)", "ok"},
		// The only disk a Mac user has, under a path that is most of a tile's line.
		{"a Mac's", diskFact{mount: dataVolume, used: 470 * gib, total: 500 * gib, free: 30 * gib, percent: 94},
			"fail — 94%, 30.0 GiB free", "fail — disk 94%",
			"fail — 94% of /System/Volumes/Data, 30.0 GiB free (470.0 of 500.0 GiB)", "fail — 94% of /System/Volumes/Data"},
	} {
		f := calm()
		f.disk = tc.disk
		for _, surface := range []struct {
			tile         bool
			disk, status string
			width        int
		}{{true, tc.tile, tc.tileStatus, 37}, {false, tc.page, tc.pageStatus, 80}} {
			kv, _ := f.page(surface.tile)
			if got := pairIn(kv, "disk").Value; got != surface.disk {
				t.Errorf("%s, tile %v: disk = %q, want %q", tc.name, surface.tile, got, surface.disk)
			}
			if got := pairIn(kv, "status").Value; got != surface.status {
				t.Errorf("%s, tile %v: status = %q, want %q", tc.name, surface.tile, got, surface.status)
			}
			if n := linesOf(t, kv, surface.width); n != len(kv.Pairs) {
				t.Errorf("%s, tile %v: %d rows drew %d lines in %d cells", tc.name, surface.tile, len(kv.Pairs), n, surface.width)
			}
		}
		if kv, _ := f.page(false); kv.Numbers["disk_free_bytes"] != float64(tc.disk.free) {
			t.Errorf("%s: disk_free_bytes = %v, want %d", tc.name, kv.Numbers["disk_free_bytes"], tc.disk.free)
		}
	}
}

// linesOf is how many lines kv takes on a terminal of width cells. A tile of 35
// has the lines without the `status` one, whose key is two cells wider than any
// other: 37 is the same room with it.
func linesOf(t *testing.T, kv view.KeyValue, width int) int {
	t.Helper()
	var out bytes.Buffer
	if err := cli.Render(&out, kv, cli.Options{Format: cli.Pretty, NoColor: true, Width: width}); err != nil {
		t.Fatal(err)
	}
	return strings.Count(out.String(), "\n")
}

// A mount can be longer than a tile's line, and the share after it is what the
// line is for, so the mount gives way at its front: its last folders tell two
// apart, and its first are the same for every volume of a host.
func TestALongMountKeepsItsEndOnATile(t *testing.T) {
	for mount, want := range map[string]string{
		"/":                           "/",
		"/var":                        "/var",
		"/mnt/backup":                 "/mnt/backup",
		"/var/lib/docker":             "…/docker",
		"/srv/a/b/c/d/e/f":            "…/b/c/d/e/f",
		"/var/lib/containerd":         "…containerd",
		"/data/über-lange-verzeichni": "…verzeichni",
	} {
		got := mountOnTile(mount)
		if got != want {
			t.Errorf("%s is %q on a tile, want %q", mount, got, want)
		}
		if n := utf8.RuneCountInString(got); n > tileMountCells {
			t.Errorf("%s is %d cells on a tile, want %d at most", mount, n, tileMountCells)
		}
	}
	f := calm()
	f.disk.inodes = inodeFact{mount: "/var/lib/containerd", percent: 97}
	kv, _ := f.page(true)
	if got, want := pairIn(kv, "disk").Value, "fail — …containerd inodes 97%"; got != want {
		t.Errorf("disk = %q, want %q", got, want)
	}
	if n := linesOf(t, kv, 37); n != len(kv.Pairs) {
		t.Errorf("%d rows drew %d lines in a tile", len(kv.Pairs), n)
	}
}

// A filesystem out of inodes takes no new file, whatever df says of its bytes, and
// the line that said "ok — 60% of 500.0 GiB" of such a host was wrong. The share
// of the inodes is graded where the share of the bytes is, from the figure that is
// printed, and is on the line only once it is not ok.
func TestInodesAreGradedAsTheBytesAre(t *testing.T) {
	for _, tc := range []struct {
		percent                  float64
		word, tile, page, status string
		figure                   string
	}{
		{79.4, "ok", "ok — 40% of 500.0 GiB", "ok — 40% of / (200.0 of 500.0 GiB)", "ok", "disk_percent"},
		{79.6, "warn", "warn — /var inodes 80%", "warn — /var inodes 80% · 40% of / (200.0 of 500.0 GiB)",
			"warn — /var inodes 80%", "disk_inodes_percent"},
		{89.4, "warn", "warn — /var inodes 89%", "warn — /var inodes 89% · 40% of / (200.0 of 500.0 GiB)",
			"warn — /var inodes 89%", "disk_inodes_percent"},
		{89.6, "fail", "fail — /var inodes 90%", "fail — /var inodes 90% · 40% of / (200.0 of 500.0 GiB)",
			"fail — /var inodes 90%", "disk_inodes_percent"},
	} {
		f := calm()
		f.disk.inodes = inodeFact{mount: "/var", percent: tc.percent}
		for tile, want := range map[bool]string{true: tc.tile, false: tc.page} {
			kv, _ := f.page(tile)
			p := pairIn(kv, "disk")
			if p.Value != want || p.Status != tc.word {
				t.Errorf("inodes at %.1f%%, tile %v: disk = %q graded %q, want %q graded %q", tc.percent, tile, p.Value, p.Status, want, tc.word)
			}
			if got := pairIn(kv, "status").Value; got != tc.status {
				t.Errorf("inodes at %.1f%%, tile %v: status = %q, want %q", tc.percent, tile, got, tc.status)
			}
			if p.Figure != tc.figure || kv.Numbers["disk_inodes_percent"] != tc.percent || kv.Numbers["disk_percent"] != 40 {
				t.Errorf("inodes at %.1f%%, tile %v: the line names %q of %v, want %s", tc.percent, tile, p.Figure, kv.Numbers, tc.figure)
			}
		}
	}
}

// Both ways of being full can be true at once. The worse one leads, the bytes where
// they are as bad, and the page says the other after it.
func TestTheWorseOfBytesAndInodesLeadsTheDiskLine(t *testing.T) {
	full := diskFact{mount: "/", used: 470 * gib, total: 500 * gib, free: 30 * gib, percent: 94}
	filling := diskFact{mount: "/", used: 425 * gib, total: 500 * gib, free: 75 * gib, percent: 85}
	for _, tc := range []struct {
		name       string
		disk       diskFact
		inodes     float64
		tile, page string
	}{
		{"inodes worse", filling, 97, "fail — /var inodes 97%",
			"fail — /var inodes 97% · 85% of /, 75.0 GiB free (425.0 of 500.0 GiB)"},
		{"bytes worse", full, 85, "fail — / 94%, 30.0 GiB free",
			"fail — 94% of /, 30.0 GiB free (470.0 of 500.0 GiB) · /var inodes 85%"},
		{"both as bad", full, 97, "fail — / 94%, 30.0 GiB free",
			"fail — 94% of /, 30.0 GiB free (470.0 of 500.0 GiB) · /var inodes 97%"},
	} {
		f := calm()
		f.disk = tc.disk
		f.disk.inodes = inodeFact{mount: "/var", percent: tc.inodes}
		for tile, want := range map[bool]string{true: tc.tile, false: tc.page} {
			kv, _ := f.page(tile)
			if got := pairIn(kv, "disk").Value; got != want {
				t.Errorf("%s, tile %v: disk = %q, want %q", tc.name, tile, got, want)
			}
		}
	}

	// A mount that does not answer is named before what is only filling up, and after
	// what is full, as it is with bytes.
	f := calm()
	f.disk.silent = []string{"/mnt/nas"}
	f.disk.inodes = inodeFact{mount: "/var", percent: 85}
	_, page := rowsOf(t, f)
	if want := "warn — /mnt/nas did not answer · /var inodes 85% · 40% of / (200.0 of 500.0 GiB)"; page["disk"] != want {
		t.Errorf("disk = %q, want %q", page["disk"], want)
	}
	f.disk.inodes.percent = 97
	_, page = rowsOf(t, f)
	if want := "fail — /var inodes 97% · 40% of / (200.0 of 500.0 GiB) · /mnt/nas did not answer"; page["disk"] != want {
		t.Errorf("disk = %q, want %q", page["disk"], want)
	}
}

// The filesystem out of inodes is not the one fullest by bytes, and each is found.
func TestTheOverviewFindsTheMountThatIsOutOfInodes(t *testing.T) {
	onKernel(t, "linux")
	noReadsUnderWay(t)
	readingDisks(t, aMailServer)
	d := fullestDisk(context.Background())
	if d.err != nil || d.mount != "/" || d.free != 200*gib {
		t.Errorf("fullest by bytes = %+v, want / with 200 GiB free", d)
	}
	if d.inodes.mount != "/var" || d.inodes.percent != 97 {
		t.Errorf("fullest by inodes = %+v, want /var at 97%%", d.inodes)
	}
}

// Not every count of inodes is a table that runs out. macOS makes APFS's from the
// space that is left, and says of an exFAT drive that it has one, used: a hundred
// percent on every USB stick. Only what an NFS server says of its own is a count
// there. On Linux a filesystem with no such table says it has none.
func TestOnlyATableOfInodesCanRunOut(t *testing.T) {
	full := func() *disk.UsageStat { return withInodes(statfsReading(100, 5, 95), 1000, 30) }
	for _, tc := range []struct {
		kernel, fstype string
		stat           *disk.UsageStat
		counted        bool
	}{
		{"linux", "ext4", full(), true},
		{"linux", "xfs", full(), true},
		{"linux", "overlay", full(), true},
		{"linux", "btrfs", withInodes(statfsReading(100, 5, 95), 0, 0), false},
		// More free than there are is a server's "I do not count them".
		{"linux", "ceph", withInodes(statfsReading(100, 5, 95), 12, 1<<63), false},
		{"darwin", "apfs", full(), false},
		{"darwin", "exfat", withInodes(statfsReading(100, 5, 95), 1, 0), false},
		{"darwin", "smbfs", full(), false},
		{"darwin", "nfs", full(), true},
	} {
		onKernel(t, tc.kernel)
		share, counted := inodeShare(tc.fstype, tc.stat)
		if counted != tc.counted || counted && share != 97 {
			t.Errorf("%s on %s: inodes at %v%%, counted %v, want counted %v", tc.fstype, tc.kernel, share, counted, tc.counted)
		}
	}
}

// The disk table has a column of inodes on a host that is running out of them and
// not on any other, where it would be a column of small numbers nobody asked for.
// The row's status is the worse of its two shares and says which it is.
func TestTheDiskTableHasInodesOnlyWhenTheyAreHigh(t *testing.T) {
	onKernel(t, "linux")
	noReadsUnderWay(t)
	readingDisks(t, aMailServer)
	tbl := diskTable(t, nil)(context.Background())
	at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == "Inodes%" })
	if at < 0 || tbl.Columns[at].Kind != view.KindUsage || tbl.Columns[at-1].Name != "Use%" {
		t.Fatalf("columns = %+v, want Inodes%% graded as Use%% is and beside it", tbl.Columns)
	}
	var got [][]string
	for i, row := range tbl.Rows {
		if len(row) != len(tbl.Columns) {
			t.Fatalf("row %d has %d cells for %d columns", i, len(row), len(tbl.Columns))
		}
		got = append(got, []string{row[0], row[at-1], row[at], row[len(row)-1]})
	}
	for i, want := range [][]string{{"/", "60%", "10%", "ok"}, {"/var", "40%", "97%", "ERROR inodes >90%"}, {"/mnt/nas", "25%", "—", "ok"}} {
		if !slices.Equal(got[i], want) {
			t.Errorf("row %d = %v, want %v", i, got[i], want)
		}
	}
	if kind := theme.ClassifyStatus(tbl.GradeWord(1, len(tbl.Columns)-1)); kind != theme.StatusBad {
		t.Errorf("the status of /var is drawn as %v, want red", kind)
	}

	readingDisks(t, func() ([]disk.PartitionStat, map[string]*disk.UsageStat) {
		parts, readings := aMailServer()
		withInodes(readings["/var"], 1000, 300)
		return parts, readings
	})
	tbl = diskTable(t, nil)(context.Background())
	if slices.ContainsFunc(tbl.Columns, func(c view.Column) bool { return c.Name == "Inodes%" }) {
		t.Errorf("columns = %+v for a host with inodes to spare", tbl.Columns)
	}
	if n := len(tbl.Rows[1]); n != len(tbl.Columns) {
		t.Errorf("a row has %d cells for %d columns", n, len(tbl.Columns))
	}
}

// Its two shares can be as bad as each other, and then the status is about the
// bytes, as it always was.
func TestAFilesystemsStatusIsTheWorseOfItsTwoShares(t *testing.T) {
	for _, tc := range []struct {
		bytes, inodes float64
		want          string
	}{
		{40, 10, "ok"}, {40, 85, "WARN inodes >80%"}, {40, 97, "ERROR inodes >90%"},
		{85, 97, "ERROR inodes >90%"}, {85, 85, "WARN >80%"}, {97, 85, "ERROR >90%"}, {97, 97, "ERROR >90%"},
	} {
		if got := fullerStatus(tc.bytes, tc.inodes); got != tc.want {
			t.Errorf("bytes %v and inodes %v: %q, want %q", tc.bytes, tc.inodes, got, tc.want)
		}
	}
}

// The declaration says the column can be there, since a list whose columns come
// and go is one a script has to be told of.
func TestTheDiskTableSaysItsInodesColumnComesAndGoes(t *testing.T) {
	c := Plugin().Capability("sys.disk")
	if !strings.Contains(c.Description, "Inodes%") || c.Safety != plugin.Read {
		t.Errorf("sys.disk is %s and described as %q, want the column named", c.Safety, c.Description)
	}
}
