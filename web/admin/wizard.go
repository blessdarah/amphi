package admin

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/institution"
	"unisys/internal/foundation/module"
	"unisys/internal/foundation/setup"
	"unisys/internal/platform/i18n"
	"unisys/web"
	"unisys/web/components"
)

// wizard is everything a wizard page shows: the progress and what the steps have saved.
type wizard struct {
	Step     int
	Stopped  bool // the resume page: Step is where the administrator stopped
	Locale   string
	Progress setup.Progress
	Profile  institution.Profile
	Campuses []campus.Campus // active, main first
	Groups   []module.GroupSetting
	Years    []string
	Sample   string // a sample matricule for the saved format, e.g. HU26-CS-0142
	HasLogo  bool
	Preview  preview // step 4: the matricule format as shown in the field
	Now      time.Time
}

func (ws wizard) T(key string) string { return i18n.T(ws.Locale, key) }

// load reads what the wizard shows. claim: take the edit lock first (opening a step).
func (h *handlers) load(ctx context.Context, step int, claim bool) (wizard, error) {
	ws := wizard{Step: step, Locale: i18n.LocaleFrom(ctx), Now: h.d.Clock.Now()}
	var err error
	if claim {
		ws.Progress, err = h.d.Setup.Open(ctx)
		if errors.Is(err, setup.ErrFinished) {
			ws.Progress, err = h.d.Setup.GetProgress(ctx)
		}
	} else {
		ws.Progress, err = h.d.Setup.GetProgress(ctx)
	}
	if err != nil {
		return wizard{}, err
	}
	v, err := h.d.Institution.Get(ctx)
	if err != nil {
		return wizard{}, err
	}
	ws.Profile = v.Profile
	active := campus.StatusActive
	if ws.Campuses, err = h.d.Campuses.List(ctx, &active); err != nil {
		return wizard{}, err
	}
	if ws.Groups, err = h.d.Modules.Groups(ctx); err != nil {
		return wizard{}, err
	}
	if _, err := h.d.Institution.Logo(ctx); err == nil {
		ws.HasLogo = true
	}
	if ws.Profile.MatriculeFormat != "" {
		if _, s, err := h.d.Institution.PreviewMatricule(ctx, ws.Profile.MatriculeFormat, "CS", ""); err == nil && len(s) > 2 {
			ws.Sample = s[2]
		}
	}
	tz := time.Local
	if l, err := time.LoadLocation(ws.Profile.TimeZone); err == nil {
		tz = l
	}
	ws.Years = setup.YearChoices(ws.Now.In(tz))
	return ws, nil
}

// steps is the step panel: done, current, to do, or (on review) with something to fix.
func (ws wizard) steps() []components.Step {
	issues := map[int]string{}
	if ws.Step == setup.StepReview || ws.Progress.Reached > setup.StepReview {
		for _, i := range reviewIssues(ws) {
			if _, ok := issues[i.Step]; !ok {
				issues[i.Step] = ws.T(i.Short)
			}
		}
	}
	out := make([]components.Step, 0, len(stepList))
	for _, s := range stepList {
		st := components.Step{Number: s.n, Title: ws.T("web.setup.step." + s.slug + ".title"),
			Sub: ws.T("web.setup.step." + s.slug + ".sub"), State: components.StepTodo}
		if s.n <= ws.Progress.Reached {
			st.Href = stepPath(s.n)
		}
		switch {
		case s.n == ws.Step:
			st.State = components.StepCurrent
			if ws.Stopped {
				st.Sub = ws.T("web.setup.step.stopped")
			}
		case issues[s.n] != "":
			st.State, st.Sub = components.StepError, issues[s.n]
		case ws.Progress.Done(s.n):
			st.State = components.StepDone
			st.Sub, st.Mono = ws.doneSummary(s.n)
		}
		out = append(out, st)
	}
	return out
}

// doneSummary is what a saved step shows under its title.
func (ws wizard) doneSummary(step int) (string, bool) {
	p := ws.Profile
	switch step {
	case setup.StepWelcome:
		return join(" · ", p.NameEN, p.Acronym), false
	case setup.StepIdentity:
		if ws.HasLogo {
			return ws.T("web.setup.step.identity.done_logo"), false
		}
		return ws.T("web.setup.step.identity.done"), false
	case setup.StepCampuses:
		return count(ws.T("web.setup.step.campuses.done"), len(ws.Campuses)), false
	case setup.StepIDs:
		if ws.Sample != "" {
			return ws.Sample, true
		}
	case setup.StepModules:
		on := 0
		for _, g := range ws.Groups {
			if g.On {
				on++
			}
		}
		return strings.NewReplacer("{on}", strconv.Itoa(on), "{all}", strconv.Itoa(len(ws.Groups))).
			Replace(ws.T("web.setup.step.modules.done")), false
	case setup.StepReview:
		if f := ws.Progress.FinishedAt; f != nil {
			return ws.T("web.setup.step.review.done") + " " + ws.date(*f), false
		}
	}
	return ws.T("web.setup.step." + slugOf(step) + ".sub"), false
}

