// Package sys is the built-in host telemetry plugin: CPU, memory, disk,
// load, host info and processes. It needs zero configuration, which makes it
// the first-contact experience and the proof that one capability serves every
// renderer.
package sys

import (
	"context"
	"errors"
	"fmt"
	"math"
	stdnet "net"
	"os"
	"os/user"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/process"
	"github.com/shirou/gopsutil/v4/sensors"

	"github.com/this-is-tobi/rta/builtin/internal/compact"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// localRead is the pace a dashboard tile of a sys read keeps when the read
// takes a setting from the config (cpu.cores, disk.all, ps.limit): the host's
// own, as sys.mem and sys.load keep without stating it.
//
// Stated because the setting is what the pace rule reads as a connection
// (plugin.Capability.Pace derives the thirty-second pace of a service from an
// input a profile can fill), so an added sys.cpu tile ran every thirty seconds
// beside sys.mem's five, and the docs promise a read of this machine five.
const localRead = plugin.PaceLocal

// Plugin returns the sys plugin declaration.
func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name:    "sys",
		Summary: "Host telemetry: CPU, memory, disk, load, processes",
		Capabilities: []plugin.Capability{
			{
				ID:           "sys.overview",
				Title:        "System",
				Summary:      "One-screen host health: cpu, memory, load, disk, uptime",
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				Detailed:     true,
				Description: "The host's health as a verdict and one line per subsystem, worst first: " +
					"`status` (ok, or the worst fact), the fullest filesystem by its bytes or its inodes, " +
					"memory by the kernel's pressure level (used memory where the kernel publishes none), " +
					"load per core, cpu, swap, then the host's name and uptime. A line that cannot be read says so, and so " +
					"does the status. `numbers` carries the figures behind the lines for a program. " +
					"With `detail` it expands into a full report: the same lines, the top processes, " +
					"by memory when memory is short and by CPU otherwise, then identity, per-core usage, " +
					"memory and swap breakdown, load, every filesystem and sensors.",
				Agent: "One line per subsystem, worst first: `status` (ok, or the worst fact), the fullest " +
					"filesystem by bytes or inodes, memory by the kernel's pressure level (else by use), load per " +
					"core, cpu, swap, host and uptime. A line that cannot be read says so, as does `status`. " +
					"`numbers` has the figures. `detail` adds the top processes (by memory when short, else " +
					"by CPU), every core, filesystem and sensor.",
				Run: runOverview,
			},
			{
				ID:           "sys.cpu",
				Title:        "CPU",
				Summary:      "Show CPU model, core count and current usage",
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				Refresh:      localRead,
				Inputs: []plugin.Field{
					{Name: "cores", Type: plugin.Bool, Config: "cpu.cores", Help: "per-core usage as a bar chart"},
				},
				Run: runCPU,
			},
			{
				ID:           "sys.mem",
				Title:        "Memory",
				Summary:      "Show memory and swap usage",
				Keywords:     []string{"free"},
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				Run:          runMem,
			},
			{
				ID:           "sys.disk",
				Title:        "Disks",
				Summary:      "Show disk usage per mounted filesystem",
				Keywords:     []string{"df"},
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				Refresh:      localRead,
				Description: "One row per filesystem, its Status graded by the share of it that is used. A filesystem " +
					"also takes no more files once it has no inodes left, however many bytes are free, so when " +
					"one is short of them the table has an `Inodes%` column and the Status is the worse of the two. " +
					"One that nothing can be written to never fills up: its Use% is `—` and its Status `read-only`, " +
					"which is no grade.",
				Agent: "Status is the worse of bytes and inodes used.",
				Inputs: []plugin.Field{
					{Name: "all", Type: plugin.Bool, Config: "disk.all", Help: "include pseudo, duplicate and zero-size filesystems"},
				},
				Run: runDisk,
			},
			{
				ID:           "sys.load",
				Title:        "Load",
				Summary:      "Show load averages, normalized per core",
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				Run:          runLoad,
			},
			{
				ID:           "sys.host",
				Title:        "Host",
				Summary:      "Show host info: OS, kernel, uptime, addresses",
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				Run:          runHost,
			},
			{
				ID:      "sys.ps",
				Title:   "Processes",
				Summary: "List top processes by CPU or memory", Keywords: []string{"process", "pid", "hog", "task", "running", "top", "htop"},
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				Refresh:      localRead,
				Description: "Ranks the processes this account can read, by CPU over a 200ms window or by memory. " +
					"Another user's processes cannot be read without privileges, and one that ends during " +
					"the scan is gone before it is, so both are left out and counted in a note under the table.",
				Inputs: []plugin.Field{
					{Name: "limit", Type: plugin.Int, Config: "ps.limit", Help: "maximum processes to list", Default: 15, Min: 1, Max: 1000},
					{Name: "sort", Type: plugin.String, Config: "ps.sort", Help: "sort by", Default: "cpu",
						Options: []string{"cpu", "mem"}},
				},
				Run: runPS,
			},
			{
				ID:      "sys.temp",
				Title:   "Temperatures",
				Summary: "Show sensor temperatures", Keywords: []string{"temperature", "thermal", "hot", "heat", "celsius", "overheating", "fan"},
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				Run:          runTemp,
			},
		},
	}
}

// runOverview is the grouped system tile: a verdict, then one dense line per
// subsystem, worst-first (overviewFacts.page). A line that cannot be read says
// so, in its own row and in the verdict. On a full page (req "detail") it
// expands into a report.
func runOverview(ctx context.Context, req plugin.Request) (view.View, error) {
	if req.Bool("detail") {
		return detailedOverview(ctx, req)
	}
	kv, ok := readOverview(ctx).page(compact.Tile(req))
	if !ok {
		return nil, view.Errorf("sys.overview.unavailable", "no host telemetry readable on this platform")
	}
	return kv, nil
}

// detailedOverview is the full-page report of this machine.
func detailedOverview(ctx context.Context, req plugin.Request) (view.View, error) {
	return overviewPage(ctx, req, Plugin(), readOverview(ctx))
}

