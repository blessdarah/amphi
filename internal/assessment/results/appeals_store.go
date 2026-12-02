package results

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/assessment/results/db"
	"unisys/internal/database"
)

// PublishedRow is a student's published line of a deliberation, as stored (a grade change
// rewrites it).
type PublishedRow struct {
	PublishedLine
	SemesterID  uuid.UUID
	PublishedAt time.Time
	Result      StudentResult
}

// AppealFilter narrows the appeals listed; the zero value lists every one.
type AppealFilter struct {
	Semester *uuid.UUID
	Status   *AppealStatus
	Marker   *uuid.UUID
	Open     *bool // true: still being handled; false: decided or declined
	Limit    int
}

func (PGStore) PublishedResult(ctx context.Context, student, offering uuid.UUID) (PublishedRow, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return PublishedRow{}, err
	}
	r, err := dbq.PublishedResult(ctx, db.PublishedResultParams{TenantID: tid, StudentID: student, OfferingID: offering.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return PublishedRow{}, ErrNotPublished
	}
	if err != nil {
		return PublishedRow{}, err
	}
	var courses []CourseResult
	if err := json.Unmarshal(r.Courses, &courses); err != nil {
		return PublishedRow{}, err
	}
	out := PublishedRow{SemesterID: r.SemesterID,
		PublishedLine: PublishedLine{DeliberationID: r.DeliberationID, FacultyID: r.FacultyID, StudentID: r.StudentID, Outcome: Outcome(r.Outcome),
			Courses: courses},
		Result: StudentResult{Student: Student{ID: r.StudentID}, Courses: courses, Attempted: int(r.Attempted), Earned: int(r.Earned),
			GPA: r.Gpa, Proposal: Outcome(r.Proposal), Outcome: Outcome(r.Outcome), Reason: r.Reason, DecidedBy: r.DecidedBy}}
	if r.PublishedAt != nil {
		out.PublishedAt = *r.PublishedAt
	}
	return out, nil
}

func (PGStore) UpdateResult(ctx context.Context, deliberation uuid.UUID, r StudentResult) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	courses, err := json.Marshal(r.Courses)
	if err != nil {
		return err
	}
	return dbq.UpdateResult(ctx, db.UpdateResultParams{TenantID: tid, DeliberationID: deliberation, StudentID: r.ID, Attempted: int32(r.Attempted),
		Earned: int32(r.Earned), Gpa: r.GPA, Proposal: string(r.Proposal), Outcome: string(r.Outcome), Courses: courses})
}

func (PGStore) NextAppealNumber(ctx context.Context, year int) (int, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return 0, err
	}
	n, err := dbq.NextAppealNumber(ctx, db.NextAppealNumberParams{TenantID: tid, Year: int32(year)})
	return int(n), err
}

func (PGStore) InsertAppeal(ctx context.Context, a Appeal) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	err = dbq.InsertAppeal(ctx, db.InsertAppealParams{ID: a.ID, TenantID: tid, Reference: a.Reference, StudentID: a.StudentID,
		DeliberationID: a.DeliberationID, SemesterID: a.SemesterID, FacultyID: a.FacultyID, OfferingID: a.OfferingID, SheetID: a.SheetID,
		CourseCode: a.CourseCode, PublishedTotal: int32(a.PublishedTotal), PublishedGrade: a.PublishedGrade, Reason: a.Reason,
		Status: string(a.Status), FiledBy: a.FiledBy, FiledAt: a.FiledAt, Version: int32(a.Version)})
	if database.IsUniqueViolation(err) {
		return ErrAppealOpen
	}
	return err
}

func (PGStore) GetAppeal(ctx context.Context, id uuid.UUID) (Appeal, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Appeal{}, err
	}
	return appealOf(dbq.GetAppeal(ctx, db.GetAppealParams{TenantID: tid, ID: id}))
}

func (PGStore) GetAppealForUpdate(ctx context.Context, id uuid.UUID) (Appeal, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Appeal{}, err
	}
	return appealOf(dbq.GetAppealForUpdate(ctx, db.GetAppealForUpdateParams{TenantID: tid, ID: id}))
}

func (PGStore) ListAppeals(ctx context.Context, f AppealFilter) ([]Appeal, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	if f.Limit <= 0 {
		f.Limit = 500
	}
	p := db.ListAppealsParams{TenantID: tid, Limit: int32(f.Limit), SemesterID: f.Semester, MarkerID: f.Marker, Open: f.Open}
	if f.Status != nil {
		st := string(*f.Status)
		p.Status = &st
	}
	rows, err := dbq.ListAppeals(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Appeal, 0, len(rows))
	for _, r := range rows {
		a, _ := appealOf(r, nil)
		out = append(out, a)
	}
	return out, nil
}

