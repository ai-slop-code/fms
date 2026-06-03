# 02 — Authentication & Multi-Tenancy

> Status: **Draft (for review)** · Track: **Foundation** · Depends on:
> [01-app-skeleton.md](./01-app-skeleton.md). Implements the control-plane
> DB, password auth, server-side sessions, app-layer encryption, and the
> per-tenant encrypted SQLite lifecycle. References: Architecture §4, §5,
> §6; [AI_Agent_Coding_Style.md](./AI_Agent_Coding_Style.md).

---

## 1. Purpose & scope

Turn the bare server into a multi-tenant, authenticated service: users
register/login against an unencrypted control DB; each user owns an
encrypted tenant DB that is decrypted on login and re-encrypted on
logout/idle.

### 1.1 In scope

- `internal/crypto` — Argon2id hashing, KEK/DEK key wrapping, AES-256-GCM
  chunked file encryption.
- `internal/control` — control-plane store (`users`, `sessions`,
  `devices`, `audit_log`) + migrations.
- `internal/tenant` — per-user encrypted DB lifecycle manager
  (open/decrypt/close, reference-counted) + the empty tenant migration set
  scaffold.
- `internal/auth` — register/login/logout handlers, `requireSession`
  middleware, password + session logic.
- Control-DB migration runner wired into `main()` and `/readyz`.

### 1.2 Out of scope

- Domain tables inside the tenant DB (current/credit/loan/transactions) →
  [05](./05-products-and-ledger.md) / [06](./06-loans-and-mortgages.md).
- Op-log/sync tables → [03](./03-sync-substrate.md).
- Frontend login UI → [04](./04-frontend-shell.md).

---

## 2. Crypto (`internal/crypto`)

Imports **nothing** else from `internal/` (Architecture §3).

| Function | Purpose |
| --- | --- |
| `HashPassword(pw string) (string, error)` | Argon2id, encoded params string. |
| `VerifyPassword(hash, pw string) (bool, error)` | Constant-time compare. |
| `GenerateDEK() ([]byte, error)` | 32 random bytes. |
| `WrapDEK(kek, dek []byte) (string, error)` | AES-256-GCM wrap → base64 (nonce‖ct). |
| `UnwrapDEK(kek []byte, wrapped string) ([]byte, error)` | Reverse. |
| `EncryptFile(dek []byte, src, dst string) error` | Chunked AES-256-GCM. |
| `DecryptFile(dek []byte, src, dst string) error` | Reverse + integrity. |

- **Argon2id** params (memory, iterations, parallelism) read from config
  (new env vars `FMS_ARGON2_*` with sane defaults; surfaced in compose +
  runbook).
- **File format**: header magic `FMS1` + version byte + chunk size; each
  chunk encrypted with a random 12-byte nonce and AES-256-GCM; chunked so
  a large DB never exceeds a single GCM message (Architecture §5.2).
- `FMS_MASTER_KEY` decoded + length-validated (32 bytes) here; process
  fatals in `production` if absent/invalid.
- Secrets never logged (presence only).

---

## 3. Control-plane DB (`internal/control` + `internal/migrate/control`)

### 3.1 Migrations

`internal/migrate/control/000001_init.up.sql` (+ `.down.sql`):

```sql
CREATE TABLE users (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  email           TEXT NOT NULL UNIQUE,
  password_hash   TEXT NOT NULL,
  wrapped_dek     TEXT NOT NULL,
  role            TEXT NOT NULL DEFAULT 'user',   -- 'user' | 'operator'
  status          TEXT NOT NULL DEFAULT 'active', -- 'active' | 'disabled'
  created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);

CREATE TABLE devices (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  device_uuid TEXT NOT NULL,            -- client-minted
  label       TEXT,
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  last_seen_at TEXT,
  UNIQUE(user_id, device_uuid)
);

CREATE TABLE sessions (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  token_hash  TEXT NOT NULL UNIQUE,     -- store HASH of opaque token, not token
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  device_id   INTEGER REFERENCES devices(id) ON DELETE SET NULL,
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  expires_at  TEXT NOT NULL,
  last_seen_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_sessions_user ON sessions(user_id);

CREATE TABLE audit_log (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  actor_user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
  action      TEXT NOT NULL,            -- 'login','logout','register','key_rotate','tenant_create'
  target_kind TEXT,
  target_id   TEXT,
  outcome     TEXT NOT NULL,            -- 'success' | 'failure'
  ip          TEXT,
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_audit_created ON audit_log(created_at);
```

