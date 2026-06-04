# Deployment — environment variables

The FMS binary is configured entirely through environment variables, read once
at startup by `backend/internal/config`. In `production` the service refuses to
boot if a required secret is missing.

| Env var | Required | Default | Notes |
| --- | --- | --- | --- |
| `FMS_ENV` | no | `development` | `development` \| `production`. |
| `FMS_HTTP_ADDR` | no | `:8080` | Listen address. |
| `FMS_DATA_DIR` | no | `./data` | Root for `control.db`, tenants, working dir. |
| `FMS_MASTER_KEY` | **prod only** | — | base64 32-byte KEK. Never logged. |
| `FMS_LOG_LEVEL` | no | `info` | `debug` \| `info` \| `warn` \| `error`. |
| `FMS_OTEL_EXPORTER_OTLP_ENDPOINT` | no | _empty_ | When empty, telemetry is a no-op. |
| `FMS_OTEL_SERVICE_NAME` | no | `fms` | Resource attribute. |
| `FMS_IDLE_TIMEOUT` | no | `15m` | Session/tenant idle close (consumed in 02). |
| `FMS_IMPORT_MAX_UPLOAD_BYTES` | no | `10485760` | Max upload size in bytes for one transaction import file. |
| `FMS_IMPORT_FILE_RETENTION` | no | `168h` | Retention for encrypted uploaded import files before purge. |
| `FMS_IMPORT_HISTORY_RETENTION` | no | `4320h` | Retention for import-run metadata/history; must be >= file retention. |
| `FMS_SESSION_TTL` | no | `720h` | Absolute session expiry. |
| `FMS_ARGON2_MEMORY_KIB` | no | `65536` | Argon2id memory cost (KiB). |
| `FMS_ARGON2_ITERATIONS` | no | `3` | Argon2id time cost. |
| `FMS_ARGON2_PARALLELISM` | no | `2` | Argon2id parallelism. |
| `FMS_PASSWORD_MIN_LENGTH` | no | `10` | Minimum registration password length. |
| `FMS_FIRST_USER_IS_OPERATOR` | no | `true` | First registered user becomes `operator`. |

See `deploy/docker-compose.yml` for a runnable skeleton. A `Containerfile` and
nginx site config are added by later deployment work.

## Auth & crypto runbook (02-auth-and-tenancy)

- **Master key.** `FMS_MASTER_KEY` is a base64-encoded 32-byte KEK. It wraps each
  user's per-tenant data-encryption key (DEK) stored in `control.db`, and is
  required to decrypt any tenant database. Keep it in the runtime secret store
  only — it is never written to disk, logs or audit entries, and the process
  refuses to boot in production without a valid 32-byte key.
- **Two-tier storage.** `control.db` (unencrypted: users, sessions, devices,
  audit) plus one encrypted `tenants/<user_id>.db.enc` per user. Tenant DBs are
  AES-256-GCM chunked-encrypted at rest and only ever decrypted to
  `<FMS_DATA_DIR>/work/<user_id>.db` (mode `0600`) while a session is active;
  the plaintext copy is re-encrypted and removed on logout/idle.
- **Backups.** Snapshot `control.db` via the SQLite backup API. The
  `*.db.enc` tenant files are inert encrypted blobs — back them up as plain
  files, but flush (log out) any open tenant first so its working copy is
  re-encrypted.
- **Import retention.** Uploaded transaction files are stored encrypted under
  the tenant data tree and purged after `FMS_IMPORT_FILE_RETENTION` (default 7
  days). Import preview/history metadata survives longer, until
  `FMS_IMPORT_HISTORY_RETENTION` (default 180 days), so support can still trace
  prior import decisions after the raw file is gone.
- **Argon2id tuning.** Raise `FMS_ARGON2_MEMORY_KIB`/`FMS_ARGON2_ITERATIONS` for
  stronger hashing on capable hosts; existing hashes embed their own parameters,
  so changes apply to new/changed passwords without breaking old ones.
- **Password reset** re-wraps the existing DEK; tenant data is preserved.
