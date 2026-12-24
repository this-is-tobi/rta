package testenv

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"text/template"
)

// secretVariable holds, in base64, the Secret PrintSecret answers with.
const secretVariable = "RTA_TEST_KUBECTL_SECRET"

// SecretCommand is a shell command for a script that stands in for kubectl: given the
// script's own arguments, it prints what `kubectl get secret` prints for the Secret object
// in secret, which is JSON.
//
// The template rta wrote is applied, and not a fixed answer given back: which values leave
// the cluster is decided by the template, so a fake that printed what the reader expects
// would pass whatever the template asked for. It runs the test binary again, so the
// package's TestMain calls PrintSecret first.
func SecretCommand(t testing.TB, secret string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(`%s=%s '%s' "$@"`, secretVariable, base64.StdEncoding.EncodeToString([]byte(secret)), self)
}

// PrintSecret answers as kubectl and ends the process where SecretCommand started it, and
// does nothing anywhere else.
func PrintSecret() {
	encoded := os.Getenv(secretVariable)
	if encoded == "" {
		return
	}
	if err := printSecret(encoded, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	os.Exit(0)
}

func printSecret(encoded string, args []string) error {
	secret, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return err
	}
	var output string
	for i, arg := range args {
		if arg == "-o" && i+1 < len(args) {
			output = args[i+1]
		}
	}
	text, ok := strings.CutPrefix(output, "go-template=")
	if !ok {
		_, err := os.Stdout.Write(secret)
		return err
	}
	var object any
	if err := json.Unmarshal(secret, &object); err != nil {
		return err
	}
	parsed, err := template.New("output").Parse(text) //nolint:gosec // the template under test, as kubectl takes it
	if err != nil {
		return err
	}
	return parsed.Execute(os.Stdout, object)
}
