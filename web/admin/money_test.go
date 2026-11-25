package admin

import (
	"context"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/payment"
	"unisys/internal/foundation/calendar"
	"unisys/internal/platform/money"
	c "unisys/web/components"
)

func render(t *testing.T, comp templ.Component) string {
	t.Helper()
	var b strings.Builder
	if err := comp.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func contains(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("missing %q", w)
		}
	}
}

func TestPickYear(t *testing.T) {
	d := func(s string) time.Time { x, _ := time.Parse(time.DateOnly, s); return x }
	now, next, old := uuid.New(), uuid.New(), uuid.New()
	years := []calendar.Year{
		{ID: next, StartsOn: d("2027-09-01"), EndsOn: d("2028-07-31")},
		{ID: now, StartsOn: d("2026-09-01"), EndsOn: d("2027-07-31")},
		{ID: old, StartsOn: d("2025-09-01"), EndsOn: d("2026-07-31")},
	}
	if got, _ := pickYear(years, "", d("2026-11-24")); got != now {
		t.Fatal("today's year")
	}
	if got, _ := pickYear(years, "", d("2026-08-15")); got != now {
		t.Fatal("between years: the next to start")
	}
	if got, _ := pickYear(years, old.String(), d("2026-11-24")); got != old {
		t.Fatal("the year asked for")
	}
	if _, ok := pickYear(nil, "", d("2026-11-24")); ok {
		t.Fatal("no year")
	}
	tabs, others, prev := yearTabs(years, feeYear{ID: now, Code: "2026/27"}, "matrix")
	if len(tabs) != 3 || !tabs[1].Active || len(others) != 2 || prev != old.String() {
		t.Fatalf("tabs %+v others %+v prev %s", tabs, others, prev)
	}
}

func TestReadStructureForm(t *testing.T) {
	v := testView(t, "en")
	f, items, inst := readStructureForm(v, url.Values{
		"item.tuition": {"150 000"}, "item.registration": {"50,000"}, "item.lab": {""},
		"inst0.percent": {"33.33"}, "inst0.due": {"2026-10-15"}, "inst0.blocks": {"1"},
		"inst1.percent": {"66,67"}, "inst1.due": {"2027-02-15"},
		"inst2.percent": {""}, "inst2.due": {""},
	})
	if len(f.Errs) != 0 || len(items) != 2 || items[0].Code != "registration" || items[1].Amount != 150000 {
		t.Fatalf("items %+v errs %v", items, f.Errs)
	}
	if len(inst) != 2 || inst[0].BasisPoints != 3333 || !inst[0].BlocksRegistration || inst[1].BasisPoints != 6667 || inst[1].BlocksRegistration {
		t.Fatalf("instalments %+v", inst)
	}
	f, _, _ = readStructureForm(v, url.Values{"item.tuition": {"lots"}, "inst0.percent": {"33.333"}, "inst0.due": {"soon"}})
	if f.Errs["item.tuition"] == "" || f.Errs["inst0.percent"] == "" || f.Errs["inst0.due"] == "" || f.Items["tuition"] != "lots" {
		t.Fatalf("errors %v", f.Errs)
	}
	if percentText(4050) != "40.5" || percentText(6000) != "60" {
		t.Fatal("percent text")
	}
}

func TestStatementLines(t *testing.T) {
	lines, bad := statementLines("Reference;Amount;Date\nREF-1, 150000, 2026-11-20\r\n\nREF-2\t5 000\t2026-11-21\n")
	if bad != 0 || len(lines) != 2 || lines[1].Amount != 5000 || lines[0].Reference != "REF-1" {
		t.Fatalf("%+v %d", lines, bad)
	}
	if _, bad := statementLines("REF-1, 150000, 2026-11-20\nREF-2, x, 2026-11-21"); bad != 2 {
		t.Fatalf("bad row %d", bad)
	}
}

