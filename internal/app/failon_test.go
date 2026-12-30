package app

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// gradedRegistry has a listing that answers as its one argument says, and one that
// carries no grade.
func gradedRegistry(t *testing.T, ran *atomic.Int32) *registry.Registry {
	t.Helper()
	list := func(state string) (view.View, error) {
		tbl := view.Table{Columns: []view.Column{{Name: "Host"}, {Name: "Status", Kind: view.KindStatus}, {Name: "Note"}}}
		row := func(host, status string) { tbl.Rows = append(tbl.Rows, []string{host, status, "-"}) }
		switch state {
		case "none":
		case "well":
			row("alpha", "ok")
		case "warning":
			row("alpha", "ok")
			row("beta", "warn")
		case "failing", "masked":
			row("alpha", "warn")
			row("beta", "NotReady: no route")
			row("gamma", "failed")
		case "incomplete", "incomplete and failing":
			row("alpha", "ok")
			if state != "incomplete" {
				row("beta", "failed")
			}
			return nil, &plugin.AnsweredError{View: tbl, Err: view.Errorf("fleet.incomplete", "one host did not answer")}
		case "cut":
			row("alpha", "ok")
			tbl.Total = 40
		case "nothing":
			return nil, nil
		}
		if state == "masked" {
			tbl.Redacted = []string{"Status"}
		}
		return tbl, nil
	}
	state := plugin.Field{Name: "state", Type: plugin.String, Positional: true, Help: "what to answer"}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "fleet", Summary: "a fleet of hosts", Capabilities: []plugin.Capability{
		{ID: "fleet.host.list", Summary: "list the hosts", Safety: plugin.Read,
			Inputs: []plugin.Field{state, {Name: "limit", Type: plugin.Int, Default: 1, Min: 1, Max: 50, Help: "how many"}},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				ran.Add(1)
				return list(req.String("state"))
			}},
		{ID: "fleet.name", Summary: "name a host", Safety: plugin.Read,
			Run: func(context.Context, plugin.Request) (view.View, error) {
				ran.Add(1)
				return view.Text{Body: "failed-alpha"}, nil
			}},
		{ID: "fleet.host.drain", Summary: "drain the hosts", Safety: plugin.Write, Inputs: []plugin.Field{state},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				if !req.DryRun {
					ran.Add(1)
				}
				return list(req.String("state"))
			}},
	}}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// The exit status says what was found when it is asked to, by the grade that colours the
// answer, and the answer is whole on standard output either way.
func TestFailOnMakesWhatAnAnswerFoundItsExitStatus(t *testing.T) {
	for _, c := range []struct {
		state, grade string
		exit         int
		code, says   string
	}{
		{"well", "warn", 0, "", ""},
		{"none", "fail", 0, "", ""},
		{"warning", "fail", 0, "", ""},
		{"warning", "warn", 4, codeFound, "found 1 warning, beta"},
		{"failing", "fail", 4, codeFound, "found 2 failing, the worst is beta: NotReady"},
		{"failing", "warn", 4, codeFound, "found 2 failing and 1 warning, the worst is beta: NotReady"},
		{"masked", "warn", 1, codeUngraded, "nothing in this answer"},
		{"cut", "fail", 1, codeCut, "40"},
		{"nothing", "fail", 1, codeUngraded, ""},
	} {
		t.Run(c.state+" on "+c.grade, func(t *testing.T) {
			var ran atomic.Int32
			plain, _, _ := run(t, gradedRegistry(t, &ran), "fleet", "host", "list", c.state)
			out, errOut, err := run(t, gradedRegistry(t, &ran), "fleet", "host", "list", c.state, "--fail-on", c.grade)
			if got := ExitCode(err); got != c.exit {
				t.Errorf("exit %d, want %d: %s", got, c.exit, errOut)
			}
			if out != plain {
				t.Errorf("the answer is not the one it is without the flag:\n%s\nwant\n%s", out, plain)
			}
			if !strings.Contains(errOut, c.code) || !strings.Contains(errOut, c.says) || c.exit == 0 && errOut != "" {
				t.Errorf("standard error is %q, want %s and %q", errOut, c.code, c.says)
			}
			if ran.Load() != 2 {
				t.Errorf("ran %d times in two calls", ran.Load())
			}
		})
	}
}

