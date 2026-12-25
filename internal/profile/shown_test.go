package profile

import (
	"fmt"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

func declaredDB() []plugin.Capability {
	return []plugin.Capability{{ID: "db.query", Inputs: []plugin.Field{
		{Name: "host", Type: plugin.String, Config: "host", Local: true},
		{Name: "dsn", Type: plugin.String, Config: "dsn", Local: true},
		{Name: "limit", Type: plugin.Int, Config: "query.limit"},
		{Name: "password", Type: plugin.Secret, Local: true},
		{Name: "added", Local: true},
	}}}
}

// What a connection states of a credential is shown nowhere, whichever of the ways it got
// into a block that holds none: under its own name, under a mistyped one, and inside a
// value that is no credential itself.
//
// Fails with an unknown key shown as the file writes it, and with the userinfo of an address
// looked for by the rules for text, which end a password at its first slash.
func TestWhatAConnectionStatesIsShownWithoutACredential(t *testing.T) {
	word := strings.Repeat("hunter", 2)
	for name, tc := range map[string]struct {
		key  string
		v    any
		want any
		why  Withheld
	}{
		"a host":                           {"host", "db.internal", "db.internal", NotWithheld},
		"a name with a domain":             {"host", "reader@db.internal", "reader@db.internal", NotWithheld},
		"a number":                         {"query.limit", 100, 100, NotWithheld},
		"a key by its input's name":        {"limit", 100, 100, NotWithheld},
		"a declared credential":            {"password", word, textclean.Masked, WithheldCredential},
		"an input of an unknown kind":      {"added", word, textclean.Masked, WithheldCredential},
		"a mistyped key":                   {"pasword", word, textclean.Masked, WithheldUnknown},
		"the userinfo of a URL":            {"dsn", "postgres://bob:" + word + "@db.internal/app", "postgres://***@db.internal/app", NotWithheld},
		"a slash in its password":          {"dsn", "postgres://bob:s/" + word + "@db.internal/app", "postgres://***@db.internal/app", NotWithheld},
		"a space in its password":          {"dsn", "postgres://bob:s " + word + "@db.internal/app", "postgres://***@db.internal/app", NotWithheld},
		"an address with no scheme":        {"host", "bob:" + word + "@db.internal:5432", "***@db.internal:5432", NotWithheld},
		"a scheme of two parts":            {"dsn", "jdbc:postgresql://bob:" + word + "@db.internal/app", "***@db.internal/app", NotWithheld},
		"an assignment inside a string":    {"dsn", "host=db.internal password=" + word, "host=db.internal password=***", NotWithheld},
		"a list, one by one":               {"host", []any{"a.internal", "bob:" + word + "@b.internal"}, []any{"a.internal", "***@b.internal"}, NotWithheld},
		"a user and a password by a slash": {"dsn", "bob/" + word + "@db.internal", "bob/***@db.internal", NotWithheld},
		"hosts with a userinfo each":       {"dsn", "nats://bob:" + word + "@a.internal,nats://bob:" + word + "@b.internal", "nats://***@b.internal", NotWithheld},
		"a query's short name":             {"dsn", "sftp://db.internal/in?pass=" + word, "sftp://db.internal/in?pass=***", NotWithheld},
		"a block where a value goes":       {"host", map[string]any{"password": word}, textclean.Masked, NotWithheld},
	} {
		t.Run(name, func(t *testing.T) {
			got, why := Shown(declaredDB(), tc.key, tc.v)
			if fmt.Sprint(got) != fmt.Sprint(tc.want) || why != tc.why {
				t.Errorf("Shown(%s) = %v, %d, want %v, %d", tc.key, got, why, tc.want, tc.why)
			}
		})
	}
	if got, why := Shown(nil, "host", word); got != textclean.Masked || why != WithheldUnknown {
		t.Errorf("Shown of a plugin that declares nothing = %v, %d", got, why)
	}
}

// The connection typed for one call is named above its result, a refused one included.
func TestAConnectionTypedForOneCallIsNamedWithoutACredential(t *testing.T) {
	word := strings.Repeat("hunter", 2)
	for _, said := range []string{
		AdHocWords("https://bob:"+word+"@h/ns/svc:80", "", 0),
		AdHocWords("", "https://bob:"+word+"@h/ns", 0),
	} {
		if strings.Contains(said, word) || !strings.HasSuffix(said, "https://***@h/ns/svc:80") && !strings.HasSuffix(said, "https://***@h/ns") {
			t.Errorf("a connection typed for one call is said as %q", said)
		}
	}
}

func TestAReferenceWithNoSourceIsNotShown(t *testing.T) {
	word := strings.Repeat("hunter", 2)
	refs := (config.Connection{Secrets: map[string]string{
		"a": "kv:prod/db", "b": "kube:db-app/password", "c": word, "d": "vault:" + word,
	}}).SecretRefs()
	want := []string{"kv:prod/db", "kube:db-app/password", textclean.Masked, textclean.Masked}
	for i, ref := range refs {
		if got := ShownRef(ref); got != want[i] {
			t.Errorf("ShownRef(%s) = %q, want %q", ref.Input, got, want[i])
		}
	}
}
