package tunnel

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/testenv"
)

// b64 is what a Secret's `data` holds. Written out so the fixtures read like
// the JSON kubectl actually returns rather than like a helper's output.
func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func secretJSON(t *testing.T, kv map[string]string) string {
	t.Helper()
	var parts []string
	for k, v := range kv {
		parts = append(parts, fmt.Sprintf("%q:%q", k, b64(v)))
	}
	return `{"data":{` + strings.Join(parts, ",") + `}}`
}

func creds(t *testing.T) Target {
	t.Helper()
	return Target{
		Kube:   homelab,
		Secret: "postgres-creds",
		From:   map[string]string{"user": "username", "password": "password"},
	}
}

// The credential path makes the same split as the forward, and it matters
// more here: this is where a credential is fetched, so "not allowed to read
// secret X" sends somebody to argue about RBAC for a secret they can read
// perfectly well once they have logged in again.
func TestAnExpiredLoginReadingASecretIsNotReportedAsRBAC(t *testing.T) {
	fakeKubectl(t, `echo 'error: You must be logged in to the server (Unauthorized)' >&2; exit 1`+"\n")
	_, verr := Secrets(context.Background(), "homelab", Target{
		Kube: homelab, Secret: "postgres-creds", From: map[string]string{"password": "password"},
	})
	if verr == nil {
		t.Fatal("a failing kubectl produced no error")
	}
	if verr.Code != "tunnel.auth.failed" {
		t.Errorf("code = %q, want tunnel.auth.failed", verr.Code)
	}
	if strings.Contains(verr.Hint, "verb is `get`") {
		t.Errorf("hint sends the operator to RBAC for an authentication failure: %q", verr.Hint)
	}
}

func TestSecretsFillTheInputsTheOperatorMapped(t *testing.T) {
	fakeKubectl(t, testenv.SecretCommand(t,
		secretJSON(t, map[string]string{"username": "appuser", "password": "s3cr3t", "unused": "x"})))

	got, verr := Secrets(context.Background(), "homelab-pg", creds(t))
	if verr != nil {
		t.Fatalf("Secrets: %v", verr)
	}
	// Keyed by input, not by secret key: the plugin declared `user`, the
	// cluster calls it `username`, and reconciling the two is the operator's
	// mapping doing its job.
	if got["user"] != "appuser" || got["password"] != "s3cr3t" {
		t.Errorf("filled %v, want user=appuser password=s3cr3t", got)
	}
	// A key nobody mapped is a key nobody gets. The mapping is an allowlist,
	// which is what keeps a plugin from reaching anything the operator did
	// not name.
	if _, leaked := got["unused"]; leaked {
		t.Error("an unmapped key reached the caller")
	}
}

// **What nobody mapped never leaves kubectl.** A Secret is granted whole and holds more
// than a connection names: a certificate authority's private key beside its certificate, an
// administrator's password beside the application's. What rta is handed it holds in its
// memory, and the object itself repeats every value in the annotation `kubectl apply`
// leaves.
func TestOnlyTheMappedValuesOfASecretAreRead(t *testing.T) {
	const kept = "the-authority-key"
	printed := filepath.Join(t.TempDir(), "printed")
	object := `{"metadata":{"annotations":{"kubectl.kubernetes.io/last-applied-configuration":"` + b64(kept) + `"}},` +
		secretJSON(t, map[string]string{"ca.crt": "certificate", "ca.key": kept, "empty": ""})[1:]
	fakeKubectl(t, testenv.SecretCommand(t, object)+" | tee "+printed)

	got, verr := Secrets(context.Background(), "homelab-pg", Target{
		Kube: homelab, Secret: "pg-ca",
		From: map[string]string{"ca-file": "ca.crt", "root": "ca.crt", "blank": "empty"},
	})
	if verr != nil {
		t.Fatalf("Secrets: %v", verr)
	}
	if got["ca-file"] != "certificate" || got["root"] != "certificate" {
		t.Errorf("filled %v, want the certificate in both", got)
	}
	if blank, ok := got["blank"]; !ok || blank != "" {
		t.Errorf("a key that is there and empty = %q, %v", blank, ok)
	}
	said, err := os.ReadFile(printed)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(said), b64(kept)) {
		t.Errorf("kubectl was asked for a value nobody mapped:\n%s", said)
	}
	if !strings.Contains(string(said), "ca.key") {
		t.Errorf("the keys the Secret has are not known, and a missing one names them:\n%s", said)
	}
}

