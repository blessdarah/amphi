package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/money"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Money → Scholarships (M17 §10.1, Paper P2-11): the schemes by status with this year's budget
// used, the scheme drawer (type and value, fee items, eligibility conditions as rows with the
// "N students match now" count, renewal, budget cap, funded by), a scheme's record (details,
// budget meter, recipients, approval trail), the Vice-Chancellor's approve or return, the
// Bursar's archive, the Dean's nominations (scholarships_awards.go), the Bursar's decisions on
// them and revocations (asked by a Dean, done by the Bursar). The rules are fee.Service's; the
// pages show only what fee.Service.SchemeRights and each SchemeView allow.
//
// Overlays open from the URL (/new, ?edit=1, ?return=1, ?revoke=<award>), so they work without
// JavaScript; a form posted back with mistakes comes back with its overlay open. The condition
// rows are added and removed with submit buttons (do=add, do=remove:<n>) and the match count is
// refreshed with "Check" (do=check), so the drawer needs no script either.

const scholPath = "/admin/fees/scholarships"

// scholTabs are the list's filter tabs, by scheme status.
var scholTabs = []fee.SchemeStatus{fee.SchemeActive, fee.SchemePending, fee.SchemeDraft, fee.SchemeArchived}

type scholPage struct {
	R        fee.SchemeRights
	List     fee.SchemeList
	Tab      fee.SchemeStatus
	Rows     []fee.SchemeView
	YearCode string
	Flash    string
	Alert    string

	T         web.Table
	Tabs      []c.Tab
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps

	Form *schemeForm // the New scheme drawer
}

// empty: no scheme at all yet (the first-scheme state).
func (p scholPage) empty() bool {
	n := 0
	for _, k := range p.List.Counts {
		n += k
	}
	return n == 0
}

// ---------- the list ----------

func (h *handlers) scholarships(w http.ResponseWriter, r *http.Request) {
	h.renderScholarships(w, r, http.StatusOK, nil)
}

func (h *handlers) newScheme(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !h.d.Fees.SchemeRights(ctx).Manage {
		h.scholNoAccess(w, r)
		return
	}
	v := web.NewView(r, "web.scholarships.title")
	f := presetForm(v, r.URL.Query().Get("preset"))
	h.fillSchemeForm(ctx, v, f)
	h.renderScholarships(w, r, http.StatusOK, f)
}

func (h *handlers) renderScholarships(w http.ResponseWriter, r *http.Request, status int, f *schemeForm) {
	ctx := r.Context()
	v := web.NewView(r, "web.scholarships.title")
	rights := h.d.Fees.SchemeRights(ctx)
	if !rights.Read {
		h.scholNoAccess(w, r)
		return
	}
	list, err := h.d.Fees.ListSchemes(ctx, nil)
	if err != nil {
		h.scholProblem(w, r, err)
		return
	}
	p := scholPage{R: rights, List: list, Form: f, YearCode: h.yearCode(ctx)}
	q := r.URL.Query()
	p.Tab = fee.SchemeStatus(q.Get("tab"))
	if !slices.Contains(scholTabs, p.Tab) {
		p.Tab = fee.SchemeActive
		if rights.Approve && list.Counts[fee.SchemePending] > 0 {
			p.Tab = fee.SchemePending
		}
	}
	p.T = web.TableOf(r.URL)
	p.T.Path = scholPath
	for _, k := range []string{"done", "preset"} {
		p.T.Query.Del(k)
	}
	if r.Method != http.MethodGet || r.URL.Path != scholPath {
		p.T.Query, p.T.Page = url.Values{}, 1
	}
	p.T.Query.Set("tab", string(p.Tab))
	scholTable(v, &p)
	p.Flash = scholFlash(v, q)
	web.Render(w, r, status, v, scholarshipsView(v, h.moneyShell(r, v, "scholarships"), p))
}

// yearCode is the current academic year's code ("2026/27"), or "".
func (h *handlers) yearCode(ctx context.Context) string {
	years, err := h.d.Calendar.ListYears(ctx, nil)
	if err != nil {
		return ""
	}
	id, ok := pickYear(years, "", dash.Today(dash.Now(ctx, h.d.Clock)))
	if !ok {
		return ""
	}
	for _, y := range years {
		if y.ID == id {
			return y.Code
		}
	}
	return ""
}

