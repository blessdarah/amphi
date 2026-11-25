package student

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"unisys/internal/database"
	"unisys/internal/lifecycle/student/db"
	"unisys/internal/platform/ids"
)

// PGStore wraps the sqlc code in ./db. It never opens transactions: it uses database.Conn(ctx).
type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) Get(ctx context.Context, id uuid.UUID) (Student, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Student{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetStudent(ctx, db.GetStudentParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Student{}, ErrNotFound
	}
	if err != nil {
		return Student{}, err
	}
	return fromRow(r), nil
}

func (PGStore) GetForUpdate(ctx context.Context, id uuid.UUID) (Student, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Student{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetStudentForUpdate(ctx, db.GetStudentForUpdateParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Student{}, ErrNotFound
	}
	if err != nil {
		return Student{}, err
	}
	return fromRow(r), nil
}

func (PGStore) IDByPerson(ctx context.Context, personID uuid.UUID) (uuid.UUID, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	id, err := db.New(database.Conn(ctx)).GetStudentIDByPerson(ctx, db.GetStudentIDByPersonParams{TenantID: tid, PersonID: personID})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	return id, err
}

func (PGStore) IsEnrolledFor(ctx context.Context, id, yearID uuid.UUID) (bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return false, err
	}
	return db.New(database.Conn(ctx)).IsEnrolledFor(ctx, db.IsEnrolledForParams{TenantID: tid, StudentID: id, AcademicYearID: yearID})
}

func (PGStore) CountCurrentInProgramme(ctx context.Context, programmeID uuid.UUID) (int, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return 0, err
	}
	n, err := db.New(database.Conn(ctx)).CountCurrentInProgramme(ctx, db.CountCurrentInProgrammeParams{TenantID: tid, ProgrammeID: programmeID})
	return int(n), err
}

func (PGStore) AnyStudents(ctx context.Context) (bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return false, err
	}
	return db.New(database.Conn(ctx)).AnyStudents(ctx, tid)
}

func (PGStore) CountCurrentByFaculty(ctx context.Context) (map[uuid.UUID]int, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).CountCurrentByFaculty(ctx, tid)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]int, len(rows))
	for _, r := range rows {
		out[r.FacultyID] = int(r.Students)
	}
	return out, nil
}

func (PGStore) CountInProgrammes(ctx context.Context, programmes []uuid.UUID) (int, error) {
	if len(programmes) == 0 {
		return 0, nil
	}
	tid, err := database.TenantID(ctx)
	if err != nil {
		return 0, err
	}
	n, err := db.New(database.Conn(ctx)).CountInProgrammes(ctx, db.CountInProgrammesParams{TenantID: tid, Programmes: programmes})
	return int(n), err
}

func (PGStore) Categories(ctx context.Context) ([]string, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	return db.New(database.Conn(ctx)).ListCategories(ctx, tid)
}

func (PGStore) Holder(ctx context.Context, id uuid.UUID) (Holder, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Holder{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetHolder(ctx, db.GetHolderParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Holder{}, ErrNotFound
	}
	if err != nil {
		return Holder{}, err
	}
	return Holder{Name: r.GivenNames + " " + r.FamilyName, Matricule: r.Matricule}, nil
}

func (PGStore) HolderByMatricule(ctx context.Context, matricule string) (uuid.UUID, Holder, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return uuid.Nil, Holder{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetHolderByMatricule(ctx, db.GetHolderByMatriculeParams{TenantID: tid, Matricule: matricule})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, Holder{}, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, Holder{}, err
	}
	return r.ID, Holder{Name: r.GivenNames + " " + r.FamilyName, Matricule: r.Matricule}, nil
}

// ---------- M06 records ----------

func fromRow(r db.Student) Student {
	st := Student{ID: r.ID, TenantID: r.TenantID, PersonID: r.PersonID, ApplicationID: r.ApplicationID, Matricule: r.Matricule,
		ProgrammeID: r.ProgrammeID, CurriculumVersionID: r.CurriculumVersionID, FacultyID: r.FacultyID, Level: int(r.Level),
		Category: r.Category, Status: Status(r.Status), Origin: Origin(r.Origin), Version: int(r.Version),
		Contact: Contact{Phone: str(r.Phone), Email: str(r.Email), Address: str(r.Address), EmergencyName: str(r.EmergencyName),
			EmergencyPhone: str(r.EmergencyPhone), PhoneVerified: r.PhoneVerified}}
	if r.EntryYear != nil {
		y := int(*r.EntryYear)
		st.EntryYear = &y
	}
	return st
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func int32p(p *int) *int32 {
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

func stale(n int64, err error) error {
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStale
	}
	return nil
}

func (PGStore) Insert(ctx context.Context, st Student, now time.Time) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	err = db.New(database.Conn(ctx)).InsertStudent(ctx, db.InsertStudentParams{ID: st.ID, TenantID: tid, PersonID: st.PersonID,
		ApplicationID: st.ApplicationID, Matricule: st.Matricule, ProgrammeID: st.ProgrammeID, CurriculumVersionID: st.CurriculumVersionID,
		FacultyID: st.FacultyID, Level: int32(st.Level), Category: st.Category, Status: string(st.Status), Phone: opt(st.Contact.Phone),
		Email: opt(st.Contact.Email), Origin: string(st.Origin), EntryYear: int32p(st.EntryYear), CreatedAt: now})
	if database.IsUniqueViolation(err) {
		return ErrMatriculeTaken
	}
	return err
}

func (PGStore) Update(ctx context.Context, st Student, now time.Time) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	c := st.Contact
	return stale(db.New(database.Conn(ctx)).UpdateStudent(ctx, db.UpdateStudentParams{TenantID: tid, ID: st.ID, ProgrammeID: st.ProgrammeID,
		CurriculumVersionID: st.CurriculumVersionID, FacultyID: st.FacultyID, Level: int32(st.Level), Status: string(st.Status),
		Phone: opt(c.Phone), Email: opt(c.Email), Address: opt(c.Address), EmergencyName: opt(c.EmergencyName),
		EmergencyPhone: opt(c.EmergencyPhone), PhoneVerified: c.PhoneVerified, Version: int32(st.Version), UpdatedAt: now}))
}

