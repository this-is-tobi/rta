//go:build linux || darwin

// Package collector keeps the garbage collector out of the start of rta. It is
// imported for that alone, by cmd/rta.
package collector

import (
	"os"
	"runtime"
	"runtime/debug"
)

// startPercent is the collector's percentage while rta starts, which puts its first
// collection at four times the heap the runtime's own does. Every command that
// answers and exits has done so by then.
const startPercent = 400

// Here and not in main, which is too late: by then the packages of this binary have
// come to the heap the runtime first collects at. The language says which package is
// initialized next, the first by import path of those that wait for no other, so one
// that needs the standard library alone comes before nearly all of them, rta's own
// included.
func init() { putOff() }

// putOff keeps the garbage collector out of a start.
//
// The runtime first collects at a heap of 4 MB, and the packages of this binary and
// the command tree come to more than that by themselves. So every command was
// interrupted two or three times to look through a heap that was nearly all live,
// in a process about to exit, and so was the hook an AI CLI runs at every tool call.
//
// **For the start and not for good**, because a server and the TUI run for days, and
// at this percentage a heap grows to five times what is live before it is looked at.
// The first collection hands the pace back: nothing refers to the object made here,
// so that collection finds it, and there always is one, since the runtime makes one
// every two minutes of a process that needs none.
//
// An operator who set GOGC is asking for a pace of their own and keeps it, and
// GOMEMLIMIT is held to whatever the percentage.
func putOff() {
	if os.Getenv("GOGC") != "" {
		return
	}
	usual := debug.SetGCPercent(startPercent)
	// Of a pointer, so that it is not put in a block with other small values that
	// something does refer to.
	runtime.AddCleanup(new(*int), func(percent int) { debug.SetGCPercent(percent) }, usual)
}
