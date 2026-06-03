// Package control is the control-plane DB store: users, devices, sessions and
// the audit log (Architecture §4.1). It holds no financial content — that lives
// in the per-tenant encrypted DBs managed by internal/tenant.
package control

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrNotFound is returned when a requested row does not exist.
var ErrNotFound = errors.New("control: not found")

// Roles and statuses.
const (
	RoleUser     = "user"
	RoleOperator = "operator"

	StatusActive   = "active"
	StatusDisabled = "disabled"
)

// User is a control-plane user record.
type User struct {
	ID           int64
	Email        string
	PasswordHash string
	WrappedDEK   string
	Role         string
	Status       string
	CreatedAt    string
	UpdatedAt    string
}

// Device is a registered client device, used by the sync layer for per-device
// cursors (Architecture §7).
type Device struct {
	ID         int64
	UserID     int64
	DeviceUUID string
	Label      string
	CreatedAt  string
	LastSeenAt string
}

// Session is a server-side opaque session. Only the hash of the token is stored.
type Session struct {
	ID         int64
	TokenHash  string
	UserID     int64
	DeviceID   sql.NullInt64
	CreatedAt  string
	ExpiresAt  string
	LastSeenAt string
}

// Store is a thin wrapper over the control-plane *sql.DB.
type Store struct {
	DB *sql.DB
}

// NewStore constructs a Store.
func NewStore(db *sql.DB) *Store { return &Store{DB: db} }

// CountUsers returns the number of users; used to designate the first operator.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM users`).Scan(&n); err != nil {
		return 0, fmt.Errorf("counting users: %w", err)
	}
	return n, nil
}

// CreateUser inserts a new user and returns the stored record.
func (s *Store) CreateUser(ctx context.Context, email, passwordHash, wrappedDEK, role string) (User, error) {
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO users (email, password_hash, wrapped_dek, role) VALUES (?, ?, ?, ?)`,
		email, passwordHash, wrappedDEK, role,
	)
	if err != nil {
		return User{}, fmt.Errorf("inserting user: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, fmt.Errorf("user id: %w", err)
	}
	return s.GetUserByID(ctx, id)
}

// GetUserByEmail returns the user with the given email, or ErrNotFound.
func (s *Store) GetUserByEmail(ctx context.Context, email string) (User, error) {
	return s.scanUser(s.DB.QueryRowContext(ctx, selectUser+` WHERE email = ?`, email))
}

// GetUserByID returns the user with the given id, or ErrNotFound.
func (s *Store) GetUserByID(ctx context.Context, id int64) (User, error) {
	return s.scanUser(s.DB.QueryRowContext(ctx, selectUser+` WHERE id = ?`, id))
}

// UpdateUserPassword updates the password hash and re-wrapped DEK atomically.
// The DEK plaintext is unchanged, so tenant data is preserved (Architecture §5.1).
func (s *Store) UpdateUserPassword(ctx context.Context, id int64, newHash, newWrappedDEK string) error {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE users SET password_hash = ?, wrapped_dek = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE id = ?`,
		newHash, newWrappedDEK, id,
	)
	if err != nil {
		return fmt.Errorf("updating password: %w", err)
	}
	return mustAffectOne(res)
}

// UpsertDevice inserts or updates a device by (user_id, device_uuid).
func (s *Store) UpsertDevice(ctx context.Context, userID int64, deviceUUID, label string) (Device, error) {
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO devices (user_id, device_uuid, label, last_seen_at)
		 VALUES (?, ?, ?, strftime('%Y-%m-%dT%H:%M:%SZ','now'))
		 ON CONFLICT(user_id, device_uuid) DO UPDATE SET
		   label = excluded.label,
		   last_seen_at = strftime('%Y-%m-%dT%H:%M:%SZ','now')`,
		userID, deviceUUID, label,
	)
	if err != nil {
		return Device{}, fmt.Errorf("upserting device: %w", err)
	}
	var d Device
	err = s.DB.QueryRowContext(ctx,
		`SELECT id, user_id, device_uuid, COALESCE(label,''), created_at, COALESCE(last_seen_at,'')
		 FROM devices WHERE user_id = ? AND device_uuid = ?`,
		userID, deviceUUID,
	).Scan(&d.ID, &d.UserID, &d.DeviceUUID, &d.Label, &d.CreatedAt, &d.LastSeenAt)
	if err != nil {
		return Device{}, fmt.Errorf("reading device: %w", err)
	}
	return d, nil
}

// CreateSession inserts a session row and returns it.
func (s *Store) CreateSession(ctx context.Context, tokenHash string, userID int64, deviceID sql.NullInt64, expiresAt time.Time) (Session, error) {
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, device_id, expires_at) VALUES (?, ?, ?, ?)`,
		tokenHash, userID, deviceID, rfc3339(expiresAt),
	)
	if err != nil {
		return Session{}, fmt.Errorf("inserting session: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Session{}, fmt.Errorf("session id: %w", err)
	}
	return s.getSessionByID(ctx, id)
}

