package app

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/waitline"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// slowly is a registry whose calls take as long as their host says, and stop when they are
// told to, as a plugin's do: with what its service said, and no word of the ctrl-c. A host
// that is down takes its time as well, and does not answer.
func slowly(t *testing.T) *registry.Registry {
	t.Helper()
	host := plugin.Field{Name: "host", Type: plugin.String, Default: "5s", Config: "host", Local: true, Help: "host"}
	run := func(ctx context.Context, req plugin.Request) (view.View, error) {
		takes, down := strings.CutPrefix(req.String("host"), "down-")
		wait, err := time.ParseDuration(takes)
		if err != nil {
			return nil, view.Errorf("db.refused", "no such host")
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			down = true
		}
		if down {
			return nil, view.Errorf("db.unreachable", "the service did not answer").WithHint("check that it is up")
		}
		return view.Text{Body: "reached " + takes}, nil
	}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "db", Summary: "db plugin", Capabilities: []plugin.Capability{
		{ID: "db.status", Summary: "status", Safety: plugin.Read, Inputs: []plugin.Field{host}, Run: run},
		{ID: "db.reset", Summary: "reset", Safety: plugin.Write, Inputs: []plugin.Field{host}, Run: run},
	}}); err != nil {
		t.Fatal(err)
	}
	return reg
}

const slowlyConfig = `profiles:
  shards:
    plugins:
      db/a:
        set:
          host: 2500ms
      db/b:
        set:
          host: 4500ms
  ill:
    plugins:
      db/a:
        set:
          host: down-1s
      db/b:
        set:
          host: 4500ms
      db/c:
        set:
          host: 500ms
`

// atAScreen runs args as a person at a terminal does, who presses ctrl-c after stopped
// where that is not zero. It returns what went to each stream, and what the terminal that
// both of them are has left on it.
func atAScreen(t *testing.T, stopped time.Duration, args ...string) (stdout, stderr, screen string, err error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if werr := os.WriteFile(path, []byte(slowlyConfig), 0o600); werr != nil {
		t.Fatal(werr)
	}
	t.Setenv("RTA_CONFIG", path)
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	reg := slowly(t)
	SetInstalled(reg)
	t.Cleanup(func() { SetInstalled(nil) })
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		if stopped > 0 {
			time.AfterFunc(stopped, cancel)
		}
		// The line and the command write to it in turn, as to a terminal, which takes both.
		var out, errOut, both lockedBuffer
		root := NewRoot(reg, "test")
		root.SetOut(io.MultiWriter(&out, &both))
		root.SetErr(io.MultiWriter(&errOut, &both))
		root.SetArgs(args)
		err = root.ExecuteContext(ctx)
		stdout, stderr, screen = out.String(), errOut.String(), onScreen(both.String())
	})
	return stdout, stderr, screen, err
}

// aTerminal makes standard output and standard error the terminal of a person, of TERM
// term, whose locale is UTF-8.
func aTerminal(t *testing.T, term string) {
	t.Helper()
	wasTTY, wasErr, wasDrawable := isTTY, stderrIsTerminal, drawable
	t.Cleanup(func() { isTTY, stderrIsTerminal, drawable = wasTTY, wasErr, wasDrawable })
	yes := func() bool { return true }
	isTTY, stderrIsTerminal, drawable = yes, yes, yes
	t.Setenv("TERM", term)
	t.Setenv("LC_ALL", "en_US.UTF-8")
}

// onScreen is what is left of s on a terminal: each row as the last thing drawn on it.
func onScreen(s string) string {
	rows := strings.Split(s, "\n")
	for i, row := range rows {
		if at := strings.LastIndex(row, "\r\x1b[K"); at >= 0 {
			row = row[at+len("\r\x1b[K"):]
		}
		rows[i] = row
	}
	return strings.Join(rows, "\n")
}

func TestACommandThatTakesAWhileSaysThatItIsStillRunning(t *testing.T) {
	aTerminal(t, "xterm-256color")
	out, errOut, screen, err := atAScreen(t, 0, "db", "status", "--host", "3500ms")
	if err != nil || !strings.Contains(out, "reached 3500ms") {
		t.Fatalf("%q, %v", out, err)
	}
	for _, want := range []string{"still running · 1s · ctrl-c quits", "still running · 2s · ctrl-c quits", "still running · 3s · ctrl-c quits"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("standard error does not say %q: %q", want, errOut)
		}
	}
	if screen != out {
		t.Errorf("on the screen: %q, want the answer alone: %q", screen, out)
	}
}

