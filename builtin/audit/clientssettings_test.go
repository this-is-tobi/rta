package audit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/pkg/findings"
)

// settingsOf is a machine whose client name has body for its settings: the person's own,
// or with project those of the directory the audit runs in.
func settingsOf(t *testing.T, name string, project bool, body string) {
	t.Helper()
	home, wd := fakeHome(t, nil), t.TempDir()
	t.Chdir(wd)
	c := clientNamed(t, name)
	at := slices.IndexFunc(c.Configs, func(f aicli.Config) bool { return f.Settings && (f.Place == aicli.InProject) == project })
	if at < 0 {
		t.Fatalf("%s has no such file", name)
	}
	writeClientFile(t, c.PathIn(machine(home), wd, c.Configs[at]), filled(body))
}

// everyPage is all that the audit says: its rows, the page of --detail and that of --fix.
func everyPage(t *testing.T) (rows [][]string, fix, all string) {
	t.Helper()
	rows = agentRowList(t)
	_, fix = fixBodies(t)
	v, err := runClients(t.Context(), req(map[string]any{"detail": true}), testCatalog)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return rows, fix, joined(rows) + fix + string(detail)
}

// saysNoValue fails where a page has a part of what filled put in a file.
func saysNoValue(t *testing.T, page string) {
	t.Helper()
	for _, part := range []string{"9a9a", "a1a1"} {
		if at := strings.Index(strings.ToLower(page), part); at >= 0 {
			t.Errorf("a part of the value is repeated: %.200s", page[max(0, at-100):])
		}
	}
}

func hook(what string) string {
	return `{"hooks": {"PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "true"}, ` + what + `]}]}}`
}

