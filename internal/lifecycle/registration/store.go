package registration

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"unisys/internal/database"
	"unisys/internal/lifecycle/registration/db"
)

// PGStore persists the module through the sqlc code in ./db.
type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func q(ctx context.Context) (*db.Queries, uuid.UUID, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, uuid.Nil, err
	}
	return db.New(database.Conn(ctx)), tid, nil
}

func i32(v *int) *int32 {
	if v == nil {
		return nil
	}
	n := int32(*v)
	return &n
}

func intp(v *int32) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}

func strp(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func clockOf(m int) pgtype.Time {
	return pgtype.Time{Microseconds: int64(m) * 60_000_000, Valid: true}
}

func minutes(t pgtype.Time) int { return int(t.Microseconds / 60_000_000) }

// ---------- offerings ----------

func fromOffering(r db.Offering) Offering {
	return Offering{ID: r.ID, SemesterID: r.SemesterID, CourseID: r.CourseID, DepartmentID: r.DepartmentID, Group: r.GroupCode,
		CourseCode: r.CourseCode, TitleEN: r.TitleEn, TitleFR: r.TitleFr, Credits: int(r.Credits), Capacity: intp(r.Capacity),
		SeatsTaken: int(r.SeatsTaken), Lecturers: []uuid.UUID{}, Slots: []Slot{}, Status: OfferingStatus(r.Status),
		ReturnComment: r.ReturnComment, SubmittedBy: r.SubmittedBy, SubmittedAt: r.SubmittedAt, DecidedBy: r.DecidedBy,
		DecidedAt: r.DecidedAt, Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

// withPlans fills the lecturers and slots of offerings.
func withPlans(ctx context.Context, dbq *db.Queries, tid uuid.UUID, rows []db.Offering) ([]Offering, error) {
	out := make([]Offering, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, 0, len(rows))
	index := map[uuid.UUID]int{}
	for i, r := range rows {
		out = append(out, fromOffering(r))
		ids = append(ids, r.ID)
		index[r.ID] = i
	}
	ls, err := dbq.OfferingLecturers(ctx, db.OfferingLecturersParams{TenantID: tid, Offerings: ids})
	if err != nil {
		return nil, err
	}
	for _, l := range ls {
		o := &out[index[l.OfferingID]]
		o.Lecturers = append(o.Lecturers, l.PersonID)
	}
	ss, err := dbq.OfferingSlots(ctx, db.OfferingSlotsParams{TenantID: tid, Offerings: ids})
	if err != nil {
		return nil, err
	}
	for _, s := range ss {
		o := &out[index[s.OfferingID]]
		o.Slots = append(o.Slots, Slot{Day: int(s.Day), Start: minutes(s.StartsAt), End: minutes(s.EndsAt)})
	}
	for i := range out {
		slices.SortFunc(out[i].Lecturers, compareIDs)
	}
	return out, nil
}

func savePlan(ctx context.Context, dbq *db.Queries, tid uuid.UUID, o Offering) error {
	if err := dbq.DeleteOfferingLecturers(ctx, db.DeleteOfferingLecturersParams{TenantID: tid, OfferingID: o.ID}); err != nil {
		return err
	}
	for _, p := range o.Lecturers {
		if err := dbq.InsertOfferingLecturer(ctx, db.InsertOfferingLecturerParams{TenantID: tid, OfferingID: o.ID, PersonID: p}); err != nil {
			return err
		}
	}
	if err := dbq.DeleteOfferingSlots(ctx, db.DeleteOfferingSlotsParams{TenantID: tid, OfferingID: o.ID}); err != nil {
		return err
	}
	for _, s := range o.Slots {
		if err := dbq.InsertOfferingSlot(ctx, db.InsertOfferingSlotParams{TenantID: tid, OfferingID: o.ID, Day: int32(s.Day),
			StartsAt: clockOf(s.Start), EndsAt: clockOf(s.End)}); err != nil {
			return err
		}
	}
	return nil
}

func (PGStore) InsertOffering(ctx context.Context, o Offering) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	err = dbq.InsertOffering(ctx, db.InsertOfferingParams{ID: o.ID, TenantID: tid, SemesterID: o.SemesterID, CourseID: o.CourseID,
		DepartmentID: o.DepartmentID, GroupCode: o.Group, CourseCode: o.CourseCode, TitleEn: o.TitleEN, TitleFr: o.TitleFR,
		Credits: int32(o.Credits), Capacity: i32(o.Capacity), SeatsTaken: int32(o.SeatsTaken), Status: string(o.Status),
		ReturnComment: o.ReturnComment, SubmittedBy: o.SubmittedBy, SubmittedAt: o.SubmittedAt, DecidedBy: o.DecidedBy,
		DecidedAt: o.DecidedAt, Version: int32(o.Version), CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt})
	if database.IsUniqueViolation(err) {
		return ErrOfferingExists
	}
	if err != nil {
		return err
	}
	return savePlan(ctx, dbq, tid, o)
}

func (PGStore) UpdateOffering(ctx context.Context, o Offering) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	n, err := dbq.UpdateOffering(ctx, db.UpdateOfferingParams{TenantID: tid, ID: o.ID, GroupCode: o.Group, Capacity: i32(o.Capacity),
		Status: string(o.Status), ReturnComment: o.ReturnComment, SubmittedBy: o.SubmittedBy, SubmittedAt: o.SubmittedAt,
		DecidedBy: o.DecidedBy, DecidedAt: o.DecidedAt, UpdatedAt: o.UpdatedAt, Version: int32(o.Version)})
	if database.IsUniqueViolation(err) {
		return ErrOfferingExists
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrOfferingStale
	}
	return savePlan(ctx, dbq, tid, o)
}

func (PGStore) DeleteOffering(ctx context.Context, id uuid.UUID) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return dbq.DeleteOffering(ctx, db.DeleteOfferingParams{TenantID: tid, ID: id})
}

