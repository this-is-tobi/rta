package cli

import (
	"reflect"
	"testing"
)

// Everything here that draws is handed a styles by value, a cell of a grid too, and the
// binary holds a map of its pointers for every call made beside a copy. One style of the
// theme held by value is over this.
func TestStylesAreCheapToCopy(t *testing.T) {
	const most = 1 << 10
	if s := reflect.TypeFor[styles](); s.Size() > most {
		t.Errorf("a styles is %d bytes, want %d at most: hold a style of the theme by its address", s.Size(), most)
	}
}
