// Package components is the web app's component library: the pieces drawn on the "Design
// system" page of the Paper file "University System", as templ components. Each file matches a
// Paper board, and its styles are the section of the same name in web/static/components.css:
//
//	button.templ    03 Buttons · Rich      Button, LinkButton
//	field.templ     04 Inputs · Soft well  Field, TextInput, Select, Segmented, Toggle
//	alert.templ     05 Alerts              Alert, Banner, Inline, Note
//	card.templ      06 Components          Card, ToggleCard, Summary
//	stepper.templ   P0-01 step panel       Stepper
//	icon.templ      the line icons used across boards
//
// Components take a props struct and never reach into the request: pages pass them text that
// is already translated. No inline styles or scripts (the CSP forbids them): variants are classes.
package components

import (
	"strconv"
	"strings"
)

// classes joins the non-empty class names.
func classes(names ...string) string {
	out := names[:0]
	for _, n := range names {
		if n != "" {
			out = append(out, n)
		}
	}
	return strings.Join(out, " ")
}

// when is name if on, else "".
func when(name string, on bool) string {
	if on {
		return name
	}
	return ""
}

func itoa(n int) string { return strconv.Itoa(n) }
