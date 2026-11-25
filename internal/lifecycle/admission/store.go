package admission

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"unisys/internal/database"
	"unisys/internal/lifecycle/admission/db"
	"unisys/internal/platform/ids"
	"unisys/internal/platform/money"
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

func stale(n int64, err error) error {
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStale
	}
	return nil
}

func notFound(err, nf error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return nf
	}
	return err
}

func constraint(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.ConstraintName
	}
	return ""
}

func optStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// ---------- intakes ----------

func intakeFrom(r db.AdmissionIntake, ps []db.AdmissionIntakeProgramme) (Intake, error) {
	in := Intake{ID: r.ID, IntakeInput: IntakeInput{Code: r.Code, NameEN: r.NameEn, NameFR: r.NameFr, AcademicYearID: r.AcademicYearID,
		OpensOn: r.OpensOn, ClosesOn: r.ClosesOn, ListDueOn: r.ListDueOn, LettersBy: r.LettersBy, AcceptBy: r.AcceptBy,
		WaitlistHours: int(r.WaitlistHours), MaxChoices: int(r.MaxChoices), FormFee: money.XAF(r.FormFee), AcceptanceFee: money.XAF(r.AcceptanceFee)},
		Status: IntakeStatus(r.Status), CreatedBy: r.CreatedBy, Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		Documents: []DocumentSpec{}, Programmes: make([]IntakeProgramme, 0, len(ps))}
	if err := json.Unmarshal(r.Documents, &in.Documents); err != nil {
		return Intake{}, err
	}
	for _, p := range ps {
		in.Programmes = append(in.Programmes, IntakeProgramme{ProgrammeID: p.ProgrammeID, Places: int(p.Places), Route: Route(p.Route),
			RequirementEN: p.RequirementEn, RequirementFR: p.RequirementFr, ExamOn: p.ExamOn})
	}
	return in, nil
}

func (PGStore) InsertIntake(ctx context.Context, in Intake) error {
	qs, tid, err := q(ctx)
	if err != nil {
		return err
	}
	docs, err := json.Marshal(in.Documents)
	if err != nil {
		return err
	}
	err = qs.InsertIntake(ctx, db.InsertIntakeParams{ID: in.ID, TenantID: tid, Code: in.Code, NameEn: in.NameEN, NameFr: in.NameFR,
		AcademicYearID: in.AcademicYearID, OpensOn: in.OpensOn, ClosesOn: in.ClosesOn, ListDueOn: in.ListDueOn, LettersBy: in.LettersBy,
		AcceptBy: in.AcceptBy, WaitlistHours: int32(in.WaitlistHours), MaxChoices: int32(in.MaxChoices), FormFee: int64(in.FormFee),
		AcceptanceFee: int64(in.AcceptanceFee), Documents: docs, Status: string(in.Status), CreatedBy: in.CreatedBy, Version: int32(in.Version),
		CreatedAt: in.CreatedAt})
	if database.IsUniqueViolation(err) {
		return ErrCodeTaken
	}
	if err != nil {
		return err
	}
	return insertProgrammes(ctx, qs, tid, in)
}

func insertProgrammes(ctx context.Context, qs *db.Queries, tid uuid.UUID, in Intake) error {
	for _, p := range in.Programmes {
		if err := qs.InsertIntakeProgramme(ctx, db.InsertIntakeProgrammeParams{TenantID: tid, IntakeID: in.ID, ProgrammeID: p.ProgrammeID,
			Places: int32(p.Places), Route: string(p.Route), RequirementEn: p.RequirementEN, RequirementFr: p.RequirementFR, ExamOn: p.ExamOn}); err != nil {
			return err
		}
	}
	return nil
}

func (PGStore) GetIntake(ctx context.Context, id uuid.UUID, lock bool) (Intake, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return Intake{}, err
	}
	var r db.AdmissionIntake
	if lock {
		r, err = qs.GetIntakeForUpdate(ctx, db.GetIntakeForUpdateParams{TenantID: tid, ID: id})
	} else {
		r, err = qs.GetIntake(ctx, db.GetIntakeParams{TenantID: tid, ID: id})
	}
	if err != nil {
		return Intake{}, notFound(err, ErrIntakeNotFound)
	}
	ps, err := qs.IntakeProgrammes(ctx, db.IntakeProgrammesParams{TenantID: tid, IntakeID: id})
	if err != nil {
		return Intake{}, err
	}
	return intakeFrom(r, ps)
}

func (s PGStore) ListIntakes(ctx context.Context, status *IntakeStatus) ([]Intake, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListIntakesParams{TenantID: tid}
	if status != nil {
		st := string(*status)
		p.Status = &st
	}
	rows, err := qs.ListIntakes(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Intake, 0, len(rows))
	for _, r := range rows {
		ps, err := qs.IntakeProgrammes(ctx, db.IntakeProgrammesParams{TenantID: tid, IntakeID: r.ID})
		if err != nil {
			return nil, err
		}
		in, err := intakeFrom(r, ps)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, nil
}

func (PGStore) UpdateIntake(ctx context.Context, in Intake) error {
	qs, tid, err := q(ctx)
	if err != nil {
		return err
	}
	docs, err := json.Marshal(in.Documents)
	if err != nil {
		return err
	}
	n, err := qs.UpdateIntake(ctx, db.UpdateIntakeParams{TenantID: tid, ID: in.ID, Code: in.Code, NameEn: in.NameEN, NameFr: in.NameFR,
		AcademicYearID: in.AcademicYearID, OpensOn: in.OpensOn, ClosesOn: in.ClosesOn, ListDueOn: in.ListDueOn, LettersBy: in.LettersBy,
		AcceptBy: in.AcceptBy, WaitlistHours: int32(in.WaitlistHours), MaxChoices: int32(in.MaxChoices), FormFee: int64(in.FormFee),
		AcceptanceFee: int64(in.AcceptanceFee), Documents: docs, Status: string(in.Status), Version: int32(in.Version), UpdatedAt: in.UpdatedAt})
	if database.IsUniqueViolation(err) {
		return ErrCodeTaken
	}
	if err := stale(n, err); err != nil {
		return err
	}
	if in.Status != IntakeDraft {
		return nil // programmes only change in draft
	}
	if err := qs.DeleteIntakeProgrammes(ctx, db.DeleteIntakeProgrammesParams{TenantID: tid, IntakeID: in.ID}); err != nil {
		return err
	}
	return insertProgrammes(ctx, qs, tid, in)
}

func (PGStore) DeleteIntake(ctx context.Context, in Intake) error {
	qs, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return stale(qs.DeleteIntake(ctx, db.DeleteIntakeParams{TenantID: tid, ID: in.ID, Version: int32(in.Version)}))
}

func (PGStore) IntakesDue(ctx context.Context, today time.Time) ([]uuid.UUID, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	return qs.IntakesDue(ctx, db.IntakesDueParams{TenantID: tid, ClosesOn: today})
}

// ---------- applicants ----------

func (PGStore) ApplicantEmailTaken(ctx context.Context, email string) (bool, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return false, err
	}
	return qs.ApplicantEmailTaken(ctx, db.ApplicantEmailTakenParams{TenantID: tid, Email: email})
}

func (PGStore) InsertApplicant(ctx context.Context, ap Applicant, subject string, inviteExpires time.Time) error {
	qs, tid, err := q(ctx)
	if err != nil {
		return err
	}
	now := ap.CreatedAt
	if err := qs.InsertPerson(ctx, db.InsertPersonParams{ID: ap.PersonID, TenantID: tid, FamilyName: ap.FamilyName, GivenNames: ap.GivenNames,
		DateOfBirth: ap.DateOfBirth}); err != nil {
		return err
	}
	locale := ap.Locale
	if err := qs.InsertApplicantUser(ctx, db.InsertApplicantUserParams{ID: ap.UserID, TenantID: tid, PersonID: ap.PersonID, OidcSubject: subject,
		Locale: &locale, InvitedAt: &now, InviteExpiresAt: &inviteExpires}); err != nil {
		return err
	}
	if err := qs.GrantApplicantRole(ctx, db.GrantApplicantRoleParams{ID: ids.New(), TenantID: tid, UserID: ap.UserID, ValidFrom: now}); err != nil {
		return err
	}
	err = qs.InsertApplicant(ctx, db.InsertApplicantParams{TenantID: tid, PersonID: ap.PersonID, UserID: ap.UserID, Email: ap.Email,
		Phone: ap.Phone, Locale: ap.Locale, CreatedAt: now})
	if database.IsUniqueViolation(err) {
		return ErrEmailTaken
	}
	return err
}