func (PGStore) GetOffering(ctx context.Context, id uuid.UUID, forUpdate bool) (Offering, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Offering{}, err
	}
	var r db.Offering
	if forUpdate {
		r, err = dbq.GetOfferingForUpdate(ctx, db.GetOfferingForUpdateParams{TenantID: tid, ID: id})
	} else {
		r, err = dbq.GetOffering(ctx, db.GetOfferingParams{TenantID: tid, ID: id})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Offering{}, ErrOfferingNotFound
	}
	if err != nil {
		return Offering{}, err
	}
	out, err := withPlans(ctx, dbq, tid, []db.Offering{r})
	if err != nil {
		return Offering{}, err
	}
	return out[0], nil
}

func (PGStore) ListOfferings(ctx context.Context, f OfferingFilter, limit int) ([]Offering, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	var status *string
	if f.Status != nil {
		s := string(*f.Status)
		status = &s
	}
	rows, err := dbq.ListOfferings(ctx, db.ListOfferingsParams{TenantID: tid, SemesterID: f.SemesterID, Departments: f.Departments,
		CourseID: f.CourseID, Status: status, Lecturer: f.LecturerID, MaxRows: int32(limit)})
	if err != nil {
		return nil, err
	}
	return withPlans(ctx, dbq, tid, rows)
}

func (PGStore) OfferingsFor(ctx context.Context, semester uuid.UUID, courses []uuid.UUID) ([]Offering, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.ApprovedOfferingsFor(ctx, db.ApprovedOfferingsForParams{TenantID: tid, SemesterID: semester, Courses: courses})
	if err != nil {
		return nil, err
	}
	return withPlans(ctx, dbq, tid, rows)
}

func (PGStore) OfferingsByIDs(ctx context.Context, ids []uuid.UUID) ([]Offering, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.OfferingsByIDs(ctx, db.OfferingsByIDsParams{TenantID: tid, Ids: ids})
	if err != nil {
		return nil, err
	}
	return withPlans(ctx, dbq, tid, rows)
}

func (PGStore) TakeSeat(ctx context.Context, offering uuid.UUID) (bool, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return false, err
	}
	n, err := dbq.TakeSeat(ctx, db.TakeSeatParams{TenantID: tid, ID: offering})
	return n == 1, err
}

func (PGStore) ReleaseSeat(ctx context.Context, offering uuid.UUID) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return dbq.ReleaseSeat(ctx, db.ReleaseSeatParams{TenantID: tid, ID: offering})
}