// A credential in one of the settings of a client is graded where it stands, on every page
// and with no part of it on any.
func TestACredentialInAClientsOwnSettingsIsGraded(t *testing.T) {
	const (
		readable = "a file every process you run can read"
		handed   = readable + ", and Claude Code hands that block to every command its agent runs"
		listed   = readable + ", and `ps` shows it to everyone on the machine"
	)
	for name, tc := range map[string]struct {
		client, body string
		row, says    string
		fix          []string
	}{
		"claude: a variable": {"claude", `{"env": {"GITHUB_TOKEN": "$SHAPED", "EDITOR": "vi"}}`,
			"env", "holds GITHUB_TOKEN in plain text in ~/.claude/settings.json — " + handed,
			[]string{"set GITHUB_TOKEN in the environment that launches Claude Code", "`rta kv set github-token`",
				"rta kv exec GITHUB_TOKEN=github-token -- claude", "What the agent runs still gets it", "every command the agent ran has been handed it"}},
		"claude: variables of every kind": {"claude", `{"env": {"DB_PASSWORD": "$SECRET", "DATABASE_URL": "postgres://me:$SECRET@h/db",
			"ANTHROPIC_CUSTOM_HEADERS": "X-Team: a\nX-Api-Key: $SECRET", "OTEL_EXPORTER_OTLP_HEADERS": "x-team=a,authorization=Bearer $SECRET"}}`,
			"env", "holds ANTHROPIC_CUSTOM_HEADERS, DATABASE_URL, DB_PASSWORD, OTEL_EXPORTER_OTLP_HEADERS in", []string{"DB_PASSWORD=db-password"}},
		"claude: variables by what is in them": {"claude", `{"env": {"HOOK": "$WEBHOOK", "PLAIN": "x $SHAPED", "DSN": "me:$SECRET@tcp(h:3306)/a", "MSSQL": "Server=h;User Id=sa;Password=$SECRET;", "API_KEY_V2": "$SECRET", "SVC": "{\"client_secret\": \"$SECRET\"}",
			"AZURE": "DefaultEndpointsProtocol=https;AccountName=a;AccountKey=$SECRET==;EndpointSuffix=core.windows.net", "OTEL_EXPORTER_OTLP_HEADERS": "x-honeycomb-team=$SECRET"}}`,
			"env", "holds API_KEY_V2, AZURE, DSN, HOOK, MSSQL, OTEL_EXPORTER_OTLP_HEADERS and 2 more in", nil},
		"claude: its own key": {"claude", `{"env": {"ANTHROPIC_API_KEY": "$SECRET"}}`,
			"env", "holds ANTHROPIC_API_KEY in", []string{"For ANTHROPIC_API_KEY, Claude Code can ask a command instead", "`rta kv set anthropic-api-key --expose`",
				`\"apiKeyHelper\": \"`, "kv get anthropic-api-key"}},
		"claude: the command for its key": {"claude", `{"apiKeyHelper": "echo $SECRET"}`,
			"apiKeyHelper", "has a command that holds the key it prints, in plain text in ~/.claude/settings.json — " + listed,
			[]string{`\"apiKeyHelper\": \"`, "kv get anthropic-api-key"}},
		"claude: a command that gets its key": {"claude", `{"apiKeyHelper": "curl -H 'X-Vault-Token: $SECRET' https://v/ | jq -r .key"}`,
			"apiKeyHelper", "holds the header X-Vault-Token, in", []string{"This in its place has the shell ask rta for it", "  $(", "kv get apikeyhelper-token)"}},
		"claude: a command for headers": {"claude", `{"otelHeadersHelper": "echo '{\"Authorization\": \"Bearer $SECRET\"}'"}`,
			"otelHeadersHelper", "holds Authorization in JSON, in", []string{`\"otelHeadersHelper\": \"`, "kv headers 'Authorization: Bearer {"}},
		"claude: a command for one of another name": {"claude", `{"otelHeadersHelper": "echo '{\"x-otlp-api-key\": \"$SECRET\"}'"}`,
			"otelHeadersHelper", "holds x-otlp-api-key in JSON, in", []string{"kv headers 'x-otlp-api-key: {otelheadershelper-x-otlp-api-key}'"}},
		"claude: a command that does more than print": {"claude", `{"otelHeadersHelper": "echo '{\"Authorization\": \"Bearer $SECRET\"}' | jq -c ."}`,
			"otelHeadersHelper", "holds Authorization in JSON, in", []string{"This in its place has the shell ask rta for it", "kv get otelheadershelper-token)"}},
		"claude: a status line": {"claude", `{"statusLine": {"type": "command", "command": "curl -su me:$SECRET https://h/ | tail -1"}}`,
			"statusLine", "holds the password after -su, in", []string{"kv get statusline-password)", "in double quotes and not in single ones"}},
		"claude: its files": {"claude", `{"fileSuggestion": {"type": "command", "command": "API_TOKEN=$SECRET ~/x.sh"}}`,
			"fileSuggestion", "holds API_TOKEN, in", nil},
		"claude: a cloud's sign-in": {"claude", `{"awsAuthRefresh": "x --password $SECRET", "gcpAuthRefresh": "true"}`,
			"awsAuthRefresh", "holds --password, in", nil},
		"claude: a hook": {"claude", hook(`{"type": "command", "command": "curl -H 'Authorization: Bearer $SECRET' https://h/"}`),
			"hooks", "holds the header Authorization in PreToolUse.0.hooks.1, in", []string{"`rta kv set hooks-token --expose`", "  $(", "kv get hooks-token)"}},
		"claude: a hook in words": {"claude", hook(`{"type": "command", "command": "notify", "args": ["--token", "$SECRET"]}`),
			"hooks", "holds --token in PreToolUse.0.hooks.1, in", []string{`\"kv\", \"exec\", \"HOOKS_TOKEN=hooks-token\", \"--\"`}},
		"claude: hooks": {"claude", hook(`{"type": "command", "command": "API_TOKEN=$SECRET x"}, {"type": "command", "command": "y", "args": ["--token", "$SECRET"]}`),
			"hooks", "holds API_TOKEN in PreToolUse.0.hooks.1, --token in PreToolUse.0.hooks.2, in",
			[]string{"for API_TOKEN in PreToolUse.0.hooks.1:", "kv get hooks-api-token)", "for --token in PreToolUse.0.hooks.2:", "HOOKS_TOKEN=hooks-token"}},
		"claude: what a hook sends": {"claude", hook(`{"type": "http", "url": "https://h/?token=$SECRET", "headers": {"Authorization": "Bearer $SECRET"}}`),
			"hooks", "holds PreToolUse.0.hooks.1.headers.Authorization, token in PreToolUse.0.hooks.1.url in plain text in",
			[]string{"write `Bearer $HOOKS_TOKEN` for the value", `\"allowedEnvVars\": [\"HOOKS_TOKEN\"]`, "rta kv exec HOOKS_TOKEN=hooks-token HOOKS_TOKEN_2=hooks-token-2 -- claude"}},
		"codex: a provider's key": {"codex", "[model_providers.acme]\nexperimental_bearer_token = \"$SECRET\"\n",
			"provider acme", "holds experimental_bearer_token in plain text in ~/.codex/config.toml — " + readable,
			[]string{`env_key = \"ACME_TOKEN\"`, "rta kv exec ACME_TOKEN=acme-token -- codex"}},
		"codex: a provider's headers": {"codex", "[model_providers.acme]\nhttp_headers = { \"X-Api-Key\" = \"$SECRET\", \"X-Team\" = \"a\" }\n",
			"provider acme", "holds http_headers.X-Api-Key in", []string{`env_http_headers = { \"X-Api-Key\" = \"ACME_X_API_KEY\" }`}},
		"codex: a provider's address": {"codex", "[model_providers.acme]\nbase_url = \"https://me:$SECRET@h/v1\"\nquery_params = { api-version = \"2025-04-01\", api_key = \"$SECRET\" }\n",
			"provider acme", "holds query_params.api_key, a password in base_url in", []string{"send it in a header where the provider takes it there"}},
		"codex: a provider's command": {"codex", "[model_providers.acme.auth]\ncommand = \"vault-cli\"\nargs = [\"--token\", \"$SECRET\", \"get\"]\n",
			"provider acme", "has a command that holds --token in auth, in", []string{`\"ACME_TOKEN=acme-token\", \"--\"`}},
		"codex: a provider's command that prints": {"codex", "[model_providers.acme.auth]\ncommand = \"echo\"\nargs = [\"$SECRET\"]\n",
			"provider acme", "has a command that holds the key it prints in auth, in", []string{`command = \"`, `command = \"/usr/bin/env\"`, `\"kv\", \"get\", \"acme-token\"]`}},
		"codex: what telemetry sends": {"codex", "[otel.exporter.\"otlp-http\"]\nendpoint = \"https://h/\"\nheaders = {\n  \"Authorization\" = \"Bearer $SECRET\",\n}\n",
			"otel", "holds exporter.otlp-http.headers.Authorization in", []string{"with this under `otel` in your own config.toml", `headers_helper = \"`, "kv headers 'Authorization: Bearer {otel-token}'"}},
		"codex: what telemetry sends over gRPC": {"codex", "[otel.trace_exporter.otlp-grpc]\nheaders = { \"x-honeycomb-team\" = \"$SECRET\" }\n",
			"otel", "holds trace_exporter.otlp-grpc.headers.x-honeycomb-team in", []string{"send it over OTLP/HTTP instead", "takes those of the other from the file alone.\\n\\nThen rotate"}},
		"codex: the command for its headers": {"codex", "[otel]\nheaders_helper = \"curl -u me:$SECRET https://h/\"\n",
			"otel", "has a command that holds the password after -u in headers_helper, in", nil},
		"codex: a variable": {"codex", "[shell_environment_policy]\nset = { GITHUB_TOKEN = \"$SHAPED\", CI = \"1\" }\n",
			"shell_environment_policy", "holds set.GITHUB_TOKEN in", []string{"rta kv exec GITHUB_TOKEN=github-token -- codex"}},
		"codex: its notifier": {"codex", "notify = [\"notify\", \"--token\", \"$SECRET\"]\n",
			"notify", "has a command that holds --token, in", []string{`\"kv\", \"exec\", \"NOTIFY_TOKEN=notify-token\", \"--\"`}},
		"codex: a hook": {"codex", "[[hooks.Stop]]\n[[hooks.Stop.hooks]]\ntype = \"command\"\ncommand = \"API_TOKEN=$SECRET ./x\"\n",
			"hooks", "holds API_TOKEN in Stop.0.hooks.0, in", nil},
		"gemini: what telemetry sends": {"gemini", `{"telemetry": {"otlpHeaders": {"X-Api-Key": "$SECRET"}, "otlpEndpoint": "https://me:$SECRET@h/"}}`,
			"telemetry", "holds otlpHeaders.X-Api-Key, a password in otlpEndpoint in plain text in ~/.gemini/settings.json — " + readable,
			[]string{"for otlpHeaders.X-Api-Key, reference it from the file as `${TELEMETRY_X_API_KEY}`", "rta kv exec TELEMETRY_X_API_KEY=telemetry-x-api-key TELEMETRY_TOKEN=telemetry-token -- gemini"}},
		"gemini: its commands": {"gemini", `{"tools": {"discoveryCommand": "x --token $SECRET", "callCommand": "API_KEY=$SECRET y"}, "mcp": {"serverCommand": "z"}}`,
			"tools", "holds --token in discoveryCommand, API_KEY in callCommand, in", nil},
		"gemini: the command of a server": {"gemini", `{"mcp": {"serverCommand": "x --token $SECRET"}}`,
			"mcp", "holds --token in serverCommand, in", nil},
	} {
		t.Run(name, func(t *testing.T) {
			for _, project := range []bool{false, true} {
				settingsOf(t, tc.client, project, tc.body)
				rows, fix, all := everyPage(t)
				saysNoValue(t, all)
				says := tc.says
				if project {
					// The words after it are those of the settings a client takes from there.
					says, _, _ = strings.Cut(strings.Replace(says, "~/", "", 1), " in plain text in ")
				}
				of := rowsNamed(rows, tc.row)
				if len(of) != 1 || !has(of, findings.Fail, says) {
					t.Errorf("project %v: want one row for %q, and it has %q of\n%s", project, says, of, joined(rows))
				}
				for _, part := range append(tc.fix, "en rotate the value that sat in the file") {
					if !strings.Contains(fix, part) {
						t.Errorf("project %v: no %q in the edit: %s", project, part, fix)
					}
				}
			}
		})
	}
}

