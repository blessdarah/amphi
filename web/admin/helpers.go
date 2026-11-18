package admin

import (
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/foundation/module"
	"unisys/internal/foundation/setup"
	"unisys/web"
	c "unisys/web/components"
)

// render shows step ws.Step with the form f (values and errors after a failed save).
func (h *handlers) render(w http.ResponseWriter, r *http.Request, status int, ws wizard, f form) {
	if ws.Step == setup.StepCampuses && !f.posted() {
		q := r.URL.Query()
		if id, err := uuid.Parse(q.Get("edit")); err == nil {
			f.editing = id
		}
		f.adding = q.Get("add") == "1"
	}
	slug := slugOf(ws.Step)
	v := web.NewView(r, "web.setup.step."+slug+".title")
	switch ws.Step {
	case setup.StepWelcome:
		web.Render(w, r, status, v, welcomeStep(v, ws, f))
	case setup.StepIdentity:
		web.Render(w, r, status, v, identityStep(v, ws, f))
	case setup.StepCampuses:
		web.Render(w, r, status, v, campusesStep(v, ws, f))
	case setup.StepIDs:
		format := f.value("matriculeFormat", or(ws.Profile.MatriculeFormat, ws.Profile.Acronym+"{YY}-{FAC}-{SEQ:4}"))
		norm, samples, err := h.d.Institution.PreviewMatricule(r.Context(), format, "CS", "")
		ws.Preview = preview{Format: norm, Samples: samples, Err: errText(ws.Locale, err)}
		web.Render(w, r, status, v, idsStep(v, ws, f))
	case setup.StepModules:
		web.Render(w, r, status, v, modulesStep(v, ws, f))
	default:
		web.Render(w, r, status, v, reviewStep(v, ws, f))
	}
}

// strconvReplace replaces {placeholders}: pairs of old, new.
func strconvReplace(s string, pairs ...string) string {
	return strings.NewReplacer(pairs...).Replace(s)
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func options(values []string) []c.Option {
	out := make([]c.Option, 0, len(values))
	for _, v := range values {
		out = append(out, c.Option{Value: v, Label: v})
	}
	return out
}

// countries offered in step 2: Cameroon first, then CEMAC and neighbours.
func countries(v web.View) []c.Option {
	codes := []string{"CM", "CF", "CG", "GA", "GQ", "TD", "NG"}
	out := make([]c.Option, 0, len(codes))
	for _, code := range codes {
		out = append(out, c.Option{Value: code, Label: v.T("web.country." + code)})
	}
	return out
}

// regions of Cameroon, in their usual order; "" when not chosen.
func regions(v web.View) []c.Option {
	keys := []string{"adamawa", "centre", "east", "far_north", "littoral", "north", "north_west", "south", "south_west", "west"}
	out := []c.Option{{Value: "", Label: v.T("web.setup.identity.region_pick")}}
	for _, k := range keys {
		name := v.T("web.region." + k)
		out = append(out, c.Option{Value: name, Label: name})
	}
	return out
}

func timeZones() []c.Option {
	return []c.Option{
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
func reviewRows(v web.View, ws wizard) []c.SummaryRow {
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
	return []c.SummaryRow{
		{Label: v.T("web.setup.step.welcome.title"), Value: join(" · ", p.NameEN, p.Acronym, lang), Error: issues[setup.StepWelcome], Edit: edit, Href: stepPath(setup.StepWelcome)},
		{Label: v.T("web.setup.step.identity.title"), Value: join(" · ", p.NameFR, where), Error: issues[setup.StepIdentity], Edit: edit, Href: stepPath(setup.StepIdentity)},
		{Label: v.T("web.setup.step.campuses.title"), Value: strings.Join(campuses, " · "), Error: issues[setup.StepCampuses], Edit: edit, Href: stepPath(setup.StepCampuses)},
		{Label: v.T("web.setup.step.ids.title"), Value: ws.Sample, Mono: true, Detail: join(" · ", ws.Progress.FirstYear, p.Currency, p.TimeZone),
			Error: issues[setup.StepIDs], Edit: edit, Href: stepPath(setup.StepIDs)},
		{Label: v.T("web.setup.step.modules.title"), Value: mods, Edit: edit, Href: stepPath(setup.StepModules)},
	}
}