func (PGStore) OfferedCourses(ctx context.Context, semester uuid.UUID) (map[uuid.UUID]bool, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := dbq.OfferedCourses(ctx, db.OfferedCoursesParams{TenantID: tid, SemesterID: semester})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// ---------- registrations ----------

func fromRegistration(r db.Registration, lines []db.RegistrationLine) Registration {
	reg := Registration{ID: r.ID, StudentID: r.StudentID, SemesterID: r.SemesterID, ProgrammeID: r.ProgrammeID,
		DepartmentID: r.DepartmentID, FacultyID: r.FacultyID, Level: int(r.Level), Status: Status(r.Status),
		Credits: CreditRange{Min: int(r.CreditMin), Max: int(r.CreditMax)}, RegisteredAt: r.RegisteredAt,
		Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Lines: make([]Line, 0, len(lines))}
	if r.Reference != nil {
		reg.Reference = *r.Reference
	}
	for _, l := range lines {
		reg.Lines = append(reg.Lines, Line{OfferingID: l.OfferingID, CourseID: l.CourseID, Credits: int(l.Credits),
			Kind: LineKind(l.Kind), Locked: l.Locked})
	}
	sortLines(reg.Lines)
	return reg
}

func (PGStore) OpenDraft(ctx context.Context, r Registration) (bool, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return false, err
	}
	n, err := dbq.InsertRegistration(ctx, db.InsertRegistrationParams{ID: r.ID, TenantID: tid, StudentID: r.StudentID,
		SemesterID: r.SemesterID, ProgrammeID: r.ProgrammeID, DepartmentID: r.DepartmentID, FacultyID: r.FacultyID,
		Level: int32(r.Level), Status: string(r.Status), CreditMin: int32(r.Credits.Min), CreditMax: int32(r.Credits.Max),
		CreatedAt: r.CreatedAt})
	if err != nil || n == 0 {
		return false, err
	}
	return true, insertLines(ctx, dbq, tid, r)
}

func insertLines(ctx context.Context, dbq *db.Queries, tid uuid.UUID, r Registration) error {
	for _, l := range r.Lines {
		if err := dbq.InsertRegistrationLine(ctx, db.InsertRegistrationLineParams{TenantID: tid, RegistrationID: r.ID,
			OfferingID: l.OfferingID, CourseID: l.CourseID, Credits: int32(l.Credits), Kind: string(l.Kind), Locked: l.Locked,
			AddedAt: r.UpdatedAt}); err != nil {
			return err
		}
	}
	return nil
}

func loadRegistration(ctx context.Context, dbq *db.Queries, tid uuid.UUID, r db.Registration, err error) (Registration, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Registration{}, ErrNotFound
	}
	if err != nil {
		return Registration{}, err
	}
	lines, err := dbq.RegistrationLines(ctx, db.RegistrationLinesParams{TenantID: tid, RegistrationID: r.ID})
	if err != nil {
		return Registration{}, err
	}
	return fromRegistration(r, lines), nil
}

func (PGStore) GetRegistration(ctx context.Context, id uuid.UUID, forUpdate bool) (Registration, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Registration{}, err
	}
	var r db.Registration
	if forUpdate {
		r, err = dbq.GetRegistrationForUpdate(ctx, db.GetRegistrationForUpdateParams{TenantID: tid, ID: id})
	} else {
		r, err = dbq.GetRegistration(ctx, db.GetRegistrationParams{TenantID: tid, ID: id})
	}
	return loadRegistration(ctx, dbq, tid, r, err)
}

func (PGStore) RegistrationFor(ctx context.Context, student, semester uuid.UUID, forUpdate bool) (*Registration, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	var r db.Registration
	if forUpdate {
		r, err = dbq.RegistrationForUpdate(ctx, db.RegistrationForUpdateParams{TenantID: tid, StudentID: student, SemesterID: semester})
	} else {
		r, err = dbq.RegistrationFor(ctx, db.RegistrationForParams{TenantID: tid, StudentID: student, SemesterID: semester})
	}
	reg, err := loadRegistration(ctx, dbq, tid, r, err)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &reg, nil
}

func (PGStore) SaveRegistration(ctx context.Context, r Registration) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	n, err := dbq.UpdateRegistration(ctx, db.UpdateRegistrationParams{TenantID: tid, ID: r.ID, Status: string(r.Status),
		CreditMin: int32(r.Credits.Min), CreditMax: int32(r.Credits.Max), Reference: strp(r.Reference),
		RegisteredAt: r.RegisteredAt, UpdatedAt: r.UpdatedAt, Version: int32(r.Version)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStale
	}
	if err := dbq.DeleteRegistrationLines(ctx, db.DeleteRegistrationLinesParams{TenantID: tid, RegistrationID: r.ID}); err != nil {
		return err
	}
	return insertLines(ctx, dbq, tid, r)
}

