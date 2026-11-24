package applicant

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/comms/notification"
	"unisys/internal/lifecycle/admission"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// AP-05 · My application (Paper P1): where the application is, what is waiting on the applicant
// (the form fee, a clearer copy of a document), the answers, the phone, withdrawing. AP-06/07 ·
// the decision (Paper P2) and P3 · what happens once the place is paid.

type statusLabel struct {
	Text string
	Tone c.Tone
}

// decisionOut: the applicant may read their decision (the letter went out, or a place was offered).
func decisionOut(m admission.MyApplication) bool { return m.LetterSentAt != nil || len(m.Offers) > 0 }

// latestOffer is the newest offer, or nil.
func latestOffer(m admission.MyApplication) *admission.Offer {
	var o *admission.Offer
	for i := range m.Offers {
		if o == nil || m.Offers[i].CreatedAt.After(o.CreatedAt) {
			o = &m.Offers[i]
		}
	}
	return o
}

// stage is the application's state in the applicant's words: draft, draft_closed, submitted,
// review, needs_info, awaiting, admitted, accepted, confirmed, declined, lapsed, waitlisted,
// not_admitted, withdrawn.
func (h *handlers) stage(r *http.Request, m admission.MyApplication) string {
	switch m.Status {
	case admission.StatusWithdrawn:
		return "withdrawn"
	case admission.StatusDraft:
		if m.Intake.Accepting(h.today(r)) {
			return "draft"
		}
		return "draft_closed"
	case admission.StatusSubmitted:
		return "submitted"
	case admission.StatusInVetting:
		return "review"
	case admission.StatusNeedsInfo:
		return "needs_info"
	}
	if !decisionOut(m) {
		if m.Intake.Status == admission.IntakeOpen {
			return "review"
		}
		return "awaiting"
	}
	if o := latestOffer(m); o != nil {
		switch o.Status {
		case admission.OfferMade:
			return "admitted"
		case admission.OfferAccepted:
			return "accepted"
		case admission.OfferPaid:
			return "confirmed"
		case admission.OfferDeclined:
			return "declined"
		case admission.OfferLapsed:
			return "lapsed"
		}
	}
	if m.Status == admission.StatusWaitlisted {
		return "waitlisted"
	}
	if m.Status == admission.StatusNotAdmitted {
		return "not_admitted"
	}
	return "awaiting" // shortlisted: the letter isn't out yet
}

func (h *handlers) statusOf(v web.View, r *http.Request, m admission.MyApplication) statusLabel {
	s := h.stage(r, m)
	tone := c.Info
	switch s {
	case "draft", "draft_closed", "withdrawn", "declined", "lapsed", "not_admitted":
		tone = c.Neutral
	case "needs_info", "submitted", "accepted", "waitlisted":
		tone = c.Warning
	case "admitted", "confirmed":
		tone = c.Success
	}
	return statusLabel{Text: v.T("web.apply.status." + s), Tone: tone}
}

type timelineStep struct {
	Title, Sub string
	State      string // done, current, warn, todo
}

type feeView struct {
	Show      bool
	Paid      bool
	Amount    string
	Reference string // what to write on the bank slip: the application number
	PaidOn    string
	PaidRef   string
}

type noticeRow struct {
	ID, Title, Body, At, To string
	Unread                  bool
}

// statusPage is AP-05 · My application.
type statusPage struct {
	Frame           frameData
	App             appHead
	Status          statusLabel
	Stage           string
	Sent            string // what was just done: submitted, document, withdrawn
	Timeline        []timelineStep
	Note            string
	Fee             feeView
	Action          []docItem // documents to send again
	Choices         []choiceRow
	Docs            []docItem
	Dates           []dateRow
	Notices         []noticeRow
	Phone           string
	CanWithdraw     bool
	ConfirmWithdraw bool
	Decision        bool // the letter is out: link to it
	Resume          string
	Missing         []string
}

