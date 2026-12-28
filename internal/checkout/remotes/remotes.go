// Package remotes holds the remotes of the git checkout rta works in, for the
// host that says which they are and for Resolve, which fills an input declaring
// plugin.Field.Checkout from them.
//
// A package of its own because neither side can hold it. pkg/plugin is what a
// plugin's author reads, and which checkout is read is never a plugin's to say.
// internal/checkout, which reads one, decodes it with go-git, and pkg/plugin
// importing that would have every plugin require go-git to compile.
package remotes

import "sync/atomic"

// Remote is one remote of the git checkout rta works in: the host it is on,
// lower case and without a port, and the path of the repository there, with
// no leading or trailing slash and no `.git`.
type Remote struct {
	Host string
	Path string
}

// known is how Resolve learns the remotes of the checkout rta works in, the
// one it tracks first. Nil until a host says otherwise, so a plugin
// process and every test built on sdktest resolve as though rta stood
// nowhere: a test that read the checkout it happened to run in would pass in
// one clone and fail in a fork of it.
var known atomic.Pointer[func() []Remote]

// Set tells Resolve where rta is working, for the inputs that declare
// plugin.Field.Checkout: read is asked once per resolve that has such an input,
// and is the host's to make cheap — it reads the checkout once per process.
// Nil is no checkout, which is what a server reached over HTTP has: the
// directory it was started in is nothing the agent at the far end works in.
//
// The host's call, never a plugin's: which directory is read, and which of
// its files a server may open to read it, is the boundary's to decide.
//
// It answers the reader it replaced, nil for none, for a command that sets
// its own for as long as it runs and puts the process's back when it returns.
func Set(read func() []Remote) (previous func() []Remote) {
	var next *func() []Remote
	if read != nil {
		next = &read
	}
	if old := known.Swap(next); old != nil {
		return *old
	}
	return nil
}

// Known is the remotes of the checkout rta works in, the tracked one first, and
// none when the host set no checkout: for Resolve, and for a surface that says
// an input may be left out because of them, which it can say truthfully only
// where there are some.
func Known() []Remote {
	read := known.Load()
	if read == nil {
		return nil
	}
	return (*read)()
}
