package pluginhost

import (
	"os"
	"sync"

	"github.com/this-is-tobi/rta/internal/plugintrust"
)

// installed is the plugins this process loaded from where they are installed, by namespace: the
// build of each and the file it was read from. A build that `rta plugin dev` made for a run is
// not among them, nor is what a test registers by hand, so Moved says nothing of either.
var installed = struct {
	sync.Mutex
	as map[string]loadedFrom
}{as: map[string]loadedFrom{}}

// loadedFrom is a build and the file it was read from. now is what that was the last time the
// file was another one, so that a process which stays behind for days reads it once too.
type loadedFrom struct {
	digest string
	file   os.FileInfo
	now    *loadedFrom
}

func loadedInstalled(namespace string, l loadedFrom) {
	installed.Lock()
	defer installed.Unlock()
	installed.as[namespace] = l
}

// Moved says whether the plugin this process loaded as namespace, whose build is digest, is no
// longer what an rta that starts now would load there, and which build that is. known is false
// when it would load none: the plugin was removed, or its bytes are not ones this machine
// trusts to run.
//
// **A process answers for the plugins it started with**, and a screen or a server stays open for
// days. `rta plugin upgrade` in another terminal leaves it the old build, which is the one its
// registry names and a grant issued from it is bound to, while everything started since goes by
// the new one.
//
// The registry cannot answer this, and is right not to: what it says is what this process runs,
// which is what the gate of a server compares a grant with.
//
// The file is read again only where it is not the one that was loaded, by what the system says
// of the two: the roster asks this every few seconds, and a plugin is tens of megabytes. Nothing
// is allowed on the answer, so a file made to look the same costs a warning and no more.
func Moved(namespace, digest string) (now string, known, moved bool) {
	installed.Lock()
	loaded, here := installed.as[namespace]
	installed.Unlock()
	if !here || loaded.digest != digest {
		return "", false, false
	}
	for _, f := range Discover() {
		if f.Name != namespace {
			continue
		}
		file, err := os.Stat(f.Path)
		switch {
		case err == nil && loaded.same(file):
			now = digest
		case err == nil && loaded.now.same(file):
			now = loaded.now.digest
		default:
			id, unread := identify(f.Path)
			if unread != nil {
				return "", false, true
			}
			now, loaded.now = id.Digest, &loadedFrom{digest: id.Digest, file: file}
			loadedInstalled(namespace, loaded)
		}
		if !plugintrust.Load().Trusts(now) {
			return "", false, true
		}
		if now == digest {
			return "", false, false
		}
		return now, true, true
	}
	return "", false, true
}

func (l *loadedFrom) same(file os.FileInfo) bool {
	return l != nil && l.file != nil && os.SameFile(l.file, file) && l.file.Size() == file.Size() && l.file.ModTime().Equal(file.ModTime())
}
