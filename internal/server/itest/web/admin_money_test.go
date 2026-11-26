//go:build integration

package web

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/finance/payment"
	"unisys/internal/server/servertest"
)

// moneyFiles stands in for object storage: every presigned upload counts as done.
type moneyFiles struct{ sizes map[string]int64 }

func (f moneyFiles) PresignPut(key, _ string, _ time.Duration) (string, error) {
	f.sizes[key] = 1000
	return "http://store/" + key, nil
}
func (moneyFiles) PresignGet(key string, _ time.Duration) (string, error) {
	return "http://store/" + key, nil
}
func (f moneyFiles) Size(_ context.Context, key string) (int64, bool, error) {
	s, ok := f.sizes[key]
	return s, ok, nil
}

// moneySchool is a throwaway school with Money on: one active programme (BSC-CSC, 3 levels), a
// current year, a cashier, and two students on the programme, each with an invoice.
func moneySchool(t *testing.T, a *App) (slug string, year, programme uuid.UUID, start time.Time) {
	t.Helper()
	slug = throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"cashier": "cashier", "stu1": "student", "stu2": "student"})
	today := time.Now().UTC().Truncate(24 * time.Hour)
	start = today.AddDate(0, -2, 0)
	year, programme = uuid.New(), uuid.New()
	faculty, dept := uuid.New(), uuid.New()
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		exec := func(q string, args ...any) error { _, err := tx.Exec(ctx, q, args...); return err }
		steps := []func() error{
			func() error {
				return exec(`update tenants set licensed_modules = '{M06,M17,M18}', enabled_modules = '{M06,M17,M18}' where id = $1`, tid)
			},
			func() error {
				return exec(`update role_assignments set scope_type = 'self' where tenant_id = $1 and user_id = any($2)`, tid,
					[]uuid.UUID{servertest.SeedID(slug, "user:stu1"), servertest.SeedID(slug, "user:stu2")})
			},
			func() error {
				return exec(`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, published_at) values ($1, $2, $3, $4, $5, 'published', now())`,
					year, tid, fmt.Sprintf("%d/%02d", start.Year(), (start.Year()+1)%100), start, today.AddDate(0, 8, 0))
			},
			func() error {
				return exec(`insert into org_units (id, tenant_id, type, code, name_en, name_fr, parent_id) values
					($1,$3,'faculty','SC','Science','Sciences',null),($2,$3,'department','CSC','CS','Info',$1)`, faculty, dept, tid)
			},
			func() error {
				return exec(`insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values ($1,$2,$2,0),($1,$3,$3,0),($1,$2,$3,1)`, tid, faculty, dept)
			},
			func() error {
				return exec(`insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
					levels, total_credits, mode, min_semester_credits, max_semester_credits, status, activated_at) values
					($1,$2,$3,'BSC-CSC','CS','Info','licence','BSc','Licence',3,180,'full_time',6,18,'active',now())`, programme, tid, dept)
			},
		}
		// The invoices hang off a structure of another (closed) programme, so the matrix starts empty.
		structure, old := uuid.New(), uuid.New()
		steps = append(steps, func() error {
			return exec(`insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
				levels, total_credits, mode, min_semester_credits, max_semester_credits, status, activated_at) values
				($1,$2,$3,'BSC-OLD','Old','Ancien','licence','BSc','Licence',3,180,'full_time',6,18,'closed',now())`, old, tid, dept)
		}, func() error {
			return exec(`insert into fee_structures (id, tenant_id, academic_year_id, programme_id, level, category, version, status, published_at)
				values ($1, $2, $3, $4, 200, 'regular', 1, 'published', now())`, structure, tid, year, old)
		})
		for i, u := range []string{"stu1", "stu2"} {
			student, invoice := servertest.SeedID(slug, "student:"+u), servertest.SeedID(slug, "invoice:"+u)
			steps = append(steps, func() error {
				if err := exec(`insert into students (id, tenant_id, person_id, application_id, matricule, programme_id, curriculum_version_id,
					faculty_id, level, category, status) values ($1, $2, $3, $4, $5, $6, $7, $8, 200, 'regular', 'active')`,
					student, tid, servertest.SeedID(slug, "person:"+u), uuid.New(), fmt.Sprintf("26SC%04d", i+1), programme, uuid.New(), faculty); err != nil {
					return err
				}
				if err := exec(`insert into invoices (id, tenant_id, student_id, academic_year_id, structure_id, status, total, issued_at)
					values ($1, $2, $3, $4, $5, 'issued', 350000, now())`, invoice, tid, student, year, structure); err != nil {
					return err
				}
				return exec(`insert into invoice_instalments (tenant_id, invoice_id, seq, amount, due_on, blocks_registration) values
					($1, $2, 1, 150000, $3, true), ($1, $2, 2, 200000, $4, false)`, tid, invoice, today.AddDate(0, 0, -5), today.AddDate(0, 2, 0))
			})
		}
		for _, s := range steps {
			if err := s(); err != nil {
				return err
			}
		}
		return nil
	})
	a.UsePaymentFakes(payment.NewAggregator(payment.AggregatorConfig{BaseURL: "http://127.0.0.1:1", Secret: "x"}), moneyFiles{sizes: map[string]int64{}})
	return slug, year, programme, start
}

