//go:build integration

package comms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/server"
	"unisys/internal/server/servertest"
	"unisys/internal/tenancy"
)

// A throwaway school: faculty SC with departments CSC and MAT, a programme in each, students
// stu1 and stu2 in BSc CS (levels 200 and 300) and stu3 in BSc Maths, a HOD of CSC and a Dean.
type rig struct {
	t                 *testing.T
	a                 *server.App
	slug              string
	tenant            tenancy.Tenant
	faculty, csc, mat uuid.UUID
	progCSC           uuid.UUID
	students          map[string]uuid.UUID
}

func expect(t *testing.T, what string, want, got int, body map[string]any) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %d, want %d: %v", what, got, want, body)
	}
}

func newRig(t *testing.T) *rig {
	a := servertest.Start(t)
	slug := servertest.ThrowawaySchool(t)
	servertest.AddPeople(t, a, slug, map[string]string{"hod": "", "dean": "", "stu1": "student", "stu2": "student", "stu3": "student"})
	r := &rig{t: t, a: a, slug: slug, faculty: uuid.New(), csc: uuid.New(), mat: uuid.New(), progCSC: uuid.New(), students: map[string]uuid.UUID{}}
	progMAT, year := uuid.New(), uuid.New()
	servertest.Owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		exec := func(sql string, args ...any) error { _, err := tx.Exec(ctx, sql, args...); return err }
		user := func(l string) uuid.UUID { return servertest.SeedID(slug, "user:"+l) }
		steps := []func() error{
			func() error {
				return exec(`update tenants set licensed_modules = '{M06,M28}', enabled_modules = '{M06,M28}' where id = $1`, tid)
			},
			func() error {
				n := time.Now()
				return exec(`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, version, published_at)
					values ($1,$2,'2026/27',$3,$4,'published',1,now())`, year, tid, n.AddDate(0, -2, 0), n.AddDate(0, 8, 0))
			},
			func() error {
				return exec(`insert into org_units (id, tenant_id, type, code, name_en, name_fr, parent_id) values
					($1,$4,'faculty','SC','Science','Sciences',null),($2,$4,'department','CSC','CS','Info',$1),($3,$4,'department','MAT','Maths','Maths',$1)`,
					r.faculty, r.csc, r.mat, tid)
			},
			func() error {
				return exec(`insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values
					($1,$2,$2,0),($1,$3,$3,0),($1,$4,$4,0),($1,$2,$3,1),($1,$2,$4,1)`, tid, r.faculty, r.csc, r.mat)
			},
			func() error {
				return exec(`insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
					levels, total_credits, mode, status, activated_at) values
					($1,$3,$4,'BSC-CSC','CS','Info','licence','BSc','Licence',3,180,'full_time','active',now()),
					($2,$3,$5,'BSC-MAT','Maths','Maths','licence','BSc','Licence',3,180,'full_time','active',now())`, r.progCSC, progMAT, tid, r.csc, r.mat)
			},
			func() error {
				return exec(`insert into role_assignments (id, tenant_id, user_id, role, scope_type, scope_id, valid_from, granted_by) values
					($1,$3,$4,'hod','department',$6,'2026-01-01',$4),($2,$3,$5,'dean','faculty',$7,'2026-01-01',$5)`,
					uuid.New(), uuid.New(), tid, user("hod"), user("dean"), r.csc, r.faculty)
			},
			func() error {
				for i, s := range []struct {
					login string
					prog  uuid.UUID
					level int
				}{{"stu1", r.progCSC, 200}, {"stu2", r.progCSC, 300}, {"stu3", progMAT, 200}} {
					id := servertest.SeedID(slug, "student:"+s.login)
					r.students[s.login] = id
					if err := exec(`update role_assignments set scope_type = 'self' where tenant_id = $1 and user_id = $2`, tid, user(s.login)); err != nil {
						return err
					}
					if err := exec(`insert into students (id, tenant_id, person_id, application_id, matricule, programme_id, curriculum_version_id,
						faculty_id, level, category, status) values ($1,$2,$3,$4,$5,$6,$7,$8,$9,'regular','active')`,
						id, tid, servertest.SeedID(slug, "person:"+s.login), uuid.New(), fmt.Sprintf("26SC%04d", i+1), s.prog, uuid.New(),
						r.faculty, s.level); err != nil {
						return err
					}
					if err := exec(`insert into student_year_enrolments (tenant_id, student_id, academic_year_id, level, enrolled_at)
						values ($1,$2,$3,$4,now())`, tid, id, year, s.level); err != nil {
						return err
					}
				}
				return nil
			},
		}
		for _, s := range steps {
			if err := s(); err != nil {
				return err
			}
		}
		return nil
	})
	r.tenant = servertest.TenantBySlug(t, a, slug)
	return r
}

func (r *rig) as(u string) servertest.Caller { return servertest.As(r.t, r.a, r.slug, u) }

