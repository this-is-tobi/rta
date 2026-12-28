package pkg

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The managers that run as the person: Homebrew and mise.

func brewManager() manager {
	return manager{
		name: "brew", bin: "brew",
		list: func(ctx context.Context, _ *registryClient) ([]outdated, *view.Error) {
			out, verr := run(ctx, "brew", "outdated", "--json=v2")
			if verr != nil {
				return nil, verr
			}
			type behind struct {
				Name      string   `json:"name"`
				Installed []string `json:"installed_versions"`
				Current   string   `json:"current_version"`
				Pinned    bool     `json:"pinned"`
				PinnedAt  string   `json:"pinned_version"`
			}
			var doc struct {
				Formulae []behind `json:"formulae"`
				Casks    []behind `json:"casks"`
			}
			if err := json.Unmarshal([]byte(out), &doc); err != nil {
				return nil, view.Errorf("pkg.brew.unreadable", "brew outdated --json=v2 could not be read: %v", err)
			}
			var rows []outdated
			for _, p := range slices.Concat(doc.Formulae, doc.Casks) {
				row := outdated{Manager: "brew", Name: p.Name, Current: last(p.Installed), Latest: p.Current}
				if p.Pinned {
					row.Pinned = cmp.Or(p.PinnedAt, row.Current)
				}
				rows = append(rows, row)
			}
			return rows, nil
		},
		upgrade: func(pkg string) []string {
			if pkg == "" {
				return []string{"brew", "upgrade"}
			}
			return []string{"brew", "upgrade", pkg}
		},
	}
}

func last(v []string) string {
	if len(v) == 0 {
		return "-"
	}
	return v[len(v)-1]
}

func miseManager() manager {
	return manager{
		name: "mise", bin: "mise",
		list: func(ctx context.Context, _ *registryClient) ([]outdated, *view.Error) {
			out, verr := run(ctx, "mise", "outdated", "--json")
			if verr != nil {
				return nil, verr
			}
			// {"node": {"current": "20.1.0", "latest": "22.0.0", ...}, ...}
			var doc map[string]struct {
				Current string `json:"current"`
				Latest  string `json:"latest"`
			}
			if strings.TrimSpace(out) == "" {
				return nil, nil
			}
			if err := json.Unmarshal([]byte(out), &doc); err != nil {
				return nil, view.Errorf("pkg.mise.unreadable", "mise outdated --json could not be read: %v", err)
			}
			var rows []outdated
			for tool, v := range doc {
				if versionless(v.Current, v.Latest) {
					continue
				}
				rows = append(rows, outdated{Manager: "mise", Name: tool, Current: v.Current, Latest: v.Latest})
			}
			return rows, nil
		},
		upgrade: func(pkg string) []string {
			if pkg == "" {
				return []string{"mise", "upgrade"}
			}
			return []string{"mise", "upgrade", pkg}
		},
	}
}