// An answer that nothing grades cannot tell good from bad, so asking it to fail is an
// error and never a pass, on a write as on a read.
func TestFailOnRefusesAnAnswerNothingGrades(t *testing.T) {
	var ran atomic.Int32
	out, errOut, err := run(t, gradedRegistry(t, &ran), "fleet", "name", "--fail-on", "fail")
	if ExitCode(err) != 1 || !strings.Contains(errOut, codeUngraded) || !strings.Contains(out, "failed-alpha") {
		t.Errorf("exit %d\n%s\n%s", ExitCode(err), out, errOut)
	}
}

// What a check could not make is said as it is without the flag, and what was found is
// said beside it: never 0, and 4 where something reached the grade.
func TestFailOnStandsBesideACheckThatCouldNotBeMade(t *testing.T) {
	var ran atomic.Int32
	for state, want := range map[string]int{"incomplete": 1, "incomplete and failing": 4} {
		out, errOut, err := run(t, gradedRegistry(t, &ran), "fleet", "host", "list", state, "--fail-on", "fail")
		if got := ExitCode(err); got != want {
			t.Errorf("%s: exit %d, want %d", state, got, want)
		}
		if !strings.Contains(errOut, "fleet.incomplete") || strings.Contains(errOut, codeFound) != (want == 4) {
			t.Errorf("%s: standard error is %q", state, errOut)
		}
		if !strings.Contains(out, "alpha") {
			t.Errorf("%s: the answer is not drawn: %q", state, out)
		}
	}
}

// What is hidden is not what is right: a status left out by --columns counts, and the
// answer is still the narrow one that was asked for.
func TestFailOnCountsAColumnThatIsNotShown(t *testing.T) {
	var ran atomic.Int32
	out, _, err := run(t, gradedRegistry(t, &ran), "fleet", "host", "list", "failing", "--columns", "host", "--fail-on", "fail")
	if ExitCode(err) != 4 || strings.Contains(out, "NotReady") {
		t.Errorf("exit %d:\n%s", ExitCode(err), out)
	}
}

// A listing cut to a limit nobody typed may leave out what is wrong. One that was typed
// is the rows the person means: `--limit 1` asks of the last run.
func TestFailOnPassesACutListOnlyWhereTheLimitWasTyped(t *testing.T) {
	var ran atomic.Int32
	_, errOut, err := run(t, gradedRegistry(t, &ran), "fleet", "host", "list", "cut", "--limit", "1", "--fail-on", "fail")
	if err != nil {
		t.Errorf("exit %d: %s", ExitCode(err), errOut)
	}
	_, errOut, _ = run(t, gradedRegistry(t, &ran), "fleet", "host", "list", "cut", "--fail-on", "fail")
	if !strings.Contains(errOut, "--limit 40") {
		t.Errorf("the refusal does not say what lists them all: %q", errOut)
	}
}

// What a change would do is judged as it is drawn, and --dry-run still changes nothing.
func TestFailOnJudgesADryRunAsItIsDrawn(t *testing.T) {
	var ran atomic.Int32
	_, _, err := run(t, gradedRegistry(t, &ran), "fleet", "host", "drain", "failing", "--dry-run", "--fail-on", "fail")
	if ExitCode(err) != 4 || ran.Load() != 0 {
		t.Errorf("exit %d, and ran %d times", ExitCode(err), ran.Load())
	}
}

// In every format, and in the format the answer is in on standard error.
func TestFailOnIsTheSameInEveryFormat(t *testing.T) {
	for _, format := range []string{"pretty", "json", "yaml", "csv", "md"} {
		var ran atomic.Int32
		out, errOut, err := run(t, gradedRegistry(t, &ran), "fleet", "host", "list", "failing", "--fail-on", "warn", "-o", format)
		if ExitCode(err) != 4 || !strings.Contains(out, "gamma") || !strings.Contains(errOut, codeFound) {
			t.Errorf("-o %s: exit %d\n%s\n%s", format, ExitCode(err), out, errOut)
		}
		if format != "json" {
			continue
		}
		var said struct{ Type, Code string }
		if err := json.Unmarshal([]byte(errOut), &said); err != nil || said.Type != "error" || said.Code != codeFound {
			t.Errorf("-o json says %q on standard error: %v", errOut, err)
		}
	}
}