// A mapped key is the operator's text inside a template: whatever it holds, it is compared
// with the Secret's keys and never read as part of the template.
func TestAMappedKeyIsNeverPartOfTheTemplate(t *testing.T) {
	const kept = "s3cr3t"
	printed := filepath.Join(t.TempDir(), "printed")
	fakeKubectl(t, testenv.SecretCommand(t, secretJSON(t, map[string]string{"password": kept}))+" | tee "+printed)
	for _, key := range []string{`x" "password`, `x"}}{{.data.password}}{{if eq $k "x`, "x`y", "x\ny", `x\`} {
		_, verr := Secrets(context.Background(), "homelab-pg", Target{
			Kube: homelab, Secret: "pg", From: map[string]string{"password": key},
		})
		if verr == nil || verr.Code != "tunnel.secret.key.missing" {
			t.Errorf("key %q = %v, want tunnel.secret.key.missing", key, verr)
		}
		if said, err := os.ReadFile(printed); err != nil || strings.Contains(string(said), b64(kept)) {
			t.Errorf("key %q had kubectl print a value nobody mapped: %q %v", key, said, err)
		}
	}
}

// A Secret that holds nothing says so, and is not an answer that was cut.
func TestASecretWithNoKeysSaysSo(t *testing.T) {
	for _, object := range []string{`{"data":{}}`, `{}`} {
		fakeKubectl(t, testenv.SecretCommand(t, object))
		_, verr := Secrets(context.Background(), "homelab-pg", creds(t))
		if verr == nil || verr.Code != "tunnel.secret.key.missing" || !strings.Contains(verr.Hint, "(no keys)") {
			t.Errorf("%s = %+v, want the missing key and no keys", object, verr)
		}
	}
}

// A target with no secret is the ordinary case and must not shell out at all.
func TestATargetWithNoSecretAsksTheClusterNothing(t *testing.T) {
	fakeKubectl(t, "echo 'kubectl was called' >&2; exit 1\n")
	got, verr := Secrets(context.Background(), "homelab-pg", Target{Kube: homelab})
	if verr != nil || got != nil {
		t.Fatalf("Secrets = %v, %v; want nil, nil", got, verr)
	}
}

func TestSecretFailuresAreClassified(t *testing.T) {
	cases := []struct {
		name, script, want string
	}{
		{"no such secret",
			`echo 'Error from server (NotFound): secrets "postgres-creds" not found' >&2; exit 1`,
			"tunnel.secret.missing"},
		{"not allowed to read it",
			`echo 'Error from server (Forbidden): secrets "postgres-creds" is forbidden' >&2; exit 1`,
			"tunnel.secret.denied"},
		// "not found" again, about the credential plugin rather than the
		// secret: it used to be reported as the secret not existing.
		{"credential plugin not installed",
			`echo 'Unable to connect to the server: getting credentials: exec: executable tsh not found' >&2; exit 1`,
			"tunnel.credential.missing"},
		{"kubectl said nothing",
			`exit 1`,
			"tunnel.secret.unreadable"},
		// A cluster that did not answer is not an unreadable secret; it is
		// the cluster, and says so (TestAClusterThatDidNotAnswerIsToldAsThat).
		{"the cluster did not answer",
			`echo 'Unable to connect to the server: dial tcp: i/o timeout' >&2; exit 1`,
			"tunnel.cluster.unreachable"},
		{"something else entirely",
			`echo 'error: something nobody has seen before' >&2; exit 1`,
			"tunnel.secret.unreadable"},
		{"an answer that is no Secret",
			`echo 'nothing of the kind'`,
			"tunnel.secret.unreadable"},
		// A value cut short is still base64 more often than not, and would be a
		// credential the cluster never held, refused by a database that is not at
		// fault.
		{"an answer cut inside a value",
			`printf 'password czNj'`,
			"tunnel.secret.unreadable"},
		{"an answer cut between two keys",
			`printf 'password czNjcjN0\nusername YXBwdXNlcg==\n'`,
			"tunnel.secret.unreadable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fakeKubectl(t, tc.script+"\n")
			_, verr := Secrets(context.Background(), "homelab-pg", creds(t))
			if verr == nil {
				t.Fatal("no error")
			}
			if verr.Code != tc.want {
				t.Errorf("code = %s, want %s (message: %s)", verr.Code, tc.want, verr.Message)
			}
		})
	}
}

// A mapped key the secret does not have is the failure most likely to be met
// in anger — an operator renames a key, or copies a mapping between two
// clusters that spell it differently. An empty password reaching the plugin
// would surface as "authentication failed", which names the wrong thing
// entirely.
func TestAMappedKeyThatIsMissingSaysWhichKeysExist(t *testing.T) {
	fakeKubectl(t, testenv.SecretCommand(t,
		secretJSON(t, map[string]string{"username": "appuser", "pgpass": "s3cr3t"})))

	_, verr := Secrets(context.Background(), "homelab-pg", creds(t))
	if verr == nil {
		t.Fatal("a missing key was accepted")
	}
	if verr.Code != "tunnel.secret.key.missing" {
		t.Fatalf("code = %s, want tunnel.secret.key.missing", verr.Code)
	}
	if !strings.Contains(verr.Hint, "pgpass") || !strings.Contains(verr.Hint, "username") {
		t.Errorf("hint = %q, want the keys the secret does have", verr.Hint)
	}
}

func TestAnUndecodableValueIsNotHandedOverAsGarbage(t *testing.T) {
	fakeKubectl(t, testenv.SecretCommand(t, `{"data":{"username":"appuser","password":"!!!not base64!!!"}}`))
	_, verr := Secrets(context.Background(), "homelab-pg", creds(t))
	if verr == nil || verr.Code != "tunnel.secret.undecodable" {
		t.Fatalf("verr = %v, want tunnel.secret.undecodable", verr)
	}
}

// The credential must never reach a message. An error naming the secret is
// useful; an error naming its contents is a credential in a log, a terminal
// scrollback and whatever an agent does with the text it is handed.
func TestNoFailureMessageCarriesTheCredential(t *testing.T) {
	const password = "s3cr3t-do-not-print"
	fakeKubectl(t, testenv.SecretCommand(t,
		secretJSON(t, map[string]string{"username": "appuser", "password": password})))

	target := creds(t)
	target.From["missing"] = "nope" // force a failure with the secret in hand
	_, verr := Secrets(context.Background(), "homelab-pg", target)
	if verr == nil {
		t.Fatal("expected the missing key to fail")
	}
	if strings.Contains(verr.Message+verr.Hint, password) {
		t.Errorf("the credential appears in the error: %s / %s", verr.Message, verr.Hint)
	}
}

// A deadline that ends the read is the deadline, and not a failure to read a
// secret: kubectl killed for running out of time says nothing, which the
// generic branch would turn into "could not read secret" and send somebody to
// the secret's permissions.
func TestASecretReadThatRunsOutOfTimeIsTheTimeout(t *testing.T) {
	fakeKubectl(t, "sleep 30\n")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	_, verr := Secrets(ctx, "homelab-pg", creds(t))
	if verr == nil || verr.Code != "tunnel.secret.timeout" {
		t.Fatalf("Secrets under a spent deadline = %v, want tunnel.secret.timeout", verr)
	}
}