// overviewPage is the report of a host with the facts f, composed rather than
// rebuilt: each section after the first is the view another capability of declared
// already returns. Adding a capability to the report is one line here, and the
// section's rendering, JSON shape and MCP payload come along for free (plugin.Page).
//
// **It opens with the compact page, in a terminal's words on every surface.** It
// opened with the host's name, so an agent or a script that asked for more was given
// less: no verdict, nothing of the memory pressure that made it ask, which no
// section says, and no numbers. The processes come next and not last, because on a
// machine that is short of something they are the reason, and they are listed by
// what it is short of (heaviest).
//
// Sections whose capability fails on this platform (sensors, typically) are
// simply absent — a partial report beats a failed one.
func overviewPage(ctx context.Context, req plugin.Request, declared plugin.Plugin, f overviewFacts) (view.View, error) {
	p := plugin.NewPage(ctx, req)
	if summary, ok := f.page(false); ok {
		p.PutAs("summary", "summary", summary)
	}
	// The id is the capability the section came from, not a slug of its
	// heading: a reader of `sys overview --detail` in JSON can line the
	// "storage" section up with `rta sys disk` and get the same shape, and
	// the heading stays free to be reworded. See view.Section.
	order, by := f.heaviest()
	p.AddAs("ps", "top processes by "+by, declared.Capability("sys.ps"), map[string]any{"limit": detailTopN, "sort": order})
	p.AddAs("host", "host", declared.Capability("sys.host"), nil)
	p.AddAs("cpu", "cpu", declared.Capability("sys.cpu"), map[string]any{"cores": true}) // per-core bar chart
	p.AddAs("mem", "memory", declared.Capability("sys.mem"), nil)
	p.AddAs("load", "load", declared.Capability("sys.load"), nil)
	p.AddAs("disk", "storage", declared.Capability("sys.disk"), nil)
	p.AddAs("temp", "sensors", declared.Capability("sys.temp"), nil)

	if p.Empty() {
		return nil, view.Errorf("sys.overview.unavailable", "no host telemetry readable on this platform")
	}
	return p.View(), nil
}

// heaviest is what sys.ps lists the processes of this host by, and what the
// section is headed with: the memory they hold while memory is short, and
// otherwise the CPU they use.
//
// Of a memory that is short and cores that are overloaded, the worse, and memory
// where they are as bad: the order of the lines above, so the processes are the
// ones behind the line the verdict took. The swap needs no question of its own,
// since it is a warning only beside a memory that is short (swapRow). A memory that
// could not be read is no word that it is short.
func (f overviewFacts) heaviest() (order, by string) {
	short := f.memRow(false).grade
	if f.mem.err == nil && short >= gradeWarn && short >= f.loadRow(false).grade {
		return "mem", "memory"
	}
	return "cpu", "cpu"
}

// detailTopN bounds the process list in the detailed report: enough to be
// useful, short enough to stay one screen.
const detailTopN = 5

// realPartitions lists the filesystems worth reporting: what the platform
// calls real storage, minus rta's own noise filter, plus the root filesystem
// whenever the first two lost it.
//
// **That last clause is why rta reports any disk at all inside a container.**
// gopsutil keeps a mount only when its fstype is a non-"nodev" entry of
// /proc/filesystems and the mount is not a bind. In a container the root is
// `overlay`, which is nodev, and every other mount is a bind or a pseudo
// filesystem — so the list comes back *completely empty*, and `rta sys disk`
// printed an empty table while `df /` in the same shell showed a filesystem at
// 96%. rta publishes a Docker image, so this is a supported way to run it and
// the silence was the whole answer.
//
// Rescuing "/" rather than un-filtering `overlay` is deliberate: it fixes the
// class instead of the instance. Any root the platform's heuristic declines to
// call storage — a squashfs live image, a tmpfs initramfs — is still the
// filesystem holding your files and still the one that fills up, and whatever
// heuristic runs, "/" always counts. On an ordinary host the root is already
// in the filtered list and the rescue never runs.
// The decision is split into pure pieces below because the interesting half
// of it — that a missing root is recovered — cannot be provoked on a developer
// machine or on either CI runner, all of which have an ordinary root. Testing
// it through the live call would mean testing it nowhere.
//
// Last, on a Mac, the Data volume takes the place of the root: the root is
// not where a Mac counts your files (dataForRoot).
func realPartitions(ctx context.Context) ([]disk.PartitionStat, error) {
	parts, err := partitions(ctx, false)
	if err != nil {
		return nil, view.Errorf("sys.disk.partitions", "listing partitions: %v", err)
	}
	kept := keepReal(parts)
	if !hasRoot(kept) {
		// Only reached when the root went missing, so the second, unfiltered
		// read is paid for exactly where it buys something. When that read
		// fails the filtered list stands: a partial answer, and better than
		// none for a root that vanished mid-read.
		if all, err := partitions(ctx, true); err == nil {
			kept = withRoot(kept, all)
		}
	}
	return dataForRoot(kept), nil
}

// keepReal drops the mounts rta considers noise.
func keepReal(parts []disk.PartitionStat) []disk.PartitionStat {
	out := make([]disk.PartitionStat, 0, len(parts))
	for _, p := range parts {
		if pseudoFS[p.Fstype] || systemVolume(p.Mountpoint) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func hasRoot(parts []disk.PartitionStat) bool {
	for _, p := range parts {
		if p.Mountpoint == "/" {
			return true
		}
	}
	return false
}

// withRoot puts the root filesystem back at the front of a list that lost it,
// taking it from the unfiltered mount table. First, because it is the one an
// operator scanning the table wants to see, and because fullestDisk otherwise
// reports whichever mount happens to be fullest while the root fills up
// unmentioned.
//
// It re-checks kept rather than trusting the caller to have done so. The
// hasRoot call in realPartitions is about not paying for a second read of the
// mount table, not about correctness here — and a version of this that relied
// on the caller listed the root twice the moment a test called it directly.
func withRoot(kept, all []disk.PartitionStat) []disk.PartitionStat {
	if hasRoot(kept) {
		return kept
	}
	for _, p := range all {
		if p.Mountpoint == "/" {
			return append([]disk.PartitionStat{p}, kept...)
		}
	}
	return kept
}

// coresChart is one bar per core, each at its share of the window rounded to
// a tenth of a percent: the precision every surface draws (the pretty chart
// and the usage line both print one decimal), and the most a window of a few
// hundred ten-millisecond ticks can resolve. A ratio of tick counts carries
// digits that mean nothing — 59.999999976716936 — and every machine format
// printed them as they came.
func coresChart(s cpuSample) view.Chart {
	chart := view.Chart{Kind: view.ChartBar, Unit: "%", Max: 100}
	for i, p := range s.perCore {
		chart.Series = append(chart.Series, view.Series{
			Name: fmt.Sprintf("core%d", i), Points: []float64{math.Round(p*10) / 10},
		})
	}
	return chart
}

func runCPU(ctx context.Context, req plugin.Request) (view.View, error) {
	if req.Bool("cores") {
		// Per-core view: one bar per core, fixed 0-100 scale.
		s, err := sampleCPU(ctx)
		if err != nil {
			return nil, view.Errorf("sys.cpu.usage", "reading per-core usage: %v", err)
		}
		return coresChart(s), nil
	}
	infos, err := cpu.InfoWithContext(ctx)
	if err != nil {
		return nil, view.Errorf("sys.cpu.info", "reading CPU info: %v", err)
	}
	s, err := sampleCPU(ctx)
	if err != nil {
		return nil, view.Errorf("sys.cpu.usage", "reading CPU usage: %v", err)
	}
	physical, _ := cpu.CountsWithContext(ctx, false)
	logical, _ := cpu.CountsWithContext(ctx, true)

	kv := view.KeyValue{}
	if len(infos) > 0 {
		if model := cpuModel(infos[0]); model != "" {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: "model", Value: model})
		}
	}
	kv.Pairs = append(kv.Pairs,
		view.Pair{Key: "cores", Value: fmt.Sprintf("%d physical, %d logical", physical, logical)},
		view.Pair{Key: "usage", Value: fmt.Sprintf("%.1f%%", s.total)},
	)
	return kv, nil
}

