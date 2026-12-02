//go:build integration

package web

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/foundation/staff"
	adminweb "unisys/web/admin"
)

// Setup → Staff accounts and Audit log (A-04, A-24, Paper P0-04, P6-24) through the real router:
// the system administrator invites staff (a bad email stays on the drawer), edits a profile,
// is refused a deactivation without a reason, deactivates with one, and resends invites in
// bulk; the Registrar reads accounts but can't invite; the Bursar can't open either page. The
// audit log shows those changes with the client's IP, its Sensitive and Exports tabs, search,
// an entry's drawer, and an export that needs a reason, downloads CSV and is itself logged.
func TestWebStaffAndAuditLog(t *testing.T) {
	a := integrationApp(t)
	a.UseIdentityProvider(&fakeLogins{logins: map[string]staff.Login{}})
	slug := throwawaySchool(t)
	// The throwaway school has a system administrator, a Registrar and a Bursar already.
	admin := webSession(t, a, slug, "sysadmin")
	registrar := webSession(t, a, slug, "registrar")
	bursar := webSession(t, a, slug, "bursar")

	// The list, empty of accounts, with Invite staff for the administrator only.
	st, body, _ := admin.get("/admin/staff")
	contains(t, "admin list", body, "Staff accounts", "Invite staff", `href="/admin/staff"`)
	if st != 200 {
		t.Fatalf("admin list: %d", st)
	}
	st, body, _ = registrar.get("/admin/staff")
	if st != 200 || strings.Contains(body, "Invite staff") {
		t.Fatalf("registrar list: %d invite=%v", st, strings.Contains(body, "Invite staff"))
	}
	if st, _, _ = bursar.get("/admin/staff"); st != 403 {
		t.Fatalf("bursar list: %d", st)
	}

	// Inviting: a bad email stays on the drawer; then two good invites.
	invite := func(given, family, number, email string) (int, string, string) {
		return admin.post("/admin/staff/invite", url.Values{"givenNames": {given}, "familyName": {family}, "staffNumber": {number},
			"contract": {"permanent"}, "email": {email}, "locale": {""}, "back": {"/admin/staff"}})
	}
	st, body, _ = invite("Mirabel", "Ngwa", "HU-ST-01102", "not-an-email")
	if st != 422 || !strings.Contains(body, `id="invite"`) || !strings.Contains(body, `value="Mirabel"`) {
		t.Fatalf("bad email: %d", st)
	}
	if st, _, _ = registrar.post("/admin/staff/invite", url.Values{"givenNames": {"X"}, "familyName": {"Y"}, "staffNumber": {"HU-9"},
		"contract": {"permanent"}, "email": {"x@y.cm"}}); st != 403 {
		t.Fatalf("registrar invite: %d", st)
	}
	st, _, to := invite("Mirabel", "Ngwa", "HU-ST-01102", "m.ngwa@uba.test")
	if st != 303 || !strings.Contains(to, "?tab=roles&done=invited") {
		t.Fatalf("invite: %d %s", st, to)
	}
	record := to[:strings.Index(to, "?")]
	if st, _, _ = invite("Joseph", "Tita", "HU-ST-01087", "j.tita@uba.test"); st != 303 {
		t.Fatalf("second invite: %d", st)
	}
	_, body, _ = admin.get(to)
	contains(t, "record", body, "Mirabel Ngwa", "HU-ST-01102", "Invite sent", "Invite sent. Now give them their roles.",
		"No current roles", "Resend invite", "Deactivate…")

	// The list: both invited, searchable, and all read even one account per query.
	_, body, _ = admin.get("/admin/staff?status=invited")
	contains(t, "invited tab", body, "Mirabel Ngwa", "Joseph Tita", "2 people match")
	pageSize := adminweb.StaffPageSize
	adminweb.StaffPageSize = 1
	_, body, _ = admin.get("/admin/staff?status=invited")
	adminweb.StaffPageSize = pageSize
	contains(t, "one account per query", body, "Mirabel Ngwa", "Joseph Tita", "2 people match")
	_, body, _ = admin.get("/admin/staff?q=HU-ST-0110")
	if !strings.Contains(body, "Mirabel Ngwa") || strings.Contains(body, "Joseph Tita") {
		t.Fatal("search by staff number")
	}

	// Profile: change the phone.
	versionOf := func(page string) string {
		m := regexp.MustCompile(`name="version" value="(\d+)"`).FindStringSubmatch(page)
		if m == nil {
			t.Fatalf("no version in page")
		}
		return m[1]
	}
	_, body, _ = admin.get(record + "?tab=profile")
	st, _, to = admin.post(record, url.Values{"givenNames": {"Mirabel"}, "familyName": {"Ngwa"}, "staffNumber": {"HU-ST-01102"},
		"contract": {"part_time"}, "email": {"m.ngwa@uba.test"}, "phone": {"+237677412290"}, "locale": {"fr"}, "version": {versionOf(body)}})
	if st != 303 || !strings.Contains(to, "done=updated") {
		t.Fatalf("update: %d %s", st, to)
	}
	_, body, _ = admin.get(to)
	contains(t, "profile", body, `value="+237677412290"`, "Saved.")

	// Deactivating needs a reason.
	_, body, _ = admin.get(record + "?tab=roles&dialog=deactivate")
	contains(t, "deactivate dialog", body, "Deactivate Mirabel Ngwa?")
	v := versionOf(body)
	st, body, _ = admin.post(record+"/deactivate", url.Values{"version": {v}, "tab": {"roles"}})
	if st != 422 || !strings.Contains(body, "Give a reason. It goes in the audit log.") {
		t.Fatalf("no reason: %d", st)
	}
	st, _, to = admin.post(record+"/deactivate", url.Values{"version": {v}, "tab": {"roles"}, "reason": {"Left the university"}})
	if st != 303 || !strings.Contains(to, "done=deactivated") {
		t.Fatalf("deactivate: %d %s", st, to)
	}
	_, body, _ = admin.get(to)
	contains(t, "deactivated", body, "Deactivated", "Reactivate…")

	// Bulk: resend Joseph's invite.
	_, body, _ = admin.get("/admin/staff?status=invited")
	box := regexp.MustCompile(`name="id" value="([0-9a-f-]{36}:\d+)"`).FindStringSubmatch(body)
	if box == nil {
		t.Fatal("no bulk box on the invited tab")
	}
	_, body, _ = admin.post("/admin/staff/bulk", url.Values{"do": {"resend"}, "id": {box[1]}, "back": {"/admin/staff?status=invited"}})
	contains(t, "bulk resend", body, "1 invite sent again")

	// The audit log: the Bursar can't read it; the administrator sees the changes and the IP.
	st, body, _ = bursar.get("/admin/audit")
	if st != 403 || !strings.Contains(body, "The full audit log is for system admins and the Registrar") {
		t.Fatalf("bursar audit: %d", st)
	}
	st, body, _ = admin.get("/admin/audit")
	contains(t, "audit", body, "Audit log", "Read-only.", "Invited staff", "Deactivated staff", "Updated staff",
		"HU-ST-01102", "192.0.2.1", "Sensitive",
		// The default date range shows as a chip whose × goes to All time.
		`<span class="c-chip__field">Date is</span> <span class="c-chip__value">Last 7 days</span>`, `href="/admin/audit?period=all"`)
	if st != 200 {
		t.Fatalf("audit: %d", st)
	}
	_, body, _ = registrar.get("/admin/audit?view=sensitive&q=HU-ST-01102")
	contains(t, "registrar sensitive search", body, "Deactivated staff")
	if strings.Contains(body, "Joseph Tita") {
		t.Error("search kept another person's entries")
	}

	// An entry's drawer: what changed and the reason.
	_, body, _ = admin.get("/admin/audit?verb=deactivate")
	m := regexp.MustCompile(`entry=([0-9a-f-]{36})`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no entry link")
	}
	_, body, _ = admin.get("/admin/audit?verb=deactivate&entry=" + m[1])
	contains(t, "drawer", body, `id="entry"`, "What changed", "Status", "Deactivated", "Reason given", "Left the university",
		`href="/admin/staff/`)

	// Export: a reason first; then CSV, and the export is logged.
	_, body, _ = admin.get("/admin/audit?export=1")
	contains(t, "export dialog", body, `id="export"`, "Export audit log", "Reason for export")
	st, body, _ = admin.post("/admin/audit/export", url.Values{"back": {"/admin/audit"}, "values": {"1"}})
	if st != 422 || !strings.Contains(body, "Give a reason. It is saved with the export entry.") {
		t.Fatalf("export without a reason: %d", st)
	}
	st, body, _ = admin.post("/admin/audit/export", url.Values{"back": {"/admin/audit?q=HU-ST-01102"}, "values": {"1"}, "ip": {"1"},
		"reason": {"External audit request"}})
	if st != 200 || !strings.HasPrefix(body, "id,occurred_at,actor") || !strings.Contains(body, "HU-ST-01102") ||
		!strings.Contains(body, "192.0.2.1") || strings.Contains(body, "Joseph") {
		t.Fatalf("export: %d %.300s", st, body)
	}
	// A malformed return address exports the default view rather than failing.
	st, body, _ = admin.post("/admin/audit/export", url.Values{"back": {"/admin/audit%zz"}, "reason": {"Check"}})
	if st != 200 || !strings.HasPrefix(body, "id,occurred_at,actor") {
		t.Fatalf("malformed back: %d %.200s", st, body)
	}
	_, body, _ = admin.get("/admin/audit?view=exports")
	contains(t, "exports tab", body, "Exported the audit log", "2 entries match")
	if st, _, _ = bursar.post("/admin/audit/export", url.Values{"reason": {"x"}}); st != 403 {
		t.Fatalf("bursar export: %d", st)
	}
}

