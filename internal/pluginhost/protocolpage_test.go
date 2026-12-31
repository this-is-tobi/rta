package pluginhost

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

const protocolPage = "../../docs/40-plugins/26-the-plugin-protocol.md"

// The plugin on the protocol page is run as its reader would run it. It is the one
// plugin here that owes nothing to the SDK, so it is also what holds the connection to
// what the page says of it and not to what two ends written together happen to do.
func TestThePluginOnTheProtocolPageRuns(t *testing.T) {
	python := pythonWithProtobuf(t)
	raw, err := os.ReadFile(protocolPage)
	if err != nil {
		t.Fatal(err)
	}
	_, after, _ := strings.Cut(string(raw), "\n```python\n")
	program, _, ok := strings.Cut(after, "\n```\n")
	if !ok {
		t.Fatal("the page shows no plugin in Python; if it moved, move this test with it")
	}

	path := filepath.Join(t.TempDir(), BinaryName("hello"))
	zipapp(t, path, python, map[string]string{
		"__main__.py":          program,
		"rta/":                 "",
		"rta/v1/":              "",
		"rta/v1/plugin_pb2.py": pythonModule(t, rtav1.File_rta_v1_plugin_proto),
		"rta/v1/view_pb2.py":   pythonModule(t, rtav1.File_rta_v1_view_proto),
	})

	h := New()
	t.Cleanup(h.CloseAll)
	c, err := h.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	greet := c.Declared.Capabilities[0]
	for _, name := range []string{"world", "again"} {
		v, err := greet.Run(context.Background(), plugin.NewRequest(map[string]any{"name": name}, false, false))
		if text, ok := v.(view.Text); err != nil || !ok || text.Body != "Hello, "+name {
			t.Errorf("greeting %s came to %v, %v", name, v, err)
		}
	}
	if _, now := c.proc.(*spawned); !now {
		t.Errorf("it was started as %T, and the page is about the connection rta makes now", c.proc)
	}
}

// The limits on the page are the ones a plugin meets.
func TestTheProtocolPageGivesTheLimitsAPluginIsHeldTo(t *testing.T) {
	raw, err := os.ReadFile(protocolPage)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		fmt.Sprintf("| `DescribeResponse` | %d KiB |", mostDeclared>>10),
		fmt.Sprintf("| `PrefillResponse`, `SuggestResponse` | %d MiB |", mostUnasked>>20),
		fmt.Sprintf("| `CallResponse` to an agent | %d MiB,", plugin.DefaultResultLimit>>20),
		fmt.Sprintf("| A request, which carries what somebody piped in | %d MiB |", 4+plugin.MaxPiped>>20),
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the page does not say: %s", want)
		}
	}
	if grace != 2*time.Second {
		t.Errorf("a plugin has %s to end, and the page says two seconds", grace)
	}
}

// pythonWithProtobuf is a Python that has the one library the page asks for.
func pythonWithProtobuf(t *testing.T) string {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("there is no python3 here")
	}
	if err := exec.Command(python, "-c", "import google.protobuf").Run(); err != nil {
		t.Skipf("%s has no protobuf library", python)
	}
	return python
}

// zipapp writes what Python's module of that name does: a line that names the
// interpreter, and an archive of the files after it. The folders are entries of their
// own there, without which Python does not find the package in one.
func zipapp(t *testing.T, path, python string, files map[string]string) {
	t.Helper()
	b := bytes.NewBufferString("#!" + python + "\n")
	archive := zip.NewWriter(b)
	archive.SetOffset(int64(b.Len()))
	for name, text := range files {
		w, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o700); err != nil {
		t.Fatal(err)
	}
}

// pythonModule is the module protoc writes for file, without protoc: the file itself,
// from the Go code the same compiler wrote, and the two calls that make classes of it.
func pythonModule(t *testing.T, file protoreflect.FileDescriptor) string {
	t.Helper()
	raw, err := proto.Marshal(protodesc.ToFileDescriptorProto(file))
	if err != nil {
		t.Fatal(err)
	}
	module := func(path string) string {
		return strings.ReplaceAll(strings.TrimSuffix(path, ".proto"), "/", ".") + "_pb2"
	}
	var b strings.Builder
	b.WriteString("from google.protobuf import descriptor_pool\nfrom google.protobuf.internal import builder\n")
	for i := range file.Imports().Len() {
		fmt.Fprintf(&b, "import %s\n", module(file.Imports().Get(i).Path()))
	}
	fmt.Fprintf(&b, "DESCRIPTOR = descriptor_pool.Default().AddSerializedFile(bytes.fromhex(%q))\n", hex.EncodeToString(raw))
	fmt.Fprintf(&b, "builder.BuildMessageAndEnumDescriptors(DESCRIPTOR, globals())\n")
	fmt.Fprintf(&b, "builder.BuildTopDescriptorsAndMessages(DESCRIPTOR, %q, globals())\n", module(file.Path()))
	return b.String()
}
