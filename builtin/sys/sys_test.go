package sys

import (
	"context"
	"errors"
	"math"
	"os"
	"os/user"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/process"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestPluginIsValid(t *testing.T) {
	if err := Plugin().Validate(); err != nil {
		t.Fatalf("sys plugin invalid: %v", err)
	}
}

func TestAllCapabilitiesAreReadIdempotent(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		if c.Safety != plugin.Read || !c.Idempotent {
			t.Errorf("%s: sys capabilities must be read + idempotent", c.ID)
		}
	}
}

// TestCapabilitiesReturnWellFormedViews runs each capability against the real
// host and asserts view shape, not values (values are machine-dependent).
func TestCapabilitiesReturnWellFormedViews(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, c := range Plugin().Capabilities {
		t.Run(c.ID, func(t *testing.T) {
			req := plugin.NewRequest(map[string]any{"limit": 5}, false, false)
			v, err := c.Run(ctx, req)
			if err != nil {
				// Sensors are platform-dependent: a coded, hinted error is
				// the contract-correct outcome where none are readable.
				if c.ID == "sys.temp" {
					ve := view.AsError(err, "x")
					if ve.Hint == "" || ve.Code == "x" {
						t.Fatalf("sys.temp must fail coded+hinted, got %+v", ve)
					}
					t.Skipf("no sensors here: %v", ve.Message)
				}
				t.Fatalf("run: %v", err)
			}
			switch tv := v.(type) {
			case view.KeyValue:
				if len(tv.Pairs) == 0 {
					t.Error("empty KeyValue")
				}
				for _, p := range tv.Pairs {
					if p.Key == "" || p.Value == "" {
						t.Errorf("empty pair: %+v", p)
					}
				}
			case view.Table:
				if len(tv.Columns) == 0 {
					t.Error("table without columns")
				}
				for _, row := range tv.Rows {
					if len(row) != len(tv.Columns) {
						t.Errorf("row width %d != %d columns", len(row), len(tv.Columns))
					}
				}
			default:
				t.Errorf("unexpected view type %q", view.TypeOf(v))
			}
		})
	}
}

// The per-core shares are tick ratios, and a ratio is not a round number:
// 59.999999976716936 reached an agent as it is, fourteen times over, though a
// screen shows one decimal and the host-wide usage line says one. The points
// are rounded to the tenth of a percent at the source, which is what every
// surface draws, so no format carries the noise.
func TestCoreChartPointsAreRoundedToATenthOfAPercent(t *testing.T) {
	chart := coresChart(cpuSample{perCore: []float64{59.999999976716936, 100, 0, 12.34000001, 73.68421051019179}})
	var got []float64
	for _, s := range chart.Series {
		if len(s.Points) != 1 {
			t.Fatalf("%s holds %d points, want one", s.Name, len(s.Points))
		}
		got = append(got, s.Points[0])
	}
	if want := []float64{60, 100, 0, 12.3, 73.7}; !slices.Equal(got, want) {
		t.Errorf("points = %v, want %v", got, want)
	}
	if chart.Series[0].Name != "core0" || chart.Max != 100 || chart.Unit != "%" || chart.Kind != view.ChartBar {
		t.Errorf("the chart changed shape: %+v", chart)
	}
}

func TestCPUCoresChart(t *testing.T) {
	v, err := runCPU(context.Background(), plugin.NewRequest(map[string]any{"cores": true}, false, false))
	if err != nil {
		t.Fatal(err)
	}
	chart, ok := v.(view.Chart)
	if !ok {
		t.Fatalf("want Chart, got %s", view.TypeOf(v))
	}
	if chart.Kind != view.ChartBar || len(chart.Series) == 0 {
		t.Errorf("chart = %+v", chart)
	}
	// The 0-100 scale is a property of the chart, not of each core: the cores
	// share one axis, so a per-series scale could only ever be a promise the
	// renderer had to break.
	if chart.Max != 100 {
		t.Errorf("per-core usage must be drawn on a fixed 0-100 scale, got Max=%v", chart.Max)
	}
	for _, s := range chart.Series {
		if len(s.Points) != 1 {
			t.Errorf("a bar series is one value: %+v", s)
		}
	}
}

func TestPSRespectsLimit(t *testing.T) {
	ctx := context.Background()
	v, err := runPS(ctx, plugin.NewRequest(map[string]any{"limit": 3}, false, false))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) > 3 {
		t.Errorf("limit ignored: %d rows", len(tbl.Rows))
	}
	if tbl.Total < len(tbl.Rows) {
		t.Errorf("Total %d < rows %d", tbl.Total, len(tbl.Rows))
	}
}