func (h *handlers) application(w http.ResponseWriter, r *http.Request, cl caller) {
	id, ok := idParam(r, "id")
	if !ok {
		web.NotFound(w, r)
		return
	}
	m, err := h.d.Admissions.MyApplicationByID(r.Context(), id)
	if err != nil {
		h.problem(w, r, cl.frame, err)
		return
	}
	h.renderStatus(w, r, cl, m, http.StatusOK, nil)
}

func (h *handlers) renderStatus(w http.ResponseWriter, r *http.Request, cl caller, m admission.MyApplication, status int, docErrors map[string]string) {
	v := web.NewView(r, "web.apply.mine.title")
	p := statusPage{Frame: cl.frame, App: h.head(v, r, m), Status: h.statusOf(v, r, m), Stage: h.stage(r, m),
		Sent: r.URL.Query().Get("sent"), Phone: cl.ap.Phone, ConfirmWithdraw: r.URL.Query().Get("confirm") == "withdraw",
		Decision: decisionOut(m)}
	p.Frame.Section = "application"
	switch m.Status {
	case admission.StatusDraft, admission.StatusSubmitted, admission.StatusInVetting, admission.StatusNeedsInfo:
		p.CanWithdraw = true
	}
	loc := h.loc(r)
	if p.Stage == "draft" {
		for _, s := range draftSteps(m) {
			if !s.done {
				p.Resume = s.href(m.ID)
				break
			}
		}
		p.Missing = missingText(v, m)
	}
	// the form fee: paid at a partner bank, recorded by admissions (online payment comes with M18)
	if !m.Intake.FormFee.IsZero() && m.Status != admission.StatusDraft && m.Status != admission.StatusWithdrawn {
		p.Fee = feeView{Show: true, Amount: xaf(v, m.Intake.FormFee), Reference: m.Number, Paid: m.FeePaidOn != nil, PaidRef: m.FeeRef}
		if m.FeePaidOn != nil {
			p.Fee.PaidOn = day(v, *m.FeePaidOn)
		}
	}
	p.Docs = h.docItems(v, r, m)
	for _, d := range p.Docs {
		if d.Status == string(admission.DocRejected) {
			d.Error = docErrors[d.Key]
			p.Action = append(p.Action, d)
		}
	}
	h.fillTimeline(v, &p, m, loc)
	var choices formPage
	h.fillChoices(v, &choices, m, m.Choices)
	p.Choices = choices.Choices
	p.Dates = []dateRow{
		{Label: v.T("web.apply.dates.closes"), Date: day(v, m.Intake.ClosesOn)},
		{Label: v.T("web.apply.dates.decisions"), Date: day(v, m.Intake.LettersBy)},
		{Label: v.T("web.apply.dates.accept_by"), Date: day(v, m.Intake.AcceptBy)},
	}
	p.Notices = h.noticesFor(v, r, m.ID, 5)
	web.Render(w, r, status, v, statusView(v, p))
}

