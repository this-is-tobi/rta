package sys

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// grade is how a reading stands against the line this package draws for it.
type grade int

const (
	// ungraded is a fact with no line that means trouble: a cpu share, a swap
	// that nothing says is too full.
	ungraded grade = iota
	gradeOK
	gradeWarn
	gradeFail
)

// word is what a row of grade g declares (view.Pair.Status): a fact that grades
// nothing is drawn plain, whatever its text begins with.
func (g grade) word() view.Grade {
	switch g {
	case gradeOK:
		return view.GradeOK
	case gradeWarn:
		return view.GradeWarn
	case gradeFail:
		return view.GradeFail
	}
	return view.GradePlain
}

// overviewFacts is what the compact overview says, read once and kept apart from
// the words that say it. The words are decided here from these values and
// nothing else, so a test can put a disk at 94% or a kernel that publishes no
// pressure on the table without having either.
type overviewFacts struct {
	cores int
	host  hostFact
	cpu   cpuFact
	mem   memFact
	swap  swapFact
	load  loadFact
	disk  diskFact
}

// Each reading carries its own error: a page whose disk could not be read still
// has a memory row, and says in the disk's own row why it has no figure.
type hostFact struct {
	name   string
	uptime time.Duration
	err    error
}

type cpuFact struct {
	percent float64
	err     error
}

// memFact holds the used share as well as the pressure: the share is the whole
// row on a kernel that does not publish pressure, and a number for a program on
// every kernel.
type memFact struct {
	used, total uint64
	percent     float64
	pressure    pressureLevel
	pressureErr error
	err         error
}

// swapFact with a zero total and no error is a host without swap, which has no
// row; it is not a failure to read. grows says the total is made as swap is used
// (swapFactOf), so that the share of it means nothing.
type swapFact struct {
	used, total uint64
	percent     float64
	grows       bool
	err         error
}

type loadFact struct {
	load1, load5, load15 float64
	err                  error
}

// diskFact is the fullest of the filesystems that gave their figures, beside the
// one that has used the most of its inodes, which need not be the same, and the
// mounts nothing can be read from, one of which may be fuller. free is what may
// still be written, which is not always the rest of total. readOnly is a host with
// no filesystem it can write to, of which this is the fullest and says nothing of
// running out of space (neverFills).
type diskFact struct {
	mount             string
	used, total, free uint64
	percent           float64
	readOnly          bool
	inodes            inodeFact
	lostMounts
	err error
}

// inodeFact with no mount is a host whose filesystems have no number of inodes to
// run out of (inodeShare).
type inodeFact struct {
	mount   string
	percent float64
}

// row is one line of the page and what it adds to the verdict.
type row struct {
	key, value string
	grade      grade
	// headline is the fact in a few words, for the status row when this is the
	// worst row: "88% of /", not the sentence the row itself is.
	headline string
	// figure is the number the line prints, where it is not the one the lines of
	// its key do (figures).
	figure string
}

// The per-core load lines, shared with sys.load so the two cannot disagree about
// the same host.
const (
	loadBusy       = 0.7
	loadOverloaded = 1.0
)

// readOverview reads everything the compact overview says. It reads less than
// the detailed report does and more cheaply: the host's name and uptime, not its
// kernel, its platform and its process count, so a refresh no longer runs
// sw_vers or counts every process on the machine.
func readOverview(ctx context.Context) overviewFacts {
	var f overviewFacts
	f.cores, _ = cpu.CountsWithContext(ctx, true)
	f.host = readHostFact(ctx)
	if s, err := sampleCPU(ctx); err != nil {
		f.cpu.err = err
	} else {
		f.cpu.percent = s.total
	}
	if vm, err := mem.VirtualMemoryWithContext(ctx); err != nil {
		f.mem.err = err
	} else {
		f.mem = memFact{used: vm.Used, total: vm.Total, percent: vm.UsedPercent}
		f.mem.pressure, f.mem.pressureErr = readMemoryPressure(ctx)
	}
	if sw, err := mem.SwapMemoryWithContext(ctx); err != nil {
		f.swap.err = err
	} else {
		f.swap = swapFactOf(sw)
	}
	if avg, err := load.AvgWithContext(ctx); err != nil {
		f.load.err = err
	} else {
		f.load = loadFact{load1: avg.Load1, load5: avg.Load5, load15: avg.Load15}
	}
	f.disk = fullestDisk(ctx)
	return f
}