func (PGStore) EnrolForYear(ctx context.Context, student, year uuid.UUID, level int, now time.Time) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).EnrolForYear(ctx, db.EnrolForYearParams{TenantID: tid, StudentID: student, AcademicYearID: year,
		Level: int32(level), EnrolledAt: now})
}

func (PGStore) NextMatricule(ctx context.Context, year int, faculty string) (int64, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return 0, err
	}
	return db.New(database.Conn(ctx)).NextMatriculeNumber(ctx, db.NextMatriculeNumberParams{TenantID: tid, Year: int32(year), FacultyCode: faculty})
}

func (PGStore) PeekMatricule(ctx context.Context, year int, faculty string) (int64, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return 0, err
	}
	return db.New(database.Conn(ctx)).PeekMatriculeNumber(ctx, db.PeekMatriculeNumberParams{TenantID: tid, Year: int32(year), FacultyCode: faculty})
}

func (PGStore) MatriculeTaken(ctx context.Context, m string) (bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return false, err
	}
	return db.New(database.Conn(ctx)).MatriculeTaken(ctx, db.MatriculeTakenParams{TenantID: tid, Matricule: m})
}

func (PGStore) FindExisting(ctx context.Context, email, family, given string, dob time.Time) (uuid.UUID, bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return uuid.Nil, false, err
	}
	id, err := db.New(database.Conn(ctx)).FindExistingStudent(ctx, db.FindExistingStudentParams{TenantID: tid, Email: email,
		FamilyName: family, GivenNames: given, DateOfBirth: dob})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	return id, err == nil, err
}

// InsertAccount is the person, their user (the login's subject) and the Student role.
func (PGStore) InsertAccount(ctx context.Context, a Account, by uuid.UUID, now, inviteExpires time.Time) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	q := db.New(database.Conn(ctx))
	dob := a.Person.DateOfBirth
	if err := q.InsertPerson(ctx, db.InsertPersonParams{ID: a.Person.ID, TenantID: tid, FamilyName: a.Person.FamilyName, GivenNames: a.Person.GivenNames,
		DateOfBirth: dob, PlaceOfBirth: opt(a.Person.PlaceOfBirth), Sex: opt(a.Person.Sex), Nationality: opt(a.Person.Nationality)}); err != nil {
		return err
	}
	if err := q.InsertStudentUser(ctx, db.InsertStudentUserParams{ID: a.UserID, TenantID: tid, PersonID: a.Person.ID, OidcSubject: a.Subject,
		InvitedAt: &now, InviteExpiresAt: &inviteExpires}); err != nil {
		return err
	}
	return q.GrantStudentRole(ctx, db.GrantStudentRoleParams{ID: ids.New(), TenantID: tid, UserID: a.UserID, ValidFrom: now, GrantedBy: by})
}

// GrantStudent gives an existing user (an applicant admitted through M05) the Student role.
func (PGStore) GrantStudent(ctx context.Context, user, by uuid.UUID, now time.Time) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).GrantStudentRole(ctx, db.GrantStudentRoleParams{ID: ids.New(), TenantID: tid, UserID: user, ValidFrom: now, GrantedBy: by})
}

