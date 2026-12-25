package plugin

import "testing"

// A request nobody stamped a confirmer on cannot ask, and says no; one that was
// stamped asks through it, and keeps it across the inputs a page hands down.
func TestARequestAsksOnlyThroughTheConfirmerItWasGiven(t *testing.T) {
	plain := NewRequest(nil, false, false)
	if plain.CanConfirm() || plain.Confirm("card") {
		t.Error("a request with no confirmer can ask")
	}
	var shown []string
	stamped := plain.WithConfirmer(func(card string) bool {
		shown = append(shown, card)
		return true
	})
	if !stamped.CanConfirm() || !stamped.With(map[string]any{"key": "x"}).Confirm("card") {
		t.Error("a stamped request did not ask, or lost its confirmer to With")
	}
	if len(shown) != 1 || shown[0] != "card" {
		t.Errorf("shown %q, want the card once", shown)
	}
	if plain.CanConfirm() {
		t.Error("stamping a copy gave the original a confirmer")
	}
}

// What nobody measured fits, and what was measured is asked of what measured it.
func TestACardFitsWhereNothingSaysHowTallTheScreenIs(t *testing.T) {
	plain := NewRequest(nil, false, false)
	if !plain.ConfirmFits("card") {
		t.Error("a card does not fit a screen nobody measured")
	}
	var measured string
	stamped := plain.WithConfirmRoom(func(card string) bool { measured = card; return false })
	if stamped.With(map[string]any{"key": "x"}).ConfirmFits("card") || measured != "card" {
		t.Errorf("measured %q, or the measure was lost to With", measured)
	}
	if stamped.CanConfirm() {
		t.Error("a measure alone is a way to ask")
	}
}