func (ws wizard) date(t time.Time) string {
	if l, err := time.LoadLocation(ws.Profile.TimeZone); err == nil {
		t = t.In(l)
	}
	months := strings.Split(ws.T("web.months_short"), ",")
	m := t.Format("Jan")
	if len(months) == 12 {
		m = months[t.Month()-1]
	}
	return strconv.Itoa(t.Day()) + " " + m + ", " + t.Format("15:04")
}

// issue is something the review says to fix before finishing.
type issue struct {
	Step  int
	Short string // key: under the step in the panel
	Long  string // key: the review row
	Field string // the field to fix, for the link
}

// reviewIssues are what must be set before finishing set-up.
func reviewIssues(ws wizard) []issue {
	p := ws.Profile
	var out []issue
	add := func(step int, key, field string) {
		out = append(out, issue{Step: step, Short: "web.setup.issue." + key + ".short", Long: "web.setup.issue." + key, Field: field})
	}
	if p.Acronym == "" {
		add(setup.StepWelcome, "acronym", "acronym")
	}
	if p.Contact.Email == "" {
		add(setup.StepIdentity, "email", "email")
	}
	if len(ws.Campuses) == 0 {
		add(setup.StepCampuses, "campus", "")
	}
	if p.MatriculeFormat == "" {
		add(setup.StepIDs, "matricule", "matriculeFormat")
	}
	if ws.Progress.FirstYear == "" {
		add(setup.StepIDs, "year", "firstYear")
	}
	return out
}

// stepList is the wizard's six steps, by number.
var stepList = []struct {
	n    int
	slug string
}{
	{setup.StepWelcome, "welcome"}, {setup.StepIdentity, "identity"}, {setup.StepCampuses, "campuses"},
	{setup.StepIDs, "ids"}, {setup.StepModules, "modules"}, {setup.StepReview, "review"},
}

func slugOf(step int) string {
	for _, s := range stepList {
		if s.n == step {
			return s.slug
		}
	}
	return "review"
}

func stepPath(step int) string { return "/setup/" + slugOf(step) }

// ---------- forms ----------

// form is what was posted, with the errors to show next to the fields.
type form struct {
	values  map[string][]string
	errs    map[string]string // field → message
	alert   string            // an error not about one field
	adding  bool              // campuses: the add form stays open
	editing uuid.UUID         // campuses: the campus being edited
}

func formFrom(r *http.Request) form {
	_ = r.ParseForm()
	return form{values: r.PostForm}
}

func (f form) posted() bool { return f.values != nil }

func (f form) get(k string) string {
	if v := f.values[k]; len(v) > 0 {
		return v[0]
	}
	return ""
}

func (f form) all(k string) []string { return f.values[k] }

// value is what to show in a field: what was posted (after an error), else the saved value.
func (f form) value(k, saved string) string {
	if f.posted() {
		if _, ok := f.values[k]; ok {
			return f.get(k)
		}
	}
	return saved
}

func (f form) err(k string) string { return f.errs[k] }

// preview is the live matricule preview on step 4.
type preview struct {
	Format  string
	Samples []string
	Err     string
}

// ---------- page helpers (wizard.templ) ----------

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func options(values []string) []components.Option {
	out := make([]components.Option, 0, len(values))
	for _, v := range values {
		out = append(out, components.Option{Value: v, Label: v})
	}
	return out
}

// countries offered in step 2: Cameroon first, then CEMAC and neighbours.
func countries(v web.View) []components.Option {
	codes := []string{"CM", "CF", "CG", "GA", "GQ", "TD", "NG"}
	out := make([]components.Option, 0, len(codes))
	for _, code := range codes {
		out = append(out, components.Option{Value: code, Label: v.T("web.country." + code)})
	}
	return out
}