func (PGStore) UserOfPerson(ctx context.Context, person uuid.UUID) (uuid.UUID, string, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return uuid.Nil, "", err
	}
	r, err := db.New(database.Conn(ctx)).UserOfPerson(ctx, db.UserOfPersonParams{TenantID: tid, PersonID: person})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", ErrNotFound
	}
	return r.ID, r.OidcSubject, err
}

func (PGStore) InsertHistory(ctx context.Context, h History) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).InsertHistory(ctx, db.InsertHistoryParams{ID: h.ID, TenantID: tid, StudentID: h.StudentID, Kind: h.Kind,
		ProgrammeID: h.ProgrammeID, CurriculumVersionID: h.CurriculumVersionID, FacultyID: h.FacultyID, Level: int32(h.Level),
		Reason: h.Reason, RecordedBy: h.RecordedBy, RecordedAt: h.RecordedAt})
}

func (PGStore) History(ctx context.Context, student uuid.UUID) ([]History, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).ListHistory(ctx, db.ListHistoryParams{TenantID: tid, StudentID: student})
	if err != nil {
		return nil, err
	}
	out := make([]History, 0, len(rows))
	for _, r := range rows {
		out = append(out, History{ID: r.ID, StudentID: r.StudentID, Kind: r.Kind, Placement: Placement{ProgrammeID: r.ProgrammeID,
			CurriculumVersionID: r.CurriculumVersionID, FacultyID: r.FacultyID, Level: int(r.Level)}, Reason: r.Reason,
			RecordedBy: r.RecordedBy, RecordedAt: r.RecordedAt})
	}
	return out, nil
}

// ---------- the ready list ----------

func candidateFrom(r db.AdmissionCandidate) Candidate {
	cv := r.CurriculumVersionID
	return Candidate{ID: r.ID, CandidateInput: CandidateInput{Reference: r.Reference, FamilyName: r.FamilyName, GivenNames: r.GivenNames,
		DateOfBirth: r.DateOfBirth, PlaceOfBirth: r.PlaceOfBirth, Sex: r.Sex, Nationality: r.Nationality, Email: r.Email, Phone: r.Phone,
		ProgrammeID: r.ProgrammeID, CurriculumVersionID: &cv, Level: int(r.Level), Category: r.Category, EntryYear: int(r.EntryYear)},
		Status: CandidateStatus(r.Status), PersonID: r.PersonID, Matricule: str(r.Matricule), StudentID: r.StudentID, LastError: r.LastError, CreatedBy: r.CreatedBy,
		Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

// candidateConflict turns a unique violation into what it means.
func candidateConflict(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		switch pg.ConstraintName {
		case "admission_candidates_ready_email":
			return ErrEmailQueued
		case "admission_candidates_matricule":
			return ErrMatriculeTaken
		}
		return ErrReferenceTaken
	}
	return err
}

func (PGStore) InsertCandidate(ctx context.Context, c Candidate) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return candidateConflict(db.New(database.Conn(ctx)).InsertCandidate(ctx, db.InsertCandidateParams{ID: c.ID, TenantID: tid, Reference: c.Reference,
		FamilyName: c.FamilyName, GivenNames: c.GivenNames, DateOfBirth: c.DateOfBirth, PlaceOfBirth: c.PlaceOfBirth, Sex: c.Sex,
		Nationality: c.Nationality, Email: c.Email, Phone: c.Phone, ProgrammeID: c.ProgrammeID, CurriculumVersionID: *c.CurriculumVersionID,
		Level: int32(c.Level), Category: c.Category, EntryYear: int32(c.EntryYear), Status: string(c.Status), CreatedBy: c.CreatedBy,
		Version: int32(c.Version), CreatedAt: c.CreatedAt, PersonID: c.PersonID}))
}

func (PGStore) GetCandidate(ctx context.Context, id uuid.UUID, lock bool) (Candidate, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Candidate{}, err
	}
	q := db.New(database.Conn(ctx))
	var r db.AdmissionCandidate
	if lock {
		r, err = q.GetCandidateForUpdate(ctx, db.GetCandidateForUpdateParams{TenantID: tid, ID: id})
	} else {
		r, err = q.GetCandidate(ctx, db.GetCandidateParams{TenantID: tid, ID: id})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Candidate{}, ErrCandidateNotFound
	}
	if err != nil {
		return Candidate{}, err
	}
	return candidateFrom(r), nil
}

