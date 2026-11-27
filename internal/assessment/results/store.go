package results

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/assessment/results/db"
	"unisys/internal/database"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func q(ctx context.Context) (*db.Queries, uuid.UUID, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, uuid.Nil, err
	}
	return db.New(database.Conn(ctx)), tid, nil
}

func (PGStore) Insert(ctx context.Context, d Deliberation) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	err = dbq.InsertDeliberation(ctx, db.InsertDeliberationParams{ID: d.ID, TenantID: tid, SemesterID: d.SemesterID, ProgrammeID: d.ProgrammeID,
		Level: int32(d.Level), FacultyID: d.FacultyID, Status: string(d.Status), EndsOn: d.EndsOn, ConvenedBy: d.ConvenedBy,
		ConvenedAt: d.ConvenedAt, Version: int32(d.Version), CreatedAt: d.CreatedAt})
	if database.IsUniqueViolation(err) {
		return ErrConvened
	}
	if err != nil {
		return err
	}
	for _, m := range d.Members {
		if err := dbq.InsertMember(ctx, db.InsertMemberParams{TenantID: tid, DeliberationID: d.ID, UserID: m.UserID, President: m.President}); err != nil {
			return err
		}
	}
	return nil
}

func (st PGStore) Get(ctx context.Context, id uuid.UUID) (Deliberation, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Deliberation{}, err
	}
	r, err := dbq.GetDeliberation(ctx, db.GetDeliberationParams{TenantID: tid, ID: id})
	return st.full(ctx, dbq, tid, r, err)
}

func (st PGStore) GetForUpdate(ctx context.Context, id uuid.UUID) (Deliberation, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Deliberation{}, err
	}
	r, err := dbq.GetDeliberationForUpdate(ctx, db.GetDeliberationForUpdateParams{TenantID: tid, ID: id})
	return st.full(ctx, dbq, tid, r, err)
}

// full loads a deliberation's members, decisions and frozen results.
func (PGStore) full(ctx context.Context, dbq *db.Queries, tid uuid.UUID, r db.Deliberation, err error) (Deliberation, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Deliberation{}, ErrNotFound
	}
	if err != nil {
		return Deliberation{}, err
	}
	d := fromRow(r)
	ms, err := dbq.ListMembers(ctx, db.ListMembersParams{TenantID: tid, DeliberationID: d.ID})
	if err != nil {
		return Deliberation{}, err
	}
	for _, m := range ms {
		d.Members = append(d.Members, Member{UserID: m.UserID, President: m.President})
	}
	ds, err := dbq.ListDecisions(ctx, db.ListDecisionsParams{TenantID: tid, DeliberationID: d.ID})
	if err != nil {
		return Deliberation{}, err
	}
	for _, x := range ds {
		d.Decisions = append(d.Decisions, Decision{StudentID: x.StudentID, Outcome: Outcome(x.Outcome), Reason: x.Reason, By: x.DecidedBy, At: x.DecidedAt})
	}
	rs, err := dbq.ListResults(ctx, db.ListResultsParams{TenantID: tid, DeliberationID: d.ID})
	if err != nil {
		return Deliberation{}, err
	}
	for _, x := range rs {
		res := StudentResult{Student: Student{ID: x.StudentID}, Attempted: int(x.Attempted), Earned: int(x.Earned), GPA: x.Gpa,
			Proposal: Outcome(x.Proposal), Outcome: Outcome(x.Outcome), Reason: x.Reason, DecidedBy: x.DecidedBy}
		if err := json.Unmarshal(x.Courses, &res.Courses); err != nil {
			return Deliberation{}, err
		}
		d.Results = append(d.Results, res)
	}
	return d, nil
}