func (h *handlers) fillTimeline(v web.View, p *statusPage, m admission.MyApplication, loc *time.Location) {
	if m.SubmittedAt == nil {
		return
	}
	fee := v.T("web.apply.timeline.fee_waiting")
	if m.FeeSettled(m.Intake.Intake) {
		fee = v.T("web.apply.timeline.fee_paid")
	}
	verified := 0
	for _, d := range m.Documents {
		if d.Status == admission.DocVerified {
			verified++
		}
	}
	allVerified := len(m.Documents) > 0 && verified == len(m.Documents)
	docs := timelineStep{Title: v.T("web.apply.timeline.documents"), State: "todo",
		Sub: tr(v.T("web.apply.timeline.accepted"), "{n}", itoa(verified), "{of}", itoa(len(m.Documents)))}
	review := timelineStep{Title: v.T("web.apply.timeline.review"), State: "todo", Sub: v.T("web.apply.timeline.review_sub")}
	decision := timelineStep{Title: v.T("web.apply.timeline.decision"), State: "todo", Sub: day(v, m.Intake.LettersBy)}
	switch p.Stage {
	case "submitted":
		p.Note = v.T("web.apply.note.submitted")
	case "needs_info":
		docs.State = "warn"
		p.Note = v.T("web.apply.note.needs_info")
	case "review", "awaiting":
		if allVerified || m.Status.Decided() {
			docs.State, review.State = "done", "current"
		} else {
			docs.State = "current"
		}
		p.Note = v.T("web.apply.note." + p.Stage)
	case "withdrawn":
		p.Note = v.T("web.apply.note.withdrawn")
	default: // decided
		docs.State, review.State, decision.State = "done", "done", "done"
		decision.Sub = v.T("web.apply.status." + p.Stage)
	}
	p.Timeline = []timelineStep{{Title: v.T("web.apply.timeline.submitted"), State: "done",
		Sub: day(v, m.SubmittedAt.In(loc)) + " · " + fee}, docs, review, decision}
}

func itoa(n int) string { return strconv.Itoa(n) }

// answers is AP-05 · View my answers: the review, read only.
func (h *handlers) answers(w http.ResponseWriter, r *http.Request, cl caller) {
	id, ok := idParam(r, "id")
	if !ok {
		web.NotFound(w, r)
		return
	}
	m, err := h.d.Admissions.MyApplicationByID(r.Context(), id)
	if err != nil {
		h.problem(w, r, cl.frame, err)
		return
	}
	v := web.NewView(r, "web.apply.answers.title")
	p := formPage{Frame: cl.frame, App: h.head(v, r, m), Review: h.reviewSections(v, r, m, false)}
	p.Frame.Section = "application"
	web.Render(w, r, http.StatusOK, v, answersView(v, p, h.statusOf(v, r, m)))
}

func (h *handlers) withdraw(w http.ResponseWriter, r *http.Request, cl caller) {
	id, ok := idParam(r, "id")
	if !ok {
		web.NotFound(w, r)
		return
	}
	if _, err := h.d.Admissions.Withdraw(r.Context(), id, version(r)); err != nil {
		h.problem(w, r, cl.frame, err)
		return
	}
	redirect(w, r, "/apply/applications/"+id.String()+"?sent=withdrawn")
}

// ---------- contact (only the phone: the email is the sign-in) ----------

type contactPage struct {
	Frame        frameData
	Email, Phone string
	Version      int
	Error        string
	Saved        bool
	Back         string
}

func (h *handlers) contactForm(w http.ResponseWriter, r *http.Request, cl caller) {
	v := web.NewView(r, "web.apply.contact.title")
	p := contactPage{Frame: cl.frame, Email: cl.ap.Email, Phone: cl.ap.Phone, Version: cl.ap.Version,
		Saved: r.URL.Query().Get("saved") == "1", Back: safeApply(r.URL.Query().Get("back"))}
	p.Frame.Section = "contact"
	web.Render(w, r, http.StatusOK, v, contactView(v, p))
}

func (h *handlers) saveContact(w http.ResponseWriter, r *http.Request, cl caller) {
	v := web.NewView(r, "web.apply.contact.title")
	phone := strings.TrimSpace(r.FormValue("phone"))
	back := safeApply(r.FormValue("back"))
	if phone != "" && !validPhone(phone) {
		p := contactPage{Frame: cl.frame, Email: cl.ap.Email, Phone: phone, Version: version(r), Error: v.T("web.apply.invalid.phone"), Back: back}
		p.Frame.Section = "contact"
		web.Render(w, r, http.StatusUnprocessableEntity, v, contactView(v, p))
		return
	}
	if _, err := h.d.Admissions.UpdateContact(r.Context(), version(r), phone); err != nil {
		p := contactPage{Frame: cl.frame, Email: cl.ap.Email, Phone: phone, Version: version(r), Error: message(v, err), Back: back}
		p.Frame.Section = "contact"
		web.Render(w, r, statusOf(err), v, contactView(v, p))
		return
	}
	redirect(w, r, "/apply/contact?saved=1&back="+url.QueryEscape(back))
}

