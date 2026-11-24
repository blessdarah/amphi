package admin

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"unisys/internal/finance/fee"
	"unisys/internal/platform/money"
	"unisys/web"
	c "unisys/web/components"
)

// A fee structure's late penalty and fee-hold settings (Paper P2-09 "Instalments and penalties"
// and "Fee holds"): two tabs of the structure's page, saved with UpdateStructureRules while it
// is a draft, read-only once published (invoices keep the settings they were issued with).
// Not built: the timeline preview against the calendar, and how many students the settings
// would put on hold today.

// structureTabs are the editor's tabs: items, penalties (instalments and penalties), holds.
var structureTabs = []string{"items", "penalties", "holds"}

func structureTab(s string) string {
	if slices.Contains(structureTabs, s) {
		return s
	}
	return "items"
}

// liftRoles are the roles offered to lift a fee hold by hand; the Bursar always may.
var liftRoles = []string{fee.RoleBursar, "cashier", "registrar", "director_student_affairs", "vice_chancellor", "dean"}

// rulesForm is the penalty and hold settings as typed.
type rulesForm struct {
	PenaltyOn                 bool
	Amount, Type, After, Mode string
	Cap                       string
	Grace, Ignore             string
	Blocks, Lift              map[string]bool
	Reasons                   string // one per line
	Errs                      map[string]string
	Alert                     string
}

func rulesFormOf(r fee.StructureRules) rulesForm {
	f := rulesForm{Type: string(fee.PenaltyFlat), Mode: string(fee.PenaltyPerInstalment), Blocks: map[string]bool{}, Lift: map[string]bool{},
		Errs: map[string]string{}, Grace: strconv.Itoa(r.Holds.GraceDays), Ignore: strconv.FormatInt(int64(r.Holds.IgnoreBelow), 10),
		Reasons: strings.Join(r.Holds.Reasons, "\n")}
	if p := r.Penalty; p != nil {
		f.PenaltyOn, f.Type, f.Mode, f.After = true, string(p.Type), string(p.Mode), strconv.Itoa(p.AfterDays)
		f.Amount = strconv.FormatInt(p.Amount, 10)
		if p.Type == fee.PenaltyPercent {
			f.Amount = percentText(int(p.Amount))
		}
		if p.Cap > 0 {
			f.Cap = strconv.FormatInt(int64(p.Cap), 10)
		}
	}
	for _, b := range r.Holds.Blocks {
		f.Blocks[b] = true
	}
	for _, k := range r.Holds.LiftRoles {
		f.Lift[k] = true
	}
	f.Lift[fee.RoleBursar] = true
	return f
}

// readRules reads the posted part (penalty or holds) over the structure's current rules.
func readRules(v web.View, vals url.Values, part string, cur fee.StructureRules) (rulesForm, fee.StructureRules) {
	f := rulesFormOf(cur)
	out := fee.StructureRules{Penalty: cur.Penalty, Holds: cur.Holds}
	whole := func(key, field string) int {
		n, err := strconv.Atoi(digits(vals.Get(key)))
		if err != nil || n < 0 {
			f.Errs[field] = v.T("web.fees.rules.invalid." + field)
		}
		return n
	}
	switch part {
	case "penalty":
		f.PenaltyOn = vals.Get("penalty.on") != ""
		f.Amount, f.Type, f.Mode = strings.TrimSpace(vals.Get("penalty.amount")), vals.Get("penalty.type"), vals.Get("penalty.mode")
		f.After, f.Cap = strings.TrimSpace(vals.Get("penalty.after")), strings.TrimSpace(vals.Get("penalty.cap"))
		if !f.PenaltyOn {
			out.Penalty = nil
			break
		}
		p := fee.Penalty{Type: fee.PenaltyType(f.Type), Mode: fee.PenaltyMode(f.Mode)}
		if p.Type == fee.PenaltyPercent {
			bp, ok := basisPoints(f.Amount)
			if !ok {
				f.Errs["penalty.amount"] = v.T("web.fees.rules.invalid.penalty.amount")
			}
			p.Amount = int64(bp)
		} else {
			n, ok := amountOf(f.Amount)
			if !ok {
				f.Errs["penalty.amount"] = v.T("web.fees.rules.invalid.penalty.amount")
			}
			p.Amount = int64(n)
		}
		p.AfterDays = whole("penalty.after", "penalty.afterDays")
		if f.Cap != "" {
			n, ok := amountOf(f.Cap)
			if !ok {
				f.Errs["penalty.cap"] = v.T("web.fees.rules.invalid.penalty.cap")
			}
			p.Cap = n
		}
		out.Penalty = &p
	case "holds":
		f.Grace, f.Ignore, f.Reasons = strings.TrimSpace(vals.Get("holds.grace")), strings.TrimSpace(vals.Get("holds.ignore")), vals.Get("holds.reasons")
		f.Blocks, f.Lift = map[string]bool{}, map[string]bool{fee.RoleBursar: true}
		h := fee.HoldSettings{GraceDays: whole("holds.grace", "holds.graceDays"), Blocks: []string{}, LiftRoles: []string{fee.RoleBursar}, Reasons: []string{}}
		if n, ok := amountOf(f.Ignore); ok || f.Ignore == "" {
			h.IgnoreBelow = n
		} else {
			f.Errs["holds.ignoreBelow"] = v.T("web.fees.rules.invalid.holds.ignoreBelow")
		}
		for _, b := range vals["holds.block"] {
			f.Blocks[b] = true
			h.Blocks = append(h.Blocks, b)
		}
		for _, k := range vals["holds.lift"] {
			f.Lift[k] = true
			if k != fee.RoleBursar {
				h.LiftRoles = append(h.LiftRoles, k)
			}
		}
		for _, line := range strings.Split(f.Reasons, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				h.Reasons = append(h.Reasons, line)
			}
		}
		out.Holds = h
	}
	return f, out
}

