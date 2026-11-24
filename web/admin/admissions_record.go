package admin

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/audit"
	"unisys/internal/lifecycle/admission"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// An application's record (A-25, Paper P3b-25 and the P3-12 detail drawer): Overview (personal
// details, choices, exam results, score, flag, decision), Documents (open, verify, ask for a
// clearer copy), Payments (the form fee, the acceptance fee from its offers) and History. The
// officer's actions each open a small drawer (?act=); readers (the Dean, the registrar) see the
// record without them.

const admHistoryPage = 25

var recordTabs = []string{"overview", "documents", "payments", "history"}

type recordAct struct {
	Kind   string // fee, score, flag, decide, reject
	Key    string // the document, for reject
	Values map[string]string
	Errs   map[string]string
	Alert  string
}

func (a *recordAct) val(k string) string {
	if a == nil {
		return ""
	}
	return a.Values[k]
}

type applicationPage struct {
	F       admission.File
	Tab     string
	Vet     bool
	Act     *recordAct
	Notice  string
	History []historyItem
	Older   string
	HistErr bool
	Today   string
}

type historyItem struct {
	At     time.Time
	By     string
	Text   string
	Reason string
}

func (h *handlers) fileOf(w http.ResponseWriter, r *http.Request) (admission.File, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.problem(w, r, admission.ErrApplicationNotFound)
		return admission.File{}, false
	}
	f, err := h.d.Admissions.GetFile(r.Context(), id)
	if err != nil {
		h.admProblem(w, r, err)
		return admission.File{}, false
	}
	return f, true
}

func (h *handlers) applicationRecord(w http.ResponseWriter, r *http.Request) {
	f, ok := h.fileOf(w, r)
	if !ok {
		return
	}
	h.renderApplication(w, r, http.StatusOK, f, nil)
}

func (h *handlers) renderApplication(w http.ResponseWriter, r *http.Request, status int, f admission.File, act *recordAct) {
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.record.title")
	q := r.URL.Query()
	p := applicationPage{F: f, Tab: q.Get("tab"), Vet: h.d.Admissions.CanVet(ctx), Act: act,
		Notice: admNotice(v, q.Get("done"), ""), Today: dash.Today(dash.Now(ctx, h.d.Clock)).Format(time.DateOnly)}
	found := false
	for _, t := range recordTabs {
		found = found || t == p.Tab
	}
	if !found {
		p.Tab = "overview"
	}
	if p.Vet && p.Act == nil {
		switch k := q.Get("act"); k {
		case "fee", "score", "flag", "decide":
			p.Act = &recordAct{Kind: k, Values: map[string]string{}, Errs: map[string]string{}}
		case "reject":
			if _, ok := f.Document(q.Get("key")); ok {
				p.Act = &recordAct{Kind: k, Key: q.Get("key"), Values: map[string]string{}, Errs: map[string]string{}}
			}
		}
		if p.Act != nil { // what the drawers start with
			p.Act.Values["paidOn"] = p.Today
			p.Act.Values["deadline"] = dash.Today(dash.Now(ctx, h.d.Clock)).AddDate(0, 0, 7).Format(time.DateOnly)
			if f.Score != nil {
				p.Act.Values["score"] = strconv.FormatFloat(*f.Score, 'f', -1, 64)
				p.Act.Values["note"] = f.ScoreNote
			}
			p.Act.Values["outcome"] = string(admission.OutcomeShortlist)
		}
	}
	if p.Tab == "history" {
		before := parseCursor(q.Get("before"))
		es, err := h.d.Admissions.History(ctx, f.ID, before, admHistoryPage+1)
		if err != nil {
			p.HistErr = true
		}
		if len(es) > admHistoryPage {
			es = es[:admHistoryPage]
			p.Older = applicationPath(f.ID) + "?tab=history&before=" + formatCursor(es[len(es)-1].Next())
		}
		p.History = historyItems(v, f, es)
	}
	web.Render(w, r, status, v, recordPageView(v, h.studentsShell(r, v, "queue"), p))
}

