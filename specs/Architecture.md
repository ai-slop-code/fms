# FMS — Architecture Specification

> Status: **Approved (foundation)** · Scope: **cross-cutting architecture only**.
> Per-feature specs (one per row in [features.md](./features.md)) build on the
> decisions made here. This document is the single source of truth for stack,
> layout, multi-tenancy, encryption, auth, sync, build, and deployment.

---

## 1. Purpose & scope

FMS (Finance Management Service) is a self-hosted, multi-tenant personal
finance platform. It tracks income/expenses across financial products,
imports bank exports, categorizes transactions, computes net worth, scans
receipts, visualizes money flow, and produces LLM-assisted recommendations.

This spec defines **how** the system is built. It deliberately does **not**
specify individual product features — those live in their own spec files and
reference the contracts established here (data model conventions, API
conventions, sync protocol, encryption boundaries).

### 1.1 Design goals

1. **Single deployable artifact** — one Go binary embedding the compiled
   frontend, serving API + PWA on the same origin.
2. **Privacy by tenant isolation** — each user's financial data lives in its
   own encrypted SQLite database, separate from the control-plane DB.
3. **Offline-first** — the PWA is fully usable for core ledger work without a
   network, syncing via an append-only operation log when connectivity
   returns.
4. **Small, reviewable diffs** — follow `specs/AI_Agent_Coding_Style.md`. Pure
   Go, no CGO, no ORM, minimal dependencies.
5. **Operable by one person** — runs in a Podman container behind nginx, with
   scheduled file-based backups and a documented runbook.

### 1.2 Non-goals (for the foundation)

- Real-time collaborative multi-user editing of the *same* tenant data.
- Horizontal scale-out / multiple app instances sharing state. FMS is a
  single-instance, single-node service. (Designed so this can change later,
  not built for it now.)
- Zero-knowledge encryption. The operator can decrypt tenant data (see §5).

---

## 2. Technology stack

### 2.1 Backend

| Concern        | Choice                                   | Rationale |
| -------------- | ---------------------------------------- | --------- |
| Language       | Go (latest stable minor, pinned in `go.mod`) | Static binary, fast, matches house style. |
| HTTP           | `net/http` + std `http.ServeMux` (Go 1.22+ routing) | No framework; handlers are methods on `*Server`. |
| SQLite driver  | `modernc.org/sqlite` (**CGO off**)       | Pure Go, trivial cross-compile, static link. |
| DB access      | `database/sql`, hand-written SQL, `?` placeholders | No ORM (house rule §2.3). |
| Migrations     | Sequential `.up.sql` / `.down.sql` files, applied at boot | House rule §2.4. |
| Crypto         | `golang.org/x/crypto` (Argon2id), std `crypto/aes` + `crypto/cipher` (AES-256-GCM) | App-layer encryption (§5). |
| Frontend embed | std `embed.FS`                           | Single binary ships the PWA. |
| Config         | env vars via `internal/config`           | House rule §2.6. |
| Logging        | `log/slog` → ECS JSON (custom handler)   | Elastic Common Schema (§15). |
| Telemetry      | OpenTelemetry SDK + OTLP exporter → Elastic APM | Traces/metrics; one APM transaction per API call (§15). |
| Time IDs       | UTC RFC3339 strings; `int64` auto-increment IDs | House rule §2.1. |

**Dependency policy:** every new third-party dependency requires a one-line
justification in the PR and a check that no std-lib or existing equivalent
covers it. Prefer the standard library. Exception baked into the foundation:
the **OpenTelemetry Go SDK** (`go.opentelemetry.io/otel*`) is an approved
dependency — Elastic now recommends OTLP/OpenTelemetry over its classic APM
agent, and there is no std-lib equivalent for distributed tracing (§15).

### 2.2 Frontend

| Concern        | Choice                                   | Rationale |
| -------------- | ---------------------------------------- | --------- |
| Framework      | Vue 3 + `<script setup lang="ts">`       | House style; no Options API. |
| Build          | Vite                                     | Fast, outputs static assets to embed. |
| State          | Pinia (one store per domain)             | House style §3.3. |
| Routing        | `vue-router`                             | Route-level views under `views/<Domain>/`. |
| Local store    | Dexie (typed IndexedDB wrapper)          | Backs offline-first cache + outbound op queue. |
| Sync layer     | Custom op-log client (see §7)            | Full control over event-sourcing protocol. |
| PWA            | `vite-plugin-pwa` (Workbox) + custom SW logic | Installable + offline shell + background sync. |
| QR scanning    | Camera via `BarcodeDetector` API with a JS fallback library | Receipt scanning runs on-device (feature spec owns details). |
| Charts         | A lightweight charting lib (chosen in the feature spec that first needs it) | Deferred; not an architecture decision. |

### 2.3 Why these and not the alternatives (decision record)

- **Pure-Go SQLite over SQLCipher.** SQLCipher would give transparent
  page-level encryption but requires CGO, breaking static cross-compilation
  and contradicting the house style. We instead encrypt at the application
  layer (§5).
- **Operation-log sync over CRDT / LWW-only.** Each tenant spans a few of the
  owner's own devices, not collaborative editors, so a CRDT is overkill. A
  plain last-write-wins loses ledger history. An append-only op log gives us a
  full, replayable, auditable history and clean offline reconciliation (§7).
- **Dexie over RxDB.** Dexie is a thin, well-understood IndexedDB layer; we
  own the sync protocol rather than adopting RxDB's opinionated replication.

---

## 3. Repository layout

```
fms/
  backend/
    cmd/fms/main.go                 # entry point: flags/env wiring only
    internal/
      api/                          # HTTP handlers + DTOs (one file per resource)
      auth/                         # sessions, password hashing, middleware
      crypto/                       # key wrapping, file encrypt/decrypt, KDF
      tenant/                       # per-user DB lifecycle (open/decrypt/close)
      control/                      # main (control-plane) DB store: users, sessions, audit
      sync/                         # op-log apply/append, projection, pull/push
      <feature>/                    # pure feature packages (no HTTP awareness)
      store/                        # per-tenant SQL access (one file per aggregate)
      logging/                      # ECS slog.Handler
      telemetry/                    # OpenTelemetry setup + OTLP→Elastic APM
      config/                       # env-var loader
      migrate/
        control/NNNNNN_<slug>.up.sql   # control-plane DB migrations
        tenant/NNNNNN_<slug>.up.sql    # per-tenant DB migrations
      testutil/                     # OpenTestDB, fixtures, fakes
    web/embed.go                    # //go:embed of built frontend assets
    go.mod
  frontend/
    src/
      api/                          # typed HTTP client; all network calls here
      sync/                         # op-log client, outbox, reconciliation
      db/                           # Dexie schema + local repositories
      components/ui/                # reusable design-system primitives
      composables/                  # use*-prefixed shared logic
      router/
      stores/                       # one Pinia store per domain
      views/<Domain>/               # route-level views + co-located children
      assets/                       # global tokens, fonts
      sw/                           # service worker registration + sync hooks
    package.json
  deploy/                           # Containerfile, compose, nginx, systemd
  docs/                             # operator runbooks (deploy, backup, restore)
  specs/                            # product + engineering specs (this folder)
  e2e/                              # Playwright tests
  Makefile
  README.md
```

**Import direction rules (enforced by review):**

- `internal/api` may import `internal/{auth,tenant,sync,store,<feature>,control}`.
- `internal/store`, `internal/<feature>`, `internal/sync` **must not** import
  `internal/api`. HTTP stays at the edge.
- `internal/crypto` imports nothing from the rest of `internal/`.
- `cmd/fms/main.go` contains `main()` + wiring only; no business logic.

---

## 4. Multi-tenancy & data model

FMS uses a **two-tier database model**.

### 4.1 Control-plane database (`control.db`)

A single, unencrypted SQLite file holding only non-financial control data:

- `users` — id, email/username, password hash (Argon2id), wrapped per-user
  data-encryption key (see §5), status, timestamps.