// scholTable filters the tab's schemes (search on name and code; type and funding filters) and
// builds the table: tabs with counts, search, filters, pager. A school has a few dozen schemes,
// so they are paged in memory.
func scholTable(v web.View, p *scholPage) {
	t := &p.T
	search := strings.ToLower(t.Get("q"))
	kind, funded := t.Get("type"), t.Get("funded")
	var rows []fee.SchemeView
	types, funds := map[string]int{}, map[string]int{}
	for _, s := range p.List.Items {
		if s.Status != p.Tab {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(s.Name+" "+s.Code), search) {
			continue
		}
		fk := fundedKind(s.Scheme)
		types[string(s.Type)]++
		funds[fk]++
		if (kind != "" && string(s.Type) != kind) || (funded != "" && fk != funded) {
			continue
		}
		rows = append(rows, s)
	}
	total := len(rows)
	p.Rows = web.Slice(t, rows)
	p.Pager = t.Pager(v, total, len(p.Rows))
	typeOpts := []web.FilterValue{}
	for _, k := range []fee.SchemeType{fee.SchemePercent, fee.SchemeFixed, fee.SchemeFull} {
		typeOpts = append(typeOpts, web.FilterValue{Value: string(k), Label: v.T("web.scholarships.type." + string(k)), Count: types[string(k)]})
	}
	p.FilterBar = t.Filters(v, v.T(plural(total, "web.scholarships.match_one", "web.scholarships.match")), total,
		web.Filter{Key: "type", Label: v.T("web.scholarships.col.type"), Options: typeOpts},
		web.Filter{Key: "funded", Label: v.T("web.scholarships.col.funded"), Options: []web.FilterValue{
			{Value: "university", Label: v.T("web.scholarships.funded.university"), Count: funds["university"]},
			{Value: "sponsor", Label: v.T("web.scholarships.funded.sponsor"), Count: funds["sponsor"]}}})
	if p.YearCode != "" {
		p.FilterBar.Match = strconvReplace(v.T("web.scholarships.year_is"), "{year}", p.YearCode) + " · " + p.FilterBar.Match
	}
	p.Search = c.SearchProps{Action: scholPath, Value: t.Get("q"), Placeholder: v.T("web.scholarships.search"), Hidden: t.Keep("q")}
	for _, st := range scholTabs {
		tb := c.Tab{Label: v.T("web.scholarships.tab." + string(st)), Href: t.Href("tab", string(st), "q", "", "type", "", "funded", ""),
			Active: p.Tab == st, Count: strconv.Itoa(p.List.Counts[st])}
		if st == fee.SchemePending && p.R.Approve && p.List.Counts[st] > 0 {
			tb.Tone = c.Warning
		}
		p.Tabs = append(p.Tabs, tb)
	}
}

func fundedKind(s fee.Scheme) string {
	if s.FundedBy == "" {
		return "university"
	}
	return "sponsor"
}

// scholFlash is what the last action did, from the redirect's query (known words only).
func scholFlash(v web.View, q url.Values) string {
	switch d := q.Get("done"); d {
	case "created", "saved", "submitted", "approved", "returned", "archived", "revoked", "revoke_asked":
		return v.T("web.scholarships.done." + d)
	case "nominated":
		n, _ := strconv.Atoi(q.Get("n"))
		s := count(v.T(plural(n, "web.scholarships.done.nominated_one", "web.scholarships.done.nominated")), n)
		if q.Get("over") == "1" {
			s += " " + v.T("web.scholarships.done.over_budget")
		}
		return s
	}
	return ""
}

// scholProblem answers an error: 403 the Scholarships no-access page, 404 not found, else the
// general problem page.
func (h *handlers) scholProblem(w http.ResponseWriter, r *http.Request, err error) {
	var e *apperr.Error
	if errors.As(err, &e) {
		switch e.Status {
		case http.StatusForbidden:
			h.scholNoAccess(w, r)
			return
		case http.StatusNotFound:
			web.NotFound(w, r)
			return
		}
	}
	h.problem(w, r, err)
}

// scholNoAccess is P2-11 "No access": who runs scholarships, and who can do what.
func (h *handlers) scholNoAccess(w http.ResponseWriter, r *http.Request) {
	v := web.NewView(r, "web.scholarships.title")
	web.Render(w, r, http.StatusForbidden, v, scholNoAccessView(v, h.moneyShell(r, v, "scholarships")))
}

// ---------- the scheme drawer (P2-11 · New scheme drawer · eligibility rules) ----------

// condFields are the conditions a row can hold, in the order "+ Add condition" offers them.
var condFields = []string{"level", "faculty", "programme", "category", "sex", "cgpa"}

type condRow struct {
	Field, Op, Value string
}

type schemeForm struct {
	ID               uuid.UUID // nil: a new scheme
	Version          int
	Name, Code, Type string
	Value            string
	Items            []string
	Conds            []condRow
	Renewal          string
	Cap              string
	Funded, Sponsor  string // university or sponsor, and the sponsor's name
	Errs             map[string]string
	Alert            string
	Return           string // the VC's reason, when a returned draft is edited

	Match     *int // students meeting the conditions now
	MatchNote string

	// options
	Faculties, Programmes, Categories []c.Option
}

func (f *schemeForm) has(item string) bool { return slices.Contains(f.Items, item) }

// presetForm is a new form, or one of the empty state's common schemes.
func presetForm(v web.View, preset string) *schemeForm {
	f := &schemeForm{Type: string(fee.SchemePercent), Renewal: string(fee.RenewalNone), Funded: "university", Items: []string{"tuition"}, Errs: map[string]string{}}
	switch preset {
	case "merit":
		f.Name, f.Code, f.Type, f.Renewal = v.T("web.scholarships.preset.merit"), "MERIT", string(fee.SchemeFull), string(fee.RenewalYearlyCGPA)
		f.Conds = []condRow{{Field: "cgpa", Op: "ge", Value: "3.60"}}
	case "staff":
		f.Name, f.Code, f.Value = v.T("web.scholarships.preset.staff"), "STAFF", "50"
	case "sponsor":
		f.Name, f.Code, f.Type, f.Funded = v.T("web.scholarships.preset.sponsor"), "SPONSOR", string(fee.SchemeFixed), "sponsor"
	}
	return f
}