// cpuWindow is the interval every usage figure sys reports is measured over:
// long enough to be meaningful, short enough for a CLI.
const cpuWindow = 200 * time.Millisecond

// cpuPatience bounds how much longer than cpuWindow sampleCPU keeps waiting
// for counters that have not moved. One macOS refresh period plus margin —
// see sampleCPU for why that period exists at all.
const cpuPatience = 1500 * time.Millisecond

// cpuSample is one measured window: the host-wide busy share and each core's.
type cpuSample struct {
	total   float64
	perCore []float64
}

// errCPUFrozen is a window over which no counter advanced: a frozen read, not
// an idle machine — an idle core still accrues idle ticks.
var errCPUFrozen = errors.New("the CPU counters did not advance")

// sampleCPU measures usage over cpuWindow from the per-core counters, never the
// host-wide one, and reports an error rather than a number when they did not
// move.
//
// **On macOS the host-wide counter is refreshed about once a second, so a 200ms
// window read from it is frozen roughly half the time.** Measured on macOS 26.5
// (Darwin 25.5, M3 Max): HOST_CPU_LOAD_INFO advances for ~80ms after each
// one-second boundary and then returns the same ticks for the next ~920ms,
// while the per-processor counters behind host_processor_info advance every
// 10ms, like /proc/stat does on Linux. gopsutil's cpu.Percent computes busy
// from two reads of the host-wide counter, and when the two reads are identical
// it returns 0 — not an error, not "no data", a usage of 0.0% — so `rta sys cpu`
// printed 0.0% on 8 runs out of 15 and `rta sys overview` on 3 out of 10, on a
// machine whose load line in the same output said 43% per core.
//
// Summing the per-core deltas is the same arithmetic over the same ticks — the
// host-wide counter is nothing but that sum, cached — so the figure is the one
// cpu.Percent would have produced on a kernel that keeps it fresh, and the
// --cores chart comes from the same two reads rather than a third and fourth.
// If even the per-core counters have not moved after cpuWindow the read is
// retried every 50ms up to cpuPatience before being called unreadable; that is
// the only path costing more than 200ms, and no platform rta ships on has been
// seen to take it.
func sampleCPU(ctx context.Context) (cpuSample, error) {
	return sampleCPUWith(ctx, func(ctx context.Context) ([]cpu.TimesStat, error) {
		return cpu.TimesWithContext(ctx, true)
	}, cpuWindow, cpuPatience)
}