// GetSessionByTokenHash returns the session with the given token hash, or ErrNotFound.
func (s *Store) GetSessionByTokenHash(ctx context.Context, tokenHash string) (Session, error) {
	return s.scanSession(s.DB.QueryRowContext(ctx, selectSession+` WHERE token_hash = ?`, tokenHash))
}

// TouchSession updates a session's last_seen_at.
func (s *Store) TouchSession(ctx context.Context, id int64, lastSeen time.Time) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE id = ?`, rfc3339(lastSeen), id)
	if err != nil {
		return fmt.Errorf("touching session: %w", err)
	}
	return mustAffectOne(res)
}

// DeleteSession removes a session, providing immediate revocation.
func (s *Store) DeleteSession(ctx context.Context, id int64) error {
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, id); err != nil {
		return fmt.Errorf("deleting session: %w", err)
	}
	return nil
}

// DeleteExpiredSessions removes sessions whose absolute expiry has passed, and
// returns the user ids whose sessions were removed so callers can release the
// matching tenant handles. Idle expiry is enforced by the caller via expiresAt.
func (s *Store) DeleteExpiredSessions(ctx context.Context, now time.Time) ([]int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, user_id FROM sessions WHERE expires_at <= ?`, rfc3339(now))
	if err != nil {
		return nil, fmt.Errorf("selecting expired sessions: %w", err)
	}
	defer rows.Close()

	var ids, userIDs []int64
	for rows.Next() {
		var id, userID int64
		if err := rows.Scan(&id, &userID); err != nil {
			return nil, fmt.Errorf("scanning expired session: %w", err)
		}
		ids = append(ids, id)
		userIDs = append(userIDs, userID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating expired sessions: %w", err)
	}

	for _, id := range ids {
		if err := s.DeleteSession(ctx, id); err != nil {
			return nil, err
		}
	}
	return userIDs, nil
}

// Audit records a privileged control-plane action.
func (s *Store) Audit(ctx context.Context, actorID sql.NullInt64, action, targetKind, targetID, outcome, ip string) error {
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO audit_log (actor_user_id, action, target_kind, target_id, outcome, ip)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		actorID, action, nullable(targetKind), nullable(targetID), outcome, nullable(ip),
	)
	if err != nil {
		return fmt.Errorf("inserting audit: %w", err)
	}
	return nil
}

const selectUser = `SELECT id, email, password_hash, wrapped_dek, role, status, created_at, updated_at FROM users`

const selectSession = `SELECT id, token_hash, user_id, device_id, created_at, expires_at, last_seen_at FROM sessions`

func (s *Store) getSessionByID(ctx context.Context, id int64) (Session, error) {
	return s.scanSession(s.DB.QueryRowContext(ctx, selectSession+` WHERE id = ?`, id))
}

func (s *Store) scanUser(row *sql.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.WrappedDEK, &u.Role, &u.Status, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("scanning user: %w", err)
	}
	return u, nil
}

func (s *Store) scanSession(row *sql.Row) (Session, error) {
	var sess Session
	err := row.Scan(&sess.ID, &sess.TokenHash, &sess.UserID, &sess.DeviceID, &sess.CreatedAt, &sess.ExpiresAt, &sess.LastSeenAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, fmt.Errorf("scanning session: %w", err)
	}
	return sess, nil
}

func mustAffectOne(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func rfc3339(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }

func nullable(v string) any {
	if v == "" {
		return nil
	}
	return v
}