// schemeFormOf is the form for editing a draft.
func schemeFormOf(s fee.Scheme) *schemeForm {
	f := &schemeForm{ID: s.ID, Version: s.Version, Name: s.Name, Code: s.Code, Type: string(s.Type), Items: s.Items,
		Renewal: string(s.Renewal), Funded: fundedKind(s), Sponsor: s.FundedBy, Errs: map[string]string{}, Return: s.ReturnReason}
	switch s.Type {
	case fee.SchemePercent:
		f.Value = percentText(int(s.Value))
	case fee.SchemeFixed:
		f.Value = strconv.FormatInt(s.Value, 10)
	}
	if s.BudgetCap > 0 {
		f.Cap = strconv.FormatInt(int64(s.BudgetCap), 10)
	}
	e := s.Eligibility
	switch {
	case e.MinLevel != nil && e.MaxLevel != nil && *e.MinLevel == *e.MaxLevel:
		f.Conds = append(f.Conds, condRow{"level", "eq", strconv.Itoa(*e.MinLevel)})
	default:
		if e.MinLevel != nil {
			f.Conds = append(f.Conds, condRow{"level", "ge", strconv.Itoa(*e.MinLevel)})
		}
		if e.MaxLevel != nil {
			f.Conds = append(f.Conds, condRow{"level", "le", strconv.Itoa(*e.MaxLevel)})
		}
	}
	for _, id := range e.Faculties {
		f.Conds = append(f.Conds, condRow{"faculty", "eq", id.String()})
	}
	for _, id := range e.Programmes {
		f.Conds = append(f.Conds, condRow{"programme", "eq", id.String()})
	}
	for _, cat := range e.Categories {
		f.Conds = append(f.Conds, condRow{"category", "eq", cat})
	}
	if e.Sex != "" {
		f.Conds = append(f.Conds, condRow{"sex", "eq", e.Sex})
	}
	if e.MinCGPA != nil {
		f.Conds = append(f.Conds, condRow{"cgpa", "ge", strconv.FormatFloat(float64(*e.MinCGPA)/100, 'f', 2, 64)})
	}
	return f
}

// readSchemeForm reads the posted drawer: the fields as typed and the action asked (save,
// submit, check, add, remove:<n>).
func readSchemeForm(r *http.Request) (*schemeForm, string) {
	_ = r.ParseForm()
	pf := r.PostForm
	f := &schemeForm{Name: strings.TrimSpace(pf.Get("name")), Code: strings.ToUpper(strings.TrimSpace(pf.Get("code"))),
		Type: pf.Get("type"), Value: strings.TrimSpace(pf.Get("value")), Items: pf["items"], Renewal: pf.Get("renewal"),
		Cap: strings.TrimSpace(pf.Get("cap")), Funded: pf.Get("funded"), Sponsor: strings.TrimSpace(pf.Get("sponsor")), Errs: map[string]string{}}
	f.Version, _ = strconv.Atoi(pf.Get("version"))
	n, _ := strconv.Atoi(pf.Get("conds"))
	for i := range min(n, 20) {
		k := "cond." + strconv.Itoa(i) + "."
		row := condRow{Field: pf.Get(k + "field"), Op: pf.Get(k + "op"), Value: strings.TrimSpace(pf.Get(k + "value"))}
		if slices.Contains(condFields, row.Field) {
			f.Conds = append(f.Conds, row)
		}
	}
	do := pf.Get("do")
	switch {
	case do == "add":
		if fl := pf.Get("add"); slices.Contains(condFields, fl) {
			op := "eq"
			if fl == "level" || fl == "cgpa" {
				op = "ge"
			}
			f.Conds = append(f.Conds, condRow{Field: fl, Op: op})
		}
	case strings.HasPrefix(do, "remove:"):
		if i, err := strconv.Atoi(strings.TrimPrefix(do, "remove:")); err == nil && i >= 0 && i < len(f.Conds) {
			f.Conds = slices.Delete(f.Conds, i, i+1)
		}
	}
	return f, do
}

// input turns the form into the service's input; mistakes go to f.Errs.
func (f *schemeForm) input(v web.View) fee.SchemeInput {
	in := fee.SchemeInput{Code: f.Code, Name: f.Name, Type: fee.SchemeType(f.Type), Items: f.Items, Renewal: fee.Renewal(f.Renewal)}
	switch in.Type {
	case fee.SchemePercent:
		bp, ok := basisPoints(f.Value)
		if !ok || bp <= 0 || bp > 10000 {
			f.Errs["value"] = v.T("web.scholarships.invalid.percent")
		}
		in.Value = int64(bp)
	case fee.SchemeFixed:
		n, ok := amountOf(f.Value)
		if !ok || n <= 0 {
			f.Errs["value"] = v.T("web.scholarships.invalid.amount")
		}
		in.Value = int64(n)
	case fee.SchemeFull:
	default:
		f.Errs["type"] = v.T("web.scholarships.invalid.type")
	}
	if f.Cap != "" {
		n, ok := amountOf(f.Cap)
		switch {
		case !ok:
			f.Errs["cap"] = v.T("web.scholarships.invalid.amount")
		case in.Type == fee.SchemeFixed && n > 0 && in.Value > 0 && int64(n) < in.Value:
			f.Errs["cap"] = strconvReplace(v.T("web.scholarships.invalid.below_one"), "{amount}", xaf(v, money.XAF(in.Value)))
		}
		in.BudgetCap = n
	}
	if f.Funded == "sponsor" {
		if f.Sponsor == "" {
			f.Errs["sponsor"] = v.T("web.scholarships.invalid.sponsor")
		}
		in.FundedBy = f.Sponsor
	}
	in.Eligibility = f.eligibility(v)
	return in
}