// What takes the place of a value has to do all that the value did: a header is sent with the
// word that was before it, and a command that printed three prints three.
func TestAnEditKeepsWhatWasAroundTheValue(t *testing.T) {
	for name, tc := range map[string]struct {
		client, body string
		has, hasNot  []string
	}{
		"a hook's scheme": {"claude", hook(`{"type": "http", "url": "https://h/", "headers": {"Authorization": "Basic $SECRET", "X-Api-Key": "$SECRET"}}`),
			[]string{"write `Basic $HOOKS_TOKEN` for the value", "write `$HOOKS_X_API_KEY` for the value"}, nil},
		"gemini's scheme": {"gemini", `{"telemetry": {"otlpHeaders": {"Authorization": "Basic $SECRET"}}}`, []string{"from the file as `Basic ${TELEMETRY_TOKEN}`"}, nil},
		"a provider's bearer token": {"codex", "[model_providers.a]\nhttp_headers = { Authorization = \"Bearer $SECRET\" }\n",
			[]string{`env_key = \"A_TOKEN\"`}, []string{"env_http_headers"}},
		"a provider's other scheme": {"codex", "[model_providers.a]\nhttp_headers = { Authorization = \"Basic $SECRET\" }\n",
			[]string{`env_http_headers = { \"Authorization\" = \"A_TOKEN\" }`, "with the word `Basic` before it"}, []string{"env_key"}},
		"a provider's header with no scheme": {"codex", "[model_providers.a]\nhttp_headers = { authorization = \"$SECRET\" }\n",
			[]string{`env_http_headers = { \"authorization\" = \"A_TOKEN\" }`}, []string{"env_key", "before it"}},
		"every header a command prints": {"claude", `{"otelHeadersHelper": "echo '{\"Authorization\": \"Basic $SECRET\", \"X-Gw\": \"$SHAPED\", \"X-Org\": \"acme 1\"}'"}`,
			[]string{"kv headers 'Authorization: Basic {otelheadershelper-token}' 'X-Gw: {otelheadershelper-x-gw}' 'X-Org: acme 1'",
				"`rta kv set otelheadershelper-token --expose` and `rta kv set otelheadershelper-x-gw --expose` ask for it"}, []string{"$(", "otelheadershelper-token-2"}},
		"a header that the shell fills in": {"claude", `{"otelHeadersHelper": "echo '{\"Authorization\": \"Bearer $SECRET\", \"X-Host\": \"'$(hostname)'\"}'"}`,
			[]string{"  $(", "kv get otelheadershelper-token)"}, []string{"kv headers"}},
		"a header no server takes": {"claude", `{"otelHeadersHelper": "echo '{\"Authorization\": \"Bearer $SECRET\", \"X Org\": \"a\"}'"}`, []string{"  $("}, []string{"kv headers"}},
		"a header in braces":       {"claude", `{"otelHeadersHelper": "echo '{\"Authorization\": \"Bearer $SECRET\", \"X-Org\": \"{a}\"}'"}`, []string{"  $("}, []string{"kv headers"}},
		// It looks like one, and is not for a page to show.
		"a header nobody knows":             {"claude", `{"otelHeadersHelper": "echo '{\"Authorization\": \"Bearer $SECRET\", \"X-Org\": \"$SECRET\"}'"}`, []string{"  $("}, []string{"kv headers"}},
		"two names for a header":            {"claude", `{"otelHeadersHelper": "echo '{\"X-Api-Key\": \"$SECRET\", \"x-api-key\": \"$SECRET\"}'"}`, []string{"  $("}, []string{"kv headers"}},
		"a key that goes through a program": {"claude", `{"apiKeyHelper": "echo $SECRET | base64 -d"}`, []string{"  $(", "kv get apikeyhelper-token)"}, []string{`\"apiKeyHelper\": \"`}},
		"a key that a shell prints in time": {"claude", `{"apiKeyHelper": "timeout 5 sh -c 'echo $SECRET'"}`, []string{`\"apiKeyHelper\": \"`, "kv get anthropic-api-key"}, []string{"  $("}},
		"a key that a shell prints":         {"claude", `{"apiKeyHelper": "sh -c 'echo $SECRET'"}`, []string{`\"apiKeyHelper\": \"`, "kv get anthropic-api-key"}, []string{"  $("}},
		"a key with a dot":                  {"claude", `{"apiKeyHelper": "/bin/echo -n \"ab.$SECRET\""}`, []string{`\"apiKeyHelper\": \"`}, nil},
		"two exporters with one key": {"codex", "[otel.exporter.otlp-http]\nheaders = { x-api-key = \"$SECRET\" }\n[otel.trace_exporter.otlp-http]\nheaders = { X-Api-Key = \"$SECRET\" }\n",
			[]string{"kv headers 'x-api-key: {otel-x-api-key}'", "There is one such command, for every exporter over OTLP/HTTP. Then rotate"}, []string{"otel-x-api-key-2", "more than one value", "the command that is there now"}},
		"an exporter beside a command": {"codex", "[otel]\nheaders_helper = \"x\"\n[otel.exporter.otlp-http]\nheaders = { x-api-key = \"$SECRET\" }\n",
			[]string{"It takes the place of the command that is there now: the headers that one prints have to be in it as well"}, nil},
		"two exporters with two": {"codex", "[otel.exporter.otlp-http]\nheaders = { x-api-key = \"$SECRET\", x-team = \"a\" }\n[otel.trace_exporter.otlp-http]\nheaders = { x-api-key = \"$SHAPED\" }\n",
			[]string{"kv headers 'x-api-key: {otel-x-api-key}'", "The file has more than one value for x-api-key, and there can be one"}, []string{"otel-x-api-key-2"}},
		"two programs of a provider": {"codex", "[model_providers.a.auth]\ncommand = \"echo\"\nargs = [\"$SECRET\"]\n[model_providers.a.gateway_oauth.credential_export]\ncommand = \"x\"\nargs = [\"--token\", \"$SECRET\"]\n",
			[]string{`\"kv\", \"get\", \"a-token\"]`, `\"A_TOKEN=a-token-2\", \"--\"`}, nil},
		"the one string of a program": {"codex", "[model_providers.a.auth]\ncommand = \"x --token $SECRET\"\n", []string{`\"A_TOKEN=a-token\", \"--\"`}, []string{"$("}},
		"a line in a list of words":   {"codex", "notify = [\"sh\", \"-c\", \"x --token $SECRET\"]\n", []string{"  $(", "kv get notify-token)"}, []string{`\"exec\"`}},
		"variables for all that Codex starts": {"codex", "[shell_environment_policy]\ninherit = \"all\"\nset = { API_TOKEN = \"$SECRET\" }\n",
			[]string{"rta kv exec API_TOKEN=api-token -- codex"}, []string{"a part of its own environment"}},
		"variables where little is inherited": {"codex", "[shell_environment_policy]\ninherit = \"core\"\nset = { API_TOKEN = \"$SECRET\", DB_PASSWORD = \"$SECRET\" }\n",
			[]string{"By the rest of `shell_environment_policy`, Codex hands what its agent runs a part of its own environment", "kv get api-token\\n", "kv get db-password\\n", "every command the agent ran has been handed it"},
			[]string{"kv exec", "What the agent runs still gets it"}},
		"variables where some are left out":          {"codex", "[shell_environment_policy]\nexclude = [\"*TOKEN*\"]\nset = { API_TOKEN = \"$SECRET\" }\n", []string{"a part of its own environment"}, []string{"kv exec"}},
		"variables without those named for a secret": {"codex", "[shell_environment_policy]\nignore_default_excludes = false\nset = { API_TOKEN = \"$SECRET\" }\n", []string{"a part of its own environment"}, []string{"kv exec"}},
		"a rule with an argument": {"claude", rules("Bash(kubectl create secret generic a --from-literal=password=$SECRET)", "Bash(terraform plan -var db_password=$SECRET)"),
			[]string{"a script of yours can ask rta for it"}, []string{"kv exec", "password=password", "without the value"}},
		"a rule with a variable": {"claude", rules("Bash(PGPASSWORD=$SECRET psql *)"), []string{"rta kv exec PGPASSWORD=pgpassword -- claude"}, []string{"a script of yours"}},
	} {
		t.Run(name, func(t *testing.T) {
			settingsOf(t, tc.client, false, tc.body)
			_, fix, all := everyPage(t)
			saysNoValue(t, all)
			for _, part := range tc.has {
				if !strings.Contains(fix, part) {
					t.Errorf("no %q in the edit: %s", part, fix)
				}
			}
			for _, part := range tc.hasNot {
				if strings.Contains(fix, part) {
					t.Errorf("%q is in the edit: %s", part, fix)
				}
			}
		})
	}
}

