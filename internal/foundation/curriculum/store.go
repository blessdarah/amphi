package curriculum

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"unisys/internal/database"
	"unisys/internal/foundation/curriculum/db"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (s PGStore) Insert(ctx context.Context, v Version) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	err = db.New(database.Conn(ctx)).InsertVersion(ctx, db.InsertVersionParams{
		ID: v.ID, TenantID: tid, ProgrammeID: v.ProgrammeID, DepartmentID: v.DepartmentID, Number: int32(v.Number),
		FromYear: int32(v.FromYear), Notes: v.Notes, Status: string(v.Status), CopiedFrom: v.CopiedFrom,
		Version: int32(v.Version), CreatedAt: v.CreatedAt,
	})
	if database.IsUniqueViolation(err) {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && strings.Contains(pe.ConstraintName, "from_year") {
			return ErrYearTaken
		}
		return ErrStaleVersion // two versions numbered at once: the caller retries
	}
	if err != nil {
		return err
	}
	return s.writeContents(ctx, tid, v, false)
}

// writeContents writes the groups and entries, replacing any there were.
func (PGStore) writeContents(ctx context.Context, tid uuid.UUID, v Version, replace bool) error {
	q := db.New(database.Conn(ctx))
	if replace {
		if err := q.DeleteEntries(ctx, db.DeleteEntriesParams{TenantID: tid, VersionID: v.ID}); err != nil {
			return err
		}
		if err := q.DeleteGroups(ctx, db.DeleteGroupsParams{TenantID: tid, VersionID: v.ID}); err != nil {
			return err
		}
	}
	for _, g := range v.Groups {
		if err := q.InsertGroup(ctx, db.InsertGroupParams{TenantID: tid, VersionID: v.ID, Code: g.Code,
			Level: int32(g.Level), Semester: int32(g.Semester), OptionCode: g.Option, NameEn: g.NameEN, NameFr: g.NameFR,
			MinCredits: int32(g.MinCredits)}); err != nil {
			return err
		}
	}
	for _, e := range v.Entries {
		var group *string
		if e.Group != "" {
			g := e.Group
			group = &g
		}
		if err := q.InsertEntry(ctx, db.InsertEntryParams{TenantID: tid, VersionID: v.ID, CourseID: e.CourseID,
			OptionCode: e.Option, Level: int32(e.Level), Semester: int32(e.Semester), Kind: string(e.Kind),
			GroupCode: group, CourseCode: e.CourseCode, Credits: int32(e.Credits)}); err != nil {
			return err
		}
	}
	return nil
}