The control DB **never** stores financial content (Architecture §4.1).

### 3.2 Store

```go
type Store struct { DB *sql.DB }
```

Methods (all take `ctx` first, return domain structs, `?` placeholders):
- `CreateUser(ctx, email, passwordHash, wrappedDEK, role) (User, error)`
- `GetUserByEmail(ctx, email) (User, error)` → `control.ErrNotFound`.
- `GetUserByID(ctx, id) (User, error)`
- `UpdateUserPassword(ctx, id, newHash, newWrappedDEK) error` (re-wrap DEK
  on password change; data preserved — Architecture §5.1).
- `UpsertDevice(ctx, userID, deviceUUID, label) (Device, error)`
- `CreateSession(ctx, tokenHash, userID, deviceID, expiresAt) (Session, error)`
- `GetSessionByTokenHash(ctx, tokenHash) (Session, error)`
- `TouchSession(ctx, id, lastSeen) error`
- `DeleteSession(ctx, id) error` (immediate revocation).
- `DeleteExpiredSessions(ctx, now) (int, error)` (idle/expiry sweep).
- `Audit(ctx, actorID, action, targetKind, targetID, outcome, ip) error`.

Sentinel: `control.ErrNotFound`.

---

## 4. Tenant lifecycle (`internal/tenant`)

```go
type Manager struct { /* dataDir, kek, control store, open handles */ }

type Handle struct {
    UserID int64
    DB     *sql.DB        // decrypted, WAL, migrations applied
    DEK    []byte         // in-memory only
}

func (m *Manager) Open(ctx context.Context, userID int64, dek []byte) (*Handle, error)
func (m *Manager) Release(ctx context.Context, userID int64) error  // ref-counted
func (m *Manager) CreateTenant(ctx context.Context, userID int64, dek []byte) error
func (m *Manager) CloseIdle(ctx context.Context, olderThan time.Duration) error
```

Behaviour (Architecture §4.2, §5.2):
- Encrypted file path: `<DATA_DIR>/tenants/<user_id>.db.enc`.
- Working (decrypted) path: tmpfs-backed dir if available, else
  `<DATA_DIR>/work/<user_id>.db` with `0600`, owned by service user.
- `Open`: if not already open, `DecryptFile` → open `*sql.DB` with
  `modernc.org/sqlite`, `PRAGMA journal_mode=WAL`, apply **tenant**
  migrations (`internal/migrate/tenant`, empty scaffold here), cache
  handle with refcount=1; else increment refcount.
- `Release`: decrement; when refcount hits 0, **flush WAL**, close DB,
  `EncryptFile` working → `.db.enc`, securely remove plaintext working
  file.
- `CreateTenant`: create an empty encrypted DB at user registration
  (apply tenant migrations to a fresh file, then encrypt).
- `CloseIdle`: background sweep using `FMS_IDLE_TIMEOUT`; also invoked when
  sessions are deleted.
- Concurrency: one open handle per tenant shared across requests, guarded
  by a mutex + refcount (Architecture §4.2).

Tenant migration scaffold: `internal/migrate/tenant/` exists with a
`000001_init.up.sql` that creates **no domain tables yet** (or a trivial
`tenant_meta` table) so the runner has a baseline; domain tables are added
by [03](./03-sync-substrate.md), [05](./05-products-and-ledger.md),
[06](./06-loans-and-mortgages.md).

---

## 5. Auth (`internal/auth`) + API

All responses via `WriteJSON`/`WriteError`. Privileged actions audited
**before** the long write (Architecture §8).