// sys.ps ranked by gopsutil's CPUPercent, the CPU time spent since a process
// started over the seconds since then: a process idle for a minute and
// spinning a core since read 14% while ps said 100, below processes busy
// once and idle ever since. The use is what each process spent over the
// window, so a large total that did not move reads 0 and a small one that
// did reads what it spent.
func TestPSMeasuresCPUOverTheWindowNotSinceTheProcessStarted(t *testing.T) {
	const window = 100 * time.Millisecond
	busyOnce, busyNow, unreadable, exited := &process.Process{Pid: 1}, &process.Process{Pid: 2},
		&process.Process{Pid: 3}, &process.Process{Pid: 4}
	reads := map[int32]int{}
	// busyNow has had a core to itself since the test began, so what it has
	// spent is the time since then: what it spent between its two readings
	// is the time between them, however long a loaded machine made the
	// window.
	started := time.Now()
	spent := func(_ context.Context, p *process.Process) (float64, error) {
		reads[p.Pid]++
		switch {
		case p == busyOnce && reads[p.Pid] == 2:
			// The second pass reaching busyNow a window late, as one slowed
			// by a loaded machine does.
			time.Sleep(window)
			return 5000, nil
		case p == busyOnce:
			return 5000, nil
		case p == busyNow:
			return 1 + time.Since(started).Seconds(), nil
		case p == exited && reads[p.Pid] == 1:
			return 30, nil
		}
		return 0, errors.New("no such process")
	}
	use, gone, err := recentCPU(context.Background(),
		[]*process.Process{busyOnce, busyNow, unreadable, exited}, spent, window)
	if err != nil {
		t.Fatal(err)
	}
	if got := use[busyOnce.Pid]; got != 0 {
		t.Errorf("a process that spent nothing in the window reads %.1f%%, want 0", got)
	}
	// A whole core over the time between its own two readings, and not over
	// the window alone: divided by the window, the late second pass read as
	// two cores. The margin is for a pause between a reading and its
	// timestamp, not for the window, whose length this does not depend on.
	if got := use[busyNow.Pid]; got < 80 || got > 120 {
		t.Errorf("a process on a core the whole time reads %.1f%%, want close to 100", got)
	}
	if _, ok := use[unreadable.Pid]; ok || gone[unreadable.Pid] {
		t.Errorf("a process unreadable from the start has a use or is gone: %v, %v", use, gone)
	}
	if !gone[exited.Pid] {
		t.Errorf("a process that stopped answering inside the window is not reported gone: %v", gone)
	}
}

// On macOS another user's process read as 0.0% and 0 B — gopsutil discards
// the kernel's refusal and returns zeros — so a root process spinning a core
// ranked last, under a warning that implied the rest were accurate. Nothing
// that runs has nothing resident, so there a zero is the refusal; on Linux a
// kernel thread's zero is real.
func TestAZeroFromARefusedReadIsNotShownAsIdle(t *testing.T) {
	for _, tc := range []struct {
		goos string
		rss  uint64
		want bool
	}{
		{"darwin", 0, true},
		{"darwin", 4096, false},
		{"linux", 0, false},
	} {
		if got := taskUnreadable(tc.goos, tc.rss); got != tc.want {
			t.Errorf("taskUnreadable(%s, %d) = %v, want %v", tc.goos, tc.rss, got, tc.want)
		}
	}
	if runtime.GOOS != "darwin" {
		return
	}
	v, err := runPS(context.Background(), plugin.NewRequest(map[string]any{"limit": 1000}, false, false))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range v.(view.Table).Rows {
		if row[4] == "0 B" {
			t.Errorf("a process read as nothing resident is listed as idle: %v", row)
		}
	}
}

func TestLoadIsNormalizedPerCore(t *testing.T) {
	v, err := runLoad(context.Background(), plugin.NewRequest(nil, false, false))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range v.(view.KeyValue).Pairs {
		if !strings.Contains(p.Value, "/core") {
			t.Errorf("%s not normalized: %q", p.Key, p.Value)
		}
	}
}

func TestDiskFiltersNoiseAndHasStatus(t *testing.T) {
	v, err := runDisk(context.Background(), plugin.NewRequest(nil, false, false))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	for _, row := range tbl.Rows {
		if pseudoFS[row[1]] || systemVolume(row[0]) {
			t.Errorf("noise row leaked through default filter: %v", row)
		}
	}
	if got := tbl.Columns[len(tbl.Columns)-1].Kind; got != view.KindStatus {
		t.Errorf("last column kind = %q, want status", got)
	}
	for _, row := range tbl.Rows {
		status := row[len(row)-1]
		if status != "ok" && status != "read-only" && !strings.HasPrefix(status, "WARN") && !strings.HasPrefix(status, "ERROR") {
			t.Errorf("unexpected status %q", status)
		}
	}
}