var versionField = regexp.MustCompile(`name="version" value="(\d+)"`)

func versionIn(t *testing.T, body string) string {
	t.Helper()
	m := versionField.FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no version on the page")
	}
	return m[1]
}

// A-09 and A-10 in the web app: the Bursar drafts, prices and publishes a fee structure; a
// cashier confirms a bank slip and the Bursar approves it; a statement line is imported,
// assigned and closed.
func TestWebMoney(t *testing.T) {
	a := integrationApp(t)
	slug, year, programme, start := moneySchool(t, a)
	bursar, cashier := webSession(t, a, slug, "bursar"), webSession(t, a, slug, "cashier")
	day := func(n int) string { return start.AddDate(0, 0, n).Format(time.DateOnly) }

	// The matrix: the programme's levels in the one category in use, nothing priced yet.
	st, body, _ := bursar.get("/admin/fees/structures")
	if st != 200 || !strings.Contains(body, "BSC-CSC") || !strings.Contains(body, "No fees") || !strings.Contains(body, "3 not covered") ||
		!strings.Contains(body, `href="/admin/fees/structures"`) {
		t.Fatalf("matrix: %d", st)
	}
	if st, _, _ := cashier.get("/admin/fees/structures"); st != 403 {
		t.Fatalf("a cashier doesn't read fee structures: %d", st)
	}

	// Start a draft from a cell, price it, publish it.
	st, _, to := bursar.post("/admin/fees/structures", url.Values{"year": {year.String()}, "programme": {programme.String()},
		"level": {"100"}, "category": {"regular"}})
	if st != 303 || !strings.HasPrefix(to, "/admin/fees/structures/") {
		t.Fatalf("start: %d %s", st, to)
	}
	page := to
	st, body, _ = bursar.get(page)
	if st != 200 || !strings.Contains(body, "Save draft") || !strings.Contains(body, "Not ready to publish yet") {
		t.Fatalf("draft page: %d", st)
	}
	form := url.Values{"version": {versionIn(t, body)}, "item.tuition": {"300 000"}, "item.registration": {"50000"},
		"inst0.percent": {"60"}, "inst0.due": {day(30)}, "inst0.blocks": {"1"}, "inst1.percent": {"40"}, "inst1.due": {day(150)}}
	bad := cloneValues(form)
	bad.Set("inst1.percent", "forty")
	if st, body, _ := bursar.post(page, bad); st != 422 || !strings.Contains(body, "Enter a share above 0") || !strings.Contains(body, `value="300 000"`) {
		t.Fatalf("bad save: %d", st)
	}
	if st, _, back := bursar.post(page, form); st != 303 || back != page+"?done=saved" {
		t.Fatalf("save: %d %s", st, back)
	}
	st, body, _ = bursar.get(page)
	if st != 200 || !strings.Contains(body, "Ready to publish") || !strings.Contains(body, "350,000 XAF") || !strings.Contains(body, "210,000 XAF") {
		t.Fatalf("saved: %d", st)
	}
	if st, _, back := bursar.post(page+"/publish", url.Values{"version": {versionIn(t, body)}}); st != 303 || back != page+"?done=published" {
		t.Fatalf("publish: %d %s", st, back)
	}
	if st, body, _ := bursar.get(page); st != 200 || !strings.Contains(body, "In force") || !strings.Contains(body, "New version") ||
		strings.Contains(body, `name="item.tuition"`) {
		t.Fatalf("published: %d", st)
	}
	if st, body, _ := bursar.get("/admin/fees/structures?year=" + year.String()); st != 200 || !strings.Contains(body, "2 not covered") {
		t.Fatalf("matrix after publishing: %d", st)
	}

	// A new version, then deleting that draft.
	st, _, next := bursar.post(page+"/new-version", url.Values{})
	if st != 303 || next == page || !strings.HasSuffix(next, "?done=version") {
		t.Fatalf("new version: %d %s", st, next)
	}
	next = strings.TrimSuffix(next, "?done=version")
	_, body, _ = bursar.get(next + "?delete=1")
	if !strings.Contains(body, "Delete the draft") {
		t.Fatal("delete dialog")
	}
	if st, _, back := bursar.post(next+"/delete", url.Values{"version": {versionIn(t, body)}, "year": {year.String()}}); st != 303 ||
		back != "/admin/fees/structures?year="+year.String() {
		t.Fatalf("delete: %d %s", st, back)
	}

	// A student's bank slip: the cashier confirms it, the Bursar approves it.
	stu := servertest.As(t, a, slug, "stu1")
	st, up := stu.Do("POST", "/v1/me/bank-slips/upload-url", map[string]any{"contentType": "image/jpeg"})
	if st != 200 {
		t.Fatalf("upload url: %d %v", st, up)
	}
	today := time.Now().UTC().Format(time.DateOnly)
	st, slip := stu.Do("POST", "/v1/me/bank-slips", map[string]any{"bankCode": "AFRILAND", "reference": "REF-1001", "amount": 150000,
		"paidOn": today, "fileKey": up["fileKey"]})
	if st != 201 {
		t.Fatalf("slip: %d %v", st, slip)
	}
	sid := slip["id"].(string)
	st, body, _ = cashier.get("/admin/reconciliation")
	if st != 200 || !strings.Contains(body, "REF-1001") || !strings.Contains(body, "stu1 Test") || !strings.Contains(body, "Import bank statement") {
		t.Fatalf("cashier queue: %d", st)
	}
	if st, _, to := cashier.get("/admin/reconciliation/slips/" + sid + "/file"); st != 303 || !strings.HasPrefix(to, "http://store/") {
		t.Fatalf("photo: %d %s", st, to)
	}
	st, body, _ = cashier.get("/admin/reconciliation?tab=check&confirm=" + sid)
	if st != 200 || !strings.Contains(body, "Check slip against the statement") {
		t.Fatalf("confirm drawer: %d", st)
	}
	if st, _, back := cashier.post("/admin/reconciliation/slips/"+sid+"/confirm", url.Values{"version": {"1"}, "statementRef": {"REF-1001"}}); st != 303 ||
		back != "/admin/reconciliation?tab=check&done=confirmed" {
		t.Fatalf("confirm: %d %s", st, back)
	}
	if st, _, _ := cashier.post("/admin/reconciliation/approve", url.Values{"only": {sid + ":2"}}); st != 403 {
		t.Fatalf("a cashier doesn't approve: %d", st)
	}
	if st, body, _ := bursar.get("/home"); st != 200 || !strings.Contains(body, "1 bank slip to approve") {
		t.Fatalf("bursar's home: %d", st)
	}
	st, body, _ = bursar.get("/admin/reconciliation?tab=approve")
	if st != 200 || !strings.Contains(body, sid+":2") || strings.Contains(body, "Import bank statement") {
		t.Fatalf("bursar queue: %d", st)
	}
	if st, _, back := bursar.post("/admin/reconciliation/approve", url.Values{"only": {sid + ":2"}}); st != 303 ||
		back != "/admin/reconciliation?tab=approve&done=approved&approved=1" {
		t.Fatalf("approve: %d %s", st, back)
	}
	if st, body, _ := bursar.get("/admin/reconciliation?tab=done"); st != 200 || !strings.Contains(body, "REF-1001") || !strings.Contains(body, "Approved") {
		t.Fatalf("done: %d", st)
	}

	// A statement: one line nobody claimed, assigned to the second student; another closed.
	lines := "Reference, Amount, Date\nREF-2002, 5000, " + today + "\nREF-3003; 7000; " + today
	if st, body, _ := cashier.post("/admin/reconciliation/import", url.Values{"bank": {"AFRILAND"}, "lines": {"REF-8, 100, " + today + "\nREF-9, lots, today"}}); st != 422 ||
		!strings.Contains(body, "Line 2 isn") {
		t.Fatalf("bad import: %d", st)
	}
	st, _, back := cashier.post("/admin/reconciliation/import", url.Values{"bank": {"afriland"}, "lines": {lines}})
	if st != 303 || !strings.Contains(back, "imported=2") || !strings.Contains(back, "unmatched=2") {
		t.Fatalf("import: %d %s", st, back)
	}
	st, body, _ = cashier.get("/admin/reconciliation?tab=lines")
	if st != 200 || !strings.Contains(body, "REF-2002") || !strings.Contains(body, "REF-3003") {
		t.Fatalf("lines: %d", st)
	}
	lineID := func(ref string) string {
		var id uuid.UUID
		owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
			return tx.QueryRow(ctx, `select id from bank_statement_lines where tenant_id = $1 and reference = $2`, tid, ref).Scan(&id)
		})
		return id.String()
	}
	l2, l3 := lineID("REF-2002"), lineID("REF-3003")
	if st, body, _ := cashier.post("/admin/reconciliation/lines/"+l2+"/assign", url.Values{"version": {"1"}, "matricule": {"26SC9999"}, "reason": {"Phone call"}}); st != 422 ||
		!strings.Contains(body, "No student has this matricule") {
		t.Fatalf("unknown matricule: %d", st)
	}
	if st, _, back := cashier.post("/admin/reconciliation/lines/"+l2+"/assign", url.Values{"version": {"1"}, "matricule": {"26sc0002"}, "reason": {"Phone call"}}); st != 303 ||
		back != "/admin/reconciliation?tab=lines&done=assigned" {
		t.Fatalf("assign: %d %s", st, back)
	}
	if st, _, back := cashier.post("/admin/reconciliation/lines/"+l3+"/close", url.Values{"version": {"1"}, "outcome": {"external"}, "reason": {"Not ours"}}); st != 303 ||
		back != "/admin/reconciliation?tab=lines&done=closed" {
		t.Fatalf("close: %d %s", st, back)
	}
	if st, body, _ := bursar.get("/admin/reconciliation?tab=approve"); st != 200 || !strings.Contains(body, "REF-2002") || !strings.Contains(body, "stu2 Test") {
		t.Fatalf("assigned line waits for the Bursar: %d", st)
	}

	// The queues as records tables: search by reference or matricule, filter by status and bank, pages.
	for _, q := range []string{"REF-1001", "26sc0001"} {
		if st, body, _ := bursar.get("/admin/reconciliation?tab=done&q=" + q); st != 200 || !strings.Contains(body, "REF-1001") || !strings.Contains(body, "1 slip matches") {
			t.Fatalf("done, searching %s: %d", q, st)
		}
	}
	if st, body, _ := bursar.get("/admin/reconciliation?tab=done&q=NOPE"); st != 200 || strings.Contains(body, "REF-1001") || !strings.Contains(body, "Nothing matches") {
		t.Fatalf("done, no match: %d", st)
	}
	st, body, _ = bursar.get("/admin/reconciliation?tab=done&status=approved")
	if st != 200 || !strings.Contains(body, "REF-1001") || !strings.Contains(body, `aria-label="Remove filter: Status is Approved"`) ||
		!strings.Contains(body, `href="/admin/reconciliation?tab=done"`) {
		t.Fatalf("done, approved: %d", st)
	}
	if st, body, _ := bursar.get("/admin/reconciliation?tab=done&status=rejected"); st != 200 || strings.Contains(body, "REF-1001") {
		t.Fatalf("done, rejected: %d", st)
	}
	var many strings.Builder
	for i := range 26 {
		fmt.Fprintf(&many, "UBA-%03d, %d, %s\n", i+1, 1000+i, today)
	}
	for bank, text := range map[string]string{"UBA": many.String(), "ECOBANK": "ECO-1, 500, " + today + "\nECO-2, 600, " + today} {
		if st, _, back := cashier.post("/admin/reconciliation/import", url.Values{"bank": {bank}, "lines": {text}}); st != 303 || !strings.Contains(back, "done=imported") {
			t.Fatalf("import %s: %d %s", bank, st, back)
		}
	}
	st, body, _ = cashier.get("/admin/reconciliation?tab=lines")
	if st != 200 || !strings.Contains(body, "1–25 of 28") || !strings.Contains(body, "28 lines match") ||
		!strings.Contains(body, `href="/admin/reconciliation?page=2&amp;tab=lines"`) || !strings.Contains(body, `href="/admin/reconciliation?bank=ECOBANK&amp;tab=lines"`) {
		t.Fatalf("lines, page 1: %d", st)
	}
	st, body, _ = cashier.get("/admin/reconciliation?tab=lines&page=2")
	if st != 200 || !strings.Contains(body, "26–28 of 28") || !strings.Contains(body, `href="/admin/reconciliation?tab=lines" aria-label="Previous page"`) ||
		!strings.Contains(body, `href="/admin/reconciliation?bank=UBA&amp;tab=lines"`) || // a filter goes back to page 1
		!strings.Contains(body, `href="/admin/reconciliation?rows=50&amp;tab=lines"`) {
		t.Fatalf("lines, page 2: %d", st)
	}
	st, body, _ = cashier.get("/admin/reconciliation?tab=lines&bank=ECOBANK")
	if st != 200 || !strings.Contains(body, "ECO-1") || strings.Contains(body, "UBA-001") || !strings.Contains(body, "2 lines match") ||
		!strings.Contains(body, `aria-label="Remove filter: Bank is ECOBANK"`) || !strings.Contains(body, `name="bank" value="ECOBANK"`) {
		t.Fatalf("lines, one bank: %d", st)
	}
	if st, body, _ := cashier.get("/admin/reconciliation?tab=lines&q=uba-026"); st != 200 || !strings.Contains(body, "UBA-026") || !strings.Contains(body, "1 line matches") {
		t.Fatalf("lines, search: %d", st)
	}
	// an overlay opened from page 2 keeps the page
	st, body, _ = cashier.get("/admin/reconciliation?tab=lines&page=2")
	if i := strings.Index(body, "&amp;page=2&amp;tab=lines"); st != 200 || i < 0 || !strings.Contains(body[max(0, i-60):i], "assign=") {
		t.Fatalf("lines, page 2 actions: %d", st)
	}

	// All versions of the year: a status filter and a pager.
	st, body, _ = bursar.get("/admin/fees/structures?view=versions&year=" + year.String())
	if st != 200 || !strings.Contains(body, "BSC-CSC") || !strings.Contains(body, "BSC-OLD") || !strings.Contains(body, "2 structures match") ||
		!strings.Contains(body, `class="c-pager"`) || !strings.Contains(body, "1–2 of 2") ||
		!strings.Contains(body, `href="/admin/fees/structures?status=active&amp;view=versions&amp;year=`+year.String()+`"`) {
		t.Fatalf("versions: %d", st)
	}
	st, body, _ = bursar.get("/admin/fees/structures?view=versions&programme=" + programme.String() + "&year=" + year.String())
	if st != 200 || !strings.Contains(body, "BSC-CSC") || strings.Count(body, "BSC-OLD") != 1 || !strings.Contains(body, `<span class="c-menu__label">BSC-OLD</span>`) ||
		!strings.Contains(body, "1 structure matches") ||
		!strings.Contains(body, `aria-label="Remove filter: Programme is BSC-CSC"`) {
		t.Fatalf("versions, one programme: %d", st)
	}
	st, body, _ = bursar.get("/admin/fees/structures?view=versions&status=draft&year=" + year.String())
	if st != 200 || strings.Contains(body, `href="`+page+`"`) ||
		!strings.Contains(body, "No fee structure matches") || !strings.Contains(body, `aria-label="Remove filter: Status is Draft"`) {
		t.Fatalf("versions, drafts: %d", st)
	}
}

