package pkg

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/procgroup"
	"github.com/this-is-tobi/rta/internal/waitline"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// upgradeTimeout bounds one upgrade. A distribution upgrade downloads and
// installs for minutes; past this something is stuck on a prompt rta cannot
// answer, and the person needs the terminal back.
const upgradeTimeout = 20 * time.Minute

// runUpgrade is the seam for the one mutating exec: tests record what would
// have run, and the real one streams the manager's own output to the
// terminal, because an upgrade's progress is something to watch.
var runUpgrade = runUpgradeCommand

// runUpgradeCommand runs from workDir too, where the outdated rows were read:
// mise upgrades the tools of the directory it runs in, so an upgrade started
// in a project acted on that project's tools rather than the ones its row
// named.
func runUpgradeCommand(ctx context.Context, argv []string, out io.Writer) error {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = workDir()
	cmd.Stdin = nil
	cmd.Stdout = out
	cmd.Stderr = out
	// procgroup.WaitDelay's reason. It matters here on the TUI path, where out is a
	// buffer and so a pipe; at a terminal out is the terminal itself and
	// there is nothing to hold.
	cmd.WaitDelay = procgroup.WaitDelay
	if err := cmd.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return err
	}
	return nil
}

var isRoot = func() bool { return os.Geteuid() == 0 }

func upgradeCapability() plugin.Capability {
	return host(plugin.Capability{
		ID:      "pkg.upgrade",
		Flash:   true,
		Summary: "Bring one manager's packages, one package, or one of your own binaries up to date",
		// The command somebody would have typed for it.
		Keywords: managerKeywords,
		// Destructive, and off the MCP surface with the rest of the
		// namespace (host's wrapper). It mutates the host — replaces binaries
		// on $PATH, and under a system manager touches everything the machine
		// runs — and an agent holding that is the authority-expanding shape
		// the harness deny lists exist for. Not "with a grant": not here.
		Safety:     plugin.Destructive,
		Idempotent: false,
		Scope:      "target",
		Description: "One target per call, never everything: a manager name upgrades what that " +
			"manager has behind (or the one `package` of it), and a name from `plugins: pkg: " +
			"tools:` installs that binary's latest GitHub release in place — fetched, hashed, " +
			"checked against the digest the release publishes, extracted, and swapped in " +
			"atomically, the path plugin install walks. Only a .tar.gz or a bare binary " +
			"is taken, and nothing is placed that is not a program this machine runs. " +
			"A binary that is a link on $PATH, a krew plugin or a Homebrew formula, is " +
			"refused: what made the link upgrades what it points at.\n\n" +
			"rta never runs sudo. apt, dnf, apk and pacman need root: as root this runs " +
			"them; otherwise it prints the exact command and refuses. A release that " +
			"publishes no digest is refused unless `unverified` says you accept that.\n\n" +
			"A dry run prints what would run.",
		Inputs: []plugin.Field{
			{Name: "target", Type: plugin.String, Positional: true, Required: true,
				Help: "a manager (brew, apt, mise, npm, go, …) or a tool from `plugins: pkg: tools:`",
				Suggest: func(ctx context.Context, req plugin.Request) []string {
					names := managerNames()
					if tools, verr := parseTools(req.StringSlice("tools")); verr == nil {
						for _, t := range tools {
							names = append(names, t.Bin)
						}
					}
					return names
				}},
			{Name: "package", Type: plugin.String,
				Help: "one package under that manager; everything it has behind when omitted (cargo and go need one)"},
			{Name: "unverified", Type: plugin.Bool, Local: true,
				Help: "install a release that publishes no digest — on your word alone"},
			toolsField(),
		},
		Run: runUpgradeCapability,
	})
}