- `sessions` — opaque session tokens, user id, device id, created/expiry,
  last-seen.
- `devices` — registered devices per user (for sync cursors).
- `audit_log` — privileged control-plane actions (login, key rotation, tenant
  create/delete).

The control DB never stores transactions, amounts, balances, or any tenant
financial content.

### 4.2 Per-tenant database (`tenants/<user_id>.db.enc`)

One SQLite database **per user**, encrypted at rest as a whole file (§5). It
holds *all* of that user's financial domain data plus the sync substrate:

- Domain projections: `products`, `transactions`, `categories`,
  `categorization_rules`, `receipts`, `receipt_items`, `trips`,
  `net_worth_items`, `subscriptions`, … (each owned by its feature spec).
- Sync substrate: `op_log`, `sync_cursors` (see §7).

**Lifecycle:** on login the file is decrypted to a working path readable only
by the service user; the in-memory data-encryption key is held in the
server-side session. On logout or session expiry/idle-timeout the working file
is re-encrypted and the plaintext copy securely removed. Concurrent requests
for the same tenant share one open `*sql.DB` handle guarded by the
`internal/tenant` manager (reference-counted; closed + re-encrypted when the
last session for that tenant ends).

### 4.3 Conventions (apply to both tiers)

- Money: `*_cents INTEGER NOT NULL`; currency is a separate `TEXT` column.
- Timestamps: `TEXT NOT NULL`, RFC3339 UTC; default
  `strftime('%Y-%m-%dT%H:%M:%SZ','now')`.
- Booleans: `INTEGER` (0/1).
- IDs: `INTEGER PRIMARY KEY` (auto-increment) **plus** a `uuid TEXT` for any
  row that participates in offline sync, because offline clients must mint
  stable IDs before the server assigns the integer key (see §7.3).
- `ON DELETE`: `CASCADE` for parent-owned rows, `SET NULL` for cross-aggregate
  references. Sync-tracked entities are **soft-deleted** (tombstones), never
  hard-deleted, so deletions replicate.
- Index every column used in a hot `WHERE`.

---

## 5. Encryption & key management

**Model: app-layer whole-file encryption, operator-recoverable keys.**

### 5.1 Keys

- **Master Key Encryption Key (KEK)** — 256-bit, provided to the process via
  env/secret (`FMS_MASTER_KEY`, base64). Never written to disk, logs, or audit
  entries. The process refuses to boot without it.
- **Per-tenant Data Encryption Key (DEK)** — 256-bit, randomly generated at
  user creation. Stored in `control.db` **wrapped** (encrypted) by the master
  KEK using AES-256-GCM. The plaintext DEK exists only in memory while a
  session is active.

This makes tenant data **operator-recoverable**: with the master key, the
operator can unwrap any DEK and decrypt any tenant DB. This is an accepted
trade-off (chosen over zero-knowledge) so the owner can recover data if a user
forgets their password. A user password reset re-wraps the existing DEK; it
does **not** destroy data.

### 5.2 At-rest file encryption

