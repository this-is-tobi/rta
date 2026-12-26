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
	container := func(user string) string { return "docker run --user " + user + " x" }
	for _, tc := range []struct{ name, in, want string }{
		{"an assignment before a command", "PGPASSWORD=s3cret psql -h db", "PGPASSWORD=*** psql -h db"},
		{"an exported token", "export GITHUB_TOKEN=abc123", "export GITHUB_TOKEN=***"},
		{"a double-quoted value", `API_KEY="a b c" ./run`, "API_KEY=*** ./run"},
		{"a single-quoted value", "DB_PASSWORD='x y' make", "DB_PASSWORD=*** make"},
		{"after &&", "cd x && AWS_SECRET_ACCESS_KEY=abc aws s3 ls", "cd x && AWS_SECRET_ACCESS_KEY=*** aws s3 ls"},
		{"a flag and its value", "mysql --password s3cret", "mysql --password ***"},
		{"a flag with =", "vault login --token=abc", "vault login --token=***"},
		{"a header joined to a quoted word", `curl -H 'X-Api-Key: '"abc def" https://h`, "curl -H 'X-Api-Key: '*** https://h"},
		{"a header joined to a bare one", `curl -H "Authorization: Bearer "abc https://h`, `curl -H "Authorization: ***"*** https://h`},
		{"a header joined to a variable", `curl -H 'Authorization: Bearer '$T https://h`, `curl -H 'Authorization: ***'*** https://h`},
		{"a header with a quote in it, as python writes one", `echo 'password: it'"'"'s abc' x`, `echo 'password: ***' x`},
		{"a header in an option's word", "wget --header=X-Api-Key:abc https://h", "wget --header=X-Api-Key:***"},
		{"a header after the line before it", `printf 'Host: a\nX-Api-Key: abc\n'`, `printf 'Host: a\nX-Api-Key: ***`},
		{"an assignment after the line before it", `printf 'A=1\nDB_PASSWORD=abc\n' > x`, `printf 'A=1\nDB_PASSWORD=***' > x`},
		{"PowerShell's variable", "$env:API_KEY='abc'; make", "$env:API_KEY=***; make"},
		{"fish's variable", "set -gx API_KEY abc; make", "set -gx API_KEY ***; make"},
		{"csh's variable", "setenv API_KEY abc", "setenv API_KEY ***"},
		{"a program's setting", "aws configure set aws_secret_access_key abc --profile x", "aws configure set aws_secret_access_key *** --profile x"},
		{"a registry's setting", "npm config set //r.example/:_authToken abc", "npm config set //r.example/:_authToken ***"},
		{"a field of jq's", `jq -n '{password: "abc", user: "ada"}'`, `jq -n '{password: "***", user: "ada"}'`},
		{"a field after a path", `jq -n '{key: .a, password: "abc"}'`, `jq -n '{key: .a, password: ***`},
		{"a password that begins as a path does", "the password: .abc", "the password: ***"},
		{"a netrc on one line", `printf 'machine h login ada password abc' > x`, `printf 'machine h login ada password ***' > x`},
		{"each half of a user and a password quoted", curl("-u ", `"ada":"abc"`), curl("-u ", `"ada":***`)},
		{"the user alone quoted", curl("-u ", "'ada':abc"), curl("-u ", "'ada':***")},
		{"no user", curl("-u ", ":abc"), curl("-u ", ":***")},
		{"a user that a command prints", curl("-u ", "$(id -un):abc"), curl("-u ", "$(id -un):***")},
		{"a quote in the password, as python writes one", curl("-u ", `'ada:it'"'"'s abc'`), curl("-u ", `'ada:***'`)},
		{"a pair in a command for a shell", `sh -c "curl -u \"ada:a b\" h"`, `sh -c "curl -u \"ada:***\" h"`},
		{"a password that begins as an option does", "curl -su ada:-abc h", "curl -su ada:*** h"},
		{"curl's -u among others", "curl -fsSLu ada:abc https://h", "curl -fsSLu ada:*** https://h"},
		{"curl's proxy", "curl -U ada:abc --proxy-user ada:abc https://h", "curl -U ada:*** --proxy-user ada:*** https://h"},
		{"skopeo's pair", "skopeo copy --src-creds ada:abc a b", "skopeo copy --src-creds *** a b"},
		{"httpie's pair", "http --json -a ada:abc h/x", "http --json -a *** h/x"},
		{"a registry's password", "docker login -u ada -p abc r.example", "docker login -u ada -p *** r.example"},
		{"a cloud's", "az login --service-principal -u x -p abc --tenant y", "az login --service-principal -u x -p *** --tenant y"},
		{"redis's", "redis-cli -h x -a abc ping", "redis-cli -h x -a *** ping"},
		{"mongo's", "mongosh -u ada -p abc x", "mongosh -u ada -p *** x"},
		{"ldap's", "ldapsearch -x -D cn=a -w abc -b x", "ldapsearch -x -D cn=a -w *** -b x"},
		{"zip's", "zip -r -P abc a.zip b; unzip -P abc a.zip", "zip -r -P *** a.zip b; unzip -P *** a.zip"},
		{"7-Zip's", "7z x -pabc a.7z", "7z x -p*** a.7z"},
		{"sqlcmd's", "sqlcmd -S x -U sa -P abc", "sqlcmd -S x -U sa -P ***"},
		{"mosquitto's", "mosquitto_pub -u a -P abc -t x", "mosquitto_pub -u a -P *** -t x"}, //nolint:misspell // the program's name
		{"openssl's", "openssl enc -aes-256-cbc -k abc -in x", "openssl enc -aes-256-cbc -k *** -in x"},
		{"htpasswd's", "htpasswd -nb ada abc | tee x", "htpasswd -nb ada *** | tee x"},
		{"htpasswd's, into a file", "htpasswd -cbB x ada 'a b'", "htpasswd -cbB x ada ***"},
		{"vault's", "vault login abc", "vault login ***"},
		{"one that begins as an option does", "mysql -p-abc app", "mysql -p*** app"},
		{"a share's", "smbclient -U ada%abc //h/x", "smbclient -U ada%*** //h/x"},
		{"one that is piped", "echo abc | sudo -S make install", "echo *** | sudo -S make install"},
		{"one that is printed and piped", `printf '%s' "a b" | docker login -u x --password-stdin r`, `printf *** | docker login -u x --password-stdin r`},
		{"one that is fed", "gh auth login --with-token <<< abc", "gh auth login --with-token <<< ***"},
		{"a password after a user that is a number", curl("-u ", "1001:4821"), curl("-u ", "1001:***")},
		{"one in a container", "docker run curlimages/" + curl("-u ", "1001:4821"), "docker run curlimages/" + curl("-u ", "1001:***")},
		{"one after a container", "docker ps; x -u 1001:4821", "docker ps; x -u 1001:***"},
		{"what a command prints, after a user", curl("-u ", "$():$()"), curl("-u ", "$():***")},
		{"a number longer than a group's", container("1000:12345678901"), container("1000:***")},
		{"a number after a name, in a container", "docker run x -u ada:4821", "docker run x -u ada:***"},
		{"one after a longer name than a container's", "xdocker -u 1001:4821; docker2 -u 1001:4821", "xdocker -u 1001:***; docker2 -u 1001:***"},
		{"a pair in two quoted words", curl("-u ", `'ada:'"abc"`), curl("-u ", "'ada:***")},
		{"one that says yes, where nothing else stands there", "sshpass -p yes ssh h", "sshpass -p *** ssh h"},
		{"a word after a number, in a container", container("1000:hunter2"), container("1000:***")},
		{"a password that a variable of any other name holds", curl("-u ", `"$USER:$PW"`), curl("-u ", `"$USER:***"`)},
		{"a blank after a number", container("'1000:1 2'"), container("'1000:***'")},
		{"a blank after the group's", curl("-u ", `"ada:$GID b"`), curl("-u ", `"ada:***"`)},
		{"a word after the group's", curl("-u ", "ada:$GIDx"), curl("-u ", "ada:***")},
		{"a value that := gives", `password := "hunter2"`, "password :***"},
		{"a make variable that := gives", "TOKEN := abc", "TOKEN :***"},
		{"a password of signs alone", "echo 'password: !@#$%^&*'", "echo 'password: ***'"},
		{"a password that begins as a pattern does", "echo 'password: .*x'", "echo 'password: ***'"},
		{"a password that begins as no does", "--password=nope --token=false1", "--password=*** --token=***"},
		{"an empty one", `mysql --password="" -h db`, `mysql --password=*** -h db`},
		{"one more after a name that is on or off", "auth: false, password: abc", "auth: ***"},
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
		{"npm's token of a registry", "npm config set //r.example/:_authToken=abc", "npm config set //r.example/:_authToken=***"},
		{"a flag of two letters for a password", "x --pw=abc --port=1", "x --pw=*** --port=1"},
		{"a Slack webhook", "curl https://hooks.slack.com/services/T0" + "A1B2C3D4E/B0F6G7H8J9K/" + strings.Repeat("aB3d", 6) + " -d x", "curl https://hooks.slack.com/services/*** -d x"},
		{"a Slack workflow", "https://hooks.slack.com/triggers/T0" + "A1B2C3/123456789/" + strings.Repeat("aB3d", 6), "https://hooks.slack.com/triggers/***"},
		{"a Discord webhook", "https://discord.com/api/webhooks/123456789012345678/" + strings.Repeat("aB3d", 17), "https://discord.com/api/webhooks/123456789012345678/***"},
		{"a versioned Discord webhook", "https://discordapp.com/api/v10/webhooks/123/" + strings.Repeat("aB3d", 17), "https://discordapp.com/api/v10/webhooks/123/***"},
		{"a Telegram bot", "https://api.telegram.org/bot" + "1234567890:" + strings.Repeat("aB3d", 8), "https://api.telegram.org/bot***"},
		{"a Teams webhook", "https://acme.webhook.office.com/webhookb2/" + strings.Repeat("0a1b2c3d", 4) + "@x/IncomingWebhook/y", "https://acme.webhook.office.com/webhookb2/***"},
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
		// An escaped quote closes nothing, and what comes after a blank that a
		// backslash or a quote keeps in the word is the value still.
		{"a single quote written in single quotes", `PGPASSWORD='it'\''s my s3cret' psql`, "PGPASSWORD=*** psql"},
		{"an escaped double quote", `PGPASSWORD="it\"s my s3cret" psql`, "PGPASSWORD=*** psql"},
		{"escaped blanks", `PGPASSWORD=it\ my\ s3cret psql`, "PGPASSWORD=*** psql"},
		{"a quote with escapes in it", `PGPASSWORD=$'it\'s my s3cret' psql`, "PGPASSWORD=*** psql"},
		{"a flag's escaped quote", `tool --password 'it'\''s my s3cret' -v`, "tool --password *** -v"},
		{"mysql's escaped quote", `mysql -p'it'\''s my s3cret' db`, "mysql -p*** db"},
		{"curl -u with an escaped double quote", curl("-u ", `"alice:it\"s my s3cret"`), curl("-u ", `"alice:***"`)},
		{"curl -u with an escaped single quote", curl("-u ", `'alice:it'\''s my s3cret'`), curl("-u ", `'alice:***'`)},
		{"curl -u with escaped blanks", curl("-u ", `alice:it\ my\ s3cret`), curl("-u ", "alice:***")},
		{"a header with an escaped double quote", `curl -H "X-Api-Key: a\"s3cret" https://h`, `curl -H "X-Api-Key: ***" https://h`},
		{"a header with an escaped single quote", `curl -H 'X-Api-Key: a'\''s3cret' https://h`, `curl -H 'X-Api-Key: ***' https://h`},
		{"an escape the kept line ends at", `PGPASSWORD="a\`, "PGPASSWORD=***"},
		{"the same in a word quoted whole", `docker run -e "TOKEN=a\`, `docker run -e "TOKEN=***`},
		{"an apostrophe in a quote left open", `docker run -e "TOKEN=it's`, `docker run -e "TOKEN=***`},
		// What is quoted whole is a value to its closing quote, blanks and all.
		{"a quoted variable for a container", `docker run -e "DB_PASSWORD=my s3cret" db`, `docker run -e "DB_PASSWORD=***" db`},
		{"the same in single quotes", `docker run -e 'DB_PASSWORD=it'\''s my s3cret' db`, `docker run -e 'DB_PASSWORD=***' db`},
		{"a quoted form field", `curl -d "password=s3cret" https://h`, `curl -d "password=***" https://h`},
		{"a quoted flag", `tool "--token=s3cret" run`, `tool "--token=***" run`},
		// A command in quotes has its own words, and what comes after the quote is
		// no part of them.
		{"a command for another shell", `bash -c "PGPASSWORD=s3cret psql -c 1"`, `bash -c "PGPASSWORD=*** psql -c 1"`},
		{"one a shell runs with more options", `bash -lc 'export TOKEN=s3cret; make' && ls`, `bash -lc 'export TOKEN=***; make' && ls`},
		{"a command for another host", `ssh -p 22 h "TOKEN=s3cret make" && ls`, `ssh -p 22 h "TOKEN=*** make" && ls`},
		{"the last word of a quoted command", `bash -c "make; export TOKEN=s3cret"; rm -rf dist`, `bash -c "make; export TOKEN=***"; rm -rf dist`},
		{"a flag that ends one", `sh -c 'vault login --token s3cret' && rm -rf dist`, `sh -c 'vault login --token ***' && rm -rf dist`},
		{"a quoted value in a quoted command", `sh -c "TOKEN='my s3cret' make" && ls`, `sh -c "TOKEN=*** make" && ls`},
		{"an escaped quote in one", `sh -c "TOKEN=\"my s3cret\" make" && ls`, `sh -c "TOKEN=*** make" && ls`},
		{"double quotes in one in single quotes", `sh -c 'TOKEN="my s3cret" make' && ls`, `sh -c 'TOKEN=*** make' && ls`},
		{"the escape of a single quote in one", `sh -c 'TOKEN='\''my s3cret'\'' make' && ls`, `sh -c 'TOKEN=*** make' && ls`},
		{"a header in a quoted command", `sh -c "curl -H \"X-Api-Key: a s3cret\" https://h"`, `sh -c "curl -H \"X-Api-Key: ***\" https://h"`},
		{"a command in backquotes", "echo `TOKEN=s3cret make`", "echo `TOKEN=*** make`"},
		{"what is escaped is no quote", `API_KEY=\'; rm -rf dist; : \'`, `API_KEY=***; rm -rf dist; : \'`},
		{"nor is an apostrophe in a comment", `make # don't` + "\n" + `TOKEN=$'it\'s my s3cret' make`, "make # don't\nTOKEN=*** make"},
		{"nor is one that is escaped", `echo \" TOKEN=$'it\'s my s3cret' make`, `echo \" TOKEN=*** make`},
		{"a backslash escapes nothing in single quotes", `echo 'a\' TOKEN=$'it\'s my s3cret' make`, `echo 'a\' TOKEN=*** make`},
		{"a name after a quote that closed", `echo "a"TOKEN=s3cret b "c"`, `echo "a"TOKEN=*** b "c"`},
		{"an escaped quote in a value quoted whole", `docker run -e "DB_PASSWORD=it\"s my s3cret" db`, `docker run -e "DB_PASSWORD=***" db`},
		{"a quote in the quote that ends first", `sh -c 'echo TOKEN=a"s3cret' && rm -rf "$D"`, `sh -c 'echo TOKEN=***' && rm -rf "$D"`},
		{"an apostrophe before a quoted value", `echo don"'"t it's; TOKEN='my s3cret' make`, `echo don"'"t it's; TOKEN=*** make`},
		// A name after another option's =, in a list, or with a dot or a dash in it.
		{"a literal of a secret", "kubectl create secret generic x --from-literal=password=s3cret", "kubectl create secret generic x --from-literal=password=***"},
		{"one with a dash in its name", "kubectl create secret generic x --from-literal db-password=s3cret", "kubectl create secret generic x --from-literal db-password=***"},
		{"a chart's value", "helm upgrade x --set image.tag=1,auth.password=s3cret", "helm upgrade x --set image.tag=1,auth.password=***"},
		{"a property", "mvn verify -Dsonar.token=s3cret", "mvn verify -Dsonar.token=***"},
		{"JSON in double quotes", `curl -d "{\"password\": \"my s3cret\", \"user\": \"me\"}" https://h`, `curl -d "{\"password\": \"***\", \"user\": \"me\"}" https://h`},
		{"a quote in JSON in double quotes", `curl -d "{\"password\":\"a\\\"s3cret\"}" https://h`, `curl -d "{\"password\":\"***\"}" https://h`},
		{"an argument in a list of them", `{"args":["run","-e","TOKEN=s3cret","db"]}`, `{"args":["run","-e","TOKEN=***","db"]}`},
		{"the last argument of a command in one", `["sh","-c","export TOKEN=s3cret"],["ls"]`, `["sh","-c","export TOKEN=***"],["ls"]`},
		{"the last word of a command in one", `["sh","-c","make; export TOKEN=s3cret"],["ls"]`, `["sh","-c","make; export TOKEN=***"],["ls"]`},
		{"a quoted value that goes on", `run "TOKEN=my "s3cret db`, `run "TOKEN=*** db`},
		// A passphrase is a password by another name, and the store's own is one.
		{"the store's passphrase", "RTA_KV_PASSPHRASE='my s3cret' rta kv get x", "RTA_KV_PASSPHRASE=*** rta kv get x"},
		{"a passphrase in a flag", "gpg --batch --passphrase s3cret -d f.gpg", "gpg --batch --passphrase *** -d f.gpg"},
		{"one in JSON", `{"passphrase":"s3cret","user":"me"}`, `{"passphrase":"***","user":"me"}`},
		{"a password's short name", "DB_PASS=s3cret SMTP_PASS=s3cret make", "DB_PASS=*** SMTP_PASS=*** make"},
		{"MySQL's variable", "MYSQL_PWD=s3cret mysql -h db", "MYSQL_PWD=*** mysql -h db"},
		{"sshpass's variable", "SSHPASS=s3cret sshpass -e ssh host", "SSHPASS=*** sshpass -e ssh host"},
		{"a short flag of openssl", "openssl rsa -in k.pem -passin pass:s3cret -out o", "openssl rsa -in k.pem -passin *** -out o"},
		{"a short flag of curl", "curl --cert c.pem --pass s3cret https://h", "curl --cert c.pem --pass *** https://h"},
		{"single quotes for JSON's", `python3 -c "login({'password': 's3cret'})"`, `python3 -c "login({'password': '***'})"`},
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

// The services that give their tokens a prefix, each with one of its length.
func TestSecretsKnowsATokenByItsPrefix(t *testing.T) {
	hex, word := strings.Repeat("0a1b2c3d", 16), strings.Repeat("a1B2c3D4", 16)
	for service, token := range map[string]string{
		"age":          "AGE-SECRET-KEY-1" + strings.ToUpper(word[:58]),
		"Context7":     "ctx7sk-" + hex[:8] + "-" + hex[:4] + "-" + hex[:4] + "-" + hex[:4] + "-" + hex[:12],
		"Databricks":   "dapi" + hex[:32],
		"DigitalOcean": "dop_v1_" + hex[:64],
		"Docker":       "dckr_pat_" + word[:27],
		"Doppler":      "dp.st.prod_api." + word[:43],
		"Grafana":      "glsa_" + word[:32] + "_" + hex[:8],
		"Hugging Face": "hf_" + word[:34],
		"Linear":       "lin_api_" + word[:40],
		"Notion":       "ntn_" + word[:46],
		"Perplexity":   "pplx-" + word[:48],
		"Postman":      "PMAK-" + hex[:24] + "-" + hex[:34],
		"PyPI":         "pypi-" + word[:80],
		"RubyGems":     "rubygems_" + hex[:48],
		"SendGrid":     "SG." + word[:22] + "." + word[:43],
		"Sentry":       "sntryu_" + hex[:64],
		"Shopify":      "shpat_" + hex[:32],
	} {
		if got := Secrets("run " + token + " now"); got != "run "+Masked+" now" || !HasToken(token) {
			t.Errorf("%s: %q", service, got)
		}
	}
}

// A number is a count under the name of one, and may be all there is to a credential under
// another.
func TestANumberIsACredentialUnderTheNameOfOne(t *testing.T) {
	for in, want := range map[string]string{
		"X-Max-Tokens: 4096":        "X-Max-Tokens: 4096",
		"X-Auth-Token: 4096":        "X-Auth-Token: ***",
		"API-Tokens: 1234567890123": "API-Tokens: ***",
		"API-Tokens: 12ab":          "API-Tokens: ***",
	} {
		if got := Credentials(in); got != want {
			t.Errorf("Credentials(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"API_TOKEN=482913 make":               "API_TOKEN=*** make",
		"DB_PASSWORD=12345678 make":           "DB_PASSWORD=*** make",
		"serve --token 482913":                "serve --token ***",
		"TOKENS_SECRET=482913 make":           "TOKENS_SECRET=*** make",
		"API_TOKENS=482913,x make":            "API_TOKENS=*** make",
		"API_TOKENS=123456789:AAFx make":      "API_TOKENS=*** make",
		"API_TOKENS=1234567890123 make":       "API_TOKENS=*** make",
		"API_TOKENS=12ab34cd make":            "API_TOKENS=*** make",
		"a maxTokens: 1500, password: hunter": "a maxTokens: 1500, password: ***",
		"maxTokens: 1500, password: hunter":   "maxTokens: ***",
		"API_TOKENS: 1234567890123":           "API_TOKENS: ***",
		"session: 1500":                       "session: ***",
	} {
		if got := Secrets(in); got != want {
			t.Errorf("Secrets(%q) = %q, want %q", in, got, want)
		}
	}
}

// What is not a secret is left exactly as it was: the record exists to say
// what an agent ran, and a mask on an ordinary word would make it say less.
func TestSecretsLeavesWhatIsNotOneAlone(t *testing.T) {
	for _, in := range []string{
		// How many tokens there are.
		"MODEL_CONTEXT_TOKENS=32000 make",
		"export MAX_TOKENS=64_000",
		"MAX_TOKENS=32k make",
		"maxTokens: 100,\nmaxRetries: 4",
		"maxTokens: 100,",
		"serve --max-tokens 4096 x",
		"serve --max-tokens=4096",
		"echo 'maxTokens: 1500'",
		"printf 'model: m\\n  contextTokens: 32000\\n'",
		`{"max_tokens": "2048"}`,
		"score({ latency: 5, tokens: 12 })",
		"score({ tokens: 12, latency: 5 })",
		"tokenCount: 40",
		"max_tokens: 4096\ntokens: 12",
		"curl https://x.example/v1?max_tokens=100",
		"",
		"psql -p 5432 -h db",
		"git log -p -1",
		"mysql -p",
		"echo $GITHUB_TOKEN",
		"ls ~/.ssh",
		"cat token_test.go",
		`git commit -m "fix the token refresh"`,
		"docker login --password-stdin -u me",
		"date -u +%Y-%m-%dT%H:%M:%SZ",
		"date -u '+%H:%M'",
		`date -u "+%H:%M:%S"`,
		"FOO=bar make",
		"git -c user.name=me commit",
		// A user and a group, and no password.
		"docker run --user 1000:1000 alpine id",
		"docker compose run -u 0:0 web sh",
		`podman run --user="1000:1000" alpine`,
		"docker run -u $(id -u):$(id -g) alpine",
		`docker run -u "$(id -u):$(id -g)" alpine`,
		`docker run --user "$UID:$GID" alpine`,
		"docker run --user=${UID}:${GID} alpine",
		"docker run -u $():$() alpine",
		"docker run -v curly:/x -u 1000:1000 xhost",
		"dockerd; /usr/bin/docker run -u 1000:1000 alpine",
		// The letter of a password's option where it is another's.
		"docker run -p 80:80 -a stdout nginx",
		"docker compose -p web up -d; docker login ghcr.io",
		"redis-cli -h x ping -a",
		"mongosh -u ada -p --host x",
		"mkdir -p a && unzip a.zip -d b",
		"openssl enc -d -in x",
		"curl https://h -a x:y",
		"curl -XPUT -o out host:80/x",
		"rsync -avu host:path .",
		"htpasswd -c x ada",
		"vault login -method=oidc",
		"echo a | sudo tee x; echo b | docker build -",
		"echo sudo -S",
		"echo done; cat f | sudo -S ls",
		"vault login username=ada",
		"set -euo pipefail",
		"set -gx API_TOKEN (pass show x)",
		"rta config set hooks.rules.secret tell",
		"write `-H 'X-Api-Key: '` before it",
		"npm config set registry https://r.example",
		"git config set user.signingkey ABCDEF",
		"ffuf -u https://example.com/FUZZ -w words",
		"jq '{key: .key, token: .t}' x.json",
		// A name that begins as a key's or an authorization's does.
		"docker pull quay.io/keycloak/keycloak:26.7",
		`git commit -m "fix(keyboard): one key opens it"`,
		`git commit -m "keywords: a, b"`,
		"git log --author=ada --format='Author: %an <%ae>'",
		"GIT_AUTHOR_NAME=Ada GIT_AUTHOR_DATE=2026-01-02 git commit -m x",
		// An option about a credential, which it does not hold.
		"restic --password-file /run/pw snapshots",
		"openstack --os-auth-url http://keystone:5000 server list",
		"docker login --password-stdin registry.example",
		"vault write x --token-ttl 1h",
		// What is looked for after a name, and what is printed there.
		`grep -rn 'Key: *"' .`,
		"grep -oE 'password: .*' x.yaml",
		`rg 'session: \w+' .`,
		`rg "token: (\S+)" .`,
		"grep 'password: [^\"]*$' x",
		`grep -i "token: " x.log`,
		`printf 'token: %s\n' x`,
		`echo "auth=$?"`,
		`echo "tokens: $#"`,
		// A setting that is on or off.
		"ssh -o StrictHostKeyChecking=no host uptime",
		"sed -i 's/persist-credentials: true/persist-credentials: false/' ci.yml",
		"x --set auth=false",
		"for _, key := range keys {",
		"go test ./internal/textclean/ -run TestSecrets",
		"assess the risk-assessment-documentation-2026 page",
		"https://example.com/path?page=2",
		`grep -rn "token=" src && ls`,
		`sh -c "make key=" && ls`,
		"helm upgrade x --set auth.enabled=true",
		"git -c user.signingkey=ABCDEF commit",
		`python3 -c "print({'key': 'value'})"`,
		`git commit -m "don't" && make`,
		"PWD=/srv/app OLDPWD=/srv make",
		"BYPASS=1 make",
		"3 tests, pass: 2, fail: 1",
		"kubectl -n dp.prod.example get pods",
		"pypi-server run -p 8080 ./packages",
		"rta kv exec ctx7sk -- npx -y @upstash/context7-mcp",
		"see https://hooks.slack.com/services/ and https://api.telegram.org/bots",
		"open https://discord.com/api/webhooks/123456789012345678/",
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

// What a variable is given may be another one with its value, for a program that takes them
// in a word, and the name that counts is the one next to that.
func TestAnAssignmentInTheValueOfAnotherIsMasked(t *testing.T) {
	for in, want := range map[string]string{
		"export EXTRA_ENV=API_TOKEN=hunter":  "export EXTRA_ENV=API_TOKEN=***",
		"EXTRA_ENV=API_TOKEN=hunter make":    "EXTRA_ENV=API_TOKEN=*** make",
		"make ARGS=--set=API_TOKEN=hunter x": "make ARGS=--set=API_TOKEN=*** x",
		"helm --set env=API_TOKEN=hunter":    "helm --set env=API_TOKEN=***",
		"A=B=C=DB_PASSWORD=hunter x":         "A=B=C=DB_PASSWORD=*** x",
		"make ARGS=NAME=value x":             "make ARGS=NAME=value x",
		"test \"$a\"==token=b":               "test \"$a\"==token=b",
	} {
		if got := Secrets(in); got != want {
			t.Errorf("Secrets(%q) = %q, want %q", in, got, want)
		}
	}
}