func TestUsageStatus(t *testing.T) {
	tests := []struct {
		pct  float64
		want string
	}{
		{10, "ok"}, {79.9, "ok"}, {80, "WARN >80%"}, {90, "ERROR >90%"},
	}
	for _, tt := range tests {
		if got := usageStatus(tt.pct); got != tt.want {
			t.Errorf("usageStatus(%v) = %q, want %q", tt.pct, got, tt.want)
		}
	}
}

// `sys disk` says the same thing twice about one mount: a Use% the renderer
// grades by colour, and a Status column carrying the band as a word — the
// half that survives a pipe, a --no-color terminal and --output json.
//
// Twice is right; disagreeing is not. A row reading "ok" in green beside a
// figure the renderer painted amber is the failure x509check exists to have
// stopped happening about certificates, so this walks the boundaries and both
// sides of each rather than trusting that two lists of numbers stay equal.
func TestTheStatusWordAndTheColourAgreeAboutTheSameDisk(t *testing.T) {
	// The fractions matter more than the round numbers: the cell is printed to
	// whole percent and the word used to be graded from the reading behind it,
	// so 79.6 is exactly where the two came apart.
	for _, pct := range []float64{0, 50, 79.4, 79.6, view.UsageWarn, 84.9, 89.4,
		89.6, view.UsageBad, 99.9, 100} {
		cell, status := diskUsage(pct)
		word := view.GradeOf(status)
		colour := view.Table{Columns: []view.Column{{Name: "Use%", Kind: view.KindUsage}}, Rows: [][]string{{cell}}}.Grade(0, 0)
		if word != colour {
			t.Errorf("at %.1f%%: %q classifies %v and the cell %q classifies %v",
				pct, status, word, cell, colour)
		}
	}
}

// The Use% column declares the kind that makes the colour happen, and the
// Status column beside it the one that makes the word happen. Swapping either
// silently removes half the signal.
func TestTheDiskColumnsDeclareTheKindsThatGradeThem(t *testing.T) {
	v, err := runDisk(context.Background(), plugin.NewRequest(map[string]any{}, false, false))
	if err != nil {
		t.Skipf("no readable filesystem here: %v", err)
	}
	tbl, ok := v.(view.Table)
	if !ok {
		t.Fatalf("disk view = %T", v)
	}
	kinds := map[string]view.ColumnKind{}
	for _, c := range tbl.Columns {
		kinds[c.Name] = c.Kind
	}
	if kinds["Use%"] != view.KindUsage {
		t.Errorf("Use%% is %q, want usage — nothing else colours it", kinds["Use%"])
	}
	if kinds["Status"] != view.KindStatus {
		t.Errorf("Status is %q, want status", kinds["Status"])
	}
}

func TestPSSortValidation(t *testing.T) {
	_, err := runPS(context.Background(), plugin.NewRequest(map[string]any{"limit": 3, "sort": "disk"}, false, false))
	ve := view.AsError(err, "x")
	if ve.Code != "sys.ps.badsort" || ve.Hint == "" {
		t.Errorf("want sys.ps.badsort with hint, got %+v", ve)
	}
	// It is a refusal of that one input, and names it as sys.ps declares it, so
	// a form opens again on the box.
	var ps plugin.Capability
	for _, c := range Plugin().Capabilities {
		if c.ID == "sys.ps" {
			ps = c
		}
	}
	if f, ok := ps.ErrorInput(ve); !ok || f.Name != "sort" {
		t.Errorf("sys.ps.badsort names the input %q, want sort, which sys.ps declares", ve.Input)
	}
	// Empty sort defaults to cpu (handlers may be called without CLI defaults).
	if _, err := runPS(context.Background(), plugin.NewRequest(map[string]any{"limit": 1}, false, false)); err != nil {
		t.Errorf("empty sort should default to cpu: %v", err)
	}
}

// The machine's memory is read once for a listing, and each process's once.
// gopsutil's MemoryPercent reads both itself, so asking it and then for the
// resident size read the machine's total once per process and every process
// twice: 800 sysctl calls or /proc/meminfo parses, and 1600 process reads,
// before the CPU window had begun, on every refresh of a ps tile.
//
// Counting the reads through virtualMemory alone would not see MemoryPercent
// come back, since gopsutil reads the total inside it without passing through
// the var. So the total the var hands over is one no machine has, a single
// byte: a share worked out from it is over 100% for every process holding
// any memory, and a share MemoryPercent worked out from the real total is not.
func TestPSReadsTheMachinesMemoryOncePerListing(t *testing.T) {
	var reads atomic.Int32
	old := virtualMemory
	virtualMemory = func(context.Context) (*mem.VirtualMemoryStat, error) {
		reads.Add(1)
		return &mem.VirtualMemoryStat{Total: 1}, nil
	}
	t.Cleanup(func() { virtualMemory = old })

	v, err := runPS(context.Background(), plugin.NewRequest(map[string]any{"limit": 1000, "sort": "mem"}, false, false))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if n := reads.Load(); n != 1 {
		t.Errorf("the machine's memory was read %d times for one listing of %d processes, want once", n, tbl.Total)
	}
	fromTheListingsTotal := 0
	for _, row := range tbl.Rows {
		share, err := strconv.ParseFloat(row[3], 64)
		if err != nil {
			t.Fatalf("Mem%% = %q: %v", row[3], err)
		}
		if share > 0 && share <= 100 {
			t.Fatalf("process %s holds %s%% of the machine: a share of a total read another way than the listing's",
				row[0], row[3])
		}
		if share > 100 {
			fromTheListingsTotal++
		}
	}
	if fromTheListingsTotal == 0 {
		t.Errorf("no process in the listing of %d held any memory, so no share was worked out", len(tbl.Rows))
	}
}