// eligibility reads the condition rows; a row that can't be read marks its value.
func (f *schemeForm) eligibility(v web.View) fee.Eligibility {
	e := fee.Eligibility{Faculties: []uuid.UUID{}, Programmes: []uuid.UUID{}, Categories: []string{}}
	bad := func(i int) { f.Errs["cond."+strconv.Itoa(i)] = v.T("web.scholarships.invalid.cond") }
	for i, row := range f.Conds {
		switch row.Field {
		case "level":
			n, err := strconv.Atoi(row.Value)
			if err != nil || n < 100 || n > 900 || n%100 != 0 {
				bad(i)
				continue
			}
			switch row.Op {
			case "le":
				e.MaxLevel = &n
			case "eq":
				e.MinLevel, e.MaxLevel = &n, &n
			default:
				e.MinLevel = &n
			}
		case "faculty", "programme":
			id, err := uuid.Parse(row.Value)
			if err != nil {
				bad(i)
				continue
			}
			if row.Field == "faculty" {
				e.Faculties = append(e.Faculties, id)
			} else {
				e.Programmes = append(e.Programmes, id)
			}
		case "category":
			if row.Value == "" {
				bad(i)
				continue
			}
			e.Categories = append(e.Categories, row.Value)
		case "sex":
			if row.Value != "female" && row.Value != "male" {
				bad(i)
				continue
			}
			e.Sex = row.Value
		case "cgpa":
			x, err := strconv.ParseFloat(strings.ReplaceAll(row.Value, ",", "."), 64)
			if err != nil || x < 0 || x > 4 {
				bad(i)
				continue
			}
			n := int(x*100 + 0.5)
			e.MinCGPA = &n
		}
	}
	return e
}

// hasCGPA: a CGPA row, checked after results.
func (f *schemeForm) hasCGPA() bool {
	return slices.ContainsFunc(f.Conds, func(r condRow) bool { return r.Field == "cgpa" })
}

// fillSchemeForm adds the drawer's choices (faculties, programmes, categories) and, when the
// conditions read, how many students match them now.
func (h *handlers) fillSchemeForm(ctx context.Context, v web.View, f *schemeForm) {
	active := orgunit.StatusActive
	if facs, err := h.d.Units.ListFaculties(ctx, orgunit.Filter{Status: &active}, 500); err == nil {
		for _, u := range facs.Items {
			f.Faculties = append(f.Faculties, c.Option{Value: u.ID.String(), Label: unitName(v, u) + " (" + u.Code + ")"})
		}
	}
	pa := programme.StatusActive
	if page, err := h.d.Programmes.List(ctx, programme.Filter{Status: &pa}, 500); err == nil {
		for _, pr := range page.Items {
			f.Programmes = append(f.Programmes, c.Option{Value: pr.ID.String(), Label: pr.Code + " · " + pick(v.Locale, pr.NameEN, pr.NameFR)})
		}
	}
	cats := []string{"regular"}
	if years, err := h.d.Calendar.ListYears(ctx, nil); err == nil {
		if id, ok := pickYear(years, "", dash.Today(dash.Now(ctx, h.d.Clock))); ok {
			if cov, err := h.d.Fees.StructureCoverage(ctx, id); err == nil && len(cov.Categories) > 0 {
				cats = cov.Categories
			}
		}
	}
	for _, cat := range cats {
		f.Categories = append(f.Categories, c.Option{Value: cat, Label: cat})
	}
	tmp := &schemeForm{Conds: f.Conds, Errs: map[string]string{}}
	e := tmp.eligibility(v)
	for k, s := range tmp.Errs {
		f.Errs[k] = s
	}
	f.Match = nil
	if len(tmp.Errs) == 0 {
		if n, err := h.d.Fees.MatchCount(ctx, e); err == nil {
			f.Match = &n
		}
	}
}

// createScheme posts the New scheme drawer: save as a draft, or save and submit to the VC.
// "Check", "Add condition" and a row's remove re-render the drawer.
func (h *handlers) createScheme(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.scholarships.title")
	f, do := readSchemeForm(r)
	if do != "save" && do != "submit" {
		h.fillSchemeForm(ctx, v, f)
		w.Header().Set("HX-Replace-Url", scholPath+"/new")
		h.renderScholarships(w, r, http.StatusOK, f)
		return
	}
	in := f.input(v)
	if len(f.Errs) == 0 {
		sv, err := h.d.Fees.CreateScheme(ctx, in)
		if err == nil && do == "submit" {
			if _, err := h.d.Fees.SubmitScheme(ctx, sv.ID, sv.Version); err != nil {
				redirect(w, r, scholPath+"/"+sv.ID.String()+"?done=created")
				return
			}
			redirect(w, r, scholPath+"/"+sv.ID.String()+"?done=submitted")
			return
		}
		if err == nil {
			redirect(w, r, scholPath+"/"+sv.ID.String()+"?done=created")
			return
		}
		if denied(err) {
			h.scholNoAccess(w, r)
			return
		}
		schemeError(v, err, f)
	}
	h.fillSchemeForm(ctx, v, f)
	w.Header().Set("HX-Replace-Url", scholPath+"/new")
	h.renderScholarships(w, r, http.StatusUnprocessableEntity, f)
}

// schemeError puts a refusal on its field when it names one, else in the drawer's alert.
func schemeError(v web.View, err error, f *schemeForm) {
	var e *apperr.Error
	if errors.As(err, &e) {
		if e.Code == "scholarship.code_exists" {
			f.Errs["code"] = message(v.Locale, err)
			return
		}
		if field, _ := e.Params["field"].(string); field != "" {
			key := map[string]string{"budgetCap": "cap", "fundedBy": "sponsor"}[field]
			if key == "" {
				key = field
			}
			if strings.HasPrefix(field, "eligibility") {
				key = "conds"
			}
			if s := v.T("web.scholarships.invalid." + key); s != "web.scholarships.invalid."+key {
				f.Errs[key] = s
				return
			}
		}
	}
	f.Alert = message(v.Locale, err)
}