func (s PGStore) Get(ctx context.Context, id uuid.UUID) (Version, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Version{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetVersion(ctx, db.GetVersionParams{TenantID: tid, ID: id})
	return s.full(ctx, tid, r, err)
}

func (s PGStore) GetForUpdate(ctx context.Context, id uuid.UUID) (Version, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Version{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetVersionForUpdate(ctx, db.GetVersionForUpdateParams{TenantID: tid, ID: id})
	return s.full(ctx, tid, r, err)
}

// full loads a version's groups, entries and decisions.
func (PGStore) full(ctx context.Context, tid uuid.UUID, r db.CurriculumVersion, err error) (Version, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Version{}, ErrNotFound
	}
	if err != nil {
		return Version{}, err
	}
	v := fromRow(r)
	q := db.New(database.Conn(ctx))
	gs, err := q.ListGroups(ctx, db.ListGroupsParams{TenantID: tid, VersionID: v.ID})
	if err != nil {
		return Version{}, err
	}
	v.Groups = make([]Group, 0, len(gs))
	for _, g := range gs {
		v.Groups = append(v.Groups, Group{Code: g.Code, Level: int(g.Level), Semester: int(g.Semester), Option: g.OptionCode,
			NameEN: g.NameEn, NameFR: g.NameFr, MinCredits: int(g.MinCredits)})
	}
	es, err := q.ListEntries(ctx, db.ListEntriesParams{TenantID: tid, VersionID: v.ID})
	if err != nil {
		return Version{}, err
	}
	v.Entries = make([]Entry, 0, len(es))
	for _, e := range es {
		x := Entry{CourseID: e.CourseID, CourseCode: e.CourseCode, Credits: int(e.Credits), Level: int(e.Level),
			Semester: int(e.Semester), Option: e.OptionCode, Kind: Kind(e.Kind)}
		if e.GroupCode != nil {
			x.Group = *e.GroupCode
		}
		v.Entries = append(v.Entries, x)
	}
	ds, err := q.ListDecisions(ctx, db.ListDecisionsParams{TenantID: tid, VersionID: v.ID})
	if err != nil {
		return Version{}, err
	}
	v.Decisions = make([]Decision, 0, len(ds))
	for _, d := range ds {
		v.Decisions = append(v.Decisions, Decision{ID: d.ID, Stage: Stage(d.Stage), Outcome: Outcome(d.Outcome),
			By: d.DecidedBy, At: d.DecidedAt, Comment: d.Comment, Reference: d.Reference})
	}
	return v, nil
}

func fromRow(r db.CurriculumVersion) Version {
	return Version{ID: r.ID, ProgrammeID: r.ProgrammeID, DepartmentID: r.DepartmentID, Number: int(r.Number),
		FromYear: int(r.FromYear), Notes: r.Notes, Status: Status(r.Status), CopiedFrom: r.CopiedFrom,
		SubmittedBy: r.SubmittedBy, SubmittedAt: r.SubmittedAt, ApprovedAt: r.ApprovedAt, Version: int(r.Version),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func (PGStore) List(ctx context.Context, f Filter, limit int) ([]Version, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListVersionsParams{TenantID: tid, ProgrammeID: f.ProgrammeID, DepartmentID: f.DepartmentID, After: f.After,
		RowLimit: int32(limit)}
	if f.Status != nil {
		st := string(*f.Status)
		p.Status = &st
	}
	rows, err := db.New(database.Conn(ctx)).ListVersions(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Version, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}

func (s PGStore) Update(ctx context.Context, v Version, contents bool) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	n, err := db.New(database.Conn(ctx)).UpdateVersion(ctx, db.UpdateVersionParams{
		TenantID: tid, ID: v.ID, FromYear: int32(v.FromYear), Notes: v.Notes, Status: string(v.Status),
		SubmittedBy: v.SubmittedBy, SubmittedAt: v.SubmittedAt, ApprovedAt: v.ApprovedAt,
		Version: int32(v.Version), UpdatedAt: v.UpdatedAt,
	})
	if database.IsUniqueViolation(err) { // the intake year was changed to one that is taken
		return ErrYearTaken
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	if contents {
		return s.writeContents(ctx, tid, v, true)
	}
	return nil
}

func (PGStore) AddDecision(ctx context.Context, id uuid.UUID, d Decision) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).InsertDecision(ctx, db.InsertDecisionParams{ID: d.ID, TenantID: tid, VersionID: id,
		Stage: string(d.Stage), Outcome: string(d.Outcome), DecidedBy: d.By, DecidedAt: d.At, Comment: d.Comment,
		Reference: d.Reference})
}

func (PGStore) Delete(ctx context.Context, v Version) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	n, err := db.New(database.Conn(ctx)).DeleteVersion(ctx, db.DeleteVersionParams{TenantID: tid, ID: v.ID, Version: int32(v.Version)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

func (PGStore) NextNumber(ctx context.Context, programmeID uuid.UUID) (int, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return 0, err
	}
	n, err := db.New(database.Conn(ctx)).NextNumber(ctx, db.NextNumberParams{TenantID: tid, ProgrammeID: programmeID})
	return int(n), err
}

func (PGStore) ApprovedYears(ctx context.Context, programmeIDs []uuid.UUID) (map[uuid.UUID][]int, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).ApprovedYears(ctx, db.ApprovedYearsParams{TenantID: tid, ProgrammeIds: programmeIDs})
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]int{}
	for _, r := range rows {
		out[r.ProgrammeID] = append(out[r.ProgrammeID], int(r.FromYear))
	}
	return out, nil
}

func (s PGStore) LatestApproved(ctx context.Context, programmeID uuid.UUID, before int) (Version, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Version{}, err
	}
	r, err := db.New(database.Conn(ctx)).LatestApproved(ctx, db.LatestApprovedParams{TenantID: tid, ProgrammeID: programmeID,
		FromYear: int32(before)})
	return s.full(ctx, tid, r, err)
}

func (PGStore) CourseInApproved(ctx context.Context, courseID uuid.UUID) (bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return false, err
	}
	return db.New(database.Conn(ctx)).CourseInApproved(ctx, db.CourseInApprovedParams{TenantID: tid, CourseID: courseID})
}

func (PGStore) CoursesInSemester(ctx context.Context, semester int) ([]uuid.UUID, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	return db.New(database.Conn(ctx)).CoursesInSemester(ctx, db.CoursesInSemesterParams{TenantID: tid, Semester: int32(semester)})
}

// placementsSQL is hand-written (not in queries.sql) until sqlc runs again on this toolchain.
const placementsSQL = `select v.programme_id, v.id, v.number, v.from_year, v.status, e.level, e.semester, e.option_code, e.kind
from curriculum_entries e
join curriculum_versions v on v.tenant_id = e.tenant_id and v.id = e.version_id
where e.tenant_id = $1 and e.course_id = $2
order by v.programme_id, v.number desc, e.level, e.semester, e.option_code`

func (PGStore) Placements(ctx context.Context, courseID uuid.UUID) ([]Placement, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := database.Conn(ctx).Query(ctx, placementsSQL, tid, courseID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Placement, error) {
		var p Placement
		var number, year, level, semester int32
		var status, kind string
		err := r.Scan(&p.ProgrammeID, &p.VersionID, &number, &year, &status, &level, &semester, &p.Option, &kind)
		p.Number, p.FromYear, p.Level, p.Semester = int(number), int(year), int(level), int(semester)
		p.Status, p.Kind = Status(status), Kind(kind)
		return p, err
	})
}
