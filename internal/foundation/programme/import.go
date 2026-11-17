package programme

import (
	"context"
	"io"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/database"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/ids"
	"unisys/internal/platform/spreadsheet"
)

// Columns of a programme import. mode (default full_time) and the two semester credit
// limits are optional; the other columns are required. Options and contributing
// departments are added afterwards with PATCH (one row per programme can't hold lists).
var (
	ImportColumns   = []string{"department_code", "code", "name_en", "name_fr", "cycle", "qualification_en", "qualification_fr", "levels", "total_credits", "mode", "min_semester_credits", "max_semester_credits"}
	requiredColumns = ImportColumns[:9]
)

// fieldColumns maps the field param of a validation error to the spreadsheet column.
var fieldColumns = map[string]string{"nameEn": "name_en", "nameFr": "name_fr", "qualificationEn": "qualification_en",
	"qualificationFr": "qualification_fr", "cycle": "cycle", "mode": "mode", "levels": "levels", "totalCredits": "total_credits",
	"minSemesterCredits": "min_semester_credits", "maxSemesterCredits": "max_semester_credits"}

// Import creates programmes from a spreadsheet. Every row is checked with the same rules as
// Create, plus codes repeated in the file and codes already taken. Each row needs
// programme.manage over its department, so an HOD only imports their own department's
// programmes: a row outside their scope is a row error, and a file with no row in scope is
// refused (403). Programmes are drafts, or active while the institution is onboarding
// (like Create). If any row fails nothing is saved; otherwise every row is saved in one
// transaction and one round trip, each with its own audit row and event.
func (s *Service) Import(ctx context.Context, filename string, file io.Reader, dryRun bool) (spreadsheet.Report, error) {
	if err := signedIn(ctx); err != nil {
		return spreadsheet.Report{}, err
	}
	var rep spreadsheet.Report
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		sheet, err := spreadsheet.Read(file)
		if err != nil {
			return err
		}
		if err := sheet.Require(requiredColumns...); err != nil {
			return err
		}
		depts, codes := spreadsheet.Codes{}, spreadsheet.Codes{}
		for _, r := range sheet.Rows {
			depts.Seen(upper(r.Get("department_code")), r.Number)
		}
		deptIDs, err := s.d.Departments.ActiveDepartmentsByCode(ctx, depts.List())
		if err != nil {
			return err
		}
		allowed := map[uuid.UUID]bool{}
		var anyAllowed, anyDenied bool
		established, now := onboarding(ctx), s.d.Clock.Now()

		var errs spreadsheet.Errors
		type rowProgramme struct {
			row int
			p   Programme
		}
		programmes := make([]rowProgramme, 0, len(sheet.Rows))
		for _, r := range sheet.Rows {
			ok := true
			for _, col := range requiredColumns {
				if r.Get(col) == "" {
					errs.Add(r.Number, col, spreadsheet.CodeRequired, nil)
					ok = false
				}
			}
			var dept uuid.UUID
			if dc := upper(r.Get("department_code")); dc != "" {
				id, found := deptIDs[dc]
				if !found {
					errs.Add(r.Number, "department_code", ErrUnknownDepartment.Code, map[string]any{"code": dc})
					ok = false
				} else {
					can, seen := allowed[id]
					if !seen {
						d, err := s.d.Access.Can(ctx, access.ProgrammeManage, access.Resource{Type: "programme", OrgUnit: &id})
						if err != nil {
							return err
						}
						can, allowed[id] = d.Allowed, d.Allowed
					}
					if can {
						anyAllowed = true
					} else {
						anyDenied = true
						errs.Add(r.Number, "department_code", apperr.CodeAccessDenied, map[string]any{"code": dc})
						ok = false
					}
					dept = id
				}
			}
			d := Details{NameEN: r.Get("name_en"), NameFR: r.Get("name_fr"), QualEN: r.Get("qualification_en"),
				QualFR: r.Get("qualification_fr"), Cycle: Cycle(strings.ToLower(r.Get("cycle"))), Mode: ModeFullTime}
			if v := strings.ToLower(strings.ReplaceAll(r.Get("mode"), "-", "_")); v != "" {
				d.Mode = Mode(v)
			}
			for _, n := range []struct {
				col string
				dst *int
			}{{"levels", &d.Levels}, {"total_credits", &d.TotalCredits}} {
				if v := r.Get(n.col); v != "" {
					i, err := strconv.Atoi(v)
					if err != nil {
						errs.Add(r.Number, n.col, spreadsheet.CodeNotANumber, map[string]any{"value": v})
						ok = false
					}
					*n.dst = i
				}
			}
			for _, n := range []struct {
				col string
				dst **int
			}{{"min_semester_credits", &d.MinSemesterCredits}, {"max_semester_credits", &d.MaxSemesterCredits}} {
				if v := r.Get(n.col); v != "" {
					i, err := strconv.Atoi(v)
					if err != nil {
						errs.Add(r.Number, n.col, spreadsheet.CodeNotANumber, map[string]any{"value": v})
						ok = false
					}
					*n.dst = &i
				}
			}
			if !ok {
				continue
			}
			p, err := New(ids.New(), dept, r.Get("code"), d, established, now)
			if err != nil {
				if err := errs.AddErr(r.Number, "code", fieldColumns, err); err != nil {
					return err
				}
				continue
			}
			if first, dup := codes.Seen(p.Code, r.Number); dup {
				errs.Add(r.Number, "code", spreadsheet.CodeDuplicateCode, map[string]any{"code": p.Code, "firstRow": first})
				continue
			}
			programmes = append(programmes, rowProgramme{r.Number, p})
		}
		if anyDenied && !anyAllowed {
			return apperr.Forbidden()
		}
		if list := codes.List(); len(list) > 0 {
			taken, err := s.d.Store.TakenCodes(ctx, list)
			if err != nil {
				return err
			}
			isTaken := map[string]bool{}
			for _, c := range taken {
				isTaken[c] = true
			}
			for _, rp := range programmes {
				if isTaken[rp.p.Code] {
					errs.Add(rp.row, "code", ErrCodeTaken.Code, map[string]any{"code": rp.p.Code})
				}
			}
		}

		rep = spreadsheet.Report{Rows: len(sheet.Rows), Created: []spreadsheet.Item{}, Errors: errs.Sorted()}
		if len(rep.Errors) > 0 || dryRun {
			return nil
		}
		reason := spreadsheet.AuditReason(filename)
		saveErr := s.d.Tx.Batch(ctx, func(ctx context.Context) error {
			for _, rp := range programmes {
				if err := s.d.Store.Insert(ctx, rp.p); err != nil {
					return err
				}
				if err := s.record(ctx, "programme.create", EventCreated, nil, rp.p, reason); err != nil {
					return err
				}
				rep.Created = append(rep.Created, spreadsheet.Item{Row: rp.row, ID: rp.p.ID, Code: rp.p.Code})
			}
			return nil
		})
		if database.IsUniqueViolation(saveErr) { // a code taken by another request since the rows were checked
			return ErrCodeTaken
		}
		return saveErr
	})
	return rep, err
}

func upper(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }
