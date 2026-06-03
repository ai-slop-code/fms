# 01 — Application Skeleton

> Status: **Draft (for review)** · Track: **Foundation** · Depends on: _nothing_
> (first spec). Establishes the runnable Go service that every later spec
> builds on. Implements only cross-cutting plumbing — **no business
> domain**. References: [Architecture.md](./Architecture.md),
> [AI_Agent_Coding_Style.md](./AI_Agent_Coding_Style.md).

---

## 1. Purpose & scope

Stand up the single Go binary that serves the API and (later) the embedded
PWA, with the shared primitives every subsequent feature reuses: HTTP server,
config loader, structured logging, telemetry, migration runner, JSON
response helpers, and a health endpoint.

### 1.1 In scope

- Go module + repository layout (`backend/`).
- `cmd/fms/main.go` — wiring + `main()` only.
- `internal/config` — env-var loader with validation.
- `internal/logging` — `log/slog` ECS JSON handler.
- Telemetry bootstrap — OpenTelemetry SDK + `otelhttp` middleware.
- `internal/api` — `*Server`, `http.ServeMux` router, `WriteJSON` /
  `WriteError`, `requestID`, panic-recovery middleware.
- `internal/migrate` — generic migration runner (applies `.up.sql` in
  order, records applied versions), used by both DB tiers later.
- `web/embed.go` — `//go:embed` stub serving a placeholder until
  [04-frontend-shell.md](./04-frontend-shell.md) ships real assets.
- `GET /healthz` and `GET /readyz`.
- `Makefile` targets and a minimal `go test ./...` smoke test.

### 1.2 Out of scope (owned by later specs)

- Any database **schema** (tables) — only the *runner* is built here.
- Auth, sessions, tenants, crypto → [02](./02-auth-and-tenancy.md).
- Sync → [03](./03-sync-substrate.md). Frontend → [04](./04-frontend-shell.md).

---

## 2. Repository layout created by this spec

```
backend/
  go.mod
  cmd/fms/main.go
  internal/
    api/
      server.go            # Server struct, New(), Routes()
      respond.go           # WriteJSON, WriteError, error envelope
      middleware.go        # requestID, recoverPanic, otelhttp wrap
      health.go            # healthz / readyz handlers
      server_test.go
    config/
      config.go
      config_test.go
    logging/
      ecs.go               # slog.Handler emitting ECS JSON
      ecs_test.go
    telemetry/
      otel.go              # tracer/meter provider setup + shutdown
    migrate/
      runner.go            # Apply(db, fs.FS) ordered .up.sql applier
      runner_test.go
  web/
    embed.go               # //go:embed placeholder
Makefile
```

`go.mod` module path: `github.com/<owner>/fms/backend` (owner filled at
implementation). Pin `go 1.25` (or current stable minor).

---

## 3. Configuration (`internal/config`)

`config.Load() (*Config, error)` reads env vars. Production **refuses to
boot** if a required secret is missing — `Load` returns an error listing
**every** missing key.

| Env var | Required | Default | Notes |
| --- | --- | --- | --- |
| `FMS_ENV` | no | `development` | `development` \| `production`. |
| `FMS_HTTP_ADDR` | no | `:8080` | Listen address. |
| `FMS_DATA_DIR` | no | `./data` | Root for `control.db`, `tenants/`, working dir. |
| `FMS_MASTER_KEY` | **prod only** | — | base64 32-byte KEK. Validated in [02](./02-auth-and-tenancy.md); presence checked here. |
| `FMS_LOG_LEVEL` | no | `info` | `debug`\|`info`\|`warn`\|`error`. |
| `FMS_OTEL_EXPORTER_OTLP_ENDPOINT` | no | _empty_ | When empty, telemetry uses a no-op exporter. |
| `FMS_OTEL_SERVICE_NAME` | no | `fms` | Resource attribute. |
| `FMS_IDLE_TIMEOUT` | no | `15m` | Session/tenant idle close (consumed in [02](./02-auth-and-tenancy.md)). |

Rules:
- One typed field per var; parse durations/ints in `Load`, never at use
  site.
- In `development`, `FMS_MASTER_KEY` may be absent — a fixed insecure dev
  key is used **and a `warn` is logged**.
- Add a config knob ⇒ also update `deploy/docker-compose.yml` and the
  relevant runbook (house rule §2.6) — tracked as DoD items.

---

## 4. Logging (`internal/logging`)

- `logging.New(level slog.Level, env string) *slog.Logger` returns a logger
  backed by a custom `slog.Handler` emitting **one JSON object per line**
  using ECS field names: `@timestamp`, `log.level`, `message`,
  `error.message`, `service.name`, `event.action`, `user.id`,
  `http.request.method`, `http.response.status_code`, `url.path`,
  `trace.id`, `span.id`.
- Non-ECS custom attributes are nested under `labels.*`.
- In `development`, a human-readable text handler is allowed instead.
- Never log secrets — log presence only (`"loaded master key"`).
- `trace.id`/`span.id` are pulled from the request context span when
  present (set by §6 middleware).

---

## 5. Telemetry (`internal/telemetry`)

- `telemetry.Setup(ctx, cfg) (shutdown func(context.Context) error, err
  error)` configures the OTel `TracerProvider` + `MeterProvider` with an
  OTLP exporter when `FMS_OTEL_EXPORTER_OTLP_ENDPOINT` is set, else a no-op.
