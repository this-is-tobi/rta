package app

import (
	"errors"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/config"
)

// The configuration is read while the plugins load: the load waits here until the read
// has begun, and the read until the load is over, which one after the other, in either
// order, never gets past.
func TestTheConfigurationIsReadWhileThePluginsLoad(t *testing.T) {
	saved := readConfig
	t.Cleanup(func() { readConfig = saved })
	reading, loaded := make(chan struct{}), make(chan struct{})
	wait := func(what string, other chan struct{}) {
		select {
		case <-other:
		case <-time.After(20 * time.Second):
			t.Errorf("%s waits for the other to end", what)
		}
	}
	unreadable := errors.New("a file that does not read")
	readConfig = func() (config.Reading, error) {
		close(reading)
		wait("the read", loaded)
		return config.Reading{}, unreadable
	}
	_, err := ReadConfigWhile(func() {
		wait("the load", reading)
		close(loaded)
	})
	if !errors.Is(err, unreadable) {
		t.Errorf("the read answers %v, want what it failed with", err)
	}
}
