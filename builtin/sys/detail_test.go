package sys

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// askedOf is what a page asked of the capabilities it is made of, by their id.
type askedOf map[string]plugin.Request

// standIns is this plugin with each capability answering one line that names it, so
// that a page is composed without reading the machine the test runs on. The ones in
// failing give an error.
func standIns(asked askedOf, failing ...string) plugin.Plugin {
	p := Plugin()
	for i := range p.Capabilities {
		c := &p.Capabilities[i]
		id := c.ID
		c.Run = func(_ context.Context, req plugin.Request) (view.View, error) {
			asked[id] = req
			if slices.Contains(failing, id) {
				return nil, view.Errorf(id+".unavailable", "not on this machine")
			}
			return view.KeyValue{Pairs: []view.Pair{{Key: "from", Value: id}}}, nil
		}
	}
	return p
}

// detailOf is the page of a host with the facts f, asked for on surface s.
func detailOf(t *testing.T, f overviewFacts, s plugin.Surface, failing ...string) (view.Sections, askedOf) {
	t.Helper()
	asked := askedOf{}
	req := plugin.NewRequest(map[string]any{"detail": true}, false, false).WithSurface(s)
	v, err := overviewPage(context.Background(), req, standIns(asked, failing...), f)
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Sections), asked
}

// Who asks for more was told less: the page opened on the host's name, with no
// verdict, no word of the memory pressure that made somebody look and no numbers.
// It opens with what the compact page says at a terminal, then the processes, then
// the breakdown.
func TestTheReportOpensWithTheVerdictAndThenTheProcesses(t *testing.T) {
	f := calm()
	f.mem.pressure = pressureWarn
	want, _ := f.page(false)
	for _, s := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI, plugin.SurfaceMCP} {
		page, _ := detailOf(t, f, s)
		var ids []string
		for _, item := range page.Items {
			ids = append(ids, item.ID)
		}
		if order := []string{"summary", "ps", "host", "cpu", "mem", "load", "disk", "temp"}; !slices.Equal(ids, order) {
			t.Fatalf("on surface %v the sections are %v, want %v", s, ids, order)
		}
		summary, ok := page.Items[0].View.(view.KeyValue)
		if !ok || !reflect.DeepEqual(summary, want) {
			t.Errorf("on surface %v the report opens with %+v, want what the terminal's page says: %+v", s, page.Items[0].View, want)
		}
		// What the TUI looks for before it puts the tile's answer above a page
		// that does not open with one: a first line that is graded.
		if summary.Pairs[0].Key != view.StatusKey || theme.ClassifyStatus(summary.GradeWord(0)) != theme.StatusWarn {
			t.Errorf("on surface %v the first line is %+v, want the verdict in amber", s, summary.Pairs[0])
		}
	}
}

