package hook

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
)

// SessionDir is where a CLI keeps what it writes as a session runs, read for
// when the CLI was last used: the one thing on disk that says it ran, whether
// or not its hooks said so.
type SessionDir struct {
	// Path is the folder under the CLI's home.
	Path string
	// Depth is how many levels below Path a session is: 1 for Path/<session>,
	// 4 for Codex's sessions/<year>/<month>/<day>/<session>.
	Depth int
	// File is, for a session that is a folder, the file in it the CLI writes
	// as the session runs. "" is a session that is one file.
	File string
}

// Unheard is what to look at when a CLI ran and its hooks did not report it,
// which is never rta's to fix: the CLI did not run them.
type Unheard struct {
	// Next is where, in a few words, for status's column.
	Next string
	// Hint is the sentence that says why there.
	Hint string
}

// maxUsedEntries is the most entries LastUsed reads for one CLI. A home with
// years of sessions in one folder is read up to it and no further: the newest
// session may be among those left, and the answer is then older than it
// should be, which can only keep a warning back, never raise one.
const maxUsedEntries = 20000

// unheardAfter is how long a CLI may run past its hooks' last report before
// they are said not to report it: a CLI writes its session as it goes, and
// its hooks, run in the background, can land a little after.
const unheardAfter = 10 * time.Minute

// LastUsed is when the CLI last wrote a session of its own, zero when it wrote
// none rta can find.
//
// **The session itself, never a folder above it.** A folder's time is when an
// entry was added to it or taken out, so a project's folder says when its
// newest session began and nothing of one that ran on since — and one that
// began before the hooks were installed and runs on is the case this is read
// for. Nor are links followed, nor hidden names read: a link could lead
// anywhere, round in a circle included, and a hidden file (.DS_Store) is the
// system's.
func (c CLI) LastUsed(env Env) time.Time {
	home := c.HomeIn(env)
	if home == "" {
		return time.Time{}
	}
	budget := maxUsedEntries
	var last time.Time
	for _, s := range c.Sessions {
		dir := filepath.Join(home, s.Path)
		// Opened only once it is known to be a folder: opening a pipe
		// waits for a writer.
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue
		}
		if t := newestSession(dir, s, s.Depth, &budget); t.After(last) {
			last = t
		}
	}
	return last
}

// newestSession is the time of the newest session depth levels under dir,
// reading no more entries than budget holds, and taking from it what it read.
func newestSession(dir string, s SessionDir, depth int, budget *int) time.Time {
	if *budget <= 0 {
		return time.Time{}
	}
	f, err := os.Open(dir)
	if err != nil {
		return time.Time{}
	}
	entries, _ := f.ReadDir(*budget)
	_ = f.Close()
	*budget -= len(entries)
	var last time.Time
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		var t time.Time
		switch {
		case depth > 1:
			if e.IsDir() {
				t = newestSession(path, s, depth-1, budget)
			}
		case s.File != "":
			if e.IsDir() {
				t = regularModTime(filepath.Join(path, s.File))
			}
		case e.Type().IsRegular():
			if info, err := e.Info(); err == nil {
				t = info.ModTime()
			}
		}
		if t.After(last) {
			last = t
		}
	}
	return last
}

func regularModTime(path string) time.Time {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return time.Time{}
	}
	return info.ModTime()
}

// written is when the newest of the files under home was last written.
func written(home string, files []File) time.Time {
	var last time.Time
	for _, f := range files {
		if info, err := os.Stat(filepath.Join(home, f.Path)); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	return last
}

// Unheard is whether the CLI ran, at used, past what its installed hooks
// reported, last at heard: past the later of that and their install by more
// than a few minutes. A CLI used before its hooks were written owes them
// nothing, and hooks that are not installed have no Since: what is wrong with
// them is said instead.
//
// **Why it is asked at all.** An install that succeeds and is never run is
// the failure a person does not see: a Codex hook nobody trusted, a Copilot
// CLI older than the release that reads the file, a Claude Code session that
// began before the plugin was there. Each CLI goes on without a word, and the
// page that should show its sessions shows none, which reads as nothing done.
func (c Condition) Unheard(used, heard time.Time) bool {
	if c.Since.IsZero() || used.IsZero() {
		return false
	}
	last := c.Since
	if heard.After(last) {
		last = heard
	}
	return used.After(last.Add(unheardAfter))
}

// UnheardLine says when the CLI was used and when its hooks last reported it,
// for hooks that are Unheard.
func (c Condition) UnheardLine(used, heard time.Time) string {
	if heard.IsZero() || heard.Before(c.Since) {
		return fmt.Sprintf("%s was used %s, and its hooks have not reported once since they were written %s",
			c.CLI.Label, format.Ago(used), format.Ago(c.Since))
	}
	return fmt.Sprintf("%s was used %s, and its hooks last reported %s", c.CLI.Label, format.Ago(used), format.Ago(heard))
}
