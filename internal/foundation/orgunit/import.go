package orgunit

import (
	"context"
	"io"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/database"
	"unisys/internal/platform/ids"
	"unisys/internal/platform/spreadsheet"
	"unisys/internal/tenancy"
)

// Spreadsheet imports load an institution's structure in one go (US-M01-06). Every row is
// checked with the same rules as the single-item endpoints, plus codes repeated in the
// file and codes already taken. If any row fails nothing is saved and every error is
// reported; otherwise all rows are saved in one transaction, each with its own audit row
// and event. A dry run checks and reports without saving.

// Import columns. Headers are matched after spreadsheet.NormaliseHeader.
var (
	FacultyColumns    = []string{"code", "name_en", "name_fr", "type"} // type is optional (faculty or school; default faculty)
	DepartmentColumns = []string{"faculty_code", "code", "name_en", "name_fr"}
)

// fieldColumns maps the field param of a validation error to the spreadsheet column.
var fieldColumns = map[string]string{"nameEn": "name_en", "nameFr": "name_fr", "type": "type"}

// ImportFaculties creates faculties and schools from a spreadsheet. Like CreateFaculty, they
// are active while the institution is onboarding and proposals for the VC once it is live.
func (s *Service) ImportFaculties(ctx context.Context, filename string, file io.Reader, dryRun bool) (spreadsheet.Report, error) {
	var rep spreadsheet.Report
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.OrgUnitManage, access.Resource{Type: "org_unit"}); err != nil {
			return err
		}
		sheet, err := spreadsheet.Read(file)
		if err != nil {
			return err
		}
		if err := sheet.Require(FacultyColumns[:3]...); err != nil {
			return err
		}
		t, _ := tenancy.From(ctx)
		onboarding, now := t.Status == tenancy.StatusOnboarding, s.d.Clock.Now()

		var errs spreadsheet.Errors
		units := make([]rowUnit, 0, len(sheet.Rows))
		seen := spreadsheet.Codes{}
		for _, r := range sheet.Rows {
			if !required(&errs, r, FacultyColumns[:3]...) {
				continue
			}
			typ := TypeFaculty
			if v := strings.ToLower(r.Get("type")); v != "" {
				typ = Type(v)
			}
			var u Unit
			if onboarding {
				u, err = EstablishedFaculty(ids.New(), typ, r.Get("code"), r.Get("name_en"), r.Get("name_fr"), now)
			} else {
				u, err = NewFaculty(ids.New(), typ, r.Get("code"), r.Get("name_en"), r.Get("name_fr"), userID(ctx), now)
			}
			if err != nil {
				if err := errs.AddErr(r.Number, "code", fieldColumns, err); err != nil {
					return err
				}
				continue
			}
			if first, dup := seen.Seen(u.Code, r.Number); dup {
				errs.Add(r.Number, "code", spreadsheet.CodeDuplicateCode, map[string]any{"code": u.Code, "firstRow": first})
				continue
			}
			units = append(units, rowUnit{r.Number, u})
		}
		existing, err := s.byCode(ctx, seen.List())
		if err != nil {
			return err
		}
		for _, ru := range units {
			if _, taken := existing[ru.u.Code]; taken {
				errs.Add(ru.row, "code", ErrCodeTaken.Code, map[string]any{"code": ru.u.Code})
			}
		}
		action, reason := "orgunit.propose", spreadsheet.AuditReason(filename)
		if onboarding {
			action = "orgunit.create"
		}
		rep, err = s.save(ctx, len(sheet.Rows), units, errs, dryRun, action, reason)
		return err
	})
	return rep, err
}