func (PGStore) GetApplicant(ctx context.Context, person uuid.UUID) (Applicant, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return Applicant{}, err
	}
	r, err := qs.GetApplicant(ctx, db.GetApplicantParams{TenantID: tid, PersonID: person})
	if err != nil {
		return Applicant{}, notFound(err, ErrNotApplicant)
	}
	return Applicant{PersonID: r.PersonID, UserID: r.UserID, Email: r.Email, Phone: r.Phone, Locale: r.Locale, FamilyName: r.FamilyName,
		GivenNames: r.GivenNames, DateOfBirth: r.DateOfBirth, Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}, nil
}

func (PGStore) UpdateApplicant(ctx context.Context, ap Applicant) error {
	qs, tid, err := q(ctx)
	if err != nil {
		return err
	}
	n, err := qs.UpdateApplicant(ctx, db.UpdateApplicantParams{TenantID: tid, PersonID: ap.PersonID, Email: ap.Email, Phone: ap.Phone,
		Version: int32(ap.Version), UpdatedAt: ap.UpdatedAt})
	if database.IsUniqueViolation(err) {
		return ErrEmailTaken
	}
	return stale(n, err)
}

func (PGStore) PersonOfUser(ctx context.Context, user uuid.UUID) (uuid.UUID, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return qs.PersonOfUser(ctx, db.PersonOfUserParams{TenantID: tid, ID: user})
}

// ---------- applications ----------

func numeric(f *float64) pgtype.Numeric {
	var n pgtype.Numeric
	if f != nil {
		_ = n.Scan(strconv.FormatFloat(*f, 'f', 2, 64))
	}
	return n
}

func fromNumeric(n pgtype.Numeric) *float64 {
	if !n.Valid {
		return nil
	}
	f, err := n.Float64Value()
	if err != nil || !f.Valid {
		return nil
	}
	v := f.Float64
	return &v
}

func applicationFrom(r db.Application) (Application, error) {
	a := Application{ID: r.ID, IntakeID: r.IntakeID, Number: r.Number, PersonID: r.PersonID, UserID: r.UserID, Status: Status(r.Status),
		Personal: Personal{FamilyName: r.FamilyName, GivenNames: r.GivenNames, DateOfBirth: r.DateOfBirth, PlaceOfBirth: r.PlaceOfBirth,
			Sex: r.Sex, Nationality: r.Nationality, Email: r.Email, Phone: r.Phone},
		Choices: []uuid.UUID{}, Documents: []Document{}, Score: fromNumeric(r.Score), ScoreNote: r.ScoreNote, Flagged: r.Flagged,
		FlagReason: r.FlagReason, FeeRef: r.FeeRef, FeePaidOn: r.FeePaidOn, FeeRecorder: r.FeeRecordedBy,
		DecisionProgrammeID: r.DecisionProgrammeID, DecisionReason: r.DecisionReason, DecidedBy: r.DecidedBy, DecidedAt: r.DecidedAt,
		InfoDeadline: r.InfoDeadline, LetterSentAt: r.LetterSentAt, SubmittedAt: r.SubmittedAt, WithdrawnAt: r.WithdrawnAt,
		Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	if r.Route != nil {
		rt := Route(*r.Route)
		a.Route = &rt
	}
	if len(r.Exam) > 0 {
		var e ExamResults
		if err := json.Unmarshal(r.Exam, &e); err != nil {
			return Application{}, err
		}
		a.Exam = &e
	}
	return a, nil
}

// withParts loads the choices and documents of rows, in one query each.
func withParts(ctx context.Context, qs *db.Queries, tid uuid.UUID, rows []db.Application) ([]Application, error) {
	out := make([]Application, 0, len(rows))
	idx := make(map[uuid.UUID]int, len(rows))
	appIDs := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		a, err := applicationFrom(r)
		if err != nil {
			return nil, err
		}
		idx[a.ID] = len(out)
		out = append(out, a)
		appIDs = append(appIDs, a.ID)
	}
	if len(rows) == 0 {
		return out, nil
	}
	choices, err := qs.ChoicesOf(ctx, db.ChoicesOfParams{TenantID: tid, Ids: appIDs})
	if err != nil {
		return nil, err
	}
	for _, c := range choices {
		a := &out[idx[c.ApplicationID]]
		a.Choices = append(a.Choices, c.ProgrammeID)
	}
	docs, err := qs.DocumentsOf(ctx, db.DocumentsOfParams{TenantID: tid, Ids: appIDs})
	if err != nil {
		return nil, err
	}
	for _, d := range docs {
		a := &out[idx[d.ApplicationID]]
		a.Documents = append(a.Documents, Document{Key: d.Key, FileID: d.FileID, Status: DocStatus(d.Status), Reason: d.Reason,
			Deadline: d.Deadline, ReviewedBy: d.ReviewedBy, ReviewedAt: d.ReviewedAt, UploadedAt: d.UploadedAt})
	}
	return out, nil
}

func (PGStore) NextNumber(ctx context.Context, year int) (int64, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return 0, err
	}
	n, err := qs.NextApplicationNumber(ctx, db.NextApplicationNumberParams{TenantID: tid, Year: int32(year)})
	return int64(n), err
}

func (PGStore) InsertApplication(ctx context.Context, a Application) error {
	qs, tid, err := q(ctx)
	if err != nil {
		return err
	}
	err = qs.InsertApplication(ctx, db.InsertApplicationParams{ID: a.ID, TenantID: tid, IntakeID: a.IntakeID, Number: a.Number, PersonID: a.PersonID,
		UserID: a.UserID, Status: string(a.Status), FamilyName: a.FamilyName, GivenNames: a.GivenNames, DateOfBirth: a.DateOfBirth,
		Email: a.Email, Phone: a.Phone, Version: int32(a.Version), CreatedAt: a.CreatedAt})
	if database.IsUniqueViolation(err) && strings.Contains(constraint(err), "person") {
		return ErrAlreadyApplied
	}
	return err
}

func (PGStore) GetApplication(ctx context.Context, id uuid.UUID, lock bool) (Application, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return Application{}, err
	}
	var r db.Application
	if lock {
		r, err = qs.GetApplicationForUpdate(ctx, db.GetApplicationForUpdateParams{TenantID: tid, ID: id})
	} else {
		r, err = qs.GetApplication(ctx, db.GetApplicationParams{TenantID: tid, ID: id})
	}
	if err != nil {
		return Application{}, notFound(err, ErrApplicationNotFound)
	}
	out, err := withParts(ctx, qs, tid, []db.Application{r})
	if err != nil {
		return Application{}, err
	}
	return out[0], nil
}

func (PGStore) UpdateApplication(ctx context.Context, a Application) error {
	qs, tid, err := q(ctx)
	if err != nil {
		return err
	}
	var exam []byte
	if a.Exam != nil {
		if exam, err = json.Marshal(a.Exam); err != nil {
			return err
		}
	}
	var route *string
	if a.Route != nil {
		r := string(*a.Route)
		route = &r
	}
	n, err := qs.UpdateApplication(ctx, db.UpdateApplicationParams{TenantID: tid, ID: a.ID, Status: string(a.Status), FamilyName: a.FamilyName,
		GivenNames: a.GivenNames, DateOfBirth: a.DateOfBirth, PlaceOfBirth: a.PlaceOfBirth, Sex: a.Sex, Nationality: a.Nationality,
		Email: a.Email, Phone: a.Phone, Exam: exam, Route: route, Score: numeric(a.Score), ScoreNote: a.ScoreNote, Flagged: a.Flagged,
		FlagReason: a.FlagReason, FeeRef: a.FeeRef, FeePaidOn: a.FeePaidOn, FeeRecordedBy: a.FeeRecorder, DecisionProgrammeID: a.DecisionProgrammeID,
		DecisionReason: a.DecisionReason, DecidedBy: a.DecidedBy, DecidedAt: a.DecidedAt, InfoDeadline: a.InfoDeadline,
		LetterSentAt: a.LetterSentAt, SubmittedAt: a.SubmittedAt, WithdrawnAt: a.WithdrawnAt, Version: int32(a.Version), UpdatedAt: a.UpdatedAt})
	if err := stale(n, err); err != nil {
		return err
	}
	// Choices and documents are small: written again in full.
	if err := qs.DeleteChoices(ctx, db.DeleteChoicesParams{TenantID: tid, ApplicationID: a.ID}); err != nil {
		return err
	}
	for n, p := range a.Choices {
		if err := qs.InsertChoice(ctx, db.InsertChoiceParams{TenantID: tid, ApplicationID: a.ID, Rank: int32(n + 1), ProgrammeID: p}); err != nil {
			return err
		}
	}
	current, err := qs.DocumentsOf(ctx, db.DocumentsOfParams{TenantID: tid, Ids: []uuid.UUID{a.ID}})
	if err != nil {
		return err
	}
	for _, d := range current {
		if _, ok := a.Document(d.Key); !ok {
			if err := qs.DeleteDocument(ctx, db.DeleteDocumentParams{TenantID: tid, ApplicationID: a.ID, Key: d.Key}); err != nil {
				return err
			}
		}
	}
	for _, d := range a.Documents {
		if err := qs.UpsertDocument(ctx, db.UpsertDocumentParams{TenantID: tid, ApplicationID: a.ID, Key: d.Key, FileID: d.FileID,
			Status: string(d.Status), Reason: d.Reason, Deadline: d.Deadline, ReviewedBy: d.ReviewedBy, ReviewedAt: d.ReviewedAt,
			UploadedAt: d.UploadedAt}); err != nil {
			return err
		}
	}
	return nil
}

