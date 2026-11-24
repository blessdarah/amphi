package applicant

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/me"
	"unisys/internal/lifecycle/admission"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
	"unisys/internal/platform/money"
	"unisys/internal/tenancy"
	"unisys/web"
	"unisys/web/dash"
)

// What every applicant page shares: the module gate, the language of someone not signed in,
// who the signed-in applicant is, the frame's data, errors and redirects.

// langCookie keeps the language chosen with EN | FR by someone not signed in.
const langCookie = "lang"

// frameData is the applicant frame's top bar.
type frameData struct {
	SignedIn bool
	Name     string // the applicant's given names
	Unread   int    // unread notices: the bell's badge
	Section  string // "" (the intakes), "application", "notices", "contact"
}

// caller is the signed-in applicant and their frame.
type caller struct {
	ap    admission.Applicant
	frame frameData
}

// public wraps a page anyone may open: M05 must be on, and someone not signed in reads it in
// the language they chose here.
func (h *handlers) public(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if t, ok := tenancy.From(r.Context()); !ok || !t.HasModule(admission.Module) {
			web.NotFound(w, r)
			return
		}
		if _, ok := actor.From(r.Context()); !ok {
			if c, err := r.Cookie(langCookie); err == nil && (c.Value == "en" || c.Value == "fr") {
				r = r.WithContext(i18n.WithLocale(r.Context(), c.Value))
			}
		}
		fn(w, r)
	}
}

// signedIn wraps an applicant's page: signed in, M05 on, and an applicant. A student goes to
// their Home ("/"), staff to theirs ("/home").
func (h *handlers) signedIn(fn func(http.ResponseWriter, *http.Request, caller)) http.HandlerFunc {
	return h.public(web.RequireUser(func(w http.ResponseWriter, r *http.Request) {
		c, ok := h.caller(w, r)
		if ok {
			fn(w, r, c)
		}
	}))
}

// caller is the signed-in applicant; ok is false when it has already answered.
func (h *handlers) caller(w http.ResponseWriter, r *http.Request) (caller, bool) {
	ctx := r.Context()
	m, err := h.d.Me.Get(ctx)
	if err != nil {
		web.NotFound(w, r)
		return caller{}, false
	}
	if to := elsewhere(m); to != "" {
		redirect(w, r, to)
		return caller{}, false
	}
	ap, err := h.d.Admissions.Me(ctx)
	if err != nil {
		h.problem(w, r, frameData{SignedIn: true}, err)
		return caller{}, false
	}
	return caller{ap: ap, frame: frameData{SignedIn: true, Name: ap.GivenNames, Unread: h.unread(r)}}, true
}

// elsewhere is where a signed-in user who isn't (only) an applicant belongs: a student's Home,
// or staff's. "" for an applicant.
func elsewhere(m me.Me) string {
	switch {
	case m.Student != nil:
		return "/"
	case dash.OnlyApplicant(m):
		return ""
	}
	return "/home"
}

func (h *handlers) unread(r *http.Request) int {
	if h.d.Notifications == nil {
		return 0
	}
	n, err := h.d.Notifications.UnreadCount(r.Context())
	if err != nil {
		return 0
	}
	return n
}

func redirect(w http.ResponseWriter, r *http.Request, to string) {
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Boosted") != "true" {
		w.Header().Set("HX-Redirect", to)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// problem shows an error that stops a page, in the applicant frame. Not found is the 404 page.
func (h *handlers) problem(w http.ResponseWriter, r *http.Request, f frameData, err error) {
	status := http.StatusInternalServerError
	var e *apperr.Error
	if errors.As(err, &e) {
		status = e.Status
	}
	if status == http.StatusNotFound {
		web.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.apply.problem.title")
	web.Render(w, r, status, v, problemView(v, f, message(v, err)))
}

// message is an error's text in the page's language: the field's rule when it is about a field,
// else the error code's text with its parameters.
func message(v web.View, err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		if f, ok := e.Params["field"].(string); ok {
			if s := v.T("web.apply.invalid." + f); s != "web.apply.invalid."+f {
				return s
			}
		}
		if s := v.T(string(e.Code)); s != string(e.Code) {
			for k, p := range e.Params {
				switch x := p.(type) {
				case int:
					s = strings.ReplaceAll(s, "{"+k+"}", strconv.Itoa(x))
				case string:
					s = strings.ReplaceAll(s, "{"+k+"}", x)
				}
			}
			return s
		}
	}
	return v.T("web.apply.failed")
}

// fieldOf is the form field an error is about, or "".
func fieldOf(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		f, _ := e.Params["field"].(string)
		return f
	}
	return ""
}

func statusOf(err error) int {
	var e *apperr.Error
	if errors.As(err, &e) {
		return e.Status
	}
	return http.StatusInternalServerError
}

func idParam(r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue(name))
	return id, err == nil
}

func version(r *http.Request) int {
	n, _ := strconv.Atoi(r.FormValue("version"))
	return n
}

// ---------- words, dates and money in the page's language ----------

func xaf(v web.View, a money.XAF) string {
	return strings.ReplaceAll(v.T("web.apply.xaf"), "{amount}", dash.Number(v, int64(a)))
}

// day is "14 Aug 2026".
func day(v web.View, d time.Time) string {
	return strconv.Itoa(d.Day()) + " " + dash.Month(v, d, true) + " " + strconv.Itoa(d.Year())
}

// stamp is "14 Aug 2026, 10:42" in the school's time zone.
func stamp(v web.View, t time.Time, loc *time.Location) string {
	t = t.In(loc)
	return day(v, t) + ", " + t.Format("15:04")
}

func tr(s string, kv ...string) string { return strings.NewReplacer(kv...).Replace(s) }

func count(v web.View, key string, n int) string {
	if n == 1 {
		return tr(v.T(key+".one"), "{n}", "1")
	}
	return tr(v.T(key+".many"), "{n}", strconv.Itoa(n))
}

// pick is the English or French of a pair.
func pick(v web.View, en, fr string) string {
	if v.Locale == "fr" && fr != "" {
		return fr
	}
	return en
}

func intakeName(v web.View, in admission.Intake) string { return pick(v, in.NameEN, in.NameFR) }

func programmeName(v web.View, iv admission.IntakeView, id uuid.UUID) (name, code string) {
	p, ok := iv.Info[id]
	if !ok {
		return id.String(), ""
	}
	return pick(v, p.NameEN, p.NameFR), p.Code
}

func docLabel(v web.View, in admission.Intake, key string) string {
	if d, ok := in.Document(key); ok {
		return pick(v, d.LabelEN, d.LabelFR)
	}
	return key
}

func signInHref(next string) string { return "/auth/login?next=" + url.QueryEscape(next) }
