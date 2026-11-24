package admin

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
	"unisys/web"
)

// Helpers more than one flow uses: errors, redirects and text.

// problem shows an error that stops the page: someone else editing set-up, no right to open
// the page (403), or a failure.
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
	if status == http.StatusForbidden {
		noAccess(w, r)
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

// strconvReplace replaces {placeholders}: pairs of old, new.
func strconvReplace(s string, pairs ...string) string {
	return strings.NewReplacer(pairs...).Replace(s)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// errReasonRequired is a bulk refusal posted without a reason (bulkWhy says so in words).
var errReasonRequired = errors.New("reason required")

// bulkWhy is why one row of a bulk action failed, in words: "" when it didn't. A row changed
// since the page was loaded says so plainly.
func bulkWhy(v web.View, err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errReasonRequired):
		return v.T("web.structure.refuse.reason_required")
	case errCode(err) == string(apperr.CodeConflict) || strings.HasSuffix(errCode(err), "stale_version"):
		return v.T("web.table.changed")
	}
	return message(v.Locale, err)
}

// firstOf is the first non-empty string: one message for a field with two inputs.
func firstOf(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}
