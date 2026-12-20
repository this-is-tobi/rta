package textclean

import (
	"encoding/base64"
	"encoding/pem"
	"strconv"
	"strings"
	"testing"
)

func TestSecretsMasksWhatACommandOrSentenceCarries(t *testing.T) {
	// A fixture shaped like a real credential is put together at run time.
	// Written out whole, each is what a secret scanner looks for: this
	// repository's CI runs gitleaks over every pull request, and GitHub holds
	// back a push that carries a token of a shape it knows. Either would stop
	// a test whose values are all made up, and widening the scanner's
	// allowlist would stop it looking at this file for a real one.
	ghp := "ghp_" + strings.Repeat("a1B2", 9)
	glpat := "glpat-" + strings.Repeat("a1B2c", 4)
	google := "AIza" + strings.Repeat("a1B2c", 7)
	slack := "xoxb-" + "1234567890-abcdefghij"
	segment := base64.RawURLEncoding.EncodeToString
	jwt := segment([]byte(`{"alg":"HS256"}`)) + "." + segment([]byte(`{"sub":"1234"}`)) + ".sig_abc-123"
	openssh, opensshBody, opensshEnd := pemLines("OPENSSH PRIVATE KEY")
	rsa, _, _ := pemLines("RSA PRIVATE KEY")
	curl := func(flag, credential string) string { return "curl " + flag + credential + " https://h" }
	for _, tc := range []struct{ name, in, want string }{
		{"an assignment before a command", "PGPASSWORD=s3cret psql -h db", "PGPASSWORD=*** psql -h db"},
		{"an exported token", "export GITHUB_TOKEN=abc123", "export GITHUB_TOKEN=***"},
		{"a double-quoted value", `API_KEY="a b c" ./run`, "API_KEY=*** ./run"},
		{"a single-quoted value", "DB_PASSWORD='x y' make", "DB_PASSWORD=*** make"},
		{"after &&", "cd x && AWS_SECRET_ACCESS_KEY=abc aws s3 ls", "cd x && AWS_SECRET_ACCESS_KEY=*** aws s3 ls"},
		{"a flag and its value", "mysql --password s3cret", "mysql --password ***"},
		{"a flag with =", "vault login --token=abc", "vault login --token=***"},
		{"a flag spelled with a dash", "tool --api-key k1 --verbose", "tool --api-key *** --verbose"},
		{"a header in curl", "curl -H 'Authorization: Bearer abc.def' https://api.example/v1", "curl -H 'Authorization: ***' https://api.example/v1"},
		{"an API key header", `curl -H "X-Api-Key: k1" https://h`, `curl -H "X-Api-Key: ***" https://h`},
		{"curl -u", curl("-u ", "alice:pw"), curl("-u ", "alice:***")},
		{"curl --user=", curl("--user=", "alice:pw"), curl("--user=", "alice:***")},
		{"userinfo and a query token", "curl https://u:p@h/x?token=t", "curl https://***@h/x?token=***"},
		{"mysql's attached password", "mysql -h db -uroot -pS3cret app", "mysql -h db -uroot -p*** app"},
		{"mysqldump's attached password", "mysqldump -pS3cret app > dump.sql", "mysqldump -p*** app > dump.sql"},
		{"sshpass", "sshpass -p hunter2 ssh host", "sshpass -p *** ssh host"},
		{"a GitHub token", "echo " + ghp, "echo ***"},
		{"a fine-grained GitHub token", "github_pat_11ABCDEFG0123456789_abcdefghijklmnopqrstuvwxyz", "***"},
		{"a GitLab token", glpat, "***"},
		{"a Slack token", slack, "***"},
		{"a model provider key in a sentence", "use sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123 for it", "use *** for it"},
		{"an AWS access key id", "aws configure set aws_access_key_id AKIAIOSFODNN7EXAMPLE", "aws configure set aws_access_key_id ***"},
		{"a Google API key", google, "***"},
		{"a Vault token", "hvs.CAESIabcdefghijklmnopqrstuvwxyz", "***"},
		{"a JWT", "token " + jwt, "token ***"},
		{"a private key block", openssh + "\n" + opensshBody + "\n" + opensshEnd, openssh + "***" + opensshEnd},
		{"a private key cut short", rsa + "\nMIIE", rsa + "***"},
		{"two on one line", `PGPASSWORD=a psql "postgres://u:p@db/x"`, `PGPASSWORD=*** psql "postgres://***@db/x"`},
		{"a JSON body", `curl -d '{"password":"x","user":"me"}' https://h`, `curl -d '{"password":"***","user":"me"}' https://h`},
		{"a key=value sentence", "set password=hunter2 then retry", "set password=*** then retry"},
		// A line kept alone, out of a command that went on: a quote it opened is
		// closed on a line that is not kept, and what it opened is still masked.
		{"an assignment's quote left open", `PGPASSWORD="abc`, "PGPASSWORD=***"},
		{"a flag's quote left open", "tool --token 'abc", "tool --token ***"},
		{"a JSON value left open", `curl -d '{"password":"abc`, `curl -d '{"password":"***`},
		{"mysql's quote left open", `mysql -p"abc`, "mysql -p***"},
		// A shell word goes on past a closing quote: 'part1'part2 is one value,
		// and masking up to the quote showed the rest of it.
		{"a value quoted in part", "PGPASSWORD='part1'part2 psql", "PGPASSWORD=*** psql"},
		{"an empty quote before the rest", "A0PASSWORD=''0", "A0PASSWORD=***"},
		{"a flag's value quoted in part", `tool --token "a"b --verbose`, "tool --token *** --verbose"},
		{"mysql's password quoted in part", "mysql -p'a'b app", "mysql -p*** app"},
		{"curl -u with the password quoted", curl("-u ", "alice:'pa ss'"), curl("-u ", "alice:***")},
		{"curl -u quoted whole", curl("-u ", `"alice:pa ss"`), curl("-u ", `"alice:***"`)},
		{"curl -u single-quoted whole", curl("-u ", "'alice:pw'"), curl("-u ", "'alice:***'")},
		// Two rules over one value, each with its own end: the header's runs to
		// a quote or the line's end, -u's password to the end of a word. What
		// one leaves, the other reads as more of the value on a second look.
		{"a header's value and -u's word over one another", `curl -u Auth:pw"a b" c`, "curl -u Auth:***"},
		{"the same, quoted again and again", `curl -u Auth:a"b"c'd' e'f' "g" h`, "curl -u Auth:***"},
		{"a bare header with its value quoted", `http GET api.example Authorization:'Bearer abc'`, "http GET api.example Authorization:***"},
		{"a header value holding the other quote", `curl -H "X-Api-Key: a'b" https://h`, `curl -H "X-Api-Key: ***" https://h`},
		// A name that is no credential's took its value with it, and a
		// credential's name inside that value was never read.
		{"a flag after a switch", "tool --verbose --token abc", "tool --verbose --token ***"},
		{"a header after a word ending in a colon", "curl http://api -H Authorization:x", "curl http://api -H Authorization:***"},
		{"a flag's value holding a header", `cmd -auth p:w"a b" Auth: x`, "cmd -auth *** Auth: ***"},
	} {
		if got := Secrets(tc.in); got != tc.want {
			t.Errorf("%s: %q becomes %q, want %q", tc.name, tc.in, got, tc.want)
		}
		if again := Secrets(tc.want); again != tc.want {
			t.Errorf("%s: masking %q again changed it to %q", tc.name, tc.want, again)
		}
	}
}

