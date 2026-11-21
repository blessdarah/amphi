package orgunit

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/clock"
	"unisys/internal/platform/spreadsheet"
	"unisys/internal/tenancy"
)

// Import rules with in-memory fakes. Saving (audit + outbox) needs Postgres and is covered
// by internal/server/itest/foundation/imports_test.go; here every case stops before it.

type fakeTx struct{}

func (fakeTx) Tx(ctx context.Context, fn func(context.Context) error) error     { return fn(ctx) }
func (fakeTx) ReadTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
func (fakeTx) Batch(ctx context.Context, fn func(context.Context) error) error  { return fn(ctx) }

type fakeStore struct {
	Store    // unused methods panic
	units    []Unit
	inserted int
}

func (s *fakeStore) ByCodes(_ context.Context, codes []string) ([]Unit, error) {
	var out []Unit
	for _, u := range s.units {
		for _, c := range codes {
			if u.Code == c && u.Status != StatusRefused {
				out = append(out, u)
			}
		}
	}
	return out, nil
}

func (s *fakeStore) Insert(context.Context, Unit) error { s.inserted++; return nil }

type allow struct{}

func (allow) Can(context.Context, access.Action, access.Resource) (access.Decision, error) {
	return access.Decision{Allowed: true}, nil
}

func importService(units ...Unit) (*Service, *fakeStore, context.Context) {
	st := &fakeStore{units: units}
	s := NewService(Deps{Tx: fakeTx{}, Store: st, Access: allow{}, Clock: clock.Fixed{T: now}})
	ctx := actor.With(context.Background(), actor.Actor{Kind: actor.KindUser, UserID: uuid.New()})
	return s, st, tenancy.With(ctx, tenancy.Tenant{Status: tenancy.StatusActive})
}

func errorList(rep spreadsheet.Report) string {
	var b strings.Builder
	for _, e := range rep.Errors {
		fmt.Fprintf(&b, "%d:%s:%s ", e.Row, e.Column, e.Code)
	}
	return strings.TrimSpace(b.String())
}

func TestImportFacultiesReportsEveryRowAndSavesNothing(t *testing.T) {
	s, st, ctx := importService(Unit{Code: "SC", Type: TypeFaculty, Status: StatusActive},
		Unit{Code: "OLD", Type: TypeFaculty, Status: StatusRefused})
	file := "Code,Name EN,Name FR,Type\n" +
		"FA,Arts,Arts,\n" + // 2 ok
		"SC,Science,Sciences,faculty\n" + // 3 taken
		"1X,Bad,Mauvais,\n" + // 4 invalid code
		",,Sans nom,\n" + // 5 two required cells
		"FA,Arts again,Arts encore,school\n" + // 6 duplicate of row 2
		"MED,Medicine,Médecine,hospital\n" + // 7 bad type
		"\n" + // 8 empty, skipped
		"OLD,Old,Ancienne,school\n" // 9 ok: a refused proposal frees its code
	rep, err := s.ImportFaculties(ctx, "f.csv", strings.NewReader(file), false)
	if err != nil {
		t.Fatal(err)
	}
	want := "3:code:orgunit.code_taken 4:code:orgunit.invalid_code 5:code:import.required 5:name_en:import.required " +
		"6:code:import.duplicate_code 7:type:import.invalid_value"
	if got := errorList(rep); got != want {
		t.Fatalf("errors\n got %s\nwant %s", got, want)
	}
	if rep.Rows != 7 || len(rep.Created) != 0 || st.inserted != 0 {
		t.Fatalf("rows %d, created %d, inserted %d", rep.Rows, len(rep.Created), st.inserted)
	}
	if p := rep.Errors[4].Params; p["firstRow"] != 2 || p["code"] != "FA" {
		t.Fatalf("duplicate params %v", p)
	}
}

func TestImportFacultiesDryRunAndWholeFileErrors(t *testing.T) {
	s, st, ctx := importService()
	rep, err := s.ImportFaculties(ctx, "f.csv", strings.NewReader("code;name_en;name_fr\nSC;Science;Sciences\n"), true)
	if err != nil || len(rep.Errors) != 0 || len(rep.Created) != 0 || rep.Rows != 1 || st.inserted != 0 {
		t.Fatalf("dry run: %+v %v, inserted %d", rep, err, st.inserted)
	}
	if _, err := s.ImportFaculties(ctx, "f.csv", strings.NewReader("code,name\nSC,Science\n"), true); code(err) != "import.missing_columns" {
		t.Fatalf("missing columns: %v", err)
	}
}

func TestImportDepartmentsNeedsAnActiveParentByCode(t *testing.T) {
	sc := Unit{ID: uuid.New(), Code: "SC", Type: TypeFaculty, Status: StatusActive}
	s, st, ctx := importService(sc,
		Unit{ID: uuid.New(), Code: "MED", Type: TypeFaculty, Status: StatusProposed},
		Unit{ID: uuid.New(), Code: "CSC", Type: TypeDepartment, Status: StatusActive, ParentID: &sc.ID})
	file := "faculty_code,code,name_en,name_fr\n" +
		"sc,phy,Physics,Physique\n" + // 2 ok, codes normalised
		"MED,ANA,Anatomy,Anatomie\n" + // 3 parent only proposed
		"XX,GEO,Geology,Géologie\n" + // 4 unknown parent
		"CSC,BIO,Biology,Biologie\n" + // 5 a department is not a faculty
		"SC,CSC,Computing,Informatique\n" + // 6 taken
		"SC,PHY,Physics 2,Physique 2\n" + // 7 duplicate
		"SC,MAT,,Mathématiques\n" // 8 required
	rep, err := s.ImportDepartments(ctx, "d.csv", strings.NewReader(file), false)
	if err != nil {
		t.Fatal(err)
	}
	want := "3:faculty_code:orgunit.unknown_faculty 4:faculty_code:orgunit.unknown_faculty 5:faculty_code:orgunit.unknown_faculty " +
		"6:code:orgunit.code_taken 7:code:import.duplicate_code 8:name_en:import.required"
	if got := errorList(rep); got != want || st.inserted != 0 {
		t.Fatalf("errors\n got %s\nwant %s (inserted %d)", got, want, st.inserted)
	}

	rep, err = s.ImportDepartments(ctx, "d.csv", strings.NewReader("faculty_code,code,name_en,name_fr\nSC,PHY,Physics,Physique\n"), true)
	if err != nil || len(rep.Errors) != 0 || st.inserted != 0 {
		t.Fatalf("dry run: %+v %v", rep, err)
	}
	ids, err := NewDirectory(st).ActiveDepartmentsByCode(ctx, []string{"CSC", "SC", "NONE"})
	if err != nil || len(ids) != 1 || ids["CSC"] == uuid.Nil {
		t.Fatalf("departments by code: %v %v", ids, err)
	}
}