// rules are settings that allow each of them.
func rules(of ...string) string {
	quoted, err := json.Marshal(map[string]any{"permissions": map[string]any{"allow": of}})
	if err != nil {
		panic(err)
	}
	return string(quoted)
}

// A machine that keeps rta's files where they always are has no more in its file than rta.
func TestAProgramIsRtaItselfWhereNothingIsMoved(t *testing.T) {
	for _, name := range []string{"RTA_DATA_DIR", "RTA_CONFIG"} {
		t.Setenv(name, "")
	}
	if got := asProgram("kv", "get", "a"); len(got) != 4 || got[0] != rtaPath() {
		t.Errorf("it is %q", got)
	}
	t.Setenv("RTA_DATA_DIR", "/data of/rta")
	if got := asProgram("kv", "get", "a"); !slices.Equal(got, []string{"/usr/bin/env", "RTA_DATA_DIR=/data of/rta", rtaPath(), "kv", "get", "a"}) {
		t.Errorf("it is %q", got)
	}
}

// What only names a credential, stands in for one or is none is not graded.
func TestWhatIsNoCredentialInAClientsOwnSettingsHasNoRow(t *testing.T) {
	for name, tc := range map[string]struct{ client, body string }{
		"claude: variables": {"claude", `{"env": {"GITHUB_TOKEN": "${GITHUB_TOKEN}", "MAX_THINKING_TOKENS": "4096", "API_KEY": "", "ANTHROPIC_AUTH_TOKEN": "ollama",
			"OPENAI_API_KEY": "sk-no-key-required", "NPM_TOKEN": "op://Private/npm/token", "AWS_PROFILE": "dev", "CLAUDE_CODE_API_KEY_HELPER_TTL_MS": "3600000",
			"AUTH_DOMAIN": "a1.example.com", "AUTH_REGION": "eu-west-1", "AUTH_STRATEGY": "oidc-v2", "TOKEN_ISSUER": "https://a.b", "PASSWORD_MIN_LENGTH": "12", "SECRET_NAMESPACE": "prod-1",
			"PASSWORD_POLICY": "strong12", "NEXT_PUBLIC_API_KEY": "$SECRET", "VITE_TOKEN": "$SECRET", "API_KEY_NAME": "GITHUB_TOKEN_V2", "TOKEN": "GITHUB_TOKEN_V2",
			"GOOGLE_APPLICATION_CREDENTIALS": "~/key.json", "PGPASSWORD": "postgres", "JWT_SECRET": "test-secret-123", "REDIS_URL": "redis://default:redis@localhost", "DATABASE_URL": "postgres://$USER:$PASS@h/db", "OTEL_EXPORTER_OTLP_HEADERS": "x-team=a,authorization=Bearer ${T}"}}`},
		"claude: commands": {"claude", `{"apiKeyHelper": "~/bin/key.sh", "awsAuthRefresh": "aws sso login --profile a1", "statusLine": {"type": "command", "command": "~/.claude/line.sh"},
			"otelHeadersHelper": "rta kv headers 'Authorization: Bearer {otel-token-1}'", "fileSuggestion": {"type": "command", "command": "TOKEN=$(rta kv get x1) ./y"}}`},
		"claude: words it prints":    {"claude", `{"apiKeyHelper": "echo 'run the login 1 time first'"}`},
		"claude: a word for its key": {"claude", `{"apiKeyHelper": "echo your-api-key-1234567890"}`},
		"claude: the next command":   {"claude", `{"apiKeyHelper": "echo wait >&2; x a1b2c3d4e5f6a7b8c9d0"}`},
		"claude: the key it prints":  {"claude", `{"apiKeyHelper": "echo \"$ANTHROPIC_API_KEY\""}`},
		"claude: hooks": {"claude", hook(`{"type": "http", "url": "https://h/hook", "headers": {"Authorization": "Bearer $MY_TOKEN", "X-Api-Key": "${MY_KEY}"}, "allowedEnvVars": ["MY_TOKEN"]},
			{"type": "command", "command": "jq -r .tool_input.command >> ~/log1"}, {"type": "prompt", "prompt": "is there a token: $SECRET"}`)},
		"claude: what it keeps for itself": {"claude", `{"primaryApiKey": "$SECRET", "oauthAccount": {"token": "$SECRET"}, "customApiKeyResponses": {"approved": ["$SECRET"]}}`},
		"claude: other shapes":             {"claude", `{"env": ["$SECRET"], "apiKeyHelper": {"x": 1}, "hooks": "x", "permissions": {"allow": "x"}, "statusLine": 4}`},
		"codex": {"codex", "notify = [\"python3\", \"/x/notify1.py\"]\n[model_providers.acme]\nbase_url = \"https://h/v1\"\nenv_key = \"ACME_TOKEN\"\nexperimental_bearer_token = \"${ACME}\"\n" +
			"http_headers = { \"X-Title\" = \"$SECRET\", \"X-Api-Key\" = \"${ACME}\" }\nenv_http_headers = { \"X-Api-Key\" = \"ACME_TOKEN\" }\nquery_params = { api-version = \"2025-04-01-preview\" }\n" +
			"[model_providers.acme.auth]\ncommand = \"/usr/local/bin/key\"\nargs = [\"--audience\", \"acme1\"]\n[shell_environment_policy]\ninherit = \"core\"\nset = { TOKENIZER = \"$SECRET\", API_KEY = \"$KEY\" }\n"},
		"gemini": {"gemini", `{"telemetry": {"otlpHeaders": {"Authorization": "Bearer ${T:-}", "X-Api-Key": "$T"}, "otlpEndpoint": "https://h:4317"}, "tools": {"discoveryCommand": "./list --key 2"}}`},
	} {
		t.Run(name, func(t *testing.T) {
			settingsOf(t, tc.client, false, tc.body)
			for _, row := range agentRowList(t) {
				if row[1] == findings.Fail {
					t.Errorf("it has %v", row)
				}
			}
		})
	}
}

