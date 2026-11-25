package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/platform/money"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Scholarships, the awards (Paper P2-11 "Award students · Dean nominates", "Bursar approves
// nominations"): a Dean ticks eligible students of their faculty and nominates them with a
// note, going over the budget allowed and flagged; the Bursar's queue of nominations waiting;
// a nomination's page where the Bursar approves or rejects the ticked awards (the bulk bar),
// each award its own service call with its outcome in the report.

// ---------- the Dean nominates ----------

type nominatePage struct {
	S          fee.SchemeView
	Programmes map[uuid.UUID]string
	All        []fee.Eligible
	Rows       []fee.Eligible
	Tab        string // eligible, awarded
	Counts     map[string]int
	Typical    money.XAF // the most common estimate, for the budget warning
	Fits       int       // how many such awards the budget left takes; -1 no cap
	Alert      string

	T      web.Table
	Tabs   []c.Tab
	Search c.SearchProps
	Pager  c.PagerProps
	Bulk   *c.BulkProps
}

func (h *handlers) renderNominate(w http.ResponseWriter, r *http.Request, status int, id uuid.UUID, alert string) {
	ctx := r.Context()
	v := web.NewView(r, "web.scholarships.title")
	s, err := h.d.Fees.GetScheme(ctx, id)
	if err != nil {
		h.scholProblem(w, r, err)
		return
	}
	if !s.CanNominate {
		h.scholNoAccess(w, r)
		return
	}
	all, err := h.d.Fees.EligibleStudents(ctx, id)
	if err != nil {
		h.scholProblem(w, r, err)
		return
	}
	p := nominatePage{S: s, All: all, Programmes: map[uuid.UUID]string{}, Counts: map[string]int{}, Alert: alert, Fits: -1}
	h.names(ctx, v, nil, p.Programmes)
	q := r.URL.Query()
	p.Tab = q.Get("tab")
	if p.Tab != "awarded" {
		p.Tab = "eligible"
	}
	p.T = web.TableOf(r.URL)
	p.T.Path = scholPath + "/" + id.String() + "/nominate"
	if r.Method != http.MethodGet {
		p.T.Query, p.T.Page = url.Values{}, 1
	}
	p.T.Query.Set("tab", p.Tab)
	search := strings.ToLower(p.T.Get("q"))
	freq := map[money.XAF]int{}
	var rows []fee.Eligible
	for _, e := range all {
		key := "eligible"
		if e.Taken {
			key = "awarded"
		} else {
			freq[e.Estimate]++
		}
		p.Counts[key]++
		if key != p.Tab || (search != "" && !strings.Contains(strings.ToLower(e.Name+" "+e.Matricule), search)) {
			continue
		}
		rows = append(rows, e)
	}
	for amount, n := range freq {
		if n > freq[p.Typical] || (n == freq[p.Typical] && amount > p.Typical) {
			p.Typical = amount
		}
	}
	if s.Left != nil {
		p.Fits = 0
		if p.Typical > 0 {
			p.Fits = int(max(*s.Left-s.Pending, 0) / p.Typical)
		}
	}
	total := len(rows)
	p.Rows = web.Slice(&p.T, rows)
	p.Pager = p.T.Pager(v, total, len(p.Rows))
	p.Search = c.SearchProps{Action: p.T.Path, Value: p.T.Get("q"), Placeholder: v.T("web.scholarships.search_students"), Hidden: p.T.Keep("q")}
	for _, k := range []string{"eligible", "awarded"} {
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.scholarships.nominate.tab." + k), Href: p.T.Href("tab", k, "q", ""), Active: p.Tab == k,
			Count: strconv.Itoa(p.Counts[k])})
	}
	if p.Tab == "eligible" && len(p.Rows) > 0 {
		act := c.BulkAction{Label: v.T("web.scholarships.nominate.submit"), Value: "nominate", Reason: v.T("web.scholarships.nominate.note"),
			Confirm: v.T("web.scholarships.nominate.confirm"), Submit: v.T("web.scholarships.nominate.submit")}
		if p.Fits >= 0 {
			act.Confirm += " " + strconvReplace(v.T("web.scholarships.nominate.confirm_budget"), "{left}", xaf(v, p.left()))
		}
		hidden := p.T.Bulk(v)
		p.Bulk = &c.BulkProps{Form: "nominate-bulk", Action: scholPath + "/" + id.String() + "/nominate", Hidden: hidden,
			Selected: v.T("web.table.selected"), ClearLabel: v.T("web.table.clear_selection"), Actions: []c.BulkAction{act}}
	}
	web.Render(w, r, status, v, nominateView(v, h.moneyShell(r, v, "scholarships"), p))
}

