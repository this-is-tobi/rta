package codec

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// converting is codec.data of value in the background, for a test to see whether it waits.
func converting(ctx context.Context, value, from string) <-chan error {
	done := make(chan error, 1)
	go func() {
		_, err := runData(ctx, plugin.NewRequest(map[string]any{"value": value, "from": from, "to": "json"}, false, false))
		done <- err
	}()
	return done
}

// answered is what a conversion ended with, for one that is not to wait.
func answered(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("it is still waiting for a turn")
		return nil
	}
}

// taken is the turn, had until release or the end of the test.
func taken(t *testing.T) (release func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	give, err := dataTurn.Take(ctx)
	if err != nil {
		t.Fatalf("the turn was not given back: %v", err)
	}
	release = sync.OnceFunc(give)
	t.Cleanup(release)
	return release
}

// Eight documents of a megabyte sent at once held 2.2 GB, whichever format they were in.
func TestALargeConversionWaitsItsTurn(t *testing.T) {
	for from, line := range map[string]string{"yaml": "- a\n", "ndjson": "{\"a\":1}\n", "csv": "a,b\n", "auto": "- a\n"} {
		t.Run(from, func(t *testing.T) {
			release := taken(t)
			small, large := line, strings.Repeat(line, ownTurn/len(line)+1)
			if err := answered(t, converting(t.Context(), small, from)); err != nil {
				t.Errorf("a small one beside it: %v", err)
			}
			done := converting(t.Context(), large, from)
			select {
			case err := <-done:
				t.Fatalf("it was converted while another had the turn (%v)", err)
			case <-time.After(50 * time.Millisecond):
			}
			release()
			if err := answered(t, done); err != nil {
				t.Errorf("once the turn came: %v", err)
			}
		})
	}
}

func TestAConversionWhoseCallEndedGivesItsTurnUp(t *testing.T) {
	release := taken(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := converting(ctx, strings.Repeat("- a\n", ownTurn), "yaml")
	time.AfterFunc(20*time.Millisecond, cancel)
	if verr := view.AsError(answered(t, done), "x"); verr.Code != "codec.data.cancelled" {
		t.Errorf("it answered %v, want codec.data.cancelled", verr)
	}
	release()
	if err := answered(t, converting(t.Context(), strings.Repeat("- a\n", ownTurn), "yaml")); err != nil {
		t.Errorf("the next one: %v", err)
	}
}