// kernel is the operating system whose figures these are, a var so a test can
// read them as the one it is not running on.
var kernel = runtime.GOOS

// swapFactOf is a reading of the swap as the kernel that gave it means it.
//
// **On macOS the total is not a size somebody chose.** The kernel makes swap
// files as it needs them and removes them as they empty, so the total follows the
// use, and the share of it in use is nearly the same on a Mac at rest and on one
// that is out of memory: 98% of 17 GiB. On Linux the swap is a partition or a
// file of a size, and a share of it is how much of it is left.
func swapFactOf(sw *mem.SwapMemoryStat) swapFact {
	return swapFact{used: sw.Used, total: sw.Total, percent: sw.UsedPercent, grows: kernel == "darwin"}
}

func readHostFact(ctx context.Context) hostFact {
	name, nameErr := os.Hostname()
	secs, upErr := host.UptimeWithContext(ctx)
	if nameErr != nil && upErr != nil {
		return hostFact{err: nameErr}
	}
	return hostFact{name: name, uptime: uptimeOf(secs)}
}

// fullestDisk is the most-used real filesystem — the one that pages you first.
// "Soonest full" would need history; the fullest by share is the answer a
// single reading can give.
//
// Looked for among those that can be written to, by bytes and by inodes alike: an
// image of a disc is fuller than any disk, for good, and hid the one that was
// filling up. A container run with a read-only root has none of them, and is a
// host whose disks were read all the same, so the fullest of the others is its
// answer.
func fullestDisk(ctx context.Context) diskFact {
	parts, err := realPartitions(ctx)
	if err != nil {
		return diskFact{err: err}
	}
	answers := mounts.ask(ctx, parts)
	if err := ctx.Err(); err != nil {
		return diskFact{err: err}
	}
	best := diskFact{percent: -1, readOnly: true}
	var lost lostMounts
	var inodes inodeFact
	for _, a := range answers {
		if lost.add(a) || a.err != nil || a.stat.Total == 0 {
			continue
		}
		u := a.stat
		_, readOnly := neverFills(a.part)
		if readOnly && !best.readOnly {
			continue
		}
		if u.UsedPercent > best.percent || best.readOnly && !readOnly {
			best = diskFact{mount: a.part.Mountpoint, used: u.Used, total: u.Total, free: u.Free, percent: u.UsedPercent, readOnly: readOnly}
		}
		if share, counted := inodeShare(a.part.Fstype, u); counted && !readOnly && (inodes.mount == "" || share > inodes.percent) {
			inodes = inodeFact{mount: a.part.Mountpoint, percent: share}
		}
	}
	switch {
	case best.percent >= 0:
		best.inodes, best.lostMounts = inodes, lost
		return best
	case lost.count() > 0:
		return diskFact{err: lost.reason(patience(ctx))}
	}
	return diskFact{err: errors.New("no filesystem reported a size")}
}

