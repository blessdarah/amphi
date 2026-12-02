package transcript

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/assessment/transcript/db"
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

func (PGStore) Insert(ctx context.Context, r Request) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return dbq.InsertRequest(ctx, db.InsertRequestParams{ID: r.ID, TenantID: tid, StudentID: r.StudentID, Kind: string(r.Kind),
		Copies: int32(r.Copies), Language: r.Language, Reference: r.Reference, Status: string(r.Status), Note: r.Note,
		RequestedBy: r.RequestedBy, RequestedAt: r.RequestedAt, Version: int32(r.Version)})
}

func (PGStore) Get(ctx context.Context, id uuid.UUID) (Request, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Request{}, err
	}
	return request(dbq.GetRequest(ctx, db.GetRequestParams{TenantID: tid, ID: id}))
}

func (PGStore) GetForUpdate(ctx context.Context, id uuid.UUID) (Request, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Request{}, err
	}
	return request(dbq.GetRequestForUpdate(ctx, db.GetRequestForUpdateParams{TenantID: tid, ID: id}))
}

func request(r db.DocumentRequest, err error) (Request, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Request{}, ErrNotFound
	}
	if err != nil {
		return Request{}, err
	}
	return fromRow(r), nil
}

func fromRow(r db.DocumentRequest) Request {
	return Request{ID: r.ID, StudentID: r.StudentID, Kind: Kind(r.Kind), Copies: int(r.Copies), Language: r.Language, Reference: r.Reference,
		Status: Status(r.Status), Note: r.Note, RequestedBy: r.RequestedBy, RequestedAt: r.RequestedAt, DecidedBy: r.DecidedBy,
		DecidedAt: r.DecidedAt, CancelReason: r.CancelReason, DocumentID: r.DocumentID, ReissueDue: r.ReissueDue, Version: int(r.Version)}
}

func (PGStore) List(ctx context.Context, f Filter, limit int) ([]Request, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListRequestsParams{TenantID: tid, Limit: int32(limit), StudentID: f.Student}
	if f.Status != nil {
		s := string(*f.Status)
		p.Status = &s
	}
	rows, err := dbq.ListRequests(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Request, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}

func (PGStore) Update(ctx context.Context, r Request) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	n, err := dbq.UpdateRequest(ctx, db.UpdateRequestParams{TenantID: tid, ID: r.ID, Status: string(r.Status), DecidedBy: r.DecidedBy,
		DecidedAt: r.DecidedAt, CancelReason: r.CancelReason, DocumentID: r.DocumentID, ReissueDue: r.ReissueDue, Version: int32(r.Version - 1)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

func (PGStore) NextReference(ctx context.Context, prefix string, year int) (int, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return 0, err
	}
	n, err := dbq.NextDocumentNumber(ctx, db.NextDocumentNumberParams{TenantID: tid, Prefix: prefix, Year: int32(year)})
	return int(n), err
}

func (PGStore) InsertDocument(ctx context.Context, d Document) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	content, err := json.Marshal(d.Content)
	if err != nil {
		return err
	}
	return dbq.InsertDocument(ctx, db.InsertDocumentParams{ID: d.ID, TenantID: tid, Kind: string(d.Kind), StudentID: d.StudentID,
		RequestID: d.RequestID, Code: d.Code, Status: string(d.Status), Content: content, IssuedBy: d.IssuedBy, IssuedAt: d.IssuedAt})
}

func (PGStore) GetDocument(ctx context.Context, id uuid.UUID) (Document, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Document{}, err
	}
	return document(dbq.GetDocument(ctx, db.GetDocumentParams{TenantID: tid, ID: id}))
}

func (PGStore) GetDocumentForUpdate(ctx context.Context, id uuid.UUID) (Document, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Document{}, err
	}
	return document(dbq.GetDocumentForUpdate(ctx, db.GetDocumentForUpdateParams{TenantID: tid, ID: id}))
}

func (PGStore) DocumentByCode(ctx context.Context, code string) (Document, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Document{}, err
	}
	return document(dbq.DocumentByCode(ctx, db.DocumentByCodeParams{TenantID: tid, Code: code}))
}

func document(r db.OfficialDocument, err error) (Document, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Document{}, ErrNotFound
	}
	if err != nil {
		return Document{}, err
	}
	return fromDocRow(r)
}

func fromDocRow(r db.OfficialDocument) (Document, error) {
	d := Document{ID: r.ID, StudentID: r.StudentID, RequestID: r.RequestID, Kind: Kind(r.Kind), Code: r.Code, Status: DocStatus(r.Status),
		IssuedBy: r.IssuedBy, IssuedAt: r.IssuedAt, RevokedAt: r.RevokedAt, RevokedBy: r.RevokedBy, RevokeReason: r.RevokeReason,
		ReplacedBy: r.ReplacedBy, SupersededAt: r.SupersededAt}
	return d, json.Unmarshal(r.Content, &d.Content)
}

func (PGStore) UpdateDocument(ctx context.Context, d Document) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return dbq.UpdateDocument(ctx, db.UpdateDocumentParams{TenantID: tid, ID: d.ID, Status: string(d.Status), RevokedAt: d.RevokedAt,
		RevokedBy: d.RevokedBy, RevokeReason: d.RevokeReason, ReplacedBy: d.ReplacedBy, SupersededAt: d.SupersededAt})
}

func (PGStore) DocumentsFor(ctx context.Context, request uuid.UUID) ([]Document, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.DocumentsForRequest(ctx, db.DocumentsForRequestParams{TenantID: tid, RequestID: request})
	if err != nil {
		return nil, err
	}
	out := make([]Document, 0, len(rows))
	for _, r := range rows {
		d, err := fromDocRow(r)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// ValidTranscripts is a student's transcripts still valid, locked (a grade change supersedes them).
func (PGStore) ValidTranscripts(ctx context.Context, student uuid.UUID) ([]Document, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.ValidTranscriptsFor(ctx, db.ValidTranscriptsForParams{TenantID: tid, StudentID: student})
	if err != nil {
		return nil, err
	}
	out := make([]Document, 0, len(rows))
	for _, r := range rows {
		d, err := fromDocRow(r)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// ReissuesDue is the issued requests due a free reissue, oldest first.
func (PGStore) ReissuesDue(ctx context.Context, limit int) ([]Request, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.ReissuesDue(ctx, db.ReissuesDueParams{TenantID: tid, Limit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Request, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}
