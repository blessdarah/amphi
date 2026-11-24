package files

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/foundation/files/db"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) Insert(ctx context.Context, f File) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).InsertFile(ctx, db.InsertFileParams{ID: f.ID, TenantID: tid, OwnerID: f.OwnerID, Purpose: f.Purpose,
		ObjectKey: f.ObjectKey, FileName: f.FileName, ContentType: f.ContentType, SizeBytes: f.Size, Status: string(f.Status), CreatedAt: f.CreatedAt})
}

func (PGStore) Get(ctx context.Context, id uuid.UUID) (File, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return File{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetFile(ctx, db.GetFileParams{TenantID: tid, ID: id})
	return one(r, err)
}

func (PGStore) GetForUpdate(ctx context.Context, id uuid.UUID) (File, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return File{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetFileForUpdate(ctx, db.GetFileForUpdateParams{TenantID: tid, ID: id})
	return one(r, err)
}

func (PGStore) Update(ctx context.Context, f File) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).UpdateFile(ctx, db.UpdateFileParams{TenantID: tid, ID: f.ID, SizeBytes: f.Size, Status: string(f.Status), UploadedAt: f.UploadedAt})
}

func one(r db.File, err error) (File, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return File{}, ErrNotFound
	}
	if err != nil {
		return File{}, err
	}
	return File{ID: r.ID, OwnerID: r.OwnerID, Purpose: r.Purpose, ObjectKey: r.ObjectKey, FileName: r.FileName, ContentType: r.ContentType,
		Size: r.SizeBytes, Status: Status(r.Status), CreatedAt: r.CreatedAt, UploadedAt: r.UploadedAt}, nil
}
