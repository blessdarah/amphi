//go:build integration

package lifecycle

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/foundation/staff"
	"unisys/internal/server"
	"unisys/internal/server/servertest"
)

type fakeIdP struct {
	mu       sync.Mutex
	logins   map[string]staff.Login
	invites  map[string]int
	deleted  []string
	failNext error
}

func (f *fakeIdP) CreateLogin(_ context.Context, _ string, l staff.Login) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failNext; err != nil {
		f.failNext = nil
		return "", err
	}
	for _, x := range f.logins {
		if strings.EqualFold(x.Email, l.Email) {
			return "", staff.ErrLoginExists
		}
	}
	sub := uuid.NewString()
	f.logins[sub] = l
	return sub, nil
}

func (f *fakeIdP) SendInvite(_ context.Context, _, sub string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invites[sub]++
	return nil
}
func (f *fakeIdP) UpdateLogin(context.Context, string, string, staff.Login) error { return nil }
func (f *fakeIdP) SetEnabled(context.Context, string, string, bool) error         { return nil }
func (f *fakeIdP) DeleteLogin(_ context.Context, _, sub string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.logins, sub)
	f.deleted = append(f.deleted, sub)
	return nil
}

func (f *fakeIdP) subject(username string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for s, l := range f.logins {
		if strings.EqualFold(l.Username, username) {
			return s
		}
	}
	return ""
}

type school struct {
	slug              string
	a                 *server.App
	idp               *fakeIdP
	registrar         servertest.Caller
	officer, viceDean servertest.Caller
	programme, other  string
}

func expect(t *testing.T, what string, want, got int, body map[string]any) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %d, want %d: %v", what, got, want, body)
	}
}

func version(b map[string]any) int { n, _ := b["version"].(float64); return int(n) }

func setup(t *testing.T) school {
	t.Helper()
	a := servertest.Start(t)
	idp := &fakeIdP{logins: map[string]staff.Login{}, invites: map[string]int{}}
	a.UseIdentityProvider(idp)
	slug := servertest.ThrowawaySchool(t)
	servertest.LicenceModules(t, slug, "M06")
	faculty, dept, dept2 := uuid.New(), uuid.New(), uuid.New()
	prog, prog2 := uuid.New(), uuid.New()
	servertest.AddPeople(t, a, slug, map[string]string{"officer": "", "vdsr": ""})
	servertest.Owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		exec := func(sql string, args ...any) error { _, err := tx.Exec(ctx, sql, args...); return err }
		year := time.Now().Year()
		steps := []func() error{
			func() error {
				return exec(`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, version, published_at)
					values ($1,$2,$3,$4,$5,'published',1,now())`, uuid.New(), tid, fmt.Sprintf("%d/%02d", year, (year+1)%100),
					time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC))
			},
			func() error {
				return exec(`insert into org_units (id, tenant_id, type, code, name_en, name_fr, parent_id) values
					($1,$4,'faculty','SC','Science','Sciences',null),($2,$4,'department','CSC','CS','Info',$1),($3,$4,'department','MAT','Maths','Maths',$1)`, faculty, dept, dept2, tid)
			},
			func() error {
				return exec(`insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values
					($1,$2,$2,0),($1,$3,$3,0),($1,$4,$4,0),($1,$2,$3,1),($1,$2,$4,1)`, tid, faculty, dept, dept2)
			},
			func() error {
				return exec(`insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
					levels, total_credits, mode, status, activated_at) values
					($1,$3,$4,'BSC-CSC','CS','Info','licence','BSc','Licence',3,180,'full_time','active',now()),
					($2,$3,$5,'BSC-MAT','Maths','Maths','licence','BSc','Licence',3,180,'full_time','active',now())`, prog, prog2, tid, dept, dept2)
			},
			func() error {
				return exec(`insert into curriculum_versions (id, tenant_id, programme_id, department_id, number, from_year, notes, status, submitted_at, approved_at, version) values
					($1,$3,$4,$6,1,2020,'x','approved',now(),now(),2),($2,$3,$5,$7,1,2020,'x','approved',now(),now(),2)`, uuid.New(), uuid.New(), tid, prog, prog2, dept, dept2)
			},
			func() error {
				return exec(`insert into institution_profiles (id, tenant_id, acronym, email, website, matricule_format)
					values ($1,$2,'TST','r@test.localhost','https://test.localhost','{YY}{FAC}{SEQ:4}')
					on conflict (tenant_id) do update set matricule_format = excluded.matricule_format`, uuid.New(), tid)
			},
			func() error {
				return exec(`insert into role_assignments (id, tenant_id, user_id, role, scope_type, scope_id, valid_from, granted_by) values
					($1,$3,$4,'faculty_officer','faculty',$6,'2026-01-01',$4),($2,$3,$5,'vice_dean_student_records','faculty',$6,'2026-01-01',$5)`,
					uuid.New(), uuid.New(), tid, servertest.SeedID(slug, "user:officer"), servertest.SeedID(slug, "user:vdsr"), faculty)
			},
		}
		for _, s := range steps {
			if err := s(); err != nil {
				return err
			}
		}
		return nil
	})
	sysadmin := servertest.As(t, a, slug, "sysadmin")
	st, b := sysadmin.Do("PUT", "/v1/institution/modules/M06", map[string]any{"enabled": true})
	if st >= 300 {
		st, b = sysadmin.Do("POST", "/v1/institution/modules/M06/enable", map[string]any{})
	}
	if st >= 300 {
		t.Fatalf("enable M06: %d %v", st, b)
	}
	return school{slug: slug, a: a, idp: idp, registrar: servertest.As(t, a, slug, "registrar"), officer: servertest.As(t, a, slug, "officer"),
		viceDean: servertest.As(t, a, slug, "vdsr"), programme: prog.String(), other: prog2.String()}
}

