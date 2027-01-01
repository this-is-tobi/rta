package credname

import "testing"

// A variable is named for a credential as a header is, but for the names
// that say where one is kept, or who someone is: SSH_AUTH_SOCK is a socket,
// GIT_AUTHOR_NAME a person.
func TestAVariableIsNamedForACredential(t *testing.T) {
	for name, want := range map[string]bool{
		"GITHUB_TOKEN": true, "AWS_SECRET_ACCESS_KEY": true, "AWS_ACCESS_KEY_ID": true, "API_KEY": true,
		"VAULT_TOKEN": true, "REGISTRY_PASSWORD": true, "DOCKER_AUTH_CONFIG": true, "SESSION_COOKIE": true,
		"GOOGLE_APPLICATION_CREDENTIALS": true, "aws_secret_access_key": true,
		"PATH": false, "HOME": false, "SSH_AUTH_SOCK": false, "GIT_AUTHOR_NAME": false, "GIT_AUTHOR_EMAIL": false,
		"AWS_SHARED_CREDENTIALS_FILE": false, "KEYCHAIN_PATH": false, "TOKEN_URL": false, "VAULT_ADDR": false,
		"author": false, "CO_AUTHORS": false, "AUTHOR_TOKEN": true, "AUTHORIZATION": true, "PROXY_AUTHORIZATION": true,
		"RTA_KV_PASSPHRASE": true, "DB_PASS": true, "DB_PW": true, "MYSQL_PWD": true, "SSHPASS": true, "PWD": false, "OLDPWD": false,
		"BYPASS": false, "PASSPHRASE_FILE": false, "KEYFILE": false, "AUTH_PROFILE": false, "DB_PASS_FILE": false,
		"AUTH_MODE": false, "TOKEN_TYPE": false, "PASSWORD_STDIN": false, "TOKEN_LIMIT": false,
		"SESSION_TIMEOUT": false, "TOKEN_TTL": false, "GNUPG_SOCKET": false, "SECRETS_DIR": false, "": false,
		"API_KEY_HELPER_TTL_MS": false, "OAUTH_SCOPES": false, "CREDENTIAL_HOSTS": false, "OAUTH_CLIENT_ID": false, "OAUTH_CLIENT_SECRET": true,
		"TOKENIZER": false, "TOKENIZERS_PARALLELISM": false, "TOKENIZER_TOKEN": true,
		"KEYCLOAK_VERSION": false, "KEYCLOAK_ADMIN_PASSWORD": true, "KEYCLOAK_API_KEY": true, "KEYBOARD": false, "KEYSTONE_URL": false,
	} {
		if got := Env(name); got != want {
			t.Errorf("Env(%q) = %v, want %v", name, got, want)
		}
	}
}

// A header is a credential by what it is called, whatever separators its name
// is spelled with: the ones an API takes its key in as well as Authorization.
func TestAHeaderIsACredentialByWhatItIsCalled(t *testing.T) {
	for name, want := range map[string]bool{
		"Authorization": true, "Proxy-Authorization": true, "Cookie": true, "PRIVATE-TOKEN": true, "X-Honeycomb-Team": true,
		"X-Api-Key": true, "x_api_key": true, "XApiKey": true, "X-Vault-Token": true, "X-Amz-Signature": true,
		"Accept": false, "Content-Type": false, "X-Request-Id": false, "User-Agent": false, "": false,
		// Words that begin as a key or an authorization does and are another thing. One
		// that is only made of the same letters across two others is a key still.
		"Author": false, "Co-Authors": false, "keywords": false, "keyboard": false, "keycloak": false, "KeyError": false,
		"X-Author-Token": true, "Authorisation": true, "X-Keycloak-Session": true, "keyboard-key": true,
		"commonKey": true, "apiKeyMap": true, "api_key_map": true, "MONKEY": true,
	} {
		if got := Header(name); got != want {
			t.Errorf("Header(%q) = %v, want %v", name, got, want)
		}
	}
}

// A field is one by a narrower list, and an option of a command line by that list
// without the names that say something about a credential and hold none.
func TestAnOptionHoldsACredentialByItsName(t *testing.T) {
	for name, want := range map[string]struct{ field, option bool }{
		"token":          {true, true},
		"os-auth-token":  {true, true},
		"pass":           {true, true},
		"db_password":    {true, true},
		"client-secret":  {true, true},
		"password-file":  {true, false},
		"authfile":       {true, false},
		"creds":          {true, true},
		"src-creds":      {true, true},
		"password-stdin": {true, false},
		"os-auth-url":    {true, false},
		"token-ttl":      {true, false},
		"secret-name":    {true, false},
		"auth-type":      {true, false},
		"tokenUrl":       {true, true},
		"author":         {false, false},
		"tokenizer":      {false, false},
		"key":            {false, false},
	} {
		if got := Field(name); got != want.field {
			t.Errorf("Field(%q) = %v, want %v", name, got, want.field)
		}
		if got := Option(name); got != want.option {
			t.Errorf("Option(%q) = %v, want %v", name, got, want.option)
		}
	}
}