// validPhone: digits, spaces and one leading +, 8 to 20 characters (the core only caps the length).
func validPhone(s string) bool {
	if len(s) < 8 || len(s) > 20 {
		return false
	}
	digits := 0
	for i, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == ' ':
		case r == '+' && i == 0:
		default:
			return false
		}
	}
	return digits >= 8
}

// ---------- P2 · the decision and the offer, P3 · after the place is paid ----------

type offerView struct {
	ID             string
	Version        int
	Status         string // made, accepted, paid, declined, lapsed
	Waitlist       bool
	Deadline       string
	Hours, Minutes string // a waitlist offer's clock
	Spent          int    // percent of the waitlist window gone
}

type decisionPage struct {
	Frame      frameData
	App        appHead
	Status     statusLabel
	Stage      string
	Name       string // the applicant's given names
	Programme  string
	Code       string
	Faculty    string
	Rank       int // which of their choices it is (0: none)
	Reason     string
	Offer      *offerView
	Confirm    string // accept or decline: the dialog is open
	AcceptFee  string
	FreeAccept bool
	Reference  string
	Done       string
}

func (h *handlers) decision(w http.ResponseWriter, r *http.Request, cl caller) {
	id, ok := idParam(r, "id")
	if !ok {
		web.NotFound(w, r)
		return
	}
	m, err := h.d.Admissions.MyApplicationByID(r.Context(), id)
	if err != nil {
		h.problem(w, r, cl.frame, err)
		return
	}
	if !decisionOut(m) {
		redirect(w, r, "/apply/applications/"+m.ID.String())
		return
	}
	v := web.NewView(r, "web.apply.decision.title")
	p := decisionPage{Frame: cl.frame, App: h.head(v, r, m), Status: h.statusOf(v, r, m), Stage: h.stage(r, m), Name: cl.ap.GivenNames,
		Confirm: r.URL.Query().Get("confirm"), AcceptFee: xaf(v, m.Intake.AcceptanceFee), FreeAccept: m.Intake.AcceptanceFee.IsZero(),
		Reference: m.Number, Done: r.URL.Query().Get("done")}
	p.Frame.Section = "application"
	programme := m.DecisionProgrammeID
	if o := latestOffer(m); o != nil {
		programme = &o.ProgrammeID
		now := dash.Now(r.Context(), h.d.Clock)
		ov := &offerView{ID: o.ID.String(), Version: o.Version, Status: string(o.Status), Waitlist: o.Kind == admission.OfferFromWaitlist,
			Deadline: stamp(v, o.Deadline, now.Location())}
		if left := o.Deadline.Sub(now); ov.Waitlist && left > 0 {
			ov.Hours, ov.Minutes = itoa(int(left.Hours())), itoa(int(left.Minutes())%60)
			if total := o.Deadline.Sub(o.CreatedAt); total > 0 {
				ov.Spent = int(100 - left*100/total)
			}
		}
		p.Offer = ov
	}
	if programme != nil {
		p.Programme, p.Code = programmeName(v, m.Intake, *programme)
		p.Rank = slices.Index(m.Choices, *programme) + 1
		if info, ok := m.Intake.Info[*programme]; ok {
			p.Faculty = info.FacultyCode
		}
	}
	if m.Status == admission.StatusNotAdmitted {
		p.Reason = m.DecisionReason
		if s := v.T("web.apply.reason." + m.DecisionReason); s != "web.apply.reason."+m.DecisionReason {
			p.Reason = s
		}
	}
	web.Render(w, r, http.StatusOK, v, decisionView(v, p))
}