func candidate(s school, ref, email string) map[string]any {
	return map[string]any{"reference": ref, "familyName": "Ngwa", "givenNames": ref, "dateOfBirth": "2006-03-14", "email": email,
		"programmeId": s.programme, "level": 100, "category": "national", "entryYear": time.Now().Year()}
}

func (s school) enrol(t *testing.T, ref string) (servertest.Caller, string, string) {
	t.Helper()
	st, c := s.registrar.Do("POST", "/v1/matriculation/candidates", candidate(s, ref, strings.ToLower(ref)+"@example.com"))
	expect(t, "add", 201, st, c)
	st, b := s.registrar.Do("POST", "/v1/matriculation/batches", map[string]any{"candidateIds": []string{c["id"].(string)}})
	expect(t, "batch", 200, st, b)
	it := b["items"].([]any)[0].(map[string]any)
	if it["outcome"] != "matriculated" {
		t.Fatalf("outcome: %v", it)
	}
	m := it["matricule"].(string)
	return servertest.Caller{T: t, A: s.a, Host: s.slug + ".localhost", Token: s.idp.subject(m)}, it["studentId"].(string), m
}

func (s school) upload(t *testing.T, who servertest.Caller) string {
	t.Helper()
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)
	st, b := who.Do("POST", "/v1/files", map[string]any{"purpose": "document", "fileName": "proof.png", "contentType": "image/png", "size": len(png)})
	expect(t, "slot", 201, st, b)
	req, _ := http.NewRequest(http.MethodPut, b["uploadUrl"].(string), bytes.NewReader(png))
	req.Header.Set("Content-Type", "image/png")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode >= 300 {
		t.Fatalf("put: %d", res.StatusCode)
	}
	id := b["file"].(map[string]any)["id"].(string)
	st, c := who.Do("POST", "/v1/files/"+id+"/confirm", nil)
	expect(t, "confirm", 200, st, c)
	return id
}

