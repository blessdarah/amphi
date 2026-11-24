package marks

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/assessment/marks/db"
	"unisys/internal/database"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) Insert(ctx context.Context, s Sheet) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	err = db.New(database.Conn(ctx)).InsertSheet(ctx, db.InsertSheetParams{ID: s.ID, TenantID: tid, OfferingID: s.OfferingID,
		SemesterID: s.SemesterID, CourseID: s.CourseID, DepartmentID: s.DepartmentID, FacultyID: s.FacultyID, CourseCode: s.CourseCode,
		GroupCode: s.Group, CaWeight: int32(s.CAWeight), ExamWeight: int32(s.ExamWeight), Status: string(s.Status),
		Version: int32(s.Version), CreatedAt: s.CreatedAt})
	if database.IsUniqueViolation(err) {
		return ErrStaleVersion // opened at the same moment by another lecturer: read it again
	}
	return err
}

func (st PGStore) Get(ctx context.Context, id uuid.UUID) (Sheet, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Sheet{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetSheet(ctx, db.GetSheetParams{TenantID: tid, ID: id})
	return st.full(ctx, tid, r, err)
}

func (st PGStore) GetForUpdate(ctx context.Context, id uuid.UUID) (Sheet, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Sheet{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetSheetForUpdate(ctx, db.GetSheetForUpdateParams{TenantID: tid, ID: id})
	return st.full(ctx, tid, r, err)
}

func (st PGStore) ByOffering(ctx context.Context, offering uuid.UUID) (Sheet, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Sheet{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetSheetByOffering(ctx, db.GetSheetByOfferingParams{TenantID: tid, OfferingID: offering})
	return st.full(ctx, tid, r, err)
}

// full loads a sheet's items, cells, entrants and decisions.
func (PGStore) full(ctx context.Context, tid uuid.UUID, r db.MarksSheet, err error) (Sheet, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Sheet{}, ErrNotFound
	}
	if err != nil {
		return Sheet{}, err
	}
	s := fromRow(r)
	q := db.New(database.Conn(ctx))
	items, err := q.ListItems(ctx, db.ListItemsParams{TenantID: tid, SheetID: s.ID})
	if err != nil {
		return Sheet{}, err
	}
	for _, it := range items {
		s.Items = append(s.Items, Item{Code: it.Code, Name: it.Name, Max: Tenths(it.MaxTenths), Position: int(it.Position)})
	}
	cells, err := q.ListCells(ctx, db.ListCellsParams{TenantID: tid, SheetID: s.ID})
	if err != nil {
		return Sheet{}, err
	}
	for _, c := range cells {
		cell := Cell{StudentID: c.StudentID, Item: c.Item, EnteredBy: c.EnteredBy, EnteredAt: c.EnteredAt}
		if c.Tenths != nil {
			t := Tenths(*c.Tenths)
			cell.Score = &t
		}
		if c.Flag != nil {
			cell.Flag = Flag(*c.Flag)
		}
		s.Cells = append(s.Cells, cell)
	}
	if s.Entrants, err = q.ListEntrants(ctx, db.ListEntrantsParams{TenantID: tid, SheetID: s.ID}); err != nil {
		return Sheet{}, err
	}
	ds, err := q.ListDecisions(ctx, db.ListDecisionsParams{TenantID: tid, SheetID: s.ID})
	if err != nil {
		return Sheet{}, err
	}
	for _, d := range ds {
		s.Decisions = append(s.Decisions, Decision{ID: d.ID, Stage: Stage(d.Stage), Outcome: Outcome(d.Outcome), By: d.DecidedBy,
			At: d.DecidedAt, Comment: d.Comment})
	}
	return s, nil
}

func fromRow(r db.MarksSheet) Sheet {
	return Sheet{ID: r.ID, OfferingID: r.OfferingID, SemesterID: r.SemesterID, CourseID: r.CourseID, DepartmentID: r.DepartmentID,
		FacultyID: r.FacultyID, CourseCode: r.CourseCode, Group: r.GroupCode, CAWeight: int(r.CaWeight), ExamWeight: int(r.ExamWeight),
		Status: Status(r.Status), ReturnComment: r.ReturnComment, SubmittedBy: r.SubmittedBy, SubmittedAt: r.SubmittedAt,
		ApprovedAt: r.ApprovedAt, Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func (PGStore) List(ctx context.Context, semester uuid.UUID, status *Status) ([]Sheet, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListSheetsParams{TenantID: tid, SemesterID: semester}
	if status != nil {
		s := string(*status)
		p.Status = &s
	}
	rows, err := db.New(database.Conn(ctx)).ListSheets(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Sheet, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}

func (PGStore) InStatus(ctx context.Context, status Status, limit int) ([]Sheet, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	q := db.New(database.Conn(ctx))
	rows, err := q.ListSheetsInStatus(ctx, db.ListSheetsInStatusParams{TenantID: tid, Status: string(status), Limit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Sheet, 0, len(rows))
	for _, r := range rows {
		s := fromRow(r)
		if s.Entrants, err = q.ListEntrants(ctx, db.ListEntrantsParams{TenantID: tid, SheetID: s.ID}); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func (PGStore) Update(ctx context.Context, s Sheet) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	n, err := db.New(database.Conn(ctx)).UpdateSheet(ctx, db.UpdateSheetParams{TenantID: tid, ID: s.ID, Status: string(s.Status),
		ReturnComment: s.ReturnComment, SubmittedBy: s.SubmittedBy, SubmittedAt: s.SubmittedAt, ApprovedAt: s.ApprovedAt,
		Version: int32(s.Version), UpdatedAt: s.UpdatedAt})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

func (PGStore) SetItems(ctx context.Context, s Sheet) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	q := db.New(database.Conn(ctx))
	if err := q.DeleteItems(ctx, db.DeleteItemsParams{TenantID: tid, SheetID: s.ID}); err != nil {
		return err
	}
	codes := make([]string, 0, len(s.Items))
	for _, it := range s.Items {
		codes = append(codes, it.Code)
		if err := q.InsertItem(ctx, db.InsertItemParams{TenantID: tid, SheetID: s.ID, Code: it.Code, Name: it.Name,
			MaxTenths: int32(it.Max), Position: int32(it.Position)}); err != nil {
			return err
		}
	}
	return q.DeleteCellsNotIn(ctx, db.DeleteCellsNotInParams{TenantID: tid, SheetID: s.ID, Items: codes})
}

func (PGStore) SetCells(ctx context.Context, sheet uuid.UUID, put []Cell, clear []Entry) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	q := db.New(database.Conn(ctx))
	for _, c := range put {
		p := db.UpsertCellParams{TenantID: tid, SheetID: sheet, StudentID: c.StudentID, Item: c.Item, EnteredBy: c.EnteredBy, EnteredAt: c.EnteredAt}
		if c.Score != nil {
			t := int32(*c.Score)
			p.Tenths = &t
		}
		if c.Flag != "" {
			f := string(c.Flag)
			p.Flag = &f
		}
		if err := q.UpsertCell(ctx, p); err != nil {
			return err
		}
	}
	for _, e := range clear {
		if err := q.DeleteCell(ctx, db.DeleteCellParams{TenantID: tid, SheetID: sheet, StudentID: e.StudentID, Item: e.Item}); err != nil {
			return err
		}
	}
	return nil
}

func (PGStore) AddEntrant(ctx context.Context, sheet, user uuid.UUID) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).AddEntrant(ctx, db.AddEntrantParams{TenantID: tid, SheetID: sheet, UserID: user})
}

func (PGStore) AddDecision(ctx context.Context, sheet uuid.UUID, d Decision) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).InsertDecision(ctx, db.InsertDecisionParams{ID: d.ID, TenantID: tid, SheetID: sheet,
		Stage: string(d.Stage), Outcome: string(d.Outcome), DecidedBy: d.By, DecidedAt: d.At, Comment: d.Comment})
}
