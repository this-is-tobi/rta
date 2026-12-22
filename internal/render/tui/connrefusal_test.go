package tui

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
)

// The comment on a refused save says the operator stays on the form with the
// boxes in front of them, and the form was dropped before the refusal was made:
// the model came back in form mode with no form, and the next key press sent
// the person to the browse screen with a flash about boxes they could no longer
// see — everything they had typed gone.
func TestARefusedConnectionSaveKeepsTheFormAndWhatWasTyped(t *testing.T) {
	m := endpointEditorModel(t, config.Connection{Set: map[string]any{"schema": "public"}})
	model, _ := m.startConnForm("db")
	nm := model.(Model)
	*nm.form.bindings[profileKubeField] = "homelab/databases/svc/postgres:5432"
	*nm.form.bindings[profileSSHField] = sshEditorTarget
	*nm.form.bindings[profileSetPrefix+"schema"] = "analytics"
	model, _ = nm.saveConnForm()
	nm = model.(Model)

	if nm.mode != modeForm || nm.form == nil || !nm.form.connEditing {
		t.Fatalf("a refused save left mode %v and form %v, not the editor", nm.mode, nm.form)
	}
	if got := *nm.form.bindings[profileKubeField]; got != "homelab/databases/svc/postgres:5432" {
		t.Errorf("the coordinate that was typed is %q on the rebuilt form", got)
	}
	if got := *nm.form.bindings[profileSetPrefix+"schema"]; got != "analytics" {
		t.Errorf("a box that was not the problem lost what was typed in it: %q", got)
	}
	if nm.flash == "" || nm.flashBad == "" {
		t.Errorf("the refusal was not said: flash %q", nm.flash)
	}
}

// connSaved is what the file holds of the one connection of endpointEditorModel.
func connSaved(t *testing.T) config.Connection {
	t.Helper()
	onDisk, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	return onDisk.Profiles["staging"].Plugins["db"]
}

// The form that comes back from a refused save knows what the person did to it, and
// not only what the file says: a value typed over the plugin's default is theirs, and
// the save after it writes it. It was taken for the default, which a save leaves out,
// so the port was dropped without a word by the save that worked. A box they emptied
// stays empty as well, where the file's own value came back to be saved again.
func TestARefusedConnectionSaveKeepsWhatWasTypedApartFromWhatTheFileSays(t *testing.T) {
	m := endpointEditorModel(t, config.Connection{Set: map[string]any{"schema": "public", "sslrootcert": "ca.crt"}})
	model, _ := m.startConnForm("db")
	nm := model.(Model)
	*nm.form.bindings[profileSetPrefix+"port"] = "6432"
	*nm.form.bindings[profileSetPrefix+"schema"] = ""
	*nm.form.bindings[profileKubeField] = "nonsense"
	model, _ = nm.saveConnForm()
	nm = model.(Model)

	for box, want := range map[string]string{"port": "6432", "schema": "", "host": "localhost", "sslrootcert": "ca.crt"} {
		if got := *nm.form.bindings[profileSetPrefix+box]; got != want {
			t.Errorf("%s came back as %q, want %q", box, got, want)
		}
	}
	*nm.form.bindings[profileKubeField] = ""
	model, _ = nm.saveConnForm()
	if nm = model.(Model); nm.form != nil {
		t.Fatalf("the second save was refused: %s", nm.flash)
	}
	want := map[string]any{"port": uint64(6432), "sslrootcert": "ca.crt"}
	if got := connSaved(t).Set; !reflect.DeepEqual(got, want) {
		t.Errorf("the file holds %v, want %v", got, want)
	}
}

// Two coordinates are refused, and the way out is to empty one. That it was emptied
// outlives a refusal of the other.
func TestACoordinateEmptiedBeforeARefusedSaveStaysEmpty(t *testing.T) {
	m := endpointEditorModel(t, config.Connection{Kube: "homelab/databases/svc/postgres:5432"})
	model, _ := m.startConnForm("db")
	nm := model.(Model)
	*nm.form.bindings[profileKubeField] = ""
	*nm.form.bindings[profileSSHField] = "nonsense"
	model, _ = nm.saveConnForm()
	nm = model.(Model)
	if nm.form == nil {
		t.Fatalf("the save was not refused: %s", nm.flash)
	}
	if got := *nm.form.bindings[profileKubeField]; got != "" {
		t.Errorf("the emptied box came back as %q", got)
	}
	*nm.form.bindings[profileSSHField] = sshEditorTarget
	if _, _ = nm.saveConnForm(); connSaved(t).Kube != "" || connSaved(t).SSH != sshEditorTarget {
		t.Errorf("the file holds %+v, want the ssh coordinate alone", connSaved(t))
	}
}

// What was typed for one plugin is not another's, whatever the two call their settings.
func TestAnotherPluginDoesNotInheritWhatWasTypedForTheFirst(t *testing.T) {
	m := endpointEditorModel(t, config.Connection{})
	mysql := dbPlugin()
	mysql.Name = "mysql"
	for i, c := range mysql.Capabilities {
		c.ID = "mysql" + strings.TrimPrefix(c.ID, "db")
		c.Inputs = slices.Clone(c.Inputs)
		c.Inputs[1].Default = 3306
		mysql.Capabilities[i] = c
	}
	if err := m.reg.Register(mysql); err != nil {
		t.Fatal(err)
	}
	m.plugins = pluginRows(m.reg, config.Dashboard{}, nil)
	model, _ := m.startConnForm("db")
	nm := model.(Model)
	nm.form.form = startedForm(nm.form)
	*nm.form.bindings[profileSetPrefix+"port"] = "6432"
	*nm.form.bindings[profileInstanceField] = "analytics"
	*nm.form.bindings[profilePluginField] = "mysql"
	model, _, rebuilt := nm.reseedOnConnPluginChange()
	if !rebuilt {
		t.Fatal("naming another plugin did not rebuild the form")
	}
	nm = model.(Model)
	if got := *nm.form.bindings[profileSetPrefix+"port"]; got != "3306" {
		t.Errorf("mysql's port reads %q, want its own default", got)
	}
	if got := *nm.form.bindings[profileInstanceField]; got != "analytics" {
		t.Errorf("the label reads %q, want what was typed", got)
	}
}
