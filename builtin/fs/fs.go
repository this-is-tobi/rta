// Package fs is the built-in filesystem plugin: what is taking up the space,
// what does this directory actually contain, what is in this file, and is it
// the one it claims to be.
//
// It is not a file manager and does not try to be find(1). Three questions
// get answered because their shell equivalent is a pipeline people look up
// every time: `du -sh * | sort -h | tail -20`, `tree -L 2` with sizes it does
// not show, and `shasum -a 256 file` compared against a checksum by eye. None
// of them is hard; all of them are fiddly enough that the answer arrives slower
// than the question deserves. The fourth, fs.show, is the look inside that the
// other three lead to: the file at the top of a ranking is named, and what is
// in it is the next thing somebody asks.
//
// Everything here is read-only, and deliberately so. Deleting files is the
// one operation on this list with no undo, `rm` is already in everybody's
// fingers, and a capability that removes things is a capability an AI agent
// can be talked into removing things with.
package fs

import (
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// pathField is the same input everywhere: what to look at, defaulting to
// where you are.
func pathField(help string) plugin.Field {
	return plugin.Field{Name: "path", Type: plugin.Path, Positional: true, Default: ".", Help: help}
}

// opens is enter on a line of a listing: what the line names is shown, where the listing
// found it. source is what the lines are, and section the table or the tree they are in
// on a page that holds several.
func opens(source plugin.ActionSource, section string) plugin.Action {
	return plugin.Action{Key: "enter", Label: "show", Target: "fs.show", Source: source, Section: section, Under: "path"}
}

// usageRefresh is how often a dashboard tile of fs.usage is re-run, a floor an
// operator's file can lengthen and never shorten. A run walks the tree it was
// pointed at: 0.46 s of one core for 100,000 files, more for a home directory,
// and at the pace a read of this machine gets, every five seconds, that is a
// core kept busy to say what changes by the hour.
const usageRefresh = 5 * time.Minute

// Plugin returns the fs plugin declaration.
func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name:    "fs",
		Summary: "Filesystem answers: what is using space, what is here, what is this file",
		Capabilities: []plugin.Capability{
			{
				ID:      "fs.usage",
				Title:   "Folder sizes",
				Summary: "Show what is using space under a path, biggest first",
				// The word a person uses for the path: "what is taking up space
				// in this folder" found the kv tools, whose folders are keys'.
				Keywords:     []string{"folder", "directory"},
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				Detailed:     true,
				// A recursive scan of the working directory, repeated on the
				// dashboard's refresh tick, is cheap in a source tree and
				// ruinous in a home directory. fs.tree is the fs tile: same
				// question, bounded by construction.
				NoPreview: true,
				// A floor, for the person who names it in their config anyway:
				// a run is a walk of the tree, and what it says moves by the hour.
				Refresh: usageRefresh,
				Description: "Totals every entry under a path and ranks them. Directories are summed " +
					"recursively; the share column is of the scanned total, not of the disk. A size is the disk a " +
					"file takes, as du counts it: a sparse file by what is written, a file with several hard links " +
					"once; `apparent` counts lengths instead. Hidden entries are included, they are usually the " +
					"answer. With `detail`: the ranking, the largest individual files found anywhere beneath, and " +
					"what was skipped. Follows no symlinks and crosses no filesystem boundary, so a scan cannot loop " +
					"or wander onto a network mount. A name holding an escape, a newline or another character that " +
					"does not draw as itself is shown quoted with it written out, never cleaned into another name.",
				Agent: "Totals every entry under `path` and ranks them. Directories are summed recursively; the " +
					"share column is of the scanned total, not of the disk. A size is the disk a file takes, as du " +
					"counts it (a sparse file by what is written, a hard-linked file once); `apparent` counts " +
					"lengths instead. `detail` adds the ranking, the largest files beneath it and what was " +
					"skipped. Follows no symlinks and crosses no filesystem boundary. A name holding an escape or " +
					"a newline is shown quoted, never cleaned into another name.",
				Inputs: []plugin.Field{
					pathField("directory to measure"),
					{Name: "limit", Type: plugin.Int, Config: "usage.limit", Default: 20, Min: 1, Max: 1000, Help: "how many entries to rank"},
					// Min 0 because 0 is the one value below 1 with a meaning
					// — no limit — and -1 was taken as the same thing by
					// accident, while every surface that reads the
					// declaration said any integer would do.
					{Name: "depth", Type: plugin.Int, Config: "usage.depth", Default: 0, Min: 0,
						Help: "how deep to descend when totalling (0 = no limit)"},
					{Name: "apparent", Type: plugin.Bool, Config: "apparent",
						Help: "count each file by its length rather than the disk it takes"},
				},
				Actions: []plugin.Action{
					opens(plugin.ActionRow, ""), opens(plugin.ActionRow, "entries"), opens(plugin.ActionRow, "largest-files"),
				},
				Run: runUsage,
			},
			{
				ID:           "fs.tree",
				Title:        "Directory",
				Summary:      "Show a directory as a tree, with sizes",
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				// fs.tree is the fs tile (fs.usage is NoPreview), so this is
				// the page the dashboard opens into. Without it fs was the
				// one plugin whose tile expanded to exactly what the tile
				// already showed.
				Detailed: true,
				Description: "The shape of a directory, a few levels at a time, with each entry's " +
					"size beside it. Entries are ordered directories first and then by name. " +
					"Truncated branches say how many entries they " +
					"are hiding rather than trailing off, so the tree never claims a directory is " +
					"smaller than it is. With `detail`: what the walk covered, the tree, and " +
					"everything it left out — depth, per-directory limit, hidden entries, mount " +
					"points and unreadable directories gathered in one place instead of scattered " +
					"through the branches they happened in. A name that holds an escape, a newline or another " +
					"character that does not draw as itself is shown quoted with it written out, never " +
					"cleaned into another name.",
				Agent: "The shape of a directory, a few levels at a time, with each entry's size beside it, " +
					"directories first and then by name. A truncated branch says how many entries it hides, so the " +
					"tree never claims a directory is smaller than it is. `detail` adds what the walk covered and " +
					"everything it left out (depth, per-directory limit, hidden entries, mount points, unreadable " +
					"directories) in one place. A name holding an escape or a newline is shown quoted, never " +
					"cleaned into another name.",
				Inputs: []plugin.Field{
					pathField("directory to show"),
					{Name: "depth", Type: plugin.Int, Config: "tree.depth", Default: 2, Min: 1, Max: 12, Help: "how many levels to show"},
					{Name: "limit", Type: plugin.Int, Config: "tree.limit", Default: 12, Min: 1, Max: 500, Help: "entries to show per directory"},
					{Name: "all", Type: plugin.Bool, Config: "all", Help: "include hidden entries"},
				},
				Actions: []plugin.Action{opens(plugin.ActionNode, ""), opens(plugin.ActionRow, "largest")},
				Run:     runTree,
			},
			{
				ID:           "fs.show",
				Title:        "File",
				Summary:      "Show a file as what it is, or what a directory holds",
				Keywords:     []string{"view", "preview", "read", "open", "cat", "picture", "image"},
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				// A client an agent runs in reads files with tools of its own, which
				// answer to that client's rules about which. One more way to read a
				// file would be one more place those rules are not looked at.
				HumanOnly: true,
				Description: "A text is drawn in the colours of the language its name says it is in, and " +
					"markdown is laid out. A PNG, a JPEG or a GIF is a picture, and in a pipe the file. " +
					"Any other file is described: what it is by how it begins, its size and its first " +
					"bytes. A directory is listed, hidden entries included. No more than the first " +
					"MiB of a text is read, and what was left out is said.",
				Inputs: []plugin.Field{
					{Name: "path", Type: plugin.Path, Positional: true, Required: true, Help: "file or directory to show"},
				},
				Actions: []plugin.Action{opens(plugin.ActionRow, "")},
				Run:     runShow,
			},
			{
				ID:           "fs.hash",
				Summary:      "Checksum a file, and compare it against an expected value",
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				Description: "Hashes a file and, given `expect`, says plainly whether it matches — " +
					"which is the actual task, and the one comparing two hex strings by eye is bad " +
					"at. A file that is not the one described is an error, so a script's && stops " +
					"there, and a checksum that cannot be this algorithm's, by its length, is " +
					"refused and not reported as a mismatch. The comparison is case-insensitive " +
					"and tolerates the \"sha256:\" prefix and " +
					"the surrounding whitespace that come with a pasted checksum. It is not a " +
					"signature check: it says a file is the one somebody described, not that the " +
					"description came from anybody in particular.",
				Agent: "Hashes the file at `path` and, given `expect`, says whether it matches. A file that is not " +
					"the one described is an error, and a checksum that cannot be this algorithm's, by its length, " +
					"is refused rather than reported as a mismatch. The comparison is case-insensitive and " +
					"tolerates a \"sha256:\" prefix and surrounding whitespace. It is not a signature check: it " +
					"says a file is the one somebody described, not who described it.",
				Inputs: []plugin.Field{
					{Name: "path", Type: plugin.Path, Positional: true, Required: true, Help: "file to hash"},
					{Name: "algo", Type: plugin.String, Config: "algo", Default: "sha256", Options: []string{"sha256", "sha512", "sha1", "md5"},
						Help: "hash algorithm"},
					{Name: "expect", Type: plugin.String, Help: "checksum to compare against"},
				},
				Run: runHash,
			},
		},
	}
}