- Resource attributes: `service.name`, `service.version` (from build
  info), `deployment.environment` = `FMS_ENV`.
- `main()` defers `shutdown`.
- Span/PII rule: never put amounts, IBANs, emails, or secrets in span
  names/attributes; use route templates (Architecture §15, §2.2).

---

## 6. HTTP layer (`internal/api`)

### 6.1 Server

```go
type Server struct {
    Cfg    *config.Config
    Log    *slog.Logger
    // DBs, stores, tenant manager added by later specs.
}

func New(cfg *config.Config, log *slog.Logger) *Server
func (s *Server) Routes() http.Handler   // builds the ServeMux + middleware
```

- Router: std `http.ServeMux` with Go 1.22+ method+pattern routes
  (`s.mux.HandleFunc("GET /healthz", ...)`).
- Global middleware order (outermost → innermost):
  `recoverPanic → requestID → otelhttp → logRequest`.
- `otelhttp.NewHandler` wraps the mux so **every** `/api/` request is one
  transaction (Architecture §2.2) — handlers add child spans only.

### 6.2 Response helpers (`respond.go`)

```go
func WriteJSON(w http.ResponseWriter, status int, payload any)
func WriteError(w http.ResponseWriter, status int, msg string)
```

- Error envelope: `{"error": {"message": "...", "request_id": "..."}}`.
- `4xx` carries a specific client message; `5xx` returns a **generic**
  message while the detailed error is logged (Architecture §8).
- Handlers never write to `w` directly except binary streaming.

### 6.3 Middleware

- `requestID` — generate/propagate `X-Request-Id`; store in context; echo
  in responses and the error envelope.
- `recoverPanic` — recover, log at `error` with stack, `WriteError(w, 500,
  "internal error")`.
- `logRequest` — emit one ECS access log per request with method, path
  template, status, duration, `trace.id`.

### 6.4 Health

- `GET /healthz` → `200 {"status":"ok"}` (liveness; no dependencies).
- `GET /readyz` → checks the migration runner has completed and (later)
  control DB is reachable; `503` otherwise.

---

## 7. Migration runner (`internal/migrate`)

Generic, tier-agnostic; the **schemas** live in later specs.

```go
func Apply(ctx context.Context, db *sql.DB, files fs.FS) (applied int, err error)
```

- Reads `*.up.sql` from the provided `fs.FS`, sorts by the leading
  `NNNNNN` numeric prefix, applies any not yet recorded in a
  `schema_migrations(version TEXT PRIMARY KEY, applied_at TEXT)` table.
- Each file runs in its own transaction; a failure aborts that file and
  returns an error (no partial version recorded).
- `.down.sql` files exist but are **not** auto-applied (manual/ops only).
- Never edits a shipped migration (house rule §2.4); callers add new files.

---

## 8. Frontend embed (`web/embed.go`)

- `//go:embed all:dist` with a checked-in placeholder `dist/index.html`
  ("FMS — frontend not built") so `go build` works before [04](./04-frontend-shell.md).
- `web.Handler() http.Handler` serves static assets with SPA history
  fallback to `index.html`. Mounted at `/` by the server **after** `/api/`
  and `/healthz` routes.

---

## 9. `cmd/fms/main.go`

Wiring only:
1. `config.Load()` → fatal on error (log every missing key).
2. `logging.New(...)`.
3. `telemetry.Setup(...)` → `defer shutdown`.
4. `migrate` runner invoked for control DB **stub** dir (real schema in
   [02](./02-auth-and-tenancy.md); here it just proves the runner works on
   an empty embedded FS).
5. `api.New(...).Routes()` → `http.Server` with sane timeouts
   (`ReadHeaderTimeout`, etc.).
6. Graceful shutdown on `SIGINT`/`SIGTERM`.

No business logic in `main()`.

---

## 10. Makefile targets

| Target | Action |
| --- | --- |
| `make dev` | `go run ./cmd/fms` with dev env. |
| `make build` | (later: frontend) then `CGO_ENABLED=0 go build ./cmd/fms`. |
| `make test` | `go test ./...`. |
| `make lint` | `go vet ./...` + `gofmt -l`. |
| `make migrate` | placeholder (wired in [02](./02-auth-and-tenancy.md)). |

---

## 11. Tests

- `config_test.go` — table-driven: missing required prod secret → error
  lists keys; defaults applied; duration parsing.
- `ecs_test.go` — a log record marshals to expected ECS keys; secrets not
  present.
- `runner_test.go` — applies ordered migrations against in-memory
  `modernc.org/sqlite`; idempotent re-run applies nothing; failing SQL
  records no version.
- `server_test.go` — `httptest`: `/healthz` 200; unknown route 404 JSON
  envelope; panic route recovered as 500 generic; `X-Request-Id` echoed.

---

## 12. Definition of done

1. `go build ./...` and `go vet ./...` clean; `gofmt` clean.
2. `go test ./...` green (tests in §11).
3. Binary boots, serves `/healthz`, placeholder frontend at `/`.
4. `deploy/docker-compose.yml` skeleton + a `docs/deployment/` stub list
   the env vars from §3.
5. Append the `features.md` row for this spec (Implemented ✅).