// A machine whose total could not be read gives no share, rather than a
// division by nothing.
func TestPSGivesNoMemoryShareWhenTheTotalIsUnknown(t *testing.T) {
	old := virtualMemory
	virtualMemory = func(context.Context) (*mem.VirtualMemoryStat, error) { return nil, errors.New("unreadable") }
	t.Cleanup(func() { virtualMemory = old })

	v, err := runPS(context.Background(), plugin.NewRequest(map[string]any{"limit": 5, "sort": "mem"}, false, false))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range v.(view.Table).Rows {
		if row[3] != "0.0" {
			t.Errorf("Mem%% = %q with no total to divide by, want 0.0", row[3])
		}
	}
}

func TestPSHasRSSColumn(t *testing.T) {
	v, err := runPS(context.Background(), plugin.NewRequest(map[string]any{"limit": 3, "sort": "mem"}, false, false))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if rss := tbl.Columns[column(t, tbl, "RSS")]; rss.Kind != view.KindBytes {
		t.Errorf("RSS column wrong: %+v", rss)
	}
}

// loadedAt is when this test binary set itself up, moments after its process
// started.
var loadedAt = time.Now()

func column(t *testing.T, tbl view.Table, name string) int {
	t.Helper()
	i := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == name })
	if i < 0 {
		t.Fatalf("no %s column in %+v", name, tbl.Columns)
	}
	return i
}

func TestPSSaysWhoseAProcessIsAndSinceWhen(t *testing.T) {
	// A limit no machine reaches, so this process is not cut off the end.
	v, err := runPS(context.Background(), plugin.NewRequest(map[string]any{"limit": math.MaxInt32, "sort": "mem"}, false, false))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	owner, started := column(t, tbl, "User"), column(t, tbl, "Started")
	pid := strconv.Itoa(os.Getpid())
	row := slices.IndexFunc(tbl.Rows, func(r []string) bool { return r[0] == pid })
	if row < 0 {
		t.Fatalf("this process is not among the %d rows", len(tbl.Rows))
	}
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	if got := tbl.Rows[row][owner]; got != me.Username {
		t.Errorf("User = %q, want %q", got, me.Username)
	}
	at, ok := view.TimeOf(tbl.Value(row, started))
	if !ok {
		t.Fatalf("Started %q has no moment behind it: %q", tbl.Rows[row][started], tbl.Value(row, started))
	}
	// A second either way: Linux counts from a boot time held in whole seconds.
	if at.Before(loadedAt.Add(-time.Minute)) || at.After(time.Now().Add(time.Second)) {
		t.Errorf("Started = %s, want the start of a test binary loaded at %s", at, loadedAt)
	}
	if text := tbl.Rows[row][started]; text != "just now" && !strings.HasSuffix(text, " ago") {
		t.Errorf("Started reads %q on a screen, want how long ago", text)
	}
}

// Whose it is and since when are what a narrow terminal gives up, the age
// before the owner; the name and the use are what the table is read for.
func TestPSGivesUpStartAndOwnerBeforeItsUse(t *testing.T) {
	tbl := view.Table{Columns: psColumns()}
	var given []string
	for _, i := range tbl.DropOrder() {
		given = append(given, tbl.Columns[i].Name)
	}
	if !slices.Equal(given, []string{"Started", "User"}) {
		t.Errorf("a narrow terminal gives up %v, want Started then User and nothing else", given)
	}
	if started := tbl.Columns[column(t, tbl, "Started")]; started.Kind != view.KindTimestamp {
		t.Errorf("Started is a %q column, want a timestamp", started.Kind)
	}
}

// answering replaces how ps reads whose a process is and since when it runs, for
// the answers a machine does not give on demand.
func answering(t *testing.T,
	uids func(context.Context, *process.Process) ([]uint32, error),
	start func(context.Context, *process.Process) (int64, error),
	lookup func(string) (*user.User, error),
) {
	t.Helper()
	oldUIDs, oldStart, oldLookup := processUIDs, processStart, lookupUID
	t.Cleanup(func() { processUIDs, processStart, lookupUID = oldUIDs, oldStart, oldLookup })
	processUIDs, processStart, lookupUID = uids, start, lookup
}

