package access

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"unisys/internal/platform/actor"
)

func ptr(u uuid.UUID) *uuid.UUID { return &u }

func TestDecide(t *testing.T) {
	me := actor.Actor{UserID: uuid.New(), PersonID: uuid.New(), Kind: actor.KindUser}
	other := uuid.New()
	facA, deptA1, facB := uuid.New(), uuid.New(), uuid.New()
	tree := map[[2]uuid.UUID]bool{{facA, deptA1}: true}
	inOrg := func(_ context.Context, anc, desc uuid.UUID) (bool, error) { return tree[[2]uuid.UUID{anc, desc}], nil }

	cases := []struct {
		name   string
		action Action
		as     []Assignment
		res    Resource
		want   bool
	}{
		{"student reads own invoice", FeeInvoiceRead, []Assignment{{Role: "student", Scope: ScopeSelf}}, Resource{OwnerID: &me.PersonID}, true},
		{"student can't read another's invoice", FeeInvoiceRead, []Assignment{{Role: "student", Scope: ScopeSelf}}, Resource{OwnerID: &other}, false},
		{"bursar reads any invoice", FeeInvoiceRead, []Assignment{{Role: "bursar", Scope: ScopeInstitution}}, Resource{OwnerID: &other}, true},
		{"bursar can't submit registration", RegistrationSubmit, []Assignment{{Role: "bursar", Scope: ScopeInstitution}}, Resource{OwnerID: &me.PersonID}, false},
		{"officer of faculty A reads a student in dept A1", StudentProfileRead, []Assignment{{Role: "faculty_officer", Scope: ScopeFaculty, ScopeID: ptr(facA)}}, Resource{OrgUnit: &deptA1}, true},
		{"officer of faculty A can't read faculty B", StudentProfileRead, []Assignment{{Role: "faculty_officer", Scope: ScopeFaculty, ScopeID: ptr(facA)}}, Resource{OrgUnit: &facB}, false},
		{"role with the wrong scope type doesn't count", FeeInvoiceRead, []Assignment{{Role: "student", Scope: ScopeInstitution}}, Resource{OwnerID: &other}, false},
		{"no assignments → deny", FeeInvoiceRead, nil, Resource{OwnerID: &me.PersonID}, false},
	}
	for _, c := range cases {
		d, err := Decide(context.Background(), Policy[c.action], c.as, me, c.res, inOrg)
		if err != nil {
			t.Fatal(err)
		}
		if d.Allowed != c.want {
			t.Errorf("%s: allowed=%v want %v (%s)", c.name, d.Allowed, c.want, d.Reason)
		}
	}
}

func TestCanDeniesWithoutActorAndAllowsSystem(t *testing.T) {
	az := New()
	if d, _ := az.Can(context.Background(), FeeInvoiceRead, Resource{}); d.Allowed {
		t.Fatal("no actor must be denied")
	}
	if d, _ := az.Can(context.Background(), "made.up", Resource{}); d.Allowed {
		t.Fatal("unknown action must be denied")
	}
	ctx := actor.With(context.Background(), actor.System(actor.KindJob))
	if d, _ := az.Can(ctx, FeeInvoiceRead, Resource{}); !d.Allowed {
		t.Fatal("job actor should be allowed")
	}
}