func (PGStore) ApplicationsOf(ctx context.Context, person uuid.UUID) ([]Application, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := qs.ApplicationsOfPerson(ctx, db.ApplicationsOfPersonParams{TenantID: tid, PersonID: person})
	if err != nil {
		return nil, err
	}
	return withParts(ctx, qs, tid, rows)
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.TrimSpace(s))
}

func (PGStore) Queue(ctx context.Context, f QueueFilter, limit int) ([]Application, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	p := db.QueueParams{TenantID: tid, IntakeID: f.IntakeID, Programmes: f.Programmes, ProgrammeID: f.ProgrammeID, MinScore: numeric(f.MinScore),
		FeePaid: f.FeePaid, Flagged: f.Flagged, Q: optStr(likeEscape(f.Query)), After: optStr(f.After), RowLimit: int32(limit),
		RowOffset: int32(max(f.Offset, 0))}
	if len(f.Statuses) > 0 {
		for _, s := range f.Statuses {
			p.Statuses = append(p.Statuses, string(s))
		}
	}
	if f.Route != nil {
		r := string(*f.Route)
		p.Route = &r
	}
	rows, err := qs.Queue(ctx, p)
	if err != nil {
		return nil, err
	}
	return withParts(ctx, qs, tid, rows)
}

func (PGStore) IntakeApplications(ctx context.Context, intake uuid.UUID) ([]Application, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := qs.IntakeApplications(ctx, db.IntakeApplicationsParams{TenantID: tid, IntakeID: intake})
	if err != nil {
		return nil, err
	}
	return withParts(ctx, qs, tid, rows)
}

func (PGStore) ApplicationsByNumber(ctx context.Context, intake uuid.UUID, numbers []string) ([]Application, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := qs.ApplicationsByNumber(ctx, db.ApplicationsByNumberParams{TenantID: tid, IntakeID: intake, Numbers: numbers})
	if err != nil {
		return nil, err
	}
	return withParts(ctx, qs, tid, rows)
}

func (PGStore) NeedsInfoDue(ctx context.Context, now time.Time) ([]uuid.UUID, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	return qs.NeedsInfoExpired(ctx, db.NeedsInfoExpiredParams{TenantID: tid, InfoDeadline: &now})
}

// ---------- lists ----------

func listFrom(r db.AdmissionList) AdmissionList {
	return AdmissionList{ID: r.ID, IntakeID: r.IntakeID, FacultyID: r.FacultyID, Round: int(r.Round), Status: ListStatus(r.Status),
		SentBy: r.SentBy, SentAt: r.SentAt, DecidedBy: r.DecidedBy, DecidedAt: r.DecidedAt, Comment: r.Comment,
		LettersSentAt: r.LettersSentAt, Version: int(r.Version)}
}

func (PGStore) GetList(ctx context.Context, intake, faculty uuid.UUID, lock bool) (AdmissionList, bool, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return AdmissionList{}, false, err
	}
	var r db.AdmissionList
	if lock {
		r, err = qs.GetListByFacultyForUpdate(ctx, db.GetListByFacultyForUpdateParams{TenantID: tid, IntakeID: intake, FacultyID: faculty})
	} else {
		r, err = qs.GetListByFaculty(ctx, db.GetListByFacultyParams{TenantID: tid, IntakeID: intake, FacultyID: faculty})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return AdmissionList{}, false, nil
	}
	if err != nil {
		return AdmissionList{}, false, err
	}
	return listFrom(r), true, nil
}

func (PGStore) Lists(ctx context.Context, intake uuid.UUID) ([]AdmissionList, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := qs.ListsOfIntake(ctx, db.ListsOfIntakeParams{TenantID: tid, IntakeID: intake})
	if err != nil {
		return nil, err
	}
	out := make([]AdmissionList, 0, len(rows))
	for _, r := range rows {
		out = append(out, listFrom(r))
	}
	return out, nil
}