func (PGStore) UpdateAppeal(ctx context.Context, a Appeal) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	n, err := dbq.UpdateAppeal(ctx, db.UpdateAppealParams{TenantID: tid, ID: a.ID, Status: string(a.Status), SentBy: a.SentBy, SentAt: a.SentAt,
		MarkerID: a.MarkerID, MarkBy: a.MarkBy, Blind: a.Blind, MarkerNote: a.MarkerNote, AssignedBy: a.AssignedBy, AssignedAt: a.AssignedAt,
		SecondExam: i32p(a.SecondExam), SecondTotal: i32p(a.SecondTotal), MarkedAt: a.MarkedAt, DecidedBy: a.DecidedBy, DecidedAt: a.DecidedAt,
		NewTotal: i32p(a.NewTotal), NewGrade: a.NewGrade, Decision: a.Decision, UpdatedAt: a.UpdatedAt, Version: int32(a.Version - 1)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

func (PGStore) InsertGradeChange(ctx context.Context, c GradeChange) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return dbq.InsertGradeChange(ctx, db.InsertGradeChangeParams{ID: c.ID, TenantID: tid, StudentID: c.StudentID, DeliberationID: c.DeliberationID,
		SemesterID: c.SemesterID, FacultyID: c.FacultyID, OfferingID: c.OfferingID, CourseCode: c.CourseCode, Kind: c.Kind, AppealID: c.AppealID,
		FromTotal: int32(c.FromTotal), FromGrade: c.FromGrade, ToTotal: int32(c.ToTotal), ToGrade: c.ToGrade, FromGpa: c.FromGPA, ToGpa: c.ToGPA,
		FromOutcome: string(c.FromOutcome), ToOutcome: string(c.ToOutcome), Reason: c.Reason, DecidedBy: c.DecidedBy, DecidedAt: c.DecidedAt})
}

func (PGStore) GradeChanges(ctx context.Context, semester uuid.UUID, limit int) ([]GradeChange, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.GradeChangesInSemester(ctx, db.GradeChangesInSemesterParams{TenantID: tid, SemesterID: semester, Limit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]GradeChange, 0, len(rows))
	for _, r := range rows {
		out = append(out, GradeChange{ID: r.ID, StudentID: r.StudentID, DeliberationID: r.DeliberationID, SemesterID: r.SemesterID,
			FacultyID: r.FacultyID, OfferingID: r.OfferingID, CourseCode: r.CourseCode, Kind: r.Kind, AppealID: r.AppealID,
			FromTotal: int(r.FromTotal), FromGrade: r.FromGrade, ToTotal: int(r.ToTotal), ToGrade: r.ToGrade, FromGPA: r.FromGpa, ToGPA: r.ToGpa,
			FromOutcome: Outcome(r.FromOutcome), ToOutcome: Outcome(r.ToOutcome), Reason: r.Reason, DecidedBy: r.DecidedBy, DecidedAt: r.DecidedAt})
	}
	return out, nil
}

func appealOf(r db.GradeAppeal, err error) (Appeal, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Appeal{}, ErrAppealNotFound
	}
	if err != nil {
		return Appeal{}, err
	}
	return Appeal{ID: r.ID, StudentID: r.StudentID, DeliberationID: r.DeliberationID, SemesterID: r.SemesterID, FacultyID: r.FacultyID,
		OfferingID: r.OfferingID, SheetID: r.SheetID, Reference: r.Reference, CourseCode: r.CourseCode, PublishedTotal: int(r.PublishedTotal),
		PublishedGrade: r.PublishedGrade, Reason: r.Reason, Status: AppealStatus(r.Status), FiledBy: r.FiledBy, FiledAt: r.FiledAt,
		SentBy: r.SentBy, SentAt: r.SentAt, MarkerID: r.MarkerID, MarkBy: r.MarkBy, Blind: r.Blind, MarkerNote: r.MarkerNote,
		AssignedBy: r.AssignedBy, AssignedAt: r.AssignedAt, SecondExam: intp(r.SecondExam), SecondTotal: intp(r.SecondTotal),
		MarkedAt: r.MarkedAt, DecidedBy: r.DecidedBy, DecidedAt: r.DecidedAt, NewTotal: intp(r.NewTotal), NewGrade: r.NewGrade,
		Decision: r.Decision, Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}, nil
}

func i32p(p *int) *int32 {
	if p == nil {
		return nil
	}
	v := int32(*p)
	return &v
}

func intp(p *int32) *int {
	if p == nil {
		return nil
	}
	v := int(*p)
	return &v
}