// regions of Cameroon, in their usual order; "" when not chosen.
func regions(v web.View) []components.Option {
	keys := []string{"adamawa", "centre", "east", "far_north", "littoral", "north", "north_west", "south", "south_west", "west"}
	out := []components.Option{{Value: "", Label: v.T("web.setup.identity.region_pick")}}
	for _, k := range keys {
		name := v.T("web.region." + k)
		out = append(out, components.Option{Value: name, Label: name})
	}
	return out
}

func timeZones() []components.Option {
	return []components.Option{
		{Value: "Africa/Douala", Label: "Africa/Douala · WAT, UTC+1"},
		{Value: "Africa/Lagos", Label: "Africa/Lagos · WAT, UTC+1"},
		{Value: "Africa/Libreville", Label: "Africa/Libreville · WAT, UTC+1"},
		{Value: "Africa/Ndjamena", Label: "Africa/Ndjamena · WAT, UTC+1"},
	}
}

// localPhone drops the +237 the field shows as a prefix.
func localPhone(p string) string { return strings.TrimSpace(strings.TrimPrefix(p, "+237")) }

func groupChecked(f form, g module.GroupSetting) bool {
	if g.Required {
		return g.Available
	}
	if f.posted() {
		return slices.Contains(f.all("groups"), g.ID)
	}
	return g.On
}

// groupFoot is the line under a module card: required, what it needs, or not licensed.
func groupFoot(v web.View, g module.GroupSetting) string {
	switch {
	case !g.Available:
		return v.T("web.setup.modules.not_licensed")
	case g.Required:
		return v.T("web.setup.modules.required")
	case len(g.Needs) > 0:
		names := make([]string, 0, len(g.Needs))
		for _, n := range g.Needs {
			names = append(names, v.T("web.setup.modules."+n))
		}
		return strings.ReplaceAll(v.T("web.setup.modules.needs"), "{groups}", strings.Join(names, v.T("web.and")))
	case g.ID == "reports":
		return v.T("web.setup.modules.uses_others")
	}
	return v.T("web.setup.modules.own")
}

// reviewRows is the review summary, one row per step; rows with an issue show it.
func reviewRows(v web.View, ws wizard) []components.SummaryRow {
	p := ws.Profile
	issues := map[int]string{}
	for _, i := range reviewIssues(ws) {
		if _, ok := issues[i.Step]; !ok {
			issues[i.Step] = v.T(i.Long + ".row")
		}
	}
	lang := v.T("web.setup.review.english_first")
	if p.Locale == "fr" {
		lang = v.T("web.setup.review.french_first")
	}
	var campuses []string
	for _, cp := range ws.Campuses {
		name := cp.NameEN + ", " + cp.Town
		if cp.IsMain {
			name += " (" + strings.ToLower(v.T("web.setup.campuses.main")) + ")"
		}
		campuses = append(campuses, name)
	}
	var on, off []string
	for _, g := range ws.Groups {
		if !g.Available {
			continue
		}
		if g.On {
			on = append(on, v.T("web.setup.modules."+g.ID))
		} else {
			off = append(off, v.T("web.setup.modules."+g.ID))
		}
	}
	mods := strings.Join(on, ", ")
	if len(off) > 0 {
		mods += " · " + strings.ReplaceAll(v.T("web.setup.review.off"), "{groups}", strings.Join(off, ", "))
	}
	where := join(", ", p.Region, v.T("web.country."+or(p.Country, "CM")))
	edit := v.T("web.edit")
	return []components.SummaryRow{
		{Label: v.T("web.setup.step.welcome.title"), Value: join(" · ", p.NameEN, p.Acronym, lang), Error: issues[setup.StepWelcome], Edit: edit, Href: stepPath(setup.StepWelcome)},
		{Label: v.T("web.setup.step.identity.title"), Value: join(" · ", p.NameFR, where), Error: issues[setup.StepIdentity], Edit: edit, Href: stepPath(setup.StepIdentity)},
		{Label: v.T("web.setup.step.campuses.title"), Value: strings.Join(campuses, " · "), Error: issues[setup.StepCampuses], Edit: edit, Href: stepPath(setup.StepCampuses)},
		{Label: v.T("web.setup.step.ids.title"), Value: ws.Sample, Mono: true, Detail: join(" · ", ws.Progress.FirstYear, p.Currency, p.TimeZone),
			Error: issues[setup.StepIDs], Edit: edit, Href: stepPath(setup.StepIDs)},
		{Label: v.T("web.setup.step.modules.title"), Value: mods, Edit: edit, Href: stepPath(setup.StepModules)},
	}
}
