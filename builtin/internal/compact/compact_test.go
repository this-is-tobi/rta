package compact

import (
	"testing"

	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

func request(surface plugin.Surface, values map[string]any) plugin.Request {
	return plugin.NewRequest(values, false, false).WithSurface(surface)
}

func TestACommandLineOnATerminalIsCompactUnlessItIsAskedForDetail(t *testing.T) {
	defer Pretend(true)()
	if !For(request(plugin.SurfaceCLI, nil)) {
		t.Error("a person at a terminal is shown the compact listing")
	}
	if For(request(plugin.SurfaceCLI, map[string]any{"detail": true})) {
		t.Error("--detail is every field, on a terminal too")
	}
}

func TestAPipeIsGivenEveryField(t *testing.T) {
	defer Pretend(false)()
	if For(request(plugin.SurfaceCLI, nil)) {
		t.Error("output that is not a terminal is a program's, and a program is promised every field")
	}
}

func TestTheTUIIsCompactWhateverDetailSays(t *testing.T) {
	defer Pretend(false)()
	for _, detail := range []bool{false, true} {
		if !For(request(plugin.SurfaceTUI, map[string]any{"detail": detail})) {
			t.Errorf("the TUI with detail=%v is not compact: its whole-screen result carries detail by default", detail)
		}
	}
}

// The box on the dashboard and the page enter opens from it are both the TUI's,
// and only the first is short of room.
func TestATileIsTheTUIWithoutDetail(t *testing.T) {
	defer Pretend(true)()
	if !Tile(request(plugin.SurfaceTUI, nil)) {
		t.Error("the dashboard's run is not a tile's")
	}
	if Tile(request(plugin.SurfaceTUI, map[string]any{"detail": true})) {
		t.Error("the page has the screen, and is not a tile")
	}
	for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceMCP, plugin.SurfaceUnknown} {
		if Tile(request(sf, nil)) {
			t.Errorf("surface %v is a tile", sf)
		}
	}
}

func TestNothingElseIsCompact(t *testing.T) {
	defer Pretend(true)()
	for _, sf := range []plugin.Surface{plugin.SurfaceMCP, plugin.SurfaceUnknown} {
		if For(request(sf, nil)) {
			t.Errorf("surface %v is compact", sf)
		}
	}
}

// Which way the format was chosen is the command line's to resolve, and is tested
// where it does (internal/app).
func TestAMachineFormatAtATerminalKeepsEveryField(t *testing.T) {
	defer Pretend(true)()
	stdio.SetMachineReadable(true)
	if For(request(plugin.SurfaceCLI, nil)) {
		t.Error("a machine format written to a terminal was drawn compact")
	}
	if !For(request(plugin.SurfaceTUI, nil)) {
		t.Error("the TUI writes no format, and is compact whatever the command line asked for")
	}
}

// Screen is the question under For and under every clip that is a screen's:
// the TUI, or the command line writing the pretty format to a terminal. It
// does not ask for detail, which changes how many columns a person reads and
// not whether a person is reading.
func TestAScreenIsATerminalNotAskedForAMachineFormat(t *testing.T) {
	defer Pretend(true)()
	if !Screen(request(plugin.SurfaceCLI, nil)) || !Screen(request(plugin.SurfaceCLI, map[string]any{"detail": true})) {
		t.Error("a person at a terminal, with or without --detail, is reading a screen")
	}
	stdio.SetMachineReadable(true)
	if Screen(request(plugin.SurfaceCLI, nil)) {
		t.Error("json at a terminal is a program's reading, and the format is exact")
	}
	stdio.SetMachineReadable(false)
	if !Screen(request(plugin.SurfaceTUI, nil)) {
		t.Error("the TUI is a screen")
	}
	for _, sf := range []plugin.Surface{plugin.SurfaceMCP, plugin.SurfaceUnknown} {
		if Screen(request(sf, nil)) {
			t.Errorf("surface %v is a screen", sf)
		}
	}
	defer Pretend(false)()
	if Screen(request(plugin.SurfaceCLI, nil)) {
		t.Error("pretty written to a pipe or a file is data nobody scans")
	}
}