func sampleCPUWith(ctx context.Context, read func(context.Context) ([]cpu.TimesStat, error),
	window, patience time.Duration) (cpuSample, error) {
	first, err := read(ctx)
	if err != nil {
		return cpuSample{}, err
	}
	deadline := time.Now().Add(patience)
	wait := window
	for {
		if err := sleep(ctx, wait); err != nil {
			return cpuSample{}, err
		}
		second, err := read(ctx)
		if err != nil {
			return cpuSample{}, err
		}
		if s, ok := busyShares(first, second); ok {
			return s, nil
		}
		if time.Now().After(deadline) {
			return cpuSample{}, errCPUFrozen
		}
		wait = 50 * time.Millisecond
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// busyShares turns two reads of the per-core counters into usage shares. ok is
// false when nothing advanced between them — the frozen case sampleCPU exists
// for — or when the two reads do not describe the same set of cores.
func busyShares(t1, t2 []cpu.TimesStat) (cpuSample, bool) {
	if len(t1) == 0 || len(t1) != len(t2) {
		return cpuSample{}, false
	}
	s := cpuSample{perCore: make([]float64, len(t1))}
	var allSum, busySum float64
	for i := range t1 {
		all1, busy1 := allBusy(t1[i])
		all2, busy2 := allBusy(t2[i])
		allSum += all2 - all1
		busySum += busy2 - busy1
		s.perCore[i] = share(busy2-busy1, all2-all1)
	}
	if allSum <= 0 {
		return cpuSample{}, false
	}
	s.total = share(busySum, allSum)
	return s, true
}

// allBusy is gopsutil's own split of a TimesStat, kept identical so the figure
// matches what cpu.Percent reports where it works. Guest and GuestNice are left
// out: only Linux fills them, and there the kernel has already folded guest
// time into User, so counting it again would inflate the total. (TimesStat has
// a Total method that adds them in, deprecated for exactly that reason.)
func allBusy(t cpu.TimesStat) (all, busy float64) {
	all = t.User + t.System + t.Nice + t.Idle + t.Iowait + t.Irq + t.Softirq + t.Steal
	return all, all - t.Idle - t.Iowait
}

func share(busy, all float64) float64 {
	if all <= 0 {
		return 0
	}
	return math.Min(100, math.Max(0, busy/all*100))
}

// cpuModel names the processor as well as the platform allows.
//
// ModelName is empty on every arm64 Linux machine, and rta ships linux/arm64:
// /proc/cpuinfo there has no "model name" line at all, only "CPU implementer"
// and "CPU part", which gopsutil folds into VendorID instead. Reading
// ModelName alone therefore printed a bare "model:" with nothing after it on
// every Pi, Graviton and Ampere box, and the CI matrix cannot see it — ubuntu
// is amd64, where the line exists, and macOS is arm64 but reads sysctl rather
// than procfs.
//
// The vendor alone ("ARM", "Broadcom", "Apple", "Qualcomm"…) is thinner than
// a model name and it is what the hardware actually reports; an empty string
// falls through to no pair at all, because a key with no value tells a reader
// less than its absence does.
func cpuModel(i cpu.InfoStat) string {
	if i.ModelName != "" {
		return i.ModelName
	}
	return i.VendorID
}

func runMem(ctx context.Context, _ plugin.Request) (view.View, error) {
	vm, err := mem.VirtualMemoryWithContext(ctx)
	if err != nil {
		return nil, view.Errorf("sys.mem.read", "reading memory: %v", err)
	}
	pairs := []view.Pair{
		{Key: "total", Value: format.Bytes(vm.Total)},
		{Key: "used", Value: fmt.Sprintf("%s (%.1f%%)", format.Bytes(vm.Used), vm.UsedPercent)},
		{Key: "available", Value: format.Bytes(vm.Available)},
	}
	// Swap pressure is the classic "why is this box slow" signal; shown only
	// where swap exists.
	if sw, err := mem.SwapMemoryWithContext(ctx); err == nil && sw.Total > 0 {
		pairs = append(pairs, view.Pair{
			Key:   "swap",
			Value: fmt.Sprintf("%s / %s (%.1f%%)", format.Bytes(sw.Used), format.Bytes(sw.Total), sw.UsedPercent),
		})
	}
	return view.KeyValue{Pairs: pairs}, nil
}

func runDisk(ctx context.Context, req plugin.Request) (view.View, error) {
	all := req.Bool("all")
	var parts []disk.PartitionStat
	var err error
	if all {
		parts, err = partitions(ctx, true)
		if err != nil {
			return nil, view.Errorf("sys.disk.partitions", "listing partitions: %v", err)
		}
		parts = slices.DeleteFunc(parts, mountedOnUse)
	} else if parts, err = realPartitions(ctx); err != nil {
		return nil, err
	}
	// realPartitions has already dropped the noise; --all keeps the raw list.
	answers := mounts.ask(ctx, parts)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var lost lostMounts
	var unread []string
	var sized []mountAnswer
	for _, a := range answers {
		p, u := a.part, a.stat
		if lost.add(a) {
			continue
		}
		if a.err != nil {
			// **A mount that could not be statted is not a mount with no
			// size.** These two conditions shared one `continue`, so a
			// permission-denied mount, a stale NFS handle or a device that
			// went away between the listing and the stat dropped out of this
			// table exactly like the sizeless pseudo-mounts do — and the
			// Total was then counted from whatever was left.
			unread = append(unread, p.Mountpoint)
			continue
		}
		if u.Total == 0 {
			continue
		}
		sized = append(sized, a)
	}
	t := diskRows(sized)
	if missing := lost.count() + len(unread); missing > 0 {
		// Told apart, because they are two things to do: a lost mount is a server
		// or a device to look at, and one the system refused is most often a
		// permission.
		var why []string
		if lost.count() > 0 {
			why = append(why, lost.reason(patience(ctx)).Error())
		}
		if len(unread) > 0 {
			why = append(why, "could not be statted: "+strings.Join(unread, ", "))
		}
		t.Warnings = append(t.Warnings,
			partialWarning("sys.disk.partial", "mount point", strings.Join(why, "; "), missing))
	}
	return t, nil
}

// diskRows is the table of the filesystems that gave their figures. The inodes are
// a column only on a host where one of them is short of inodes: anywhere else it is
// a second share beside each disk's own, small and never about to matter.
//
// A filesystem that never fills up has its sizes and no share: every renderer
// grades a share by its number, and this one is no news (neverFills).
func diskRows(sized []mountAnswer) view.Table {
	short := slices.ContainsFunc(sized, func(a mountAnswer) bool {
		share, counted := inodeShare(a.part.Fstype, a.stat)
		_, never := neverFills(a.part)
		return counted && usageGrade(share) > gradeOK && !never
	})
	t := view.Table{Columns: []view.Column{
		{Name: "Mount"},
		{Name: "FS"},
		{Name: "Size", Kind: view.KindBytes},
		{Name: "Used", Kind: view.KindBytes},
		{Name: "Free", Kind: view.KindBytes},
		{Name: "Use%", Kind: view.KindUsage},
	}}
	if short {
		t.Columns = append(t.Columns, view.Column{Name: "Inodes%", Kind: view.KindUsage})
	}
	t.Columns = append(t.Columns, view.Column{Name: "Status", Kind: view.KindStatus})
	for _, a := range sized {
		p, u := a.part, a.stat
		why, never := neverFills(p)
		use, inodes, status := view.Plain(""), view.Plain(""), view.Status(why, view.GradePlain)
		if !never {
			share, counted := inodeShare(p.Fstype, u)
			cell, _ := diskUsage(u.UsedPercent)
			use = view.Number(cell, u.UsedPercent)
			if counted {
				cell, _ = diskUsage(share)
				inodes = view.Number(cell, share)
			}
			status = view.Plain(fullerStatus(u.UsedPercent, share))
		}
		row := []view.Cell{view.Plain(p.Mountpoint), view.Plain(p.Fstype),
			view.Bytes(u.Total), view.Bytes(u.Used), view.Bytes(u.Free), use}
		if short {
			row = append(row, inodes)
		}
		t.Add(append(row, status)...)
	}
	t.Total = len(t.Rows)
	return t
}

// fullerStatus is the status of a filesystem that has used these shares of its
// bytes and its inodes: the worse of the two, and the bytes' where they are as
// bad. It says when it is about the inodes, since the share beside it that a
// reader looks at first is the other one.
func fullerStatus(bytes, inodes float64) string {
	_, status := diskUsage(bytes)
	if usageGrade(inodes) <= usageGrade(bytes) {
		return status
	}
	_, status = diskUsage(inodes)
	return strings.Replace(status, " >", " inodes >", 1)
}

// pseudoFS lists filesystem types that are not storage.
//
// Most of these only ever fire on macOS and the BSDs. On Linux gopsutil has
// already dropped every "nodev" type — which is all of them but squashfs —
// before this map is consulted, so the entries are kept as a statement of what
// rta considers noise on any platform rather than as a filter that does work
// on every one.
//
// `overlay` is deliberately *not* here. It is a container's real root, backed
// by real disk, and the numbers statfs reports for it are the ones that decide
// whether the container runs out of space. See realPartitions.
var pseudoFS = map[string]bool{
	"devfs": true, "devtmpfs": true, "tmpfs": true, "proc": true,
	"sysfs": true, "cgroup": true, "cgroup2": true,
	"squashfs": true, "autofs": true, "nullfs": true, "debugfs": true,
	"securityfs": true, "fusectl": true, "ramfs": true,
}

// dataVolume is where macOS mounts the Data volume: the writable half of the
// root, holding /Users, /Applications, /private and everything else a person
// or a program ever writes, firmlinked into the tree under "/".
const dataVolume = "/System/Volumes/Data"

// systemVolume hides the volumes macOS keeps under /System/Volumes for itself
// — VM's swap files, Preboot, Update, xarts, iSCPreboot, Hardware and what is
// mounted beneath them. None holds anything a person put there, and the ones
// in the root's container share its free space with Data, so what they grow
// by already shows in Data's row as space no longer free. Data is not one of
// them: it is the disk people mean, and it is listed in the place of "/"
// (dataForRoot).
func systemVolume(mountpoint string) bool {
	return strings.HasPrefix(mountpoint, "/System/Volumes/") && mountpoint != dataVolume
}

// dataForRoot puts the Data volume where "/" stood when the two are the
// halves of a Mac's root, and returns any other list as it came.
//
// **On a Mac, "/" is not the disk your files are on.** Since Catalina the root
// is a read-only system volume, since Big Sur a sealed snapshot of one, and
// everything writable lives on the Data volume. The volumes of an APFS
// container share its size and its free space, so statfs reads the same total
// and the same available bytes for both; what it does not share is the used
// figure, which each volume counts for itself: "/" is credited with the
// operating system, a dozen GiB, and Data with everything else. This list used
// to hide Data on the belief that its numbers were those of "/", so `sys disk`,
// `sys overview` and the dashboard read a disk df showed nearly full as under
// half used — and the row for "/" had a used and a free that added up to a
// small part of its size.
//
// Data is listed under its own name rather than its figures under "/": that is
// the row df prints for it, and "/" carrying Data's figures would be a reading
// of a mount that does not have them. It takes the place of "/" rather than
// standing beside it: the sealed snapshot does not fill up from anything a
// person does, and a row for "/" kept beside it would still read green over
// the free space Data's row reads red. `--all` still lists both, as df does.
//
// Recognised by the mount point Apple fixes for Data and its being APFS, a
// pair only a Mac has: a Linux table is returned untouched.
func dataForRoot(parts []disk.PartitionStat) []disk.PartitionStat {
	root, data := -1, -1
	for i, p := range parts {
		switch {
		case p.Mountpoint == "/":
			root = i
		case p.Mountpoint == dataVolume && p.Fstype == "apfs":
			data = i
		}
	}
	if root < 0 || data < 0 {
		return parts
	}
	out := slices.Clone(parts)
	out[root] = parts[data]
	return slices.Delete(out, data, data+1)
}

// loadVerdict grades a per-core load average in the shared vocabulary.
func loadVerdict(perCore float64) string {
	switch {
	case perCore >= loadOverloaded:
		return "overloaded"
	case perCore >= loadBusy:
		return "busy"
	default:
		return "ok"
	}
}

// diskUsage is one filesystem's fullness said twice: the Use% cell a renderer
// grades by colour, and the Status word carrying the same band in text — the
// half that survives a pipe, a --no-color terminal and --output json.
//
// Both from one number, and that is the whole reason this is a function. The
// two used to be written at the call site from the raw reading, and the cell
// rounded where the word did not: a disk at 79.6% printed "80%" beside "ok",
// two answers about one measurement. It was invisible while the figure was
// plain text and became amber-beside-green the moment Use% declared
// view.KindUsage — so the fix is to round once and grade what was printed,
// where nothing can drift back apart.
func diskUsage(usedPercent float64) (cell, status string) {
	shown := fmt.Sprintf("%.0f", usedPercent)
	// %.0f of a finite float64 is a plain integer string, which ParseFloat
	// reads back exactly, so this cannot fail — the parse is not a conversion
	// so much as the mechanism by which the word is graded from the figure
	// that was printed rather than from the reading behind it.
	rounded, _ := strconv.ParseFloat(shown, 64)
	return shown + "%", usageStatus(rounded)
}

// usageStatus maps a fill percentage to the shared status vocabulary
// (rendered green/yellow/red by every surface).
//
// The bands come from view rather than from two numbers written here, because
// the Use% column beside this one is a KindUsage and is graded against the
// same boundaries by the renderer. Two sources would let the word and the
// colour disagree about the same disk — one saying "ok" in green beside a
// figure the renderer painted amber — which is the failure x509check exists
// to have stopped happening about certificates.
func usageStatus(pct float64) string {
	switch {
	case pct >= view.UsageBad:
		return fmt.Sprintf("ERROR >%.0f%%", view.UsageBad)
	case pct >= view.UsageWarn:
		return fmt.Sprintf("WARN >%.0f%%", view.UsageWarn)
	default:
		return "ok"
	}
}

func runLoad(ctx context.Context, _ plugin.Request) (view.View, error) {
	avg, err := load.AvgWithContext(ctx)
	if err != nil {
		return nil, view.Errorf("sys.load.read", "reading load averages: %v", err)
	}
	// Raw load means nothing without core count: 16.0 is idle on 32 cores
	// and a meltdown on 2. Normalize and say so.
	cores, _ := cpu.CountsWithContext(ctx, true)
	format := func(v float64) string {
		if cores <= 0 {
			return fmt.Sprintf("%.2f", v)
		}
		perCore := v / float64(cores)
		return fmt.Sprintf("%.2f (%.0f%%/core, %s)", v, perCore*100, loadVerdict(perCore))
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "load1", Value: format(avg.Load1)},
		{Key: "load5", Value: format(avg.Load5)},
		{Key: "load15", Value: format(avg.Load15)},
	}}, nil
}

