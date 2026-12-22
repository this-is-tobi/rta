package cli

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A chart's figures are its plugin's to send, and the host draws any of them. A
// line that never moved off 18446744073709551615, which is what a limit that is
// not set reads as in many exporters, ended the program, on a page and in a tile
// that is drawn again at the next start.
func TestAChartIsDrawnWhateverItsFiguresAre(t *testing.T) {
	const unlimited = 18446744073709551615
	for name, points := range map[string][]float64{
		"flat and past an integer": {unlimited, unlimited, unlimited},
		"both ends of a float":     {math.MaxFloat64, -math.MaxFloat64},
		"one of them huge":         {1, math.MaxFloat64},
		"very small":               {5e-324, 0, 5e-324},
		"a gap":                    {1, math.NaN(), 3},
		"nothing but gaps":         {math.NaN(), math.NaN()},
		"no end":                   {1, math.Inf(1), math.Inf(-1)},
		"one point":                {unlimited},
		"none":                     {},
	} {
		for _, kind := range []view.ChartKind{view.ChartLine, view.ChartBar, view.ChartHeat} {
			for _, limit := range []float64{0, 100, math.Inf(1), math.NaN()} {
				c := view.Chart{Kind: kind, Max: limit, Series: []view.Series{{Name: "s", Points: points}}}
				sent := wire.ViewFromProto(wire.ViewToProto(c))
				for _, f := range []Format{Pretty, JSON, YAML, Markdown} {
					for _, width := range []int{0, 20, 80} {
						var b bytes.Buffer
						if err := Render(&b, sent, Options{Format: f, NoColor: true, Width: width}); err != nil {
							t.Errorf("%s, %s to %v, as %s: %v", name, kind, limit, f, err)
						}
						for _, line := range strings.Split(b.String(), "\n") {
							if f == Pretty && len(line) > 400 {
								t.Errorf("%s, %s to %v: a line of %d bytes", name, kind, limit, len(line))
							}
						}
						if out := b.String(); f != YAML && (strings.Contains(out, "NaN") || strings.Contains(out, "Inf")) {
							t.Errorf("%s, %s to %v, as %s, says a figure that is none:\n%s", name, kind, limit, f, out)
						}
					}
				}
			}
		}
	}
}

// A point that is not a number is a gap: the line stops and starts again on
// either side of it, the figures are of the points there are, and json has null
// in its place, so every later point keeps its position and its label.
func TestAPointThatIsNoNumberIsAGap(t *testing.T) {
	c := view.Chart{Kind: view.ChartLine, Labels: []string{"0s", "1s", "2s"},
		Series: []view.Series{{Name: "rtt", Points: []float64{4, math.NaN(), 2}}}}
	var sent struct {
		Series []struct {
			Points []*float64 `json:"points"`
		} `json:"series"`
	}
	if err := json.Unmarshal([]byte(render(t, c, JSON)), &sent); err != nil {
		t.Fatal(err)
	}
	if got := sent.Series[0].Points; len(got) != 3 || got[0] == nil || got[1] != nil || got[2] == nil || *got[2] != 2 {
		t.Errorf("json has the points %v, want 4, null and 2", got)
	}
	md := render(t, c, Markdown)
	if row := strings.Join(strings.Fields(rowOf(md, "rtt")), " "); !strings.Contains(row, "| 2 | 4 | 2 | 3 |") {
		t.Errorf("the report's low, high, last and count are not of the points there are:\n%s", md)
	}
}