func (PGStore) UpdateCandidate(ctx context.Context, c Candidate) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	n, err := db.New(database.Conn(ctx)).UpdateCandidate(ctx, db.UpdateCandidateParams{TenantID: tid, ID: c.ID, FamilyName: c.FamilyName,
		GivenNames: c.GivenNames, DateOfBirth: c.DateOfBirth, PlaceOfBirth: c.PlaceOfBirth, Sex: c.Sex, Nationality: c.Nationality,
		Email: c.Email, Phone: c.Phone, ProgrammeID: c.ProgrammeID, CurriculumVersionID: *c.CurriculumVersionID, Level: int32(c.Level),
		Category: c.Category, EntryYear: int32(c.EntryYear), Status: string(c.Status), Matricule: opt(c.Matricule), StudentID: c.StudentID,
		LastError: c.LastError, Version: int32(c.Version), UpdatedAt: c.UpdatedAt})
	return stale(n, candidateConflict(err))
}

func (PGStore) ListCandidates(ctx context.Context, f CandidateFilter, limit int) ([]Candidate, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListCandidatesParams{TenantID: tid, ProgrammeID: f.ProgrammeID, RowLimit: int32(limit), RowOffset: int32(max(f.Offset, 0)),
		Q: opt(likeEscape(f.Query)), After: opt(f.After)}
	if f.Status != "" {
		st := string(f.Status)
		p.Status = &st
	}
	rows, err := db.New(database.Conn(ctx)).ListCandidates(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(rows))
	for _, r := range rows {
		out = append(out, candidateFrom(r))
	}
	return out, nil
}

func (PGStore) CountCandidates(ctx context.Context, query string) ([]CandidateCount, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).CountCandidates(ctx, db.CountCandidatesParams{TenantID: tid, Q: opt(likeEscape(query))})
	if err != nil {
		return nil, err
	}
	out := make([]CandidateCount, 0, len(rows))
	for _, r := range rows {
		out = append(out, CandidateCount{Status: CandidateStatus(r.Status), ProgrammeID: r.ProgrammeID, N: int(r.N)})
	}
	return out, nil
}

func (PGStore) ReferencesTaken(ctx context.Context, refs []string) ([]string, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	return db.New(database.Conn(ctx)).CandidateReferencesTaken(ctx, db.CandidateReferencesTakenParams{TenantID: tid, Refs: refs})
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.TrimSpace(s))
}

// ---------- records ----------

func (PGStore) Person(ctx context.Context, id uuid.UUID) (Person, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Person{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetPerson(ctx, db.GetPersonParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Person{}, ErrNotFound
	}
	if err != nil {
		return Person{}, err
	}
	return Person{ID: r.ID, FamilyName: r.FamilyName, GivenNames: r.GivenNames, DateOfBirth: r.DateOfBirth, PlaceOfBirth: str(r.PlaceOfBirth),
		Sex: str(r.Sex), Nationality: str(r.Nationality)}, nil
}

func (PGStore) UpdatePerson(ctx context.Context, p Person) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).UpdatePerson(ctx, db.UpdatePersonParams{TenantID: tid, ID: p.ID, FamilyName: p.FamilyName, GivenNames: p.GivenNames,
		DateOfBirth: p.DateOfBirth, PlaceOfBirth: opt(p.PlaceOfBirth), Sex: opt(p.Sex), Nationality: opt(p.Nationality)})
}

func (PGStore) ProgrammesWithStudents(ctx context.Context) ([]uuid.UUID, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	return db.New(database.Conn(ctx)).ProgrammesWithStudents(ctx, tid)
}

func (PGStore) List(ctx context.Context, programmes []uuid.UUID, f StudentFilter, limit int) ([]Listed, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListStudentsParams{TenantID: tid, Programmes: programmes, FacultyID: f.FacultyID, ProgrammeID: f.ProgrammeID,
		Level: int32p(f.Level), Q: opt(likeEscape(f.Query)), After: opt(f.After), RowLimit: int32(limit), RowOffset: int32(max(f.Offset, 0))}
	if f.Status != "" {
		st := string(f.Status)
		p.Status = &st
	}
	rows, err := db.New(database.Conn(ctx)).ListStudents(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Listed, 0, len(rows))
	for _, r := range rows {
		st := fromRow(db.Student{ID: r.ID, TenantID: r.TenantID, PersonID: r.PersonID, ApplicationID: r.ApplicationID, Matricule: r.Matricule,
			ProgrammeID: r.ProgrammeID, CurriculumVersionID: r.CurriculumVersionID, FacultyID: r.FacultyID, Level: r.Level, Category: r.Category,
			Status: r.Status, Phone: r.Phone, Email: r.Email, Address: r.Address, EmergencyName: r.EmergencyName, EmergencyPhone: r.EmergencyPhone,
			Version: r.Version, Origin: r.Origin, EntryYear: r.EntryYear, PhoneVerified: r.PhoneVerified})
		out = append(out, Listed{Student: st, FamilyName: r.FamilyName, GivenNames: r.GivenNames})
	}
	return out, nil
}