func TestMatriculationBatch(t *testing.T) {
	s := setup(t)
	var ids []string
	for _, r := range []string{"ADM-1", "ADM-2"} {
		st, b := s.registrar.Do("POST", "/v1/matriculation/candidates", candidate(s, r, strings.ToLower(r)+"@example.com"))
		expect(t, "add "+r, 201, st, b)
		ids = append(ids, b["id"].(string))
	}
	st, b := s.registrar.Do("POST", "/v1/matriculation/candidates", candidate(s, "ADM-1", "else@example.com"))
	expect(t, "duplicate reference", 409, st, b)

	st, p := s.registrar.Do("POST", "/v1/matriculation/preview", map[string]any{"candidateIds": ids})
	expect(t, "preview", 200, st, p)
	first := p["items"].([]any)[0].(map[string]any)["matricule"].(string)
	second := p["items"].([]any)[1].(map[string]any)["matricule"].(string)
	if first == "" || first == second {
		t.Fatalf("preview matricules: %v", p)
	}

	// The login provider fails for the first candidate: the batch carries on.
	s.idp.failNext = fmt.Errorf("down")
	st, r := s.registrar.Do("POST", "/v1/matriculation/batches", map[string]any{"candidateIds": ids})
	expect(t, "batch", 200, st, r)
	a, c := r["items"].([]any)[0].(map[string]any), r["items"].([]any)[1].(map[string]any)
	if a["outcome"] != "failed" || a["problem"] != "student.identity_provider_unavailable" || c["outcome"] != "matriculated" {
		t.Fatalf("first run: %v", r)
	}
	// Run again: the failed one finishes under the matricule it reserved, the other isn't repeated.
	st, r = s.registrar.Do("POST", "/v1/matriculation/batches", map[string]any{"candidateIds": ids})
	expect(t, "retry", 200, st, r)
	a2, c2 := r["items"].([]any)[0].(map[string]any), r["items"].([]any)[1].(map[string]any)
	if a2["outcome"] != "matriculated" || a2["matricule"] != a["matricule"] || c2["outcome"] != "already" || c2["matricule"] != c["matricule"] {
		t.Fatalf("retry: first %v, now %v", a, r)
	}
	if len(s.idp.logins) != 2 {
		t.Fatalf("logins: %d", len(s.idp.logins))
	}

	student := servertest.Caller{T: t, A: s.a, Host: s.slug + ".localhost", Token: s.idp.subject(a2["matricule"].(string))}
	st, me := student.Do("GET", "/v1/me/student", nil)
	expect(t, "my record", 200, st, me)
	if me["matricule"] != a2["matricule"] || me["status"] != "active" {
		t.Fatalf("record: %v", me)
	}
	st, b = student.Do("GET", "/v1/students", nil)
	expect(t, "student listing everyone", 403, st, b)
	st, b = student.Do("GET", "/v1/students/"+c["studentId"].(string), nil)
	expect(t, "another student's record", 403, st, b)
	st, b = student.Do("POST", "/v1/matriculation/batches", map[string]any{"candidateIds": ids})
	expect(t, "student matriculating", 403, st, b)
	st, l := s.officer.Do("GET", "/v1/students", nil)
	expect(t, "officer list", 200, st, l)
	if len(l["items"].([]any)) != 2 {
		t.Fatalf("officer sees: %v", l)
	}

	// S-02: a new phone is saved unverified.
	st, u := student.Do("PATCH", "/v1/me/student/contact", map[string]any{"version": version(me), "phone": "+237670000099"})
	expect(t, "contact", 200, st, u)
	if u["phone"] != "+237670000099" || u["phoneVerified"] != false {
		t.Fatalf("contact: %v", u)
	}
}

