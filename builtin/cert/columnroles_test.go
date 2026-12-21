package cert

import (
	"slices"
	"testing"

	"github.com/this-is-tobi/rta/internal/tlstrust"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A fingerprint is what a program keys a trusted certificate on, and nothing a
// person reads a row by: the plugin names the row, and the fingerprint is the
// last of the columns a narrow screen gives up.
func TestAFingerprintIsTheKeyOfATrustedCertificateAndNotItsName(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	if _, _, verr := tlstrust.Record("vault", "vault.internal:8200", "prod", presentedChain(t, "vault.internal"), false); verr != nil {
		t.Fatal(verr)
	}
	v, verr := run(t, "cert.trusted", nil, false, nil)
	table, ok := v.(view.Table)
	if verr != nil || !ok {
		t.Fatalf("the list: %+v, %+v", v, verr)
	}
	var names []string
	for _, c := range table.Columns {
		names = append(names, c.Name)
	}
	at := slices.Index(names, "SHA-256")
	if at < 0 || table.Columns[at].Role != view.RoleID {
		t.Fatalf("the fingerprint column %v is not declared an id: %+v", names, table.Columns)
	}
	if got := table.TitleColumn(); names[got] != "Plugin" {
		t.Errorf("the row is named by %q, want the plugin", names[got])
	}
	var dropped []string
	for _, i := range table.DropOrder() {
		dropped = append(dropped, names[i])
	}
	if want := []string{"Certificate", "Ends", "How", "SHA-256"}; !slices.Equal(dropped, want) {
		t.Errorf("a narrow screen gives up %v, want %v", dropped, want)
	}
}
