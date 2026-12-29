package app

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// inFolderOf puts the files named in a directory of their own and works from it.
func inFolderOf(t *testing.T, names ...string) {
	t.Helper()
	t.Chdir(t.TempDir())
	for _, name := range names {
		if err := os.WriteFile(name, []byte("replicas: 3\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// **A file's name is not the document in it.** `rta codec data values.yaml --to json` is what
// somebody who comes from yq types first, and the answer was "values.yaml", which is JSON,
// on exit 0, so a pipeline went on with it.
func TestAFilesNameGivenForADocumentIsRefused(t *testing.T) {
	isolate(t)
	inFolderOf(t, "values.yaml", "my values.yaml", "[1]", "a: b")
	if err := os.Mkdir("folder", 0o700); err != nil {
		t.Fatal(err)
	}
	for hint, args := range map[string][]string{
		"`rta codec data --to json < values.yaml` reads the file":        {"values.yaml", "--to", "json"},
		"`rta codec data --compact < ./values.yaml` reads the file":      {"--compact", "./values.yaml"},
		"`rta codec data --from yaml < 'my values.yaml'` reads the file": {"my values.yaml", "--from", "yaml"},
	} {
		out, _, err := line(t, append([]string{"codec", "data"}, args...)...)
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "core.input.filename" || verr.Input != "value" || verr.Hint != hint || out != "" {
			t.Errorf("%q: printed %q, %+v, want the hint %s", args, out, verr, hint)
		}
	}
	for text, want := range map[string]string{
		"absent.yaml": `"absent.yaml"`, "folder": `"folder"`, "[1]": "1", "a: b": `"a"`,
	} {
		if out, errOut, err := line(t, "codec", "data", text, "--to", "json"); err != nil || !strings.Contains(out, want) || errOut != "" {
			t.Errorf("%q: %q, %q, %v, want it converted and nothing said", text, out, errOut, err)
		}
	}
}

// A word is what these are given as often as not, so it goes on, and which of the two was
// taken is said beside the answer and never in it.
func TestAFilesNameGivenForAWordIsRunAndSaid(t *testing.T) {
	isolate(t)
	inFolderOf(t, "values.yaml")
	const note = "\"values.yaml\" is a file here, and <value> is taken as the text itself: `< values.yaml` in its place reads the file\n"
	for verb, want := range map[string]string{"b64": "dmFsdWVzLnlhbWw=", "hex": "76616c7565732e79616d6c", "url": "values.yaml"} {
		if out, errOut, err := line(t, "codec", verb, "values.yaml"); err != nil || !strings.Contains(out, want) || errOut != note {
			t.Errorf("codec %s: %q, %q, %v, want %q and the note", verb, out, errOut, err, want)
		}
		if out, errOut, err := line(t, "codec", verb, "absent"); err != nil || errOut != "" {
			t.Errorf("codec %s of what is no file: %q, %q, %v", verb, out, errOut, err)
		}
	}

	// Ahead of the refusal of a name that is no key, which does not say what the name was.
	if _, errOut, err := line(t, "codec", "jwk", "values.yaml"); err == nil || !strings.HasPrefix(errOut, strings.Replace(note, "<value>", "<key>", 1)) {
		t.Errorf("codec jwk: %q, %v, want the note and the refusal", errOut, err)
	}
}

// What came down a pipe is the text, and is no name for a file that happens to lie in the
// directory a script was started in.
func TestAPipedWordIsNotLookedForAsAFile(t *testing.T) {
	isolate(t)
	inFolderOf(t, "values.yaml")
	for _, args := range [][]string{{"codec", "data", "--to", "json"}, {"codec", "b64"}} {
		withStdin(t, "values.yaml")
		if _, errOut, err := line(t, args...); err != nil || errOut != "" {
			t.Errorf("%q: %q, %v, want the text taken and nothing said", args, errOut, err)
		}
	}
}

// Whether a file exists is not an agent's to learn from a conversion, and the capability is
// the one place all surfaces go through: it takes the text whoever asks.
func TestTheCapabilityItselfNeverLooksForAFile(t *testing.T) {
	isolate(t)
	inFolderOf(t, "values.yaml")
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	c, _ := reg.Capability("codec.data")
	for _, sf := range []plugin.Surface{plugin.SurfaceMCP, plugin.SurfaceTUI} {
		req := plugin.ResolveRequest(c, plugin.Inputs{Caller: map[string]any{"value": "values.yaml", "to": "json"}}, false, false)
		v, err := c.Run(context.Background(), req.WithSurface(sf))
		if text, ok := v.(view.Text); err != nil || !ok || strings.TrimSpace(text.Body) != `"values.yaml"` {
			t.Errorf("%s: %+v, %v, want the text converted", sf, v, err)
		}
	}
}

func TestTheHelpOfADocumentShowsOneFromAFile(t *testing.T) {
	isolate(t)
	out, _, err := line(t, "codec", "data", "--help")
	if err != nil || !strings.Contains(out, "rta codec data --to json < values.yaml") {
		t.Errorf("%v\n%s", err, out)
	}
}