func TestFeesPageRenders(t *testing.T) {
	v := testView(t, "fr")
	csc, pub, draft := uuid.New(), uuid.New(), uuid.New()
	cov := fee.Coverage{Year: fee.StructureYear{Code: "2027/28"}, Categories: []string{"evening", "regular"}, Missing: 3, Cells: []fee.CoverageCell{
		{ProgrammeID: csc, ProgrammeCode: "BSC-CSC", Level: 100, Category: "evening"},
		{ProgrammeID: csc, ProgrammeCode: "BSC-CSC", Level: 100, Category: "regular", Published: &pub, Draft: &draft, Total: 350000},
		{ProgrammeID: csc, ProgrammeCode: "BSC-CSC", Level: 200, Category: "evening"},
		{ProgrammeID: csc, ProgrammeCode: "BSC-CSC", Level: 200, Category: "regular"},
	}}
	p := feesPage{Manage: true, Year: feeYear{ID: uuid.New(), Code: "2027/28"}, View: "matrix", Cov: cov, Rows: coverageRows(cov),
		Counts: map[string]int{"published": 1, "drafts": 1}, Others: []c.Option{{Value: "x", Label: "2026/27"}}}
	p.New = &newStructureForm{Errs: map[string]string{"category": "Utilisez 2 à 40 minuscules"}}
	p.New.Programmes, p.New.Levels = structureOptions(v, cov)
	body := render(t, feesPageView(v, c.ShellProps{Brand: "UBA"}, p))
	contains(t, body, "Grilles de frais", "Niveau 200", "350\u202f000 XAF", "En vigueur", "Nouvelle version en brouillon", "Aucuns frais",
		`action="/admin/fees/structures"`, "Copier d", "3 non couvertes", `name="_csrf"`, "Utilisez 2 à 40 minuscules", ">BSC-CSC</option>")
	if len(p.Rows) != 2 || len(p.Rows[0].Cells) != 2 {
		t.Fatalf("rows %+v", p.Rows)
	}

	p.Manage, p.New = false, nil
	body = render(t, feesPageView(v, c.ShellProps{Brand: "UBA"}, p))
	if strings.Contains(body, `action="/admin/fees/structures"`) || strings.Contains(body, "Nouvelle grille") {
		t.Error("a reader can't start or copy")
	}
}

func TestStructurePageRenders(t *testing.T) {
	v := testView(t, "en")
	d := func(s string) time.Time { x, _ := time.Parse(time.DateOnly, s); return x }
	s := fee.StructureView{Structure: fee.Structure{ID: uuid.New(), YearID: uuid.New(), Level: 200, Category: "regular", Number: 2, Status: fee.StructureDraft, Version: 3,
		Items:       []fee.StructureItem{{Code: "tuition", Amount: 300000}, {Code: "registration", Amount: 50000}},
		Instalments: []fee.StructureInstalment{{Seq: 1, BasisPoints: 6000, DueOn: d("2027-10-15"), BlocksRegistration: true}}},
		Phase: fee.PhaseDraft, YearCode: "2027/28", ProgrammeCode: "BSC-CSC", Total: 350000}
	prev := fee.StructurePreview{Structure: s, Total: 350000, Lines: []fee.PreviewLine{{Code: "tuition", Label: "Tuition", Amount: 300000}},
		Instalments: []fee.SampleInstalment{{Seq: 1, Amount: 210000, DueOn: d("2027-10-15"), BlocksRegistration: true}},
		Checks:      []fee.Check{{Code: "total_positive", OK: true}, {Code: "instalments_total_100", OK: false}}}
	p := feeStructurePage{Manage: true, S: s, P: prev, Editable: true, Form: formOf(s.Structure)}
	p.Form.Inst = append(p.Form.Inst, instalmentRow{})
	body := render(t, feeStructureView(v, c.ShellProps{}, p))
	contains(t, body, "BSC-CSC · Level 200 · regular", "v2", `name="item.tuition" type="text" value="300000"`, `type="hidden" name="inst0.percent" value="60"`,
		`name="version" value="3"`, "Save draft", "Instalments add up to exactly 100 %", "Not ready to publish yet",
		"350,000 XAF", "210,000 XAF", "x-checks__item--ok", "Instalments and penalties", "Fee holds")
	if !strings.Contains(body, "disabled") {
		t.Error("publish is off until every check passes")
	}

	// Instalments and penalties: the plan (items carried along) and the penalty card.
	s.Rules = fee.StructureRules{Penalty: &fee.Penalty{Amount: 10000, Type: fee.PenaltyFlat, AfterDays: 15, Mode: fee.PenaltyPerInstalment, Cap: 15000},
		Holds: fee.HoldSettings{GraceDays: 15, IgnoreBelow: 5000, Blocks: []string{"registration", "results"}, LiftRoles: []string{"bursar", "registrar"}, Reasons: []string{"Payment promise signed"}}}
	prev.Instalments = append(prev.Instalments, fee.SampleInstalment{Seq: 2, Amount: 140000, DueOn: d("2028-02-15")})
	p.S, p.P, p.Tab, p.Rules = s, prev, "penalties", rulesFormOf(s.Rules)
	body = render(t, feeStructureView(v, c.ShellProps{}, p))
	dump(t, "penalties", body)
	contains(t, body, `name="inst0.percent" type="text" value="60"`, `name="inst1.due"`, `type="hidden" name="item.tuition" value="300000"`,
		"Late payment penalty", `name="penalty.amount" type="text" value="10000"`, `action="/admin/fees/structures/`+s.ID.String()+`/rules"`,
		"pays at most 15,000 XAF in penalties")

	// Fee holds: the settings, the Bursar always lifts, the student's view.
	p.Tab = "holds"
	body = render(t, feeStructureView(v, c.ShellProps{}, p))
	dump(t, "holds", body)
	contains(t, body, `id="rules-form"`, `name="holds.grace" type="text" value="15"`, `name="holds.block" value="results" checked`,
		`name="holds.lift" value="registrar" checked`, "Payment promise signed", "2 of 5 blocked", "You owe 140,000 XAF")
	s.Status, s.Phase = fee.StructurePublished, fee.PhaseActive
	p = feeStructurePage{Manage: true, S: s, P: prev, Form: formOf(s.Structure), Tab: "holds", Rules: rulesFormOf(s.Rules)}
	body = render(t, feeStructureView(v, c.ShellProps{}, p))
	contains(t, body, "Invoices keep the penalty and hold settings")
	if strings.Contains(body, `id="rules-form"`) {
		t.Error("a published structure's settings are read-only")
	}

	s.Status, s.Phase = fee.StructurePublished, fee.PhaseActive
	p = feeStructurePage{Manage: true, S: s, P: prev, Form: formOf(s.Structure)}
	body = render(t, feeStructureView(v, c.ShellProps{}, p))
	contains(t, body, "New version", "In force", "300,000 XAF")
	if strings.Contains(body, `name="item.tuition"`) || strings.Contains(body, "Delete draft") {
		t.Error("a published structure isn't edited")
	}
}