// uptimeOf turns gopsutil's seconds since boot into a Duration. The seconds
// are a uint64 and a Duration is nanoseconds in an int64, so past 2^63/1e9
// of them — 292 years — the product wraps negative; a machine claiming to be
// up that long is capped there rather than reported as booting in the
// future.
func uptimeOf(secs uint64) time.Duration {
	const most = uint64(math.MaxInt64 / int64(time.Second))
	if secs > most {
		secs = most
	}
	return time.Duration(secs) * time.Second
}

func runHost(ctx context.Context, _ plugin.Request) (view.View, error) {
	info, err := hostInfo(ctx)
	if err != nil {
		return nil, view.Errorf("sys.host.read", "reading host info: %v", err)
	}
	var pairs []view.Pair
	add := func(key, value string) {
		if strings.TrimSpace(value) != "" {
			pairs = append(pairs, view.Pair{Key: key, Value: value})
		}
	}
	if strings.TrimSpace(info.Hostname) != "" {
		pairs = append(pairs, view.Pair{Key: "hostname", Value: info.Hostname, Status: view.GradePlain})
	}
	add("os", osLine(info))
	add("kernel", info.KernelVersion)
	if info.Uptime > 0 {
		add("uptime", format.Uptime(uptimeOf(info.Uptime)))
	}
	if info.Procs > 0 {
		add("procs", fmt.Sprintf("%d", info.Procs))
	}
	if ips := hostAddrs(); len(ips) > 0 {
		add("addresses", strings.Join(ips, ", "))
	}
	return view.KeyValue{Pairs: pairs}, nil
}

