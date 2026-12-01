package identity

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/tenancy"
)

// ErrNotFound: no such sign-in in progress or session (or it expired).
var ErrNotFound = errors.New("identity: not found")

// SignIn is a web sign-in in progress (migration 00016).
type SignIn struct {
	StateHash []byte
	Verifier  string
	Nonce     string
	ReturnTo  string
	ExpiresAt time.Time
}

// Session is a signed-in browser (migration 00016).
type Session struct {
	IDHash     []byte
	UserID     uuid.UUID
	CSRF       string
	IDToken    string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

// WebSessions stores sign-ins and sessions. Must run inside database.Tx (RLS scopes it).
type WebSessions struct{}

func tenantID(ctx context.Context) uuid.UUID {
	t, _ := tenancy.From(ctx)
	return t.ID
}

func (WebSessions) SaveSignIn(ctx context.Context, s SignIn) error {
	_, err := database.Conn(ctx).Exec(ctx,
		`insert into web_sign_ins (state_hash, tenant_id, code_verifier, nonce, return_to, expires_at)
		 values ($1, $2, $3, $4, $5, $6)`, s.StateHash, tenantID(ctx), s.Verifier, s.Nonce, s.ReturnTo, s.ExpiresAt)
	if err != nil {
		return err
	}
	// Abandoned sign-ins are swept as new ones start.
	_, err = database.Conn(ctx).Exec(ctx, `delete from web_sign_ins where tenant_id = $1 and expires_at < now()`, tenantID(ctx))
	return err
}

// TakeSignIn returns the sign-in and deletes it: a state works once.
func (WebSessions) TakeSignIn(ctx context.Context, stateHash []byte, now time.Time) (SignIn, error) {
	var s SignIn
	err := database.Conn(ctx).QueryRow(ctx,
		`delete from web_sign_ins where tenant_id = $1 and state_hash = $2
		 returning state_hash, code_verifier, nonce, return_to, expires_at`, tenantID(ctx), stateHash).
		Scan(&s.StateHash, &s.Verifier, &s.Nonce, &s.ReturnTo, &s.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !now.Before(s.ExpiresAt)) {
		return SignIn{}, ErrNotFound
	}
	return s, err
}

func (WebSessions) SaveSession(ctx context.Context, s Session) error {
	_, err := database.Conn(ctx).Exec(ctx,
		`insert into web_sessions (id_hash, tenant_id, user_id, csrf_token, id_token, created_at, last_seen_at, expires_at)
		 values ($1, $2, $3, $4, $5, $6, $7, $8)`,
		s.IDHash, tenantID(ctx), s.UserID, s.CSRF, s.IDToken, s.CreatedAt, s.LastSeenAt, s.ExpiresAt)
	if err != nil {
		return err
	}
	// A new session is a sign-in: Staff accounts shows the last one.
	_, err = database.Conn(ctx).Exec(ctx,
		`update users set last_sign_in_at = $3 where tenant_id = $1 and id = $2`, tenantID(ctx), s.UserID, s.CreatedAt)
	return err
}

// Session is the live session with that id: not past expires_at, and used within idle.
func (WebSessions) Session(ctx context.Context, idHash []byte, now time.Time, idle time.Duration) (Session, error) {
	var s Session
	err := database.Conn(ctx).QueryRow(ctx,
		`select id_hash, user_id, csrf_token, id_token, created_at, last_seen_at, expires_at from web_sessions
		 where tenant_id = $1 and id_hash = $2 and expires_at > $3 and last_seen_at > $4`,
		tenantID(ctx), idHash, now, now.Add(-idle)).
		Scan(&s.IDHash, &s.UserID, &s.CSRF, &s.IDToken, &s.CreatedAt, &s.LastSeenAt, &s.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	return s, err
}

func (WebSessions) Touch(ctx context.Context, idHash []byte, now time.Time) error {
	_, err := database.Conn(ctx).Exec(ctx,
		`update web_sessions set last_seen_at = $3 where tenant_id = $1 and id_hash = $2`, tenantID(ctx), idHash, now)
	return err
}

// DeleteSession ends a session and returns it (for its id token); ErrNotFound if none.
func (WebSessions) DeleteSession(ctx context.Context, idHash []byte) (Session, error) {
	var s Session
	err := database.Conn(ctx).QueryRow(ctx,
		`delete from web_sessions where tenant_id = $1 and id_hash = $2 returning user_id, id_token`,
		tenantID(ctx), idHash).Scan(&s.UserID, &s.IDToken)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	return s, err
}
