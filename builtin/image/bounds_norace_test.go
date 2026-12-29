//go:build !race

package image

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The time a call has is the registry's to answer in, and what it answered with is read
// after that: so the most a registry can send is worked through in a moment. The names of
// an index were looked for in a list of those before, and every comparison of two tags
// read both again. Each bound is some twenty times what it takes.
func TestTheMostARegistryCanSendIsReadInAMoment(t *testing.T) {
	r := newRegistry(t)
	var all []string
	for n := range 140_000 {
		all = append(all, fmt.Sprintf(`{"platform":{"os":"%x"}}`, n))
	}
	r.docs["/v2/a/manifests/latest"] = `{"schemaVersion":2,"manifests":[` + strings.Join(all, ",") + `]}`
	start := time.Now()
	_, err := runShow(t.Context(), asked(map[string]any{"ref": r.host() + "/a", "platform": "linux/arm64"}), open())
	if took := time.Since(start); view.AsError(err, "x").Code != codePlatform || took > 5*time.Second {
		t.Errorf("an index of %d platforms took %s: %.200s", len(all), took, err)
	}

	tags := make([]string, maxTags)
	for n := range tags {
		tags[n] = fmt.Sprintf("1.%d-r%d", n%1000, n)
	}
	start = time.Now()
	if got := newestFirst(tags); got[0] != "1.999-r199999" {
		t.Errorf("the first is %s", got[0])
	}
	if took := time.Since(start); took > 8*time.Second {
		t.Errorf("%d tags were put in order in %s", len(tags), took)
	}
}