// hostInfo is host.InfoWithContext without the host id, and with each piece
// allowed to fail on its own.
//
// **The answer used to be all or nothing over a field nothing here shows.**
// InfoWithContext reads the host id last, on macOS by running ioreg, which
// lives in /usr/sbin and is found through PATH. Under cron, launchd or a bare
// environment it is not found, and the whole call came back as an error, so
// `sys host` said "getting host ID: exec: ioreg: executable file not found"
// and printed nothing of the hostname, the kernel or the uptime it had read
// fine — and `sys overview` lost its host line with no word of why. The id is
// not displayed anywhere, so it is not read; and a piece that cannot be read
// (the platform's version comes from sw_vers, also through PATH) leaves its
// row out rather than the page. The call fails only when none of the pieces
// could be read, which is a host there is nothing to say about.
func hostInfo(ctx context.Context) (*host.InfoStat, error) {
	info := &host.InfoStat{OS: runtime.GOOS}
	var first error
	keep := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	var err error
	info.Hostname, err = os.Hostname()
	keep(err)
	info.Platform, info.PlatformFamily, info.PlatformVersion, err = host.PlatformInformationWithContext(ctx)
	keep(err)
	info.KernelVersion, err = host.KernelVersionWithContext(ctx)
	keep(err)
	info.KernelArch, err = host.KernelArch()
	keep(err)
	info.Uptime, err = host.UptimeWithContext(ctx)
	keep(err)
	pids, err := process.PidsWithContext(ctx)
	keep(err)
	info.Procs = uint64(len(pids))
	if info.Hostname == "" && info.Platform == "" && info.KernelVersion == "" && info.Uptime == 0 {
		if first == nil {
			first = errors.New("nothing readable")
		}
		return nil, first
	}
	return info, nil
}

// osLine is the platform, its version and the architecture, as far as each
// could be read.
func osLine(info *host.InfoStat) string {
	line := strings.TrimSpace(info.Platform + " " + info.PlatformVersion)
	if info.KernelArch != "" {
		line = strings.TrimSpace(line + " (" + info.KernelArch + ")")
	}
	return line
}

// hostAddrs returns up to four non-loopback unicast addresses, IPv4 first —
// the first question anyone asks a host.
func hostAddrs() []string {
	ifaces, err := stdnet.Interfaces()
	if err != nil {
		return nil
	}
	var v4, v6 []string
	for _, iface := range ifaces {
		if iface.Flags&stdnet.FlagUp == 0 || iface.Flags&stdnet.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*stdnet.IPNet)
			if !ok || ipnet.IP.IsLinkLocalUnicast() {
				continue
			}
			if ip4 := ipnet.IP.To4(); ip4 != nil {
				v4 = append(v4, ip4.String())
			} else {
				v6 = append(v6, ipnet.IP.String())
			}
		}
	}
	out := append(v4, v6...)
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

// virtualMemory is how sys.ps reads the machine's memory, a var so a test can
// count the reads.
var virtualMemory = mem.VirtualMemoryWithContext

// processUIDs, processStart and lookupUID are how sys.ps reads whose a process
// is and since when it runs, vars so a test can count the reads and give the
// answers a machine does not give on demand.
var (
	processUIDs = func(ctx context.Context, p *process.Process) ([]uint32, error) {
		return p.UidsWithContext(ctx)
	}
	processStart = func(ctx context.Context, p *process.Process) (int64, error) {
		return p.CreateTimeWithContext(ctx)
	}
	lookupUID = user.LookupId
)

