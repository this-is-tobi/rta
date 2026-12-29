package git

import (
	"io"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/go-git/go-git/v5/plumbing"
)

// packNames is the packs of a git directory that go-git would not read by the name they
// have: the name it is given for each, and the one on disk.
//
// **go-git finds a pack by its name, and git by its index.** It keeps a file only where that
// is `pack-<hash>.pack`, the hash the pack's own checksum. `git maintenance run
// --task=loose-objects`, which `git maintenance start` schedules, writes its pack as
// `loose-<hash>.pack`, and what is in one was absent rather than an error: a subtree that will
// not load reads as one that was never there, and a clean checkout had hundreds of files
// staged. Such a repository was refused, with the repack that renames the packs, until its
// maintenance ran again. And a pack from before git 1.8.5, which made the hash of the names of
// its objects, failed every read of a repository that still has one.
//
// So the listing calls each by the checksum its index records, which is what go-git compares
// the name with, and the open reads the file it stands for. go-git lists the packs before it
// opens one.
type packNames struct {
	mu     sync.Mutex
	onDisk map[string]string
}

// packDir is where a git directory keeps its packs.
const packDir = "objects/pack"

// listed is infos, the entries of packDir, as go-git is to have them. checksum is of the pack
// whose index is the file it is given, "" where that cannot be read.
//
// Without a pack that has no index, which git does not read either: one is written before its
// index is, and a fetch that was stopped leaves one behind, on which go-git failed every read.
// And without one whose name starts with a dot, which git gives a pack until it renames it.
func (p *packNames) listed(infos []os.FileInfo, checksum func(index string) string) []os.FileInfo {
	indexed := make(map[string]bool, len(infos)/2)
	for _, info := range infos {
		if stem, isIndex := strings.CutSuffix(info.Name(), ".idx"); isIndex {
			indexed[stem] = true
		}
	}
	onDisk, seen := map[string]string{}, map[string]bool{}
	out := infos[:0]
	for _, info := range infos {
		stem, isPack := strings.CutSuffix(info.Name(), ".pack")
		if !isPack {
			out = append(out, info)
			continue
		}
		if !indexed[stem] || strings.HasPrefix(stem, ".") {
			continue
		}
		sum := checksum(packDir + "/" + stem + ".idx")
		if sum == "" {
			// go-git says what is wrong with an index it cannot read, and is asked to.
			sum = plumbing.ComputeHash(plumbing.BlobObject, []byte(stem)).String()
		}
		as := "pack-" + sum
		if seen[as] {
			continue // the same pack by another name
		}
		seen[as] = true
		if as != stem {
			onDisk[as] = stem
			info = renamed{info, as + ".pack"}
		}
		out = append(out, info)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onDisk = onDisk
	return out
}

// file is the name on disk of name, in a git directory: its own, but for a file of a pack that
// was listed by another. A nil p has listed none.
func (p *packNames) file(name string) string {
	if p == nil {
		return name
	}
	dir, base := pathpkg.Split(filepath.ToSlash(filepath.Clean(name)))
	if dir != packDir+"/" {
		return name
	}
	ext := pathpkg.Ext(base)
	p.mu.Lock()
	defer p.mu.Unlock()
	if stem, ok := p.onDisk[strings.TrimSuffix(base, ext)]; ok {
		return dir + stem + ext
	}
	return name
}

// packChecksum is the checksum of the pack that the index at name, on disk, is of: the first
// of the two an index ends with, the other its own. "" is for one that cannot be read.
func (f regularFiles) packChecksum(name string) string {
	file, err := f.open(name, os.O_RDONLY, 0)
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }()
	var sum plumbing.Hash
	if _, err := file.Seek(-2*int64(len(sum)), io.SeekEnd); err != nil {
		return ""
	}
	if _, err := io.ReadFull(file, sum[:]); err != nil || sum.IsZero() {
		return ""
	}
	return sum.String()
}

// renamed is a file by another name.
type renamed struct {
	os.FileInfo
	name string
}

func (r renamed) Name() string { return r.name }
