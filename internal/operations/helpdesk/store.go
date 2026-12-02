package helpdesk

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/operations/helpdesk/db"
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

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func stale(n int64, err error) error {
	if database.IsUniqueViolation(err) {
		return ErrGateTaken
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

// ---------- categories ----------

func (PGStore) InsertCategory(ctx context.Context, c Category) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	err = dbq.InsertCategory(ctx, db.InsertCategoryParams{ID: c.ID, TenantID: tid, NameEn: c.NameEN, NameFr: c.NameFR, Office: string(c.Office),
		HandlerRole: c.HandlerRole, HeadRole: c.HeadRole, Scope: string(c.Scope), TargetDays: int32(c.TargetDays), ReopenDays: int32(c.ReopenDays),
		Gate: c.Gate, Position: int32(c.Position), Active: c.Active, Version: int32(c.Version), CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt})
	if database.IsUniqueViolation(err) {
		return ErrGateTaken
	}
	return err
}

func fromCategory(r db.HelpdeskCategory) Category {
	return Category{ID: r.ID, NameEN: r.NameEn, NameFR: r.NameFr, Office: Office(r.Office), HandlerRole: r.HandlerRole, HeadRole: r.HeadRole,
		Scope: Scope(r.Scope), TargetDays: int(r.TargetDays), ReopenDays: int(r.ReopenDays), Gate: r.Gate, Position: int(r.Position),
		Active: r.Active, Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func (PGStore) GetCategory(ctx context.Context, id uuid.UUID) (Category, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Category{}, err
	}
	r, err := dbq.GetCategory(ctx, db.GetCategoryParams{TenantID: tid, ID: id})
	if err != nil {
		return Category{}, notFound(err)
	}
	return fromCategory(r), nil
}

func (PGStore) GetCategoryForUpdate(ctx context.Context, id uuid.UUID) (Category, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Category{}, err
	}
	r, err := dbq.GetCategoryForUpdate(ctx, db.GetCategoryForUpdateParams{TenantID: tid, ID: id})
	if err != nil {
		return Category{}, notFound(err)
	}
	return fromCategory(r), nil
}

func (PGStore) ListCategories(ctx context.Context, activeOnly bool) ([]Category, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.ListCategories(ctx, db.ListCategoriesParams{TenantID: tid, ActiveOnly: activeOnly})
	if err != nil {
		return nil, err
	}
	out := make([]Category, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromCategory(r))
	}
	return out, nil
}

func (PGStore) UpdateCategory(ctx context.Context, c Category) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return stale(dbq.UpdateCategory(ctx, db.UpdateCategoryParams{TenantID: tid, ID: c.ID, NameEn: c.NameEN, NameFr: c.NameFR,
		Office: string(c.Office), HandlerRole: c.HandlerRole, HeadRole: c.HeadRole, Scope: string(c.Scope), TargetDays: int32(c.TargetDays),
		ReopenDays: int32(c.ReopenDays), Gate: c.Gate, Position: int32(c.Position), Active: c.Active, UpdatedAt: c.UpdatedAt,
		Version: int32(c.Version - 1)}))
}

// ---------- requests ----------

func (PGStore) InsertRequest(ctx context.Context, r Request) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	c, err := json.Marshal(nonNil(r.Context))
	if err != nil {
		return err
	}
	return dbq.InsertRequest(ctx, db.InsertRequestParams{ID: r.ID, TenantID: tid, Reference: r.Reference, StudentID: r.StudentID,
		CategoryID: r.CategoryID, Subject: r.Subject, FacultyID: r.FacultyID, DepartmentID: r.DepartmentID, Status: string(r.Status),
		OwnerID: r.OwnerID, Context: c, RaisedBy: r.RaisedBy, RaisedAt: r.RaisedAt, TargetAt: r.TargetAt, PausedAt: r.PausedAt,
		FirstReplyAt: r.FirstReplyAt, ResolvedAt: r.ResolvedAt, ClosedAt: r.ClosedAt, Version: int32(r.Version)})
}

