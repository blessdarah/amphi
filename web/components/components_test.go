package components

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func html(t *testing.T, c templ.Component) string {
	t.Helper()
	var b strings.Builder
	if err := c.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func has(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in\n%s", w, got)
		}
	}
}

func TestButton(t *testing.T) {
	has(t, html(t, Button(ButtonProps{Label: "Continue"})), `class="c-btn c-btn--primary"`, `type="submit"`, ">Continue<")
	has(t, html(t, Button(ButtonProps{Label: "Back", Variant: Secondary, Size: Small, Type: "button", Name: "action", Value: "back"})),
		`class="c-btn c-btn--secondary c-btn--sm"`, `type="button"`, `name="action"`, `value="back"`)
	has(t, html(t, Button(ButtonProps{Label: "Finish", Disabled: true})), " disabled")
	has(t, html(t, LinkButton(LinkButtonProps{Label: "Go", Href: "/setup", Variant: Ghost})), `<a class="c-btn c-btn--ghost" href="/setup">`)
}

func TestTextInputInField(t *testing.T) {
	field := Field(FieldProps{ID: "email", Label: "Contact email", Optional: "Optional", Error: "Not an email address"})
	input := TextInput(InputProps{ID: "email", Name: "email", Type: "email", Value: "x", Invalid: true})
	got := html(t, templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		return field.Render(templ.WithChildren(ctx, input), w)
	}))
	has(t, got, `<label class="c-field__label" for="email">`, "Optional", `class="c-input c-input--invalid"`,
		`type="email"`, `aria-invalid="true"`, `aria-describedby="email-error"`, `id="email-error"`, "c-inline--danger", "Not an email address")
	if strings.Contains(got, "c-field__hint") {
		t.Error("an error replaces the hint")
	}
}

func TestSelectAndSegmented(t *testing.T) {
	opts := []Option{{"en", "English"}, {"fr", "Français"}}
	has(t, html(t, Select(SelectProps{ID: "l", Name: "l", Options: opts, Selected: "fr"})), `<option value="fr" selected>`, "c-input--select")
	has(t, html(t, Segmented(SegmentedProps{ID: "l", Name: "locale", Options: opts, Selected: "en"})),
		`role="radiogroup"`, `value="en" checked`, `value="fr">`)
}

func TestToggleCard(t *testing.T) {
	on := html(t, ToggleCard(ToggleCardProps{Title: "Money", Body: "Fees", Foot: "Needs Students",
		Toggle: ToggleProps{ID: "m-money", Name: "groups", Value: "money", Checked: true, Label: "Money"}}))
	has(t, on, `class="c-togglecard"`, `role="switch"`, `value="money"`, " checked", "Needs Students")
	off := html(t, ToggleCard(ToggleCardProps{Title: "Halls", Toggle: ToggleProps{ID: "m-halls", Name: "groups", Value: "halls"}}))
	has(t, off, "c-togglecard--off")
}

func TestAlertAndInline(t *testing.T) {
	has(t, html(t, Alert(AlertProps{Tone: Danger, Title: "One thing to fix", Body: "Add a contact email", Action: "Fix it", Href: "/setup/identity", Role: "alert"})),
		`class="c-alert c-alert--danger"`, `role="alert"`, "c-badge--md", `href="/setup/identity"`, "Fix it")
	has(t, html(t, Inline(InlineProps{Tone: Success, Text: "Saved"})), "c-inline--success", "c-badge--xs", "Saved")
	has(t, html(t, Note("Turning off Students also turns off Money")), `class="c-note"`)
}

func TestStepper(t *testing.T) {
	got := html(t, Stepper("Set-up steps", []Step{
		{Number: 1, Title: "Welcome", Sub: "Highlands · HU", State: StepDone, Href: "/setup/welcome"},
		{Number: 2, Title: "Identity", Sub: "Contact email missing", State: StepError, Href: "/setup/identity"},
		{Number: 3, Title: "Campuses", Sub: "Where you teach", State: StepCurrent, Href: "/setup/campuses"},
		{Number: 4, Title: "IDs", Sub: "Matricule", State: StepTodo},
	}))
	has(t, got, `aria-label="Set-up steps"`, `<a class="c-step c-step--done" href="/setup/welcome">`, "c-step--error",
		`aria-current="step"`, `<span class="c-step c-step--todo">`, ">4<")
	if strings.Contains(got, `href="/setup/campuses"`) {
		t.Error("the current step is not a link")
	}
}

func TestSummary(t *testing.T) {
	has(t, html(t, Summary([]SummaryRow{
		{Label: "University", Value: "Highlands · HU", Edit: "Edit", Href: "/setup/welcome"},
		{Label: "IDs", Value: "HU25-CS-0142", Mono: true, Detail: "2025/2026 · XAF"},
		{Label: "Identity", Value: "Université", Error: "Contact email is missing"},
	})), "<dl", "c-summary__row--error", `class="c-mono"`, "2025/2026", `href="/setup/welcome"`)
}