// Bulk actions on Money's tables (Paper "09 Tables"): a cashier rejects slips and closes lines,
// the Bursar approves slips and publishes or deletes fee drafts, many at once. Each row runs
// its own service call: a stale version and a slip the Bursar confirmed themselves are named
// in the report and left as they were; a reason is required where one is; who lacks the right
// gets no bar, and posting anyway changes nothing.
func TestWebMoneyBulk(t *testing.T) {
	a := integrationApp(t)
	slug, year, programme, start := moneySchool(t, a)
	addPeople(t, a, slug, map[string]string{"vc": "vice_chancellor"})
	bursar, cashier, vc := webSession(t, a, slug, "bursar"), webSession(t, a, slug, "cashier"), webSession(t, a, slug, "vc")
	today := time.Now().UTC().Format(time.DateOnly)
	box := func(id string, version int) string { return id + ":" + strconv.Itoa(version) }
	status := func(table, id string) string {
		var s string
		owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
			err := tx.QueryRow(ctx, `select status from `+table+` where tenant_id = $1 and id = $2`, tid, id).Scan(&s)
			if errors.Is(err, pgx.ErrNoRows) {
				s, err = "gone", nil
			}
			return err
		})
		return s
	}
	has := func(what, body string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Fatalf("%s: missing %q", what, w)
			}
		}
	}
	slip := func(stu, ref string) string {
		s := servertest.As(t, a, slug, stu)
		st, up := s.Do("POST", "/v1/me/bank-slips/upload-url", map[string]any{"contentType": "image/jpeg"})
		if st != 200 {
			t.Fatalf("upload url: %d %v", st, up)
		}
		st, b := s.Do("POST", "/v1/me/bank-slips", map[string]any{"bankCode": "AFRILAND", "reference": ref, "amount": 150000, "paidOn": today, "fileKey": up["fileKey"]})
		if st != 201 {
			t.Fatalf("slip %s: %d %v", ref, st, b)
		}
		return b["id"].(string)
	}
	p1, p2, p3, p4 := slip("stu1", "CHK-001"), slip("stu2", "CHK-002"), slip("stu1", "CHK-003"), slip("stu2", "CHK-004")
	check := "/admin/reconciliation?tab=check"

	// Slips to check: the cashier's bar rejects (confirming needs each slip's statement); the Bursar has none.
	if st, body, _ := bursar.get(check); st != 200 || strings.Contains(body, `id="recon-bulk"`) || strings.Contains(body, "c-bulk__check") {
		t.Fatalf("bursar's check tab: %d", st)
	}
	st, body, _ := cashier.get(check)
	if st != 200 {
		t.Fatalf("cashier's check tab: %d", st)
	}
	has("cashier's check tab", body, `<form class="c-bulk" id="recon-bulk" method="post" action="/admin/reconciliation/bulk"`,
		`value="`+box(p1, 1)+`" form="recon-bulk"`, `name="do" value="reject"`, `name="back" value="/admin/reconciliation?tab=check"`)
	if strings.Contains(body, `name="do" value="approve"`) {
		t.Fatal("a cashier approves in bulk")
	}
	// no reason: nothing rejected
	if _, body, _ := cashier.post("/admin/reconciliation/bulk", url.Values{"do": {"reject"}, "back": {check}, "id": {box(p1, 1)}}); !strings.Contains(body, "Give a reason.") ||
		status("bank_slips", p1) != "pending" {
		t.Fatal("rejected without a reason")
	}
	// the Bursar can't reject
	if st, body, _ := bursar.post("/admin/reconciliation/bulk", url.Values{"do": {"reject"}, "reason": {"No"}, "back": {check}, "id": {box(p1, 1)}}); st != 200 ||
		!strings.Contains(body, "1 couldn&#39;t be done") || status("bank_slips", p1) != "pending" {
		t.Fatalf("bursar rejects: %d", st)
	}
	// one rejected, one stale
	st, body, _ = cashier.post("/admin/reconciliation/bulk", url.Values{"do": {"reject"}, "reason": {"Blurry photo"}, "back": {check}, "id": {box(p1, 1), box(p2, 5)}})
	if st != 200 {
		t.Fatalf("bulk reject: %d", st)
	}
	has("bulk reject", body, "1 slip rejected", "1 couldn&#39;t be done", "CHK-002 · 26SC0002", "It changed since you loaded the page")
	if status("bank_slips", p1) != "rejected" || status("bank_slips", p2) != "pending" {
		t.Fatalf("after bulk reject: %s %s", status("bank_slips", p1), status("bank_slips", p2))
	}

	// Slips to approve: the cashier confirms three; one is marked as confirmed by the Bursar.
	for _, id := range []string{p2, p3, p4} {
		if st, _, _ := cashier.post("/admin/reconciliation/slips/"+id+"/confirm", url.Values{"version": {"1"}, "statementRef": {"STM-" + id[:8]}}); st != 303 {
			t.Fatalf("confirm %s: %d", id, st)
		}
	}
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		_, err := tx.Exec(ctx, `update bank_slips set confirmed_by = $3 where tenant_id = $1 and id = $2`, tid, p3, seedID(slug, "user:bursar"))
		return err
	})
	approve := "/admin/reconciliation?tab=approve"
	st, body, _ = bursar.get(approve)
	if st != 200 {
		t.Fatalf("bursar's approve tab: %d", st)
	}
	has("bursar's approve tab", body, `id="recon-bulk"`, `value="`+box(p2, 2)+`" form="recon-bulk"`, `name="do" value="approve"`, "Approve selected")
	if strings.Contains(body, `value="`+box(p3, 2)+`" form="recon-bulk"`) || strings.Contains(body, `name="do" value="reject"`) {
		t.Fatal("the Bursar ticks a slip they confirmed, or rejects")
	}
	st, body, _ = cashier.get(approve)
	if st != 200 {
		t.Fatalf("cashier's approve tab: %d", st)
	}
	has("cashier's approve tab", body, `value="`+box(p3, 2)+`" form="recon-bulk"`, `name="do" value="reject"`)
	if strings.Contains(body, `name="do" value="approve"`) {
		t.Fatal("a cashier approves in bulk")
	}
	if _, body, _ := cashier.post("/admin/reconciliation/bulk", url.Values{"do": {"approve"}, "back": {approve}, "id": {box(p2, 2)}}); !strings.Contains(body, "1 couldn&#39;t be done") ||
		status("bank_slips", p2) != "confirmed_by_cashier" {
		t.Fatal("a cashier approved")
	}
	// one approved; one the Bursar confirmed; one stale
	st, body, _ = bursar.post("/admin/reconciliation/bulk", url.Values{"do": {"approve"}, "back": {approve}, "id": {box(p2, 2), box(p3, 2), box(p4, 9)}})
	if st != 200 {
		t.Fatalf("bulk approve: %d", st)
	}
	has("bulk approve", body, "1 slip approved", "2 couldn&#39;t be done", "CHK-003 · 26SC0001", "You confirmed this, so someone else must approve it",
		"CHK-004 · 26SC0002", "It changed since you loaded the page")
	if status("bank_slips", p2) != "approved" || status("bank_slips", p3) != "confirmed_by_cashier" || status("bank_slips", p4) != "confirmed_by_cashier" {
		t.Fatalf("after bulk approve: %s %s %s", status("bank_slips", p2), status("bank_slips", p3), status("bank_slips", p4))
	}

	// Unmatched lines: the cashier closes them with one outcome and reason (assigning needs a student each).
	if st, _, back := cashier.post("/admin/reconciliation/import", url.Values{"bank": {"UBA"}, "lines": {"LIN-001, 1000, " + today + "\nLIN-002, 2000, " + today + "\nLIN-003, 3000, " + today}}); st != 303 ||
		!strings.Contains(back, "unmatched=3") {
		t.Fatalf("import: %d %s", st, back)
	}
	lineID := func(ref string) string {
		var id uuid.UUID
		owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
			return tx.QueryRow(ctx, `select id from bank_statement_lines where tenant_id = $1 and reference = $2`, tid, ref).Scan(&id)
		})
		return id.String()
	}
	l1, l2, l3 := lineID("LIN-001"), lineID("LIN-002"), lineID("LIN-003")
	lines := "/admin/reconciliation?tab=lines"
	if _, body, _ := bursar.get(lines); strings.Contains(body, `id="recon-bulk"`) {
		t.Fatal("the Bursar closes lines in bulk")
	}
	_, body, _ = cashier.get(lines)
	has("cashier's lines", body, `value="`+box(l1, 1)+`" form="recon-bulk"`, `name="do" value="external"`, `name="do" value="refund"`)
	if _, body, _ := cashier.post("/admin/reconciliation/bulk", url.Values{"do": {"external"}, "back": {lines}, "id": {box(l1, 1)}}); !strings.Contains(body, "Give a reason.") ||
		status("bank_statement_lines", l1) != "unmatched" {
		t.Fatal("closed without a reason")
	}
	st, body, _ = cashier.post("/admin/reconciliation/bulk", url.Values{"do": {"refund"}, "reason": {"Paid twice"}, "back": {lines}, "id": {box(l1, 1), box(l2, 4)}})
	if st != 200 {
		t.Fatalf("bulk close: %d", st)
	}
	has("bulk close", body, "1 line closed", "1 couldn&#39;t be done", "LIN-002 · UBA", "It changed since you loaded the page")
	if status("bank_statement_lines", l1) != "refund_requested" || status("bank_statement_lines", l2) != "unmatched" {
		t.Fatalf("after bulk close: %s %s", status("bank_statement_lines", l1), status("bank_statement_lines", l2))
	}
	if _, body, _ := bursar.post("/admin/reconciliation/bulk", url.Values{"do": {"external"}, "reason": {"x"}, "back": {lines}, "id": {box(l3, 1)}}); !strings.Contains(body, "1 couldn&#39;t be done") ||
		status("bank_statement_lines", l3) != "unmatched" {
		t.Fatal("the Bursar closed a line")
	}

	// All versions: the Bursar publishes and deletes drafts in bulk; the VC reads, with no bar.
	draft := func(level string) string {
		st, _, to := bursar.post("/admin/fees/structures", url.Values{"year": {year.String()}, "programme": {programme.String()}, "level": {level}, "category": {"regular"}})
		if st != 303 || !strings.HasPrefix(to, "/admin/fees/structures/") {
			t.Fatalf("draft %s: %d %s", level, st, to)
		}
		return strings.TrimPrefix(to, "/admin/fees/structures/")
	}
	d1, d2, d3 := draft("100"), draft("200"), draft("300")
	_, body, _ = bursar.get("/admin/fees/structures/" + d1)
	day := func(n int) string { return start.AddDate(0, 0, n).Format(time.DateOnly) }
	if st, _, _ := bursar.post("/admin/fees/structures/"+d1, url.Values{"version": {versionIn(t, body)}, "item.tuition": {"300000"}, "item.registration": {"50000"},
		"inst0.percent": {"100"}, "inst0.due": {day(30)}}); st != 303 {
		t.Fatalf("price d1: %d", st)
	}
	versions := "/admin/fees/structures?view=versions&year=" + year.String()
	st, body, _ = bursar.get(versions)
	if st != 200 {
		t.Fatalf("bursar's versions: %d", st)
	}
	has("bursar's versions", body, `<form class="c-bulk" id="versions-bulk" method="post" action="/admin/fees/structures/bulk"`,
		`value="`+box(d1, 2)+`" form="versions-bulk"`, `value="`+box(d2, 1)+`" form="versions-bulk"`, `name="do" value="publish"`, `name="do" value="delete"`)
	if st, body, _ := vc.get(versions); st != 200 || !strings.Contains(body, "BSC-CSC") || strings.Contains(body, `id="versions-bulk"`) || strings.Contains(body, "c-bulk__check") {
		t.Fatalf("vc's versions: %d", st)
	}
	if st, body, _ := vc.post("/admin/fees/structures/bulk", url.Values{"do": {"delete"}, "back": {versions}, "id": {box(d3, 1)}}); st != 200 ||
		!strings.Contains(body, "1 couldn&#39;t be done") || status("fee_structures", d3) != "draft" {
		t.Fatalf("vc deletes: %d", st)
	}
	// one published; one not ready; one stale
	st, body, _ = bursar.post("/admin/fees/structures/bulk", url.Values{"do": {"publish"}, "back": {versions}, "id": {box(d1, 2), box(d2, 1), box(d3, 7)}})
	if st != 200 {
		t.Fatalf("bulk publish: %d", st)
	}
	has("bulk publish", body, "1 structure published", "2 couldn&#39;t be done", "BSC-CSC · Level 200 · regular · v1", "The fee structure isn&#39;t ready to publish",
		"BSC-CSC · Level 300 · regular · v1", "It changed since you loaded the page", `class="c-pager"`)
	if status("fee_structures", d1) != "published" || status("fee_structures", d2) != "draft" || status("fee_structures", d3) != "draft" {
		t.Fatalf("after bulk publish: %s %s %s", status("fee_structures", d1), status("fee_structures", d2), status("fee_structures", d3))
	}
	st, body, _ = bursar.post("/admin/fees/structures/bulk", url.Values{"do": {"delete"}, "back": {versions}, "id": {box(d2, 1), box(d3, 1)}})
	if st != 200 || !strings.Contains(body, "2 drafts deleted") || status("fee_structures", d2) != "gone" || status("fee_structures", d3) != "gone" {
		t.Fatalf("bulk delete: %d", st)
	}
}