func runPS(ctx context.Context, req plugin.Request) (view.View, error) {
	limit := req.Int("limit")
	if limit <= 0 {
		limit = 15
	}
	sortBy := req.String("sort")
	if sortBy == "" {
		sortBy = "cpu"
	}
	if sortBy != "cpu" && sortBy != "mem" {
		return nil, view.Errorf("sys.ps.badsort", "unknown sort %q", sortBy).
			WithHint(req.Surface().InputName("sort") + " takes cpu or mem").WithInput("sort")
	}
	procs, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return nil, view.Errorf("sys.ps.list", "listing processes: %v", err)
	}
	type row struct {
		proc *process.Process
		name string
		cpu  float64
		mem  float32
		rss  uint64
	}
	rows := make([]row, 0, len(procs))
	unread := 0
	// The machine's total once for the listing, and each process's memory
	// once. gopsutil's MemoryPercent reads both itself, so asking it for the
	// share and then for the resident size read the total once per process
	// and every process twice: on a host of 800 processes, 800 sysctl calls
	// or /proc/meminfo parses and 1600 process reads, all before the CPU
	// window opens, at every refresh of a ps tile. A total that cannot be read
	// gives every row no share, as MemoryPercent did then.
	var machine uint64
	if vm, err := virtualMemory(ctx); err == nil && vm != nil {
		machine = vm.Total
	}
	for _, p := range procs {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		name, err := p.NameWithContext(ctx)
		if err != nil {
			// A process that exited between the listing and this read is
			// gone and says nothing; one this user may not read is a row
			// missing from a table that reports a Total. The two are the
			// same no-op here and cannot be told apart from the outside,
			// so they are counted together and reported as what they are:
			// entries this could not account for.
			unread++
			continue
		}
		r := row{proc: p, name: name}
		if mi, err := p.MemoryInfoWithContext(ctx); err == nil && mi != nil {
			r.rss = mi.RSS
			if machine > 0 {
				r.mem = float32(100 * float64(mi.RSS) / float64(machine))
			}
		}
		if taskUnreadable(runtime.GOOS, r.rss) {
			unread++
			continue
		}
		rows = append(rows, r)
	}
	readable := make([]*process.Process, len(rows))
	for i, r := range rows {
		readable[i] = r.proc
	}
	use, gone, err := recentCPU(ctx, readable, cpuSpent, cpuWindow)
	if err != nil {
		return nil, err
	}
	kept := rows[:0]
	for _, r := range rows {
		if gone[r.proc.Pid] {
			unread++
			continue
		}
		r.cpu = use[r.proc.Pid]
		kept = append(kept, r)
	}
	rows = kept
	if sortBy == "mem" {
		sort.Slice(rows, func(i, j int) bool { return rows[i].rss > rows[j].rss })
	} else {
		sort.Slice(rows, func(i, j int) bool { return rows[i].cpu > rows[j].cpu })
	}
	total := len(rows)
	if len(rows) > limit {
		rows = rows[:limit]
	}
	t := view.Table{Columns: psColumns(), Total: total}
	// Asked here and not with the rest: nothing ranks by either, so only a
	// row that is shown is asked. The listing has read every start already and
	// kept it, so it is the user that costs a read a row.
	names := map[uint32]string{}
	for _, r := range rows {
		t.Add(view.Count(r.proc.Pid), view.Plain(r.name),
			view.Number(fmt.Sprintf("%.1f", r.cpu), r.cpu),
			view.Number(fmt.Sprintf("%.1f", r.mem), float64(r.mem)),
			view.Bytes(r.rss),
			processUser(ctx, r.proc, names),
			processStarted(ctx, r.proc))
	}
	if unread > 0 {
		t.Warnings = append(t.Warnings, unreadProcesses(unread, total+unread))
	}
	return t, nil
}

// psColumns are the process table's columns. A process is read by its name and
// keyed by its PID, so a block drawn for a narrow terminal is headed by the
// name, with the PID after it.
func psColumns() []view.Column {
	return []view.Column{
		{Name: "PID", Kind: view.KindNumber, Role: view.RoleID},
		{Name: "Name", Role: view.RoleTitle},
		// Percent rather than KindUsage: a process's CPU% is per core, so
		// 340% is four busy threads rather than a machine three times
		// over its limit, and there is no capacity here for a percentage
		// to be a share of.
		{Name: "CPU%", Kind: view.KindPercent},
		{Name: "Mem%", Kind: view.KindPercent},
		{Name: "RSS", Kind: view.KindBytes},
		// What a narrow terminal gives up, the age first: the use is what
		// the table is ranked by, and whose it is comes next after that.
		{Name: "User", Priority: 1},
		{Name: "Started", Kind: view.KindTimestamp, Priority: 2},
	}
}

// processUser is the account a process runs as, by name, or by number where
// the machine has no name for it (a container run as an arbitrary uid), and
// nothing where its uid cannot be read, as of one that ended since it was
// listed.
//
// **The effective uid, not the real one.** Both systems list real, effective
// and saved in that order, and gopsutil's Username takes the first: a process
// that sudo or a setuid bit raised to root would read as the person who
// started it, where ps and top say root, and root is what it can touch.
//
// names holds what this listing has looked up already. Most rows share an
// owner or two, and on a machine whose accounts come from a directory a lookup
// is a question to another host.
func processUser(ctx context.Context, p *process.Process, names map[uint32]string) view.Cell {
	uids, err := processUIDs(ctx, p)
	if err != nil || len(uids) < 2 {
		return view.Plain("")
	}
	uid := uids[1]
	name, known := names[uid]
	if !known {
		name = strconv.FormatUint(uint64(uid), 10)
		if u, err := lookupUID(name); err == nil && u.Username != "" {
			name = u.Username
		}
		names[uid] = name
	}
	return view.Plain(name)
}

// processStarted is since when a process runs, said as how long ago and valued
// as the moment, or nothing where it cannot be read. A zero is nothing read
// rather than 1970.
func processStarted(ctx context.Context, p *process.Process) view.Cell {
	ms, err := processStart(ctx, p)
	if err != nil || ms <= 0 {
		return view.Plain("")
	}
	return view.Ago(time.UnixMilli(ms))
}

// unreadProcesses is the one line under the process table about the ones it
// could not rank: a count and who they usually are, in a sentence short enough
// to be a footnote, since on a machine with another user's processes on it —
// every Mac, every shared host — it is there on every run.
//
// **It is still said, and in every format, because a shorter list reads as the
// whole of a smaller thing** (partialWarning says why at length). What changed
// is how it is said. It used to be the "could not be read, so they are missing
// from this table" warning that a failing listing gets, headed "partial" over
// the table, for a condition nobody can act on: those processes are not this
// account's to read, and the ranking is of the ones it can. So it is Advisory,
// which a surface heads as a note rather than as a gap, and the long
// explanation of why moved to the capability's description, where it is read
// once and not on every run.
func unreadProcesses(unread, all int) view.Error {
	return view.Error{
		Code: "sys.ps.unread",
		Message: fmt.Sprintf("%d of %s not shown: owned by other users, or gone during the scan",
			unread, format.CountOf(all, "process")),
		Advisory: true,
	}
}

