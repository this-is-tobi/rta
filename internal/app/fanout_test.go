package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/recent"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/testenv"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A read that names an environment and none of its targets runs on each target,
// one section apiece. What it is not allowed to be is as much of the design as
// what it does: reads only, a typed value that the targets state themselves
// still has to name its target, and a failure on one target is not silence
// about the others (fanout.go).

func fanOutRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	host := plugin.Field{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true, Help: "host"}
	reg := registry.New()
	err := reg.Register(plugin.Plugin{
		Name: "db", Summary: "db plugin",
		Capabilities: []plugin.Capability{
			{
				ID: "db.status", Summary: "status", Safety: plugin.Read, Inputs: []plugin.Field{host},
				Run: func(_ context.Context, req plugin.Request) (view.View, error) {
					if req.String("host") == "down.internal" {
						return nil, view.Errorf("db.refused", "nothing listens on down.internal")
					}
					return view.Text{Body: "reached " + req.String("host")}, nil
				},
			},
			{
				ID: "db.reset", Summary: "reset", Safety: plugin.Write, Inputs: []plugin.Field{host},
				Run: func(_ context.Context, req plugin.Request) (view.View, error) {
					return view.Text{Body: "reset " + req.String("host")}, nil
				},
			},
			{
				ID: "db.panic", Summary: "fails everywhere", Safety: plugin.Read, Inputs: []plugin.Field{host},
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return nil, errors.New("always")
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

const fanOutConfig = `profiles:
  shards:
    plugins:
      db/a:
        set:
          host: a.internal
      db/b:
        set:
          host: b.internal
  mixed:
    plugins:
      db/up:
        set:
          host: up.internal
      db/down:
        set:
          host: down.internal
  one:
    plugins:
      db:
        set:
          host: only.internal
`

func TestABareEnvironmentRunsAReadOnEveryTargetItHolds(t *testing.T) {
	reg := fanOutRegistry(t)
	out, errOut, err := runWith(t, reg, fanOutConfig, "db", "status", "--profile", "shards")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	for _, want := range []string{"SHARDS/A", "reached a.internal", "SHARDS/B", "reached b.internal"} {
		if !strings.Contains(out, want) {
			t.Errorf("the page does not carry %q:\n%s", want, out)
		}
	}
}

func TestTheEnvironmentThatIsOnFansOutWithNoFlagAtAll(t *testing.T) {
	on(t, "shards", nil)
	out, errOut, err := runSwitchedOutcome(t, fanOutRegistry(t), fanOutConfig, "db", "status")
	if err != nil || !strings.Contains(out, "reached a.internal") || !strings.Contains(out, "reached b.internal") {
		t.Fatalf("%q %v\n%s", out, err, errOut)
	}
}

func TestANamedTargetStillRunsAlone(t *testing.T) {
	out, _, err := runWith(t, fanOutRegistry(t), fanOutConfig, "db", "status", "--profile", "shards/a")
	if err != nil || !strings.Contains(out, "reached a.internal") || strings.Contains(out, "b.internal") {
		t.Errorf("%q %v", out, err)
	}
}

// A change that goes to every connection of an environment because one word was
// left out is what the refusal exists for.
func TestAWriteIsStillRefusedForAnEnvironmentWithSeveralTargets(t *testing.T) {
	_, errOut, err := runWith(t, fanOutRegistry(t), fanOutConfig, "db", "reset", "--profile", "shards", "--yes")
	if err == nil || !strings.Contains(errOut, "core.profile.instance.required") {
		t.Fatalf("a write fanned out or failed otherwise: %v\n%s", err, errOut)
	}
}

// One typed host sent to every target in place of what each says is N calls to
// one place.
func TestAValueTheTargetsStateThemselvesStillHasToNameATarget(t *testing.T) {
	_, errOut, err := runWith(t, fanOutRegistry(t), fanOutConfig, "db", "status", "--profile", "shards", "--host", "x.internal")
	if err == nil || !strings.Contains(errOut, "core.profile.instance.required") {
		t.Fatalf("a typed host fanned out: %v\n%s", err, errOut)
	}
}

func TestAFailureOnOneTargetIsOnThePageAndInTheExitCode(t *testing.T) {
	out, errOut, err := runWith(t, fanOutRegistry(t), fanOutConfig, "db", "status", "--profile", "mixed")
	if err == nil {
		t.Fatal("a partial answer exited zero")
	}
	for _, want := range []string{"reached up.internal", "mixed/down", "nothing listens on down.internal"} {
		if !strings.Contains(out+errOut, want) {
			t.Errorf("output does not carry %q:\n%s%s", want, out, errOut)
		}
	}
	if !strings.Contains(errOut, "1 of 2 targets failed") {
		t.Errorf("no summary of the failure:\n%s", errOut)
	}
}

func TestAnEnvironmentWithOneConnectionRunsAsItAlwaysDid(t *testing.T) {
	out, _, err := runWith(t, fanOutRegistry(t), fanOutConfig, "db", "status", "--profile", "one")
	if err != nil || strings.TrimSpace(out) != "reached only.internal" {
		t.Errorf("%q %v", out, err)
	}
}

func TestLeavingTheEnvironmentDoesNotFanOut(t *testing.T) {
	on(t, "shards", nil)
	out, _, err := runSwitchedOutcome(t, fanOutRegistry(t), fanOutConfig, "db", "status", "--no-profile")
	if err != nil || strings.Contains(out, "SHARDS/") {
		t.Errorf("%q %v", out, err)
	}
}

// Each target of a fan-out is run the way a single call is, and three rules the
// single call gained after fan-out was written did not reach it: a warning
// naming an input the capability does not declare is cut from it, a failure
// that carries its answer keeps the answer, and what was typed on a run that
// worked is offered back.
func TestEachTargetOfAFanOutEndsTheWayASingleCallDoes(t *testing.T) {
	host := plugin.Field{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true, Help: "host"}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{
		Name: "lst", Summary: "lists",
		Capabilities: []plugin.Capability{{
			ID: "lst.list", Summary: "list", Safety: plugin.Read,
			Inputs: []plugin.Field{host, {Name: "namespace", Type: plugin.String, Help: "namespace"}},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				table := view.Table{Columns: []view.Column{{Name: "Name"}}, Rows: [][]string{{"on " + req.String("host")}},
					Warnings: []view.Error{{Code: "lst.partial", Message: "one shard skipped", Input: "ns"}}}
				if req.String("host") == "b.internal" {
					return nil, &plugin.AnsweredError{View: table, Err: view.Errorf("lst.partial", "b answered in part")}
				}
				return table, nil
			},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	config := "profiles:\n  shards:\n    plugins:\n" +
		"      lst/a:\n        set:\n          host: a.internal\n" +
		"      lst/b:\n        set:\n          host: b.internal\n"

	out, errOut, err := runWith(t, reg, config, "lst", "list", "--profile", "shards", "--namespace", "kube-system", "-o", "json")
	if err == nil || !strings.Contains(errOut, "1 of 2 targets failed") {
		t.Fatalf("want one target failed: %v\n%s", err, errOut)
	}
	if strings.Contains(out, `"input": "ns"`) {
		t.Errorf("a warning names an input no command line has:\n%s", out)
	}
	if !strings.Contains(out, "on b.internal") {
		t.Errorf("the answer the failed target carried is not on the page:\n%s", out)
	}
	if got := recent.Load()[recent.Key("shards/a", "lst.list", "namespace")]; !slices.Equal(got, []string{"kube-system"}) {
		t.Errorf("the namespace typed on the run that worked is not offered back: %v", got)
	}
}

// targetsOf is an environment `fleet` of n targets of db, each with a host of its own.
func targetsOf(n int) string {
	var b strings.Builder
	b.WriteString("profiles:\n  fleet:\n    plugins:\n")
	for i := range n {
		fmt.Fprintf(&b, "      db/t%02d:\n        set:\n          host: h%02d.internal\n", i, i)
	}
	return b.String()
}

// hostRegistry is db.status alone, answered by run with the host its target names.
func hostRegistry(t *testing.T, run func(ctx context.Context, host string)) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "db", Summary: "db plugin", Capabilities: []plugin.Capability{{
		ID: "db.status", Summary: "status", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true, Help: "host"}},
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			run(ctx, req.String("host"))
			return view.Text{Body: "reached " + req.String("host")}, nil
		},
	}}}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// Nearly all of a target's time is waiting on it, so they wait together: here each
// one answers only once the target after it has, which in turn would never end. The
// page is in the order of the environment all the same, and each section is what its
// own target answered.
func TestTheTargetsOfAFanOutAreReadTogetherAndShownInOrder(t *testing.T) {
	const n = targetsAtOnce
	answered := map[string]chan struct{}{}
	for i := range n {
		answered[fmt.Sprintf("h%02d.internal", i)] = make(chan struct{})
	}
	reg := hostRegistry(t, func(_ context.Context, host string) {
		defer close(answered[host])
		var i int
		if _, err := fmt.Sscanf(host, "h%02d.internal", &i); err != nil {
			t.Errorf("a target was read at %q", host)
			return
		}
		if i == n-1 {
			return
		}
		select {
		case <-answered[fmt.Sprintf("h%02d.internal", i+1)]:
		case <-time.After(20 * time.Second):
			t.Errorf("%s was read before the target after it had started", host)
		}
	})
	out, errOut, err := runWith(t, reg, targetsOf(n), "db", "status", "--profile", "fleet")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	at := 0
	for i := range n {
		for _, want := range []string{fmt.Sprintf("FLEET/T%02d", i), fmt.Sprintf("reached h%02d.internal", i)} {
			next := strings.Index(out[at:], want)
			if next < 0 {
				t.Fatalf("%q is not on the page, or not in its place:\n%s", want, out)
			}
			at += next
		}
	}
}

func TestAFanOutReadsNoMoreThanSoManyTargetsAtOnce(t *testing.T) {
	var mu sync.Mutex
	now, most := 0, 0
	reg := hostRegistry(t, func(context.Context, string) {
		mu.Lock()
		now++
		most = max(most, now)
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		now--
		mu.Unlock()
	})
	const n = 2*targetsAtOnce + 1
	out, errOut, err := runWith(t, reg, targetsOf(n), "db", "status", "--profile", "fleet")
	if err != nil || strings.Count(out, "reached ") != n {
		t.Fatalf("%v\n%s%s", err, out, errOut)
	}
	if most > targetsAtOnce || most < 2 {
		t.Errorf("%d targets were read at once, want at most %d", most, targetsAtOnce)
	}
}

// The targets of an environment are mostly of one cluster, whose credential helper may
// have to ask the person to sign in. The first forward is up before a second is opened,
// so that what it was told is there for the rest.
func TestTheFirstTargetIsConnectedBeforeAnyOtherStarts(t *testing.T) {
	opened := filepath.Join(t.TempDir(), "opened")
	testenv.ProgramsFirst(t, map[string]string{"kubectl": "echo start >> '" + opened + "'\n/bin/sleep 0.3\necho up >> '" + opened + "'\n" +
		"for a; do case $a in :*) p=${a#:};; esac; done\n" +
		"echo \"Forwarding from 127.0.0.1:$((p + 20000)) -> $p\"\nexec /bin/sleep 60"})
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "db", Summary: "db plugin", Capabilities: []plugin.Capability{{
		ID: "db.status", Summary: "status", Safety: plugin.Read,
		Inputs: []plugin.Field{
			{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true, Endpoint: plugin.EndpointHost, Help: "host"},
			{Name: "port", Type: plugin.Int, Default: 1, Config: "port", Local: true, Endpoint: plugin.EndpointPort, Min: 1, Max: 65535, Help: "port"},
		},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			return view.Text{Body: fmt.Sprint("reached port ", req.Int("port"))}, nil
		},
	}}}); err != nil {
		t.Fatal(err)
	}
	const n = 4
	var config strings.Builder
	config.WriteString("profiles:\n  fleet:\n    plugins:\n")
	for i := range n {
		fmt.Fprintf(&config, "      db/t%d:\n        kube: lab/ns%d/svc/db:%d\n", i, i, 5000+i)
	}
	out, errOut, err := runWith(t, reg, config.String(), "db", "status", "--profile", "fleet")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	for i := range n {
		if want := fmt.Sprint("reached port ", 25000+i); !strings.Contains(out, want) {
			t.Errorf("the page does not carry %q:\n%s", want, out)
		}
	}
	raw, err := os.ReadFile(opened)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(string(raw)); len(got) != 2*n || got[1] != "up" {
		t.Errorf("forwards opened %q: want the first up before a second starts", got)
	}
}