// A query parameter is one as a header is, and `sig` is one on its own.
func TestAQueryParameterIsACredentialAsAHeaderIs(t *testing.T) {
	for name, want := range map[string]bool{
		"api_key": true, "access_token": true, "sig": true, "SIG": true,
		"signature": true, "page": false, "sort": false, "design": false,
		"pwd": true, "pass": true, "jwt": true, "pat": true, "pw": true, "path": false, "pattern": false, "compass": false, "bypass": false, "passed": false, "spw": false,
	} {
		if got := Param(name); got != want {
			t.Errorf("Param(%q) = %v, want %v", name, got, want)
		}
	}
}

// A file is a credential's by where it is kept or what it is called, in the
// shapes a session's record and a command line give a path: relative, under ~
// or $HOME, absolute. What only names a key — a public key, the hosts a client
// trusts, an example of a dotenv file — is not one.
func TestAPathIsACredentialsByWhereItIsKept(t *testing.T) {
	for p, want := range map[string]bool{
		"~/.ssh/id_ed25519": true, "~/.ssh/config": true, "~/.ssh": true, "$HOME/.aws/credentials": true,
		"${HOME}/.kube/config": true, "~/.docker/config.json": true, "~/.config/gcloud/application_default_credentials.json": true,
		"~/.config/gh/hosts.yml": true, "~/.vault-token": true, "~/.password-store/email/work.gpg": true,
		"~/./.netrc": true, "~/.config/op/config": true,
		".env": true, "deploy/.env.production": true, "/srv/app/.env.local": true, "app/prod.env": true,
		".envrc": true, "keys/id_rsa": true, "id_ecdsa_sk": true, "credentials.json": true, "gcp/credentials.yaml": true,
		"server.pem": true, "tls/server.key": true, "cert.p12": true, "store.jks": true, "vault.kdbx": true,
		"infra/terraform.tfstate": true, "infra/terraform.tfstate.backup": true, "kubeconfig": true, "prod.kubeconfig": true,
		".pgpass": true, ".my.cnf": true, "~/.config/rta/kv.identity": true, "~/.config/rta/kv-exposed.identity": true, "k8s/secrets.yaml": true, "secret.env": true,
		"/etc/shadow": true, "/proc/1234/environ": true, "/proc/self/environ": true, ".htpasswd": true, ".git-credentials": true,

		"~/.ssh/id_ed25519.pub": false, "~/.ssh/known_hosts": false, "~/.ssh/known_hosts.old": false,
		".env.example": false, "versions.env": false, "deploy/version.env": false, "conversions.env": true, ".env.sample": false, "deploy/.env.template": false, ".env.dist": false, ".env.defaults": false,
		"example.env": false, "sample.env": false, "env.go": false, "environment.md": false, "README.md": false,
		"~/.config/rta/config.yaml": false, "~/.sshrc": false, "~/.awsome/notes": false, "keys/id_rsa.pub": false,
		"/proc/1234/status": false, "/etc/passwd": false, "credentials.go": false, "secret_test.go": false, "": false,
		"internal/keys.go": false, "~/dev/app/.ssh-notes": false,
	} {
		if got := Path(p); got != want {
			t.Errorf("Path(%q) = %v, want %v", p, got, want)
		}
	}
}

// A search is for a credential's file where the letters of its pattern spell the
// name of one, whatever its wildcards stand for, and not where a wildcard alone
// would have to be it: any * can be .env.
// The file system of a Mac takes .ENV for .env. A name in capitals that is a variable's,
// or a type's, is no file's for that: `unset KUBECONFIG` opens nothing.
func TestAPathIsACredentialsInWhateverCaseItIsSpelled(t *testing.T) {
	for p, want := range map[string]bool{
		".ENV": true, "/srv/app/.Env": true, ".ENV.LOCAL": true, "PROD.ENV": true, ".EnvRC": true,
		"server.KEY": true, "CERT.PEM": true, "Store.P12": true, "ID_RSA.pem": true,
		"Credentials.json": true, "SECRETS.YAML": true, "Prod.TFSTATE": true, "infra.TFState.Backup": true,
		"~/.SSH/config": true, "~/.Aws/x": true, "~/.config/GH/hosts.yml": true, "$HOME/.NETRC": true,
		"/etc/Shadow": true, "/private/etc/master.passwd": true, "/proc/1/ENVIRON": true,
		"/srv/\u017fecret.json": true, ".\u212aubeconfig": true,

		"KUBECONFIG": false, "Credentials": false, "ID_RSA": false, "src/Credentials.java": false,
		"Contents.Key": false, "Tags.Key": false, "Config.Env": false, "Bundle.Pem": false,
		".ENV.EXAMPLE": false, "Example.ENV": false, "~/.SSH/ID_RSA.PUB": false, "~/.ssh/Known_Hosts": false,
	} {
		if got := Path(p); got != want {
			t.Errorf("Path(%q) = %v, want %v", p, got, want)
		}
	}
	for pattern, want := range map[string]bool{
		".ENV*": true, "*.PEM": true, "*.KEY": true, "Secrets.*": false, "*.Key": false, "*KEY*": false,
	} {
		if got := Sought(pattern, false); got != want {
			t.Errorf("Sought(%q) = %v, want %v", pattern, got, want)
		}
	}
	if !Sought("*/.SSH/*", true) {
		t.Error("a search under .SSH is not one for a credential")
	}
}

