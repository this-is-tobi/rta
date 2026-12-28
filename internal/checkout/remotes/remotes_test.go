package remotes

import "testing"

// A command that sets a reader of its own is handed the one it replaced, none
// included, and what it puts back is what is known again.
func TestSetAnswersTheReaderItReplaced(t *testing.T) {
	t.Cleanup(func() { Set(nil) })
	if got := Known(); got != nil {
		t.Errorf("known before a host set any: %+v", got)
	}
	if previous := Set(func() []Remote { return []Remote{{Host: "github.com", Path: "acme/api"}} }); previous != nil {
		t.Errorf("the first reader set replaced one that knows %+v", previous())
	}
	previous := Set(nil)
	if got := Known(); got != nil {
		t.Errorf("known with no checkout: %+v", got)
	}
	Set(previous)
	if got := Known(); len(got) != 1 || got[0].Path != "acme/api" {
		t.Errorf("known once put back: %+v", got)
	}
}
