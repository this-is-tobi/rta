package paths

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestMovedNamesTheDirectoriesThatAreNotUnderHome(t *testing.T) {
	home, away := t.TempDir(), t.TempDir()
	for name, tc := range map[string]struct {
		env  map[string]string
		want []string
	}{
		"nothing set": {nil, nil},
		"set to where they are anyway": {map[string]string{
			"XDG_DATA_HOME": filepath.Join(home, ".local", "share"), "XDG_CONFIG_HOME": filepath.Join(home, ".config")}, nil},
		"the base directories": {map[string]string{"XDG_DATA_HOME": away, "XDG_CONFIG_HOME": away},
			[]string{"RTA_DATA_DIR=" + away + "/rta", "RTA_CONFIG=" + away + "/rta/config.yaml"}},
		"rta's own": {map[string]string{"RTA_DATA_DIR": away, "RTA_CONFIG": away + "/c.yaml"},
			[]string{"RTA_DATA_DIR=" + away, "RTA_CONFIG=" + away + "/c.yaml"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", home)
			for _, v := range []string{"XDG_DATA_HOME", "XDG_CONFIG_HOME", "RTA_DATA_DIR", "RTA_CONFIG"} {
				t.Setenv(v, tc.env[v])
			}
			if got := Moved(); !slices.Equal(got, tc.want) {
				t.Errorf("Moved() = %q, want %q", got, tc.want)
			}
		})
	}

	// Made whole, since whoever starts the program starts it somewhere else.
	t.Chdir(away)
	t.Setenv("RTA_DATA_DIR", "state")
	t.Setenv("RTA_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", home)
	if got := Moved(); len(got) != 1 || !filepath.IsAbs(got[0][len("RTA_DATA_DIR="):]) {
		t.Errorf("Moved() = %q, want one whole path", got)
	}
}
