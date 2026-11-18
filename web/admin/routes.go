// Package admin is the staff area of the web app. For now it is the set-up wizard (A-01, Paper
// P0-01): the first administrator gives a new school its name, identity, campuses, conventions
// and modules, step by step, through the same services as /v1.
package admin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/institution"
	"unisys/internal/foundation/module"
	"unisys/internal/foundation/setup"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/clock"
	"unisys/web"
)

// Deps are the services the admin pages call.
type Deps struct {
	Institution *institution.Service
	Campuses    *campus.Service
	Modules     *module.Service
	Setup       *setup.Service
	Clock       clock.Clock
}

// Pages adds the admin pages to the web app.
func Pages(d Deps) web.Area {
	h := &handlers{d: d}
	return func(mux *http.ServeMux) {
		mux.HandleFunc("GET /institution/logo", h.logo)

		mux.HandleFunc("GET /setup", web.RequireUser(h.start))
		mux.HandleFunc("GET /setup/resume", web.RequireUser(h.resume))
		mux.HandleFunc("GET /setup/done", web.RequireUser(h.done))
		mux.HandleFunc("POST /setup/exit", web.RequireUser(h.exit))
		for _, s := range stepList {
			mux.HandleFunc("GET /setup/"+s.slug, web.RequireUser(h.step(s.n)))
			mux.HandleFunc("POST /setup/"+s.slug, web.RequireUser(h.save(s.n)))
		}
		mux.HandleFunc("POST /setup/identity/logo", web.RequireUser(h.uploadLogo))
		mux.HandleFunc("POST /setup/campuses/add", web.RequireUser(h.addCampus))
		mux.HandleFunc("POST /setup/campuses/{id}/edit", web.RequireUser(h.editCampus))
		mux.HandleFunc("POST /setup/campuses/{id}/main", web.RequireUser(h.mainCampus))
		mux.HandleFunc("GET /setup/ids/preview", web.RequireUser(h.previewMatricule))
	}
}

type handlers struct{ d Deps }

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

// ---------- entry ----------

// start sends the administrator to the right place: done, resume, or the step reached.
func (h *handlers) start(w http.ResponseWriter, r *http.Request) {
	p, err := h.d.Setup.Get(r.Context())
	if err != nil {
		h.problem(w, r, err)
		return
	}
	switch {
	case p.FinishedAt != nil:
		redirect(w, r, "/setup/done")
	case p.Reached > setup.StepWelcome:
		redirect(w, r, "/setup/resume")
	default:
		redirect(w, r, stepPath(setup.StepWelcome))
	}
}

func (h *handlers) resume(w http.ResponseWriter, r *http.Request) {
	ws, err := h.load(r.Context(), setup.StepWelcome, false)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	if ws.Progress.FinishedAt != nil {
		redirect(w, r, "/setup/done")
		return
	}
	ws.Step, ws.Stopped = ws.Progress.Reached, true
	v := web.NewView(r, "web.setup.resume.title")
	web.Render(w, r, http.StatusOK, v, resumePage(v, ws))
}

func (h *handlers) done(w http.ResponseWriter, r *http.Request) {
	ws, err := h.load(r.Context(), setup.Finished, false)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	if ws.Progress.FinishedAt == nil {
		redirect(w, r, "/setup")
		return
	}
	v := web.NewView(r, "web.setup.done.title")
	web.Render(w, r, http.StatusOK, v, donePage(v, ws))
}

// exit is "Save and exit": the lock goes, and the administrator leaves the wizard.
func (h *handlers) exit(w http.ResponseWriter, r *http.Request) {
	if _, err := h.d.Setup.Exit(r.Context()); err != nil {
		h.problem(w, r, err)
		return
	}
	redirect(w, r, "/")
}

// ---------- steps ----------

// step shows one step, claiming the wizard for the caller. Someone else editing: resume page.
func (h *handlers) step(n int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ws, err := h.load(ctx, n, true)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		if ws.Progress.FinishedAt != nil && n != setup.StepReview {
			redirect(w, r, "/setup/review")
			return
		}
		if n > ws.Progress.Reached { // can't skip ahead
			redirect(w, r, stepPath(ws.Progress.Reached))
			return
		}
		h.render(w, r, http.StatusOK, ws, form{})
	}
}

// save handles a step's form: do=next saves and goes on, do=back goes back,
// do=exit saves what is valid and leaves.
func (h *handlers) save(n int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if err := r.ParseForm(); err != nil {
			h.problem(w, r, err)
			return
		}
		action := r.PostFormValue("do")
		if action == "back" {
			redirect(w, r, stepPath(max(n-1, setup.StepWelcome)))
			return
		}
		ws, err := h.load(ctx, n, true)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		f := formFrom(r)
		if err := h.apply(ctx, n, ws, f); err != nil {
			f.errs = fieldErrors(ws.Locale, err)
			if f.errs == nil {
				f.alert = message(ws.Locale, err)
			}
			if ws, err = h.load(ctx, n, false); err != nil {
				h.problem(w, r, err)
				return
			}
			h.render(w, r, http.StatusUnprocessableEntity, ws, f)
			return
		}
		if n == setup.StepReview {
			redirect(w, r, "/setup/done")
			return
		}
		if _, err := h.d.Setup.Saved(ctx, n); err != nil {
			h.problem(w, r, err)
			return
		}
		if action == "exit" {
			h.exit(w, r)
			return
		}
		redirect(w, r, stepPath(n+1))
	}
}

// apply saves one step's form through the services.
func (h *handlers) apply(ctx context.Context, n int, ws wizard, f form) error {
	inst := h.d.Institution
	str := func(k string) *string { // a field not posted is left as it is
		if _, ok := f.values[k]; !ok {
			return nil
		}
		s := f.get(k)
		return &s
	}
	switch n {
	case setup.StepWelcome:
		_, err := inst.Update(ctx, ws.Profile.Version, institution.Changes{
			NameEN: str("nameEn"), Acronym: str("acronym"), Locale: str("defaultLocale")})
		return ignoreNoChanges(err)
	case setup.StepIdentity:
		phone := str("phone")
		if phone != nil {
			if p := strings.TrimSpace(*phone); p != "" && !strings.HasPrefix(p, "+") {
				p = "+237 " + p
				phone = &p
			}
		}
		_, err := inst.Update(ctx, ws.Profile.Version, institution.Changes{
			NameEN: str("nameEn"), NameFR: str("nameFr"), Motto: str("motto"), Country: str("country"),
			Region: str("region"), Email: str("email"), Phone: phone})
		return ignoreNoChanges(err)
	case setup.StepCampuses:
		if len(ws.Campuses) == 0 {
			return &apperr.Error{Code: "web.setup.campuses.none", Status: 422}
		}
		return nil
	case setup.StepIDs:
		_, err := inst.Update(ctx, ws.Profile.Version, institution.Changes{
			MatriculeFormat: str("matriculeFormat"), Currency: str("currency"), TimeZone: str("timeZone")})
		if err = ignoreNoChanges(err); err != nil {
			return err
		}
		_, err = h.d.Setup.SetFirstYear(ctx, f.get("firstYear"))
		return err
	case setup.StepModules:
		_, err := h.d.Modules.SetGroups(ctx, f.all("groups"), "set-up wizard")
		return err
	case setup.StepReview:
		if issues := reviewIssues(ws); len(issues) > 0 {
			return &apperr.Error{Code: "web.setup.review.fix", Status: 422}
		}
		_, err := h.d.Setup.Finish(ctx)
		return err
	}
	return nil
}

func ignoreNoChanges(err error) error {
	if errors.Is(err, institution.ErrNoChanges) {
		return nil
	}
	return err
}

// ---------- step 2: logo ----------

func (h *handlers) uploadLogo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	r.Body = http.MaxBytesReader(w, r.Body, institution.MaxLogoBytes+64<<10)
	var f form
	file, hdr, err := r.FormFile("logo")
	if err == nil {
		defer func() { _ = file.Close() }()
		var b []byte
		if b, err = io.ReadAll(io.LimitReader(file, institution.MaxLogoBytes+1)); err == nil {
			_, err = h.d.Institution.SetLogo(ctx, institution.Logo{FileName: hdr.Filename, Bytes: b})
		}
	} else {
		err = institution.ErrLogoType
	}
	ws, lerr := h.load(ctx, setup.StepIdentity, true)
	if lerr != nil {
		h.problem(w, r, lerr)
		return
	}
	if err != nil {
		f.errs = map[string]string{"logo": message(ws.Locale, err)}
		if r.Header.Get("HX-Request") == "true" {
			v := web.NewView(r, "web.setup.identity.title")
			web.Render(w, r, http.StatusUnprocessableEntity, v, logoCard(v, ws, f))
			return
		}
		h.render(w, r, http.StatusUnprocessableEntity, ws, f)
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		v := web.NewView(r, "web.setup.identity.title")
		web.Render(w, r, http.StatusOK, v, logoCard(v, ws, f))
		return
	}
	redirect(w, r, "/setup/identity")
}