// page is the compact overview: the verdict, then what fills up or runs out
// first, then the plain facts, then the host's name — which says which machine
// this is and nothing about how it is — last. It is cut by a tile from the
// bottom, so the order is the argument.
//
// ok is false when nothing at all could be read, which is a host with nothing
// to say; anything less is a page whose unreadable rows say so.
//
// A tile says each row in a few words (compact.Tile): the figure and what it is out
// of, and not the mount of a disk that is fine, the window an average is over or why
// a reading failed. A tile is about thirty-five cells wide, and the sentences
// wrapped there, two lines a row, out of the eight a tile has.
func (f overviewFacts) page(tile bool) (view.KeyValue, bool) {
	if f.host.err != nil && f.cpu.err != nil && f.mem.err != nil && f.load.err != nil && f.disk.err != nil {
		return view.KeyValue{}, false
	}
	rows := []row{f.diskRow(tile), f.memRow(tile), f.loadRow(tile), f.cpuRow(tile), f.swapRow(tile), f.hostRow(tile)}
	kv := view.KeyValue{Numbers: f.numbers()}
	kv.Pairs = append(kv.Pairs, statusRow(rows))
	for _, r := range rows {
		if r.key != "" {
			figure := cmp.Or(r.figure, figureOf(kv.Numbers, r.key))
			kv.Pairs = append(kv.Pairs, view.Pair{Key: r.key, Value: r.value, Figure: figure, Status: r.grade.word()})
		}
	}
	return kv, true
}

// figures are the numbers a line can be the sentence of, the first the page
// holds winning: load against the cores that share it, which compares between
// a laptop and a build server, and the bare load where the count is unknown.
var figures = map[string][]string{
	"disk": {"disk_percent"},
	"mem":  {"mem_percent"},
	"load": {"load5_per_core_percent", "load1"},
	"cpu":  {"cpu_percent"},
	"swap": {"swap_percent"},
}

// figureOf is the figure the line key names (view.Pair.Figure): the first of
// its figures the page holds a number for, and none for a line that could not
// be read, since a trend drawn of a number the page left out is drawn of
// nothing.
func figureOf(numbers map[string]float64, key string) string {
	for _, name := range figures[key] {
		if _, ok := numbers[name]; ok {
			return name
		}
	}
	return ""
}

// statusRow is the page's first line: "ok", or the worst row's grade and what
// it found. A failure is named before a warning, and between two of a grade the
// one that comes first on the page is, because the page is already ordered by
// what pages you first.
func statusRow(rows []row) view.Pair {
	var found view.Verdict
	for _, r := range rows {
		switch {
		case r.key == "":
		case r.grade == gradeFail:
			found.Fail(r.headline)
		case r.grade == gradeWarn:
			found.Warn(r.headline)
		}
	}
	return found.Line()
}

// led puts the word a row is graded by in front of its fact.
func led(word, fact string) string { return word + " — " + fact }

// unreadable is a row whose reading failed: said in the row, in the vocabulary
// the theme draws amber, and carried to the verdict. A missing row reads as a
// healthy one, which is what this replaced. A tile leaves the reason to the
// page: it is the operating system's sentence, and as long as it likes.
func unreadable(key string, err error, tile bool) row {
	if tile {
		return row{key: key, value: "could not be read", grade: gradeWarn, headline: key + " unreadable"}
	}
	return row{
		key:      key,
		value:    led("could not be read", err.Error()),
		grade:    gradeWarn,
		headline: key + " could not be read",
	}
}

// sizes is two byte counts of one thing: "815.4 of 926.4 GiB", the unit said
// once when both are in it.
func sizes(used, total uint64) string {
	u, t := format.Bytes(used), format.Bytes(total)
	if i := strings.LastIndexByte(u, ' '); i > 0 && strings.HasSuffix(t, u[i:]) {
		u = u[:i]
	}
	return u + " of " + t
}

// held is sizes as a tile says it: "28.1/36.0 GiB", three cells shorter.
func held(used, total uint64) string {
	return strings.Replace(sizes(used, total), " of ", "/", 1)
}

// usageGrade is how a share of something that fills up stands, graded on the whole
// percent that is printed: diskUsage says why.
func usageGrade(percent float64) grade {
	switch shown := math.Round(percent); {
	case shown >= view.UsageBad:
		return gradeFail
	case shown >= view.UsageWarn:
		return gradeWarn
	}
	return gradeOK
}

// fullness is one way a filesystem fills up, as the disk row says it: how bad it
// is, the few words the status row has of it, and the row's own.
type fullness struct {
	grade            grade
	headline, detail string
	figure           string
}

