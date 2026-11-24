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

// A bilingual field is one label over two tagged inputs, never a heading per language.
func TestLangField(t *testing.T) {
	got := html(t, LangField(LangFieldProps{Label: "Title", Hint: "Write in either language", MaxLength: 120,
		EN: LangText{ID: "titleEn", Name: "titleEn", Value: "Hello"}, FR: LangText{ID: "titleFr", Name: "titleFr"}}))
	has(t, got, `<label class="c-field__label" for="titleEn">`, `class="c-input__tag" aria-hidden="true">EN<`, `>FR<`,
		`lang="en"`, `lang="fr"`, `aria-label="Title (FR)"`, `aria-describedby="titleEn-hint"`, `id="titleEn-hint"`, `maxlength="120"`)
	if strings.Contains(got, "<legend") || strings.Contains(got, "<fieldset") {
		t.Errorf("a LangField has no legend:\n%s", got)
	}

	got = html(t, LangField(LangFieldProps{Label: "Message", Lines: 5, Error: "Write in at least one language",
		EN: LangText{ID: "bodyEn", Name: "bodyEn", Invalid: true}, FR: LangText{ID: "bodyFr", Name: "bodyFr", Invalid: true}}))
	has(t, got, "<textarea", `rows="5"`, `class="c-input c-input--area c-input--invalid"`, `id="bodyEn-error"`)
	if n := strings.Count(got, `aria-describedby="bodyEn-error"`); n != 2 {
		t.Errorf("both inputs should point to the one error, got %d", n)
	}
	if strings.Contains(got, "bodyFr-error") {
		t.Errorf("the French input points to an error that doesn't exist:\n%s", got)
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

func TestShellAndHeader(t *testing.T) {
	got := html(t, Shell(ShellProps{Brand: "UBA", Initials: "EF", Title: "Setup", Tag: "Admin",
		Zones: []RailZone{{Label: "Admin", Items: []RailItem{{Label: "Setup", Icon: IconSetup, Href: "/admin/roles", Active: true}, {Label: "Halls", Icon: IconHalls}}}},
		Groups: []NavGroup{{Label: "People & access", Items: []NavItem{{Label: "Roles", Icon: IconShield, Href: "/admin/roles", Count: "20", Active: true},
			{Label: "Audit log", Icon: IconClock}}}}}))
	has(t, got, `class="c-rail__item c-rail__item--active" href="/admin/roles" aria-current="page"`, "c-rail__item--soon",
		`class="c-panel__item c-panel__item--active"`, ">20<", `class="c-panel__item c-panel__item--soon" aria-disabled="true"`, `<main class="c-page"`)
	has(t, html(t, PageHeader(PageHeaderProps{Icon: IconSetup, Title: "Roles", Tag: "System role",
		Crumbs: []Crumb{{Label: "Setup", Href: "/admin/roles"}, {Label: "Roles"}}})),
		`<a href="/admin/roles">Setup</a>`, `<span aria-current="page">Roles</span>`, "<h1", "System role")
}

func TestTabsTableAndMarks(t *testing.T) {
	has(t, html(t, UnderlineTabs("Roles", []Tab{{Label: "Roles", Href: "/r", Active: true}, {Label: "Duties", Href: "/d", Count: "7", Tone: Danger}})),
		`class="c-tabs__tab c-tabs__tab--active" href="/r" aria-current="page"`, "c-count--danger", ">7<")
	has(t, html(t, FilterTabs("Show", []Tab{{Label: "All", Href: "/", Count: "20", Active: true}})), "c-count--selected")
	has(t, html(t, Search(SearchProps{Action: "/admin/roles", Value: "dean", Placeholder: "Search roles", Hidden: map[string]string{"show": "held"}})),
		`method="get"`, `value="dean"`, `name="show" value="held"`)
	has(t, html(t, Mark(MarkAllowed, "Edit: Allowed")), "c-mark--allowed", `aria-label="Edit: Allowed"`)
	has(t, html(t, Mark(MarkNA, "n/a")), "c-mark--na", "—")
	has(t, html(t, Avatar(AvatarProps{Initials: "HD", Tone: "teal", Size: "lg"})), "c-avatar--teal", "c-avatar--lg", ">HD<")
	has(t, html(t, Status("Active", Success)), "c-status--success", ">Active<")
}

func TestOverlays(t *testing.T) {
	has(t, html(t, Drawer(DrawerProps{ID: "assign", Title: "Assign a role", CloseURL: "/admin/scopes", CloseLbl: "Close"})),
		`role="dialog"`, `aria-modal="true"`, `aria-labelledby="assign-title"`, `href="/admin/scopes"`, "c-scrim--drawer")
	has(t, html(t, Dialog(DialogProps{ID: "revoke", Title: "End role?", CloseURL: "/x", Danger: true})),
		`role="alertdialog"`, "c-dialog__icon", "c-scrim--dialog")
	has(t, html(t, EmptyState(EmptyStateProps{Icon: IconLock, Title: "Locked", Body: "Ask"})), "c-empty", "Locked")
}

func TestDashboardKit(t *testing.T) {
	got := html(t, Glance(GlanceProps{Title: "University at a glance", Meta: "2026/27", Hide: "Hide", Show: "Show", Figures: []Figure{
		{Label: "Students", Value: "11,902", Note: "6 faculties"},
		{Label: "Fees collected", Value: "71%", Unit: "of 3.12 bn", Bars: []Bar{{Percent: 71}, {Percent: 12, Light: true}}, Note: "212 on hold", NoteTone: Danger},
		{Label: "Pass rate", Value: "—", Note: "Comes with results", Soon: true}}}))
	has(t, got, `<details class="c-glance" open>`, "University at a glance", "11,902", "c-figure__bar c-figure__bar--70",
		"c-figure__bar c-figure__bar--10 c-figure__bar--light", "c-figure__note c-figure__note--danger", `class="c-figure c-figure--soon"`)

	got = html(t, ListCard(ListCardProps{Title: "Waiting on you", Count: "2", Sub: "2 to decide", Action: "Open Inbox"}))
	has(t, got, "Waiting on you", `class="c-listcard__count">2<`, `c-listcard__action c-listcard__action--soon" aria-disabled="true"`)
	has(t, html(t, ListCard(ListCardProps{Title: "Deadlines", Action: "Calendar", Href: "/calendar"})), `<a class="c-listcard__action" href="/calendar">`)

	got = html(t, TaskRow(TaskRowProps{Icon: IconAcademics, Tint: "lilac", Title: "Confirm Dean", Sub: "Ernest Tita", Href: "/admin/structure/x",
		Due: "2 days over", DueTone: Danger, Flag: Danger}))
	has(t, got, `class="c-task c-task--danger" href="/admin/structure/x"`, "c-task__icon--lilac", `class="c-due c-due--danger"`, "2 days over")
	has(t, html(t, DuePill("New", "")), `class="c-due c-due--neutral"`)

	has(t, html(t, DateRow(DateRowProps{Month: "NOV", Day: "30", Title: "CA entry closes", Sub: "Today", Urgent: true})),
		`class="c-daterow c-daterow--urgent"`, ">NOV<", ">30<", "CA entry closes")
	has(t, html(t, ListEmpty(IconCheck, "All caught up", "Nothing waits")), "All caught up", "Nothing waits")
}

func TestShellWithoutPanel(t *testing.T) {
	got := html(t, Shell(ShellProps{Brand: "UBA", Zones: []RailZone{{Items: []RailItem{{Label: "Home", Icon: IconHome, Href: "/home", Active: true}}}}}))
	has(t, got, `href="/home" aria-current="page"`, `<main class="c-page"`)
	if strings.Contains(got, "c-panel") {
		t.Errorf("Home has no context panel:\n%s", got)
	}
}

// A rail item can carry a count (the Inbox); without one there is no badge.
func TestRailBadge(t *testing.T) {
	got := html(t, Shell(ShellProps{Brand: "UBA", Zones: []RailZone{{Items: []RailItem{
		{Label: "Inbox", Icon: IconInbox, Href: "/admin/inbox", Badge: "12"}, {Label: "Home", Icon: IconHome, Href: "/home"}}}}}))
	has(t, got, `<span class="c-rail__badge">12</span>`)
	if strings.Count(got, "c-rail__badge") != 1 {
		t.Errorf("one badge only:\n%s", got)
	}
}