// A command approved for good is written down with what was in it, and such rules are as
// many as a person has approved: one row says how many and where the first of them are.
func TestTheRulesThatHoldACredentialAreCounted(t *testing.T) {
	rule := func(s string) string {
		quoted, err := json.Marshal(filled(s))
		if err != nil {
			t.Fatal(err)
		}
		return string(quoted)
	}
	settingsOf(t, "claude", true, `{"permissions": {"allow": ["Bash(git status)", `+rule(`Bash(PGPASSWORD=$SECRET psql -h db *)`)+`, `+
		rule(`Bash(curl -H "Authorization: Bearer $SECRET" *)`)+`], "ask": [`+rule(`WebFetch(https://h/?api_key=$SECRET)`)+`], "deny": [`+rule(`Bash(mysql -uroot -p$SECRET:*)`)+`]}}`)
	rows, fix, all := everyPage(t)
	saysNoValue(t, all)
	of := rowsNamed(rows, "permission rules")
	if len(of) != 1 || !has(of, findings.Fail, "4 rules hold a credential in plain text in ", "settings.json (PGPASSWORD in permissions.allow, entry 2; "+
		"the header Authorization in permissions.allow, entry 3; api_key in a URL in permissions.ask, entry 1; the password after -p in permissions.deny, entry 1) — a file every process") {
		t.Errorf("the rows are\n%s", joined(rows))
	}
	for _, part := range []string{"permission rules — take 4 rules out of", "allow its command without the value", "don't ask again", "rta kv exec PGPASSWORD=pgpassword -- claude", "Then rotate the value"} {
		if !strings.Contains(fix, part) {
			t.Errorf("no %q in the edit: %s", part, fix)
		}
	}
	var many []string
	for range 40 {
		many = append(many, rule(`Bash(PGPASSWORD=$SECRET psql *)`))
	}
	settingsOf(t, "claude", false, `{"permissions": {"allow": [`+strings.Join(many, ", ")+`]}}`)
	rows, fix, _ = everyPage(t)
	if !has(rows, findings.Fail, "permission rules", "40 rules hold", "entry 6 and 34 more)") || !strings.Contains(fix, "take 40 rules out of") {
		t.Errorf("the rows are\n%s\nand the edit %s", joined(rows), fix)
	}
}