// space is the bytes of the fullest filesystem. Once it is not fine the mount and
// what is left are what somebody has to know, which of several and whether it is
// tonight's work, so a tile says both, and leaves out the size it says of a disk
// that is well.
//
// The data volume of a Mac is not named on a tile: /System/Volumes/Data is twenty
// cells of a value that has twenty-nine, and it is the one disk most Macs have.
//
// A read-only one has its size, no grade and no share: under a container's read-only
// root the figures are those of a disk of the host, which is not the container's to
// make room on.
func (d diskFact) space(tile bool) fullness {
	switch {
	case d.readOnly && tile:
		return fullness{detail: format.Bytes(d.total) + " read-only"}
	case d.readOnly:
		return fullness{detail: d.mount + " is read-only (" + sizes(d.used, d.total) + ")"}
	}
	s := fullness{grade: usageGrade(d.percent)}
	free := format.Bytes(d.free) + " free"
	if !tile {
		s.headline = fmt.Sprintf("%.0f%% of %s", d.percent, d.mount)
		s.detail = s.headline
		if s.grade > gradeOK {
			s.detail += ", " + free
		}
		s.detail += " (" + sizes(d.used, d.total) + ")"
		return s
	}
	if s.grade == gradeOK {
		s.detail = fmt.Sprintf("%.0f%% of %s", d.percent, format.Bytes(d.total))
		return s
	}
	which := fmt.Sprintf("%.0f%%", d.percent)
	if d.mount != dataVolume {
		which = mountOnTile(d.mount) + " " + which
	}
	s.headline, s.detail = "disk "+which, which+", "+free
	return s
}

// files is the inodes of the filesystem that has used the most of them, and says
// nothing while there are plenty: it is the other way a disk is full, and not a
// second figure to read on every host that is fine.
func (d diskFact) files(tile bool) fullness {
	s := fullness{grade: usageGrade(d.inodes.percent), figure: "disk_inodes_percent"}
	if d.inodes.mount == "" || s.grade == gradeOK {
		return fullness{}
	}
	mount := d.inodes.mount
	if tile {
		mount = mountOnTile(mount)
	}
	s.detail = fmt.Sprintf("%s inodes %.0f%%", mount, d.inodes.percent)
	s.headline = s.detail
	return s
}

// tileMountCells is the longest a mount is on a tile: what is left of the
// twenty-nine cells the disk row's value has there by "fail — " and " inodes 97%",
// the longer of the two things said after a mount that must not be cut.
const tileMountCells = 11

// mountOnTile is a mount cut at its front to what a tile has room for. Its last
// folders are what tells it from the others.
func mountOnTile(mount string) string {
	r := []rune(mount)
	if len(r) <= tileMountCells {
		return mount
	}
	end := r[len(r)-tileMountCells+1:]
	return "…" + string(end[max(slices.Index(end, '/'), 0):])
}

// diskRow leads with the worse of the two ways a disk is full, and with the bytes
// where they are as bad as each other. The page says the other one after it, and a
// tile, which has room for one, does not.
//
// A lost mount is a warning of its own, and leads a row that is otherwise fine
// or filling up: nothing on it can be read or written, and a row that spoke of
// the others alone would read as a host whose every disk is well. A disk that is
// full stays the failure it is, with the lost mount named after it.
func (f overviewFacts) diskRow(tile bool) row {
	d := f.disk
	if d.err != nil {
		return unreadable("disk", d.err, tile)
	}
	worse, other := d.space(tile), d.files(tile)
	if other.grade > worse.grade {
		worse, other = other, worse
	}
	r := row{key: "disk", grade: worse.grade, headline: worse.headline, figure: worse.figure}
	said := []string{worse.detail}
	if !tile && other.detail != "" {
		said = append(said, other.detail)
	}
	if d.count() > 0 {
		switch lost := d.said(); {
		case tile && r.grade != gradeFail:
			r.grade, r.headline = gradeWarn, "mount "+d.how()
		case r.grade != gradeFail:
			r.grade, r.headline, said = gradeWarn, lost, slices.Insert(said, 0, lost)
		case !tile:
			said = append(said, lost)
		}
	}
	r.value = strings.Join(said, " · ")
	if r.grade != ungraded {
		r.value = led(string(r.grade.word()), r.value)
	}
	return r
}