// historyItems puts the log's entries in words: the action, and the reason or what it named.
func historyItems(v web.View, f admission.File, es []audit.Entry) []historyItem {
	out := make([]historyItem, 0, len(es))
	for _, e := range es {
		it := historyItem{At: e.At, By: e.ActorName, Reason: e.Reason}
		if e.ActorKind != "user" || it.By == "" {
			it.By = v.T("web.admissions.history.system")
		}
		key := "web.admissions.history." + strings.ReplaceAll(string(e.Action), ".", "_")
		it.Text = v.T(key)
		if it.Text == key {
			it.Text = string(e.Action)
		}
		var after struct {
			Status string `json:"status"`
		}
		if len(e.After) > 0 && json.Unmarshal(e.After, &after) == nil && after.Status != "" && e.EntityType == "application" {
			label, _ := appStatus(v, admission.Status(after.Status))
			it.Text += " · " + label
		}
		if doc, ok := f.Intake.Document(e.Reason); ok && e.Action == admission.AuditDocument {
			it.Reason = docLabel(v, doc)
		}
		out = append(out, it)
	}
	return out
}

// applicationDocument opens a document: a short-lived link to the file store.
func (h *handlers) applicationDocument(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.problem(w, r, admission.ErrApplicationNotFound)
		return
	}
	url, _, err := h.d.Admissions.DocumentURL(r.Context(), id, r.PathValue("key"))
	if err != nil {
		h.admProblem(w, r, err)
		return
	}
	http.Redirect(w, r, url, http.StatusSeeOther)
}

// vetApplication is the officer's actions on a record: fee, score, flag, unflag, decide, reopen.
func (h *handlers) vetApplication(w http.ResponseWriter, r *http.Request) {
	f, ok := h.fileOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.record.title")
	_ = r.ParseForm()
	version, _ := strconv.Atoi(r.PostForm.Get("version"))
	verb := r.PathValue("verb")
	act := &recordAct{Kind: verb, Values: map[string]string{}, Errs: map[string]string{}}
	for k := range r.PostForm {
		act.Values[k] = strings.TrimSpace(r.PostForm.Get(k))
	}
	tab := "overview"
	var err error
	switch verb {
	case "fee":
		tab = "payments"
		day, ok := dayOf(act.Values["paidOn"])
		if !ok {
			act.Errs["paidOn"] = v.T("web.admissions.invalid.date")
			break
		}
		_, err = h.d.Admissions.RecordFormFee(ctx, f.ID, version, act.Values["reference"], day)
	case "score":
		s, perr := strconv.ParseFloat(strings.ReplaceAll(act.Values["score"], ",", "."), 64)
		if perr != nil {
			act.Errs["score"] = v.T("web.admissions.invalid.score")
			break
		}
		_, err = h.d.Admissions.SetScore(ctx, f.ID, version, s, act.Values["note"])
	case "flag":
		_, err = h.d.Admissions.Flag(ctx, f.ID, version, act.Values["reason"])
	case "unflag":
		_, err = h.d.Admissions.Unflag(ctx, f.ID, version)
	case "reopen":
		_, err = h.d.Admissions.Reopen(ctx, f.ID, version)
	case "decide":
		d := admission.Decision{Outcome: admission.Outcome(act.Values["outcome"]), Reason: act.Values["reason"]}
		if id, perr := uuid.Parse(act.Values["programme"]); perr == nil {
			d.ProgrammeID = &id
		}
		_, err = h.d.Admissions.Decide(ctx, f.ID, version, d)
	default:
		http.NotFound(w, r)
		return
	}
	h.afterVet(w, r, f, act, tab, verb, err)
}

