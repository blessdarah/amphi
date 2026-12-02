package results

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/assessment/results/db"
	"unisys/internal/database"
)

const flagAbsent = "ABS"

func (PGStore) InsertResitSheet(ctx context.Context, s ResitSheet) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	err = dbq.InsertResitSheet(ctx, db.InsertResitSheetParams{ID: s.ID, TenantID: tid, SemesterID: s.SemesterID, OfferingID: s.OfferingID,
		DepartmentID: s.DepartmentID, FacultyID: s.FacultyID, CourseCode: s.CourseCode, Mode: string(s.Mode), MarkMax: int32(s.MarkMax),
		Cap: s.Cap, CapTotal: i32p(s.CapTotal), Status: string(s.Status), OpenedBy: s.OpenedBy, Version: int32(s.Version), CreatedAt: s.CreatedAt})
	if database.IsUniqueViolation(err) {
		return ErrResitOpen
	}
	if err != nil {
		return err
	}
	for _, l := range s.Lines {
		if err := dbq.InsertResitMark(ctx, db.InsertResitMarkParams{TenantID: tid, SheetID: s.ID, StudentID: l.StudentID,
			FirstTotal: int32(l.FirstTotal), FirstGrade: l.FirstGrade, Ca: int32(l.CA)}); err != nil {
			return err
		}
	}
	return nil
}

func (st PGStore) GetResitSheet(ctx context.Context, id uuid.UUID) (ResitSheet, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return ResitSheet{}, err
	}
	r, err := dbq.GetResitSheet(ctx, db.GetResitSheetParams{TenantID: tid, ID: id})
	return withLines(ctx, dbq, tid, r, err)
}

func (st PGStore) GetResitSheetForUpdate(ctx context.Context, id uuid.UUID) (ResitSheet, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return ResitSheet{}, err
	}
	r, err := dbq.GetResitSheetForUpdate(ctx, db.GetResitSheetForUpdateParams{TenantID: tid, ID: id})
	return withLines(ctx, dbq, tid, r, err)
}

func withLines(ctx context.Context, dbq *db.Queries, tid uuid.UUID, r db.ResitSheet, err error) (ResitSheet, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return ResitSheet{}, ErrResitNotFound
	}
	if err != nil {
		return ResitSheet{}, err
	}
	s := resitOf(r)
	rows, err := dbq.ResitMarks(ctx, db.ResitMarksParams{TenantID: tid, SheetID: r.ID})
	if err != nil {
		return ResitSheet{}, err
	}
	for _, m := range rows {
		s.Lines = append(s.Lines, ResitLine{StudentID: m.StudentID, FirstTotal: int(m.FirstTotal), FirstGrade: m.FirstGrade, CA: int(m.Ca),
			Mark: intp(m.Tenths), Absent: m.Flag != nil && *m.Flag == flagAbsent, EnteredBy: m.EnteredBy, EnteredAt: m.EnteredAt})
	}
	if s.Entrants, err = dbq.ResitEntrants(ctx, db.ResitEntrantsParams{TenantID: tid, SheetID: r.ID}); err != nil {
		return ResitSheet{}, err
	}
	return s, nil
}

// ResitSheetsIn is a semester's resit sheets, without their lines.
func (PGStore) ResitSheetsIn(ctx context.Context, semester uuid.UUID) ([]ResitSheet, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.ResitSheetsInSemester(ctx, db.ResitSheetsInSemesterParams{TenantID: tid, SemesterID: semester})
	return resitsOf(rows, err)
}

// ResitSheetsAt is the sheets in a status, without their lines.
func (PGStore) ResitSheetsAt(ctx context.Context, status ResitStatus, limit int) ([]ResitSheet, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.ResitSheetsInStatus(ctx, db.ResitSheetsInStatusParams{TenantID: tid, Status: string(status), Limit: int32(limit)})
	return resitsOf(rows, err)
}

func resitsOf(rows []db.ResitSheet, err error) ([]ResitSheet, error) {
	if err != nil {
		return nil, err
	}
	out := make([]ResitSheet, 0, len(rows))
	for _, r := range rows {
		out = append(out, resitOf(r))
	}
	return out, nil
}

// SetResitMarks writes the sheet's lines as entered, and adds whoever entered them to its entrants.
func (PGStore) SetResitMarks(ctx context.Context, s ResitSheet) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	for _, l := range s.Lines {
		var flag *string
		if l.Absent {
			f := flagAbsent
			flag = &f
		}
		if err := dbq.SetResitMark(ctx, db.SetResitMarkParams{TenantID: tid, SheetID: s.ID, StudentID: l.StudentID, Tenths: i32p(l.Mark),
			Flag: flag, EnteredBy: l.EnteredBy, EnteredAt: l.EnteredAt}); err != nil {
			return err
		}
	}
	for _, u := range s.Entrants {
		if err := dbq.AddResitEntrant(ctx, db.AddResitEntrantParams{TenantID: tid, SheetID: s.ID, UserID: u}); err != nil {
			return err
		}
	}
	return nil
}

func (PGStore) UpdateResitSheet(ctx context.Context, s ResitSheet) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	n, err := dbq.UpdateResitSheet(ctx, db.UpdateResitSheetParams{TenantID: tid, ID: s.ID, Status: string(s.Status), ReturnComment: s.ReturnComment,
		SubmittedBy: s.SubmittedBy, SubmittedAt: s.SubmittedAt, ApprovedBy: s.ApprovedBy, ApprovedAt: s.ApprovedAt, UpdatedAt: s.UpdatedAt,
		Version: int32(s.Version - 1)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

func resitOf(r db.ResitSheet) ResitSheet {
	return ResitSheet{ID: r.ID, SemesterID: r.SemesterID, OfferingID: r.OfferingID, DepartmentID: r.DepartmentID, FacultyID: r.FacultyID,
		CourseCode: r.CourseCode, Mode: ResitMode(r.Mode), MarkMax: int(r.MarkMax), Cap: r.Cap, CapTotal: intp(r.CapTotal),
		Status: ResitStatus(r.Status), ReturnComment: r.ReturnComment, OpenedBy: r.OpenedBy, SubmittedBy: r.SubmittedBy,
		SubmittedAt: r.SubmittedAt, ApprovedBy: r.ApprovedBy, ApprovedAt: r.ApprovedAt, Version: int(r.Version), CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt}
}