// A rule that is shown for what it opens is shown without what was typed in it.
func TestARuleThatOpensTheShellIsShownWithoutItsValue(t *testing.T) {
	settingsOf(t, "claude", false, `{"permissions": {"allow": ["Bash(env --api-key=$SECRET *)"]}}`)
	rows, _, all := everyPage(t)
	if !has(rows, findings.Fail, "shell", "`Bash(env --api-key=") || !has(rows, findings.Fail, "permission rules", "1 rule holds a credential", "(--api-key in permissions.allow, entry 1)") {
		t.Errorf("the rows are\n%s", joined(rows))
	}
	saysNoValue(t, all)
	for rule, shown := range map[string]string{
		"Bash(env DB_PIN=$SECRET python3 *)": "`Bash(env DB_PIN=*** python3 *)`", "Bash(xargs -I$SECRET *)": "`Bash(xargs *** *)`",
		"Bash(/usr/local/bin/python3 -c *)": "`Bash(/usr/local/bin/python3 -c *)`",
	} {
		settingsOf(t, "claude", false, `{"permissions": {"allow": ["`+rule+`"]}}`)
		rows, _, all := everyPage(t)
		if !has(rows, findings.Fail, "shell", shown) {
			t.Errorf("%s is not shown as %s:\n%s", rule, shown, joined(rows))
		}
		saysNoValue(t, all)
	}
}