// deliver hands an event to its subscribers twice: the second time must change nothing.
func (r *rig) deliver(typ string, payload any) uuid.UUID {
	r.t.Helper()
	b, _ := json.Marshal(payload)
	e := outbox.Envelope{ID: uuid.New(), TenantID: r.tenant.ID, Type: typ, AggregateID: uuid.New(), Seq: 1, Payload: b, OccurredAt: time.Now()}
	ctx := actor.With(tenancy.With(context.Background(), r.tenant), actor.System(actor.KindSystem))
	for range 2 {
		if err := r.a.Deliver(ctx, e); err != nil {
			r.t.Fatalf("%s: %v", typ, err)
		}
	}
	return e.ID
}

func (r *rig) inbox(c servertest.Caller, query, lang string) map[string]any {
	r.t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/v1/me/inbox"+query, nil)
	req.Host = c.Host
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if lang != "" {
		req.Header.Set("Accept-Language", lang)
	}
	rec := httptest.NewRecorder()
	r.a.Handler().ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	expect(r.t, "inbox", 200, rec.Code, out)
	return out
}

func items(b map[string]any) []map[string]any {
	var out []map[string]any
	for _, i := range b["items"].([]any) {
		out = append(out, i.(map[string]any))
	}
	return out
}

func titles(b map[string]any) []string {
	var out []string
	for _, i := range items(b) {
		out = append(out, i["title"].(string))
	}
	return out
}

func TestNotificationsFromEvents(t *testing.T) {
	r := newRig(t)
	stu1 := r.as("stu1")
	receipt := uuid.New()
	r.deliver("finance.ReceiptIssued.v1", map[string]any{"paymentId": uuid.New(), "receiptId": receipt,
		"studentId": r.students["stu1"], "receiptNumber": "RCT-2026-000007"})
	r.deliver("lifecycle.DocumentReviewed.v1", map[string]any{"studentId": r.students["stu1"], "detail": "birth_certificate", "accepted": false})
	r.deliver("lifecycle.RegistrationExceptionDecided.v1", map[string]any{"exceptionId": uuid.New(), "studentId": r.students["stu1"],
		"kind": "late", "status": "pending"}) // nobody to tell yet
	r.deliver("finance.HoldLifted.v1", map[string]any{"holdId": uuid.New(), "studentId": uuid.New(), "kind": "registration"}) // unknown student

	b := r.inbox(stu1, "", "")
	list := items(b)
	if len(list) != 2 || b["unread"].(float64) != 2 {
		t.Fatalf("inbox: %v", b)
	}
	paid := list[1] // oldest last
	if paid["kind"] != "payment_confirmed" || paid["title"] != "Payment confirmed" || paid["critical"] != true {
		t.Fatalf("%v", paid)
	}
	if paid["body"] != "Your payment was received. Receipt RCT-2026-000007 is ready." {
		t.Fatalf("body: %v", paid["body"])
	}
	link := paid["link"].(map[string]any)
	if link["screen"] != "receipt" || link["params"].(map[string]any)["receiptId"] != receipt.String() {
		t.Fatalf("link: %v", link)
	}
	fr := items(r.inbox(stu1, "", "fr"))
	if fr[1]["title"] != "Paiement confirmé" {
		t.Fatalf("fr: %v", fr[1])
	}
	if got := items(r.inbox(r.as("stu2"), "", "")); len(got) != 0 {
		t.Fatalf("stu2 sees stu1's notifications: %v", got)
	}

	st, body := stu1.Do("POST", "/v1/me/inbox/personal/"+list[0]["id"].(string)+"/read", nil)
	expect(t, "read", 204, st, body)
	st, body = r.as("stu2").Do("POST", "/v1/me/inbox/personal/"+list[1]["id"].(string)+"/read", nil)
	expect(t, "someone else's", 404, st, body)
	st, body = stu1.Do("GET", "/v1/me/inbox/unread-count", nil)
	expect(t, "count", 200, st, body)
	if body["unread"].(float64) != 1 {
		t.Fatalf("%v", body)
	}
	if got := items(r.inbox(stu1, "?unread=true", "")); len(got) != 1 || got[0]["kind"] != "payment_confirmed" {
		t.Fatalf("unread only: %v", got)
	}
}