func (PGStore) NextReference(ctx context.Context, semester uuid.UUID) (int, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return 0, err
	}
	n, err := dbq.NextRegistrationNumber(ctx, db.NextRegistrationNumberParams{TenantID: tid, SemesterID: semester})
	return int(n), err
}

func (PGStore) InsertChange(ctx context.Context, id, registration uuid.UUID, ch Change, by uuid.UUID, at time.Time) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return dbq.InsertRegistrationChange(ctx, db.InsertRegistrationChangeParams{ID: id, TenantID: tid, RegistrationID: registration,
		Added: ch.Added, Dropped: ch.Dropped, CreditsAfter: int32(ch.CreditsAfter), ChangedBy: by, ChangedAt: at})
}

func (PGStore) ListChanges(ctx context.Context, registration uuid.UUID) ([]ChangeEntry, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.ListRegistrationChanges(ctx, db.ListRegistrationChangesParams{TenantID: tid, RegistrationID: registration})
	if err != nil {
		return nil, err
	}
	out := make([]ChangeEntry, 0, len(rows))
	for _, r := range rows {
		out = append(out, ChangeEntry{Change: Change{Added: r.Added, Dropped: r.Dropped, CreditsAfter: int(r.CreditsAfter)},
			ChangedBy: r.ChangedBy, ChangedAt: r.ChangedAt})
	}
	return out, nil
}

type keyBody struct {
	RegistrationID uuid.UUID `json:"registrationId"`
}

func (PGStore) ClaimKey(ctx context.Context, key string, r IdempotencyRecord) (IdempotencyRecord, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return IdempotencyRecord{}, err
	}
	body, err := json.Marshal(keyBody{r.RegistrationID})
	if err != nil {
		return IdempotencyRecord{}, err
	}
	row, err := dbq.ClaimRegistrationKey(ctx, db.ClaimRegistrationKeyParams{TenantID: tid, Key: key, UserID: r.UserID,
		RequestHash: r.Hash, ResponseBody: body})
	if err != nil {
		return IdempotencyRecord{}, err
	}
	var b keyBody
	if err := json.Unmarshal(row.ResponseBody, &b); err != nil {
		return IdempotencyRecord{}, err
	}
	return IdempotencyRecord{UserID: row.UserID, RegistrationID: b.RegistrationID, Hash: row.RequestHash, Inserted: row.Inserted}, nil
}

func (PGStore) BoardCounts(ctx context.Context, semester uuid.UUID, programmes []uuid.UUID) ([]BoardCount, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.BoardCounts(ctx, db.BoardCountsParams{TenantID: tid, SemesterID: semester, Programmes: programmes})
	if err != nil {
		return nil, err
	}
	out := make([]BoardCount, 0, len(rows))
	for _, r := range rows {
		out = append(out, BoardCount{ProgrammeID: r.ProgrammeID, Level: int(r.Level), Status: Status(r.Status), Count: int(r.N)})
	}
	return out, nil
}

func (PGStore) StatusesFor(ctx context.Context, semester uuid.UUID, students []uuid.UUID) (map[uuid.UUID]Status, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.StatusesFor(ctx, db.StatusesForParams{TenantID: tid, SemesterID: semester, Students: students})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Status, len(rows))
	for _, r := range rows {
		out[r.StudentID] = Status(r.Status)
	}
	return out, nil
}

func (PGStore) ProgrammeStatuses(ctx context.Context, semester, programme uuid.UUID) (map[uuid.UUID]Status, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.ProgrammeStatuses(ctx, db.ProgrammeStatusesParams{TenantID: tid, SemesterID: semester, ProgrammeID: programme})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Status, len(rows))
	for _, r := range rows {
		out[r.StudentID] = Status(r.Status)
	}
	return out, nil
}

func (PGStore) ClassList(ctx context.Context, offering uuid.UUID) ([]uuid.UUID, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	return dbq.ClassList(ctx, db.ClassListParams{TenantID: tid, OfferingID: offering})
}

// ---------- exceptions ----------

