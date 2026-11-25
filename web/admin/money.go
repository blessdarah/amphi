package admin

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"unisys/internal/platform/i18n"
	"unisys/internal/platform/money"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Money (Paper "P2-00 · Money shell"): the module's rail entry and context panel, and what the
// fee structures (A-09, fees.go) and reconciliation (A-10, reconciliation.go) pages share.

// moneyHref is where the rail's Money entry goes: fee structures for those who read them
// (Bursar, VC, Deans), else reconciliation (a cashier); "" (greyed) for anyone else.
func (h *handlers) moneyHref(ctx context.Context) string {
	switch {
	case h.d.Fees != nil && h.d.Fees.CanReadStructures(ctx):
		return "/admin/fees/structures"
	case h.d.Payments != nil && h.d.Payments.CanRead(ctx):
		return "/admin/reconciliation"
	}
	return ""
}

// moneyShell is a Money page's shell; active is the panel item's key.
func (h *handlers) moneyShell(r *http.Request, v web.View, active string) c.ShellProps {
	return h.shell(r, v, "money", active)
}

// moneyPanel fills the Money context panel. Items whose flow isn't built yet show greyed;
// those the caller can't open aren't links.
func (h *handlers) moneyPanel(ctx context.Context, v web.View, p *c.ShellProps, active string) {
	p.Title, p.Tag, p.Footnote = v.T("web.shell.money"), "", v.T("web.admin.rail.money_note")
	item := func(key, label string, icon c.IconName, href, count string) c.NavItem {
		return c.NavItem{Label: label, Icon: icon, Href: href, Count: count, Active: key == active}
	}
	fees, recon, queue := "", "", ""
	if h.d.Fees != nil && h.d.Fees.CanReadStructures(ctx) {
		fees = "/admin/fees/structures"
	}
	if h.d.Payments != nil {
		if rec, err := h.d.Payments.Reconciliation(ctx); err == nil {
			recon = "/admin/reconciliation"
			if n := rec.SlipsToCheck + rec.SlipsToApprove + rec.UnmatchedLines; n > 0 {
				queue = strconv.Itoa(n)
			}
		}
	}
	invoices, invoiceCount, waivers, waiverCount, scholarships := h.moneyDaily(ctx)
	p.Groups = []c.NavGroup{
		{Items: []c.NavItem{item("overview", v.T("web.shell.overview"), c.IconGrid, "", "")}},
		{Label: v.T("web.admin.rail.money_setup"), Items: []c.NavItem{
			item("structures", v.T("web.admin.rail.money_structures"), c.IconList, fees, ""),
			item("channels", v.T("web.admin.rail.money_channels"), c.IconLink, "", ""),
			item("scholarships", v.T("web.admin.rail.money_scholarships"), c.IconBook, scholarships, ""),
		}},
		{Label: v.T("web.admin.rail.money_daily"), Items: []c.NavItem{
			item("invoices", v.T("web.admin.rail.money_invoices"), c.IconList, invoices, invoiceCount),
			item("waivers", v.T("web.fees.waivers.nav"), c.IconCheck, waivers, waiverCount),
			item("payments", v.T("web.admin.rail.money_payments"), c.IconDownload, "", ""),
			item("reconciliation", v.T("web.admin.rail.money_reconciliation"), c.IconUpDown, recon, queue),
		}},
	}
}

// xaf is an amount in whole francs in the page's language: "150,000 XAF", "150 000 XAF".
func xaf(v web.View, n money.XAF) string { return dash.Number(v, int64(n)) + " XAF" }

// ago is how long something has waited: "today", "1 day", "12 days".
func ago(v web.View, t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	days := dash.DaysLeft(dash.Today(t), dash.Today(now))
	if days <= 0 {
		return v.T("web.admin.reconciliation.age.today")
	}
	return count(v.T(plural(days, "web.admin.reconciliation.age.day", "web.admin.reconciliation.age.days")), days)
}

// codeText is an error code's text in the page's language, or the generic failure.
func codeText(v web.View, code string) string {
	if code != "" {
		if s := i18n.T(v.Locale, code); s != code {
			return s
		}
	}
	return v.T("web.setup.problem.failed")
}

// digits keeps an amount as typed with its grouping removed: "150 000", "150,000" → "150000".
func digits(s string) string {
	return strings.NewReplacer(" ", "", ",", "", ".", "", "\u00a0", "", "\u202f", "").Replace(strings.TrimSpace(s))
}

// amountOf reads a whole-franc amount; ok is false when it isn't one.
func amountOf(s string) (money.XAF, bool) {
	n, err := strconv.ParseInt(digits(s), 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return money.XAF(n), true
}

// moneyWidgets lights up the Home's money parts for those who work the reconciliation queues
// (M18): today's collections in place of "Fees collected · comes with M18", and the slips and
// statement lines waiting on them.
func (h *handlers) moneyWidgets(ctx context.Context, v web.View, p *homePage, now time.Time) {
	if h.d.Payments == nil {
		return
	}
	rec, err := h.d.Payments.Reconciliation(ctx)
	if err != nil { // not a cashier or the Bursar
		return
	}
	for i, f := range p.Glance.Figures {
		if f.Label == v.T("web.home.glance.fees") {
			p.Glance.Figures[i] = c.Figure{Label: v.T("web.admin.reconciliation.fig.collected"), Value: dash.Number(v, int64(rec.ConfirmedTodayAmount)),
				Unit: "XAF", Note: count(v.T(plural(rec.ConfirmedToday, "web.admin.reconciliation.n_payment", "web.admin.reconciliation.n_payments")), rec.ConfirmedToday)}
		}
	}
	task := func(n int, one, many, tab string, since time.Time) {
		if n == 0 {
			return
		}
		due, tone := v.T("web.home.waiting.new"), c.Info
		if d := dash.DaysLeft(dash.Today(since), dash.Today(now)); !since.IsZero() && d > 0 {
			due, tone = count(v.T(plural(d, "web.home.waiting.day", "web.home.waiting.days")), d), c.Warning
		}
		p.Tasks = append(p.Tasks, c.TaskRowProps{Icon: c.IconMoney, Tint: "sage", Title: count(v.T(plural(n, one, many)), n),
			Sub: v.T("web.admin.reconciliation.title") + " · " + v.T("web.shell.money"), Href: "/admin/reconciliation?tab=" + tab, Due: due, DueTone: tone})
	}
	if h.d.Payments.CanApprove(ctx) {
		task(rec.SlipsToApprove, "web.admin.reconciliation.task.approve_one", "web.admin.reconciliation.task.approve", "approve", rec.OldestSlip)
	}
	if h.d.Payments.CanConfirm(ctx) {
		task(rec.SlipsToCheck, "web.admin.reconciliation.task.check_one", "web.admin.reconciliation.task.check", "check", rec.OldestSlip)
		task(rec.UnmatchedLines, "web.admin.reconciliation.task.lines_one", "web.admin.reconciliation.task.lines", "lines", rec.OldestUnmatched)
	}
}
