package admin

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/foundation/institution"
	"unisys/internal/foundation/setup"
	"unisys/internal/platform/apperr"
	"unisys/web"
)

// The set-up wizard's handlers (A-01, Paper P0-01): where to start, each step's page and form,
// and the matricule preview. The page state and forms are in wizard.go, the pages in wizard.templ.

// ---------- entry ----------

// start sends the administrator to the right place: done, resume, or the step reached.
func (h *handlers) start(w http.ResponseWriter, r *http.Request) {
	p, err := h.d.Setup.GetProgress(r.Context())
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

// ---------- step 4: matricule preview ----------

func (h *handlers) previewMatricule(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.setup.ids.title")
	format := r.URL.Query().Get("matriculeFormat")
	norm, samples, err := h.d.Institution.PreviewMatricule(ctx, format, "CS", "")
	web.Render(w, r, http.StatusOK, v,
		matriculePreview(v,
			preview{Format: norm, Samples: samples, Err: errText(v.Locale, err)}),
	)
}
