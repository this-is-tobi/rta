package pkg

import (
	"context"
	"regexp"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func managersCapability() plugin.Capability {
	return host(plugin.Capability{
		ID:         "pkg.managers",
		Title:      "Package managers",
		Summary:    "Which package managers this machine has, with version and path — and which of the ones pkg knows are not here",
		Keywords:   managerKeywords,
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "One row per manager pkg knows, present or not. Detection is a $PATH lookup " +
			"and the version is what `<manager> --version` says, so this answers in a moment " +
			"where `pkg.overview` asks every manager what is behind first. An absent row is " +
			"the diagnostic: a manager installed in a shell whose $PATH this process does " +
			"not share shows up here as absent, and that is why `pkg.overview` finds nothing.",
		// The managers table is where somebody learns which managers rta sees; the
		// next question is what one of them has behind, and the column is named
		// for pkg.outdated's input so the row answers it.
		Actions: []plugin.Action{{Key: "o", Label: "outdated", Target: "pkg.outdated", Source: plugin.ActionRow}},
		Run: func(ctx context.Context, _ plugin.Request) (view.View, error) {
			return managersTable(ctx), nil
		},
	})
}

// managersTable is the answer. The first column is named `manager` for
// pkg.outdated's input, so `o` on a row in the TUI lists that manager's
// packages with nothing to type.
func managersTable(ctx context.Context) view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Manager"},
		{Name: "Binary"},
		{Name: "Path"},
		{Name: "Version"},
		{Name: "Root"},
		{Name: "Status", Kind: view.KindStatus},
	}}
	for _, m := range managers() {
		root := "-"
		if m.root {
			root = "yes"
		}
		path, err := lookPath(m.bin)
		if err != nil {
			t.Add(view.Plain(m.name), view.Plain(m.bin), view.Plain("-"), view.Plain("-"), view.Plain(root), view.Status("absent", view.GradeInfo))
			continue
		}
		status := view.Status("ok", view.GradeOK)
		if why := m.osOwned(path); why != "" {
			status = view.Status("skipped — "+why, view.GradeInfo)
		}
		t.Add(view.Plain(m.name), view.Plain(m.bin), view.Plain(path), view.Plain(managerVersion(ctx, m)), view.Plain(root), status)
	}
	t.Total = len(t.Rows)
	return t
}

// managerVersion asks the manager for its version and reads the number out of
// what it prints. Every manager here answers `--version` except go, whose
// spelling is `go version`; the outputs range from a bare "10.8.2" to
// "Homebrew 4.3.10" to pacman's multi-line banner, and the version is the
// first thing in the first line that looks like one. Only an exit of zero is
// an answer, as for a listed tool's (askedVersion): a failure prints an
// error, and a number in it is not the manager's version.
func managerVersion(ctx context.Context, m manager) string {
	argv := m.version
	if argv == nil {
		argv = []string{m.bin, "--version"}
	}
	out, verr := run(ctx, argv[0], argv[1:]...)
	if verr != nil {
		return "-"
	}
	return parseVersion(out)
}

var versionRE = regexp.MustCompile(`\d+\.\d+[0-9A-Za-z.\-+]*`)

func parseVersion(out string) string {
	line := firstLine(out, "")
	v := versionRE.FindString(line)
	if v == "" {
		return "-"
	}
	return v
}