// reviewApplicationDocument verifies a document or asks for a clearer copy by a deadline.
func (h *handlers) reviewApplicationDocument(w http.ResponseWriter, r *http.Request) {
	f, ok := h.fileOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.admissions.record.title")
	_ = r.ParseForm()
	version, _ := strconv.Atoi(r.PostForm.Get("version"))
	key := r.PathValue("key")
	act := &recordAct{Kind: "reject", Key: key, Values: map[string]string{}, Errs: map[string]string{}}
	for k := range r.PostForm {
		act.Values[k] = strings.TrimSpace(r.PostForm.Get(k))
	}
	var err error
	switch r.PathValue("verb") {
	case "verify":
		act = nil
		_, err = h.d.Admissions.VerifyDocument(ctx, f.ID, version, key)
	case "reject":
		day, ok := dayOf(act.Values["deadline"])
		if !ok {
			act.Errs["deadline"] = v.T("web.admissions.invalid.date")
			break
		}
		_, err = h.d.Admissions.RejectDocument(ctx, f.ID, version, key, act.Values["reason"], h.lastSecond(ctx, day))
	default:
		http.NotFound(w, r)
		return
	}
	h.afterVet(w, r, f, act, "documents", r.PathValue("verb"), err)
}

// afterVet goes back to the record with a notice, or shows the drawer again with what went wrong.
func (h *handlers) afterVet(w http.ResponseWriter, r *http.Request, f admission.File, act *recordAct, tab, verb string, err error) {
	v := web.NewView(r, "web.admissions.record.title")
	if err == nil && (act == nil || len(act.Errs) == 0) {
		redirect(w, r, applicationPath(f.ID)+"?tab="+tab+"&done="+verb)
		return
	}
	if denied(err) {
		h.admProblem(w, r, err)
		return
	}
	if fresh, ferr := h.d.Admissions.GetFile(r.Context(), f.ID); ferr == nil {
		f = fresh
	}
	if err != nil {
		text := admErr(v, err)
		field := admField(err)
		if act == nil || (act.Kind != "fee" && act.Kind != "score" && act.Kind != "flag" && act.Kind != "decide" && act.Kind != "reject") {
			act = &recordAct{Kind: "", Values: map[string]string{}, Errs: map[string]string{}, Alert: text}
		} else if field != "" && field != "outcome" {
			act.Errs[field] = text
		} else if errCode(err) == "admission.reason_required" {
			act.Errs["reason"] = text
		} else {
			act.Alert = text
		}
	}
	back := applicationPath(f.ID) + "?tab=" + tab
	if act.Kind != "" {
		back += "&act=" + act.Kind
		if act.Key != "" {
			back += "&key=" + act.Key
		}
	}
	w.Header().Set("HX-Replace-Url", back)
	r.URL.RawQuery = "tab=" + tab
	h.renderApplication(w, r, http.StatusUnprocessableEntity, f, act)
}

// ---------- what the record's templates compute ----------

func (p applicationPage) programme(v web.View, id uuid.UUID) admission.ProgrammeInfo {
	return p.F.Intake.Info[id]
}

// docs are the intake's documents with what the applicant uploaded for each.
type docLine struct {
	Spec admission.DocumentSpec
	Doc  *admission.Document
}

func (p applicationPage) docs() []docLine {
	out := make([]docLine, 0, len(p.F.Intake.Documents))
	for _, s := range p.F.Intake.Documents {
		l := docLine{Spec: s}
		if d, ok := p.F.Document(s.Key); ok {
			l.Doc = &d
		}
		out = append(out, l)
	}
	return out
}

func (p applicationPage) toCheck() int {
	n := 0
	for _, d := range p.F.Documents {
		if d.Status == admission.DocUploaded {
			n++
		}
	}
	return n
}

