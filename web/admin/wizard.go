package admin

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/institution"
	"unisys/internal/foundation/module"
	"unisys/internal/foundation/setup"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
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
			ws.Progress, err = h.d.Setup.Get(ctx)
		}
	} else {
		ws.Progress, err = h.d.Setup.Get(ctx)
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

// fieldErrors turns a validation error into messages by field; nil if it isn't about a field.
func fieldErrors(locale string, err error) map[string]string {
	var e *apperr.Error
	if !errors.As(err, &e) {
		return nil
	}
	field, _ := e.Params["field"].(string)
	switch e.Code {
	case "institution.matricule_format_invalid", "institution.matricule_format_locked":
		field = "matriculeFormat"
	case "setup.invalid_year":
		field = "firstYear"
	case "campus.invalid_code", "campus.code_taken":
		field = "name"
	case "campus.invalid_time_zone":
		field = "timeZone"
	}
	if field == "" {
		return nil
	}
	return map[string]string{field: message(locale, err)}
}

// message is the text for an error in the page's language.
func message(locale string, err error) string {
	var e *apperr.Error
	if errors.As(err, &e) && e.Code == "module.group_needs" { // "Money needs Students. Switch it on too."
		g, _ := e.Params["group"].(string)
		var needs []string
		if ns, ok := e.Params["needs"].([]string); ok {
			for _, n := range ns {
				needs = append(needs, i18n.T(locale, "web.setup.modules."+n))
			}
		}
		return strings.NewReplacer("{group}", i18n.T(locale, "web.setup.modules."+g),
			"{needs}", strings.Join(needs, i18n.T(locale, "web.and"))).Replace(i18n.T(locale, "web.setup.modules.needs_error"))
	}
	if errors.As(err, &e) {
		if f, ok := e.Params["field"].(string); ok {
			if s := i18n.T(locale, "web.setup.invalid."+f); s != "web.setup.invalid."+f {
				return s
			}
		}
		if s := i18n.T(locale, string(e.Code)); s != string(e.Code) {
			return s
		}
	}
	return i18n.T(locale, "web.setup.problem.failed")
}

func errText(locale string, err error) string {
	if err == nil {
		return ""
	}
	return message(locale, err)
}

func join(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

func count(tmpl string, n int) string { return strings.ReplaceAll(tmpl, "{n}", strconv.Itoa(n)) }

// preview is the live matricule preview on step 4.
type preview struct {
	Format  string
	Samples []string
	Err     string
}