func fromException(r db.RegistrationException) Exception {
	return Exception{ID: r.ID, StudentID: r.StudentID, SemesterID: r.SemesterID, DepartmentID: r.DepartmentID,
		Kind: ExceptionKind(r.Kind), Status: ExceptionStatus(r.Status), Reason: r.Reason, Credits: intp(r.Credits),
		UntilOn: r.UntilOn, RequestedBy: r.RequestedBy, RequestedAt: r.RequestedAt, DecidedBy: r.DecidedBy,
		DecidedAt: r.DecidedAt, DecisionNote: r.DecisionNote, Version: int(r.Version)}
}

func (PGStore) InsertException(ctx context.Context, e Exception) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	err = dbq.InsertException(ctx, db.InsertExceptionParams{ID: e.ID, TenantID: tid, StudentID: e.StudentID, SemesterID: e.SemesterID,
		DepartmentID: e.DepartmentID, Kind: string(e.Kind), Status: string(e.Status), Reason: e.Reason, Credits: i32(e.Credits),
		UntilOn: e.UntilOn, RequestedBy: e.RequestedBy, RequestedAt: e.RequestedAt, DecidedBy: e.DecidedBy, DecidedAt: e.DecidedAt,
		DecisionNote: e.DecisionNote, Version: int32(e.Version)})
	if database.IsUniqueViolation(err) {
		return ErrExceptionPending
	}
	return err
}

func (PGStore) UpdateException(ctx context.Context, e Exception) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	n, err := dbq.UpdateException(ctx, db.UpdateExceptionParams{TenantID: tid, ID: e.ID, Status: string(e.Status), UntilOn: e.UntilOn,
		DecidedBy: e.DecidedBy, DecidedAt: e.DecidedAt, DecisionNote: e.DecisionNote, Version: int32(e.Version)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrExceptionStale
	}
	return nil
}

func (PGStore) GetException(ctx context.Context, id uuid.UUID, forUpdate bool) (Exception, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Exception{}, err
	}
	var r db.RegistrationException
	if forUpdate {
		r, err = dbq.GetExceptionForUpdate(ctx, db.GetExceptionForUpdateParams{TenantID: tid, ID: id})
	} else {
		r, err = dbq.GetException(ctx, db.GetExceptionParams{TenantID: tid, ID: id})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Exception{}, ErrExceptionNotFound
	}
	if err != nil {
		return Exception{}, err
	}
	return fromException(r), nil
}

func (PGStore) ListExceptions(ctx context.Context, f ExceptionFilter, limit int) ([]Exception, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	var kind, status *string
	if f.Kind != nil {
		k := string(*f.Kind)
		kind = &k
	}
	if f.Status != nil {
		s := string(*f.Status)
		status = &s
	}
	rows, err := dbq.ListExceptions(ctx, db.ListExceptionsParams{TenantID: tid, SemesterID: f.SemesterID, Kind: kind, Status: status,
		Departments: f.Departments, StudentID: f.StudentID, MaxRows: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Exception, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromException(r))
	}
	return out, nil
}

func (PGStore) LateUntil(ctx context.Context, student, semester uuid.UUID) (*time.Time, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	t, err := dbq.LateUntil(ctx, db.LateUntilParams{TenantID: tid, StudentID: student, SemesterID: semester})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return t, err
}

func (PGStore) CreditMax(ctx context.Context, student, semester uuid.UUID) (*int, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	n, err := dbq.CreditMax(ctx, db.CreditMaxParams{TenantID: tid, StudentID: student, SemesterID: semester})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return intp(n), err
}

func (PGStore) Cohorts(ctx context.Context, semester uuid.UUID) ([]Cohort, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.Cohorts(ctx, db.CohortsParams{TenantID: tid, SemesterID: semester})
	if err != nil {
		return nil, err
	}
	out := make([]Cohort, 0, len(rows))
	for _, r := range rows {
		out = append(out, Cohort{ProgrammeID: r.ProgrammeID, FacultyID: r.FacultyID, Level: int(r.Level), Students: int(r.N)})
	}
	return out, nil
}

func (PGStore) CohortLines(ctx context.Context, semester, programme uuid.UUID, level int) ([]CohortLine, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.CohortLines(ctx, db.CohortLinesParams{TenantID: tid, SemesterID: semester, ProgrammeID: programme, Level: int32(level)})
	if err != nil {
		return nil, err
	}
	out := make([]CohortLine, 0, len(rows))
	for _, r := range rows {
		out = append(out, CohortLine{StudentID: r.StudentID, OfferingID: r.OfferingID, CourseID: r.CourseID, Credits: int(r.Credits)})
	}
	return out, nil
}
