package app

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The full image is published between two releases, whenever a plugin moves, and
// under the last release's version. Compiled from the tree it was published from,
// it carried whatever main held that day under that name, with nothing failing.
// So the rta in it is the one the release published, and the workflow says which:
// left to its default it would take the newest under the tag of the one asked for.
func TestTheFullImageCarriesTheReleasedRta(t *testing.T) {
	root := repoRoot(t)
	for file, want := range map[string][]string{
		"Dockerfile.full": {
			`(?m)^FROM ghcr\.io/this-is-tobi/rta:\$\{VERSION\} AS release$`,
			`(?m)^COPY --from=release /usr/local/bin/rta /usr/local/bin/rta$`,
		},
		".github/workflows/docker-full.yml": {
			`(?m)^      IMAGE_TAG: \$\{\{ needs\.resolve\.outputs\.version \}\}$`,
			`(?m)^        VERSION=\$\{\{ needs\.resolve\.outputs\.version \}\}$`,
		},
	} {
		raw, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range want {
			if !regexp.MustCompile(line).Match(raw) {
				t.Errorf("%s has no line %s; if it changed shape, move this test with it", file, line)
			}
		}
		if regexp.MustCompile(`(?m)^[^#\n]*\bgo build\b`).Match(raw) {
			t.Errorf("%s compiles rta, where the full image carries the released one", file)
		}
	}
}