func fromRow(r db.Deliberation) Deliberation {
	return Deliberation{ID: r.ID, SemesterID: r.SemesterID, ProgrammeID: r.ProgrammeID, FacultyID: r.FacultyID, Level: int(r.Level),
		Status: Status(r.Status), EndsOn: r.EndsOn, ConvenedBy: r.ConvenedBy, ConvenedAt: r.ConvenedAt, Minutes: r.Minutes,
		SignedBy: r.SignedBy, SignedAt: r.SignedAt, PublishedBy: r.PublishedBy, PublishedAt: r.PublishedAt, Version: int(r.Version),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func (PGStore) ForSemester(ctx context.Context, semester uuid.UUID) ([]Deliberation, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.DeliberationsForSemester(ctx, db.DeliberationsForSemesterParams{TenantID: tid, SemesterID: semester})
	if err != nil {
		return nil, err
	}
	return withMembers(ctx, dbq, tid, rows)
}

func (PGStore) InStatus(ctx context.Context, status Status, limit int) ([]Deliberation, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.DeliberationsInStatus(ctx, db.DeliberationsInStatusParams{TenantID: tid, Status: string(status), Limit: int32(limit)})
	if err != nil {
		return nil, err
	}
	return withMembers(ctx, dbq, tid, rows)
}

func withMembers(ctx context.Context, dbq *db.Queries, tid uuid.UUID, rows []db.Deliberation) ([]Deliberation, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	ms, err := dbq.MembersOf(ctx, db.MembersOfParams{TenantID: tid, Deliberations: ids})
	if err != nil {
		return nil, err
	}
	by := map[uuid.UUID][]Member{}
	for _, m := range ms {
		by[m.DeliberationID] = append(by[m.DeliberationID], Member{UserID: m.UserID, President: m.President})
	}
	out := make([]Deliberation, 0, len(rows))
	for _, r := range rows {
		d := fromRow(r)
		d.Members = by[d.ID]
		out = append(out, d)
	}
	return out, nil
}

func (PGStore) Update(ctx context.Context, d Deliberation) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	n, err := dbq.UpdateDeliberation(ctx, db.UpdateDeliberationParams{TenantID: tid, ID: d.ID, Status: string(d.Status), Minutes: d.Minutes,
		SignedBy: d.SignedBy, SignedAt: d.SignedAt, PublishedBy: d.PublishedBy, PublishedAt: d.PublishedAt, UpdatedAt: d.UpdatedAt,
		Version: int32(d.Version - 1)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

func (PGStore) SetDecisions(ctx context.Context, d Deliberation) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	if err := dbq.DeleteDecisions(ctx, db.DeleteDecisionsParams{TenantID: tid, DeliberationID: d.ID}); err != nil {
		return err
	}
	for _, x := range d.Decisions {
		if err := dbq.InsertDecision(ctx, db.InsertDecisionParams{TenantID: tid, DeliberationID: d.ID, StudentID: x.StudentID,
			Outcome: string(x.Outcome), Reason: x.Reason, DecidedBy: x.By, DecidedAt: x.At}); err != nil {
			return err
		}
	}
	return nil
}

func (PGStore) SetResults(ctx context.Context, d Deliberation) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	for _, r := range d.Results {
		courses, err := json.Marshal(r.Courses)
		if err != nil {
			return err
		}
		if err := dbq.InsertResult(ctx, db.InsertResultParams{TenantID: tid, DeliberationID: d.ID, StudentID: r.ID, Attempted: int32(r.Attempted),
			Earned: int32(r.Earned), Gpa: r.GPA, Proposal: string(r.Proposal), Outcome: string(r.Outcome), Reason: r.Reason,
			DecidedBy: r.DecidedBy, Courses: courses}); err != nil {
			return err
		}
	}
	return nil
}

func (PGStore) PublishedFor(ctx context.Context, student uuid.UUID) ([]Published, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.PublishedForStudent(ctx, db.PublishedForStudentParams{TenantID: tid, StudentID: student})
	if err != nil {
		return nil, err
	}
	out := make([]Published, 0, len(rows))
	for _, r := range rows {
		p := Published{SemesterID: r.SemesterID, ProgrammeID: r.ProgrammeID, FacultyID: r.FacultyID, Level: int(r.Level),
			Attempted: int(r.Attempted), Earned: int(r.Earned), GPA: r.Gpa, Outcome: Outcome(r.Outcome)}
		if r.PublishedAt != nil {
			p.PublishedAt = *r.PublishedAt
		}
		if err := json.Unmarshal(r.Courses, &p.Courses); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (PGStore) PublishedIn(ctx context.Context, semester uuid.UUID) ([]PublishedLine, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.PublishedInSemester(ctx, db.PublishedInSemesterParams{TenantID: tid, SemesterID: semester})
	if err != nil {
		return nil, err
	}
	out := make([]PublishedLine, 0, len(rows))
	for _, r := range rows {
		l := PublishedLine{DeliberationID: r.DeliberationID, ProgrammeID: r.ProgrammeID, FacultyID: r.FacultyID, Level: int(r.Level),
			StudentID: r.StudentID, Outcome: Outcome(r.Outcome)}
		if err := json.Unmarshal(r.Courses, &l.Courses); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}
