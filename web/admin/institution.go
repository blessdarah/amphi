package admin

import (
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/institution"
	"unisys/internal/foundation/setup"
	"unisys/web"
)

// The school's logo and campuses: actions inside the wizard's identity and campuses steps,
// and the logo served to public pages.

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
		w.Header().Set("HX-Replace-Url", "/setup/campuses?add=1")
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
		w.Header().Set("HX-Replace-Url", "/setup/campuses?edit="+id.String())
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

func hexs(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(b)*2)
	for _, c := range b {
		out = append(out, digits[c>>4], digits[c&0xF])
	}
	return string(out)
}