func nonNil(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

func fromRequest(r db.HelpdeskRequest) (Request, error) {
	out := Request{ID: r.ID, StudentID: r.StudentID, CategoryID: r.CategoryID, Reference: r.Reference, Subject: r.Subject,
		FacultyID: r.FacultyID, DepartmentID: r.DepartmentID, Status: Status(r.Status), OwnerID: r.OwnerID, RaisedBy: r.RaisedBy,
		RaisedAt: r.RaisedAt, TargetAt: r.TargetAt, PausedAt: r.PausedAt, FirstReplyAt: r.FirstReplyAt, ResolvedAt: r.ResolvedAt,
		ClosedAt: r.ClosedAt, Version: int(r.Version)}
	return out, json.Unmarshal(r.Context, &out.Context)
}

func (PGStore) GetRequest(ctx context.Context, id uuid.UUID) (Request, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Request{}, err
	}
	r, err := dbq.GetRequest(ctx, db.GetRequestParams{TenantID: tid, ID: id})
	if err != nil {
		return Request{}, notFound(err)
	}
	return fromRequest(r)
}

func (PGStore) GetRequestForUpdate(ctx context.Context, id uuid.UUID) (Request, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Request{}, err
	}
	r, err := dbq.GetRequestForUpdate(ctx, db.GetRequestForUpdateParams{TenantID: tid, ID: id})
	if err != nil {
		return Request{}, notFound(err)
	}
	return fromRequest(r)
}

func (PGStore) ListRequests(ctx context.Context, f RequestFilter, limit int) ([]Request, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	statuses := []string{}
	for _, s := range f.Status {
		statuses = append(statuses, string(s))
	}
	rows, err := dbq.ListRequests(ctx, db.ListRequestsParams{TenantID: tid, Limit: int32(limit), Statuses: statuses, Categories: f.Categories,
		StudentID: f.Student})
	if err != nil {
		return nil, err
	}
	out := make([]Request, 0, len(rows))
	for _, r := range rows {
		x, err := fromRequest(r)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}

func (PGStore) LockStudentRequests(ctx context.Context, student uuid.UUID) error {
	dbq, _, err := q(ctx)
	if err != nil {
		return err
	}
	return dbq.LockStudentRequests(ctx, student)
}

func (PGStore) ListQueue(ctx context.Context, f QueueFilter, limit int) ([]Request, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	statuses := []string{}
	for _, s := range f.Status {
		statuses = append(statuses, string(s))
	}
	rows, err := dbq.ListQueue(ctx, db.ListQueueParams{TenantID: tid, Limit: int32(limit), Statuses: statuses, Scoped: f.Scoped,
		Whole: orEmpty(f.Whole), AtFaculty: orEmpty(f.AtFaculty), AtDepartment: orEmpty(f.AtDepartment), OwnerID: f.Owner,
		LateAt: f.LateAt, Newest: f.Newest})
	if err != nil {
		return nil, err
	}
	out := make([]Request, 0, len(rows))
	for _, r := range rows {
		x, err := fromRequest(r)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}

func orEmpty[T any](xs []T) []T {
	if xs == nil {
		return []T{}
	}
	return xs
}

func (PGStore) UpdateRequest(ctx context.Context, r Request) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	n, err := dbq.UpdateRequest(ctx, db.UpdateRequestParams{TenantID: tid, ID: r.ID, CategoryID: r.CategoryID, Status: string(r.Status),
		OwnerID: r.OwnerID, TargetAt: r.TargetAt, PausedAt: r.PausedAt, FirstReplyAt: r.FirstReplyAt, ResolvedAt: r.ResolvedAt,
		ClosedAt: r.ClosedAt, Version: int32(r.Version - 1)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

// ---------- thread ----------

func (PGStore) InsertMessage(ctx context.Context, m Message) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return dbq.InsertMessage(ctx, db.InsertMessageParams{ID: m.ID, TenantID: tid, RequestID: m.RequestID, Kind: string(m.Kind),
		AuthorID: m.AuthorID, FromStaff: m.FromStaff, Body: m.Body, Event: m.Event, At: m.At})
}

func (PGStore) Messages(ctx context.Context, request uuid.UUID) ([]Message, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.Messages(ctx, db.MessagesParams{TenantID: tid, RequestID: request})
	if err != nil {
		return nil, err
	}
	out := make([]Message, 0, len(rows))
	for _, r := range rows {
		out = append(out, Message{ID: r.ID, RequestID: r.RequestID, Kind: MessageKind(r.Kind), AuthorID: r.AuthorID, FromStaff: r.FromStaff,
			Body: r.Body, Event: r.Event, At: r.At})
	}
	return out, nil
}

func (PGStore) NextNumber(ctx context.Context, year int) (int, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return 0, err
	}
	n, err := dbq.NextRequestNumber(ctx, db.NextRequestNumberParams{TenantID: tid, Year: int32(year)})
	return int(n), err
}
