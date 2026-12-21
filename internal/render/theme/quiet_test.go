package theme

import "testing"

// A label and a table's heading are the muted colour, and follow the block
// that restates it: both are derived again with the rest of the palette.
func TestLabelsAndHeadingsFollowTheMutedSlot(t *testing.T) {
	t.Cleanup(func() { Apply(nil) })
	for _, muted := range []string{mutedHex, "#123456"} {
		if problems := Apply(map[string]string{"muted": muted}); len(problems) != 0 {
			t.Fatal(problems)
		}
		if got := FieldName.GetForeground(); got != Muted {
			t.Errorf("muted %s: a label is drawn in %v", muted, got)
		}
		if got := Header.GetForeground(); got != Muted {
			t.Errorf("muted %s: a heading is drawn in %v", muted, got)
		}
		if FieldName.GetBold() {
			t.Errorf("muted %s: a label is bold", muted)
		}
	}
}
