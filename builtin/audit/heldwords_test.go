package audit

import (
	"slices"
	"strings"
	"testing"
)

// filled is line with a value in it that a service could have given out, and a token of
// a shape that says so by itself, neither of them whole in this file.
func filled(line string) string {
	return strings.NewReplacer("$SECRET", heldValue(), "$SHAPED", "ghp_"+strings.Repeat("a1", 18), "$WEBHOOK", webhook("slack")).Replace(line)
}

// webhook is the address of one of service's, not whole in this file.
func webhook(service string) string {
	return map[string]string{
		"slack":    "https://hooks.slack.com/services/T0" + "A1B2C3D4E/B0F6G7H8J9K/" + strings.Repeat("aB3d", 6),
		"discord":  "https://discord.com/api/webhooks/123456789012345678/" + strings.Repeat("aB3d", 17),
		"telegram": "https://api.telegram.org/bot" + "1234567890:" + strings.Repeat("aB3d", 8) + "xyz",
		"teams":    "https://acme.webhook.office.com/webhookb2/" + strings.Repeat("0a1b2c3d", 4) + "/IncomingWebhook/x",
	}[service]
}

func whatIsHeld(held []heldArg) []string {
	var out []string
	for _, h := range held {
		out = append(out, h.what)
	}
	return out
}