// ImportDepartments creates active departments from a spreadsheet. faculty_code must name a
// faculty or school that is already active: a departments file can't refer to faculties in
// the same upload, so import faculties first (and, at a live institution, wait for the VC).
func (s *Service) ImportDepartments(ctx context.Context, filename string, file io.Reader, dryRun bool) (spreadsheet.Report, error) {
	var rep spreadsheet.Report
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.OrgUnitManage, access.Resource{Type: "org_unit"}); err != nil {
			return err
		}
		sheet, err := spreadsheet.Read(file)
		if err != nil {
			return err
		}
		if err := sheet.Require(DepartmentColumns...); err != nil {
			return err
		}
		// One lookup for the parents and for the codes already taken. It locks the parents
		// for share, so none can be archived before this transaction ends.
		var lookup []string
		for _, r := range sheet.Rows {
			lookup = append(lookup, NormaliseCode(r.Get("faculty_code")), NormaliseCode(r.Get("code")))
		}
		existing, err := s.byCode(ctx, lookup)
		if err != nil {
			return err
		}
		now := s.d.Clock.Now()

		var errs spreadsheet.Errors
		units := make([]rowUnit, 0, len(sheet.Rows))
		seen := spreadsheet.Codes{}
		for _, r := range sheet.Rows {
			if !required(&errs, r, DepartmentColumns...) {
				continue
			}
			parent, ok := existing[NormaliseCode(r.Get("faculty_code"))]
			if !ok || !parent.IsFaculty() || parent.Status != StatusActive {
				errs.Add(r.Number, "faculty_code", ErrUnknownFaculty.Code, map[string]any{"code": NormaliseCode(r.Get("faculty_code"))})
				continue
			}
			u, err := NewDepartment(ids.New(), parent.ID, r.Get("code"), r.Get("name_en"), r.Get("name_fr"), now)
			if err != nil {
				if err := errs.AddErr(r.Number, "code", fieldColumns, err); err != nil {
					return err
				}
				continue
			}
			if first, dup := seen.Seen(u.Code, r.Number); dup {
				errs.Add(r.Number, "code", spreadsheet.CodeDuplicateCode, map[string]any{"code": u.Code, "firstRow": first})
				continue
			}
			if _, taken := existing[u.Code]; taken {
				errs.Add(r.Number, "code", ErrCodeTaken.Code, map[string]any{"code": u.Code})
				continue
			}
			units = append(units, rowUnit{r.Number, u})
		}
		rep, err = s.save(ctx, len(sheet.Rows), units, errs, dryRun, "orgunit.create", spreadsheet.AuditReason(filename))
		return err
	})
	return rep, err
}

// ActiveDepartmentsByCode is offered to other modules (course imports). Call inside a Tx.
func (s *Service) ActiveDepartmentsByCode(ctx context.Context, codes []string) (map[string]uuid.UUID, error) {
	us, err := s.byCode(ctx, codes)
	if err != nil {
		return nil, err
	}
	out := make(map[string]uuid.UUID, len(us))
	for code, u := range us {
		if u.Type == TypeDepartment && u.Status == StatusActive {
			out[code] = u.ID
		}
	}
	return out, nil
}

type rowUnit struct {
	row int
	u   Unit
}

func (s *Service) byCode(ctx context.Context, codes []string) (map[string]Unit, error) {
	out := map[string]Unit{}
	if len(codes) == 0 {
		return out, nil
	}
	us, err := s.d.Store.ByCodes(ctx, codes)
	if err != nil {
		return nil, err
	}
	for _, u := range us {
		out[u.Code] = u
	}
	return out, nil
}

// save writes every unit, or nothing when a row failed or on a dry run.
func (s *Service) save(ctx context.Context, rows int, units []rowUnit, errs spreadsheet.Errors, dryRun bool,
	action, reason string) (spreadsheet.Report, error) {
	rep := spreadsheet.Report{Rows: rows, Created: []spreadsheet.Item{}, Errors: errs.Sorted()}
	if len(rep.Errors) > 0 || dryRun {
		return rep, nil
	}
	// One round trip for every unit, closure row, audit row and outbox event.
	err := s.d.Tx.Batch(ctx, func(ctx context.Context) error {
		for _, ru := range units {
			if err := s.d.Store.Insert(ctx, ru.u); err != nil {
				return err
			}
			if err := s.record(ctx, action, EventCreated, nil, ru.u, reason); err != nil {
				return err
			}
			rep.Created = append(rep.Created, spreadsheet.Item{Row: ru.row, ID: ru.u.ID, Code: ru.u.Code})
		}
		return nil
	})
	if database.IsUniqueViolation(err) { // a code taken by another request since the rows were checked
		return spreadsheet.Report{}, ErrCodeTaken
	}
	if err != nil {
		return spreadsheet.Report{}, err
	}
	return rep, nil
}

// required reports an empty cell in each required column; false when the row has one.
func required(errs *spreadsheet.Errors, r spreadsheet.Row, columns ...string) bool {
	ok := true
	for _, c := range columns {
		if r.Get(c) == "" {
			errs.Add(r.Number, c, spreadsheet.CodeRequired, nil)
			ok = false
		}
	}
	return ok
}