func docStatus(v web.View, l docLine) (string, c.Tone) {
	switch {
	case l.Doc == nil && l.Spec.Required:
		return v.T("web.admissions.docs.status.missing"), c.Danger
	case l.Doc == nil:
		return v.T("web.admissions.docs.status.none"), c.Neutral
	case l.Doc.Status == admission.DocVerified:
		return v.T("web.admissions.docs.status.verified"), c.Success
	case l.Doc.Status == admission.DocRejected:
		return v.T("web.admissions.docs.status.rejected"), c.Danger
	}
	return v.T("web.admissions.docs.status.uploaded"), c.Warning
}

// canVet: the officer may still change this application (the faculty list isn't frozen is
// checked by the core when they try).
func (p applicationPage) canVet() bool {
	return p.Vet && p.F.Status != admission.StatusAdmitted && p.F.Status != admission.StatusWithdrawn
}

func (p applicationPage) vetting() bool {
	return p.F.Status == admission.StatusInVetting || p.F.Status == admission.StatusNeedsInfo
}

func (p applicationPage) actHref(kind string) string {
	return applicationPath(p.F.ID) + "?tab=" + p.Tab + "&act=" + kind
}

func (p applicationPage) closeHref() string { return applicationPath(p.F.ID) + "?tab=" + p.Tab }

func offerStatus(v web.View, o admission.Offer) (string, c.Tone) {
	tone := c.Neutral
	switch o.Status {
	case admission.OfferPaid, admission.OfferAccepted:
		tone = c.Success
	case admission.OfferMade:
		tone = c.Info
	case admission.OfferLapsed, admission.OfferDeclined:
		tone = c.Warning
	}
	return v.T("web.admissions.offer." + string(o.Status)), tone
}

func choiceOptionsOf(v web.View, f admission.File) []c.Option {
	out := []c.Option{{Value: "", Label: v.T("web.admissions.decide.first_choice")}}
	for _, id := range f.Choices {
		info := f.Intake.Info[id]
		out = append(out, c.Option{Value: id.String(), Label: info.Code + " · " + programmeName(v, info)})
	}
	return out
}

func outcomeOptions(v web.View) []c.Option {
	return []c.Option{{Value: string(admission.OutcomeShortlist), Label: v.T("web.admissions.decide.shortlist")},
		{Value: string(admission.OutcomeWaitlist), Label: v.T("web.admissions.decide.waitlist")},
		{Value: string(admission.OutcomeNotAdmit), Label: v.T("web.admissions.decide.not_admit")}}
}

// recordGlance is "Submitted 15 Jul · fee paid · 4 of 5 documents verified".
func recordGlance(v web.View, p applicationPage) string {
	f := p.F
	var parts []string
	if f.SubmittedAt != nil {
		parts = append(parts, strconvReplace(v.T("web.admissions.record.submitted_on"), "{date}", shortDate(v, *f.SubmittedAt)))
	}
	switch {
	case f.FeePaidOn != nil:
		parts = append(parts, v.T("web.admissions.record.fee_paid"))
	case !f.Intake.FormFee.IsZero():
		parts = append(parts, v.T("web.admissions.record.fee_due"))
	}
	verified := 0
	for _, d := range f.Documents {
		if d.Status == admission.DocVerified {
			verified++
		}
	}
	parts = append(parts, strconvReplace(v.T("web.admissions.record.docs_verified"), "{n}", strconv.Itoa(verified), "{m}", strconv.Itoa(len(f.Intake.Documents))))
	if f.Score != nil {
		parts = append(parts, strconvReplace(v.T("web.admissions.record.scored"), "{n}", scoreText(v, f.Score)))
	}
	return strings.Join(parts, " · ")
}

// decisionReason is the reason in words; the jobs' reasons are codes.
func decisionReason(v web.View, r string) string {
	if r == admission.ReasonDocuments || r == admission.ReasonArchived {
		return v.T("web.admissions.reason." + r)
	}
	return r
}

func sexText(v web.View, s string) string {
	if s == "" {
		return "—"
	}
	return v.T("web.admissions.sex." + s)
}