// A line is taken apart as a shell does it, so that a value has all of its word, and what
// the shell puts there itself is told from what is written.
func TestALineIsTakenApartAsAShellDoesIt(t *testing.T) {
	const x = "${_}"
	for line, want := range map[string][]string{
		`a  b	c`:                     {"^a", "b", "c"},
		`a 'b c' "d e"f 'g'"h"`:      {"^a", "b c", "d ef", "gh"},
		`a "b \"c\" \d" d\ e '\'`:    {"^a", `b "c" \d`, "d e", `\`},
		`a '' ""`:                    {"^a", "", ""},
		`a; b && c | d` + "\ne":      {"^a", "^b", "^c", "^d", "^e"},
		`a $b "$c-d" ${e} '$f' $1$?`: {"^a", x, x + "-d", "${e}", "$f", x + x},
		`a "${b:-c d}" ${b:?gone} ${b%.*} ${b:-${c}} ${b:-$c}`: {"^a", "${b:-c d}", x, x, x, x},
		`a ${env:B} {env:C}`:     {"^a", "${env:B}", "{env:C}"},
		`a --t $(b c "d e") f`:   {"^a", "--t", x, "f", "^b", "c", "d e"},
		`a "x: $(b "$(c d)")" f`: {"^a", "x: " + x, "f", "^c", "d", "^b", x},
		"a `b c`d":               {"^a", x + "d", "^b", "c"},
		`(a b) c`:                {"^c", "^a", "b"},
		`a <(b c) >d`:            {"^a", "d", "^b", "c"},
		`a $'b' $"c" $`:          {"^a", "b", "c", "$"},
		`a 'never closed b`:      {"^a", "never closed b"},
		`a) b`:                   {"^a", "^b"},
		"a b\\\nc \\":            {"^a", "bc"},
		// A comment, whose apostrophe opens no quote.
		"a b # it's 'c\nd 'e'":    {"^a", "b", "^d", "e", "^its c"},
		"# c d\na#b c # e":        {"^a#b", "c", "^c", "d", "^e"},
		`a "# b" \# c '#' ${d#e}`: {"^a", "# b", "#", "c", "#", x},
		// What a program is given to read, line by line, and what is behind it.
		"a <<E b\nit's c\nd 'e'\nE\nf 'g h'": {"^a", "b", "^f", "g h", "^its c", "^d", "e"},
		"a <<-'E F'; b\n\tc\n\tE F\nd":       {"^a", "^b", "^d", "^c"},
		"a << \"E\" <<\\G\nb\nE\nc\nG\nd":    {"^a", "^d", "^b", "^c"},
		"a <<E\n{\"b\": \"c d\"}\nE":         {"^a", `^{"b": "c d"}`, "^{b:", "c d}"},
		"a $(b <<E\nit's )\nE\n) c":          {"^a", x, "c", "^its )", "^b"},
		// With no end it is read as the rest of the line is, and so is a word given with <<<.
		"a <<E\nb 'c d'": {"^a", "^b", "c d"},
		"a <<<'b c' d":   {"^a", "b c", "d"},
		"a <<":           {"^a"},
		// What only prints a text is that text.
		"a $(echo b) \"c$(printf '%s\\n' 'd e')f\" `echo -n g`": {"^a", "b", "cd ef", "g", "^echo", "b", "^printf", `%s\n`, "d e", "^echo", "-n", "g"},
		`a $(printf 'b\n')c`:                {"^a", "bc", "^printf", `b\n`},
		`a $(echo $b) $(echo c d) $(b c)`:   {"^a", x, x, x, "^echo", x, "^echo", "c", "d", "^b", "c"},
		`a ${b-c d} ${e:=f} ${g:+h} ${i=j}`: {"^a", "${b:-c d}", "${e:-f}", "${g:-h}", "${i:-j}"},
	} {
		var got []string
		for _, w := range splitLine(line) {
			if w.first {
				w.text = "^" + w.text
			}
			got = append(got, w.text)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s\n is %q\nwant %q", line, got, want)
		}
	}
}

// Only what is before a pipe is read by what is behind it.
func TestACommandIsSaidToReadWhatThatBeforeItPrints(t *testing.T) {
	for line, want := range map[string][]string{
		"a | b |& c || d; e & f && g\nh": {"b", "c"}, "a || b | c": {"c"}, "(a | b) | c": {"c", "b"}, "a | b; c": {"b"}, "a |\n b": {"b"}, "a": nil,
	} {
		var got []string
		for _, w := range splitLine(line) {
			if w.piped {
				got = append(got, w.text)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s\n has %q read a pipe, want %q", line, got, want)
		}
	}
}

// afterFlags are commands with one credential each, most of them after a flag that says
// nothing of it by its name, and what a row says of it.
var afterFlags = map[string]string{
	`curl -u me:$SECRET https://h/`:                                         "the password after -u",
	`curl -u "me:$SECRET" https://h/`:                                       "the password after -u",
	`curl -sSu me:$SECRET https://h/`:                                       "the password after -sSu",
	`curl -ume:$SECRET https://h/`:                                          "the password after -u",
	`curl --user me:$SECRET https://h/`:                                     "the password after --user",
	`curl --user=me:$SECRET https://h/`:                                     "the password after --user",
	`curl --proxy-user me:$SECRET https://h/`:                               "the password after --proxy-user",
	`timeout 5 /usr/bin/curl -u me:$SECRET https://h/`:                      "the password after -u",
	`mysql -u root -p$SECRET app`:                                           "the password after -p",
	`docker exec db mysqldump -uroot -p$SECRET app`:                         "the password after -p",
	`sshpass -p $SECRET ssh -p 22 me@h`:                                     "the password after -p",
	`sshpass -p$SECRET ssh me@h`:                                            "the password after -p",
	`docker login -u me -p $SECRET registry.example.com`:                    "the password after -p",
	`helm registry login registry.example.com -p $SECRET`:                   "the password after -p",
	`redis-cli -h db -a $SECRET ping`:                                       "the password after -a",
	`curl -d "user=me&password=$SECRET" https://h/`:                         "password in a form",
	`curl -d '{"user": "me", "password": "$SECRET"}' https://h/`:            "password in JSON",
	`curl -d "{\"password\": \"$SECRET\"}" https://h/`:                      "password in JSON",
	`helm upgrade app ./chart --set db.auth.password=$SECRET`:               "db.auth.password",
	`git -c http.extraHeader="Authorization: Basic $SECRET" fetch`:          "the header Authorization",
	`curl -H"X-Api-Key: $SECRET" https://h/`:                                "the header X-Api-Key",
	`curl --header="X-Api-Key: $SECRET" https://h/`:                         "the header X-Api-Key",
	`x --headers '{"Authorization":"Bearer $SECRET"}'`:                      "Authorization in JSON",
	`true && bash -c "API_TOKEN='$SECRET' ./run"`:                           "API_TOKEN",
	`bash -c "sh -c 'x --token $SECRET'"`:                                   "--token",
	`echo $(curl -H 'X-Api-Key: $SECRET' https://h/)`:                       "the header X-Api-Key",
	"# it's a comment\nAPI_TOKEN=$SECRET ./x":                               "API_TOKEN",
	"x; # API_TOKEN=$SECRET ./x":                                            "API_TOKEN",
	"cat <<EOF\nit's\nEOF\nAPI_TOKEN=$SECRET ./x":                           "API_TOKEN",
	"cat > .env <<'EOF'\nWHO=me\nAPI_TOKEN=$SECRET\nEOF":                    "API_TOKEN",
	"curl -d @- h <<EOF\n{\"who\": \"me\", \"password\": \"$SECRET\"}\nEOF": "password in JSON",
	`API_TOKEN=$(echo $SECRET) ./x`:                                         "API_TOKEN",
	"curl -H \"X-Api-Key: `printf '%s' $SECRET`\" h":                        "the header X-Api-Key",
	`: ${API_TOKEN:=$SECRET}`:                                               "API_TOKEN",
	`API_TOKEN=${API_TOKEN:-$SECRET} ./x`:                                   "API_TOKEN",
	`API_TOKEN=${CI:+$SECRET} ./x`:                                          "API_TOKEN",
	`ssh me@h "mysql -uroot -p$SECRET app"`:                                 "the password after -p",
	`echo $SECRET | docker login -u me --password-stdin`:                    "the password it pipes",
	`printf '%s\n' '$SECRET' | sudo -S ls`:                                  "the password it pipes",
	`echo $SECRET | gh auth login --with-token`:                             "the password it pipes",
	`curl -u $SECRET: https://h/`:                                           "the password after -u",
	`http -a me:$SECRET h`:                                                  "the password after -a",
	`xh --auth me:$SECRET h`:                                                "the password after --auth",
	`mongosh -u me -p $SECRET h`:                                            "the password after -p",
	`sqlcmd -S h -U sa -P $SECRET`:                                          "the password after -P",
	`ldapsearch -x -D cn=me -w $SECRET -b dc=x`:                             "the password after -w",
	`az login --service-principal -u me -p $SECRET`:                         "the password after -p",
	`7z x -p$SECRET a.7z`:                                                   "the password after -p",
	`aws configure set aws_secret_access_key $SECRET --profile a`:           "aws_secret_access_key",
	`aws configure set profile.a.aws_session_token $SECRET`:                 "aws_session_token",
	`npm config set //registry.example.com/:_authToken $SECRET`:             "_authToken",
	`npm config set //registry.example.com/:_authToken=$SECRET`:             "_authToken",
	`npm publish --_auth=$SECRET`:                                           "--_auth",
	`psql "host=h user=me password=$SECRET dbname=a"`:                       "a password in a connection string",
	`x --to 'Server=h;User Id=sa;Password=$SECRET;'`:                        "a password in a connection string",
	`x 'jdbc:sqlserver://h:1433;user=sa;password=$SECRET'`:                  "a password in a connection string",
	`ssh me@h docker login -u me -p $SECRET registry.example.com`:           "the password after -p",
	`x 'me:$SECRET@tcp(h:3306)/a'`:                                          "a password in a connection string",
}

func TestAPasswordIsFoundAfterTheFlagsThatDoNotNameIt(t *testing.T) {
	for line, want := range afterFlags {
		line := filled(line)
		if got := whatIsHeld(ofServer.words("svc", commandWords([]string{"-c", line}))); !slices.Equal(got, []string{want}) {
			t.Errorf("%s\n holds %q, want %q", line, got, want)
		}
	}
	for _, line := range []string{
		`curl -u me https://h/`, `curl -u "$USER:$PASS" https://h/`, `curl -u ${env:USER}:${env:PASS} https://h/`, `curl -u me: https://h/`,
		`docker run -u 1000:1000 image`, `sudo -u me:$SECRET ls`, `ssh -p 2222 h`, `docker run -p 8080:80 image`,
		`mysql -u root -p app`, `az account show ; x -p$SECRET`, `ldapsearch -W -D cn=me`, `mysql -p"$PW" app`, `docker run --name mysql -p3306:3306 mysql:8`, `docker login -u me --password-stdin`,
		`gh auth login -p https`, `sshpass -e ssh -p 22 h`, `curl -u "${WHO:-me}:$PASS" https://h/`, `curl -u me:${PASS} https://h/`,
		`rta kv exec API_TOKEN=api-token -- ./x`, `sshpass -f ~/.pw ssh h`, `mysql -uroot app ; x -p$SECRET`, `x --token; deploy2 prod`,
		`echo "$PW" | docker login --password-stdin`, `pass show a | sudo -S ls`, `echo $SECRET | sha256sum -S`, `echo $SECRET || sudo -S ls`, `echo $SECRET; sudo -S ls`,
		`echo a | tee b; sudo -S ls`, `curl -u $KEY: h`, `aws configure set region eu-west-1`, `aws configure set aws_secret_access_key "$KEY"`, `npm config get _authToken`,
		`npm config set //h/:_authToken '${NPM_TOKEN}'`, `API_TOKEN=${API_TOKEN:-$OTHER} ./x`, `: ${API_TOKEN:?not set}`, `ssh me@h "ls -la /x"`, `ssh -p 2222 me@h uptime`,
		`ssh h ls; echo "mysql -p$SECRET app"`, `node -e "n = 1; password = read(n); print(n)"`,
		`psql "host=h user=me dbname=a"`, `psql "host=h password=$PW dbname=a"`, `x a=1 b=2 c=3`, "# don't\nls", "cat <<EOF\nthe token: it's in the store\nEOF",
	} {
		if got := whatIsHeld(ofServer.words("svc", commandWords([]string{"-c", filled(line)}))); len(got) > 0 {
			t.Errorf("%s holds %q", line, got)
		}
	}
}

// What is said of a credential is where it stands, and a command can have it where the
// name of a flag or a variable goes.
func TestNoPartOfAValueIsInWhatIsSaidOfIt(t *testing.T) {
	for _, line := range []string{
		`x --api-key:$SECRET --token=$SECRET`, `x "--api-key: $SECRET" y`, `x -Hapi-key:$SECRET`, `x --$SHAPED-token $SECRET`,
		`$SHAPED=a $SHAPED_TOKEN=$SECRET x`, `x '{"$SHAPED_token":"$SECRET"}'`, `x "$SHAPED-token=$SECRET&password=$SECRET"`,
		`curl "https://h/?$SHAPED-token=$SECRET"`, `mysql -p$SECRET -u$SECRET`, `curl -ume:$SECRET -xme:$SECRET`,
	} {
		for _, h := range ofServer.words("svc", commandWords([]string{"-c", filled(line)})) {
			for _, said := range []string{h.what, h.variable} {
				if strings.Contains(strings.ToLower(said), heldValue()) || strings.Contains(strings.ToLower(said), "a1a1a1") {
					t.Errorf("%s\n is said to hold %q, in %q", line, h.what, h.variable)
				}
			}
		}
	}
}