func listing(t *testing.T, limit int) view.Table {
	t.Helper()
	v, err := runPS(context.Background(), plugin.NewRequest(map[string]any{"limit": limit, "sort": "mem"}, false, false))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) == 0 {
		t.Fatal("no process listed")
	}
	return tbl
}

func TestPSAsksWhoseAndSinceWhenOnlyForTheRowsItShows(t *testing.T) {
	uids, starts := 0, 0
	readUIDs, readStart := processUIDs, processStart
	answering(t,
		func(ctx context.Context, p *process.Process) ([]uint32, error) { uids++; return readUIDs(ctx, p) },
		func(ctx context.Context, p *process.Process) (int64, error) { starts++; return readStart(ctx, p) },
		lookupUID)

	tbl := listing(t, 1)
	if uids != len(tbl.Rows) || starts != len(tbl.Rows) {
		t.Errorf("of %d processes with %d shown, asked whose %d times and since when %d times",
			tbl.Total, len(tbl.Rows), uids, starts)
	}
}

func TestPSNamesTheUserAProcessRunsAs(t *testing.T) {
	// Real, effective and saved, as both systems list them: a process its
	// caller raised to another account is that account's.
	const caller, runsAs = "1000", "4242"
	for name, tc := range map[string]struct {
		answer *user.User
		err    error
		want   string
	}{
		"by name":                    {answer: &user.User{Username: "orbit"}, want: "orbit"},
		"by number without one":      {err: user.UnknownUserIdError(4242), want: runsAs},
		"by number when it is empty": {answer: &user.User{}, want: runsAs},
	} {
		t.Run(name, func(t *testing.T) {
			var asked []string
			answering(t,
				func(context.Context, *process.Process) ([]uint32, error) { return []uint32{1000, 4242, 1000}, nil },
				processStart,
				func(uid string) (*user.User, error) {
					asked = append(asked, uid)
					if uid == caller {
						return &user.User{Username: "caller"}, nil
					}
					return tc.answer, tc.err
				})

			tbl := listing(t, 5)
			for _, row := range tbl.Rows {
				if got := row[column(t, tbl, "User")]; got != tc.want {
					t.Errorf("User = %q, want %q", got, tc.want)
				}
			}
			if !slices.Equal(asked, []string{runsAs}) {
				t.Errorf("looked up %v for %d rows of one user, want %s once", asked, len(tbl.Rows), runsAs)
			}
		})
	}
}

func TestPSLeavesEmptyWhatItCannotReadOfAProcess(t *testing.T) {
	refused := errors.New("operation not permitted")
	for name, tc := range map[string]struct {
		uids []uint32
		ms   int64
		err  error
	}{
		// With figures beside the error, which are not to be believed.
		"refused":               {uids: []uint32{0, 0, 0}, ms: 1, err: refused},
		"answered with nothing": {},
	} {
		t.Run(name, func(t *testing.T) {
			answering(t,
				func(context.Context, *process.Process) ([]uint32, error) { return tc.uids, tc.err },
				func(context.Context, *process.Process) (int64, error) { return tc.ms, tc.err },
				lookupUID)

			tbl := listing(t, 3)
			owner, started := column(t, tbl, "User"), column(t, tbl, "Started")
			for i, row := range tbl.Rows {
				if row[owner] != "" || row[started] != "" || tbl.Value(i, started) != "" {
					t.Errorf("User %q, Started %q (%q), want both empty", row[owner], row[started], tbl.Value(i, started))
				}
			}
			for _, w := range tbl.Warnings {
				if w.Code != "sys.ps.unread" {
					t.Errorf("warned %+v for a cell left empty", w)
				}
			}
		})
	}
}

// The reads as they are, of a pid no system hands out.
func TestAProcessThatIsGoneHasNoUserAndNoStart(t *testing.T) {
	gone := &process.Process{Pid: math.MaxInt32}
	if c := processUser(context.Background(), gone, map[uint32]string{}); c.Text != "" {
		t.Errorf("User = %q, want empty", c.Text)
	}
	if c := processStarted(context.Background(), gone); c.Text != "" || c.Value != "" {
		t.Errorf("Started = %q (%q), want empty", c.Text, c.Value)
	}
}