// logo serves the school's logo to anyone: it is on public pages.
func (h *handlers) logo(w http.ResponseWriter, r *http.Request) {
	l, err := h.d.Institution.Logo(r.Context())
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", l.ContentType)
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("ETag", `"`+hexs(l.SHA256[:8])+`"`)
	if r.Header.Get("If-None-Match") == `"`+hexs(l.SHA256[:8])+`"` {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(l.Bytes)
}

// ---------- step 3: campuses ----------

func (h *handlers) addCampus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	f := formFrom(r)
	ws, err := h.load(ctx, setup.StepCampuses, true)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	name, town := strings.TrimSpace(f.get("name")), strings.TrimSpace(f.get("town"))
	var errs map[string]string
	if name == "" {
		errs = map[string]string{"name": ws.T("web.setup.campuses.name_required")}
	}
	if town == "" {
		if errs == nil {
			errs = map[string]string{}
		}
		errs["town"] = ws.T("web.setup.campuses.town_required")
	}
	if errs == nil {
		_, err = h.d.Campuses.Create(ctx, campusCode(name, ws.Campuses), campus.Input{NameEN: name, NameFR: name, Town: town})
		if err != nil {
			errs = fieldErrors(ws.Locale, err)
			if errs == nil {
				errs = map[string]string{"name": message(ws.Locale, err)}
			}
		}
	}
	if errs != nil {
		f.errs = errs
		f.adding = true
		h.render(w, r, http.StatusUnprocessableEntity, ws, f)
		return
	}
	redirect(w, r, "/setup/campuses")
}

func (h *handlers) editCampus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	f := formFrom(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	version, _ := strconv.Atoi(f.get("version"))
	name, town := strings.TrimSpace(f.get("name")), strings.TrimSpace(f.get("town"))
	if _, err := h.d.Campuses.Edit(ctx, id, version, &name, nil, &town, nil); err != nil {
		ws, lerr := h.load(ctx, setup.StepCampuses, true)
		if lerr != nil {
			h.problem(w, r, lerr)
			return
		}
		f.errs = fieldErrors(ws.Locale, err)
		if f.errs == nil {
			f.errs = map[string]string{"name": message(ws.Locale, err)}
		}
		f.editing = id
		h.render(w, r, http.StatusUnprocessableEntity, ws, f)
		return
	}
	redirect(w, r, "/setup/campuses")
}

func (h *handlers) mainCampus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	if _, err := h.d.Campuses.MakeMain(ctx, id, version); err != nil {
		h.problem(w, r, err)
		return
	}
	redirect(w, r, "/setup/campuses")
}

// campusCode makes a code from the name: the first word's letters and digits, upper-cased (at
// most 8), made unique with a number. "Ndop annex" → NDOP; a second "Ndop campus" → NDOP2.
func campusCode(name string, existing []campus.Campus) string {
	var b strings.Builder
	for _, c := range strings.ToUpper(strings.TrimSpace(name)) {
		if c == ' ' && b.Len() >= 2 {
			break
		}
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9' && b.Len() > 0) {
			b.WriteRune(c)
		}
		if b.Len() == 8 {
			break
		}
	}
	base := b.String()
	if len(base) < 2 {
		base = "CAMPUS"
	}
	taken := func(code string) bool {
		return slices.ContainsFunc(existing, func(c campus.Campus) bool { return c.Code == code })
	}
	code := base
	for i := 2; taken(code); i++ {
		code = base + strconv.Itoa(i)
	}
	return code
}

// ---------- step 4: matricule preview ----------

func (h *handlers) previewMatricule(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.setup.ids.title")
	format := r.URL.Query().Get("matriculeFormat")
	norm, samples, err := h.d.Institution.PreviewMatricule(ctx, format, "CS", "")
	web.Render(w, r, http.StatusOK, v, matriculePreview(v, preview{Format: norm, Samples: samples, Err: errText(v.Locale, err)}))
}

// ---------- shared ----------

// problem shows an error that stops the page: no right to set up (403), someone else editing,
// or a failure.
func (h *handlers) problem(w http.ResponseWriter, r *http.Request, err error) {
	var e *apperr.Error
	status := http.StatusInternalServerError
	if errors.As(err, &e) {
		status = e.Status
	}
	if e != nil && e.Code == "setup.locked" {
		redirect(w, r, "/setup/resume")
		return
	}
	v := web.NewView(r, "web.setup.problem.title")
	web.Render(w, r, status, v, problemPage(v, status, message(v.Locale, err)))
}

func redirect(w http.ResponseWriter, r *http.Request, to string) {
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Boosted") != "true" {
		w.Header().Set("HX-Redirect", to)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func hexs(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(b)*2)
	for _, c := range b {
		out = append(out, digits[c>>4], digits[c&0xF])
	}
	return string(out)
}
