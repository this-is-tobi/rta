package codec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The key is asked for by its text, and the name of the file it is in was answered as a key
// of no known form, with nothing to say that the text was what was wanted.
func TestAKeyFilesNameIsAnsweredWithHowToGiveItsText(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	// The second is bare base64 too, which is read as a key without its armour.
	for _, name := range []string{"issuer key.pub", "issuer"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		surface plugin.Surface
		key     string
		hint    string
	}{
		{plugin.SurfaceCLI, "issuer key.pub", `--key "$(cat 'issuer key.pub')"`},
		{plugin.SurfaceCLI, "issuer", `--key "$(cat issuer)"`},
		{plugin.SurfaceTUI, "issuer", "paste"},
	} {
		_, _, verr := keysFrom(tc.key, tc.surface)
		if verr == nil || verr.Code != "codec.jwt.key" || !strings.Contains(verr.Message, "file") || !strings.Contains(verr.Hint, tc.hint) {
			t.Errorf("%s on %s: %+v, want the way to give its text", tc.key, tc.surface, verr)
		}
	}
	// An agent is not told which files are here, and a name of none is no key.
	for key, surface := range map[string]plugin.Surface{"issuer key.pub": plugin.SurfaceMCP, "no-such.pem": plugin.SurfaceCLI, ".": plugin.SurfaceCLI} {
		if _, _, verr := keysFrom(key, surface); verr == nil || strings.Contains(verr.Message, "file") {
			t.Errorf("%s on %s: %+v, want it called no key", key, surface, verr)
		}
	}
}