func runUpgradeCapability(ctx context.Context, req plugin.Request) (view.View, error) {
	// As given, never trimmed: the target is this capability's record, and a
	// record is judged as the call spells it, so " brew" is not the target a
	// grant on brew covers nor the one a person approving the call read.
	// Every manager and tool is named without white space around it, so such
	// a target names none, and is refused below as unknown, quoted.
	target := req.String("target")
	pkg := strings.TrimSpace(req.String("package"))
	// The name lands in a manager's argv as a bare positional, so one
	// beginning with a dash would reach it as a flag — the refusal
	// internal/tunnel makes of a coordinate, for the same reason.
	if strings.HasPrefix(pkg, "-") {
		return nil, view.Errorf("pkg.upgrade.package", "%q is not a package name", pkg).
			WithHint("a name beginning with a dash would reach the manager as a flag").WithInput("package")
	}

	if m, ok := managerByName(target); ok {
		return upgradeManager(ctx, req, m, pkg)
	}
	tools, verr := parseTools(req.StringSlice("tools"))
	if verr != nil {
		return nil, verr
	}
	for _, t := range tools {
		if t.Bin == target {
			if pkg != "" {
				return nil, view.Errorf("pkg.upgrade.package", "%s does not apply to a tool; %s is one binary",
					req.Surface().InputName("package"), target).WithInput("package")
			}
			v, verr := installTool(ctx, req.Surface(), newRegistryClient(), t, req.Bool("unverified"), req.DryRun)
			if verr != nil {
				return nil, verr
			}
			return v, nil
		}
	}
	return nil, view.Errorf("pkg.upgrade.unknown", "%q is neither a manager pkg knows nor a tool in `plugins: pkg: tools:`", target).
		WithHint("managers: " + strings.Join(allManagerNames(), ", ") + "; tools are the bin names in your config").WithInput("target")
}

func upgradeManager(ctx context.Context, req plugin.Request, m manager, pkg string) (view.View, error) {
	path, err := lookPath(m.bin)
	if err != nil {
		return nil, view.Errorf("pkg.manager.missing", "%s is not on this machine's PATH", m.bin)
	}
	if why := m.osOwned(path); why != "" {
		return nil, view.Errorf("pkg.manager.system", "%s at %s is %s, and pkg does not upgrade it", m.name, path, why).
			WithHint("install a Ruby of your own (mise, rbenv, Homebrew) and its gems are read and upgraded here")
	}
	argv := m.upgrade(pkg)
	if argv == nil {
		return nil, view.Errorf("pkg.upgrade.package", "%s upgrades one package at a time", m.name).
			WithHint("`" + req.Surface().Call("pkg.outdated", plugin.Arg{Name: "manager", Value: m.name, Positional: true}) +
				"` lists them; give one in " + req.Surface().InputName("package")).WithInput("package")
	}
	if m.name == "go" && pkg != "" {
		// `go install` wants the package path, and the binary carries it.
		target, verr := goInstallTarget(ctx, pkg)
		if verr != nil {
			return nil, verr
		}
		argv = []string{"go", "install", target + "@latest"}
	}
	cmd := strings.Join(argv, " ")
	if m.root && !isRoot() {
		return nil, view.Errorf("pkg.upgrade.root", "%s needs root, and rta is not root", m.name).
			WithHint("rta never runs sudo; run it yourself: sudo " + cmd)
	}
	if req.DryRun {
		return view.Text{Body: "would run: " + cmd}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, upgradeTimeout)
	defer cancel()
	// From a shell the manager's output streams to the terminal as it
	// happens, because an upgrade's progress is something to watch. The TUI
	// owns that terminal for as long as the run takes — the outdated and
	// tools rows reach this handler from it — and a manager writing to
	// stderr underneath bubbletea draws over the screen. There the output is
	// kept instead and shown only when the manager fails: a success is the
	// fixed confirmation the launching view flashes on its footer, and a
	// failure has no "above" to point at, so its hint carries the manager's
	// last words.
	fromTUI := req.Surface() == plugin.SurfaceTUI
	var captured strings.Builder
	var out io.Writer = os.Stderr
	if fromTUI {
		out = &captured
	}
	defer waitline.Hold()()
	if err := runUpgrade(ctx, argv, out); err != nil {
		hint := "the manager's own output above says why"
		if fromTUI {
			hint = lastLines(captured.String(), 10)
		}
		return nil, view.Errorf("pkg.upgrade.failed", "%s: %v", cmd, err).WithHint(hint)
	}
	return view.Text{Body: "ran: " + cmd}, nil
}

// lastLines is the tail of a manager's output — where it says what went
// wrong — or a sentence when it said nothing at all.
func lastLines(output string, n int) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return "the manager printed nothing before it failed"
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