// saveStructureRules replaces a draft's penalty or hold settings (the posted part).
func (h *handlers) saveStructureRules(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := h.structureID(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	v := web.NewView(r, "web.admin.fees.title")
	part := r.PostForm.Get("part")
	if part != "penalty" && part != "holds" {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	tab := map[string]string{"penalty": "penalties", "holds": "holds"}[part]
	cur, err := h.d.Fees.GetStructure(ctx, id)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	f, rules := readRules(v, r.PostForm, part, cur.Rules)
	if len(f.Errs) == 0 {
		_, err := h.d.Fees.UpdateStructureRules(ctx, id, formVersion(r), rules)
		if err == nil {
			redirect(w, r, "/admin/fees/structures/"+id.String()+"?tab="+tab+"&done=saved")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		field := errField(err)
		if s := v.T("web.fees.rules.invalid." + field); field != "" && s != "web.fees.rules.invalid."+field {
			f.Errs[field] = s
		} else {
			f.Alert = feeMessage(v, err)
		}
	}
	if f.Alert == "" {
		f.Alert = v.T("web.admin.fees.fix")
	}
	w.Header().Set("HX-Replace-Url", "/admin/fees/structures/"+id.String()+"?tab="+tab)
	out := r.Clone(ctx)
	out.URL = &url.URL{Path: r.URL.Path, RawQuery: "tab=" + tab}
	out.Form, out.PostForm = nil, nil
	h.renderFeeStructure(w, out, http.StatusUnprocessableEntity, nil, &f, "")
}

// penaltyMost is what a student late on every instalment pays in penalties at most (the cap
// applied), with the sample invoice's instalments.
func penaltyMost(p *fee.Penalty, inst []fee.SampleInstalment) money.XAF {
	if p == nil {
		return 0
	}
	var total money.XAF
	for i, in := range inst {
		if p.Mode == fee.PenaltyOnce && i > 0 {
			break
		}
		total = total.Add(p.Calc(in.Amount, total))
	}
	return total
}

func penaltyTypes(v web.View) []c.Option {
	return []c.Option{{Value: string(fee.PenaltyFlat), Label: v.T("web.fees.rules.type.flat")}, {Value: string(fee.PenaltyPercent), Label: v.T("web.fees.rules.type.percent")}}
}

func penaltyModes(v web.View) []c.Option {
	return []c.Option{{Value: string(fee.PenaltyPerInstalment), Label: v.T("web.fees.rules.mode.per_instalment")}, {Value: string(fee.PenaltyOnce), Label: v.T("web.fees.rules.mode.once")}}
}

// structureTabsOf are the editor's tab links, the shown one active.
func structureTabsOf(v web.View, p feeStructurePage) []c.Tab {
	base := structureHref(p, "")
	var out []c.Tab
	for _, t := range structureTabs {
		href := base
		if t != "items" {
			href += "?tab=" + t
		}
		tab := c.Tab{Label: v.T("web.fees.rules.tab." + t), Href: href, Active: t == p.Tab}
		if t == "items" {
			tab.Count = strconv.Itoa(len(p.S.Items))
		}
		if len(p.Rules.Errs) > 0 && t != "items" && t == p.Tab {
			tab.Count, tab.Tone = strconv.Itoa(len(p.Rules.Errs)), c.Danger
		}
		out = append(out, tab)
	}
	return out
}

// sampleDue is the last instalment of the sample invoice, for the student's view of a hold.
func sampleDue(p feeStructurePage) (fee.SampleInstalment, bool) {
	if n := len(p.P.Instalments); n > 0 {
		return p.P.Instalments[n-1], true
	}
	return fee.SampleInstalment{}, false
}

func blockedList(v web.View, blocks map[string]bool) string {
	var out []string
	for _, b := range fee.HoldBlocks {
		if blocks[b] {
			out = append(out, strings.ToLower(v.T("hold.block."+b)))
		}
	}
	return strings.Join(out, ", ")
}

func blockedCount(blocks map[string]bool) int {
	n := 0
	for _, b := range fee.HoldBlocks {
		if blocks[b] {
			n++
		}
	}
	return n
}
