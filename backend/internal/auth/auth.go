// Package auth implements password authentication and server-side opaque
// sessions on top of the control store and the tenant manager (Architecture §6).
// It contains no HTTP awareness; the api package wires these methods to routes.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lubosbabjak/fms/backend/internal/control"
	"github.com/lubosbabjak/fms/backend/internal/crypto"
	"github.com/lubosbabjak/fms/backend/internal/tenant"
)

// Errors surfaced to the api layer, which maps them to HTTP status codes.
var (
	ErrValidation         = errors.New("auth: validation failed")
	ErrEmailTaken         = errors.New("auth: email already registered")
	ErrInvalidCredentials = errors.New("auth: invalid credentials")
	ErrSessionInvalid     = errors.New("auth: session invalid")
	ErrUserDisabled       = errors.New("auth: user disabled")
)

// Service holds the dependencies for authentication.
type Service struct {
	Control *control.Store
	Tenants *tenant.Manager
	KEK     []byte
	Argon   crypto.Argon2Params

	SessionTTL          time.Duration
	IdleTimeout         time.Duration
	FirstUserIsOperator bool
	PasswordMinLength   int

	Now func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// SessionContext carries the authenticated principal and its open tenant handle
// through the request context.
type SessionContext struct {
	Session control.Session
	User    control.User
	Tenant  *tenant.Handle
}

// Register creates a user (hashing the password, generating and wrapping a DEK,
// and creating an empty encrypted tenant DB), audits the action, and returns the
// new user. The first-ever user may become the operator (config-controlled).
func (s *Service) Register(ctx context.Context, email, password, deviceUUID, deviceLabel, ip string) (control.User, error) {
	email = normalizeEmail(email)
	if err := s.validateCredentials(email, password); err != nil {
		return control.User{}, err
	}

	if _, err := s.Control.GetUserByEmail(ctx, email); err == nil {
		return control.User{}, ErrEmailTaken
	} else if !errors.Is(err, control.ErrNotFound) {
		return control.User{}, err
	}

	role := control.RoleUser
	if s.FirstUserIsOperator {
		n, err := s.Control.CountUsers(ctx)
		if err != nil {
			return control.User{}, err
		}
		if n == 0 {
			role = control.RoleOperator
		}
	}

	hash, err := crypto.HashPassword(password, s.Argon)
	if err != nil {
		return control.User{}, err
	}
	dek, err := crypto.GenerateDEK()
	if err != nil {
		return control.User{}, err
	}
	wrapped, err := crypto.WrapDEK(s.KEK, dek)
	if err != nil {
		return control.User{}, err
	}

	user, err := s.Control.CreateUser(ctx, email, hash, wrapped, role)
	if err != nil {
		return control.User{}, err
	}

	if err := s.Control.Audit(ctx, sql.NullInt64{Int64: user.ID, Valid: true}, "register", "user", fmt.Sprint(user.ID), "success", ip); err != nil {
		return control.User{}, err
	}
	if err := s.Tenants.CreateTenant(ctx, user.ID, dek); err != nil {
		return control.User{}, fmt.Errorf("creating tenant: %w", err)
	}
	if err := s.Control.Audit(ctx, sql.NullInt64{Int64: user.ID, Valid: true}, "tenant_create", "user", fmt.Sprint(user.ID), "success", ip); err != nil {
		return control.User{}, err
	}

	if deviceUUID != "" {
		if _, err := s.Control.UpsertDevice(ctx, user.ID, deviceUUID, deviceLabel); err != nil {
			return control.User{}, err
		}
	}
	return user, nil
}

// LoginResult carries the outcome of a successful login.
type LoginResult struct {
	User      control.User
	Token     string
	ExpiresAt time.Time
}

// Login verifies the password, unwraps the DEK, opens the tenant DB, creates a
// session and returns the opaque token (the caller sets the cookie).
func (s *Service) Login(ctx context.Context, email, password, deviceUUID, deviceLabel, ip string) (LoginResult, error) {
	email = normalizeEmail(email)

	user, err := s.Control.GetUserByEmail(ctx, email)
	if errors.Is(err, control.ErrNotFound) {
		_ = s.Control.Audit(ctx, sql.NullInt64{}, "login", "user", email, "failure", ip)
		return LoginResult{}, ErrInvalidCredentials
	}
	if err != nil {
		return LoginResult{}, err
	}

	ok, err := crypto.VerifyPassword(user.PasswordHash, password)
	if err != nil {
		return LoginResult{}, err
	}
	if !ok {
		_ = s.Control.Audit(ctx, sql.NullInt64{Int64: user.ID, Valid: true}, "login", "user", fmt.Sprint(user.ID), "failure", ip)
		return LoginResult{}, ErrInvalidCredentials
	}
	if user.Status != control.StatusActive {
		return LoginResult{}, ErrUserDisabled
	}

	dek, err := crypto.UnwrapDEK(s.KEK, user.WrappedDEK)
	if err != nil {
		return LoginResult{}, err
	}

	var deviceID sql.NullInt64
	if deviceUUID != "" {
		device, err := s.Control.UpsertDevice(ctx, user.ID, deviceUUID, deviceLabel)
		if err != nil {
			return LoginResult{}, err
		}
		deviceID = sql.NullInt64{Int64: device.ID, Valid: true}
	}

	if _, err := s.Tenants.Open(ctx, user.ID, dek); err != nil {
		return LoginResult{}, err
	}

	token, hash, err := newSessionToken()
	if err != nil {
		_ = s.Tenants.Release(ctx, user.ID)
		return LoginResult{}, err
	}
	expiresAt := s.now().Add(s.SessionTTL)
	if _, err := s.Control.CreateSession(ctx, hash, user.ID, deviceID, expiresAt); err != nil {
		_ = s.Tenants.Release(ctx, user.ID)
		return LoginResult{}, err
	}

	if err := s.Control.Audit(ctx, sql.NullInt64{Int64: user.ID, Valid: true}, "login", "user", fmt.Sprint(user.ID), "success", ip); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{User: user, Token: token, ExpiresAt: expiresAt}, nil
}

// Logout deletes the session and releases the tenant handle.
func (s *Service) Logout(ctx context.Context, token, ip string) error {
	sess, err := s.Control.GetSessionByTokenHash(ctx, hashToken(token))
	if errors.Is(err, control.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.Control.DeleteSession(ctx, sess.ID); err != nil {
		return err
	}
	if err := s.Tenants.Release(ctx, sess.UserID); err != nil {
		return err
	}
	return s.Control.Audit(ctx, sql.NullInt64{Int64: sess.UserID, Valid: true}, "logout", "user", fmt.Sprint(sess.UserID), "success", ip)
}

// Authenticate resolves an opaque token to a session principal, enforcing
// absolute and idle expiry, touching last_seen_at, and ensuring the tenant DB is
// open. The tenant scope is always derived from the session, never the request.
func (s *Service) Authenticate(ctx context.Context, token string) (*SessionContext, error) {
	if token == "" {
		return nil, ErrSessionInvalid
	}
	sess, err := s.Control.GetSessionByTokenHash(ctx, hashToken(token))
	if errors.Is(err, control.ErrNotFound) {
		return nil, ErrSessionInvalid
	}
	if err != nil {
		return nil, err
	}

	now := s.now()
	if expired(sess.ExpiresAt, now) {
		_ = s.endSession(ctx, sess)
		return nil, ErrSessionInvalid
	}
	if s.IdleTimeout > 0 && idleExceeded(sess.LastSeenAt, now, s.IdleTimeout) {
		_ = s.endSession(ctx, sess)
		return nil, ErrSessionInvalid
	}

	user, err := s.Control.GetUserByID(ctx, sess.UserID)
	if err != nil {
		return nil, err
	}
	if user.Status != control.StatusActive {
		return nil, ErrUserDisabled
	}

	handle, ok := s.Tenants.Lookup(sess.UserID)
	if !ok {
		dek, err := crypto.UnwrapDEK(s.KEK, user.WrappedDEK)
		if err != nil {
			return nil, err
		}
		handle, err = s.Tenants.Open(ctx, sess.UserID, dek)
		if err != nil {
			return nil, err
		}
	}

	if err := s.Control.TouchSession(ctx, sess.ID, now); err != nil {
		return nil, err
	}

	return &SessionContext{Session: sess, User: user, Tenant: handle}, nil
}

// SweepExpired deletes expired sessions and releases the matching tenants, then
// closes any tenant idle longer than the idle timeout.
func (s *Service) SweepExpired(ctx context.Context) error {
	userIDs, err := s.Control.DeleteExpiredSessions(ctx, s.now())
	if err != nil {
		return err
	}
	for _, userID := range userIDs {
		if err := s.Tenants.Release(ctx, userID); err != nil {
			return err
		}
	}
	if s.IdleTimeout > 0 {
		return s.Tenants.CloseIdle(ctx, s.IdleTimeout)
	}
	return nil
}

func (s *Service) endSession(ctx context.Context, sess control.Session) error {
	if err := s.Control.DeleteSession(ctx, sess.ID); err != nil {
		return err
	}
	return s.Tenants.Release(ctx, sess.UserID)
}

func (s *Service) validateCredentials(email, password string) error {
	if email == "" || !strings.Contains(email, "@") {
		return fmt.Errorf("%w: email must be valid", ErrValidation)
	}
	if len(password) < s.PasswordMinLength {
		return fmt.Errorf("%w: password must be at least %d characters", ErrValidation, s.PasswordMinLength)
	}
	return nil
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func newSessionToken() (token, hash string, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("generating session token: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(raw)
	return token, hashToken(token), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func expired(expiresAt string, now time.Time) bool {
	t, err := time.Parse("2006-01-02T15:04:05Z", expiresAt)
	if err != nil {
		return true
	}
	return !now.Before(t)
}

func idleExceeded(lastSeen string, now time.Time, idle time.Duration) bool {
	t, err := time.Parse("2006-01-02T15:04:05Z", lastSeen)
	if err != nil {
		return true
	}
	return now.Sub(t) > idle
}