- The tenant DB file is encrypted as **AES-256-GCM in fixed-size chunks** (so
  large files don't need to fit a single GCM nonce/message), with a random
  per-file salt/nonce scheme and an authentication tag per chunk. Format and
  chunking parameters are owned by `internal/crypto` and versioned via a
  header magic + version byte for forward compatibility.
- Decryption target is a working directory on a **tmpfs-backed volume** where
  available, falling back to the data volume with `0600` perms owned by the
  service user. The plaintext file is removed (and the handle closed) on
  tenant close.

### 5.3 Password hashing

- Login passwords hashed with **Argon2id** (tuned params in `internal/crypto`,
  surfaced via config). Never store or log plaintext passwords.

### 5.4 Threat model (explicit)

- Protects against: theft of the data volume / backups at rest (files are
  encrypted; master key lives only in the runtime secret).
- Does **not** protect against: a compromised running process (plaintext DEKs
  and decrypted working files are reachable in memory/tmpfs during a session),
  nor a leaked master key. Operator security of the host + secret is assumed.

---

## 6. Authentication & sessions

- **Server-side opaque sessions.** On login: verify Argon2id hash → unwrap DEK
  with master KEK → open/decrypt the tenant DB → store DEK + tenant handle ref
  in server-side session state → return an opaque, `HttpOnly`, `Secure`,
  `SameSite=Strict` cookie. The cookie carries no secret material beyond the
  random session id.
- Sessions have an absolute expiry and an idle timeout; on idle/expiry the
  tenant DB is re-encrypted and closed.
- **Revocation** is immediate (delete the session row).
- **Device registration:** each session is bound to a `device_id` so the sync
  layer can track per-device cursors (§7).
- Middleware `requireSession` resolves the session, attaches the tenant handle
  + DEK context to the request, and rejects unauthenticated calls with `401`.
- Tenant scope keys (`user_id`) are **always** derived from the session, never
  read from the request body or query.
- Multi-user registration is supported from day one; the first registered user
  may be designated the operator/admin via config.

---

## 7. Offline-first synchronization

**Model: event-sourcing via an append-only operation log, server-authoritative
ordering, projections on both ends.**

### 7.1 Concept

Every mutating change to sync-tracked domain data is expressed as an
**operation** appended to a per-tenant `op_log`. Operations are the source of
truth; the readable domain tables (`transactions`, `products`, …) are
**projections** built by applying ops in order. Both the server and each
client maintain the same projections.

### 7.2 Operation record

Stored in the tenant `op_log` table; same shape on the client outbox:

| Field          | Type   | Notes |
| -------------- | ------ | ----- |
| `seq`          | int64  | **Server-assigned** monotonic sequence (authoritative order). Null until accepted. |
| `op_id`        | TEXT   | UUID minted by the client; idempotency key. |
| `device_id`    | TEXT   | Originating device. |
| `hlc`          | TEXT   | Hybrid logical clock timestamp for deterministic tie-breaking before `seq` exists. |
| `entity_kind`  | TEXT   | e.g. `transaction`, `product`, `category`. |
| `entity_uuid`  | TEXT   | Stable UUID of the target entity (client-minted at create). |
| `op_type`      | TEXT   | `create` \| `update` \| `delete`. |
| `payload`      | TEXT   | JSON of changed fields only (partial for updates). |
| `created_at`   | TEXT   | RFC3339 UTC. |

### 7.3 Protocol

- **Push** — `POST /api/sync/push` with a batch of locally-queued ops. The
  server validates each op against domain invariants, assigns the next `seq`,
  appends to `op_log`, applies it to the projection, and returns per-op results
  (`accepted` with assigned `seq`, or `rejected` with a reason). `op_id`
  guarantees idempotency on retry.
- **Pull** — `GET /api/sync/pull?since=<seq>` returns all ops with
  `seq > since`, letting the client fast-forward its projection. Cursor stored
  in `sync_cursors` per device.
- **Ordering & conflicts** — the server's `seq` is the canonical order.
  Concurrent edits to the same entity are resolved by **field-level
  last-writer-wins** keyed on `(hlc, device_id)`; because updates carry only
  changed fields, independent field edits merge cleanly. Genuinely conflicting
  edits to the *same field* keep the LWW winner and are surfaced to the user as
  a flagged conflict rather than silently dropped.
- **Deletes** are tombstone ops; projections mark rows deleted so the deletion
  replicates and can't be resurrected by a late update.
- **Invariant rejection** — ledger/domain invariants (validated server-side at
  apply time) can reject an op; the client receives the reason and surfaces it,
  rolling that op out of its local projection.

### 7.4 Offline capability boundary

- **Offline read + write:** view/add/edit transactions, products, categories,
  categorization, trip expenses. All produce ops queued in the Dexie outbox.
- **Online-only:** CSV/XLS import, receipt QR → Finančná Správa lookup, LLM
  recommendations, Sankey/statistics recomputation, external net-worth
  valuations. These call dedicated endpoints (not the op log) and may *emit*
  ops server-side once complete.

### 7.5 On-device data at rest

Local cache + outbox live in **plaintext IndexedDB**, protected by the device
lock and the app session. No client-side encryption key is maintained (a PWA
has no reliable OS keychain). This is an accepted trade-off for usability.

---

## 8. API conventions

- JSON over HTTPS, single origin with the PWA. Base path `/api/`.
- One handler per route, `<verb><Resource>`, methods on `*Server`.
- Request bodies decode into a small struct next to the handler; required
  fields validated explicitly.
- All responses go through shared `WriteJSON(w, status, payload)` /
  `WriteError(w, status, msg)`; never write to `w` directly except when
  streaming a binary file (e.g. an export download).
- Client errors → `4xx` with a specific message; unexpected errors → `500`
  with a generic message (details logged, not returned).
- Privileged actions are audited **before** the long-running write.
- Versioning: paths are unversioned for now; breaking changes get a new path
  segment if/when external clients appear.

---

## 9. Frontend architecture

- `<script setup lang="ts">` everywhere, strict TypeScript, `@/` alias.
- All network calls go through a single `api()` helper in `src/api/http.ts`
  (auth, base URL, error shape); per-domain typed wrappers in `src/api/*.ts`.
- **Reads come from the local Dexie projection, not the network**, so the UI
  works offline and stays fast. The sync layer (`src/sync/`) keeps Dexie in
  step with the server via §7.
- **Writes** are optimistic: append an op to the Dexie outbox + apply it to the
  local projection immediately, then the sync layer pushes it. Rejections roll
  the local projection back and surface a toast.
- One Pinia store per domain; stores read/write Dexie and observe sync state,
  not raw HTTP.
- UI primitives in `components/ui/` are the only styled components imported by
  views. No inline styles, no magic colours/spacing — CSS custom properties
  only.

---

## 10. Build & single-binary packaging

- `frontend` builds with Vite to `frontend/dist`.
- The build copies/embeds `frontend/dist` into the Go binary via
  `backend/web/embed.go` (`//go:embed`). The binary serves static assets at
  `/` and the API at `/api/`, falling back to `index.html` for client-side
  routes (SPA history fallback).
- `Makefile` targets: `make dev`, `make build` (frontend then backend),
  `make test`, `make migrate`, `make seed`, `make lint`.
- Output: one statically-linked, CGO-free binary per target platform.

---

## 11. Deployment

- **Runtime:** the binary runs in a **Podman** container, listening on a local
  port. **nginx** in front terminates TLS and reverse-proxies to it. Same
  origin for API + PWA.
- **Persistence:** a single mounted volume (`/data`) holds:
  - `control.db`
  - `tenants/<user_id>.db.enc` (encrypted per-tenant DBs)
  - uploaded files (bank exports, receipt images) — encrypted at rest with the
    same scheme as tenant DBs where they contain financial content.
  - a tmpfs-backed working dir for decrypted sessions where available.
- **Secrets:** `FMS_MASTER_KEY` and other secrets are injected as env/secret at
  container start, never baked into the image.
- **Backups:** scheduled file-level snapshots of `control.db` + all
  `*.db.enc` + uploaded files. Because tenant DBs are encrypted blobs and only
  written on tenant close, a copy-while-idle snapshot is acceptable; tenants
  with an open session at snapshot time are flushed (re-encrypted) first or
  skipped and retried. Backup/restore steps documented under `docs/`.
- `deploy/` holds the `Containerfile`, compose file, nginx site config, and
  optional systemd unit. SQLite runs in WAL mode.

---

## 12. Configuration & secrets

All runtime config is read from environment variables in
`backend/internal/config/config.go`. Adding a knob means: (1) add the env var
with a sensible default, (2) surface it in the compose file / systemd unit,
(3) document it in the relevant `docs/deployment/` runbook.

Required-at-boot (fatal if missing): `FMS_MASTER_KEY`. `config.Load()`
validates and returns a single error listing every missing required key.

Initial known config surface (extended per feature):

| Env var                | Default      | Purpose |
| ---------------------- | ------------ | ------- |
| `FMS_LISTEN_ADDR`      | `:8080`      | Bind address behind nginx. |
| `FMS_DATA_DIR`         | `/data`      | Persistent volume root. |
| `FMS_MASTER_KEY`       | *(required)* | base64 256-bit master KEK. |
| `FMS_SESSION_IDLE`     | `30m`        | Idle timeout → re-encrypt + close tenant. |
| `FMS_SESSION_MAX`      | `12h`        | Absolute session lifetime. |
| `FMS_LLM_BASE_URL`     | *(unset)*    | OpenAI-compatible endpoint (feature #8). |
| `FMS_LLM_API_KEY`      | *(unset)*    | Key for the above. |
| `FMS_LLM_ANONYMIZE`    | `true`       | Aggregate/anonymize before sending to LLM. |
| `FMS_LOG_LEVEL`        | `info`       | slog level. |
| `FMS_LOG_FORMAT`       | `ecs`        | Log format: `ecs` (ECS JSON, prod) or `text` (dev). |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | *(unset)* | Elastic APM Server OTLP endpoint; unset ⇒ telemetry disabled. |
| `OTEL_EXPORTER_OTLP_HEADERS`  | *(unset)* | Auth header for APM, e.g. `Authorization=ApiKey <key>` or secret token. |
| `OTEL_SERVICE_NAME`           | `fms`     | Service name reported to APM. |
| `OTEL_TRACES_SAMPLER`         | `parentbased_always_on` | Trace sampling strategy. |
| `OTEL_TRACES_SAMPLER_ARG`     | `1.0`     | Sampling ratio when a ratio sampler is selected. |

---

## 13. External integrations

- **Finančná Správa eKasa** (receipt lookup): server-side POST to
  `https://ekasa.financnasprava.sk/mdu/api/v1/opd/receipt/find` with
  `{"receiptId": "..."}`. Always called from the backend (never the browser)
  so the response can be normalized, stored, and rate-limited. Details owned by
  the receipt-scanning feature spec.
- **LLM recommendations:** pluggable, OpenAI-compatible provider via
  `FMS_LLM_BASE_URL` / `FMS_LLM_API_KEY`. When `FMS_LLM_ANONYMIZE=true`,
  payloads are aggregated/anonymized server-side before leaving the host.
  Details owned by the recommendations feature spec.

---

## 14. Testing strategy

- **Backend:** std `testing`. Table-driven tests for pure functions; `t.Run`
  flows for stateful paths. HTTP handlers tested via `httptest` against a real
  `Server` with a real (encrypted) tenant store from
  `testutil.OpenTestDB(t)` — **no store mocks**. Crypto round-trip and sync
  apply/replay determinism get dedicated tests. `t.TempDir()` for all FS work.
- **Sync:** property/replay tests asserting that applying an op set in
  different valid orders converges to the same projection, and that idempotent
  re-push is a no-op.
- **Frontend:** `vitest` + `@vue/test-utils`; mock `@/api/http`. Sync/outbox
  logic gets unit tests against an in-memory Dexie. Test user-visible behaviour.
- **E2E:** Playwright in `e2e/`, including an offline scenario (go offline →
  mutate → reconnect → assert convergence).

---

## 15. Observability (logging, tracing, metrics) & audit

FMS targets the **Elastic Stack 9.4**. All telemetry is shaped to land cleanly
in Elasticsearch / Kibana / Elastic APM.

### 15.1 Logging (ECS)

- **ECS-compatible structured logging.** Logs are emitted as JSON conforming
  to the **Elastic Common Schema (ECS)** version bundled with Elastic Stack
  9.4 (`ecs.version` pinned, e.g. `9.0.0` — confirm against the 9.4 release at
  implementation time). Implemented with a thin custom `slog.Handler` wrapping
  `slog.JSONHandler` in `internal/logging` (no extra dependency); it maps
  `log/slog` records to ECS field names. Minimum field set on every line:
  - `@timestamp` (RFC3339 UTC), `log.level`, `message`, `ecs.version`
  - `service.name` = `fms`, `service.version` from the build
  - `error.message` / `error.stack_trace` when logging an error
  - request-scoped: `http.request.method`, `url.path`,
    `http.response.status_code`, `event.duration`, `user.id` (tenant),
    `event.action` (audited actions)
  - **trace correlation:** `trace.id`, `transaction.id`, `span.id` pulled
    from the active OpenTelemetry context (see §15.2) so logs and APM traces
    cross-link in Kibana.
  Non-ECS custom fields are nested under `labels.*`.
- **Format selectable** via `FMS_LOG_FORMAT` (`ecs` default in prod; `text`
  for local dev). Level via `FMS_LOG_LEVEL`.
- Log the *presence* of secrets, never values. No amounts, descriptions,
  passwords, keys, or DEKs ever appear in logs.

### 15.2 Distributed tracing & metrics (OpenTelemetry → Elastic APM)

- **Instrumentation** uses the **OpenTelemetry Go SDK** with an **OTLP
  exporter** pointed at the **Elastic APM Server** (which natively ingests
  OTLP in Stack 9.4). Wiring lives in `internal/telemetry`; `cmd/fms/main.go`
  initializes the `TracerProvider` / `MeterProvider` and registers shutdown.
- **One APM transaction per API call.** The HTTP mux is wrapped with the
  OpenTelemetry `otelhttp` handler so **every `/api/` request becomes a root
  span (an APM “transaction”)** named `<METHOD> <route>`, carrying
  `http.*` attributes, the tenant `user.id`, and outcome/status. Handlers do
  **not** create transactions manually — they inherit the request span and add
  child spans only for meaningful sub-work.
- **Child spans** are added at boundaries that matter for latency: per-tenant
  DB open/decrypt, SQL queries on hot paths, `sync` push/pull apply loops, and
  outbound calls (Finančná Správa eKasa, the LLM provider). Outbound HTTP uses
  an `otelhttp`-instrumented client so context propagates.
- **Metrics** (request rate/latency/error counters, sync queue depth, tenant
  open-DB count) are exported over the same OTLP channel.
- **Sampling** is configurable (parent-based, ratio via
  `OTEL_TRACES_SAMPLER` / `OTEL_TRACES_SAMPLER_ARG`); default head sampling at
  100% for a single-user deployment, tunable down later.
- **Privacy:** span attributes follow the same rule as logs — never attach
  amounts, descriptions, secrets, or PII. Route templates (not raw values) are
  used in span names so high-cardinality / sensitive data stays out of APM.
- Telemetry is **opt-out**: if `OTEL_EXPORTER_OTLP_ENDPOINT` is unset, the
  exporter is a no-op and the app runs without APM.

### 15.3 Audit

- Control-plane audit log for login, key rotation/re-wrap, tenant
  create/delete. Per-tenant financial mutations are inherently audited by the
  immutable `op_log`. Audit entries use the ECS shape (`event.kind: event`,
  `event.action`, `event.outcome`) and carry the same `trace.id` for
  cross-linking.

---

## 16. Open questions / deferred decisions

These are intentionally **not** decided here and belong to later specs:

1. Charting library selection (deferred to first feature needing charts).
2. Exact `op_log` payload schema per entity (each feature spec defines its
   entity ops).
3. Receipt image storage format & thumbnailing.
4. CSV/XLS parser plug-in interface for multiple bank formats (own spec).
5. Conflict-surfacing UX (how flagged sync conflicts are presented to the
   user).
6. Rate-limiting / abuse protection on auth and external-API endpoints.
7. Key rotation procedure for `FMS_MASTER_KEY` (re-wrap all DEKs).

---

## 17. Compliance with house style

This architecture conforms to `specs/AI_Agent_Coding_Style.md`: pure-Go
CGO-off SQLite, no ORM, one-file-per-aggregate stores, sequential migrations,
env-based config that refuses to boot without required secrets, secrets never
logged, HTTP kept at the edge, and tests co-located with code. The one
deliberate extension is the **two-tier DB model + per-tenant migrations**
(`internal/migrate/{control,tenant}/`), required by multi-tenancy.