| Route | Handler | Body | Result |
| --- | --- | --- | --- |
| `POST /api/auth/register` | `register` | `{email, password, device_uuid?, device_label?}` | Creates user (hash pw, generate+wrap DEK, `CreateTenant`), audits, returns `201 {user}`. First-ever user → `role=operator` (config flag). |
| `POST /api/auth/login` | `login` | `{email, password, device_uuid?, device_label?}` | Verify hash → unwrap DEK → `tenant.Open` → create session → set cookie → `200 {user}`. |
| `POST /api/auth/logout` | `logout` | — | Delete session, `tenant.Release`, clear cookie, `204`. |
| `GET /api/auth/me` | `me` | — | Current user from session, `200 {user}`. |

Session token:
- Opaque random 32-byte token, base64; **only its hash** stored
  (`token_hash`). Delivered as `HttpOnly; Secure; SameSite=Lax` cookie
  `fms_session`.
- Absolute expiry (`FMS_SESSION_TTL`, default `720h`) + idle timeout
  (`FMS_IDLE_TIMEOUT`). Idle/expiry → session deleted + tenant released.

`requireSession` middleware:
- Resolves cookie → `GetSessionByTokenHash` → checks expiry/idle → touches
  `last_seen_at` → loads user → ensures `tenant.Open` handle → attaches
  `{userID, tenantHandle, dek}` to request context. Rejects with `401`
  otherwise.
- Tenant scope key (`user_id`) is **always** taken from the session, never
  the request body/query (Architecture §6).
- Helper `auth.UserID(ctx) int64` and `auth.Tenant(ctx) *tenant.Handle`
  for downstream handlers.

New config (add to compose + runbook): `FMS_SESSION_TTL`,
`FMS_ARGON2_MEMORY_KIB`, `FMS_ARGON2_ITERATIONS`, `FMS_ARGON2_PARALLELISM`,
`FMS_FIRST_USER_IS_OPERATOR` (default `true`).

---

## 6. DTOs (`internal/api`)

```go
type registerRequest struct { Email, Password, DeviceUUID, DeviceLabel string }
type loginRequest    struct { Email, Password, DeviceUUID, DeviceLabel string }
type userDTO         struct { ID int64; Email, Role, Status, CreatedAt string }
```

- Email validated (non-empty, contains `@`); password min length (config,
  default 10). Validation at the handler boundary only.

---

## 7. Wiring changes to `main()` / readiness

- Apply control migrations at boot; fatal on failure.
- Construct `crypto`, `control.Store`, `tenant.Manager`, `auth` and attach
  to `*Server`.
- `/readyz` now also checks control DB reachable + migrations applied.
- Start the idle-sweep goroutine (`tenant.CloseIdle` + `DeleteExpiredSessions`).

---

## 8. Tests

- `crypto` — hash round-trip; wrong password fails; DEK wrap/unwrap;
  encrypt→decrypt file round-trip incl. a multi-chunk file; tamper a byte
  → decrypt fails (GCM auth).
- `control` store — `httptest`-free unit tests against
  `testutil.OpenControlTestDB(t)`: create/get user, session lifecycle,
  expired sweep, audit insert.
- `tenant` — `CreateTenant` then `Open` yields a usable DB; `Release`
  re-encrypts and removes plaintext; second `Open` decrypts the persisted
  data; refcount keeps a single handle.
- `auth` handlers via `httptest` against a real `Server` with
  `t.TempDir()` data dir (no store mocks, house rule §2.5): register →
  login (cookie set) → `me` → logout; bad password → 401; duplicate email
  → 409; `requireSession` rejects missing/expired cookie.

---

## 9. Definition of done

1. `go build`/`vet`/`gofmt` clean; `go test ./...` green.
2. Register→login→me→logout works end to end via `httptest`.
3. A tenant `.db.enc` is created on register and is a valid encrypted blob
   at rest (no plaintext SQLite header).
4. New env vars in §2/§5 added to `deploy/docker-compose.yml` and a
   `docs/deployment/` auth/crypto runbook note.
5. Append the `features.md` row (Implemented ✅).