func (PGStore) InsertList(ctx context.Context, l AdmissionList) error {
	qs, tid, err := q(ctx)
	if err != nil {
		return err
	}
	err = qs.InsertList(ctx, db.InsertListParams{ID: l.ID, TenantID: tid, IntakeID: l.IntakeID, FacultyID: l.FacultyID, Round: int32(l.Round),
		Status: string(l.Status), SentBy: l.SentBy, SentAt: l.SentAt, Version: int32(l.Version)})
	if database.IsUniqueViolation(err) {
		return ErrStale // sent twice at once: the caller reads again
	}
	return err
}

func (PGStore) UpdateList(ctx context.Context, l AdmissionList) error {
	qs, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return stale(qs.UpdateList(ctx, db.UpdateListParams{TenantID: tid, ID: l.ID, Round: int32(l.Round), Status: string(l.Status), SentBy: l.SentBy,
		SentAt: l.SentAt, DecidedBy: l.DecidedBy, DecidedAt: l.DecidedAt, Comment: l.Comment, LettersSentAt: l.LettersSentAt, Version: int32(l.Version)}))
}

// ---------- offers ----------

func offerFrom(r db.AdmissionOffer) Offer {
	return Offer{ID: r.ID, ApplicationID: r.ApplicationID, ProgrammeID: r.ProgrammeID, Kind: OfferKind(r.Kind), Status: OfferStatus(r.Status),
		Deadline: r.Deadline, RespondedAt: r.RespondedAt, FeeRef: r.FeeRef, PaidOn: r.PaidOn, RecordedBy: r.RecordedBy, Version: int(r.Version),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func offersFrom(rows []db.AdmissionOffer, err error) ([]Offer, error) {
	if err != nil {
		return nil, err
	}
	out := make([]Offer, 0, len(rows))
	for _, r := range rows {
		out = append(out, offerFrom(r))
	}
	return out, nil
}

func (PGStore) InsertOffer(ctx context.Context, o Offer) error {
	qs, tid, err := q(ctx)
	if err != nil {
		return err
	}
	err = qs.InsertOffer(ctx, db.InsertOfferParams{ID: o.ID, TenantID: tid, ApplicationID: o.ApplicationID, ProgrammeID: o.ProgrammeID,
		Kind: string(o.Kind), Status: string(o.Status), Deadline: o.Deadline, Version: int32(o.Version), CreatedAt: o.CreatedAt})
	if database.IsUniqueViolation(err) {
		return ErrNoPlaces
	}
	return err
}

func (PGStore) GetOffer(ctx context.Context, id uuid.UUID, lock bool) (Offer, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return Offer{}, err
	}
	var r db.AdmissionOffer
	if lock {
		r, err = qs.GetOfferForUpdate(ctx, db.GetOfferForUpdateParams{TenantID: tid, ID: id})
	} else {
		r, err = qs.GetOffer(ctx, db.GetOfferParams{TenantID: tid, ID: id})
	}
	if err != nil {
		return Offer{}, notFound(err, ErrOfferNotFound)
	}
	return offerFrom(r), nil
}

func (PGStore) UpdateOffer(ctx context.Context, o Offer) error {
	qs, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return stale(qs.UpdateOffer(ctx, db.UpdateOfferParams{TenantID: tid, ID: o.ID, Status: string(o.Status), RespondedAt: o.RespondedAt,
		FeeRef: o.FeeRef, PaidOn: o.PaidOn, RecordedBy: o.RecordedBy, Version: int32(o.Version), UpdatedAt: o.UpdatedAt}))
}

func (PGStore) OffersOf(ctx context.Context, applications []uuid.UUID) ([]Offer, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	return offersFrom(qs.OffersOfApplications(ctx, db.OffersOfApplicationsParams{TenantID: tid, Ids: applications}))
}

func (PGStore) OffersOfIntake(ctx context.Context, intake uuid.UUID) ([]Offer, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	return offersFrom(qs.OffersOfIntake(ctx, db.OffersOfIntakeParams{TenantID: tid, IntakeID: intake}))
}

func (PGStore) OffersDue(ctx context.Context, now time.Time) ([]uuid.UUID, error) {
	qs, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	return qs.OffersDue(ctx, db.OffersDueParams{TenantID: tid, Deadline: now})
}

func (PGStore) LockProgramme(ctx context.Context, intake, programme uuid.UUID) error {
	qs, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return qs.LockIntakeProgramme(ctx, db.LockIntakeProgrammeParams{TenantID: tid, IntakeID: intake, ProgrammeID: programme})
}
