package pluginhost

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/registry"
)

// rta stays open for days, as a screen or a server, and what it loaded at its start is what it
// answers with: what is installed under the name can be another build by then.
func TestAPluginThatIsNotTheOneLoadedAnyMoreIsSaidToHaveMoved(t *testing.T) {
	another := func(t *testing.T, at string) string {
		t.Helper()
		body, err := os.ReadFile(at)
		if err != nil {
			t.Fatal(err)
		}
		put(t, at, append(body, 0))
		id, err := Identify(at)
		if err != nil {
			t.Fatal(err)
		}
		return id.Digest
	}
	trust := func(t *testing.T, digest string) {
		t.Helper()
		if verr := plugintrust.Add(digest, "hello", "there"); verr != nil {
			t.Fatal(verr)
		}
	}
	for _, tc := range []struct {
		name string
		// does is what happens to the plugin at path after it was loaded, and answers the digest
		// that an rta started now would load.
		does         func(t *testing.T, path, loaded string) string
		known, moved bool
	}{
		{"nothing", func(_ *testing.T, _, loaded string) string { return "" }, false, false},
		{"another build, which is trusted", func(t *testing.T, path, _ string) string {
			digest := another(t, path)
			trust(t, digest)
			return digest
		}, true, true},
		{"another build, which nobody has trusted", func(t *testing.T, path, _ string) string {
			another(t, path)
			return ""
		}, false, true},
		{"removed", func(t *testing.T, path, _ string) string {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			return ""
		}, false, true},
		{"not trusted any more", func(t *testing.T, _, loaded string) string {
			if _, verr := plugintrust.Remove(loaded); verr != nil {
				t.Fatal(verr)
			}
			return ""
		}, false, true},
		{"the same bytes, put there again", func(t *testing.T, path, _ string) string {
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			put(t, path, body)
			return ""
		}, false, false},
		{"another build of the same size and time", func(t *testing.T, path, _ string) string {
			was, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			body[len(body)-1]++
			put(t, path, body)
			if err := os.Chtimes(path, was.ModTime(), was.ModTime()); err != nil {
				t.Fatal(err)
			}
			id, err := Identify(path)
			if err != nil {
				t.Fatal(err)
			}
			trust(t, id.Digest)
			return id.Digest
		}, true, true},
		{"written over, with the time it had", func(t *testing.T, path, _ string) string {
			was, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.Write([]byte{0}); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, was.ModTime(), was.ModTime()); err != nil {
				t.Fatal(err)
			}
			return ""
		}, false, true},
		{"another in front of it", func(t *testing.T, path, _ string) string {
			first := t.TempDir()
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(first, BinaryName("hello")), append(body, 0))
			id, err := Identify(filepath.Join(first, BinaryName("hello")))
			if err != nil {
				t.Fatal(err)
			}
			trust(t, id.Digest)
			t.Setenv("PATH", first+string(os.PathListSeparator)+filepath.Dir(path))
			return id.Digest
		}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := installAs(t, dir, BinaryName("hello"))
			t.Setenv("PATH", dir)
			trustHello(t)
			h := New()
			t.Cleanup(h.CloseAll)
			reg := registry.New()
			if problems := h.LoadInto(context.Background(), reg); len(problems) != 0 {
				t.Fatal(problems)
			}
			loaded, _ := reg.Artifact("hello")

			want := tc.does(t, path, loaded)
			now, known, moved := Moved("hello", loaded)
			if now != want || known != tc.known || moved != tc.moved {
				t.Errorf("Moved = %.12q, known %v, moved %v; want %.12q, %v, %v", now, known, moved, want, tc.known, tc.moved)
			}
			// A build this process did not find installed, as the one `rta plugin dev` makes for a
			// run, has not moved: nothing installed is what it is compared with.
			if _, _, moved := Moved("hello", "0123"); moved {
				t.Error("a build that was not loaded from here is said to have moved")
			}
			if _, _, moved := Moved("kv", ""); moved {
				t.Error("a built-in is said to have moved")
			}
		})
	}
}

// put writes body at path as an install does, whole and in place of what was there.
func put(t *testing.T, path string, body []byte) {
	t.Helper()
	if err := os.WriteFile(path+".new", body, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
}

// The roster is drawn again every few seconds, and a plugin is tens of megabytes: one whose
// file is as it was is not read again.
func TestAPluginWhoseFileIsAsItWasIsNotReadAgain(t *testing.T) {
	dir := t.TempDir()
	path := installAs(t, dir, BinaryName("hello"))
	t.Setenv("PATH", dir)
	trustHello(t)
	h := New()
	t.Cleanup(h.CloseAll)
	reg := registry.New()
	if problems := h.LoadInto(context.Background(), reg); len(problems) != 0 {
		t.Fatal(problems)
	}
	loaded, _ := reg.Artifact("hello")
	read := 0
	was := identify
	identify = func(name string) (Identity, error) { read++; return was(name) }
	t.Cleanup(func() { identify = was })

	if _, _, moved := Moved("hello", loaded); moved || read != 0 {
		t.Errorf("moved %v after %d readings, want neither", moved, read)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, _, moved := Moved("hello", loaded); moved || read != 1 {
			t.Errorf("moved %v after %d readings, want the file read once and found the same", moved, read)
		}
	}
	// Nor is another build, for as long as this process stays behind.
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	put(t, path, append(body, 0))
	for range 2 {
		if _, _, moved := Moved("hello", loaded); !moved || read != 2 {
			t.Errorf("moved %v after %d readings, want the other build read once", moved, read)
		}
	}
}
