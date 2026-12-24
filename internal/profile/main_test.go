package profile

import (
	"os"
	"testing"

	"github.com/this-is-tobi/rta/internal/testenv"
)

func TestMain(m *testing.M) {
	testenv.PrintSecret()
	os.Exit(m.Run())
}