// Over an environment of several targets, each of them is judged, and the one line says
// which of them the worst is in.
func TestFailOnJudgesEveryTargetOfAnEnvironment(t *testing.T) {
	host := plugin.Field{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true, Help: "host"}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "db", Summary: "db plugin", Capabilities: []plugin.Capability{
		{ID: "db.status", Summary: "status", Safety: plugin.Read, Inputs: []plugin.Field{host},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				switch req.String("host") {
				case "down.internal":
					return nil, view.Errorf("db.refused", "nothing listens on down.internal")
				case "b.internal":
					return view.KeyValue{Pairs: []view.Pair{view.StatusLine("fail", "sealed")}}, nil
				}
				return view.KeyValue{Pairs: []view.Pair{view.StatusLine("ok", "")}}, nil
			}},
	}}); err != nil {
		t.Fatal(err)
	}
	_, errOut, err := runWith(t, reg, fanOutConfig, "db", "status", "--profile", "shards", "--fail-on", "fail")
	if ExitCode(err) != 4 || !strings.Contains(errOut, "shards/b") || !strings.Contains(errOut, "found 1 failing, status: fail — sealed") {
		t.Errorf("exit %d: %s", ExitCode(err), errOut)
	}
	// A target that could not be reached is said as it is today, and is no pass.
	_, errOut, err = runWith(t, reg, fanOutConfig, "db", "status", "--profile", "mixed", "--fail-on", "warn")
	if ExitCode(err) != 1 || !strings.Contains(errOut, "core.profile.fanout.failed") || strings.Contains(errOut, codeFound) {
		t.Errorf("exit %d: %s", ExitCode(err), errOut)
	}
}

// Two words and no other: anything else is a mistake on the command line, said before
// anything runs, in the words of a value refused.
func TestFailOnTakesTwoWords(t *testing.T) {
	var ran atomic.Int32
	for _, args := range [][]string{{"--fail-on", "error"}, {"--fail-on="}, {"--fail-on", "FAIL"}, {"--fail-on", "-o"}} {
		_, errOut, err := run(t, gradedRegistry(t, &ran), append([]string{"fleet", "host", "list", "well"}, args...)...)
		if ExitCode(err) != 2 || !strings.Contains(errOut+err.Error(), "takes warn or fail for --fail-on") {
			t.Errorf("%v: exit %d, %v %s", args, ExitCode(err), err, errOut)
		}
	}
	_, _, err := run(t, gradedRegistry(t, &ran), "fleet", "host", "list", "well", "--fail-on")
	if ve := asCoded(t, err); ExitCode(err) != 2 || !strings.Contains(ve.Hint, "warn, fail") {
		t.Errorf("with nothing after it: exit %d, %+v", ExitCode(err), ve)
	}
	if ran.Load() != 0 {
		t.Errorf("ran %d times on a command line that is wrong", ran.Load())
	}
	got := complete(t, gradedRegistry(t, &ran), "fleet", "host", "list", "--fail-on", "")
	if len(got) != 2 || !strings.HasPrefix(got[0], "warn\t") || !strings.HasPrefix(got[1], "fail\t") {
		t.Errorf("--fail-on completes to %q, want warn and fail with what each is", got)
	}
}

func asCoded(t *testing.T, err error) *view.Error {
	t.Helper()
	var ve *view.Error
	if !asViewError(err, &ve) {
		t.Fatalf("%v carries no code", err)
	}
	return ve
}

// A person's flag and a job's. An agent is not offered it, a plugin cannot take its name,
// a command that is no capability's does not pretend to have it, and the help of a write,
// whose answer is what it did, does not list it.
func TestFailOnIsTheCommandLinesAlone(t *testing.T) {
	if !slices.Contains(plugin.ReservedInputs(), "fail-on") {
		t.Error("fail-on is not reserved")
	}
	var ran atomic.Int32
	reg := gradedRegistry(t, &ran)
	for _, args := range [][]string{{"doctor"}, {"explain"}, {"plugin", "list"}} {
		if _, _, err := run(t, reg, append(args, "--fail-on", "fail")...); ExitCode(err) != 2 {
			t.Errorf("rta %s takes --fail-on: %v", strings.Join(args, " "), err)
		}
	}
	for command, listed := range map[string]bool{"list": true, "drain": false} {
		var help bytes.Buffer
		root := NewRoot(reg, "test")
		cmd, _, err := root.Find([]string{"fleet", "host", command})
		if err != nil {
			t.Fatal(err)
		}
		writeHelp(&help, cmd, 60, 0)
		if strings.Contains(help.String(), "--fail-on") != listed {
			t.Errorf("the help of host %s lists --fail-on: %v, want %v\n%s", command, !listed, listed, help.String())
		}
	}
	for _, c := range reg.Capabilities() {
		for _, f := range c.Inputs {
			if f.Name == "fail-on" {
				t.Errorf("%s has it as an input", c.ID)
			}
		}
	}
}