// The edits say in which file a setting goes, and that is the first of a person's own.
func TestAnEditForAProjectsOtherFileNamesYourOwn(t *testing.T) {
	home, wd := fakeHome(t, nil), t.TempDir()
	t.Chdir(wd)
	writeClientFile(t, filepath.Join(wd, ".claude", "settings.local.json"), filled(`{"env": {"ANTHROPIC_API_KEY": "$SECRET"}}`))
	if _, fix, _ := everyPage(t); !strings.Contains(fix, "with this in your own settings.json rta prints it") {
		t.Errorf("under %s the edit is %s", home, fix)
	}
}

// A setting that a client passes over in a project's file does nothing there, and is in a
// file that goes to everybody who has the project.
func TestASettingTheClientDoesNotTakeFromAProjectIsSaidToBe(t *testing.T) {
	const body = "notify = [\"x\", \"--token\", \"$SECRET\"]\n[model_providers.acme]\nexperimental_bearer_token = \"$SECRET\"\n[shell_environment_policy]\nset = { API_TOKEN = \"$SECRET\" }\n"
	settingsOf(t, "codex", true, body)
	rows, fix, _ := everyPage(t)
	for _, name := range []string{"notify", "provider acme"} {
		of := rowsNamed(rows, name)
		if !has(of, findings.Fail, "and that goes where the project goes: Codex takes this setting only from your own file") || has(of, findings.Fail, "`ps`") {
			t.Errorf("%s has %v", name, of)
		}
	}
	if of := rowsNamed(rows, "shell_environment_policy"); !has(of, findings.Fail, "hands that block to every command") {
		t.Errorf("it has %v", of)
	}
	if n := strings.Count(fix, "Codex takes this setting from your own config.toml and not from a project's"); n != 2 {
		t.Errorf("%d of the edits say whose file it goes in: %s", n, fix)
	}
	settingsOf(t, "codex", false, body)
	if rows, fix, _ := everyPage(t); strings.Contains(joined(rows)+fix, "project") {
		t.Errorf("a person's own file is said to be a project's:\n%s%s", joined(rows), fix)
	}
}

// Two values that the edits put in the store are not to be kept under one name there.
func TestTheEditsForTwoSettingsNameTwoEntries(t *testing.T) {
	settingsOf(t, "claude", false, hook(`{"type": "command", "command": "x --token $SECRET"}, {"type": "http", "url": "https://h/", "headers": {"Authorization": "Bearer $SECRET"}}`))
	_, fix, _ := everyPage(t)
	for _, part := range []string{"`rta kv set hooks-token --expose`", "kv get hooks-token)", "`rta kv set hooks-token-2`", "HOOKS_TOKEN=hooks-token-2 -- claude"} {
		if !strings.Contains(fix, part) {
			t.Errorf("no %q in the edits: %s", part, fix)
		}
	}
}

