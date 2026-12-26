package view_test

import (
	"strconv"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A KindUsage cell is graded from the text a producer wrote, because that is
// all a view carries — the number and the capacity behind it do not survive
// the crossing. So the parser has to handle every spelling the producers use,
// and each of these is a real one somewhere in the tree.
func TestEveryPercentageSpellingTheProducersUseIsGraded(t *testing.T) {
	cases := map[string]view.Grade{
		// kube's percentOf: an integer and a sign.
		"12%":  view.GradeOK,
		"88%":  view.GradeWarn,
		"97%":  view.GradeFail,
		"100%": view.GradeFail,
		// stats.go's pct and fs's share: one decimal place.
		"0.0%":   view.GradeOK,
		"79.9%":  view.GradeOK,
		"80.0%":  view.GradeWarn,
		"89.9%":  view.GradeWarn,
		"90.0%":  view.GradeFail,
		"100.0%": view.GradeFail,
		// sys disk: no decimal place, and padding a renderer may have added.
		"  45%  ": view.GradeOK,
		"93 %":    view.GradeFail,
	}
	for cell, want := range cases {
		if got := usageGrade(cell); got != want {
			t.Errorf("a usage of %q is graded %q, want %q", cell, got, want)
		}
	}
}

// Nothing measurable is not zero. A pod with no memory limit, a node whose
// kubelet did not answer and a claim the summary API had never heard of all
// arrive as a cell with no number in it, and painting those green would say
// there is plenty of room in exactly the case rta could not tell.
func TestACellWithNoNumberInItIsNotGradedAsEmpty(t *testing.T) {
	for _, cell := range []string{"", "  ", "—", "-", "n/a", "unknown", "%",
		"could not be read — the kubelet refused",
		// ParseFloat reads all of these and returns a nil error, so they used
		// to reach the band comparison. Every comparison against NaN is false,
		// which fell through to the comfortable band: "could not measure this"
		// was painted green, the one wrong answer a usage column must not give.
		"NaN%", "nan", "NAN%", "-Inf%", "Inf%", "+Infinity%"} {
		if got := usageGrade(cell); got != view.GradePlain {
			t.Errorf("a usage of %q is graded %q, want no grade", cell, got)
		}
	}
}

// Past a capacity is still the worst thing a capacity can say. A column where
// 150 is ordinary is one that must not declare KindUsage at all, and
// view.KindUsage's own comment lists the three in this codebase that do not.
func TestPastTheCapacityStaysTheWorstBand(t *testing.T) {
	for _, cell := range []string{"101%", "150%", "3400.0%"} {
		if got := usageGrade(cell); got != view.GradeFail {
			t.Errorf("a usage of %q is graded %q, want the worst", cell, got)
		}
	}
}

// The boundaries are the contract's, not two numbers written in a renderer.
// `sys disk` puts "WARN >80%" in a Status column beside a Use% the renderer
// grades, and the two describing the same disk differently is the failure
// x509check exists to have stopped happening about certificates.
func TestTheBandsAreTheOnesTheContractStates(t *testing.T) {
	if usageGrade(pct(view.UsageWarn-0.1)) != view.GradeOK {
		t.Error("just under the warn band is not comfortable")
	}
	if usageGrade(pct(view.UsageWarn)) != view.GradeWarn {
		t.Error("the warn boundary is not inclusive")
	}
	if usageGrade(pct(view.UsageBad-0.1)) != view.GradeWarn {
		t.Error("just under the bad band is not a warning")
	}
	if usageGrade(pct(view.UsageBad)) != view.GradeFail {
		t.Error("the bad boundary is not inclusive")
	}
}

func pct(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64) + "%"
}

// usageGrade is how a usage column grades a cell that says text.
func usageGrade(text string) view.Grade {
	t := view.Table{Columns: []view.Column{{Name: "Use", Kind: view.KindUsage}}, Rows: [][]string{{text}}}
	return t.Grade(0, 0)
}
