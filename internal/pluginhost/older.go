package pluginhost

import (
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// CodeOlder is the refusal of a plugin built on an rta SDK older than 0.98.0, which
// answers over gRPC through go-plugin and not over the connection rta gives it
// (internal/frames).
const CodeOlder = "plugin.older"

// older is that refusal for the program at path that ended having written w, or nil for
// any other.
//
// go-plugin looks for a value of its own in frames.Variable, and ends a program that
// finds another with this sentence: it is all there is to know one by. Told as any
// program that stops at once, it was "exited before it answered" and the command that
// stops rta launching it, about a file with nothing wrong and a newer build to be had.
//
// On a line of its own, as go-plugin writes it. A plugin of today that has a program of
// that kind under it, and stops because that one did, may say so in a sentence that has
// this one in it, and there is no newer build to be had of that.
//
// In the same words for every plugin, so that a load says it once for all of them
// (internal/app's ReportLoadProblems).
func older(path string, w *lastWords) *view.Error {
	if !w.wroteLine("This binary is a plugin. These are not meant to be executed directly.") {
		return nil
	}
	return view.Errorf(CodeOlder, "a plugin built on an rta SDK older than 0.98.0 does not run on this rta").
		WithHint(newerBuild(path, plugin.SurfaceCLI))
}

// newerBuild is how the plugin at path that was refused as older is replaced, said to who
// reads it on sf.
//
// The indexes first: an upgrade installs what they said when they were last read, which
// for somebody who has just upgraded rta is the build they already have. One in the system
// root is no command's to replace: no upgrade looks at it, and the operator may not write
// where it is.
func newerBuild(path string, sf plugin.Surface) string {
	if Beneath(path, SystemStore()) || Beneath(path, SystemBin()) {
		return "it was installed with the image or the package this rta is from, and a newer one of that " +
			"brings a newer build"
	}
	if sf == plugin.SurfaceMCP {
		return plugin.AskOperator("plugin index update") + " and then `rta plugin upgrade --all`, " +
			"which installs the newer build"
	}
	return "`rta plugin index update` and then `rta plugin upgrade --all` install the newer builds your " +
		"indexes have; one you build yourself needs rta v0.98.0 or later in its go.mod"
}