func TestReconciliationRenders(t *testing.T) {
	v := testView(t, "en")
	me, other, stu := uuid.New(), uuid.New(), uuid.New()
	now := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	ref := "REF-1"
	confirmed := money.XAF(149000)
	mine := payment.BankSlip{ID: uuid.New(), StudentID: stu, BankCode: "AFRILAND", Reference: "REF-1", Amount: 150000, Status: payment.SlipConfirmed,
		ConfirmedBy: &me, StatementRef: &ref, ConfirmedAmount: &confirmed, Version: 2, CreatedAt: now.AddDate(0, 0, -3), PaidOn: now}
	theirs := mine
	theirs.ID, theirs.ConfirmedBy, theirs.Reference = uuid.New(), &other, "REF-2"
	p := reconPage{R: payRights{Approve: true, Me: me}, Now: now, Tab: "approve", Slips: []payment.BankSlip{mine, theirs},
		Holders: map[uuid.UUID]payment.Holder{stu: {Name: "Brenda Ngwa", Matricule: "26SC0001"}},
		Rec:     payment.Reconciliation{SlipsToApprove: 2, ConfirmedToday: 3, ConfirmedTodayAmount: 450000, OldestSlip: now.AddDate(0, 0, -3)}}
	// page 2 of 27 slips from one bank: the notice and the page don't follow the links
	p.T = reconTable(httptest.NewRequest("GET", "/admin/reconciliation?tab=approve&bank=AFRILAND&page=2&done=approved&approved=1", nil), "approve")
	reconTableProps(v, &p, 27, map[string]int{"AFRILAND": 20, "UBA": 7}, nil)
	p.Bulk = reconBulk(v, p)
	body := render(t, reconciliationView(v, c.ShellProps{}, p))
	// the Bursar's bulk bar: approve only, a tick box on the slips theirs to approve
	contains(t, body, `<form class="c-bulk" id="recon-bulk" method="post" action="/admin/reconciliation/bulk"`,
		`value="`+theirs.ID.String()+`:2" form="recon-bulk"`, `class="c-bulk__box c-bulk__all" type="checkbox" form="recon-bulk"`,
		`name="back" value="/admin/reconciliation?bank=AFRILAND&amp;page=2&amp;tab=approve"`, `name="do" value="approve"`)
	if strings.Contains(body, `name="do" value="reject"`) {
		t.Error("the Bursar doesn't reject")
	}
	contains(t, body, "Brenda Ngwa", "26SC0001", "149,000 XAF", "typed 150,000 XAF", "You confirmed this", "Approve selected",
		`value="`+theirs.ID.String()+`:2"`, "450,000", "Oldest waiting: 3 days", `action="/admin/reconciliation/approve"`,
		// the records table: chip, match count, pager, tabs and search that keep the filter
		`class="c-filterbar"`, `aria-label="Remove filter: Bank is AFRILAND"`, `href="/admin/reconciliation?tab=approve"`, "27 slips match",
		"26–27 of 27", `href="/admin/reconciliation?bank=AFRILAND&amp;tab=approve" aria-label="Previous page"`,
		`href="/admin/reconciliation?bank=AFRILAND&amp;tab=lines"`, `name="bank" value="AFRILAND"`, `name="tab" value="approve"`,
		`placeholder="Search reference or matricule"`)
	if strings.Contains(body, `value="`+mine.ID.String()+`:2"`) || strings.Contains(body, "Import bank statement") {
		t.Error("the Bursar can't approve their own confirmation, nor import")
	}
	if strings.Contains(body, "approved=1") || strings.Contains(body, "done=") {
		t.Error("one-off notices stay off the table's links")
	}

	pending := theirs
	pending.Status, pending.ConfirmedBy = payment.SlipPending, nil
	fk := "slips/x.jpg"
	pending.FileKey = &fk
	p = reconPage{R: payRights{Confirm: true}, Now: now, Tab: "check", Slips: []payment.BankSlip{pending}, Holders: map[uuid.UUID]payment.Holder{}}
	p.T = reconTable(httptest.NewRequest("GET", "/admin/reconciliation?tab=check&confirm="+pending.ID.String(), nil), "check")
	reconTableProps(v, &p, 1, map[string]int{"AFRILAND": 1}, nil)
	p.Bulk = reconBulk(v, p)
	p.Confirm = &slipForm{Slip: pending, StatementRef: pending.Reference, Errs: map[string]string{"amount": "Enter an amount"}}
	body = render(t, reconciliationView(v, c.ShellProps{}, p))
	contains(t, body, "Import bank statement", "/admin/reconciliation/slips/"+pending.ID.String()+"/file", "?confirm="+pending.ID.String()+"&amp;tab=check",
		"Check slip against the statement", `value="REF-2"`, "Enter an amount",
		`class="c-dropdown c-filterbtn"`, `href="/admin/reconciliation?bank=AFRILAND&amp;tab=check"`, "1 slip matches", "1–1 of 1")
	// the cashier's bar on Slips to check: reject with a reason; confirming stays one at a time
	contains(t, body, `id="recon-bulk"`, `value="`+pending.ID.String()+`:2" form="recon-bulk"`, `name="do" value="reject"`, `name="reason"`, "Reject selected")
	if strings.Contains(body, `name="do" value="approve"`) || strings.Contains(body, `name="do" value="confirm"`) {
		t.Error("a cashier neither approves nor confirms in bulk")
	}

	// Unmatched lines: the cashier closes them in bulk, one outcome and reason; the Bursar can't
	line := payment.StatementLine{ID: uuid.New(), BankCode: "UBA", Reference: "UBA-7", Amount: 5000, Version: 3, PaidOn: now, ImportedAt: now}
	p = reconPage{R: payRights{Confirm: true}, Now: now, Tab: "lines", Lines: []payment.StatementLine{line}}
	p.T = reconTable(httptest.NewRequest("GET", "/admin/reconciliation?tab=lines", nil), "lines")
	reconTableProps(v, &p, 1, map[string]int{"UBA": 1}, nil)
	p.Bulk = reconBulk(v, p)
	p.Report = &c.BulkReportProps{Done: "1 line closed", Failed: "1 couldn't be done", Reasons: []c.BulkFailure{{Name: "UBA-8 · UBA", Why: "It changed"}}}
	body = render(t, reconciliationView(v, c.ShellProps{}, p))
	contains(t, body, `value="`+line.ID.String()+`:3" form="recon-bulk"`, `name="do" value="external"`, `name="do" value="refund"`, "Close as not ours",
		"Close for refund", "UBA-8 · UBA", "1 couldn&#39;t be done")
	p.R = payRights{Approve: true}
	if p.Bulk = reconBulk(v, p); p.Bulk != nil {
		t.Error("the Bursar doesn't close lines")
	}

	// Done: approved and rejected, filtered by status
	p = reconPage{R: payRights{Approve: true}, Now: now, Tab: "done", Holders: map[uuid.UUID]payment.Holder{}}
	p.T = reconTable(httptest.NewRequest("GET", "/admin/reconciliation?tab=done&q=REF", nil), "done")
	reconTableProps(v, &p, 0, map[string]int{}, map[payment.SlipStatus]int{payment.SlipApproved: 4, payment.SlipRejected: 1})
	body = render(t, reconciliationView(v, c.ShellProps{}, p))
	contains(t, body, `href="/admin/reconciliation?q=REF&amp;status=rejected&amp;tab=done"`, "Nothing matches", `value="REF"`)
}

