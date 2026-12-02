//go:build integration

package servertest

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/server"
)

// OpsSchool is a throwaway school for the operations context (M26 facilities, M27 requests):
// both modules on, one campus, two faculties (Science with a CS department, Arts with a History
// department) and a programme in each, students stu1 (CS) and stu2 (History), a Facilities
// officer "fac", and faculty officers "fosc" (Science) and "foart" (Arts) and a Dean "dean" of
// Science, besides the throwaway school's registrar, bursar, sysadmin and daa.
type OpsSchool struct {
	Slug          string
	Campus        uuid.UUID
	Science, Arts uuid.UUID
	CS, History   uuid.UUID
	Students      map[string]uuid.UUID
}

// OperationsSchool makes an OpsSchool.
func OperationsSchool(t *testing.T, a *server.App) OpsSchool {
	t.Helper()
	slug := ThrowawaySchool(t)
	AddPeople(t, a, slug, map[string]string{"stu1": "student", "stu2": "student", "fac": "facilities_officer",
		"fosc": "", "foart": "", "dean": "", "lecturer": ""})
	s := OpsSchool{Slug: slug, Campus: uuid.New(), Science: uuid.New(), Arts: uuid.New(), CS: uuid.New(), History: uuid.New(),
		Students: map[string]uuid.UUID{}}
	progCS, progHist := uuid.New(), uuid.New()
	now := time.Now()
	Owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		exec := func(q string, args ...any) error { _, err := tx.Exec(ctx, q, args...); return err }
		user := func(login string) uuid.UUID { return SeedID(slug, "user:"+login) }
		steps := []func() error{
			func() error {
				return exec(`update tenants set licensed_modules = '{M26,M27}', enabled_modules = '{M26,M27}' where id = $1`, tid)
			},
			func() error {
				return exec(`insert into campuses (id, tenant_id, code, name_en, name_fr, town, time_zone, status, created_at, updated_at)
					values ($1,$2,'MAIN','Main campus','Campus principal','Buea','Africa/Douala','active',$3,$3)`, s.Campus, tid, now)
			},
			func() error {
				return exec(`insert into org_units (id, tenant_id, type, code, name_en, name_fr, parent_id) values
					($1,$5,'faculty','SC','Science','Sciences',null),($2,$5,'department','CSC','CS','Info',$1),
					($3,$5,'faculty','AR','Arts','Lettres',null),($4,$5,'department','HIS','History','Histoire',$3)`,
					s.Science, s.CS, s.Arts, s.History, tid)
			},
			func() error {
				return exec(`insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values
					($1,$2,$2,0),($1,$3,$3,0),($1,$2,$3,1),($1,$4,$4,0),($1,$5,$5,0),($1,$4,$5,1)`, tid, s.Science, s.CS, s.Arts, s.History)
			},
			func() error {
				return exec(`insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
					levels, total_credits, mode, status, activated_at) values
					($1,$3,$4,'BSC-CSC','Computer Science','Informatique','licence','BSc','Licence',3,180,'full_time','active',now()),
					($2,$3,$5,'BA-HIS','History','Histoire','licence','BA','Licence',3,180,'full_time','active',now())`,
					progCS, progHist, tid, s.CS, s.History)
			},
			func() error {
				return exec(`insert into role_assignments (id, tenant_id, user_id, role, scope_type, scope_id, valid_from, granted_by) values
					($1,$4,$5,'faculty_officer','faculty',$2,'2026-01-01',$5),($6,$4,$7,'faculty_officer','faculty',$3,'2026-01-01',$7),
					($8,$4,$9,'dean','faculty',$2,'2026-01-01',$9),($10,$4,$11,'hod','department',$12,'2026-01-01',$11)`,
					uuid.New(), s.Science, s.Arts, tid, user("fosc"), uuid.New(), user("foart"), uuid.New(), user("dean"),
					uuid.New(), user("lecturer"), s.CS)
			},
		}
		for _, step := range steps {
			if err := step(); err != nil {
				return err
			}
		}
		for i, st := range []struct {
			login         string
			prog, faculty uuid.UUID
		}{{"stu1", progCS, s.Science}, {"stu2", progHist, s.Arts}} {
			if err := exec(`update role_assignments set scope_type = 'self' where tenant_id = $1 and user_id = $2`, tid, user(st.login)); err != nil {
				return err
			}
			id := SeedID(slug, "student:"+st.login)
			s.Students[st.login] = id
			if err := exec(`insert into students (id, tenant_id, person_id, application_id, matricule, programme_id, curriculum_version_id,
				faculty_id, level, category, status) values ($1, $2, $3, $4, $5, $6, $7, $8, 200, 'regular', 'active')`,
				id, tid, SeedID(slug, "person:"+st.login), uuid.New(), fmt.Sprintf("26OP%04d", i+1), st.prog, uuid.New(), st.faculty); err != nil {
				return err
			}
		}
		return nil
	})
	return s
}