// pemLines is a PEM block of the given type as its first line, its body and
// its last line.
func pemLines(kind string) (head, body, tail string) {
	lines := strings.Split(strings.TrimSpace(string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: []byte("openssh")}))), "\n")
	return lines[0], lines[1], lines[len(lines)-1]
}

// What is not a secret is left exactly as it was: the record exists to say
// what an agent ran, and a mask on an ordinary word would make it say less.
func TestSecretsLeavesWhatIsNotOneAlone(t *testing.T) {
	for _, in := range []string{
		"",
		"psql -p 5432 -h db",
		"git log -p -1",
		"mysql -p",
		"echo $GITHUB_TOKEN",
		"ls ~/.ssh",
		"cat token_test.go",
		`git commit -m "fix the token refresh"`,
		"docker login --password-stdin -u me",
		"FOO=bar make",
		"git -c user.name=me commit",
		"go test ./internal/textclean/ -run TestSecrets",
		"assess the risk-assessment-documentation-2026 page",
		"https://example.com/path?page=2",
	} {
		if got := Secrets(in); got != in {
			t.Errorf("%q became %q, want it unchanged", in, got)
		}
	}
}

// A command an agent runs can be a whole file written through a heredoc, and
// the hook masks it whole before it keeps the first line: the cost has to stay
// linear in its length.
func BenchmarkSecretsOnALargeCommand(b *testing.B) {
	line := "echo mysql token: x --password y PGPASSWORD=z https://u:p@h/?token=t sk-" + strings.Repeat("a", 24) + "\n"
	for _, size := range []int{64 << 10, 256 << 10, 1 << 20} {
		in := strings.Repeat(line, size/len(line))
		b.Run(strconv.Itoa(size>>10)+"KiB", func(b *testing.B) {
			b.SetBytes(int64(len(in)))
			for b.Loop() {
				Secrets(in)
			}
		})
	}
}
