package app

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// What a release ships beside the binary is written in .goreleaser.yaml twice, for the
// archives and for the packages, and a build that leaves a page out ends as well as one that
// does not: once the guide's pages were in folders, docs/*.md put the first of them in an
// archive, and nothing said that the other fifty were gone.
func TestAReleaseShipsTheWholeGuideAndTheNotices(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, ".goreleaser.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Archives []struct {
			Files []string `yaml:"files"`
		} `yaml:"archives"`
		Packages []struct {
			Contents []struct {
				Source string `yaml:"src"`
			} `yaml:"contents"`
		} `yaml:"nfpms"`
	}
	if err := yaml.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	if len(config.Archives) == 0 || len(config.Packages) == 0 {
		t.Fatalf(".goreleaser.yaml states %d archives and %d packages in a form this test reads",
			len(config.Archives), len(config.Packages))
	}
	owed := append(markdownPages(t, root), "LICENSE", "NOTICE")
	holds := func(what string, entries []string) {
		var missing []string
		for _, file := range owed {
			if !slices.ContainsFunc(entries, func(entry string) bool {
				entry = path.Clean(entry)
				named, _ := path.Match(entry, file)
				return named || strings.HasPrefix(file, entry+"/")
			}) {
				missing = append(missing, file)
			}
		}
		if len(missing) > 0 {
			t.Errorf("%s leave out %d of the %d files owed beside the binary, the first of them %s",
				what, len(missing), len(owed), missing[0])
		}
	}
	for _, archive := range config.Archives {
		holds("the archives", archive.Files)
	}
	for _, pkg := range config.Packages {
		var sources []string
		for _, content := range pkg.Contents {
			sources = append(sources, content.Source)
		}
		holds("the packages", sources)
	}
}