// A handler that panics ends the program, as it does in a call on one target, and not
// before the other targets have let go of what they hold: a forward is a program of its
// own, which outlives a caller that is simply gone.
func TestAPanicOnOneTargetWaitsForTheOthersToLetGo(t *testing.T) {
	var started, ended atomic.Int32
	all := make(chan struct{})
	reg := hostRegistry(t, func(ctx context.Context, host string) {
		if started.Add(1) == targetsAtOnce {
			close(all)
		}
		<-all
		if host == "h02.internal" {
			panic("no such luck")
		}
		select {
		case <-ctx.Done():
			ended.Add(1)
		case <-time.After(20 * time.Second):
			t.Errorf("%s was not told that the call is over", host)
		}
	})
	defer func() {
		said := fmt.Sprint(recover())
		for _, want := range []string{"fleet/t02", "no such luck", "fanout_test.go"} {
			if !strings.Contains(said, want) {
				t.Errorf("the panic does not say %q:\n%s", want, said)
			}
		}
		if got := ended.Load(); got != targetsAtOnce-1 {
			t.Errorf("%d of the other targets had let go, want %d", got, targetsAtOnce-1)
		}
	}()
	_, _, err := runWith(t, reg, targetsOf(targetsAtOnce), "db", "status", "--profile", "fleet")
	t.Errorf("the panic was swallowed: %v", err)
}