func TestFeeVersionsTable(t *testing.T) {
	v := testView(t, "en")
	year := feeYear{ID: uuid.New(), Code: "2027/28"}
	csc, law := uuid.New(), uuid.New()
	var all []fee.StructureView
	for i := range 30 {
		s := fee.StructureView{Structure: fee.Structure{ID: uuid.New(), ProgrammeID: csc, Level: 100 + 100*(i%3), Category: "regular", Number: 1, Status: fee.StructurePublished, Version: 4},
			Phase: fee.PhaseActive, ProgrammeCode: "BSC-CSC", Total: 350000}
		if i%5 == 0 {
			s.ProgrammeID, s.ProgrammeCode, s.Phase, s.Status, s.Category = law, "LLB", fee.PhaseDraft, fee.StructureDraft, "evening"
		}
		all = append(all, s)
	}
	at := func(raw string) feesPage {
		p := feesPage{Year: year, View: "versions"}
		p.T = feesTable(httptest.NewRequest("GET", raw, nil), year, "versions")
		pageVersions(v, &p, all)
		return p
	}
	y := year.ID.String()
	p := at("/admin/fees/structures?view=versions&page=2&copied=3")
	if len(p.Versions) != 5 || p.Pager.Range != "26–30 of 30" || p.FilterBar.Match != "30 structures match" ||
		p.Pager.Prev != "/admin/fees/structures?view=versions&year="+y {
		t.Fatalf("%d %+v %+v", len(p.Versions), p.Pager, p.FilterBar)
	}
	p = at("/admin/fees/structures?view=versions&programme=" + law.String() + "&page=2")
	if len(p.Versions) != 6 || p.T.Page != 1 || len(p.FilterBar.Chips) != 1 || p.FilterBar.Chips[0].Value != "LLB" ||
		p.FilterBar.Chips[0].Remove != "/admin/fees/structures?view=versions&year="+y {
		t.Fatalf("%d %+v", len(p.Versions), p.FilterBar)
	}
	p = at("/admin/fees/structures?view=versions&q=evening")
	if len(p.Versions) != 6 || p.Search.Hidden["view"] != "versions" || p.Search.Hidden["year"] != y {
		t.Fatalf("%d %+v", len(p.Versions), p.Search)
	}
	body := render(t, feesPageView(v, c.ShellProps{}, p))
	contains(t, body, `class="c-filterbar"`, `class="c-pager"`, "6 structures match", `value="evening"`, "Draft",
		`href="/admin/fees/structures?category=evening&amp;q=evening&amp;view=versions&amp;year=`+y+`"`)
	if p.Bulk = versionsBulk(v, p); p.Bulk != nil || strings.Contains(body, "c-bulk") {
		t.Error("a reader gets no bulk bar")
	}

	// who manages: publish or delete the drafts ticked; only drafts get a box
	p = at("/admin/fees/structures?view=versions")
	p.Manage = true
	p.Bulk = versionsBulk(v, p)
	body = render(t, feesPageView(v, c.ShellProps{}, p))
	contains(t, body, `<form class="c-bulk" id="versions-bulk" method="post" action="/admin/fees/structures/bulk"`,
		`value="`+all[0].ID.String()+`:4" form="versions-bulk"`, `name="do" value="publish"`, `name="do" value="delete"`, "Delete selected",
		`name="back" value="/admin/fees/structures?view=versions&amp;year=`+y+`"`)
	if strings.Contains(body, `value="`+all[1].ID.String()+`:4"`) {
		t.Error("a published structure has no tick box")
	}
	p = at("/admin/fees/structures?view=versions&status=active")
	p.Manage = true
	if versionsBulk(v, p) != nil {
		t.Error("no draft on the page, no bar")
	}
}
