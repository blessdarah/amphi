package course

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
)

// Import rules with in-memory fakes. Saving (audit + outbox) needs Postgres and is covered
// by internal/server/itest/foundation/imports_test.go; here every case stops before it.

type fakeTx struct{}

func (fakeTx) Tx(ctx context.Context, fn func(context.Context) error) error     { return fn(ctx) }
func (fakeTx) ReadTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
func (fakeTx) Batch(ctx context.Context, fn func(context.Context) error) error  { return fn(ctx) }

type fakeStore struct {
	Store    // unused methods panic
	taken    []string
	inserted int
}

func (s *fakeStore) TakenCodes(_ context.Context, codes []string) ([]string, error) {
	var out []string
	for _, t := range s.taken {
		for _, c := range codes {
			if t == c {
				out = append(out, t)
			}
		}
	}
	return out, nil
}

func (s *fakeStore) Insert(context.Context, Course) error { s.inserted++; return nil }

type fakeDepartments map[string]uuid.UUID

func (fakeDepartments) IsActiveDepartment(context.Context, uuid.UUID) (bool, error) { return true, nil }
func (d fakeDepartments) ActiveDepartmentsByCode(_ context.Context, codes []string) (map[string]uuid.UUID, error) {
	out := map[string]uuid.UUID{}
	for _, c := range codes {
		if id, ok := d[c]; ok {
			out[c] = id
		}
	}
	return out, nil
}

// onlyDepartment is an HOD: course.manage over one department.
type onlyDepartment struct{ id uuid.UUID }

func (a onlyDepartment) Can(_ context.Context, _ access.Action, r access.Resource) (access.Decision, error) {
	return access.Decision{Allowed: r.OrgUnit != nil && *r.OrgUnit == a.id}, nil
}

var (
	csc, mat = uuid.New(), uuid.New()
	header   = "department_code,code,title_en,title_fr,credits,lecture_hours,tutorial_hours,practical_hours,ca_weight,exam_weight,language,description\n"
)

func importService(taken ...string) (*Service, *fakeStore, context.Context) {
	st := &fakeStore{taken: taken}
	s := NewService(Deps{Tx: fakeTx{}, Store: st, Departments: fakeDepartments{"CSC": csc, "MAT": mat},
		Access: onlyDepartment{csc}, Clock: clock.Fixed{T: now}})
	return s, st, actor.With(context.Background(), actor.Actor{Kind: actor.KindUser, UserID: uuid.New()})
}

func errorList(rep spreadsheet.Report) string {
	var b strings.Builder
	for _, e := range rep.Errors {
		fmt.Fprintf(&b, "%d:%s:%s ", e.Row, e.Column, e.Code)
	}
	return strings.TrimSpace(b.String())
}

func TestImportReportsEveryRowAndSavesNothing(t *testing.T) {
	s, st, ctx := importService("CSC201")
	file := header +
		"csc,csc 301,Data Structures,Structures de données,6,30,15,15,30,70,,\n" + // 2 ok (normalised codes, default language)
		"MAT,MAT101,Algebra,Algèbre,6,30,15,15,30,70,en,\n" + // 3 another HOD's department
		"PHY,PHY101,Mechanics,Mécanique,6,30,15,15,30,70,en,\n" + // 4 unknown department
		"CSC,CSC201,Old,Ancien,6,30,15,15,30,70,en,\n" + // 5 code taken (perhaps by a deleted course)
		"CSC,CSC301,Again,Encore,6,30,15,15,30,70,en,\n" + // 6 duplicate of row 2
		"CSC,CSC302,Compilers,Compilation,six,30,,,30,x,en,\n" + // 7 two numbers wrong
		"CSC,CSC303,Networks,Réseaux,6,30,15,15,50,70,en,\n" + // 8 weighting
		"CSC,CSC304,Graphics,Graphisme,6,,,,30,70,klingon,\n" + // 9 language
		"CSC,CSC305,,Sans titre,,0,0,0,30,70,,\n" // 10 required cells
	rep, err := s.Import(ctx, "c.csv", strings.NewReader(file), false)
	if err != nil {
		t.Fatal(err)
	}
	want := "3:department_code:access.denied 4:department_code:course.unknown_department 5:code:course.code_taken " +
		"6:code:import.duplicate_code 7:credits:import.not_a_number 7:exam_weight:import.not_a_number " +
		"8:ca_weight:import.invalid_value 9:language:import.invalid_value 10:title_en:import.required 10:credits:import.required"
	if got := errorList(rep); got != want {
		t.Fatalf("errors\n got %s\nwant %s", got, want)
	}
	if rep.Rows != 9 || len(rep.Created) != 0 || st.inserted != 0 {
		t.Fatalf("rows %d, created %d, inserted %d", rep.Rows, len(rep.Created), st.inserted)
	}
}

func TestImportDryRunAndScope(t *testing.T) {
	s, st, ctx := importService()
	rep, err := s.Import(ctx, "c.csv", strings.NewReader(header+"CSC,CSC301,Data Structures,Structures de données,6,30,15,15,30,70,bilingual,Lists\n"), true)
	if err != nil || len(rep.Errors) != 0 || len(rep.Created) != 0 || st.inserted != 0 {
		t.Fatalf("dry run: %+v %v", rep, err)
	}
	// Nothing in the file is in the caller's scope: refused as a whole.
	if _, err := s.Import(ctx, "c.csv", strings.NewReader(header+"MAT,MAT101,Algebra,Algèbre,6,30,15,15,30,70,en,\n"), true); code(err) != "access.denied" {
		t.Fatalf("no row in scope: %v", err)
	}
	// Optional columns may be left out of the header.
	short := "department_code,code,title_en,title_fr,credits,lecture_hours,tutorial_hours,practical_hours,ca_weight,exam_weight\n"
	if rep, err := s.Import(ctx, "c.csv", strings.NewReader(short+"CSC,CSC301,A,B,6,1,1,1,40,60\n"), true); err != nil || len(rep.Errors) != 0 {
		t.Fatalf("without optional columns: %+v %v", rep, err)
	}
	if _, err := s.Import(ctx, "c.csv", strings.NewReader("department_code,code\nCSC,CSC301\n"), true); code(err) != "import.missing_columns" {
		t.Fatalf("missing columns: %v", err)
	}
	if _, err := s.Import(context.Background(), "c.csv", strings.NewReader(short), true); code(err) != "auth.unauthenticated" {
		t.Fatalf("anonymous: %v", err)
	}
}
