package tui

import (
	"charm.land/huh/v2"

	"github.com/this-is-tobi/rta/internal/render/theme"
)

// formTheme is the look every form in the TUI is built with, drawn from the
// palette in force (theme.Form). A form built without it is drawn in the form
// library's own indigo and green, whatever environment is on.
//
// A function and not a package-level variable, which the palette's own guard
// refuses for anything that touches it: nothing here is computed until a form is
// drawn.
func formTheme() huh.Theme { return huh.ThemeFunc(theme.Form) }

// rowTheme is formTheme for a form drawn a box to a row (formLayout).
func rowTheme() huh.Theme {
	return huh.ThemeFunc(func(isDark bool) *huh.Styles { return theme.Rows(theme.Form(isDark)) })
}

// theme is rowTheme for a form that knows whether the terminal shows colour,
// which only the model learns, after the form is built: fitForm hands it over
// with the size, and the function is read each time a field is drawn, so the
// form is drawn for the terminal it is on from its first frame.
func (cf *capForm) theme() huh.Theme {
	return huh.ThemeFunc(func(isDark bool) *huh.Styles {
		if cf.noColor {
			return theme.Rows(theme.FormMono(isDark))
		}
		return theme.Rows(theme.Form(isDark))
	})
}