func TestACommandOverSeveralTargetsSaysHowManyHaveAnswered(t *testing.T) {
	aTerminal(t, "xterm-256color")
	out, errOut, screen, err := atAScreen(t, 0, "db", "status", "--profile", "shards")
	if err != nil || !strings.Contains(out, "reached 2500ms") || !strings.Contains(out, "reached 4500ms") {
		t.Fatalf("%q, %v", out, err)
	}
	for _, want := range []string{"2s · 0 of 2 targets answered · ctrl-c quits", "3s · 1 of 2 targets answered · ctrl-c quits"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("standard error does not say %q: %q", want, errOut)
		}
	}
	if strings.Count(errOut, "targets answered") != strings.Count(errOut, "still running") {
		t.Errorf("a target has a line of its own: %q", errOut)
	}
	if screen != out {
		t.Errorf("on the screen: %q, want the answer alone: %q", screen, out)
	}
}

// What a refusal says is on a row of its own, with nothing of the line on it.
func TestARefusalAfterAWhileIsDrawnWhereTheLineWas(t *testing.T) {
	aTerminal(t, "xterm-256color")
	_, errOut, screen, err := atAScreen(t, 0, "db", "status", "--host", "down-3500ms")
	if err == nil || !strings.Contains(errOut, "still running") {
		t.Fatalf("%v, %q", err, errOut)
	}
	if strings.Contains(screen, "still running") || !strings.Contains(screen, "check that it is up") {
		t.Errorf("on the screen: %q", screen)
	}
}

func TestTheLineIsForAPersonWhoReadsTheAnswerThere(t *testing.T) {
	no := func() bool { return false }
	for name, c := range map[string]struct {
		change func(t *testing.T)
		args   []string
	}{
		"json":                        {args: []string{"-o", "json"}},
		"yaml":                        {args: []string{"-o", "yaml"}},
		"an answer into a pipe":       {change: func(*testing.T) { isTTY = no }},
		"standard error into a file":  {change: func(*testing.T) { stderrIsTerminal = no }},
		"a dumb terminal":             {change: func(t *testing.T) { t.Setenv("TERM", "dumb") }},
		"no terminal named":           {change: func(t *testing.T) { t.Setenv("TERM", "") }},
		"a terminal that is asked at": {change: func(*testing.T) { drawable = no }},
		"a command of a second":       {args: []string{"--host", "1s"}},
	} {
		t.Run(name, func(t *testing.T) {
			aTerminal(t, "xterm-256color")
			if c.change != nil {
				c.change(t)
			}
			out, errOut, _, err := atAScreen(t, 0, append([]string{"db", "status"}, c.args...)...)
			if err != nil || !strings.Contains(out, "reached") {
				t.Fatalf("%q, %v", out, err)
			}
			if errOut != "" {
				t.Errorf("standard error has %q", errOut)
			}
		})
	}
}

func TestAReadThatAPersonStoppedSaysCancelled(t *testing.T) {
	aTerminal(t, "xterm-256color")
	if _, _, screen, err := atAScreen(t, 3*time.Second, "db", "status", "--host", "1m"); err == nil || screen != "cancelled\n" {
		t.Errorf("on the screen: %q, %v", screen, err)
	}
	if _, _, screen, err := atAScreen(t, time.Second, "db", "status", "--profile", "shards"); err == nil || screen != "cancelled\n" {
		t.Errorf("over several targets: %q, %v", screen, err)
	}
	t.Setenv("TERM", "dumb")
	if _, errOut, _, err := atAScreen(t, time.Second, "db", "status"); err == nil || errOut != "\ncancelled\n" {
		t.Errorf("on a terminal that erases nothing: %q", errOut)
	}
}

// A write may have done half of it, a program reads the error, and a timeout is no person's
// doing: each has the whole of what the command says.
func TestOnlyAReadStoppedByAPersonIsJustCancelled(t *testing.T) {
	for name, c := range map[string]struct {
		stopped time.Duration
		args    []string
		change  func()
	}{
		"a write":   {stopped: 3 * time.Second, args: []string{"reset", "--host", "1m"}},
		"json":      {stopped: 3 * time.Second, args: []string{"status", "--host", "1m", "-o", "json"}},
		"a timeout": {args: []string{"status", "--host", "down-3s"}},
		"standard error into a file": {
			stopped: 3 * time.Second, args: []string{"status", "--host", "1m"},
			change: func() { stderrIsTerminal = func() bool { return false } },
		},
	} {
		t.Run(name, func(t *testing.T) {
			aTerminal(t, "xterm-256color")
			if c.change != nil {
				c.change()
			}
			out, errOut, _, err := atAScreen(t, c.stopped, append([]string{"db"}, c.args...)...)
			if said := out + errOut; err == nil || !strings.Contains(said, "db.unreachable") || strings.Contains(said, "cancelled") {
				t.Errorf("%v: %q", err, said)
			}
		})
	}
}