// TestOverviewGroupsSubsystems: the grouped view carries the verdict and one
// dense line per subsystem; the essentials must be present on any host running
// the tests.
func TestOverviewGroupsSubsystems(t *testing.T) {
	v, err := runOverview(context.Background(), plugin.NewRequest(nil, false, false))
	if err != nil {
		t.Fatal(err)
	}
	kv := v.(view.KeyValue)
	keys := map[string]string{}
	for _, p := range kv.Pairs {
		if _, dup := keys[p.Key]; dup {
			t.Errorf("duplicate overview line %q", p.Key)
		}
		keys[p.Key] = p.Value
	}
	for _, want := range []string{"status", "host", "cpu", "mem", "disk"} {
		if keys[want] == "" {
			t.Errorf("overview missing %q line (got %v)", want, keys)
		}
	}
	if !strings.Contains(keys["mem"], " of ") && !strings.Contains(keys["mem"], " / ") {
		t.Errorf("mem line not used and total: %q", keys["mem"])
	}
	if !strings.Contains(keys["cpu"], "cores") {
		t.Errorf("cpu line missing core count: %q", keys["cpu"])
	}
}

func TestLoadVerdict(t *testing.T) {
	tests := []struct {
		perCore float64
		want    string
	}{
		{0.2, "ok"}, {0.69, "ok"}, {0.7, "busy"}, {0.99, "busy"}, {1.0, "overloaded"},
	}
	for _, tt := range tests {
		if got := loadVerdict(tt.perCore); got != tt.want {
			t.Errorf("loadVerdict(%v) = %q, want %q", tt.perCore, got, tt.want)
		}
	}
}

// TestDetailedOverviewComposesCapabilities: the full-page report is built
// from other capabilities' views, so it carries several view types at once.
func TestDetailedOverviewComposesCapabilities(t *testing.T) {
	v, err := runOverview(context.Background(), plugin.NewRequest(map[string]any{"detail": true}, false, false))
	if err != nil {
		t.Fatal(err)
	}
	s, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("want Sections, got %s", view.TypeOf(v))
	}
	titles := map[string]string{}
	for _, item := range s.Items {
		if item.View == nil {
			t.Errorf("section %q has no view", item.Title)
			continue
		}
		titles[item.Key()] = view.TypeOf(item.View)
	}
	// Composition reuses the capabilities' own view types.
	if titles["host"] != "keyvalue" {
		t.Errorf("host section = %q, want keyvalue", titles["host"])
	}
	if titles["cpu"] != "chart" {
		t.Errorf("cpu section = %q, want chart (per-core bars)", titles["cpu"])
	}
	if titles["disk"] != "table" {
		t.Errorf("disk section = %q, want table", titles["disk"])
	}
	if titles["ps"] != "table" {
		t.Errorf("ps section = %q, want table", titles["ps"])
	}
	// The compact view stays a flat KeyValue for the tile.
	compact, err := runOverview(context.Background(), plugin.NewRequest(nil, false, false))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := compact.(view.KeyValue); !ok {
		t.Errorf("compact overview = %s, want keyvalue", view.TypeOf(compact))
	}
}

// **A shorter list is indistinguishable from the whole of a smaller thing.**
//
// This machine has processes this user may not read — 44 of 778 on the box
// this was written on — and every one of them was dropped from the table
// with the Total counted from what was left. Nothing said so, on the screen
// somebody opens to find what is running.
//
// Skipped where everything happens to be readable, which is the ordinary
// case in a root container: the fix is that an unreadable process is
// *reported*, not that one always exists. It is reported as a note — advisory,
// one short line with the count out of the whole — because the condition is
// the ordinary one on any machine with another user's processes on it.
func TestPSSaysHowManyProcessesItCouldNotRead(t *testing.T) {
	v, err := runPS(context.Background(), plugin.NewRequest(map[string]any{"limit": 5}, false, false))
	if err != nil {
		t.Fatal(err)
	}
	table, ok := v.(view.Table)
	if !ok {
		t.Fatalf("ps returned %s, want a Table", view.TypeOf(v))
	}
	if len(table.Warnings) == 0 {
		t.Skip("every process on this machine is readable, so there is nothing to report")
	}
	w := table.Warnings[0]
	if w.Code != "sys.ps.unread" {
		t.Errorf("code = %q, want sys.ps.unread", w.Code)
	}
	if !w.Advisory {
		t.Errorf("the note is not advisory, so a surface heads the table partial: %+v", w)
	}
	if w.Hint != "" || len(w.Message) > 80 {
		t.Errorf("the note is %q with hint %q, want one short line", w.Message, w.Hint)
	}
	// The count has to be a count, not "some": it is the difference between
	// the table in front of the reader and the machine behind it.
	if !regexp.MustCompile(`^\d+ of \d+ processes not shown`).MatchString(w.Message) {
		t.Errorf("message = %q, want how many of how many", w.Message)
	}
}

func TestTheProcessNoteCountsOutOfEveryProcessSeen(t *testing.T) {
	w := unreadProcesses(135, 456)
	if w.Message != "135 of 456 processes not shown: owned by other users, or gone during the scan" || !w.Advisory {
		t.Errorf("note = %+v", w)
	}
}

