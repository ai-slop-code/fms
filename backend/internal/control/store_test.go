package control_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/lubosbabjak/fms/backend/internal/control"
	"github.com/lubosbabjak/fms/backend/internal/testutil"
)

func TestUserLifecycle(t *testing.T) {
	ctx := context.Background()
	store := control.NewStore(testutil.OpenControlTestDB(t))

	if _, err := store.GetUserByEmail(ctx, "missing@example.com"); !errors.Is(err, control.ErrNotFound) {
		t.Fatalf("GetUserByEmail missing: got %v want ErrNotFound", err)
	}

	n, err := store.CountUsers(ctx)
	if err != nil {
		t.Fatalf("CountUsers: %v", err)
	}
	if n != 0 {
		t.Fatalf("CountUsers: got %d want 0", n)
	}

	user, err := store.CreateUser(ctx, "user@example.com", "hash", "wrapped", control.RoleOperator)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if user.ID == 0 || user.Role != control.RoleOperator || user.Status != control.StatusActive {
		t.Fatalf("CreateUser: unexpected record %+v", user)
	}

	got, err := store.GetUserByEmail(ctx, "user@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if got.ID != user.ID {
		t.Fatalf("GetUserByEmail: got id %d want %d", got.ID, user.ID)
	}

	if err := store.UpdateUserPassword(ctx, user.ID, "newhash", "newwrapped"); err != nil {
		t.Fatalf("UpdateUserPassword: %v", err)
	}
	got, err = store.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if got.PasswordHash != "newhash" || got.WrappedDEK != "newwrapped" {
		t.Fatalf("UpdateUserPassword: not persisted, got %+v", got)
	}
}

func TestSessionLifecycleAndExpiry(t *testing.T) {
	ctx := context.Background()
	store := control.NewStore(testutil.OpenControlTestDB(t))

	user, err := store.CreateUser(ctx, "user@example.com", "hash", "wrapped", control.RoleUser)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	device, err := store.UpsertDevice(ctx, user.ID, "device-uuid", "laptop")
	if err != nil {
		t.Fatalf("UpsertDevice: %v", err)
	}

	future := time.Now().Add(time.Hour)
	sess, err := store.CreateSession(ctx, "token-hash", user.ID, sql.NullInt64{Int64: device.ID, Valid: true}, future)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	got, err := store.GetSessionByTokenHash(ctx, "token-hash")
	if err != nil {
		t.Fatalf("GetSessionByTokenHash: %v", err)
	}
	if got.ID != sess.ID || got.UserID != user.ID {
		t.Fatalf("GetSessionByTokenHash: unexpected %+v", got)
	}

	if err := store.TouchSession(ctx, sess.ID, time.Now()); err != nil {
		t.Fatalf("TouchSession: %v", err)
	}

	// An expired session should be swept and its user id returned.
	expired := time.Now().Add(-time.Hour)
	if _, err := store.CreateSession(ctx, "expired-hash", user.ID, sql.NullInt64{}, expired); err != nil {
		t.Fatalf("CreateSession expired: %v", err)
	}
	userIDs, err := store.DeleteExpiredSessions(ctx, time.Now())
	if err != nil {
		t.Fatalf("DeleteExpiredSessions: %v", err)
	}
	if len(userIDs) != 1 || userIDs[0] != user.ID {
		t.Fatalf("DeleteExpiredSessions: got %v want [%d]", userIDs, user.ID)
	}
	if _, err := store.GetSessionByTokenHash(ctx, "expired-hash"); !errors.Is(err, control.ErrNotFound) {
		t.Fatalf("expired session still present: %v", err)
	}

	if err := store.DeleteSession(ctx, sess.ID); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if _, err := store.GetSessionByTokenHash(ctx, "token-hash"); !errors.Is(err, control.ErrNotFound) {
		t.Fatalf("deleted session still present: %v", err)
	}
}

func TestAuditInsert(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenControlTestDB(t)
	store := control.NewStore(db)

	user, err := store.CreateUser(ctx, "user@example.com", "hash", "wrapped", control.RoleUser)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := store.Audit(ctx, sql.NullInt64{Int64: user.ID, Valid: true}, "login", "user", "1", "success", "127.0.0.1"); err != nil {
		t.Fatalf("Audit: %v", err)
	}

	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM audit_log WHERE action = 'login'`).Scan(&count); err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if count != 1 {
		t.Fatalf("audit rows: got %d want 1", count)
	}
}