// left is the budget not yet given or asked for.
func (p nominatePage) left() money.XAF {
	if p.S.Left == nil {
		return 0
	}
	return max(*p.S.Left-p.S.Pending, 0)
}

// nominate records the Dean's ticked students with the note. Over the budget is allowed
// (flagged for the Bursar); a refusal names why and the page comes back as it was.
func (h *handlers) nominate(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	v := web.NewView(r, "web.scholarships.title")
	b := web.BulkOf(r, scholPath+"/"+id.String()+"/nominate")
	ids := make([]uuid.UUID, 0, len(b.Items))
	for _, it := range b.Items {
		ids = append(ids, it.ID)
	}
	alert := v.T("web.scholarships.nominate.none")
	if len(ids) > 0 {
		res, err := h.d.Fees.Nominate(r.Context(), fee.NominateInput{SchemeID: id, StudentIDs: ids, Note: b.Reason})
		if err == nil {
			to := scholPath + "/" + id.String() + "?tab=nominated&done=nominated&n=" + strconv.Itoa(len(res.Awards))
			if res.OverBudget {
				to += "&over=1"
			}
			redirect(w, r, to)
			return
		}
		if denied(err) {
			h.scholNoAccess(w, r)
			return
		}
		alert = message(v.Locale, err)
	}
	w.Header().Set("HX-Replace-Url", b.Back)
	h.renderNominate(w, r, http.StatusUnprocessableEntity, id, alert)
}

// ---------- the Bursar's queue ----------

type nomQueuePage struct {
	R         fee.SchemeRights
	Items     []fee.NominationView
	Faculties map[uuid.UUID]string
}

func (h *handlers) nominationQueue(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.scholarships.title")
	items, err := h.d.Fees.NominationQueue(ctx)
	if err != nil {
		h.scholProblem(w, r, err)
		return
	}
	p := nomQueuePage{R: h.d.Fees.SchemeRights(ctx), Items: items, Faculties: map[uuid.UUID]string{}}
	h.names(ctx, v, p.Faculties, nil)
	web.Render(w, r, http.StatusOK, v, nomQueueView(v, h.moneyShell(r, v, "scholarships"), p))
}

// ---------- a nomination (P2-11 · Bursar approves nominations) ----------

type nominationPage struct {
	R          fee.SchemeRights
	N          fee.NominationView
	Faculty    string
	Programmes map[uuid.UUID]string
	Rows       []fee.AwardView
	Tab        string // nominated, approved, rejected
	Counts     map[string]int
	Report     *c.BulkReportProps

	T    web.Table
	Tabs []c.Tab
	Bulk *c.BulkProps
}