func TestDocumentsAndCorrections(t *testing.T) {
	s := setup(t)
	student, sid, _ := s.enrol(t, "DOC-1")

	st, r := s.registrar.Do("POST", "/v1/document-requirements", map[string]any{"code": "birth_certificate", "nameEn": "Birth certificate", "nameFr": "Acte de naissance", "required": true})
	expect(t, "requirement", 201, st, r)
	st, d := student.Do("PUT", "/v1/me/documents/"+r["id"].(string), map[string]any{"fileId": s.upload(t, student)})
	expect(t, "submit", 200, st, d)
	st, q := s.officer.Do("GET", "/v1/documents/review", nil)
	expect(t, "queue", 200, st, q)
	if len(q["items"].([]any)) != 1 {
		t.Fatalf("queue: %v", q)
	}
	st, b := student.Do("POST", "/v1/documents/"+d["id"].(string)+"/review", map[string]any{"version": version(d), "accept": true})
	expect(t, "student reviewing", 403, st, b)
	st, rej := s.officer.Do("POST", "/v1/documents/"+d["id"].(string)+"/review", map[string]any{"version": version(d), "accept": false, "reason": "blurred"})
	expect(t, "reject", 200, st, rej)
	st, again := student.Do("PUT", "/v1/me/documents/"+r["id"].(string), map[string]any{"fileId": s.upload(t, student)})
	expect(t, "replace", 200, st, again)
	st, ok := s.officer.Do("POST", "/v1/documents/"+d["id"].(string)+"/review", map[string]any{"version": version(again), "accept": true})
	expect(t, "accept", 200, st, ok)
	st, url := s.officer.Do("GET", "/v1/students/"+sid+"/files/"+again["fileId"].(string)+"/url", nil)
	expect(t, "file link", 200, st, url)
	st, b = s.officer.Do("GET", "/v1/students/"+sid+"/files/"+uuid.NewString()+"/url", nil)
	expect(t, "file not on record", 404, st, b)

	st, c := student.Do("POST", "/v1/me/record-corrections", map[string]any{"field": "family_name", "newValue": "Ngwa-Tabi", "reason": "Misspelt", "proofFileId": s.upload(t, student)})
	expect(t, "correction", 201, st, c)
	st, b = student.Do("POST", "/v1/record-corrections/"+c["id"].(string)+"/decide", map[string]any{"version": version(c), "decision": "approve"})
	expect(t, "student approving", 403, st, b)
	st, ask := s.registrar.Do("POST", "/v1/record-corrections/"+c["id"].(string)+"/decide", map[string]any{"version": version(c), "decision": "ask", "note": "Clearer scan"})
	expect(t, "ask", 200, st, ask)
	st, rep := student.Do("POST", "/v1/me/record-corrections/"+c["id"].(string)+"/reply", map[string]any{"version": version(ask), "proofFileId": s.upload(t, student)})
	expect(t, "reply", 200, st, rep)
	st, done := s.registrar.Do("POST", "/v1/record-corrections/"+c["id"].(string)+"/decide", map[string]any{"version": version(rep), "decision": "approve"})
	expect(t, "approve", 200, st, done)
	st, me := student.Do("GET", "/v1/me/student", nil)
	expect(t, "record", 200, st, me)
	if me["familyName"] != "Ngwa-Tabi" {
		t.Fatalf("name: %v", me["familyName"])
	}
}

