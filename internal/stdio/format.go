package stdio

import "sync/atomic"

// machine is whether what this process writes to standard output is for a
// program to parse. A package variable for the reason claimed is one: standard
// output is the process's own, and a capability is asked for its answer with a
// request and nothing else.
var machine atomic.Bool

// SetMachineReadable records whether the format a command's result is written in
// is one a program parses, json or csv and not the drawing a person reads. The
// command line sets it once it has resolved that format, before the command runs
// (app.NewRoot).
//
// Said by the one that resolves it, and not worked out again where it is needed. A
// format is asked for by a flag, by RTA_OUTPUT or by the config file, each over the
// next, and a reader of the arguments and the environment alone missed the file:
// under `output: json` in it, json was written of a listing cut for a screen.
func SetMachineReadable(is bool) { machine.Store(is) }

// MachineReadable reports whether the result is written in a format a program
// parses. False where no command line resolved one, in a test or a program that
// uses rta as a library, which is a result nobody asked a format of.
func MachineReadable() bool { return machine.Load() }