// Opening the store derives a key, which takes hundreds of megabytes on purpose.
func TestTheStoreIsOpenedForOneTargetAtATime(t *testing.T) {
	var inside atomic.Int32
	read := oneAtATime(func(key string) (string, *view.Error) {
		if inside.Add(1) != 1 {
			t.Error("two entries were read at once")
		}
		time.Sleep(time.Millisecond)
		inside.Add(-1)
		return "value of " + key, nil
	})
	var wg sync.WaitGroup
	for i := range 2 * targetsAtOnce {
		wg.Go(func() {
			key := fmt.Sprint("entry-", i)
			if got, verr := read(key); verr != nil || got != "value of "+key {
				t.Errorf("%s = %q, %v", key, got, verr)
			}
		})
	}
	wg.Wait()
}

// The completion follows the environment that is on: its targets in full, the
// others only as `name/`, and everything once nothing is on or a name and a slash
// are typed.
func TestProfileCompletionOffersTheEnvironmentThatIsOnAndOnlyTheNamesOfTheRest(t *testing.T) {
	reg := fanOutRegistry(t)
	status, _ := reg.Capability("db.status")
	reset, _ := reg.Capability("db.reset")
	cfg, err := config.Parse([]byte(fanOutConfig))
	if err != nil {
		t.Fatal(err)
	}

	refs := func(c plugin.Capability, active, typed string) (out []string, noSpace bool) {
		items, dir := profileFlagCompletions(cfg, c, active, typed)
		for _, it := range items {
			out = append(out, strings.SplitN(it, "\t", 2)[0])
		}
		return out, dir&cobra.ShellCompDirectiveNoSpace != 0
	}

	got, noSpace := refs(status, "shards", "")
	want := []string{"shards", "shards/a", "shards/b"}
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("the environment that is on does not offer %q: %v", w, got)
		}
	}
	if slices.Contains(got, "mixed/up") || slices.Contains(got, "mixed/down") {
		t.Errorf("another environment's targets are offered while shards is on: %v", got)
	}
	if !slices.Contains(got, "mixed/") || !noSpace {
		t.Errorf("the other environments are not offered as name/ with no space: %v %v", got, noSpace)
	}

	if got, _ := refs(status, "shards", "mixed/"); !slices.Contains(got, "mixed/down") {
		t.Errorf("typing the name and a slash does not list its targets: %v", got)
	}
	if got, _ := refs(status, "", ""); !slices.Contains(got, "mixed/down") || !slices.Contains(got, "shards/a") {
		t.Errorf("with nothing on, everything is offered: %v", got)
	}
	// A bare name over several targets is a read's, and a write's refusal.
	if got, _ := refs(reset, "shards", ""); slices.Contains(got, "shards") {
		t.Errorf("a write is offered the bare name the refusal rejects: %v", got)
	}
}
