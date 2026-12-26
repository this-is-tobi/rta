package hook

import (
	"strings"
	"testing"
)

// What a command has written in it that looks like a credential, and says that it is none.
func TestWhatSaysThatItIsNoSecretMarksNone(t *testing.T) {
	const db = "psql postgres://app:"
	holdTouched(t, map[string]string{
		// The password of a database that was made up for a test, on this machine.
		db + "made-up-test@127.0.0.1:5432/x":                 "none",
		db + "made-up-test@localhost/x":                      "none",
		db + "app@localhost:5432/x":                          "none",
		db + "password@[::1]:5432/x":                         "none",
		db + "local_dev@host.docker.internal/x":              "none",
		"export URL=postgres://app:test@127.0.0.1:${PORT}/x": "none",
		"export URL='mysql://root:root@127.0.0.1'":           "none",
		// The same on another machine, and one on this one that may be what a tunnel leads to.
		db + "made-up-test@db.example/x":                  "secret",
		db + "made-up-test@db:5432/x":                     "secret",
		db + "made-up-test@127.0.0.1.example/x":           "secret",
		db + "hunter@127.0.0.1:5432/x":                    "secret",
		db + "Xk29fjQ@127.0.0.1:5432/x":                   "secret",
		db + "test-9f8a7c6b@127.0.0.1:5432/x":             "secret",
		db + "contest@127.0.0.1:5432/x":                   "secret",
		"psql postgres://app:test@127.0.0.1:x@db.example": "secret",
		db + "test@127.0.0.1/x?sslpassword=hunter":        "secret",
		db + "test@127.0.0.1/x; " + db + "hunter@db/x":    "secret",
		"psql postgres://127.0.0.1/x?password=hunter":     "secret",
		// A name with a word for a credential in it that is never the name of one.
		"echo 'dev ALL=(ALL) NOPASSWD:ALL' | tee x":                "none",
		"printf 'permissions:\\n  id-token: write\\n'":             "none",
		"echo 'id-token: none'":                                    "none",
		"echo '  persist-credentials: false'":                      "none",
		"echo 'apiKeyEnv: MODEL_KEY'":                              "none",
		"echo 'api_key_env = \"MODEL_KEY\"'":                       "none",
		"python3 -c 'x(apiKeyEnv=\"GROQ_API_KEY\")'":               "none",
		"echo 'contextTokens: opts.max'":                           "none",
		"node -e 'a(\"maxTokens: many, or few\")'":                 "none",
		"echo 'MAX_OUTPUT_TOKENS=a'":                               "none",
		"echo '{\"contextTokens\": \"many\"}'":                     "none",
		"echo '{\"apiKeyEnv\": \"MODEL_KEY\"}'":                    "none",
		"echo 'apiKeyEnv: \"MODEL_KEY\"'":                          "none",
		"echo 'contextTokens : many'":                              "none",
		"echo 'token: hunter, contextTokens: a'":                   "secret",
		"echo 'contextToken: hunter'":                              "secret",
		"echo 'max_password: hunter'":                              "secret",
		"echo 'API_KEY_ENV=@hunter'":                               "secret",
		"echo 'NOPASSWD: ghp_" + strings36 + "'":                   "secret",
		"echo 'maxTokens: 9, password: hunter'":                    "secret",
		"echo 'contextTokens: a, token: hunter'":                   "secret",
		"echo 'maxTokens: sk-" + strings.Repeat("abcdef", 4) + "'": "secret",
		"echo 'id-token: hunter'":                                  "secret",
		"echo 'id-token: writer1'":                                 "secret",
		"echo 'persist-credentials: hunter'":                       "secret",
		"echo 'apiKeyEnv: hunter'":                                 "secret",
		"echo 'apiKeyEnv: MODEL_KEYa1'":                            "secret",
		"echo 'apiKey: MODEL_KEY'":                                 "secret",
		"echo 'apiTokens: hunter'":                                 "secret",
		"echo 'tokens: hunter'":                                    "secret",
		"echo 'ROOTPASSWD: hunter'":                                "secret",
		// The words that a search looks for.
		"grep -rn 'Key: \"kv.set\"' src":                   "none",
		"grep -n secrets: x.yaml":                          "none",
		"rg -n -e 'password: .+ #' src":                    "none",
		"git grep -n -E 'apiKey: (a|b)' main":              "none",
		"grep -rn 'maxTokens: 1500' src":                   "none",
		"grep --regexp='token: abc' -r src":                "none",
		"grep -r 'password=S3cr3tPr0d' .":                  "secret",
		"grep -r 'postgres://app:hunter@db/x' .":           "secret",
		"grep -r ghp_" + strings36 + " .":                  "secret",
		"grep -r sk-" + strings.Repeat("abcdef", 4) + " .": "secret",
		"grep -n 'secret: base64' x":                       "none",
		"grep -n x f 'password: hunter'":                   "secret",
		"PASSWORD=hunter grep -n x f":                      "secret",
		"echo 'password: hunter'":                          "secret",
		"git commit -m 'password: hunter'":                 "secret",
		"jq -n '{\"password\": \"hunter\"}'":               "secret",
		"sed -n '/password: hunter/p' x":                   "none",
		"grep -n -f 'password: hunter' x":                  "secret",
		"grep -n x f | mysql -phunter":                     "secret",
		"cat versions.env":                                 "none",
		"cat deploy/prod.env":                              "secret",
	})
}

// strings36 is as long as the part of a token behind its prefix, and none that anybody has.
const strings36 = "abcdefghijklmnopqrstuvwxyz0123456789"
