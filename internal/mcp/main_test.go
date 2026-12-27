package mcp

import (
	"testing"

	"github.com/this-is-tobi/rta/internal/consent"
)

// A call that waits is answered at its next look, and a quarter of this suite's time went to
// waiting for one. A quarter of what the product takes, and no less: a test that asks whether a
// call still waits gives it several looks to go on by, and a busy runner has to fit them in.
func TestMain(m *testing.M) {
	consent.LookEvery = consent.PollEvery / 4
	m.Run()
}