func (PGStore) CountStudents(ctx context.Context, programmes []uuid.UUID, query string) ([]StudentCount, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).CountStudents(ctx, db.CountStudentsParams{TenantID: tid, Programmes: programmes, Q: opt(likeEscape(query))})
	if err != nil {
		return nil, err
	}
	out := make([]StudentCount, 0, len(rows))
	for _, r := range rows {
		out = append(out, StudentCount{Status: Status(r.Status), FacultyID: r.FacultyID, ProgrammeID: r.ProgrammeID, Level: int(r.Level), N: int(r.N)})
	}
	return out, nil
}

func (PGStore) UsesFile(ctx context.Context, student, file uuid.UUID) (bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return false, err
	}
	return db.New(database.Conn(ctx)).StudentUsesFile(ctx, db.StudentUsesFileParams{TenantID: tid, StudentID: student, FileID: file})
}

// ---------- documents ----------

func requirementFrom(r db.DocumentRequirement) Requirement {
	return Requirement{ID: r.ID, Code: r.Code, NameEN: r.NameEn, NameFR: r.NameFr, Required: r.Required, Active: r.Active, Version: int(r.Version)}
}

func (PGStore) InsertRequirement(ctx context.Context, x Requirement, now time.Time) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	err = db.New(database.Conn(ctx)).InsertRequirement(ctx, db.InsertRequirementParams{ID: x.ID, TenantID: tid, Code: x.Code, NameEn: x.NameEN,
		NameFr: x.NameFR, Required: x.Required, Active: x.Active, Version: int32(x.Version), CreatedAt: now})
	if database.IsUniqueViolation(err) {
		return ErrRequirementTaken
	}
	return err
}

func (PGStore) GetRequirement(ctx context.Context, id uuid.UUID, lock bool) (Requirement, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Requirement{}, err
	}
	q := db.New(database.Conn(ctx))
	var r db.DocumentRequirement
	if lock {
		r, err = q.GetRequirementForUpdate(ctx, db.GetRequirementForUpdateParams{TenantID: tid, ID: id})
	} else {
		r, err = q.GetRequirement(ctx, db.GetRequirementParams{TenantID: tid, ID: id})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Requirement{}, ErrRequirementGone
	}
	if err != nil {
		return Requirement{}, err
	}
	return requirementFrom(r), nil
}

func (PGStore) UpdateRequirement(ctx context.Context, x Requirement, now time.Time) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return stale(db.New(database.Conn(ctx)).UpdateRequirement(ctx, db.UpdateRequirementParams{TenantID: tid, ID: x.ID, NameEn: x.NameEN, NameFr: x.NameFR,
		Required: x.Required, Active: x.Active, Version: int32(x.Version), UpdatedAt: now}))
}

func (PGStore) Requirements(ctx context.Context, all bool) ([]Requirement, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).ListRequirements(ctx, db.ListRequirementsParams{TenantID: tid, AllRows: all})
	if err != nil {
		return nil, err
	}
	out := make([]Requirement, 0, len(rows))
	for _, r := range rows {
		out = append(out, requirementFrom(r))
	}
	return out, nil
}

func submissionFrom(r db.DocumentSubmission) Submission {
	return Submission{ID: r.ID, StudentID: r.StudentID, RequirementID: r.RequirementID, FileID: r.FileID, Status: DocumentStatus(r.Status),
		ReviewedBy: r.ReviewedBy, ReviewedAt: r.ReviewedAt, RejectReason: r.RejectReason, Version: int(r.Version), UpdatedAt: r.UpdatedAt}
}

func (PGStore) SubmissionFor(ctx context.Context, student, requirement uuid.UUID) (Submission, bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Submission{}, false, err
	}
	r, err := db.New(database.Conn(ctx)).GetSubmissionFor(ctx, db.GetSubmissionForParams{TenantID: tid, StudentID: student, RequirementID: requirement})
	if errors.Is(err, pgx.ErrNoRows) {
		return Submission{}, false, nil
	}
	if err != nil {
		return Submission{}, false, err
	}
	return submissionFrom(r), true, nil
}

func (PGStore) GetSubmission(ctx context.Context, id uuid.UUID) (Submission, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Submission{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetSubmissionForUpdate(ctx, db.GetSubmissionForUpdateParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Submission{}, ErrSubmissionGone
	}
	if err != nil {
		return Submission{}, err
	}
	return submissionFrom(r), nil
}

func (PGStore) InsertSubmission(ctx context.Context, d Submission) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).InsertSubmission(ctx, db.InsertSubmissionParams{ID: d.ID, TenantID: tid, StudentID: d.StudentID,
		RequirementID: d.RequirementID, FileID: d.FileID, Status: string(d.Status), Version: int32(d.Version), CreatedAt: d.UpdatedAt})
}