// ---------- the scheme's record (P2-11 · Scheme record) ----------

type schemeRecord struct {
	R          fee.SchemeRights
	S          fee.SchemeView
	YearCode   string
	Match      *int
	Faculties  map[uuid.UUID]string
	Programmes map[uuid.UUID]string
	Flash      string
	Alert      string

	// recipients: ?tab= approved, nominated, revoked, rejected; ?q=, ?page=, ?rows=
	All    []fee.AwardView
	Awards []fee.AwardView
	T      web.Table
	Tabs   []c.Tab
	Search c.SearchProps
	Pager  c.PagerProps
	Tab    fee.AwardStatus

	Edit   *schemeForm
	Return *schemeReasonForm
	Revoke *revokeForm
}

type schemeReasonForm struct {
	Reason string
	Errs   map[string]string
	Alert  string
}

type revokeForm struct {
	Award  fee.AwardView
	Ask    bool // a Dean asking; else the Bursar revoking
	Reason string
	Errs   map[string]string
	Alert  string
}

// recipientTabs are the recipients' filter tabs, by award status.
var recipientTabs = []fee.AwardStatus{fee.AwardApproved, fee.AwardNominated, fee.AwardRevoked, fee.AwardRejected}

func (h *handlers) schemeID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return uuid.Nil, false
	}
	return id, true
}

func (h *handlers) schemeRecordPage(w http.ResponseWriter, r *http.Request) {
	id, ok := h.schemeID(w, r)
	if !ok {
		return
	}
	h.renderScheme(w, r, http.StatusOK, id, nil)
}

// schemeOverlay is an overlay posted back with mistakes.
type schemeOverlay struct {
	edit   *schemeForm
	ret    *schemeReasonForm
	revoke *revokeForm
	alert  string
}

func (h *handlers) renderScheme(w http.ResponseWriter, r *http.Request, status int, id uuid.UUID, o *schemeOverlay) {
	ctx := r.Context()
	v := web.NewView(r, "web.scholarships.title")
	s, err := h.d.Fees.GetScheme(ctx, id)
	if err != nil {
		h.scholProblem(w, r, err)
		return
	}
	p := schemeRecord{R: h.d.Fees.SchemeRights(ctx), S: s, YearCode: h.yearCode(ctx), Faculties: map[uuid.UUID]string{}, Programmes: map[uuid.UUID]string{}}
	if n, err := h.d.Fees.MatchCount(ctx, s.Eligibility); err == nil {
		p.Match = &n
	}
	h.names(ctx, v, p.Faculties, p.Programmes)
	if p.All, err = h.d.Fees.SchemeRecipients(ctx, id, nil, nil); err != nil {
		h.scholProblem(w, r, err)
		return
	}
	q := r.URL.Query()
	p.Tab = fee.AwardStatus(q.Get("tab"))
	if !slices.Contains(recipientTabs, p.Tab) {
		p.Tab = fee.AwardApproved
	}
	p.T = web.TableOf(r.URL)
	p.T.Path = scholPath + "/" + id.String()
	for _, k := range []string{"done", "n", "over", "edit", "return", "revoke"} {
		p.T.Query.Del(k)
	}
	if r.Method != http.MethodGet {
		p.T.Query, p.T.Page = url.Values{}, 1
	}
	p.T.Query.Set("tab", string(p.Tab))
	recipientsTable(v, &p)
	p.Flash = scholFlash(v, q)
	if o == nil {
		o = &schemeOverlay{}
		switch {
		case q.Get("edit") == "1" && s.CanManage:
			o.edit = schemeFormOf(s.Scheme)
			h.fillSchemeForm(ctx, v, o.edit)
		case q.Get("return") == "1" && s.CanApprove:
			o.ret = &schemeReasonForm{Errs: map[string]string{}}
		case q.Get("revoke") != "":
			if a, ok := findAward(p.All, q.Get("revoke")); ok && (p.canRevoke(a) || p.canAskRevoke(a)) {
				o.revoke = &revokeForm{Award: a, Ask: !p.canRevoke(a), Errs: map[string]string{}}
			}
		}
	}
	p.Edit, p.Return, p.Revoke, p.Alert = o.edit, o.ret, o.revoke, o.alert
	web.Render(w, r, status, v, schemeRecordView(v, h.moneyShell(r, v, "scholarships"), p))
}

// names fills the faculty and programme names the pages show.
func (h *handlers) names(ctx context.Context, v web.View, faculties, programmes map[uuid.UUID]string) {
	if faculties != nil {
		if facs, err := h.d.Units.ListFaculties(ctx, orgunit.Filter{}, 500); err == nil {
			for _, u := range facs.Items {
				faculties[u.ID] = unitName(v, u)
			}
		}
	}
	if programmes != nil {
		if page, err := h.d.Programmes.List(ctx, programme.Filter{}, 1000); err == nil {
			for _, pr := range page.Items {
				programmes[pr.ID] = pick(v.Locale, pr.NameEN, pr.NameFR)
			}
		}
	}
}

func findAward(as []fee.AwardView, id string) (fee.AwardView, bool) {
	for _, a := range as {
		if a.ID.String() == id {
			return a, true
		}
	}
	return fee.AwardView{}, false
}

