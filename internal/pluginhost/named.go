package pluginhost

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// CheckPath is a path an operator names for a plugin to read under strict
// confinement (`rta plugin access add <name> --path`), made absolute, or why
// it may not be one.
//
// **The worst a named path can do is what the macOS profile already lets every
// plugin read**, and these refusals are what holds it there: that profile
// denies rta's own state and the credential locations, and lets everything
// else be read. So a path is refused:
//
//   - inside rta's own state, which no plugin reads by any grant;
//   - inside a credential location, which a plugin reaches only by declaring
//     the need for it, so that its own request is the one way there — a path
//     that could name ~/.ssh would be a need nobody declared;
//   - inside what an AI client signs in with, which no plugin reads by any
//     grant either;
//   - the home directory, or one above it, which would hand over every file of
//     it at once and is no answer to "where is the CA";
//   - one that is not there, since a grant for a path that does not exist is
//     a rule about whatever is put there later.
//
// A path that holds one of those is not refused:
// the launch carves them out of it (strictPolicy), as it does out of /etc.
// Each rule is asked of the path as given and of where it leads, since the
// kernel follows a link before it looks, and of what is there and not of the
// name alone (within).
func CheckPath(raw string) (string, *view.Error) {
	bad := func(format string, args ...any) *view.Error {
		return view.Errorf("plugin.access.path", format, args...).WithInput("path")
	}
	p := filepath.Clean(plugin.ExpandHome(raw))
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if _, err := os.Stat(p); err != nil {
		return "", bad("%s is not there to read: %v", p, err)
	}
	var homes []string
	if home, _ := os.UserHomeDir(); home != "" {
		for _, h := range withTarget(home) {
			homes = append(homes, h, filepath.Join(dataVolume, h))
		}
	}
	for _, form := range withTarget(p) {
		at := above(form)
		if slices.ContainsFunc(homes, func(h string) bool { return within(h, above(h), form) }) {
			return "", bad("%s holds the home directory, and a plugin is given a path to read, never all of it", form).
				WithHint("name the directory the file is in")
		}
		for _, own := range append(tier1(), paths.OwnFiles()...) {
			if slices.ContainsFunc(withTarget(own), func(o string) bool { return within(form, at, o) }) {
				return "", bad("%s is rta's own state, which no plugin reads", form)
			}
		}
		for _, signIn := range signIns() {
			if slices.ContainsFunc(withTarget(signIn), func(s string) bool { return within(form, at, s) }) {
				return "", bad("%s is what an AI client signs in with, which no plugin reads", form)
			}
		}
		for need, locations := range tier2() {
			for _, location := range locations {
				if slices.ContainsFunc(withTarget(location), func(l string) bool { return within(form, at, l) }) {
					return "", bad("%s is in %s, the %s credential location, which a plugin reads only when it declares that it needs it",
						form, location, need).
						WithHint("`rta plugin access add <name> " + string(need) + "` gives it to a plugin that declares it")
				}
			}
		}
	}
	return p, nil
}

// above is p and every directory above it, as the file system has them, less what is not
// there.
func above(p string) []os.FileInfo {
	var out []os.FileInfo
	for {
		if info, err := os.Stat(p); err == nil {
			out = append(out, info)
		}
		up := filepath.Dir(p)
		if up == p {
			return out
		}
		p = up
	}
}

// within is inside for a path that is there, whatever it is called: root is one of the
// directories above it, or it.
//
// **By what they are and not by their names alone.** macOS finds ~/.codex/auth.json as
// ~/.CODEX/AUTH.json, and all of the person's files a second time under dataVolume, and a
// path was named for a plugin under each of those that is refused under its own.
func within(p string, above []os.FileInfo, root string) bool {
	if inside(p, root) {
		return true
	}
	at, err := os.Stat(root)
	return err == nil && slices.ContainsFunc(above, func(dir os.FileInfo) bool { return os.SameFile(dir, at) })
}