// Six databases of which one hangs are why a person presses it, and five have answered.
func TestWhatHadAnsweredIsShownWhenTheRestIsStopped(t *testing.T) {
	aTerminal(t, "xterm-256color")
	_, _, screen, err := atAScreen(t, 3500*time.Millisecond, "db", "status", "--profile", "shards")
	if err == nil || !strings.Contains(screen, "reached 2500ms") || strings.Contains(screen, "reached 4500ms") {
		t.Errorf("%v: %q", err, screen)
	}
	// The other one did not fail, and nothing is wrong with it to look into.
	if !strings.Contains(screen, "shards/b: stopped before it answered") || !strings.HasSuffix(screen, "\ncancelled\n") {
		t.Errorf("on the screen: %q, want which one was stopped, and that it was", screen)
	}
	for _, wrong := range []string{"did not answer", "failed", "HINT"} {
		if strings.Contains(screen, wrong) {
			t.Errorf("the screen says %q of a read that a person stopped: %q", wrong, screen)
		}
	}
	// A program is told the same, and that the page is not whole.
	out, errOut, _, err := atAScreen(t, 3500*time.Millisecond, "db", "status", "--profile", "shards", "-o", "json")
	if err == nil || !strings.Contains(out, codeTargetStopped) || !strings.Contains(out+errOut, "core.profile.fanout.failed") {
		t.Errorf("%v: %q, %q", err, out, errOut)
	}
}

// One that had failed by itself before that is told as it was.
func TestATargetThatFailedBeforeTheRestWasStoppedKeepsItsReason(t *testing.T) {
	aTerminal(t, "xterm-256color")
	_, _, screen, err := atAScreen(t, 2*time.Second, "db", "status", "--profile", "ill")
	if err == nil || !strings.Contains(screen, "ill/a: the service did not answer") || !strings.Contains(screen, "ill/b: stopped before it answered") {
		t.Errorf("%v: %q", err, screen)
	}
}

// The dot counts for two, which is how wide some terminals draw it (textclean.Cells).
func TestTheLineFitsTheTerminal(t *testing.T) {
	const far = "3 of 6 targets answered"
	t.Setenv("LC_ALL", "en_US.UTF-8")
	for _, c := range []struct {
		cols int
		far  string
		want string
	}{
		{80, far, "still running · 12s · 3 of 6 targets answered · ctrl-c quits"},
		{64, far, "still running · 12s · 3 of 6 targets answered · ctrl-c quits"},
		{63, far, "still running · 12s · ctrl-c quits"},
		{80, "", "still running · 12s · ctrl-c quits"},
		{37, "", "still running · 12s · ctrl-c quits"},
		{36, "", "still running · 12s"},
		{20, "", "12s"},
		{3, far, ""},
	} {
		if got := waitingWords(12*time.Second, c.far, c.cols); got != c.want {
			t.Errorf("%d columns, %q: %q, want %q", c.cols, c.far, got, c.want)
		}
	}
	t.Setenv("LC_ALL", "C")
	if got := waitingWords(72*time.Second, "", 80); got != "still running - 1m12s - ctrl-c quits" {
		t.Errorf("in a locale without the dot: %q", got)
	}
}

// Every refusal and warning goes through these two, so each finds the row free.
func TestWhatIsDrawnOnStandardErrorTakesTheLineAway(t *testing.T) {
	for name, draw := range map[string]func(*bytes.Buffer) error{
		"an error": func(w *bytes.Buffer) error {
			return drawError(w, view.Errorf("a.b", "it broke"), cli.Options{Format: cli.Pretty})
		},
		"a warning": func(w *bytes.Buffer) error {
			return drawWarning(w, view.Errorf("a.b", "it broke"), cli.Options{Format: cli.Pretty})
		},
	} {
		synctest.Test(t, func(t *testing.T) {
			var out bytes.Buffer
			stop := waitline.Line{
				Out: &out, Free: func() bool { return true },
				Say: func(time.Duration) string { return "LINE" },
			}.Start(t.Context())
			defer stop()
			time.Sleep(waitline.Quiet)
			synctest.Wait()
			if err := draw(&out); err != nil {
				t.Fatal(err)
			}
			if left := onScreen(out.String()); strings.Contains(left, "LINE") || !strings.Contains(left, "it broke") {
				t.Errorf("%s: on the screen: %q", name, left)
			}
		})
	}
}