// A reference in another client's form is the text it is, and this is said where the client
// documents the forms it reads.
func TestAReferenceThatIsNotExpandedInASettingIsSaid(t *testing.T) {
	settingsOf(t, "gemini", false, `{"telemetry": {"otlpHeaders": {"X-Api-Key": "${env:MY_KEY}"}}}`)
	rows, fix, _ := everyPage(t)
	if !has(rows, findings.Fail, "telemetry", "names otlpHeaders.X-Api-Key by a reference Gemini CLI does not expand") || !strings.Contains(fix, "reference it from the file as `${MY_KEY}`") {
		t.Errorf("the rows are\n%s\nand the edit %s", joined(rows), fix)
	}
	settingsOf(t, "claude", false, `{"env": {"API_KEY": "${env:MY_KEY}"}}`)
	if rows := agentRowList(t); len(rowsNamed(rows, "env")) > 0 {
		t.Errorf("something is said of a reference nobody has read about:\n%s", joined(rows))
	}
}

// A command that a client keeps as an object looks like a server to a walk by shape. It is
// one thing, and has one row.
func TestACommandOfAClientsOwnIsNoServerAsWell(t *testing.T) {
	settingsOf(t, "claude", false, `{"statusLine": {"type": "command", "command": "x --token $SECRET"}}`)
	if rows := agentRowList(t); len(rowsNamed(rows, "statusLine")) != 1 {
		t.Errorf("the rows are\n%s", joined(rows))
	}
	// And a server that has its name still has its own.
	settingsOf(t, "claude", false, `{"mcpServers": {"statusLine": {"command": "x", "args": ["--token", "$SECRET"]}}}`)
	if rows := agentRowList(t); !has(rows, findings.Fail, "statusLine", "launched with --token in its arguments") {
		t.Errorf("the rows are\n%s", joined(rows))
	}
}

// Another file of the client's has none of its settings, whatever it looks like.
func TestSettingsAreReadInTheFilesThatHaveThem(t *testing.T) {
	home := fakeHome(t, nil)
	t.Chdir(t.TempDir())
	writeClientFile(t, filepath.Join(home, ".claude.json"), filled(`{"env": {"API_TOKEN": "$SECRET"}, "apiKeyHelper": "echo $SECRET"}`))
	for _, row := range agentRowList(t) {
		if row[1] == findings.Fail {
			t.Errorf("it has %v", row)
		}
	}
}

// A project's file is somebody else's. What it names is shown as text, and as much of it as
// a person can read.
func TestWhatAProjectsSettingsNameIsDrawnPlainly(t *testing.T) {
	turned := escaped("202e")
	entries := make([]string, 0, 3000)
	for i := range 3000 {
		entries = append(entries, fmt.Sprintf(`"%s%s_%d_TOKEN": "$SECRET"`, turned, strings.Repeat("A", 300), i))
	}
	settingsOf(t, "claude", true, `{"env": {`+strings.Join(entries, ", ")+`}, "hooks": {"`+turned+`x": [{"hooks": [{"type": "http", "headers": {"X`+turned+`-Token": "$SECRET"}}]}]}}`)
	rows, fix, all := everyPage(t)
	if strings.ContainsRune(all, 0x202e) {
		t.Errorf("a name turns the line around")
	}
	if !has(rows, findings.Fail, "env", " and 2994 more in plain text") {
		t.Errorf("the rows are %.2000s", joined(rows))
	}
	if len(fix) > 20000 {
		t.Errorf("the edits have %d bytes", len(fix))
	}
	saysNoValue(t, all)
}

// Somebody who takes a line of settings for a list of values has one where a name goes.
func TestAValueWrittenForANameIsNotShown(t *testing.T) {
	for client, body := range map[string]string{
		"claude": `{"env": {"$SHAPED": "$SHAPED"}, "hooks": {"$SHAPED": [{"hooks": [{"type": "http", "headers": {"$SHAPED": "$SHAPED"}}]}]}}`,
		"codex": "[model_providers.$SHAPED]\nexperimental_bearer_token = \"$SECRET\"\nhttp_headers = { \"$SHAPED\" = \"$SHAPED\" }\nquery_params = { $SHAPED = \"$SHAPED\" }\n" +
			"[otel.exporter.otlp-http.headers]\n$SHAPED = \"$SHAPED\"\n[shell_environment_policy.set]\n$SHAPED = \"$SHAPED\"\n",
		"gemini": `{"telemetry": {"otlpHeaders": {"$SHAPED": "$SHAPED"}}}`,
	} {
		settingsOf(t, client, false, body)
		rows, _, all := everyPage(t)
		if !has(rows, findings.Fail, "holds ", "in plain text in") {
			t.Errorf("%s: the rows are\n%s", client, joined(rows))
		}
		saysNoValue(t, all)
	}
}

// The edits name files under the home, and rta by where it is. Neither is one of the
// machine that runs the tests.
func TestTheEditForACommandNamesRtaByItsPath(t *testing.T) {
	settingsOf(t, "claude", false, `{"apiKeyHelper": "echo $SECRET"}`)
	t.Setenv("RTA_DATA_DIR", "/data of/rta")
	_, fix, _ := everyPage(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fix, "RTA_DATA_DIR='/data of/rta' ") || !strings.Contains(fix, filepath.Base(self)+" kv get anthropic-api-key") {
		t.Errorf("the edit is %s", fix)
	}
}