// Past 10,000 matching entries the Audit log stops counting ("10,000+"), and once months have
// left the database for the archive, the whole-history view says so.
func TestWebAuditLogAtScale(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		if _, err := tx.Exec(ctx, `insert into audit_log (id, tenant_id, occurred_at, actor_kind, action, entity_type, entity_id)
			select gen_random_uuid(), $1, now() - (g * interval '1 second'), 'system', 'staff.update', 'staff', gen_random_uuid()
			from generate_series(1, 10050) g`, tid); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into audit_archives (tenant_id, month, object_key, sha256, entries, bytes, pruned_at)
			values ($1, '2024-02-01', 'audit/x/2024-02.jsonl.gz', 'x', 1, 1, now())`, tid)
		return err
	})
	admin := webSession(t, a, slug, "sysadmin")
	st, body, _ := admin.get("/admin/audit")
	if st != 200 {
		t.Fatalf("audit: %d", st)
	}
	contains(t, "capped", body, "More than 10,000 entries match", "10,000+")

	// Past the cap the pages go on: page 401 (25 rows a page) has the next 25 and a next page,
	// page 403 has none; the export dialog counts on its own.
	_, body, _ = admin.get("/admin/audit?page=401")
	contains(t, "page 401", body, "10,001–10,025 of 10,000+", `href="/admin/audit?page=402"`)
	_, body, _ = admin.get("/admin/audit?page=403")
	if strings.Contains(body, `href="/admin/audit?page=404"`) {
		t.Error("a next page after the last")
	}
	_, body, _ = admin.get("/admin/audit?export=1")
	contains(t, "export count", body, "Export 10,050 entries")
	_, body, _ = admin.get("/admin/audit?period=all")
	contains(t, "archived", body, "These months have left the database and are in the archive: February 2024.")
}
