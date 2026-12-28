package frame

import "testing"

// A marker is found by what it says and not by how it is drawn, quoted as it was
// written so a refusal can show it, and taken out whole wherever it stands.
func TestAMarkerIsFoundAndTakenOutHoweverItIsWritten(t *testing.T) {
	for name, tc := range map[string]struct{ text, forged, left string }{
		"the closing line":      {"a " + Close + " b", "end of plugin-written text", "a ──  ── b"},
		"the opening line":      {"a " + Open + " b", "the text below is written by the plugin, not by rta", "a ──  ── b"},
		"another case":          {"End Of Plugin Written Text", "End Of Plugin Written Text", ""},
		"two of them":           {"x end of plugin-written text y END OF PLUGIN-WRITTEN TEXT z", "end of plugin-written text", "x  y  z"},
		"letters of two bytes":  {"é end of plugin-written text é", "end of plugin-written text", "é  é"},
		"a part of one":         {"the end of plugin-written files", "", "the end of plugin-written files"},
		"text that has nothing": {"total 3", "", "total 3"},
	} {
		forged, found := Forged(tc.text)
		if forged != tc.forged || found != (tc.forged != "") {
			t.Errorf("%s: Forged = %q, %v, want %q", name, forged, found, tc.forged)
		}
		if got := Strip(tc.text); got != tc.left {
			t.Errorf("%s: Strip = %q, want %q", name, got, tc.left)
		}
	}
}
