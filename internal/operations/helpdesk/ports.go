package helpdesk

import (
	"context"
	"time"

	"github.com/google/uuid"

	"unisys/internal/access"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// RequestFilter narrows requests.
type RequestFilter struct {
	Status     []Status
	Categories []uuid.UUID // nil: any
	Student    *uuid.UUID
}

// Store persists categories, requests and their threads (store.go). Call inside a Tx.
type Store interface {
	InsertCategory(ctx context.Context, c Category) error // ErrGateTaken
	GetCategory(ctx context.Context, id uuid.UUID) (Category, error)
	GetCategoryForUpdate(ctx context.Context, id uuid.UUID) (Category, error)
	ListCategories(ctx context.Context, activeOnly bool) ([]Category, error) // by position, then name
	UpdateCategory(ctx context.Context, c Category) error                    // ErrStaleVersion, ErrGateTaken

	InsertRequest(ctx context.Context, r Request) error
	GetRequest(ctx context.Context, id uuid.UUID) (Request, error)
	GetRequestForUpdate(ctx context.Context, id uuid.UUID) (Request, error)
	ListRequests(ctx context.Context, f RequestFilter, limit int) ([]Request, error) // oldest target first
	UpdateRequest(ctx context.Context, r Request) error                              // ErrStaleVersion unless still at r.Version-1

	InsertMessage(ctx context.Context, m Message) error
	Messages(ctx context.Context, request uuid.UUID) ([]Message, error) // oldest first

	NextNumber(ctx context.Context, year int) (int, error)
}

// Student is who raises requests (M06): where they study decides which office answers.
type Student struct {
	ID, FacultyID, DepartmentID uuid.UUID
	Name, Matricule, Programme  string
	Level                       int
}

// Students finds students (M06). Call inside a Tx.
type Students interface {
	ForPerson(ctx context.Context, person uuid.UUID) (Student, error) // ErrUnknownStudent
	Students(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Student, error)
}

// Holder is a staff member holding a role.
type Holder struct {
	UserID  uuid.UUID
	Name    string
	Role    string
	Scope   access.ScopeType
	ScopeID *uuid.UUID
}

// Staff names users and lists who holds a role now (M04). Call inside a Tx.
type Staff interface {
	Names(ctx context.Context, users []uuid.UUID) (map[uuid.UUID]string, error)
	Holders(ctx context.Context, role string) ([]Holder, error)
}

// RoleOption is a role a category can name (the roles catalogue, M04).
type RoleOption struct {
	Key   string
	Scope access.ScopeType
}

// Roles is the roles catalogue (M04).
type Roles interface {
	Catalogue() []RoleOption
}

// Assignments are the caller's roles with their scope (access.CallerAssignments). Call inside a Tx.
type Assignments func(ctx context.Context) ([]access.Assignment, bool, error)

// Clock is the time.
type Clock interface{ Now() time.Time }
