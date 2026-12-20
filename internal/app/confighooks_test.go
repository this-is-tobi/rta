package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

func TestHooksRetentionIsASetting(t *testing.T) {
	reg := configRegistry(t)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"hooks.keep", "14d"}, "keep: 14d"},
		{[]string{"hooks.keep", "336h"}, "keep: 14d"},
		{[]string{"hooks.max_mb", "128"}, "max_mb: 128"},
	} {
		_, errOut, file, err := configRun(t, reg, "", append([]string{"config", "set"}, c.args...)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", c.args, err, errOut)
		}
		if !strings.Contains(file, "hooks:") || !strings.Contains(file, c.want) {
			t.Errorf("%v: the file lacks %q:\n%s", c.args, c.want, file)
		}
	}
	_, errOut, file, err := configRun(t, reg, "hooks:\n  keep: 14d\n  max_mb: 128\n", "config", "unset", "hooks.keep")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	if strings.Contains(file, "keep:") || !strings.Contains(file, "max_mb: 128") {
		t.Errorf("unset hooks.keep left:\n%s", file)
	}
}

func TestHooksRetentionRefusesWhatItCannotKeep(t *testing.T) {
	reg := configRegistry(t)
	for _, c := range []struct {
		name, code string
		args       []string
	}{
		{"less than a day", "core.config.set.range", []string{"hooks.keep", "2h"}},
		{"more than ten years", "core.config.set.range", []string{"hooks.keep", "4000d"}},
		{"not a length of time", "core.config.set.type", []string{"hooks.keep", "soon"}},
		{"a size of nothing", "core.config.set.range", []string{"hooks.max_mb", "0"}},
		{"a size that is not a number", "core.config.set.type", []string{"hooks.max_mb", "big"}},
	} {
		_, errOut, file, err := configRun(t, reg, "", append([]string{"config", "set"}, c.args...)...)
		if err == nil || codeOf(t, errOut) != c.code {
			t.Errorf("%s: accepted, or refused as %q: %v", c.name, codeOf(t, errOut), err)
		}
		if file != "" {
			t.Errorf("%s: a refused value was written:\n%s", c.name, file)
		}
	}
}

func TestConfigCheckSaysARetentionItCannotRead(t *testing.T) {
	out, _, _, err := configRun(t, configRegistry(t), "hooks:\n  keep: banana\n  max_mb: 99999\n", "config", "check", "-o", "pretty")
	if err == nil || ExitCode(err) != 1 {
		t.Fatalf("exit %d, %v", ExitCode(err), err)
	}
	for _, want := range []string{"hooks.keep", "hooks.max_mb", "30 days"} {
		if !strings.Contains(out, want) {
			t.Errorf("check does not say %q:\n%s", want, out)
		}
	}
}

// The way back names the unit, as hooks.keep's does: "its default, 64" was a
// number with nothing to say what of.
func TestHooksMaxMBSaysItsDefaultInMegabytes(t *testing.T) {
	reg := configRegistry(t)
	out, errOut, _, err := configRun(t, reg, "", "config", "set", "hooks.max_mb", "128")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	if !strings.Contains(out, "its default, 64 MB") {
		t.Errorf("the answer does not give the default with its unit:\n%s", out)
	}
	_, _, _, err = configRun(t, reg, "", "config", "set", "hooks.max_mb", "0")
	var ve *view.Error
	if !errors.As(err, &ve) || !strings.HasSuffix(ve.Hint, "goes back to 64 MB") {
		t.Errorf("max_mb 0: %v, want a hint giving the default with its unit", err)
	}
}
