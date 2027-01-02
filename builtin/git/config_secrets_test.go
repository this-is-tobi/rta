package git

import (
	"strings"
	"testing"

	gitconfig "github.com/go-git/go-git/v5/config"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// git's package doc says every capability is Read because "a repository's
// history and diffs are not credentials". That was true of seven of them and
// never of git.config, which reads the machine-wide scopes — where git keeps
// credentials by convention. The shapes below are the documented ones, not
// invented: GitLab publishes the `url.<base>.insteadOf` PAT rewrite, Azure
// DevOps publishes `http.<url>.extraHeader`, and `github.token` is what the
// GitHub CLI and hub have both written for years.

// token is one of the shape that prefix gives it, and nobody's.
func token(prefix string) string { return prefix + strings.Repeat("a1B2", 9) }

func TestCredentialsInConfigAreMasked(t *testing.T) {
	for _, tc := range []struct {
		name, key, value string
		wantGone         string
	}{
		{
			// GitLab's own documented pattern. The secret is in the KEY.
			name:     "PAT in a url.insteadOf subsection",
			key:      "url.https://oauth2:glpat-SECRET-TOKEN-abc123@gitlab.com/.insteadOf",
			value:    "https://gitlab.com/",
			wantGone: "glpat-SECRET-TOKEN-abc123",
		},
		{
			name:     "a legacy forge token",
			key:      "github.token",
			value:    "ghp_REALLYSECRETVALUE",
			wantGone: "ghp_REALLYSECRETVALUE",
		},
		{
			name:     "an Authorization header",
			key:      "http.https://dev.azure.com/.extraHeader",
			value:    "Authorization: Basic BASE64SECRETVALUE",
			wantGone: "BASE64SECRETVALUE",
		},
		{
			name:     "a password in a remote URL",
			key:      "remote.origin.url",
			value:    "https://bob:hunter2@git.internal/team/repo.git",
			wantGone: "hunter2",
		},
		{
			// A key named for what it holds among other words, as an INI
			// file's keys are, which a repository's config can include: the
			// name was masked only where it was the word alone.
			name:     "a token under a longer name",
			key:      "client.access-token",
			value:    "planted-access-token",
			wantGone: "planted-access-token",
		},
		{
			name:     "git send-email's SMTP password",
			key:      "sendemail.smtpPass",
			value:    "planted-smtp-password",
			wantGone: "planted-smtp-password",
		},
		{
			// git's own keys for a password end in pass: git imap-send's,
			// and git cvsserver's for its database.
			name:     "git imap-send's password",
			key:      "imap.pass",
			value:    "planted-imap-password",
			wantGone: "planted-imap-password",
		},
		{
			name:     "git cvsserver's database password",
			key:      "gitcvs.dbPass",
			value:    "planted-db-password",
			wantGone: "planted-db-password",
		},
		{
			name:     "a secret key",
			key:      "default.secret-key",
			value:    "planted-secret-key",
			wantGone: "planted-secret-key",
		},
		{
			name:     "an API key",
			key:      "service.api-key-value",
			value:    "planted-api-key",
			wantGone: "planted-api-key",
		},
		{
			// GitHub's own documented spelling: a PAT as bare userinfo, no
			// colon — the shape urlUserinfo's colon requirement never
			// matched, so this reached an MCP agent in the clear.
			name:     "a PAT as bare userinfo, GitHub's own spelling",
			key:      "remote.origin.url",
			value:    "https://ghp_REALLYSECRETTOKEN@github.com/owner/repo.git",
			wantGone: "ghp_REALLYSECRETTOKEN",
		},
		{
			name:     "a token in the query of a remote",
			key:      "remote.origin.url",
			value:    "https://git.example.com/a/b.git?private_token=" + token("glpat-"),
			wantGone: token("glpat-"),
		},
		{
			name:     "a password in ssh's short form",
			key:      "remote.origin.url",
			value:    "deploy:planted-password@git.example.com:a/b.git",
			wantGone: "planted-password",
		},
		{
			name:     "one with a / and an @ in it",
			key:      "remote.origin.pushurl",
			value:    "deploy:pl@nted/password@git.example.com:a/b.git",
			wantGone: "nted",
		},
		{
			name:     "a password with a / in it in a URL",
			key:      "remote.origin.url",
			value:    "https://bob:planted/password@git.example.com/a/b.git",
			wantGone: "planted",
		},
		{
			name:     "a proxy with no scheme",
			key:      "http.proxy",
			value:    "bob:planted-password@proxy.corp:3128",
			wantGone: "planted-password",
		},
		{
			name:     "a proxy with no scheme and no port",
			key:      "http.proxy",
			value:    "bob:planted-password@proxy.corp",
			wantGone: "planted-password",
		},
		{
			name:     "the address of a webhook",
			key:      "hooks.post",
			value:    "https://hooks.slack.com/services/T0AAAAAAA/B0AAAAAAA/" + strings.Repeat("a1", 12),
			wantGone: strings.Repeat("a1", 12),
		},
		{
			name:     "a header in an alias",
			key:      "alias.p",
			value:    "!curl -H 'Authorization: Bearer " + token("planted") + "' https://api.example.com/x",
			wantGone: token("planted"),
		},
		{
			name:     "the short form in an alias",
			key:      "alias.up",
			value:    "!git push deploy:planted-password@git.example.com:a/b.git main",
			wantGone: "planted-password",
		},
		{
			name:     "a token under a name that says nothing",
			key:      "forge.pat",
			value:    token("ghp_"),
			wantGone: token("ghp_"),
		},
		{
			name:     "a password in the command of a credential helper",
			key:      "credential.helper",
			value:    "!f() { echo username=bob; echo password=planted-password; }; f",
			wantGone: "planted-password",
		},
		{
			name:     "a token in the address a key is for",
			key:      "http.https://git.example.com/?private_token=" + token("glpat-") + ".sslVerify",
			value:    "false",
			wantGone: token("glpat-"),
		},
		{
			name:     "a token in the address a condition is about",
			key:      "includeIf.hasconfig:remote.*.url:https://" + token("ghp_") + "@github.com/**.path",
			value:    "~/work.gitconfig",
			wantGone: token("ghp_"),
		},
		{
			name:     "a password with a ? in it",
			key:      "remote.origin.url",
			value:    "https://bob:pl?nted-password@git.example.com/a/b.git",
			wantGone: "nted",
		},
		{
			name:     "a token with a # in it",
			key:      "remote.origin.url",
			value:    "https://pl#nted-password@git.example.com/a/b.git",
			wantGone: "nted",
		},
		{
			name:     "a password with a ? in it in an alias",
			key:      "alias.up",
			value:    "!git push 'https://bob:pl?nted-password@git.example.com/a/b.git' main",
			wantGone: "nted",
		},
		{
			name:     "a password with a ? in it in a key",
			key:      "http.https://bob:pl?nted-password@git.example.com/.sslVerify",
			value:    "true",
			wantGone: "nted",
		},
		{
			name:     "a UUID for the name",
			key:      "remote.origin.url",
			value:    "https://0a1b2c3d-0a1b-0a1b-0a1b-0a1b2c3d4e5f:y@git.example.com/a/b.git",
			wantGone: "0a1b2c3d",
		},
		{
			name:     "a UUID alone, of ssh",
			key:      "remote.origin.url",
			value:    "ssh://0A1B2C3D-0a1b-0a1b-0a1b-0a1b2c3d4e5f@git.example.com/a/b.git",
			wantGone: "0A1B2C3D",
		},
		{
			name:     "a token for the name, and a word that says so",
			key:      "remote.origin.url",
			value:    "https://planted-token:api_token@git.example.com/a/b.git",
			wantGone: "planted-token",
		},
		{
			name:     "a token in what reads as a ref to push",
			key:      "remote.origin.push",
			value:    "main:refs/heads/" + token("ghp_"),
			wantGone: token("ghp_"),
		},
		{
			name:     "a token where a public key goes",
			key:      "user.signingKey",
			value:    "key::" + token("ghp_"),
			wantGone: token("ghp_"),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := maskConfigValue(tc.key, tc.value)
			shown := maskKey(tc.key) + " = " + got
			if strings.Contains(shown, tc.wantGone) {
				t.Fatalf("the secret survived: %s", shown)
			}
			if !strings.Contains(shown, view.Mask) {
				t.Fatalf("nothing was masked, so nothing tells the reader something is hidden: %s", shown)
			}
		})
	}
}