// statfsReading is what gopsutil makes of one statfs call, from figures in KiB
// as df -k prints them: used is what the volume itself holds (blocks less
// bfree), free is what may still be written (bavail), and the share is of the
// two. On APFS bfree and bavail are not the same number, which is the whole of
// how two volumes of one container can share a size and a free figure and
// differ in what they hold.
func statfsReading(totalKiB, usedKiB, availKiB uint64) *disk.UsageStat {
	u := &disk.UsageStat{Total: totalKiB << 10, Used: usedKiB << 10, Free: availKiB << 10}
	if u.Used+u.Free > 0 {
		u.UsedPercent = float64(u.Used) / float64(u.Used+u.Free) * 100
	}
	return u
}

// aMac is the mount table of a Mac on macOS 26 as getfsstat lists it, with
// each mount's reading taken from what df -k printed on the machine whose disk
// rta called 42% full while df called it 99% — plus an external drive, to show
// an ordinary volume is listed as it was.
func aMac() ([]disk.PartitionStat, map[string]*disk.UsageStat) {
	// One APFS container: every volume in it reads its size and its free space.
	const container, free = 971350180, 14709920
	return []disk.PartitionStat{
		{Device: "/dev/disk3s1s1", Mountpoint: "/", Fstype: "apfs", Opts: []string{"ro"}},
		{Device: "devfs", Mountpoint: "/dev", Fstype: "devfs"},
		{Device: "/dev/disk3s6", Mountpoint: "/System/Volumes/VM", Fstype: "apfs"},
		{Device: "/dev/disk3s2", Mountpoint: "/System/Volumes/Preboot", Fstype: "apfs"},
		{Device: "/dev/disk3s4", Mountpoint: "/System/Volumes/Update", Fstype: "apfs"},
		{Device: "/dev/disk1s2", Mountpoint: "/System/Volumes/xarts", Fstype: "apfs"},
		{Device: "/dev/disk1s1", Mountpoint: "/System/Volumes/iSCPreboot", Fstype: "apfs"},
		{Device: "/dev/disk1s3", Mountpoint: "/System/Volumes/Hardware", Fstype: "apfs"},
		{Device: "/dev/disk3s5", Mountpoint: "/System/Volumes/Data", Fstype: "apfs"},
		{Device: "map auto_home", Mountpoint: "/System/Volumes/Data/home", Fstype: "autofs"},
		{Device: "/dev/disk2s1", Mountpoint: "/System/Volumes/Update/SFR/mnt1", Fstype: "apfs"},
		{Device: "/dev/disk4s1", Mountpoint: "/Volumes/Backup", Fstype: "exfat"},
	}, map[string]*disk.UsageStat{
		"/":                               statfsReading(container, 12277244, free),
		"/dev":                            statfsReading(202, 202, 0),
		"/System/Volumes/VM":              statfsReading(container, 25166120, free),
		"/System/Volumes/Preboot":         statfsReading(container, 8908392, free),
		"/System/Volumes/Update":          statfsReading(container, 2232, free),
		"/System/Volumes/xarts":           statfsReading(512000, 6164, 492576),
		"/System/Volumes/iSCPreboot":      statfsReading(512000, 5740, 492576),
		"/System/Volumes/Hardware":        statfsReading(512000, 2660, 492576),
		"/System/Volumes/Data":            statfsReading(container, 907544608, free),
		"/System/Volumes/Data/home":       statfsReading(0, 0, 0),
		"/System/Volumes/Update/SFR/mnt1": statfsReading(5242836, 2495224, 2727220),
		"/Volumes/Backup":                 statfsReading(1000000000, 300000000, 700000000),
	}
}

// readingDisks points the package's disk reads at a mount table and its
// readings for the length of a test. A mount with no reading fails to stat, as
// one that went away between the listing and the read does.
func readingDisks(t *testing.T, machine func() ([]disk.PartitionStat, map[string]*disk.UsageStat)) {
	t.Helper()
	parts, readings := machine()
	oldPartitions, oldUsage := partitions, usage
	partitions = func(context.Context, bool) ([]disk.PartitionStat, error) { return slices.Clone(parts), nil }
	usage = func(_ context.Context, mount string) (*disk.UsageStat, error) {
		u, ok := readings[mount]
		if !ok {
			return nil, errors.New("no such file or directory")
		}
		reading := *u
		return &reading, nil
	}
	t.Cleanup(func() { partitions, usage = oldPartitions, oldUsage })
}

func mountsOf(tbl view.Table) []string {
	var mounts []string
	for _, row := range tbl.Rows {
		mounts = append(mounts, row[0])
	}
	return mounts
}