// canRevoke: the Bursar revokes an approved award.
func (p schemeRecord) canRevoke(a fee.AwardView) bool {
	return p.R.Decide && a.Status == fee.AwardApproved
}

// canAskRevoke: a Dean asks to revoke an approved award not already asked about.
func (p schemeRecord) canAskRevoke(a fee.AwardView) bool {
	return p.R.Nominate && !p.R.Decide && a.Status == fee.AwardApproved && a.RevokeRequestedBy == nil
}

// here is the record as it stands, no overlay open.
func (p schemeRecord) here() string { return p.T.Here() }

// recipientsTable filters the scheme's awards by status and search and builds the table.
func recipientsTable(v web.View, p *schemeRecord) {
	t := &p.T
	search := strings.ToLower(t.Get("q"))
	counts := map[fee.AwardStatus]int{}
	var rows []fee.AwardView
	for _, a := range p.All {
		counts[a.Status]++
		if a.Status != p.Tab {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(a.Student.Name+" "+a.Student.Matricule), search) {
			continue
		}
		rows = append(rows, a)
	}
	total := len(rows)
	p.Awards = web.Slice(t, rows)
	p.Pager = t.Pager(v, total, len(p.Awards))
	p.Search = c.SearchProps{Action: t.Path, Value: t.Get("q"), Placeholder: v.T("web.scholarships.search_students"), Hidden: t.Keep("q")}
	for _, st := range recipientTabs {
		tb := c.Tab{Label: v.T("web.scholarships.award_tab." + string(st)), Href: t.Href("tab", string(st), "q", ""), Active: p.Tab == st,
			Count: strconv.Itoa(counts[st])}
		p.Tabs = append(p.Tabs, tb)
	}
}

// awardedTotal is what the shown status's awards come to.
func (p schemeRecord) awardedTotal() money.XAF {
	var t money.XAF
	for _, a := range p.All {
		if a.Status == fee.AwardApproved {
			t += a.Amount
		}
	}
	return t
}

// schemePost runs a record's action: /{id}/{verb}, or a nomination's decision when {id} is
// "nominations" (/nominations/{nomination}). One pattern for both keeps ServeMux from seeing
// /{id}/nominate and /nominations/{id} as overlapping.
func (h *handlers) schemePost(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("id") == "nominations" {
		h.decideNomination(w, r)
		return
	}
	id, ok := h.schemeID(w, r)
	if !ok {
		return
	}
	switch r.PathValue("verb") {
	case "save":
		h.saveScheme(w, r, id)
	case "submit", "approve", "archive":
		h.schemeStep(w, r, id, r.PathValue("verb"))
	case "return":
		h.returnScheme(w, r, id)
	case "nominate":
		h.nominate(w, r, id)
	case "revoke", "request-revoke":
		h.revokeAward(w, r, id, r.PathValue("verb") == "request-revoke")
	default:
		web.NotFound(w, r)
	}
}

// schemeGet is /{id}/nominate, or a nomination's page when {id} is "nominations".
func (h *handlers) schemeGet(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("id") == "nominations" {
		h.nominationPage(w, r)
		return
	}
	id, ok := h.schemeID(w, r)
	if !ok {
		return
	}
	if r.PathValue("page") != "nominate" {
		web.NotFound(w, r)
		return
	}
	h.renderNominate(w, r, http.StatusOK, id, "")
}

// saveScheme posts the edit drawer of a draft: save, or save and submit.
func (h *handlers) saveScheme(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	ctx := r.Context()
	v := web.NewView(r, "web.scholarships.title")
	f, do := readSchemeForm(r)
	f.ID = id
	back := scholPath + "/" + id.String() + "?edit=1"
	if do != "save" && do != "submit" {
		h.fillSchemeForm(ctx, v, f)
		w.Header().Set("HX-Replace-Url", back)
		h.renderScheme(w, r, http.StatusOK, id, &schemeOverlay{edit: f})
		return
	}
	in := f.input(v)
	if len(f.Errs) == 0 {
		sv, err := h.d.Fees.UpdateScheme(ctx, id, f.Version, in)
		if err == nil && do == "submit" {
			_, err = h.d.Fees.SubmitScheme(ctx, id, sv.Version)
			if err == nil {
				redirect(w, r, scholPath+"/"+id.String()+"?done=submitted")
				return
			}
			f.Version = sv.Version
		} else if err == nil {
			redirect(w, r, scholPath+"/"+id.String()+"?done=saved")
			return
		}
		if denied(err) {
			h.scholNoAccess(w, r)
			return
		}
		if errCode(err) == string(apperr.CodeConflict) {
			f.Alert = v.T("web.table.changed")
		} else {
			schemeError(v, err, f)
		}
	}
	h.fillSchemeForm(ctx, v, f)
	w.Header().Set("HX-Replace-Url", back)
	h.renderScheme(w, r, http.StatusUnprocessableEntity, id, &schemeOverlay{edit: f})
}