func TestASearchIsForACredentialByTheLettersOfItsPattern(t *testing.T) {
	for pattern, want := range map[string]bool{
		".env": true, ".env*": true, ".env.*": true, "*.env": true, "*.env*": true, ".env?": true, ".env.[a-z]*": true, "[.]env*": true, `\.env*`: true,
		".envrc*": true, "*.pem": true, "*.pem*": true, "server*.key": true, "*.p12": true, "*.tfstate*": true, "id_*": true, "id_rsa*": true, "*id_rsa*": true, "id_ed*": true,
		"id_[re]*": true, "id_?sa": true, "*credentials*": true, "credential*": true, "credentials.*": true, "secrets.*": true, "secret.y*ml": true, "kubeconfig*": true, "*.kubeconfig": true,
		".netrc*": true, "*.git-credentials": true,

		"*": false, "*.*": false, ".*": false, "?": false, "": false, "*.go": false, "*.json": false, "*.yaml": false, "*.e*": false, "*env*": false, "env*": false, "*config*": false,
		"kube*": false, ".git*": false, ".n*": false, "*secret*": false, "*key*": false, "[a-z]*": false, ".key*": false, ".[!e]*": false, ".env.example*": false, "*.example.env": false, "id_*.go": false,
		"id_*.pub": false, "id_token*": false, "grid_*": false, "credentials_*.go": false, "known_hosts*": false, "*.pub": false, "[": false, `*\`: false,
	} {
		if got := Sought(pattern, false); got != want {
			t.Errorf("Sought(%q, false) = %v, want %v", pattern, got, want)
		}
	}
	for pattern, want := range map[string]bool{
		"*/.ssh/*": true, "*/.ssh": true, "./.ssh/*": true, "*/.aws/*": true, "*.aws/*": true, "*/.kube/config*": true, "*/.docker/config.json": true, "/etc/shadow": true,
		"*/web/.env*": true, "*.pem": true, "*/id_*": true, "*/.config/gcloud/*": true, "/proc/*/environ": true, "~/.ssh/*": true, "$HOME/.aws/cred*": true, "/etc/shado[w]": true,

		"*/web/*": false, "*": false, "*/*": false, "./vendor/*": false, "*/.sshrc/*": false, "*/.ssh/*.pub": false, "*/.ssh/known_hosts*": false, "*/.config/*": false, "*/.env/*": false,
		"*ssh/*": false, "*/environ": false, "*/web/.env.example*": false, "~/.ssh/*.pub": false,
	} {
		if got := Sought(pattern, true); got != want {
			t.Errorf("Sought(%q, true) = %v, want %v", pattern, got, want)
		}
	}
}

func TestAFieldIsACredentialByItsName(t *testing.T) {
	for name, want := range map[string]bool{
		"password": true, "db-password": true, "bearer": true, "basic-auth": true, "apikey": true,
		"passphrase": true, "api-key": true, "api_key": true, "db-pass": true, "pass": true, "passin": true,
		"host": false, "database": false, "pwd": false, "bypass": false, "compass": false, "": false,
	} {
		if got := Field(name); got != want {
			t.Errorf("Field(%q) = %v, want %v", name, got, want)
		}
	}
}

// The hook asks this of every word of a command an agent writes, and the
// masking of every name in a text: what it costs is the name's own length.
func TestAskingAboutANameBuildsNothing(t *testing.T) {
	for what, ask := range map[string]func(string) bool{"a field": Field, "a header": Header} {
		if n := testing.AllocsPerRun(100, func() { ask("x-session_reference") }); n > 2 {
			t.Errorf("asking whether %s is a secret allocates %v times, want the folded name alone", what, n)
		}
	}
}