// memRow says that it is the pressure wherever the pressure is what grades it, and
// the share of the memory in use beside it. A tile used to leave the word to the
// status row, but a tile draws no status row beside a row of the same grade, so
// what it said of a machine short of memory was "warn — 27.5/36.0 GiB": three
// quarters full, in amber, and no reason. The amounts are what gives way, since
// they are not what is wrong; a memory that is fine says them, as it did. A tile
// says "fail" for the kernel's "critical", four cells shorter and the word the
// other rows have, and its headline drops the word, since "fail" before it already
// says so.
func (f overviewFacts) memRow(tile bool) row {
	m := f.mem
	if m.err != nil {
		return unreadable("mem", m.err, tile)
	}
	if m.pressureErr != nil {
		if tile {
			return row{key: "mem", value: fmt.Sprintf("%s (%.0f%%)", held(m.used, m.total), m.percent)}
		}
		return row{key: "mem", value: fmt.Sprintf("%s / %s (%.1f%%) · pressure not available",
			format.Bytes(m.used), format.Bytes(m.total), m.percent)}
	}
	amount, short := sizes(m.used, m.total), fmt.Sprintf("pressure, %.0f%% used", m.percent)
	word, critical := "critical", "memory pressure critical"
	if tile {
		amount, word, critical = held(m.used, m.total), "fail", "memory pressure"
	} else {
		short += " (" + amount + ")"
	}
	switch m.pressure {
	case pressureCritical:
		return row{key: "mem", value: led(word, short), grade: gradeFail, headline: critical}
	case pressureWarn:
		return row{key: "mem", value: led("warn", short), grade: gradeWarn, headline: "memory pressure"}
	}
	return row{key: "mem", value: led("ok", amount), grade: gradeOK}
}

func (f overviewFacts) loadRow(tile bool) row {
	l := f.load
	if l.err != nil {
		return unreadable("load", l.err, tile)
	}
	if f.cores <= 0 {
		return row{key: "load", value: fmt.Sprintf("%.2f · %.2f · %.2f", l.load1, l.load5, l.load15)}
	}
	// The five-minute average, not the one-minute one. The minute's is the
	// noisiest reading a host has: a test run or an IDE indexing puts it past
	// the core count for a minute at a time, and the first tile on the
	// screen went red and back again through ordinary work, which teaches a
	// person to read past red. Five minutes is a machine that stays busy, and
	// it is the row of sys.load that grades the same way.
	shown := math.Round(l.load5 / float64(f.cores) * 100)
	fact := fmt.Sprintf("%.0f%%/core (5 min)", shown)
	if tile {
		// The window is the page's to say, and sys.load's: on a tile it is
		// what pushed an overloaded host's row onto a second line.
		fact = fmt.Sprintf("%.0f%%/core", shown)
	}
	r := row{key: "load", headline: "load " + fact}
	switch {
	case shown >= loadOverloaded*100:
		r.value, r.grade = led("overloaded", fact), gradeFail
	case shown >= loadBusy*100:
		r.value, r.grade = led("warn", fact), gradeWarn
	default:
		r.value, r.grade = led("ok", fact), gradeOK
	}
	return r
}

func (f overviewFacts) cpuRow(tile bool) row {
	if f.cpu.err != nil {
		return unreadable("cpu", f.cpu.err, tile)
	}
	value := fmt.Sprintf("%.1f%%", f.cpu.percent)
	if f.cores > 0 {
		value += fmt.Sprintf(" of %d cores", f.cores)
	}
	return row{key: "cpu", value: value}
}

