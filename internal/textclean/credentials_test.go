package textclean

import (
	"strings"
	"testing"
)

func TestCredentialsMasksWhatIsACredentialByItsShape(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"userinfo", "https://alice:s3cret@api.example.com/v1", "https://***@api.example.com/v1"},
		{"a name alone", "https://alice@api.example.com/", "https://***@api.example.com/"},
		{"an @ in the password", "https://bob:P@ssw0rd@host.example/x", "https://***@host.example/x"},
		{"a scheme that is not http", "postgres://u:p@db.internal:5432/app", "postgres://***@db.internal:5432/app"},
		{"in the middle of a sentence", "GET https://u:p@h/x failed: refused", "GET https://***@h/x failed: refused"},
		{"a token in the query", "https://h/x?token=abc123&page=2", "https://h/x?token=***&page=2"},
		{"a key and a signature", "https://h/x?a=1&api_key=k1&X-Amz-Signature=deadbeef", "https://h/x?a=1&api_key=***&X-Amz-Signature=***"},
		{"in either case", "https://h/x?Access_Token=zz#frag", "https://h/x?Access_Token=***#frag"},
		{"quoted in a command", "run `rta grant allow web.get 'https://h/x?token=abc' --ttl 15m`", "run `rta grant allow web.get 'https://h/x?token=***' --ttl 15m`"},
		{"quoted in a message", `Get "https://h/x?key=abc": connection refused`, `Get "https://h/x?key=***": connection refused`},
		{"in brackets", "(see https://h/x?token=abc) and <https://h/y?sig=q>", "(see https://h/x?token=***) and <https://h/y?sig=***>"},
		{"a bearer header", "Authorization: Bearer abc.def.ghi", "Authorization: ***"},
		{"a cookie header", "cookie: sid=1; theme=dark", "cookie: ***"},
		{"headers one to a line", "Accept: */*\nX-Api-Key: k\nUser-Agent: rta", "Accept: */*\nX-Api-Key: ***\nUser-Agent: rta"},
		// Every name the shared list (internal/credname) calls a credential, as the
		// http dry run and the completion history read it: the record kept these in
		// clear while the dry run masked them and the history forgot them.
		{"GitLab's header", "PRIVATE-TOKEN: glpat-x", "PRIVATE-TOKEN: ***"},
		{"Vault's header", "X-Vault-Token: hvs.x", "X-Vault-Token: ***"},
		{"Google's header", "X-Goog-Api-Key: AIza0", "X-Goog-Api-Key: ***"},
		{"a bare key header", "Api-Key: k", "Api-Key: ***"},
		{"GitLab's parameter", "https://gitlab.example/api/v4/projects?private_token=glpat-x", "https://gitlab.example/api/v4/projects?private_token=***"},
		{"an api token", "https://h/x?api_token=t&page=2", "https://h/x?api_token=***&page=2"},
		{"Vault's parameter", "https://h/x?x-vault-token=hvs.x", "https://h/x?x-vault-token=***"},
		{"a session", "https://h/x?session=s1", "https://h/x?session=***"},
		{"a password, abbreviated", "https://h/x?pwd=p", "https://h/x?pwd=***"},
	} {
		if got := Credentials(tc.in); got != tc.want {
			t.Errorf("%s: %q becomes %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}

// What is not a credential is left exactly as it was: the record exists to say
// what was asked for.
func TestCredentialsLeavesWhatIsNotOneAlone(t *testing.T) {
	for _, s := range []string{
		"", "plain text", "https://api.example.com/v1/items?page=2&limit=5", "mailto:someone@example.com",
		"user@host", "Accept: application/json", "the authorization is pending", "https://h/tokens?page=1",
		"a key=value pair with no query",
	} {
		if got := Credentials(s); got != s {
			t.Errorf("%q was changed to %q", s, got)
		}
	}
}

// A parameter whose name holds a credential's word is masked even when it is
// none: the record and the completion history read a name by one list, which
// matches words inside names (credname), and the history already forgets such
// a URL. A name that only looks like a credential costs its value in the
// record; a credential the record keeps costs the credential.
func TestANameThatOnlyLooksLikeACredentialIsMaskedToo(t *testing.T) {
	if got, want := Credentials("https://h/tokens?tokenize=1"), "https://h/tokens?tokenize=***"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A name in an address is read as the client reads it, and a fragment's parameters are named
// as a query's are.
func TestAParameterIsReadAsTheClientReadsIt(t *testing.T) {
	const secret = "hunter" + "2"
	for in, want := range map[string]string{
		"https://db/x?pass=" + secret:                 "https://db/x?pass=***",
		"https://db/x?a=1&jwt=" + secret:              "https://db/x?a=1&jwt=***",
		"https://db/x?a=1;pass=" + secret:             "https://db/x?a=1;pass=***",
		"https://db/x?p%61ssword=" + secret:           "https://db/x?p%61ssword=***",
		"https://db/cb#access_token=" + secret:        "https://db/cb#access_token=***",
		"https://db/cb#access_token=" + secret + "&a": "https://db/cb#access_token=***&a",
		"https://db/x?p%zz=1":                         "https://db/x?p%zz=1",
		"https://h/docs#section-2":                    "https://h/docs#section-2",
		"https://h/docs#page=2":                       "https://h/docs#page=2",
	} {
		if got := Credentials(in); got != want {
			t.Errorf("%q is kept as %q, want %q", in, got, want)
		}
	}
}

// The value of a setting is one address, and is masked by the rules of what connects with
// it: a client that takes it sends the credential, whether a URL parser reads it or not.
func TestASettingIsShownWithoutTheCredentialInIt(t *testing.T) {
	const secret = "hunter" + "2"
	aToken, sum := "gh"+"p_"+strings.Repeat("n0", 18), strings.Repeat("ab", 32)
	for in, want := range map[string]string{
		"postgres://app:" + secret + "@db/x":          "postgres://***@db/x",
		"app:" + secret + "@tcp(db:3306)/prod":        "***@tcp(db:3306)/prod",
		"app:hun " + secret + "@tcp(db:3306)/prod":    "***@tcp(db:3306)/prod",
		"db1:5432, app:" + secret + "@db2:5432":       "***@db2:5432",
		"db1 app:" + secret + "@db2":                  "***@db2",
		"app:" + secret + "@h1,app:" + secret + "@h2": "***@h2",
		"user/" + secret + "@db":                      "user/***@db",
		"user/" + secret + "@//db.internal:1521/prod": "user/***@//db.internal:1521/prod",
		"app:" + secret + "@bastion/db:5432":          "***@bastion/db:5432",
		"host=db user=app password=" + secret:         "host=db user=app password=***",
		"https://db/x?password=" + secret:             "https://db/x?password=***",
		// What a / in it leaves of a password is no path.
		"https://ana:k/" + secret + "@host/x":                   "https://***@host/x",
		"https://ana:2024/" + secret + "@host/x":                "https://***@host/x",
		"https://ana:/" + secret + "@host/x":                    "https://***@host/x",
		"https://ana:80/@" + secret + "@host/x":                 "https://***@host/x",
		"https://ana:p@w/" + secret + "@host/x":                 "https://***@host/x",
		"ana:2024/" + secret + "@host":                          "***@host",
		"user/p:" + secret + "@db":                              "***@db",
		"postgres://ana@corp.example:k/" + secret + "@db/x":     "postgres://***@db/x",
		"https://a.example/x,https://ana:k/" + secret + "@b":    "https://***@b",
		"db1/x,app:" + secret + "@db2/x":                        "***@db2/x",
		"http://localhost/x,http://ana:k/" + secret + "@b":      "http://***@b",
		"https://a.example/x?next=https://a:k/" + secret + "@b": "https://***@b",
		// A name alone is a token to whatever is not known to ask for the password by itself.
		"https://" + secret + "@git.example/org/repo.git@v1":            "https://***@git.example/org/repo.git@v1",
		"nats://" + secret + "@mq.example:4222":                         "nats://***@mq.example:4222",
		"ssh://" + aToken + "@git.example/x":                            "ssh://***@git.example/x",
		"postgres://reader@db/x?password=" + secret:                     "postgres://reader@db/x?password=***",
		"postgres://ana%3A" + secret + "@db/x":                          "postgres://***@db/x",
		"https//ana:k/" + secret + "@host":                              "***@host",
		"https://[::1]:k/" + secret + "@host":                           "https://***@host",
		"https://ana:70000/@" + secret + "@host":                        "https://***@host",
		"https://ana:70000/" + secret + "/@host":                        "https://***@host",
		"https://ana:2024/x?" + secret + "@host":                        "https://***@host",
		"https://a.example/x?next=https://a:k/" + secret + "&z=1@b":     "https://***@b",
		"https://ana:k?a=" + secret + "@host":                           "https://***@host",
		"https://a.example/x?at=ana:" + secret + "@host":                "https://***@host",
		"https://ana:" + secret + "@registry.example/web@sha256:" + sum: "https://***@registry.example/web@sha256:" + sum,
	} {
		got := Setting(in)
		if got != want || strings.Contains(got, secret) {
			t.Errorf("%q is shown %q, want %q", in, got, want)
		}
	}
	for _, s := range []string{
		"", "db.internal:5432", "reader@internal", "me@bastion:2222/vault.internal:8200", "admin@homelab/databases/svc/postgres:5432",
		"admin@homelab/databases", "git@github.com:org/repo.git", "org/img@sha256:" + strings.Repeat("ab", 32), "/srv/app@2/x",
		"docker.io/library/nginx@1", "https://db.internal/x?page=2", "@scope/pkg@1.2.0",
		// Packages of a scope, on a registry of the network's or of this machine's.
		"https://registry.npmjs.org/@types/node", "http://localhost:4873/@types/node", "https://npm.internal:4873/a/@types/node",
		"registry.npmjs.org/@types/node", "npm.internal:4873/@types/node", "@types/node",
		// Repositories, and who signs in to a host.
		"ssh://git@github.com/org/repo.git", "ssh://git@github.com:22/org/repo.git", "git+https://github.com/org/repo.git@v1.2",
		"git@github.com:org/repo.git#v1", "me@host:/srv/x", "sftp://me@host:22/srv/x",
		// A mail address, in a path and in a query.
		"https://api.example/x?mail=ana@example.org", "https://api.example:8443/x?at=10:30&mail=ana@example.org&page=2",
		"https://api.example/users/ana@example.org", "http://127.0.0.1:8080/users/ana@example.org",
		"http://localhost:8080/users/ana@example.org", "https://api.example/ana@example.org/at:10", "http://[::1]:8080/a@b", "ana@example.org",
		// Images.
		"registry.example:5000/web:1@sha256:" + sum, "localhost:5000/web@sha256:" + sum, "web:1@sha256:" + sum,
		// Buckets and databases that nobody signs in to here.
		"s3://bucket/reports/ana@example.org.csv", "https://s3.eu-west-1.amazonaws.com/bucket/a@b", "https://minio.internal:9000/bucket",
		"postgres://db.internal:5432/shop", "postgresql://reader@db.internal:5432/shop?sslmode=require", "mysql://reader@10.0.0.5/shop",
		"mongodb+srv://reader@db.internal/shop", "postgres://reader@db1:5432,db2:5432/shop", "redis://cache.internal:6379/0",
	} {
		if got := Setting(s); got != s {
			t.Errorf("%q is shown %q", s, got)
		}
	}
}
