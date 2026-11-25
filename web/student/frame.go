package student

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/comms/notification"
	"unisys/internal/foundation/files"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
	"unisys/web"
	"unisys/web/dash"
)

// What the student pages beyond Home share: the frame's data, errors, redirects, uploads and
// where a notification leads.

// Sections of the student frame: which tab is lit.
const (
	sectionHome     = ""
	sectionRequests = "requests"
	sectionInbox    = "inbox" // no tab: the bell
)

// frame is the student frame's data for a page: who is signed in, the year and the inbox
// badge. ok is false when it has already answered: staff go on to their Home, and anyone with
// no account to show gets a 404.
func (h *handlers) frame(w http.ResponseWriter, r *http.Request, section string) (homePage, bool) {
	ctx := r.Context()
	m, err := h.d.Me.Get(ctx)
	if err != nil {
		web.NotFound(w, r)
		return homePage{}, false
	}
	if m.Student == nil {
		to := "/home"
		if dash.OnlyApplicant(m) { // an applicant's portal is /apply (M05)
			to = "/apply"
		}
		redirect(w, r, to)
		return homePage{}, false
	}
	name := strings.TrimSpace(m.GivenNames + " " + m.FamilyName)
	p := homePage{Name: name, Matricule: m.Student.Matricule, Initials: dash.Initials(name), Section: section}
	if h.d.Calendar != nil {
		if term := dash.CurrentTerm(ctx, h.d.Calendar, dash.Today(dash.Now(ctx, h.d.Clock))); term.Year != nil {
			p.Year = term.Year.Code
		}
	}
	p.Unread = h.unread(ctx)
	return p, true
}

// unread is the bell's badge; 0 when the inbox can't be read.
func (h *handlers) unread(ctx context.Context) int {
	if h.d.Notifications == nil {
		return 0
	}
	n, err := h.d.Notifications.UnreadCount(ctx)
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

// recordsProblem shows an error that stops a records or inbox page, in the student frame.
func (h *handlers) recordsProblem(w http.ResponseWriter, r *http.Request, fp homePage, err error) {
	status := http.StatusInternalServerError
	var e *apperr.Error
	if errors.As(err, &e) {
		status = e.Status
	}
	if status == http.StatusNotFound {
		web.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.student.requests.problem")
	web.Render(w, r, status, v, problemView(v, fp, message(v.Locale, err)))
}

// message is the text for an error in the page's language: the field's rule when it is about a
// field, else the error code's text.
func message(locale string, err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		if f, ok := e.Params["field"].(string); ok {
			if s := i18n.T(locale, "web.student.requests.invalid."+f); s != "web.student.requests.invalid."+f {
				return s
			}
		}
		if s := i18n.T(locale, string(e.Code)); s != string(e.Code) {
			return s
		}
	}
	return i18n.T(locale, "web.student.requests.failed")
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

// ---------- uploads ----------

var errNoFile = apperr.Invalid("file.not_uploaded", map[string]any{"field": "file"})

// invalidField is a form value the page can see is missing before asking the service.
func invalidField(field string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field})
}

// upload stores a file sent with a form through the files module: an upload slot, the bytes
// PUT to it from here (the page needs no JavaScript and the browser never talks to the store),
// then the confirmation. It returns the confirmed file's id.
func (h *handlers) upload(r *http.Request, field, purpose string) (uuid.UUID, error) {
	f, hdr, err := r.FormFile(field)
	if err != nil {
		return uuid.Nil, errNoFile
	}
	defer func() { _ = f.Close() }()
	return h.store(r.Context(), f, hdr, purpose)
}

func (h *handlers) store(ctx context.Context, f multipart.File, hdr *multipart.FileHeader, purpose string) (uuid.UUID, error) {
	if hdr.Size <= 0 {
		return uuid.Nil, errNoFile
	}
	contentType := hdr.Header.Get("Content-Type")
	if i := strings.IndexByte(contentType, ';'); i >= 0 {
		contentType = strings.TrimSpace(contentType[:i])
	}
	slot, err := h.d.Files.RequestUpload(ctx, purpose, hdr.Filename, contentType, hdr.Size)
	if err != nil {
		return uuid.Nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, slot.URL, io.LimitReader(f, hdr.Size))
	if err != nil {
		return uuid.Nil, files.ErrUnavailable
	}
	req.ContentLength = hdr.Size
	req.Header.Set("Content-Type", contentType)
	client := h.d.Uploads
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return uuid.Nil, files.ErrUnavailable
	}
	_ = res.Body.Close()
	if res.StatusCode >= 300 {
		return uuid.Nil, files.ErrUnavailable
	}
	if _, err := h.d.Files.Confirm(ctx, slot.File.ID); err != nil {
		return uuid.Nil, err
	}
	return slot.File.ID, nil
}

// maxForm is the most a form with one file may weigh: the files module's limit and the fields.
const maxForm = files.MaxBytes + 64<<10

// parseUpload reads a multipart form. A form too large gives the files module's "too large".
func parseUpload(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	err := r.ParseMultipartForm(maxForm)
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return files.ErrTooLarge
	}
	return nil
}

// ---------- notifications ----------

// linkHref is the student web route a notification opens. One place, so the routes of the
// screens other areas own (fees, registration) can be adjusted here.
func linkHref(it notification.Item) string {
	p := it.Link.Params
	seg := func(k string) string { return url.PathEscape(p[k]) }
	switch it.Link.Screen {
	case notification.ScreenProfile:
		return "/profile"
	case notification.ScreenDocuments:
		if p["requirement"] != "" {
			return "/documents#doc-" + seg("requirement")
		}
		return "/documents"
	case notification.ScreenFees:
		return "/fees"
	case notification.ScreenReceipt:
		return "/fees/receipts/" + seg("receiptId")
	case notification.ScreenPayment:
		return "/fees/payments/" + seg("paymentId")
	case notification.ScreenBankSlip:
		return "/fees/slips/" + seg("slipId")
	case notification.ScreenRegistration:
		return "/courses/registration"
	case notification.ScreenApplication: // M05: the applicant portal
		return "/apply/applications/" + seg("applicationId")
	case notification.ScreenAnnouncement:
		id := p["announcementId"]
		if id == "" {
			id = it.ID.String()
		}
		return "/inbox/announcements/" + url.PathEscape(id)
	}
	if it.Type == notification.ItemAnnouncement {
		return "/inbox/announcements/" + it.ID.String()
	}
	return "/inbox"
}

// stamp is when something happened: "Today, 06:45", else "Mon 12 Oct, 17:05".
func stamp(v web.View, now, at time.Time) string {
	at = at.In(now.Location())
	clock := fmt.Sprintf("%02d:%02d", at.Hour(), at.Minute())
	day := dash.Today(at)
	switch dash.DaysLeft(dash.Today(now), day) {
	case 0:
		return v.T("web.home.today") + ", " + clock
	case -1:
		return v.T("web.student.inbox.yesterday") + ", " + clock
	}
	s := dash.ShortDate(v, day)
	if day.Year() != now.Year() {
		s += " " + strconv.Itoa(day.Year())
	}
	return s + ", " + clock
}