// swapRow is a plain fact unless it is high while the kernel says memory is
// short. Swap in use alone is what a healthy machine has, pages nobody asked for
// again since they were written, and a line on it would paint that machine red;
// high swap beside pressure is a machine paging, and about to have nowhere to page
// to.
//
// Where the swap grows as it is used (swapFactOf) there is no high: the share is a
// constant, and graded beside a pressure it was a second amber line that said
// nothing the first had not, and took the place of what the first one is about in
// the line under the dashboard's header. There it is the amount that moves, so the
// amount is the line and its figure.
func (f overviewFacts) swapRow(tile bool) row {
	s := f.swap
	if s.err != nil {
		return unreadable("swap", s.err, tile)
	}
	if s.total == 0 {
		return row{}
	}
	if s.grows {
		return row{key: "swap", value: format.Bytes(s.used) + " used", figure: "swap_used_bytes"}
	}
	amount := sizes(s.used, s.total)
	if tile {
		amount = held(s.used, s.total)
	}
	fact := fmt.Sprintf("%s (%.0f%%)", amount, s.percent)
	underPressure := f.mem.err == nil && f.mem.pressureErr == nil && f.mem.pressure != pressureNormal
	if math.Round(s.percent) >= view.UsageWarn && underPressure {
		return row{key: "swap", value: led("warn", fact), grade: gradeWarn, headline: fmt.Sprintf("swap %.0f%% used", s.percent)}
	}
	return row{key: "swap", value: fact}
}

func (f overviewFacts) hostRow(tile bool) row {
	h := f.host
	if h.err != nil {
		return unreadable("host", h.err, tile)
	}
	var parts []string
	if h.name != "" {
		parts = append(parts, h.name)
	}
	if h.uptime > 0 {
		parts = append(parts, "up "+format.Uptime(h.uptime))
	}
	if len(parts) == 0 {
		return unreadable("host", errors.New("no hostname or uptime"), tile)
	}
	return row{key: "host", value: strings.Join(parts, " · ")}
}

// numbers are the figures the rows were made from, for a program (see
// view.KeyValue.Numbers). A reading the page does not show has no number: a
// consumer must not mistake an absent figure for a zero.
//
// A read-only disk has its sizes and neither a share nor what is free. Both are read
// as how long a disk has left, by a trend and by whoever compares them with a limit,
// and it has none to run out of.
func (f overviewFacts) numbers() map[string]float64 {
	n := map[string]float64{}
	if f.cores > 0 {
		n["cores"] = float64(f.cores)
	}
	if f.disk.err == nil {
		n["disk_used_bytes"] = float64(f.disk.used)
		n["disk_total_bytes"] = float64(f.disk.total)
		if !f.disk.readOnly {
			n["disk_percent"] = f.disk.percent
			n["disk_free_bytes"] = float64(f.disk.free)
		}
		if f.disk.inodes.mount != "" {
			n["disk_inodes_percent"] = f.disk.inodes.percent
		}
	}
	if f.mem.err == nil {
		n["mem_percent"] = f.mem.percent
		n["mem_used_bytes"] = float64(f.mem.used)
		n["mem_total_bytes"] = float64(f.mem.total)
		if f.mem.pressureErr == nil {
			n["mem_pressure"] = float64(f.mem.pressure)
		}
	}
	if f.load.err == nil {
		n["load1"], n["load5"], n["load15"] = f.load.load1, f.load.load5, f.load.load15
		// The five-minute load per core the load line prints (loadRow), and
		// not the one-minute one it carried before, which no line said: the
		// trend a tile draws beside the line, and a script reading the
		// line's figure, read what the line reads.
		if f.cores > 0 {
			n["load5_per_core_percent"] = f.load.load5 / float64(f.cores) * 100
		}
	}
	if f.cpu.err == nil {
		n["cpu_percent"] = f.cpu.percent
	}
	if f.swap.err == nil && f.swap.total > 0 {
		n["swap_percent"] = f.swap.percent
		n["swap_used_bytes"] = float64(f.swap.used)
		n["swap_total_bytes"] = float64(f.swap.total)
	}
	if f.host.err == nil && f.host.uptime > 0 {
		n["uptime_seconds"] = f.host.uptime.Seconds()
	}
	return n
}