func (PGStore) UpdateSubmission(ctx context.Context, d Submission) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return stale(db.New(database.Conn(ctx)).UpdateSubmission(ctx, db.UpdateSubmissionParams{TenantID: tid, ID: d.ID, FileID: d.FileID, Status: string(d.Status),
		ReviewedBy: d.ReviewedBy, ReviewedAt: d.ReviewedAt, RejectReason: d.RejectReason, Version: int32(d.Version), UpdatedAt: d.UpdatedAt}))
}

func (PGStore) SubmissionsOf(ctx context.Context, student uuid.UUID) ([]Submission, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).ListSubmissionsOf(ctx, db.ListSubmissionsOfParams{TenantID: tid, StudentID: student})
	if err != nil {
		return nil, err
	}
	out := make([]Submission, 0, len(rows))
	for _, r := range rows {
		out = append(out, submissionFrom(r))
	}
	return out, nil
}

func (PGStore) ReviewQueue(ctx context.Context, programmes []uuid.UUID, limit int) ([]QueueItem, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).ListSubmissionQueue(ctx, db.ListSubmissionQueueParams{TenantID: tid, Programmes: programmes, RowLimit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]QueueItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, QueueItem{Submission: Submission{ID: r.ID, StudentID: r.StudentID, RequirementID: r.RequirementID, FileID: r.FileID,
			Status: DocumentStatus(r.Status), Version: int(r.Version), UpdatedAt: r.UpdatedAt}, ProgrammeID: r.ProgrammeID, Matricule: r.Matricule,
			Name: r.GivenNames + " " + r.FamilyName, RequirementCode: r.RequirementCode, NameEN: r.NameEn, NameFR: r.NameFr})
	}
	return out, nil
}

// ---------- corrections ----------

func correctionFrom(r db.RecordCorrection) Correction {
	return Correction{ID: r.ID, StudentID: r.StudentID, Field: r.Field, OldValue: r.OldValue, NewValue: r.NewValue, Reason: r.Reason,
		ProofFileID: r.ProofFileID, Status: CorrectionStatus(r.Status), RequestedBy: r.RequestedBy, DecidedBy: r.DecidedBy, DecidedAt: r.DecidedAt,
		Note: r.Note, Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func (PGStore) InsertCorrection(ctx context.Context, c Correction) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	err = db.New(database.Conn(ctx)).InsertCorrection(ctx, db.InsertCorrectionParams{ID: c.ID, TenantID: tid, StudentID: c.StudentID, Field: c.Field,
		OldValue: c.OldValue, NewValue: c.NewValue, Reason: c.Reason, ProofFileID: c.ProofFileID, Status: string(c.Status),
		RequestedBy: c.RequestedBy, Version: int32(c.Version), CreatedAt: c.CreatedAt})
	if database.IsUniqueViolation(err) {
		return ErrCorrectionOpen
	}
	return err
}

func (PGStore) GetCorrection(ctx context.Context, id uuid.UUID) (Correction, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Correction{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetCorrectionForUpdate(ctx, db.GetCorrectionForUpdateParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Correction{}, ErrCorrectionGone
	}
	if err != nil {
		return Correction{}, err
	}
	return correctionFrom(r), nil
}

func (PGStore) UpdateCorrection(ctx context.Context, c Correction) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return stale(db.New(database.Conn(ctx)).UpdateCorrection(ctx, db.UpdateCorrectionParams{TenantID: tid, ID: c.ID, NewValue: c.NewValue, ProofFileID: c.ProofFileID,
		Status: string(c.Status), DecidedBy: c.DecidedBy, DecidedAt: c.DecidedAt, Note: c.Note, Version: int32(c.Version), UpdatedAt: c.UpdatedAt}))
}

func (PGStore) Corrections(ctx context.Context, f CorrectionFilter, limit int) ([]Correction, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListCorrectionsParams{TenantID: tid, StudentID: f.Student, Status: opt(string(f.Status)), Field: opt(f.Field),
		Q: opt(likeEscape(f.Query)), RowLimit: int32(limit), RowOffset: int32(max(f.Offset, 0))}
	rows, err := db.New(database.Conn(ctx)).ListCorrections(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Correction, 0, len(rows))
	for _, r := range rows {
		out = append(out, correctionFrom(r))
	}
	return out, nil
}

func (PGStore) CountCorrections(ctx context.Context, query string) ([]CorrectionCount, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).CountCorrections(ctx, db.CountCorrectionsParams{TenantID: tid, Q: opt(likeEscape(query))})
	if err != nil {
		return nil, err
	}
	out := make([]CorrectionCount, 0, len(rows))
	for _, r := range rows {
		out = append(out, CorrectionCount{Status: CorrectionStatus(r.Status), Field: r.Field, N: int(r.N)})
	}
	return out, nil
}

// ---------- status requests ----------

