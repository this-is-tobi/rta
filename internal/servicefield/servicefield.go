// Package servicefield is how the conformance suite (pkg/sdk/sdktest) asks
// pkg/plugin the one thing about an input that the SDK tells nobody else:
// whether a plugin.Service declared it, and what became of it since.
//
// **Internal, because only the suite can use the answer.** It holds in the
// process that built the declaration and nowhere else: nothing of it crosses the
// wire, so to the host every input of every plugin is one no Service declared.
// Exported, it would be a question that answers wrong everywhere but in a
// plugin's own test, and a promise to keep once somebody relied on it.
package servicefield

// Read reports whether field, a plugin.Field, came out of a Service's Fields,
// and which of the things a Service relies on a plugin has changed since, worded
// for a sentence, "" for none. pkg/plugin sets it, since it can import this
// package and this one cannot import it.
var Read func(field any) (declared bool, changed string)
