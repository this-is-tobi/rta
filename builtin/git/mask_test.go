package git

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// An address is shown by its parts: who signs in where that is a name, never what signs them
// in, and a token that stands where the name goes is one of those.
func TestAnAddressIsShownByItsParts(t *testing.T) {
	hex, forge := strings.Repeat("0a1b2c3d", 5), token("ghp_")
	// Which its prefix alone tells from a name.
	letters := "ghp_" + strings.Repeat("abcd", 9)
	secret := strings.Join([]string{"planted", "password"}, "-")
	for url, want := range map[string]string{
		"https://bob:" + secret + "@h/a.git":             "https://bob:MASK@h/a.git",
		"https://oauth2:" + token("glpat-") + "@h/a.git": "https://oauth2:MASK@h/a.git",
		"https://bob@corp.example:" + secret + "@h/a":    "https://bob@corp.example:MASK@h/a",
		"https://bob:x " + secret + "@h/a":               "https://bob:MASK@h/a",
		"https://bob:2024/" + secret + "@h/a":            "https://bob:MASK@h/a",
		"hg::https://bob:" + secret + "@h/a":             "hg::https://bob:MASK@h/a",
		"//bob:" + secret + "@h/a":                       "//bob:MASK@h/a",
		"bob:" + secret + "@h:a/b":                       "bob:MASK@h:a/b",
		"bob@corp.example:" + secret + "@h:a/b":          "bob@corp.example:MASK@h:a/b",
		// A token takes the place of the name, and what is beside it says so or nothing.
		"https://" + hex + ":@h/a.git":            "https://MASK@h/a.git",
		"https://" + hex + ":x-oauth-basic@h/a":   "https://MASK@h/a",
		"https://" + forge + ":x-oauth-basic@h/a": "https://MASK@h/a",
		"https://" + hex + ":x@h/a":               "https://MASK@h/a",
		"https://bob:@h/a":                        "https://MASK@h/a",
		"https://bob:x-oauth-basic@h/a":           "https://MASK@h/a",
		"https://:" + secret + "@h/a.git":         "https://MASK@h/a.git",
		"ssh://:" + secret + "@h/a":               "ssh://MASK@h/a",
		"https://" + secret + "@h/a":              "https://MASK@h/a",
		"ftps://" + secret + "@h/a":               "ftps://MASK@h/a",
		"ssh://" + forge + "@h/a":                 "ssh://MASK@h/a",
		"ssh://" + letters + "@h/a":               "ssh://MASK@h/a",
		hex + "@h:a/b":                            "MASK@h:a/b",
		"https://h/a.git?pat=" + secret:           "https://h/a.git?pat=MASK",
		"ssh://git@h:22/a?token=" + secret:        "ssh://git@h:22/a?token=MASK",
		"git@h:a/b?token=" + secret:               "git@h:a/b?token=MASK",
		// The host is the one that is called, whatever its path holds.
		"ssh://git@h:7999/p/a@b:c.git": "ssh://git@h:7999/p/a@b:c.git",
		"ssh://git@[::1]:22/p/a@b":     "ssh://git@[::1]:22/p/a@b",
		"git@[::1]:p/a@b":              "git@[::1]:p/a@b",
		// What stands before the colon is a host of ~/.ssh/config, or the scheme.
		"secrets:team/repo.git":   "secrets:team/repo.git",
		"keys:team/repo.git":      "keys:team/repo.git",
		"token:team/repo.git":     "token:team/repo.git",
		"git@secrets:team/r.git":  "git@secrets:team/r.git",
		"keybase://team/x/repo":   "keybase://team/x/repo",
		"ssh://git@keys/team/x":   "ssh://git@keys/team/x",
		"file:///srv/b@c:x/r.git": "file:///srv/b@c:x/r.git",
		"/srv/git/bob:x@y/r.git":  "/srv/git/bob:x@y/r.git",
	} {
		want = strings.ReplaceAll(want, "MASK", view.Mask)
		for _, key := range []string{"remote.origin.url", "remote.origin.pushurl", "url.x.insteadOf", "url.x.pushInsteadOf", "submodule.x.url"} {
			if got := maskConfigValue(key, url); got != want {
				t.Errorf("%s = %q is shown as %q, want %q", key, url, got, want)
			}
		}
		if got := maskKey("url." + url + ".insteadOf"); got != "url."+want+".insteadOf" {
			t.Errorf("the address in a key: %q, want %q", got, want)
		}
	}
}

// Under a key that says nothing of an address, a name and a colon may as well open a secret.
func TestWhatMayBeASecretUnderAnyKeyIsMasked(t *testing.T) {
	hex := strings.Repeat("0a1b2c3d", 5)
	for _, c := range []struct{ key, value string }{
		{"forge.entry", "secrets:planted/password"},
		{"credential.username", hex},
		{"credential.https://h.username", token("ghp_")},
		{"alias.up", "!git push deploy@corp.example:planted@h:a/b main"},
		{"alias.up", "!curl bob:planted@h/a.tar -o a.tar"},
	} {
		if got := maskConfigValue(c.key, c.value); !strings.Contains(got, view.Mask) || strings.Contains(got, "planted") || strings.Contains(got, hex) {
			t.Errorf("%s = %q is shown as %q", c.key, c.value, got)
		}
	}
	if got, want := maskConfigValue("alias.up", "!git push https://bob:planted@h/a main"), "!git push https://"+view.Mask+"@h/a main"; got != want {
		t.Errorf("an address in an alias is shown as %q, want %q", got, want)
	}
	for _, name := range []string{"bob", "bob@corp.example", `CORP\bob`, "deploy-at-123456789012", "Bob Smith"} {
		if got := maskConfigValue("credential.username", name); got != name {
			t.Errorf("the username %q is shown as %q", name, got)
		}
	}
}

// A value of some megabytes is nothing anybody reads, and what it costs to look through would
// be the call's whole time. None of it is shown: the piece of a password that a cut leaves
// looks like nothing.
func TestAValueTooLongToShowIsNotShown(t *testing.T) {
	long := strings.Repeat("a://b:c@ ", maxShownBytes/9+1)
	for what, got := range map[string]string{
		"a value": maskConfigValue("a.b", long), "an address": maskConfigValue("remote.o.url", long), "a name": maskKey("remote." + long + ".url"),
	} {
		if !strings.Contains(got, "64.0 KiB, too long to show") || len(got) > 100 {
			t.Errorf("%s of %d bytes is shown as %.200q", what, len(long), got)
		}
	}
}

// What a branch tracks is a name out of the config as well, where it may be anything.
func TestWhatABranchTracksIsShownMasked(t *testing.T) {
	dir, _ := testRepo(t)
	byGit(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	commitByGit(t, dir, "a.txt", "a\n")
	byGit(t, dir, "config", "branch.main.remote", ".")
	byGit(t, dir, "config", "branch.main.merge", "refs/heads/https://bob:planted@h")
	want := "https://bob:" + view.Mask + "@h"
	check := func() {
		t.Helper()
		if got := table(t, runBranches, req(t, dir, nil)).Rows[0][2]; !strings.HasSuffix(got, want) {
			t.Errorf("git.branches says %q, want %q", got, want)
		}
	}
	check()
	if got := overviewValue(t, dir, "tracking"); !strings.Contains(got, want) {
		t.Errorf("git.overview says %q, want %q in it", got, want)
	}

	// And so is the branch of a remote here that stands for it.
	byGit(t, dir, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/*")
	byGit(t, dir, "config", "branch.main.remote", "origin")
	check()
}