// schemeStep submits (Bursar), approves (VC) or archives (Bursar) a scheme.
func (h *handlers) schemeStep(w http.ResponseWriter, r *http.Request, id uuid.UUID, verb string) {
	ctx := r.Context()
	v := web.NewView(r, "web.scholarships.title")
	version := formVersion(r)
	var err error
	done := map[string]string{"submit": "submitted", "approve": "approved", "archive": "archived"}[verb]
	switch verb {
	case "submit":
		_, err = h.d.Fees.SubmitScheme(ctx, id, version)
	case "approve":
		_, err = h.d.Fees.ApproveScheme(ctx, id, version)
	case "archive":
		_, err = h.d.Fees.ArchiveScheme(ctx, id, version)
	}
	if err == nil {
		back := scholPath + "/" + id.String() + "?done=" + done
		if r.PostFormValue("from") == "list" {
			back = scholPath + "?tab=" + string(fee.SchemePending) + "&done=" + done
		}
		redirect(w, r, back)
		return
	}
	if denied(err) {
		h.scholNoAccess(w, r)
		return
	}
	alert := message(v.Locale, err)
	if errCode(err) == string(apperr.CodeConflict) {
		alert = v.T("web.table.changed")
	}
	w.Header().Set("HX-Replace-Url", scholPath+"/"+id.String())
	h.renderScheme(w, r, http.StatusUnprocessableEntity, id, &schemeOverlay{alert: alert})
}

// returnScheme: the VC sends a pending scheme back to draft with a reason.
func (h *handlers) returnScheme(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	v := web.NewView(r, "web.scholarships.title")
	f := &schemeReasonForm{Reason: strings.TrimSpace(r.PostFormValue("reason")), Errs: map[string]string{}}
	if f.Reason == "" {
		f.Errs["reason"] = v.T("web.scholarships.invalid.reason")
	} else {
		_, err := h.d.Fees.ReturnScheme(r.Context(), id, formVersion(r), f.Reason)
		if err == nil {
			redirect(w, r, scholPath+"/"+id.String()+"?done=returned")
			return
		}
		if denied(err) {
			h.scholNoAccess(w, r)
			return
		}
		f.Alert = message(v.Locale, err)
	}
	w.Header().Set("HX-Replace-Url", scholPath+"/"+id.String()+"?return=1")
	h.renderScheme(w, r, http.StatusUnprocessableEntity, id, &schemeOverlay{ret: f})
}

// revokeAward: a Dean asks to revoke an award (a reason), or the Bursar revokes it (a reason,
// optional when a Dean gave one).
func (h *handlers) revokeAward(w http.ResponseWriter, r *http.Request, id uuid.UUID, ask bool) {
	ctx := r.Context()
	v := web.NewView(r, "web.scholarships.title")
	award, err := uuid.Parse(r.PostFormValue("award"))
	if err != nil {
		http.Error(w, "bad award", http.StatusBadRequest)
		return
	}
	f := &revokeForm{Ask: ask, Reason: strings.TrimSpace(r.PostFormValue("reason")), Errs: map[string]string{}}
	all, err := h.d.Fees.SchemeRecipients(ctx, id, nil, nil)
	if err != nil {
		h.scholProblem(w, r, err)
		return
	}
	a, ok := findAward(all, award.String())
	if !ok {
		web.NotFound(w, r)
		return
	}
	f.Award = a
	if f.Reason == "" && (ask || a.RevokeRequestedBy == nil) {
		f.Errs["reason"] = v.T("web.scholarships.invalid.reason")
	} else {
		if ask {
			_, err = h.d.Fees.RequestRevoke(ctx, award, formVersion(r), f.Reason)
		} else {
			_, err = h.d.Fees.RevokeAward(ctx, award, formVersion(r), f.Reason)
		}
		if err == nil {
			done := "revoked"
			if ask {
				done = "revoke_asked"
			}
			redirect(w, r, scholPath+"/"+id.String()+"?done="+done)
			return
		}
		if denied(err) {
			h.scholNoAccess(w, r)
			return
		}
		f.Alert = message(v.Locale, err)
		if errCode(err) == string(apperr.CodeConflict) {
			f.Alert = v.T("web.table.changed")
		}
	}
	w.Header().Set("HX-Replace-Url", scholPath+"/"+id.String()+"?revoke="+award.String())
	h.renderScheme(w, r, http.StatusUnprocessableEntity, id, &schemeOverlay{revoke: f})
}

// ---------- labels ----------

// schemeStatus is a scheme's state as a word and a tone ("Full" when at its cap).
func schemeStatus(v web.View, s fee.SchemeView) (string, c.Tone) {
	if s.Status == fee.SchemeActive && s.AtCap {
		return v.T("web.scholarships.status.full"), c.Warning
	}
	tone := map[fee.SchemeStatus]c.Tone{fee.SchemeDraft: c.Neutral, fee.SchemePending: c.Warning, fee.SchemeActive: c.Success,
		fee.SchemeArchived: c.Neutral}[s.Status]
	return v.T("web.scholarships.status." + string(s.Status)), tone
}

// typeTag is the scheme type's tag tone, as in Paper: full blue, percent lilac, fixed peach.
func typeTag(t fee.SchemeType) string {
	return map[fee.SchemeType]string{fee.SchemeFull: "blue", fee.SchemePercent: "lilac", fee.SchemeFixed: "peach"}[t]
}

// schemeValue is "100%", "50%", "75,000 XAF".
func schemeValue(v web.View, s fee.Scheme) string {
	switch s.Type {
	case fee.SchemePercent:
		return percentText(int(s.Value)) + " %"
	case fee.SchemeFixed:
		return xaf(v, money.XAF(s.Value))
	}
	return "100 %"
}

// itemsText is the covered items: "Tuition · Registration".
func itemsText(v web.View, items []string) string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, itemLabel(v, it))
	}
	return strings.Join(out, " · ")
}