func (h *handlers) nominationPage(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("page"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.scholarships.title")
	n, err := h.d.Fees.GetNomination(ctx, id)
	if err != nil {
		h.scholProblem(w, r, err)
		return
	}
	p := nominationPage{R: h.d.Fees.SchemeRights(ctx), N: n, Programmes: map[uuid.UUID]string{}, Counts: map[string]int{}, Report: web.BulkReportOf(r)}
	faculties := map[uuid.UUID]string{}
	h.names(ctx, v, faculties, p.Programmes)
	p.Faculty = faculties[n.FacultyID]
	p.Tab = r.URL.Query().Get("tab")
	if p.Tab != "approved" && p.Tab != "rejected" {
		p.Tab = "nominated"
	}
	p.T = web.TableOf(r.URL)
	p.T.Path = scholPath + "/nominations/" + id.String()
	p.T.Query.Set("tab", p.Tab)
	for _, a := range n.Awards {
		key := string(a.Status)
		if a.Status == fee.AwardRevoked {
			key = string(fee.AwardApproved)
		}
		p.Counts[key]++
		if key == p.Tab {
			p.Rows = append(p.Rows, a)
		}
	}
	for _, k := range []string{"nominated", "approved", "rejected"} {
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.scholarships.batch.tab." + k), Href: p.T.Href("tab", k), Active: p.Tab == k, Count: strconv.Itoa(p.Counts[k])})
	}
	if p.R.Decide && p.Tab == "nominated" && n.Waiting > 0 {
		approve := c.BulkAction{Label: v.T("web.scholarships.batch.approve"), Value: "approve", Confirm: p.budgetLine(v),
			Submit: v.T("web.scholarships.batch.approve_submit")}
		reject := c.BulkAction{Label: v.T("web.scholarships.batch.reject"), Value: "reject", Danger: true,
			Confirm: v.T("web.scholarships.batch.reject_body"), Reason: v.T("web.scholarships.batch.reject_reason"),
			Submit: v.T("web.scholarships.batch.reject_submit")}
		p.Bulk = &c.BulkProps{Form: "nomination-bulk", Action: p.T.Path, Hidden: p.T.Bulk(v), Selected: v.T("web.table.selected"),
			ClearLabel: v.T("web.table.clear_selection"), Actions: []c.BulkAction{approve, reject}}
	}
	web.Render(w, r, http.StatusOK, v, nominationView(v, h.moneyShell(r, v, "scholarships"), p))
}

// budgetLine is "1,200,000 XAF needed · 700,000 XAF left in the budget", or no cap.
func (p nominationPage) budgetLine(v web.View) string {
	if p.N.BudgetLeft == nil {
		return strconvReplace(v.T("web.scholarships.batch.needed_nocap"), "{needed}", xaf(v, p.N.Needed))
	}
	return strconvReplace(v.T("web.scholarships.batch.needed"), "{needed}", xaf(v, p.N.Needed), "{left}", xaf(v, *p.N.BudgetLeft))
}

// overBudget: the waiting nominations need more than the budget left.
func (p nominationPage) overBudget() bool {
	return p.N.BudgetLeft != nil && p.N.Needed > *p.N.BudgetLeft
}

// decideNomination approves or rejects the ticked awards of a nomination, each its own call
// (ApproveAwards and RejectAwards decide one award per transaction), and shows the page again
// with each outcome.
func (h *handlers) decideNomination(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("verb"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.scholarships.title")
	path := scholPath + "/nominations/" + id.String()
	b := web.BulkOf(r, path)
	n, err := h.d.Fees.GetNomination(ctx, id)
	if err != nil {
		h.scholProblem(w, r, err)
		return
	}
	names := map[uuid.UUID]string{}
	var ids []uuid.UUID
	for _, a := range n.Awards {
		names[a.ID] = a.Student.Name + " · " + a.Student.Matricule
	}
	for _, it := range b.Items {
		if _, ok := names[it.ID]; ok {
			ids = append(ids, it.ID)
		}
	}
	var run web.BulkRun
	done := "web.scholarships.batch.done_approved"
	if len(ids) > 0 {
		var outs []fee.AwardOutcome
		switch b.Do {
		case "approve":
			outs, err = h.d.Fees.ApproveAwards(ctx, ids)
		case "reject":
			done = "web.scholarships.batch.done_rejected"
			outs, err = h.d.Fees.RejectAwards(ctx, ids, b.Reason)
		default:
			http.Redirect(w, r, b.Back, http.StatusSeeOther)
			return
		}
		if err != nil {
			if denied(err) {
				h.scholNoAccess(w, r)
				return
			}
			h.problem(w, r, err)
			return
		}
		for _, o := range outs {
			why := ""
			if o.Error != "" {
				why = codeText(v, o.Error)
			}
			run.Add(names[o.AwardID], why)
		}
	}
	report := run.Report(v, v.T(plural(run.OK, done+"_one", done)),
		v.T(plural(len(run.Failed), "web.scholarships.batch.failed_one", "web.scholarships.batch.failed")))
	rr := web.Replay(w, r, b, report)
	rr.SetPathValue("page", id.String())
	h.nominationPage(w, rr)
}

// estimateNote is "rest already covered" when another award already takes part of the items.
func estimateNote(v web.View, e fee.Eligible) string {
	if len(e.Others) > 0 {
		return v.T("web.scholarships.rest_covered")
	}
	return ""
}

func programmeOf(p map[uuid.UUID]string, id uuid.UUID) string { return p[id] }

func nominatedOn(v web.View, n fee.NominationView) string {
	return dash.ShortDate(v, n.NominatedAt) + " · " + n.NominatedAt.Format("15:04")
}