func requestFrom(r db.StatusChangeRequest) StatusRequest {
	return StatusRequest{ID: r.ID, StudentID: r.StudentID, Kind: RequestKind(r.Kind), Reason: r.Reason, EffectiveOn: r.EffectiveOn, UntilOn: r.UntilOn,
		EvidenceFileID: r.EvidenceFileID, ToProgrammeID: r.ToProgrammeID, ToCurriculumID: r.ToCurriculumID, ToLevel: intp(r.ToLevel),
		Status: RequestStatus(r.Status), RequestedBy: r.RequestedBy, DecidedBy: r.DecidedBy, DecidedAt: r.DecidedAt, DecisionNote: r.DecisionNote,
		RecordedBy: r.RecordedBy, RecordedAt: r.RecordedAt, Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func (PGStore) InsertRequest(ctx context.Context, x StatusRequest) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	err = db.New(database.Conn(ctx)).InsertStatusRequest(ctx, db.InsertStatusRequestParams{ID: x.ID, TenantID: tid, StudentID: x.StudentID, Kind: string(x.Kind),
		Reason: x.Reason, EffectiveOn: x.EffectiveOn, UntilOn: x.UntilOn, EvidenceFileID: x.EvidenceFileID, ToProgrammeID: x.ToProgrammeID,
		ToCurriculumID: x.ToCurriculumID, ToLevel: int32p(x.ToLevel), Status: string(x.Status), RequestedBy: x.RequestedBy, Version: int32(x.Version), CreatedAt: x.CreatedAt})
	if database.IsUniqueViolation(err) {
		return ErrRequestOpen
	}
	return err
}

func (PGStore) GetRequest(ctx context.Context, id uuid.UUID) (StatusRequest, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return StatusRequest{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetStatusRequestForUpdate(ctx, db.GetStatusRequestForUpdateParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return StatusRequest{}, ErrRequestGone
	}
	if err != nil {
		return StatusRequest{}, err
	}
	return requestFrom(r), nil
}

func (PGStore) UpdateRequest(ctx context.Context, x StatusRequest) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	n, err := db.New(database.Conn(ctx)).UpdateStatusRequest(ctx, db.UpdateStatusRequestParams{TenantID: tid, ID: x.ID, Reason: x.Reason, EffectiveOn: x.EffectiveOn,
		UntilOn: x.UntilOn, EvidenceFileID: x.EvidenceFileID, Status: string(x.Status), DecidedBy: x.DecidedBy, DecidedAt: x.DecidedAt,
		DecisionNote: x.DecisionNote, RecordedBy: x.RecordedBy, RecordedAt: x.RecordedAt, Version: int32(x.Version), UpdatedAt: x.UpdatedAt})
	if database.IsUniqueViolation(err) {
		return ErrRequestOpen
	}
	return stale(n, err)
}

func (PGStore) Requests(ctx context.Context, programmes []uuid.UUID, f RequestFilter, limit int) ([]StatusRequest, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListStatusRequestsParams{TenantID: tid, Programmes: programmes, StudentID: f.Student, Status: opt(string(f.Status)),
		Kind: opt(string(f.Kind)), Q: opt(likeEscape(f.Query)), RowLimit: int32(limit), RowOffset: int32(max(f.Offset, 0))}
	rows, err := db.New(database.Conn(ctx)).ListStatusRequests(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]StatusRequest, 0, len(rows))
	for _, r := range rows {
		out = append(out, requestFrom(r))
	}
	return out, nil
}

func (PGStore) CountRequests(ctx context.Context, programmes []uuid.UUID, query string) ([]RequestCount, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).CountStatusRequests(ctx, db.CountStatusRequestsParams{TenantID: tid, Programmes: programmes, Q: opt(likeEscape(query))})
	if err != nil {
		return nil, err
	}
	out := make([]RequestCount, 0, len(rows))
	for _, r := range rows {
		out = append(out, RequestCount{Status: RequestStatus(r.Status), Kind: RequestKind(r.Kind), N: int(r.N)})
	}
	return out, nil
}

func (PGStore) RequestsOf(ctx context.Context, student uuid.UUID) ([]StatusRequest, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).ListStatusRequestsOf(ctx, db.ListStatusRequestsOfParams{TenantID: tid, StudentID: student})
	if err != nil {
		return nil, err
	}
	out := make([]StatusRequest, 0, len(rows))
	for _, r := range rows {
		out = append(out, requestFrom(r))
	}
	return out, nil
}

// ---------- lists for registration (M07) ----------

func (PGStore) EnrolledCounts(ctx context.Context, yearID uuid.UUID) (map[ProgrammeLevel]int, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).EnrolledCounts(ctx, db.EnrolledCountsParams{TenantID: tid, AcademicYearID: yearID})
	if err != nil {
		return nil, err
	}
	out := make(map[ProgrammeLevel]int, len(rows))
	for _, r := range rows {
		out[ProgrammeLevel{ProgrammeID: r.ProgrammeID, Level: int(r.Level)}] = int(r.N)
	}
	return out, nil
}