// recentCPU measures what each process spent on the CPU over one window, in
// percent of one core, from two readings of its running total taken window
// apart. gone holds the processes read the first time and not the second:
// they exited during the window, and a use for them would be a guess.
//
// **Two readings, because one can only give an average since the process
// started.** gopsutil's CPUPercent, which this replaced, is exactly that: the
// CPU time spent so far over the seconds since creation. A process that sat
// idle for a minute and has been spinning a core since read 14% while ps
// said 100, ranked below processes that were busy once and have been idle
// ever since — and the top row was rta itself, a process a second old whose
// every moment so far was its own start-up. "Top processes by CPU" is a
// question about now, the one somebody asks while the fan is loud.
//
// The window is cpuWindow, the one every other usage figure on this page is
// measured over, and one window for the whole table rather than one per
// process, so the cost is 200ms and not 200ms times the process count. Each
// process's use is divided by the time between its own two readings rather
// than by the window alone: the passes themselves take time, and a reading
// taken late in the first pass is taken late in the second too.
//
// A process whose first reading fails is left out of use, and its row reads
// 0, as CPUPercent's error did.
func recentCPU(ctx context.Context, procs []*process.Process,
	spent func(context.Context, *process.Process) (float64, error),
	window time.Duration) (use map[int32]float64, gone map[int32]bool, err error) {
	type reading struct {
		spent float64
		at    time.Time
	}
	before := make(map[int32]reading, len(procs))
	for _, p := range procs {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if s, err := spent(ctx, p); err == nil {
			before[p.Pid] = reading{spent: s, at: time.Now()}
		}
	}
	if err := sleep(ctx, window); err != nil {
		return nil, nil, err
	}
	use = make(map[int32]float64, len(before))
	gone = map[int32]bool{}
	for _, p := range procs {
		b, ok := before[p.Pid]
		if !ok {
			continue
		}
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		s, err := spent(ctx, p)
		if err != nil {
			gone[p.Pid] = true
			continue
		}
		// Clamped at zero: a running total only grows, and one that shrank
		// is a pid the kernel handed to a new process inside the window.
		if wall := time.Since(b.at).Seconds(); wall > 0 {
			use[p.Pid] = math.Max(0, (s-b.spent)/wall*100)
		}
	}
	return use, gone, nil
}

// taskUnreadable reports whether a process's usage figures, as goos reads
// them, are zeros standing in for a read that failed rather than usage.
//
// **On macOS another user's process reads as idle and empty, not as
// unreadable.** gopsutil fills its CPU time and its resident size from
// proc_pidinfo, which the kernel refuses for a process this user does not
// own, and discards that refusal: the call returns zeros and no error. So
// every root and system-account process came out 0.0% CPU and 0 B, 144 of
// 722 rows on a developer machine, ranked last in a table sorted by use.
// The one spinning a core, PerfPowerServices at 104% by ps, was among them,
// under a warning that counted 86 other processes as unreadable and so read
// as though the rest were accurate.
//
// No process that exists has nothing resident, so on macOS a resident size
// of zero is that refusal, and the row is counted with the processes that
// could not be read rather than shown as idle. Only on macOS: on Linux the
// same figures come from /proc, which every user may read, and a kernel
// thread's resident size really is zero.
func taskUnreadable(goos string, rss uint64) bool { return goos == "darwin" && rss == 0 }

// cpuSpent is the CPU time a process has used so far, user and system, in
// seconds — what ps's %cpu is made of. Not TimesStat.Total, which on Linux
// adds the time the process spent waiting on block I/O: waiting is not
// running, and a process stalled on a slow disk would rank as a busy one.
func cpuSpent(ctx context.Context, p *process.Process) (float64, error) {
	t, err := p.TimesWithContext(ctx)
	if err != nil {
		return 0, err
	}
	return t.User + t.System, nil
}

// partialWarning is what a listing on this page adds when it could not read
// some of what it was asked about.
//
// **A shorter list is indistinguishable from the whole of a smaller thing.**
// Every listing here walks something the operating system may refuse in
// part — another user's process, a mount that has gone away, a sensor that
// needs privileges — and each one used to drop the unreadable entries and
// present the remainder with a Total, which reads as the complete set. On
// this machine that is 44 processes of 778, silently missing from the table
// somebody opened to find what is running.
//
// A count rather than a list of names: the names are exactly what could not
// be read, and on a busy machine the number is the actionable part.
func partialWarning(code, what, why string, skipped int) view.Error {
	e := view.Error{
		Code:    code,
		Message: fmt.Sprintf("%s could not be read, so they are missing from this table", format.CountOf(skipped, what)),
	}
	if why != "" {
		e.Hint = why
	}
	return e
}

func runTemp(ctx context.Context, _ plugin.Request) (view.View, error) {
	temps, err := sensors.TemperaturesWithContext(ctx)
	if err != nil && len(temps) == 0 {
		return nil, view.Errorf("sys.temp.unavailable", "reading sensors: %v", err).
			WithHint("sensor access is platform-dependent; on macOS it may need elevated privileges")
	}
	// gopsutil aggregates per-device failures into one error and still hands
	// back the devices it *did* read, so a non-nil error beside a non-empty
	// slice is the partial case — which was discarded, leaving the sensors
	// that answered looking like the whole set.
	partial := err
	t := view.Table{Columns: []view.Column{
		{Name: "Sensor"},
		{Name: "°C", Kind: view.KindNumber},
		{Name: "Status", Kind: view.KindStatus},
	}}
	for _, s := range temps {
		if s.Temperature <= 0 {
			continue // dead or unreadable probe
		}
		status := "ok"
		switch {
		case s.Critical > 0 && s.Temperature >= s.Critical:
			status = "ERROR critical"
		case s.High > 0 && s.Temperature >= s.High:
			status = "WARN high"
		case s.Temperature >= 85:
			status = "WARN high"
		}
		t.Add(view.Plain(s.SensorKey), view.Number(fmt.Sprintf("%.0f", s.Temperature), s.Temperature), view.Plain(status))
	}
	if len(t.Rows) == 0 {
		return nil, view.Errorf("sys.temp.none", "no readable temperature sensors").
			WithHint("sensor access is platform-dependent; on macOS it may need elevated privileges")
	}
	t.Total = len(t.Rows)
	if partial != nil {
		t.Warnings = append(t.Warnings, view.Error{
			Code:    "sys.temp.partial",
			Message: "some sensors could not be read, so they are missing from this table",
			Hint:    "sensor access is platform-dependent; on macOS it may need elevated privileges — " + partial.Error(),
		})
	}
	return t, nil
}
