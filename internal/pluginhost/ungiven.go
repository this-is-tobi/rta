package pluginhost

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// ungiven is verr, a failure of the plugin's own, with the access that it was started
// without in its hint, where that is what stands behind it. asks is what the plugin
// declares that it needs, and kept whether anything keeps it from a file at all: macOS, and
// strict on Linux.
//
// A plugin that was just installed was given nothing yet, and its first call failed with
// "open ~/.kube/config: operation not permitted" and not a word more, which reads as a
// broken installation. Where the kubeconfig is one that KUBECONFIG names, the plugin is not
// told of it, and said that there is no context, under a hint about the variable that was
// set all along. `rta doctor` names the decision that is waiting, to whoever thinks of
// asking it.
//
// Two things are known here, and no more is made of a failure. One that names a file in a
// location that this launch denies is about that denial, whatever program says it, and the
// plugin's hint gives way. And the kubeconfig is what the host tells a plugin of, or does
// not, so whatever it says without it can be for the want of it: there its own hint stays,
// after. Of the other locations only the first is asked. terraform asks for two clouds, and
// is whole without either on a state that is kept in a file.
func (d DenySet) ungiven(id string, sf plugin.Surface, asks []plugin.Need, kept bool, verr *view.Error) *view.Error {
	var denied plugin.Need
	if kept {
		denied = d.deniedIn(verr.Message, asks)
	}
	ns, out := plugin.Namespace(id), *verr
	switch {
	case denied != "" && !slices.Contains(asks, denied):
		out.Hint = "rta keeps " + ns + " from the " + string(denied) + " credential location, which " + ns +
			" does not ask to read, so there is no access to give"
		return &out
	case denied != "":
		out.Hint = noAccess(ns, sf, asks, denied)
	case d.kubeconfigKept(asks, kept):
		out.Hint = noAccess(ns, sf, asks, plugin.NeedKubeconfig)
		if verr.Hint != "" {
			out.Hint += ". Otherwise, " + verr.Hint
		}
	default:
		return verr
	}
	// A tile says it in the failure's place: nothing is broken where a decision was not
	// made, and what a plugin says there of a machine without a kubeconfig is wrong of one
	// that has it.
	first, _, _ := strings.Cut(out.Hint, ". Otherwise, ")
	out.Absent = first + "."
	return &out
}

// withoutKubeconfig is v, what the plugin answered, warning where it answered without the
// kubeconfig of this machine: with an empty list of contexts, or from another file, about a
// cluster that is not the one meant.
func (d DenySet) withoutKubeconfig(id string, sf plugin.Surface, asks []plugin.Need, kept bool, v view.View) view.View {
	if !d.kubeconfigKept(asks, kept) {
		return v
	}
	ns := plugin.Namespace(id)
	// Before what the plugin warns of itself, which this can be the cause of.
	return view.WithWarnings(v, append([]view.Error{{
		Code:    "plugin.access.missing",
		Message: ns + " answered without the kubeconfig of this machine",
		Hint:    noAccess(ns, sf, asks, plugin.NeedKubeconfig),
	}}, view.WarningsOf(v)...))
}

// noAccess says that need was not given, and how it is, to the reader on sf. The command
// names it where the plugin asks for others as well: without a name it gives them all.
func noAccess(ns string, sf plugin.Surface, asks []plugin.Need, need plugin.Need) string {
	command := "plugin access add " + ns
	if len(asks) > 1 {
		command += " " + string(need)
	}
	said := ns + " has no access to " + string(need) + ", a credential location it asks to read: "
	if sf == plugin.SurfaceMCP {
		return said + plugin.AskOperator(command)
	}
	return said + "`rta " + command + "` gives it"
}

// deniedIn is the need whose credential location holds a file that msg says may not be
// opened, "" for none that this launch denies. The words are macOS's for what a profile
// denies, and each program puts them and the path in an order of its own.
//
// What the plugin asks for is looked at first: a kubeconfig kept in ~/.aws is in both.
func (d DenySet) deniedIn(msg string, asks []plugin.Need) plugin.Need {
	if !strings.Contains(strings.ToLower(msg), "operation not permitted") {
		return ""
	}
	locations := tier2()
	locations[plugin.NeedKubeconfig] = slices.Concat(locations[plugin.NeedKubeconfig], d.kubeconfigs)
	for _, need := range slices.Concat(asks, plugin.Needs()) {
		if slices.Contains(d.granted, need) {
			continue
		}
		for _, location := range locations[need] {
			if slices.ContainsFunc(spellings(location), func(at string) bool { return namesIn(msg, at) }) {
				return need
			}
		}
	}
	return ""
}

// namesIn is whether msg names location or what is inside it: ~/.aws, and not ~/.aws-old.
func namesIn(msg, location string) bool {
	for {
		_, after, found := strings.Cut(msg, location)
		if !found {
			return false
		}
		next, _ := utf8.DecodeRuneInString(after)
		if after == "" || !unicode.IsLetter(next) && !unicode.IsDigit(next) && !strings.ContainsRune("-_.", next) {
			return true
		}
		msg = after
	}
}

// kubeconfigKept is whether this machine has a kubeconfig that the plugin asks to read and
// was started without: one that KUBECONFIG or the configuration names, which it was not told
// of, or kubectl's own in ~/.kube where the launch denies that.
func (d DenySet) kubeconfigKept(asks []plugin.Need, kept bool) bool {
	if !slices.Contains(asks, plugin.NeedKubeconfig) || slices.Contains(d.granted, plugin.NeedKubeconfig) {
		return false
	}
	files := d.kubeconfigs
	if home := paths.Home(); kept && home != "" {
		files = append(slices.Clone(files), filepath.Join(home, ".kube", "config"))
	}
	return slices.ContainsFunc(files, func(f string) bool {
		_, err := os.Stat(f)
		return err == nil
	})
}