func TestMaskingLeavesOrdinaryConfigAlone(t *testing.T) {
	// The other half. Masking that fires on everything is masking nobody
	// reads around, and this capability's whole job is answering "what is my
	// config".
	for _, tc := range []struct{ key, value string }{
		{"user.name", "Tobi"},
		{"user.email", "someone@example.com"},
		{"core.editor", "vim"},
		{"remote.origin.url", "git@github.com:owner/repo.git"},
		// A user with no password is identity, not a secret — masking it
		// would hide something that is not one.
		{"remote.origin.url", "ssh://git@git.internal/team/repo.git"},
		{"credential.helper", "osxkeychain"},
		{"init.defaultbranch", "main"},
		{"core.askPass", "/usr/libexec/ssh-askpass"},
		{"user.signingKey", "3AA5C34371567BD2"},
		{"http.sslKey", "/etc/ssl/client.key"},
		{"user.signingKey", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJ1V5m7x0mZ8r6cQ someone@example.com"},
		{"user.signingKey", "key::ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJ1V5m7x0mZ8r6cQ"},
		{"gpg.ssh.allowedSignersFile", "~/.config/git/allowed_signers"},
		{"gpg.ssh.defaultKeyCommand", "ssh-add -L"},
		{"remote.origin.url", "https://git.example.com:8443/team/repo.git"},
		{"remote.origin.url", "https://git.example.com:8443/@scope/repo.git"},
		{"remote.origin.url", "ssh://git@git.example.com:2222/~bob/repo.git"},
		{"remote.origin.url", "git@github.com:owner/repo@v2.git"},
		{"remote.origin.url", "org-1234@github.com:owner/repo.git"},
		{"remote.origin.url", "github.com:owner/repo.git"},
		{"remote.origin.url", "../shared/repo.git"},
		{"remote.origin.url", "file:///srv/git/repo.git"},
		{"remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*"},
		{"remote.origin.fetch", "+refs/heads/npm/@types/node:refs/remotes/origin/npm/@types/node"},
		{"remote.origin.push", "refs/heads/bob@work:refs/heads/main"},
		{"remote.origin.push", "HEAD:refs/for/main%r=bob@corp.example"},
		{"remote.origin.push", "token:refs/heads/token"},
		{"remote.origin.fetch", "+secret-rotation:refs/remotes/origin/secret-rotation"},
		{"remote.origin.url", "svn+ssh://bob@svn.example.com/repo"},
		{"remote.origin.url", "rsync://bob@git.example.com/repo.git"},
		{"remote.origin.url", "codecommit://deploy@repo"},
		{"remote.origin.url", "codecommit::eu-west-1://deploy@repo"},
		{"remote.origin.url", "https://git.example.com/a/b.git?ref=v1@2"},
		{"branch.npm/@types/node-20.merge", "refs/heads/npm/@types/node-20"},
		{"branch.fix/login@2.remote", "origin"},
		{"branch.token-refresh.merge", "refs/heads/token-refresh"},
		{"url.git@github.com:.insteadOf", "https://github.com/"},
		{"url.ssh://git@github.com/.pushInsteadOf", "gh:"},
		{"http.https://git.example.com.proxy", "http://proxy.corp:3128"},
		{"http.extraProxy", "socks5h://127.0.0.1:1080"},
		{"http.postBuffer", "524288000"},
		{"http.cookieFile", "~/.gitcookies"},
		{"credential.https://git.example.com.username", "bob"},
		{"credential.helper", "cache --timeout=3600"},
		{"credential.helper", "!gh auth git-credential"},
		{"credential.helper", "!aws --profile deploy codecommit credential-helper $@"},
		{"core.sshCommand", "ssh -i ~/.ssh/deploy_key -p 2222 -o IdentitiesOnly=yes"},
		{"core.pager", "less -FRX"},
		{"core.editor", "code --wait"},
		{"alias.lg", "log --graph --pretty=format:'%C(yellow)%h%Creset %an <%ae> %s' --all"},
		{"alias.who", "!git shortlog -sne | sort -rn"},
		{"alias.up", "!git fetch && git rebase --autostash @{u}"},
		{"alias.tunnel", "!ssh -N -L 8080:localhost:80 bob@build.example.com"},
		{"alias.copy", "!scp bob@build.example.com:dist.tar.gz ."},
		{"alias.in", "!docker run --rm -v $PWD:/src -p 8080:80 alpine:3.20@sha256:" + strings.Repeat("0a", 32) + " sh"},
		{"alias.tool", "!npx --yes npm:left-pad@1.3.0"},
		{"filter.lfs.process", "git-lfs filter-process"},
		{"diff.pdf.textconv", "pdftotext -layout"},
		{"includeIf.hasconfig:remote.*.url:git@git.example.com:team/**.path", "~/work.gitconfig"},
		{"sendemail.smtpServer", "smtp.example.com"},
		{"sendemail.smtpUser", "bob@example.com"},
	} {
		if got := maskConfigValue(tc.key, tc.value); got != tc.value {
			t.Errorf("%s: %q became %q", tc.key, tc.value, got)
		}
		if got := maskKey(tc.key); got != tc.key {
			t.Errorf("the key %q became %q", tc.key, got)
		}
	}
}

func TestTheUsernameSurvivesMaskingButThePasswordDoesNot(t *testing.T) {
	// Naming who the credential belongs to is what makes the row worth
	// reading — and GitLab's pattern puts the constant "oauth2" there, so a
	// row that masked it would say nothing at all.
	got := maskCredentials("https://oauth2:glpat-abc@gitlab.com/")
	if !strings.Contains(got, "oauth2") {
		t.Errorf("the username was masked too: %s", got)
	}
	if strings.Contains(got, "glpat-abc") {
		t.Errorf("the token survived: %s", got)
	}
}

// The colon-free spelling: there is no way to tell a PAT-as-username apart
// from an ordinary bare username from the string alone, so the whole
// userinfo is masked rather than guessed at — the same trade
// textclean.Userinfo takes. ssh and the SCP-like git@host:path form are
// left alone: neither is http(s), and both name the conventional SSH user,
// not a secret.
func TestBareUserinfoIsMaskedForHTTPSOnly(t *testing.T) {
	// A scheme is case-insensitive (RFC 3986 §3.1), and git reads it so: the
	// credential.<url> keys match HTTPS:// as https://, and on a
	// case-insensitive disk an HTTPS:// remote finds git-remote-https. The
	// pattern matched the lowercase spelling alone, and printed the token of
	// any other whole, to the terminal and to an agent.
	for _, url := range []string{
		"https://ghp_abc123@github.com/owner/repo.git",
		"HTTPS://ghp_abc123@github.com/owner/repo.git",
		"Http://ghp_abc123@github.com/owner/repo.git",
	} {
		if got := maskCredentials(url); strings.Contains(got, "ghp_abc123") {
			t.Errorf("the bare-userinfo token survived: %s", got)
		} else if !strings.Contains(got, view.Mask) {
			t.Errorf("nothing was masked, so nothing tells the reader something is hidden: %s", got)
		}
	}

	for _, unchanged := range []string{
		"ssh://git@git.internal/team/repo.git",
		"git@github.com:owner/repo.git",
	} {
		if got := maskCredentials(unchanged); got != unchanged {
			t.Errorf("%q became %q — a plain SSH user is not a secret", unchanged, got)
		}
	}
}

func TestMCPGetsTheRepositoryConfigAndNotTheMachinesOwn(t *testing.T) {
	// The scopes an agent may see. Machine-wide config is not the repository
	// — it is the operator's identity and, by git's own conventions, their
	// forge credentials — so it is withheld from MCP entirely rather than
	// masked and handed over. A person at their own terminal still gets it.
	dir, _ := testRepo(t)

	mcp := plugin.NewRequest(map[string]any{"path": dir}, false, false).
		WithSurface(plugin.SurfaceMCP)
	tbl := table(t, runConfig, mcp)
	for _, r := range tbl.Rows {
		if r[0] != "local" {
			t.Fatalf("an MCP caller was shown the %s scope: %v", r[0], r)
		}
	}

	// The control: the same call at a terminal is unchanged. Asserted as
	// "does not refuse and does not restrict itself to local by construction"
	// rather than by requiring a global config to exist, since the machine
	// running this may legitimately have none.
	cli := table(t, runConfig, req(t, dir, nil))
	if len(cli.Rows) < len(tbl.Rows) {
		t.Fatalf("the CLI saw fewer rows (%d) than MCP (%d)", len(cli.Rows), len(tbl.Rows))
	}
}

// addConfigRows is where the two halves meet, so the masking has to hold
// through the real row builder rather than only in the helpers.
func TestRowsBuiltFromAConfigCarryNoSecret(t *testing.T) {
	raw := gitconfig.NewConfig()
	raw.Raw.Section("github").SetOption("token", "ghp_LEAKME")
	raw.Raw.Section("url").Subsection("https://oauth2:glpat-LEAKME@gitlab.com/").
		SetOption("insteadOf", "https://gitlab.com/")

	var tbl view.Table
	addConfigRows(t.Context(), &tbl, "global", "~/.gitconfig", raw)
	all := ""
	for _, r := range tbl.Rows {
		all += strings.Join(r, " ") + "\n"
	}
	if len(tbl.Rows) == 0 {
		t.Fatal("no rows were produced, so this test proves nothing")
	}
	for _, secret := range []string{"ghp_LEAKME", "glpat-LEAKME"} {
		if strings.Contains(all, secret) {
			t.Errorf("%s reached the table:\n%s", secret, all)
		}
	}
}