// The processes under a verdict of memory pressure are the ones that hold the
// memory: the busiest five say nothing about it, and they were all the page had,
// at its end. Between a memory that is short and a machine whose cores are
// overloaded the worse one is what the page opened with, and what they explain.
func TestTheReportListsTheProcessesBehindTheTrouble(t *testing.T) {
	overloaded := loadFact{load1: 30, load5: 30, load15: 30}
	for _, tc := range []struct {
		name   string
		change func(*overviewFacts)
		sort   string
	}{
		{"nothing wrong", func(*overviewFacts) {}, "cpu"},
		{"memory short", func(f *overviewFacts) { f.mem.pressure = pressureWarn }, "mem"},
		{"memory out", func(f *overviewFacts) { f.mem.pressure = pressureCritical }, "mem"},
		{"memory short and swap full", func(f *overviewFacts) {
			f.mem.pressure, f.swap.percent = pressureWarn, 97
		}, "mem"},
		{"swap full and memory fine", func(f *overviewFacts) { f.swap.percent = 97 }, "cpu"},
		{"cores overloaded", func(f *overviewFacts) { f.load = overloaded }, "cpu"},
		{"memory short, cores overloaded", func(f *overviewFacts) {
			f.mem.pressure, f.load = pressureWarn, overloaded
		}, "cpu"},
		{"memory out, cores overloaded", func(f *overviewFacts) {
			f.mem.pressure, f.load = pressureCritical, overloaded
		}, "mem"},
		{"a full disk", func(f *overviewFacts) { f.disk.percent = 97 }, "cpu"},
		{"a full disk and memory short", func(f *overviewFacts) {
			f.disk.percent, f.mem.pressure = 97, pressureWarn
		}, "mem"},
		{"memory unread", func(f *overviewFacts) { f.mem = memFact{err: errors.New("denied")} }, "cpu"},
		{"no word of the pressure", func(f *overviewFacts) { f.mem.pressureErr = errors.New("no such file") }, "cpu"},
	} {
		f := calm()
		tc.change(&f)
		page, asked := detailOf(t, f, plugin.SurfaceCLI)
		req := asked["sys.ps"]
		if got := req.String("sort"); got != tc.sort || req.Int("limit") != detailTopN {
			t.Errorf("%s: the processes are sorted by %q, %d of them, want %d by %s", tc.name, got, req.Int("limit"), detailTopN, tc.sort)
		}
		want := map[string]string{"cpu": "top processes by cpu", "mem": "top processes by memory"}[tc.sort]
		if got := page.Items[1].Title; got != want {
			t.Errorf("%s: the section is headed %q, want %q", tc.name, got, want)
		}
	}
}

// A section that has nothing to give is left out and told of, and takes neither
// the verdict nor the others with it. A host nothing can be read of has no report.
func TestTheReportKeepsItsVerdictWhenASectionFails(t *testing.T) {
	page, _ := detailOf(t, calm(), plugin.SurfaceCLI, "sys.ps", "sys.temp")
	if page.Items[0].ID != "summary" || page.Items[1].ID != "host" || len(page.Warnings) != 2 {
		t.Errorf("sections %+v with warnings %+v, want the verdict, then the host, and two told of", page.Items, page.Warnings)
	}

	denied := errors.New("denied")
	nothing := overviewFacts{host: hostFact{err: denied}, cpu: cpuFact{err: denied}, mem: memFact{err: denied},
		swap: swapFact{err: denied}, load: loadFact{err: denied}, disk: diskFact{err: denied}}
	all := []string{"sys.ps", "sys.host", "sys.cpu", "sys.mem", "sys.load", "sys.disk", "sys.temp"}
	_, err := overviewPage(context.Background(), plugin.NewRequest(nil, false, false), standIns(askedOf{}, all...), nothing)
	if ve := (*view.Error)(nil); !errors.As(err, &ve) || ve.Code != "sys.overview.unavailable" {
		t.Errorf("a host with nothing to read gives %v, want sys.overview.unavailable", err)
	}
	// One capability that can answer is a page, with no verdict made of nothing.
	v, err := overviewPage(context.Background(), plugin.NewRequest(nil, false, false), standIns(askedOf{}, all[:6]...), nothing)
	if page, ok := v.(view.Sections); err != nil || !ok || len(page.Items) != 1 || page.Items[0].ID != "temp" {
		t.Errorf("a host that answers for its sensors alone gives %+v, %v", v, err)
	}
}

// What the report says of itself where it is chosen: an agent reads the text and
// not the page.
func TestTheOverviewSaysItsDetailOpensWithTheSameLines(t *testing.T) {
	c := Plugin().Capability("sys.overview")
	for text, want := range map[string]string{
		c.Description: "the same lines, the top processes, by memory when memory is short",
		c.Agent:       "adds the top processes (by memory when short, else by CPU)",
	} {
		if _, detail, found := strings.Cut(text, "`detail`"); !found || !strings.Contains(detail, want) {
			t.Errorf("of detail the text says %q, want %q", detail, want)
		}
	}
}