// answer accepts or declines an offer, then shows the decision again.
func (h *handlers) answer(w http.ResponseWriter, r *http.Request, cl caller, accept bool) {
	id, ok := idParam(r, "offer")
	app, ok2 := uuid.Parse(r.FormValue("application"))
	if !ok || ok2 != nil {
		web.NotFound(w, r)
		return
	}
	var err error
	done := "accepted"
	if accept {
		_, err = h.d.Admissions.AcceptOffer(r.Context(), id, version(r))
	} else {
		_, err = h.d.Admissions.DeclineOffer(r.Context(), id, version(r))
		done = "declined"
	}
	if err != nil {
		h.problem(w, r, cl.frame, err)
		return
	}
	redirect(w, r, "/apply/applications/"+app.String()+"/decision?done="+done)
}

func (h *handlers) accept(w http.ResponseWriter, r *http.Request, cl caller) {
	h.answer(w, r, cl, true)
}
func (h *handlers) decline(w http.ResponseWriter, r *http.Request, cl caller) {
	h.answer(w, r, cl, false)
}

// ---------- notices (M28 personal notifications) ----------

// noticeHref is where a notice leads in the portal: the application, or its decision letter.
func noticeHref(it notification.Item) string {
	if it.Link.Screen != notification.ScreenApplication || it.Link.Params["applicationId"] == "" {
		return "/apply/notices"
	}
	base := "/apply/applications/" + url.PathEscape(it.Link.Params["applicationId"])
	switch it.Kind {
	case "admission_admitted", "admission_waitlisted", "admission_not_admitted", "admission_waitlist_offer", "admission_offer_lapsed":
		return base + "/decision"
	}
	return base
}

func (h *handlers) noticeRows(v web.View, r *http.Request, items []notification.Item) []noticeRow {
	loc := h.loc(r)
	var out []noticeRow
	for _, it := range items {
		out = append(out, noticeRow{ID: it.ID.String(), Title: it.Title, Body: it.Body, At: stamp(v, it.At, loc), To: noticeHref(it),
			Unread: it.ReadAt == nil})
	}
	return out
}

// noticesFor are the newest notices about one application.
func (h *handlers) noticesFor(v web.View, r *http.Request, app uuid.UUID, limit int) []noticeRow {
	if h.d.Notifications == nil {
		return nil
	}
	in, err := h.d.Notifications.MyInbox(r.Context(), notification.InboxFilter{Source: string(notification.ItemPersonal), Limit: 50})
	if err != nil {
		return nil
	}
	var mine []notification.Item
	for _, it := range in.Items {
		if it.Link.Params["applicationId"] == app.String() && len(mine) < limit {
			mine = append(mine, it)
		}
	}
	return h.noticeRows(v, r, mine)
}

type noticesPage struct {
	Frame   frameData
	Notices []noticeRow
}

func (h *handlers) notices(w http.ResponseWriter, r *http.Request, cl caller) {
	v := web.NewView(r, "web.apply.notices.title")
	p := noticesPage{Frame: cl.frame}
	p.Frame.Section = "notices"
	if h.d.Notifications != nil {
		in, err := h.d.Notifications.MyInbox(r.Context(), notification.InboxFilter{Source: string(notification.ItemPersonal), Limit: 100})
		if err != nil {
			h.problem(w, r, p.Frame, err)
			return
		}
		p.Notices = h.noticeRows(v, r, in.Items)
	}
	web.Render(w, r, http.StatusOK, v, noticesView(v, p))
}

// openNotice marks a notice read and goes where it leads.
func (h *handlers) openNotice(w http.ResponseWriter, r *http.Request, cl caller) {
	id, ok := idParam(r, "id")
	if !ok {
		web.NotFound(w, r)
		return
	}
	_ = h.d.Notifications.MarkRead(r.Context(), notification.ItemPersonal, id)
	redirect(w, r, safeApply(r.FormValue("to")))
}