// Each of these fetches from the network, and a sweep does it once for each plugin.
func TestAPluginCommandThatTakesAWhileSaysSo(t *testing.T) {
	wasInstall, wasOne, wasAll, wasAttach, wasUpdate := installPlugin, upgradePlugin, upgradeEveryPlugin, attachIndex, updateIndexes
	t.Cleanup(func() {
		installPlugin, upgradePlugin, upgradeEveryPlugin, attachIndex, updateIndexes = wasInstall, wasOne, wasAll, wasAttach, wasUpdate
	})
	refused := view.Errorf("plugin.fetch.failed", "the index did not answer")
	wait := func() { time.Sleep(3500 * time.Millisecond) }
	installPlugin = func(context.Context, string) (plugindist.Report, *view.Error) {
		wait()
		return plugindist.Report{}, refused
	}
	upgradePlugin = func(context.Context, string) (plugindist.Upgraded, *view.Error) {
		wait()
		return plugindist.Upgraded{UpToDate: true}, nil
	}
	upgradeEveryPlugin = func(_ context.Context, _ string, over func(done, of int)) []plugindist.UpgradeOutcome {
		over(0, 2)
		time.Sleep(2500 * time.Millisecond)
		over(1, 2)
		time.Sleep(time.Second)
		return []plugindist.UpgradeOutcome{{Upgraded: plugindist.Upgraded{UpToDate: true}}}
	}
	attachIndex = func(context.Context, string, string, string) *view.Error { wait(); return nil }
	updateIndexes = func(context.Context, string) *view.Error { wait(); return nil }

	for args, want := range map[string]string{
		"plugin install lab/pg":              "still running · 3s · ctrl-c quits",
		"plugin upgrade pg":                  "still running · 3s · ctrl-c quits",
		"plugin upgrade --all":               "still running · 3s · 1 of 2 plugins checked · ctrl-c quits",
		"plugin index add lab https://x.lab": "still running · 3s · ctrl-c quits",
		"plugin index update":                "still running · 3s · ctrl-c quits",
	} {
		t.Run(args, func(t *testing.T) {
			aTerminal(t, "xterm-256color")
			out, errOut, screen, err := atAScreen(t, 0, strings.Fields(args)...)
			if (err != nil) != strings.Contains(args, "install") || !strings.Contains(errOut, want) {
				t.Errorf("%v: %q, want %q", err, errOut, want)
			}
			if strings.Contains(screen, "running") || !strings.HasPrefix(screen, out) {
				t.Errorf("on the screen: %q, want the answer and nothing of the line: %q", screen, out)
			}
			if _, errOut, _, _ = atAScreen(t, 0, append(strings.Fields(args), "-o", "json")...); strings.Contains(errOut, "running") {
				t.Errorf("for a program: %q", errOut)
			}
		})
	}
}

// What such a command says before it is done stands on a row of its own, and the line is
// back while it goes on.
func TestWhatAPluginCommandSaysOnTheWayIsNotOnTheLine(t *testing.T) {
	stubMoves(t)
	older := upgradePlugin
	upgradePlugin = func(ctx context.Context, name string) (plugindist.Upgraded, *view.Error) {
		time.Sleep(2 * time.Second)
		return older(ctx, name)
	}
	wasTerminal, wasAsk := confirmTerminal, askLine
	t.Cleanup(func() { confirmTerminal, askLine = wasTerminal, wasAsk })
	confirmTerminal = func() bool { return true }
	askLine = func(context.Context, string) (string, error) { return "n\n", nil }

	aTerminal(t, "xterm-256color")
	_, errOut, screen, err := atAScreen(t, 0, "plugin", "upgrade", "hello")
	if err == nil || !strings.Contains(errOut, "still running") || !strings.HasPrefix(screen, "hello 1.4.0 is installed") {
		t.Errorf("a question on the way: %v, on the screen %q", err, screen)
	}

	s := newOfferSession(t)
	s.terminal, s.answer = true, true
	ask, attach, wasInstall := askToAttach, attachFirstPartyIndex, installPlugin
	t.Cleanup(func() { installPlugin = wasInstall })
	askToAttach = func(url string) (bool, error) { time.Sleep(2 * time.Second); return ask(url) }
	attachFirstPartyIndex = func(ctx context.Context) *view.Error { time.Sleep(3 * time.Second); return attach(ctx) }
	installPlugin = func(context.Context, string) (plugindist.Report, *view.Error) {
		if s.attached == 0 {
			return plugindist.Report{}, view.Errorf("plugin.index.none", "no index is attached")
		}
		return plugindist.Report{}, view.Errorf("plugin.fetch.failed", "the index did not answer")
	}
	_, errOut, screen, err = atAScreen(t, 0, "plugin", "install", "pg")
	if err == nil || strings.Count(errOut, "still running") < 2 || strings.Contains(screen, "running") {
		t.Errorf("an index attached on the way: %v, %q, on the screen %q", err, errOut, screen)
	}
	for _, want := range []string{"\nattaching https://", "\nattached official"} {
		if !strings.Contains(screen, want) {
			t.Errorf("%q is not a row of the screen: %q", want, screen)
		}
	}
}
