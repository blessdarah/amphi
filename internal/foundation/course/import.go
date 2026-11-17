package course

import (
	"context"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/database"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/ids"
	"unisys/internal/platform/spreadsheet"
)

// Columns of a course import (US-M03-02). language (en, fr or bilingual; default en) and
// description are optional; the other columns are required. Empty hours count as 0.
var (
	ImportColumns   = []string{"department_code", "code", "title_en", "title_fr", "credits", "lecture_hours", "tutorial_hours", "practical_hours", "ca_weight", "exam_weight", "language", "description"}
	requiredColumns = ImportColumns[:10]
	hourColumns     = []string{"lecture_hours", "tutorial_hours", "practical_hours"}
)

// fieldColumns maps the field param of a validation error to the spreadsheet column.
var fieldColumns = map[string]string{"titleEn": "title_en", "titleFr": "title_fr", "credits": "credits",
	"hours": "lecture_hours", "weighting": "ca_weight", "language": "language", "description": "description"}

// Import creates active courses from a spreadsheet. Every row is checked with the same
// rules as Create, plus codes repeated in the file and codes already taken (deleted
// courses included). Each row needs course.manage over its department, so an HOD can only
// import their own department's courses: a row outside their scope is a row error. A file
// where no row is in scope is refused as a whole (403). If any row fails nothing is
// saved; otherwise all rows are saved in one transaction, each with its own audit row and
// event. A dry run checks and reports without saving.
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
			depts.Seen(normaliseDept(r.Get("department_code")), r.Number)
		}
		deptIDs, err := s.d.Departments.ActiveDepartmentsByCode(ctx, depts.List())
		if err != nil {
			return err
		}
		allowed := map[uuid.UUID]bool{}
		var anyAllowed, anyDenied bool
		now := s.d.Clock.Now()

		var errs spreadsheet.Errors
		type rowCourse struct {
			row int
			c   Course
		}
		courses := make([]rowCourse, 0, len(sheet.Rows))
		for _, r := range sheet.Rows {
			ok := true
			for _, col := range requiredColumns {
				if r.Get(col) == "" && !slices.Contains(hourColumns, col) {
					errs.Add(r.Number, col, spreadsheet.CodeRequired, nil)
					ok = false
				}
			}
			var dept uuid.UUID
			if dc := normaliseDept(r.Get("department_code")); dc != "" {
				id, found := deptIDs[dc]
				switch {
				case !found:
					errs.Add(r.Number, "department_code", ErrUnknownDepartment.Code, map[string]any{"code": dc})
					ok = false
				default:
					can, seen := allowed[id]
					if !seen {
						d, err := s.d.Access.Can(ctx, access.CourseManage, access.Resource{Type: "course", OrgUnit: &id})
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
			d := Details{TitleEN: r.Get("title_en"), TitleFR: r.Get("title_fr"), Language: LanguageEN, Description: r.Get("description")}
			if v := strings.ToLower(r.Get("language")); v != "" {
				d.Language = Language(v)
			}
			for _, n := range []struct {
				col string
				dst *int
			}{{"credits", &d.Credits}, {"lecture_hours", &d.Hours.Lecture}, {"tutorial_hours", &d.Hours.Tutorial},
				{"practical_hours", &d.Hours.Practical}, {"ca_weight", &d.Weighting.CA}, {"exam_weight", &d.Weighting.Exam}} {
				col, dst := n.col, n.dst
				v := r.Get(col)
				if v == "" {
					continue // required ones were reported above; empty hours are 0
				}
				i, err := strconv.Atoi(v)
				if err != nil {
					errs.Add(r.Number, col, spreadsheet.CodeNotANumber, map[string]any{"value": v})
					ok = false
				}
				*dst = i
			}
			if !ok {
				continue
			}
			c, err := New(ids.New(), dept, r.Get("code"), d, now)
			if err != nil {
				if err := errs.AddErr(r.Number, "code", fieldColumns, err); err != nil {
					return err
				}
				continue
			}
			if first, dup := codes.Seen(c.Code, r.Number); dup {
				errs.Add(r.Number, "code", spreadsheet.CodeDuplicateCode, map[string]any{"code": c.Code, "firstRow": first})
				continue
			}
			courses = append(courses, rowCourse{r.Number, c})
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
			for _, rc := range courses {
				if isTaken[rc.c.Code] {
					errs.Add(rc.row, "code", ErrCodeTaken.Code, map[string]any{"code": rc.c.Code})
				}
			}
		}

		rep = spreadsheet.Report{Rows: len(sheet.Rows), Created: []spreadsheet.Item{}, Errors: errs.Sorted()}
		if len(rep.Errors) > 0 || dryRun {
			return nil
		}
		reason := spreadsheet.AuditReason(filename)
		// One round trip for every course, audit row and outbox event.
		saveErr := s.d.Tx.Batch(ctx, func(ctx context.Context) error {
			for _, rc := range courses {
				if err := s.d.Store.Insert(ctx, rc.c); err != nil {
					return err
				}
				if err := s.record(ctx, "course.create", EventCreated, nil, rc.c, reason); err != nil {
					return err
				}
				rep.Created = append(rep.Created, spreadsheet.Item{Row: rc.row, ID: rc.c.ID, Code: rc.c.Code})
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

// normaliseDept matches orgunit's code normalisation (trimmed, upper case).
func normaliseDept(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }
