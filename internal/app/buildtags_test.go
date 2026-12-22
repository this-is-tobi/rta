package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The build tags a release is compiled with are written in three files, one
// for each thing that builds what people run: the archives, the image, and the
// Makefile, whose `size-check` weighs a binary on behalf of the other two. A tag
// one of them leaves out changes nothing anybody would notice but that
// artifact's size, and size-check would go on weighing the good one. The full
// image compiles nothing: it takes the image's binary
// (TestTheFullImageCarriesTheReleasedRta).
var buildTags = []struct {
	file string
	read *regexp.Regexp
}{
	{"Makefile", regexp.MustCompile(`(?m)^BUILD_TAGS := (\S+)$`)},
	{".goreleaser.yaml", regexp.MustCompile(`(?m)^    tags: \[(\S+)\]$`)},
	{"Dockerfile", regexp.MustCompile(`(?m)^    -tags (\S+) \\$`)},
}

func TestEveryShippedBuildPassesTheSameTags(t *testing.T) {
	root := repoRoot(t)
	var stated []string
	sets := map[string]bool{}
	for _, build := range buildTags {
		raw, err := os.ReadFile(filepath.Join(root, build.file))
		if err != nil {
			t.Fatal(err)
		}
		m := build.read.FindStringSubmatch(string(raw))
		if m == nil {
			t.Fatalf("%s states no build tags in a form this test reads; if the line moved or "+
				"changed shape, move this test with it", build.file)
		}
		stated = append(stated, build.file+" "+m[1])
		sets[m[1]] = true
	}
	if len(sets) > 1 {
		t.Fatalf("the builds that ship pass different tags: %s", strings.Join(stated, ", "))
	}
}

// Every `go build` and `go install` of rta in the Makefile takes the tags from
// the one variable, so that a binary built by hand is the one that ships.
func TestEveryMakefileBuildOfRtaTakesTheTags(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	built := regexp.MustCompile(`\bgo (build|install) `)
	seen := 0
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") || !built.MatchString(line) {
			continue
		}
		if !strings.Contains(line, "./cmd/rta") && !strings.HasPrefix(line, "GOBUILD_CORE") {
			continue
		}
		seen++
		if !strings.Contains(line, "-tags $(BUILD_TAGS)") {
			t.Errorf("this builds rta without the tags a release has:\n%s", strings.TrimSpace(line))
		}
	}
	if seen < 3 {
		t.Fatalf("read %d builds of rta in the Makefile, want at least 3; if they changed shape, "+
			"move this test with them", seen)
	}
}
