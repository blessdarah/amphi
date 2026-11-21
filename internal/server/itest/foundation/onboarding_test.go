//go:build integration

package foundation

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/google/uuid"
)

// While a school is being set up (tenant status onboarding), faculties are created active:
// its structure already exists. The live school (uba) still gets proposals (TestFacultyCRUD).
func TestOnboardingSchoolCreatesActiveFaculties(t *testing.T) {
	a := integrationApp(t)
	registrar := as(t, a, "newu", "registrar")
	code := fmt.Sprintf("N%c%c%c", 'A'+rand.IntN(26), 'A'+rand.IntN(26), 'A'+rand.IntN(26))

	st, f := registrar.Do("POST", "/v1/faculties", map[string]any{"code": code, "nameEn": "Faculty of Science", "nameFr": "Faculté des Sciences"})
	if st != 201 || f["status"] != "active" || f["proposedBy"] != nil {
		t.Fatalf("create while onboarding: %d %v", st, f)
	}
	id := f["id"].(string)

	// No approval step: departments can go under it straight away.
	if st, b := registrar.Do("POST", "/v1/departments", map[string]any{"facultyId": id, "code": code + "D",
		"nameEn": "Physics", "nameFr": "Physique"}); st != 201 {
		t.Fatalf("department under it: %d %v", st, b)
	}
	if st, b := registrar.Do("POST", "/v1/faculties/"+id+"/approve", map[string]any{"version": 1}); st != 403 {
		t.Fatalf("nothing to approve, and the registrar can't approve anyway: %d %v", st, b)
	}

	var action, reason string
	err := a.DB().ReadTx(asTenant(t, a, "newu"), func(ctx context.Context) error {
		return connQueryRow(ctx, `select action, reason from audit_log where entity_id = $1`, uuid.MustParse(id)).Scan(&action, &reason)
	})
	if err != nil || action != "orgunit.create" || reason != "initial setup: institution onboarding" {
		t.Fatalf("audit %q %q %v", action, reason, err)
	}
}