func TestStatusChangesAndTransfer(t *testing.T) {
	s := setup(t)
	student, sid, matricule := s.enrol(t, "STA-1")
	on := time.Now().Format(time.DateOnly)

	st, b := student.Do("POST", "/v1/me/status-requests", map[string]any{"kind": "exclude", "reason": "x", "effectiveOn": on})
	expect(t, "student asking to be excluded", 403, st, b)
	st, r := student.Do("POST", "/v1/me/status-requests", map[string]any{"kind": "defer", "reason": "Illness", "effectiveOn": on, "untilOn": time.Now().AddDate(0, 6, 0).Format(time.DateOnly)})
	expect(t, "defer", 201, st, r)
	path := "/v1/status-requests/" + r["id"].(string)
	st, b = s.registrar.Do("POST", path+"/record", map[string]any{"version": version(r)})
	expect(t, "recording before approval", 409, st, b)
	st, b = student.Do("POST", path+"/decide", map[string]any{"version": version(r), "decision": "approve"})
	expect(t, "student deciding", 403, st, b)
	st, ap := s.viceDean.Do("POST", path+"/decide", map[string]any{"version": version(r), "decision": "approve", "note": "ok"})
	expect(t, "approve", 200, st, ap)
	st, rec := s.registrar.Do("POST", path+"/record", map[string]any{"version": version(ap)})
	expect(t, "record", 200, st, rec)
	st, me := student.Do("GET", "/v1/me/student", nil)
	expect(t, "record read", 200, st, me)
	if me["status"] != "deferred" {
		t.Fatalf("status: %v", me["status"])
	}

	st, ret := student.Do("POST", "/v1/me/status-requests", map[string]any{"kind": "return", "reason": "Recovered", "effectiveOn": on})
	expect(t, "return", 201, st, ret)
	p2 := "/v1/status-requests/" + ret["id"].(string)
	st, ap = s.viceDean.Do("POST", p2+"/decide", map[string]any{"version": version(ret), "decision": "approve"})
	expect(t, "approve return", 200, st, ap)
	st, rec = s.registrar.Do("POST", p2+"/record", map[string]any{"version": version(ap)})
	expect(t, "record return", 200, st, rec)

	st, tr := s.officer.Do("POST", "/v1/students/"+sid+"/status-requests", map[string]any{"kind": "transfer", "reason": "Change", "effectiveOn": on, "toProgrammeId": s.other})
	expect(t, "transfer", 201, st, tr)
	p3 := "/v1/status-requests/" + tr["id"].(string)
	st, ap = s.viceDean.Do("POST", p3+"/decide", map[string]any{"version": version(tr), "decision": "approve"})
	expect(t, "approve transfer", 200, st, ap)
	st, rec = s.registrar.Do("POST", p3+"/record", map[string]any{"version": version(ap)})
	expect(t, "record transfer", 200, st, rec)
	st, me = s.registrar.Do("GET", "/v1/students/"+sid, nil)
	expect(t, "after transfer", 200, st, me)
	if me["programmeId"] != s.other || me["matricule"] != matricule || len(me["history"].([]any)) != 1 {
		t.Fatalf("transfer: %v", me)
	}
}

func TestMigration(t *testing.T) {
	s := setup(t)
	y := time.Now().Year() - 1
	good := fmt.Sprintf("matricule,family_name,given_names,date_of_birth,email,programme_code,level,category,entry_year\nOLD0001,Tabi,Joel,2005-09-02,joel@example.com,BSC-CSC,200,national,%d\nOLD0002,Ewane,Rita,2005-01-20,rita@example.com,BSC-MAT,200,national,%d\n", y, y)
	bad := good + fmt.Sprintf("OLD0001,Fon,Paul,2005-02-20,paul@example.com,NOPE,900,national,%d\n", y)

	st, b := s.registrar.Upload("/v1/students/migrate", "old.csv", []byte(bad))
	expect(t, "bad file", 422, st, b)
	st, l := s.registrar.Do("GET", "/v1/students", nil)
	expect(t, "nothing saved", 200, st, l)
	if len(l["items"].([]any)) != 0 {
		t.Fatalf("saved: %v", l)
	}
	st, b = s.registrar.Upload("/v1/students/migrate?dryRun=true", "old.csv", []byte(good))
	expect(t, "dry run", 200, st, b)
	if len(s.idp.logins) != 0 {
		t.Fatal("a dry run created logins")
	}
	st, b = s.registrar.Upload("/v1/students/migrate", "old.csv", []byte(good))
	expect(t, "import", 201, st, b)
	if b["created"].(float64) != 2 {
		t.Fatalf("created: %v", b)
	}
	if len(s.idp.invites) != 0 {
		t.Fatal("migration must not email anybody")
	}
	st, b = s.registrar.Upload("/v1/students/migrate", "old.csv", []byte(good))
	expect(t, "same file twice", 422, st, b)
}