func TestAnnouncements(t *testing.T) {
	r := newRig(t)
	hod, dean, registrar := r.as("hod"), r.as("dean"), r.as("registrar")
	post := func(c servertest.Caller, audience map[string]any, title string, critical bool) (int, map[string]any) {
		return c.Do("POST", "/v1/announcements", map[string]any{"audience": audience, "titleEn": title, "bodyEn": title + " body",
			"titleFr": title + " (fr)", "bodyFr": "corps", "critical": critical})
	}
	csc, mat, fac := r.csc.String(), r.mat.String(), r.faculty.String()

	st, b := post(hod, map[string]any{"type": "department", "id": csc}, "CSC meeting", false)
	expect(t, "HOD to own department", 201, st, b)
	if b["reach"].(float64) != 2 {
		t.Fatalf("reach: %v", b)
	}
	st, b = post(hod, map[string]any{"type": "department", "id": mat}, "x", false)
	expect(t, "HOD to another department", 403, st, b)
	st, b = post(hod, map[string]any{"type": "faculty", "id": fac}, "x", false)
	expect(t, "HOD to the faculty", 403, st, b)
	st, b = post(hod, map[string]any{"type": "institution"}, "x", false)
	expect(t, "HOD to everyone", 403, st, b)
	st, b = post(hod, map[string]any{"type": "programme", "id": r.progCSC.String(), "level": 300}, "L300 project fair", false)
	expect(t, "HOD to a programme level", 201, st, b)
	st, b = post(dean, map[string]any{"type": "department", "id": fac}, "x", false)
	expect(t, "a faculty passed as a department", 422, st, b)
	st, b = post(dean, map[string]any{"type": "faculty", "id": fac}, "Faculty week", false)
	expect(t, "Dean to faculty", 201, st, b)
	if b["reach"].(float64) != 3 {
		t.Fatalf("reach: %v", b)
	}
	st, b = post(registrar, map[string]any{"type": "institution"}, "Campus closed", true)
	expect(t, "Registrar to everyone", 201, st, b)
	closed := b
	st, b = r.as("stu1").Do("POST", "/v1/announcements", map[string]any{"audience": map[string]any{"type": "institution"}, "titleEn": "x", "bodyEn": "y"})
	expect(t, "a student", 403, st, b)

	want := map[string][]string{
		"stu1": {"Campus closed", "Faculty week", "CSC meeting"},
		"stu2": {"Campus closed", "Faculty week", "L300 project fair", "CSC meeting"},
		"stu3": {"Campus closed", "Faculty week"},
	}
	for u, w := range want {
		if got := titles(r.inbox(r.as(u), "", "")); fmt.Sprint(got) != fmt.Sprint(w) {
			t.Errorf("%s: %v, want %v", u, got, w)
		}
	}
	if got := titles(r.inbox(r.as("stu1"), "", "fr")); got[0] != "Campus closed (fr)" {
		t.Errorf("fr: %v", got)
	}
	if got := titles(r.inbox(r.as("stu1"), "?source=faculty", "")); fmt.Sprint(got) != "[Faculty week]" {
		t.Errorf("faculty only: %v", got)
	}
	if got := items(r.inbox(r.as("registrar"), "", "")); len(got) != 0 {
		t.Errorf("staff get no student announcements: %v", got)
	}

	// mute the institution and faculty: the critical one stays
	st, b = r.as("stu1").Do("PUT", "/v1/me/notification-preferences", map[string]any{"muted": []string{"faculty", "institution"}})
	expect(t, "mute", 200, st, b)
	if got := titles(r.inbox(r.as("stu1"), "", "")); fmt.Sprint(got) != "[Campus closed CSC meeting]" {
		t.Errorf("muted: %v", got)
	}

	// read state and the delivery report
	inbox := r.inbox(r.as("stu3"), "", "")
	if inbox["unread"].(float64) != 2 {
		t.Fatalf("%v", inbox)
	}
	st, b = r.as("stu3").Do("POST", "/v1/me/inbox/announcement/"+closed["id"].(string)+"/read", nil)
	expect(t, "read announcement", 204, st, b)
	st, b = r.as("stu3").Do("POST", "/v1/me/inbox/read-all", nil)
	expect(t, "read all", 204, st, b)
	if n := r.inbox(r.as("stu3"), "", "")["unread"].(float64); n != 0 {
		t.Fatalf("unread after read-all: %v", n)
	}
	st, b = registrar.Do("GET", "/v1/announcements", nil)
	expect(t, "sent", 200, st, b)
	if s := items(b); len(s) != 1 || s[0]["reads"].(float64) != 1 || s[0]["reach"].(float64) != 3 {
		t.Fatalf("report: %v", s)
	}
	cscMeeting := items(r.inbox(r.as("stu2"), "?source=department", ""))[0]["id"].(string)
	st, b = r.as("stu3").Do("GET", "/v1/announcements/"+cscMeeting, nil)
	expect(t, "an announcement that doesn't reach me", 404, st, b)

	// retract: gone from every inbox
	st, b = dean.Do("POST", "/v1/announcements/"+closed["id"].(string)+"/retract", map[string]any{"version": 1})
	expect(t, "Dean can't retract an institution announcement", 403, st, b)
	st, b = registrar.Do("POST", "/v1/announcements/"+closed["id"].(string)+"/retract", map[string]any{"version": 1})
	expect(t, "retract", 200, st, b)
	st, b = registrar.Do("POST", "/v1/announcements/"+closed["id"].(string)+"/retract", map[string]any{"version": 2})
	expect(t, "retract twice", 409, st, b)
	if got := titles(r.inbox(r.as("stu3"), "", "")); fmt.Sprint(got) != "[Faculty week]" {
		t.Errorf("after retract: %v", got)
	}
}