// budgetText is "1,800,000 / 2,500,000" or "— / 800,000" (nothing spent yet) or "no cap".
func budgetText(v web.View, s fee.SchemeView) string {
	if s.BudgetCap == 0 {
		return dash.Number(v, int64(s.Spent)) + " · " + v.T("web.scholarships.no_cap")
	}
	spent := dash.Number(v, int64(s.Spent))
	if s.Spent == 0 && s.Status != fee.SchemeActive {
		spent = "—"
	}
	return spent + " / " + dash.Number(v, int64(s.BudgetCap))
}

// budgetPct is the share of the cap spent, 0 to 100.
func budgetPct(s fee.SchemeView) int {
	if s.BudgetCap <= 0 {
		return 0
	}
	return min(int(int64(s.Spent)*100/int64(s.BudgetCap)), 100)
}

// conditionChips are the eligibility conditions as short phrases: "Level ≥ 300", "Faculty = Science".
func conditionChips(v web.View, e fee.Eligibility, faculties, programmes map[uuid.UUID]string) []string {
	var out []string
	if e.MinCGPA != nil {
		out = append(out, "CGPA ≥ "+strconv.FormatFloat(float64(*e.MinCGPA)/100, 'f', 2, 64))
	}
	lv := v.T("web.scholarships.cond.level")
	switch {
	case e.MinLevel != nil && e.MaxLevel != nil && *e.MinLevel == *e.MaxLevel:
		out = append(out, lv+" = "+strconv.Itoa(*e.MinLevel))
	default:
		if e.MinLevel != nil {
			out = append(out, lv+" ≥ "+strconv.Itoa(*e.MinLevel))
		}
		if e.MaxLevel != nil {
			out = append(out, lv+" ≤ "+strconv.Itoa(*e.MaxLevel))
		}
	}
	name := func(m map[uuid.UUID]string, id uuid.UUID) string {
		if n, ok := m[id]; ok {
			return n
		}
		return id.String()[:8]
	}
	if len(e.Faculties) > 0 {
		var ns []string
		for _, id := range e.Faculties {
			ns = append(ns, name(faculties, id))
		}
		out = append(out, v.T("web.scholarships.cond.faculty")+" = "+strings.Join(ns, v.T("web.scholarships.or")))
	}
	if len(e.Programmes) > 0 {
		var ns []string
		for _, id := range e.Programmes {
			ns = append(ns, name(programmes, id))
		}
		out = append(out, v.T("web.scholarships.cond.programme")+" = "+strings.Join(ns, v.T("web.scholarships.or")))
	}
	if len(e.Categories) > 0 {
		out = append(out, v.T("web.scholarships.cond.category")+" = "+strings.Join(e.Categories, v.T("web.scholarships.or")))
	}
	if e.Sex != "" {
		out = append(out, v.T("web.scholarships.cond.sex")+" = "+v.T("web.scholarships.sex."+e.Sex))
	}
	return out
}

// schemeSub is the list row's second line: the code's items and its first conditions.
func schemeSub(v web.View, s fee.Scheme) string {
	parts := []string{itemsText(v, s.Items)}
	if chips := conditionChips(v, s.Eligibility, nil, nil); len(chips) > 0 && s.Eligibility.MinCGPA != nil {
		parts = append(parts, chips[0])
	}
	return strings.Join(parts, " · ")
}

// trailStep is one step of the approval trail.
type trailStep struct {
	Label string
	When  time.Time
	Done  bool
}

func schemeTrail(v web.View, s fee.Scheme) []trailStep {
	steps := []trailStep{{Label: v.T("web.scholarships.trail.created"), When: s.CreatedAt, Done: true}}
	sub := trailStep{Label: v.T("web.scholarships.trail.submitted")}
	if s.SubmittedAt != nil {
		sub.When, sub.Done = *s.SubmittedAt, true
	}
	app := trailStep{Label: v.T("web.scholarships.trail.approved")}
	if s.ApprovedAt != nil {
		app.When, app.Done = *s.ApprovedAt, true
	}
	steps = append(steps, sub, app)
	if s.ArchivedAt != nil {
		steps = append(steps, trailStep{Label: v.T("web.scholarships.trail.archived"), When: *s.ArchivedAt, Done: true})
	}
	return steps
}

// renewalText is the renewal rule in words.
func renewalText(v web.View, s fee.Scheme) string {
	return v.T("web.scholarships.renewal." + string(s.Renewal))
}

// fundedText is "University budget" or the sponsor.
func fundedText(v web.View, s fee.Scheme) string {
	if s.FundedBy == "" {
		return v.T("web.scholarships.funded.university_budget")
	}
	return s.FundedBy
}

// awardStatus is an award's state as a word and a tone.
func awardStatus(v web.View, a fee.AwardView) (string, c.Tone) {
	if a.Status == fee.AwardApproved && a.RevokeRequestedBy != nil {
		return v.T("web.scholarships.award.revoke_asked"), c.Warning
	}
	tone := map[fee.AwardStatus]c.Tone{fee.AwardNominated: c.Info, fee.AwardApproved: c.Success, fee.AwardRejected: c.Neutral,
		fee.AwardRevoked: c.Danger}[a.Status]
	return v.T("web.scholarships.award." + string(a.Status)), tone
}

func schemeDate(v web.View, t *time.Time) string {
	if t == nil {
		return "—"
	}
	return dash.ShortDate(v, *t)
}

// onlyIf is name when on, else "".
func onlyIf(name string, on bool) string {
	if on {
		return name
	}
	return ""
}

// scholClasses joins the class names that aren't empty.
func scholClasses(names ...string) string { return join(" ", names...) }