func (PGStore) EnrolledIn(ctx context.Context, yearID, programmeID uuid.UUID, level *int) ([]Row, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	var l *int32
	if level != nil {
		v := int32(*level)
		l = &v
	}
	rows, err := db.New(database.Conn(ctx)).EnrolledIn(ctx, db.EnrolledInParams{TenantID: tid, AcademicYearID: yearID,
		ProgrammeID: programmeID, Level: l})
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, Row{ID: r.ID, Matricule: r.Matricule, Name: r.GivenNames + " " + r.FamilyName, ProgrammeID: r.ProgrammeID, Level: int(r.Level)})
	}
	return out, nil
}

func (PGStore) EnrolledPage(ctx context.Context, yearID uuid.UUID, q EnrolledQuery) ([]Row, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).EnrolledPage(ctx, db.EnrolledPageParams{TenantID: tid, AcademicYearID: yearID,
		ProgrammeID: q.ProgrammeID, Level: int32p(q.Level), Exclude: nonNil(q.Exclude), OnlyIds: q.Only, Q: opt(likeEscape(q.Q)),
		RowOffset: int32(q.Offset), RowLimit: int32(q.Limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, Row{ID: r.ID, Matricule: r.Matricule, Name: r.GivenNames + " " + r.FamilyName, ProgrammeID: r.ProgrammeID, Level: int(r.Level)})
	}
	return out, nil
}

func (PGStore) EnrolledTally(ctx context.Context, yearID uuid.UUID, q EnrolledQuery, started []uuid.UUID) ([]EnrolledCount, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).EnrolledTally(ctx, db.EnrolledTallyParams{TenantID: tid, AcademicYearID: yearID,
		ProgrammeID: q.ProgrammeID, Exclude: nonNil(q.Exclude), Started: nonNil(started), Q: opt(likeEscape(q.Q))})
	if err != nil {
		return nil, err
	}
	out := make([]EnrolledCount, 0, len(rows))
	for _, r := range rows {
		out = append(out, EnrolledCount{Level: int(r.Level), Started: r.Started, N: int(r.N)})
	}
	return out, nil
}

// nonNil: an empty array, not null (any(null) is null, so "not in null" would drop every row).
func nonNil(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

func (PGStore) Rows(ctx context.Context, ids []uuid.UUID) ([]Row, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).StudentRows(ctx, db.StudentRowsParams{TenantID: tid, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, Row{ID: r.ID, Matricule: r.Matricule, Name: r.GivenNames + " " + r.FamilyName, ProgrammeID: r.ProgrammeID,
			Level: int(r.Level), FacultyID: r.FacultyID})
	}
	return out, nil
}

func (PGStore) Profiles(ctx context.Context, ids []uuid.UUID) ([]ProfileRow, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).StudentProfiles(ctx, db.StudentProfilesParams{TenantID: tid, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make([]ProfileRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, ProfileRow{ID: r.ID, ProgrammeID: r.ProgrammeID, FacultyID: r.FacultyID, Matricule: r.Matricule,
			Name: r.GivenNames + " " + r.FamilyName, Level: int(r.Level), Category: r.Category, Sex: r.Sex, Status: Status(r.Status)})
	}
	return out, nil
}

func (PGStore) Matching(ctx context.Context, yearID uuid.UUID, q MatchQuery) ([]ProfileRow, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.MatchingStudentsParams{TenantID: tid, AcademicYearID: yearID, Faculties: q.Faculties, Programmes: q.Programmes,
		Categories: q.Categories, Sex: q.Sex, RowLimit: int32(q.Limit)}
	if p.Faculties == nil {
		p.Faculties = []uuid.UUID{}
	}
	if p.Programmes == nil {
		p.Programmes = []uuid.UUID{}
	}
	if p.Categories == nil {
		p.Categories = []string{}
	}
	if q.MinLevel != nil {
		l := int32(*q.MinLevel)
		p.MinLevel = &l
	}
	if q.MaxLevel != nil {
		l := int32(*q.MaxLevel)
		p.MaxLevel = &l
	}
	rows, err := db.New(database.Conn(ctx)).MatchingStudents(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]ProfileRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, ProfileRow{ID: r.ID, ProgrammeID: r.ProgrammeID, FacultyID: r.FacultyID, Matricule: r.Matricule,
			Name: r.GivenNames + " " + r.FamilyName, Level: int(r.Level), Category: r.Category, Sex: r.Sex, Status: Status(r.Status)})
	}
	return out, nil
}