// **On a Mac, "/" is not the disk your files are on.** It is the sealed system
// snapshot, which statfs credits with the operating system alone, and the Data
// volume holding everything else was hidden on the belief that it shared "/"'s
// numbers. It shares the size and the free space and not the used, so
// `sys disk`, `sys overview` and the dashboard said "ok — 45% of /" of a disk
// df showed at 99%. The Data volume stands where "/" stood, under its own
// name, the figure df prints for it, everywhere the disk is read; the rest of
// /System/Volumes stays out of the way.
func TestOnAMacTheDiskIsTheDataVolumeNotTheSealedSystem(t *testing.T) {
	readingDisks(t, aMac)
	v, err := runDisk(context.Background(), plugin.NewRequest(nil, false, false))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if got, want := mountsOf(tbl), []string{"/System/Volumes/Data", "/Volumes/Backup"}; !slices.Equal(got, want) {
		t.Fatalf("sys disk lists %v, want %v", got, want)
	}
	if got, want := tbl.Rows[0][2:], []string{"926.4 GiB", "865.5 GiB", "14.0 GiB", "98%", "ERROR >90%"}; !slices.Equal(got, want) {
		t.Errorf("the Data volume reads %v, want %v: what df says of it", got, want)
	}
	if len(tbl.Warnings) != 0 {
		t.Errorf("warnings %+v for a table that read every mount", tbl.Warnings)
	}

	f := calm()
	f.disk = fullestDisk(context.Background())
	_, rows := rowsOf(t, f)
	if want := "fail — 98% of /System/Volumes/Data, 14.0 GiB free (865.5 of 926.4 GiB)"; rows["disk"] != want {
		t.Errorf("the overview's disk = %q, want %q", rows["disk"], want)
	}
	if want := "fail — 98% of /System/Volumes/Data"; rows["status"] != want {
		t.Errorf("the overview's status = %q, want %q", rows["status"], want)
	}
}

// --all is the raw table, as df prints it: the sealed root beside the Data
// volume, each with the figures statfs gives it. The root's have no share, since
// nothing is written to it and Data's row is the one that fills up.
func TestOnAMacAllStillListsTheSealedRootWithItsOwnFigures(t *testing.T) {
	readingDisks(t, aMac)
	v, err := runDisk(context.Background(), plugin.NewRequest(map[string]any{"all": true}, false, false))
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string][]string{}
	for _, row := range v.(view.Table).Rows {
		rows[row[0]] = row[2:]
	}
	for mount, want := range map[string][]string{
		"/":                    {"926.4 GiB", "11.7 GiB", "14.0 GiB", "", "read-only"},
		"/System/Volumes/Data": {"926.4 GiB", "865.5 GiB", "14.0 GiB", "98%", "ERROR >90%"},
	} {
		if !slices.Equal(rows[mount], want) {
			t.Errorf("--all reads %s as %v, want %v", mount, rows[mount], want)
		}
	}
}

// A Linux table has no Data volume, and is listed and graded as it was.
func TestALinuxDiskTableIsListedAsItWas(t *testing.T) {
	readingDisks(t, func() ([]disk.PartitionStat, map[string]*disk.UsageStat) {
		return []disk.PartitionStat{
			{Device: "/dev/nvme0n1p2", Mountpoint: "/", Fstype: "ext4"},
			{Device: "proc", Mountpoint: "/proc", Fstype: "proc"},
			{Device: "/dev/nvme0n1p3", Mountpoint: "/home", Fstype: "xfs"},
		}, map[string]*disk.UsageStat{
			"/":     statfsReading(100000000, 85000000, 15000000),
			"/proc": statfsReading(0, 0, 0),
			"/home": statfsReading(400000000, 100000000, 300000000),
		}
	})
	v, err := runDisk(context.Background(), plugin.NewRequest(nil, false, false))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := mountsOf(v.(view.Table)), []string{"/", "/home"}; !slices.Equal(got, want) {
		t.Errorf("sys disk lists %v, want %v", got, want)
	}
	if d := fullestDisk(context.Background()); d.err != nil || d.mount != "/" || math.Round(d.percent) != 85 {
		t.Errorf("fullest disk = %+v, want / at 85%%", d)
	}
}

// And a warning is never invented: a listing that read everything says
// nothing extra, or the caveat stops being worth reading.
func TestDiskWarnsOnlyAboutMountsItCouldNotStat(t *testing.T) {
	v, err := runDisk(context.Background(), plugin.NewRequest(nil, false, false))
	if err != nil {
		t.Fatal(err)
	}
	table := v.(view.Table)
	for _, w := range table.Warnings {
		if w.Code != "sys.disk.partial" {
			t.Errorf("unexpected warning %+v", w)
		}
		// Every named mount must be absent from the rows, or the warning is
		// describing something it did in fact manage to read.
		for _, row := range table.Rows {
			if strings.Contains(w.Hint, row[0]) {
				t.Errorf("warning names %q, which is in the table: %s", row[0], w.Hint)
			}
		}
	}
}
