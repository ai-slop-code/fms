# 03 — Sync Substrate (Op-Log)

> Status: **Draft (for review)** · Track: **Foundation** · Depends on:
> [01](./01-app-skeleton.md), [02](./02-auth-and-tenancy.md). Implements the
> append-only operation log, push/pull endpoints, server-side projection
> apply framework, and the client outbox/reconciliation contract.
> References: Architecture §7, §8, §9.

---

## 1. Purpose & scope

Provide the event-sourcing backbone every offline-capable domain feature
plugs into. Domain specs ([05](./05-products-and-ledger.md),
[06](./06-loans-and-mortgages.md)) register **entity appliers**; this spec
owns the generic op-log, ordering, idempotency, tombstones, and the
`/api/sync/{push,pull}` transport — **not** any concrete entity.

### 1.1 In scope

- Tenant migrations for `op_log` + `sync_cursors`.
- `internal/sync` — op record types, `Applier` registry, `Push`, `Pull`,
  HLC helper, projection-apply transaction wrapper.
- `POST /api/sync/push`, `GET /api/sync/pull?since=<seq>` handlers.
- Client contract: Dexie schema (`outbox`, `meta`) + reconciliation
  algorithm (described for [04](./04-frontend-shell.md) to implement).

### 1.2 Out of scope

- Concrete entity kinds/payloads (`product`, `transaction`, …) — defined
  by their feature specs, which **register** appliers here.
- The Vue/Pinia store code → [04](./04-frontend-shell.md) and feature specs.

---

## 2. Tenant migrations (`internal/migrate/tenant`)

`000002_sync.up.sql` (+ `.down.sql`):

```sql
CREATE TABLE op_log (
  seq         INTEGER PRIMARY KEY AUTOINCREMENT, -- server-assigned order
  op_id       TEXT NOT NULL UNIQUE,              -- client UUID, idempotency key
  device_uuid TEXT NOT NULL,
  hlc         TEXT NOT NULL,                     -- hybrid logical clock
  entity_kind TEXT NOT NULL,
  entity_uuid TEXT NOT NULL,
  op_type     TEXT NOT NULL,                     -- 'create' | 'update' | 'delete'
  payload     TEXT NOT NULL,                     -- JSON (partial for update)
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_oplog_entity ON op_log(entity_kind, entity_uuid);

CREATE TABLE sync_cursors (
  device_uuid TEXT PRIMARY KEY,
  last_seq    INTEGER NOT NULL DEFAULT 0,
  updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
```

`seq` is the canonical total order (Architecture §7.2). `op_id` makes push
idempotent on retry.

---

## 3. Op record & HLC (`internal/sync`)

```go
type Op struct {
    Seq        int64           // 0 until accepted
    OpID       string          // client UUID
    DeviceUUID string
    HLC        string
    EntityKind string
    EntityUUID string
    OpType     string          // create | update | delete
    Payload    json.RawMessage // changed fields only
    CreatedAt  string
}
```

- **HLC** (`internal/sync/hlc.go`): `wallMillis-counter-nodeID`; used for
  deterministic tie-breaking before `seq` exists (Architecture §7.2).
- Op types: `create`, `update` (partial payload), `delete` (tombstone —
  payload may be empty; the entity is marked deleted, never hard-removed,
  Architecture §7.3).

---

## 4. Applier registry

Domain features implement and register an `Applier` per entity kind. This
keeps `internal/sync` free of domain knowledge (import-direction rules,
Architecture §3).

```go
type ApplyCtx struct {
    Tx     *sql.Tx
    UserID int64
}

type Applier interface {
    Kind() string
    // Validate domain invariants for this op against current projection,
    // then mutate the projection table(s). Return a rejection error to
    // refuse the op (surfaced to client).
    Apply(ctx context.Context, ac ApplyCtx, op Op) error
}

type Registry struct{ /* kind -> Applier */ }
func (r *Registry) Register(a Applier)
func (r *Registry) Get(kind string) (Applier, bool)
```

- The registry is populated at server construction by the feature specs.
- Unknown `entity_kind` on push → op rejected with a clear reason.

---

## 5. Push / Pull (`internal/sync` + API)

Both require `requireSession`; `user_id` + tenant handle from the session.

### 5.1 `POST /api/sync/push`

Request:
```json
{ "device_uuid": "…", "ops": [ { "op_id":"…","hlc":"…","entity_kind":"…",
  "entity_uuid":"…","op_type":"create","payload":{…} }, … ] }
```

Server algorithm (single tenant DB transaction per batch, ordered by
client HLC):
1. For each op, **idempotency check**: if `op_id` already in `op_log`,
   skip (return its assigned `seq`).
2. Look up `Applier` for `entity_kind`; if none → reject.
3. `Applier.Apply` validates invariants + mutates projection. On rejection
   → record the op as **rejected** in the response (do **not** assign
   `seq`, do not persist), roll back only that op's effects (per-op
   savepoint), continue.
4. On success, `INSERT` into `op_log` (assigns `seq`).
5. Commit. Return per-op results.

Response:
```json
{ "results": [ { "op_id":"…","status":"accepted","seq":1024 },
               { "op_id":"…","status":"rejected","reason":"…" },
               { "op_id":"…","status":"duplicate","seq":1019 } ],
  "head_seq": 1024 }
```

- Privileged/domain rejections carry a human-readable `reason` the client
  surfaces as a toast and rolls back locally (Architecture §7.3, §9).
- Per-op isolation via SQLite `SAVEPOINT` so one bad op doesn't fail the
  batch.

### 5.2 `GET /api/sync/pull?since=<seq>&device_uuid=<uuid>`

- Returns all ops with `seq > since`, ascending, capped at a page size
  (e.g. 500) with `next_since` for continuation.
- Updates `sync_cursors.last_seq` for the device to the max returned.
- Response:
```json
{ "ops": [ {"seq":1020,"op_id":"…","entity_kind":"…","entity_uuid":"…",
  "op_type":"update","payload":{…},"hlc":"…","created_at":"…"}, … ],
  "head_seq": 1024, "next_since": 1024 }
```

Client fast-forwards its projection by applying returned ops in `seq`
order (Architecture §7.3).

---

## 6. Conflict handling

- Canonical order is server `seq`. Concurrent edits to the same
  `entity_uuid` resolve by **field-level last-writer-wins** keyed on HLC
  within the applier (each applier merges partial `update` payloads field
  by field). Hard domain invariants instead **reject** rather than
  silently drop (Architecture §7.3).
- Deletes are tombstones; a late `update` to a tombstoned entity is
  ignored by the applier (cannot resurrect).

---

## 7. Client contract (for [04](./04-frontend-shell.md) + feature stores)

Dexie tables this spec defines the **shape** of (implemented in frontend):

```ts
// src/db/schema.ts (shape only; concrete entity tables added by features)
outbox:  '++localId, op_id, entity_kind, entity_uuid, state' // state: pending|inflight|acked|rejected
meta:    'key'   // stores last_seq cursor, device_uuid, hlc state
```

Reconciliation algorithm (`src/sync/`):
1. **Write**: feature store appends an `Op` (client-minted `op_id` +
   `entity_uuid` + `hlc`) to `outbox` **and** optimistically applies it to
   the local projection table.
2. **Push loop**: drains `outbox` (state `pending`) → `POST push` →
   mark `accepted` (store `seq`), `duplicate` (ack), or `rejected`
   (remove op, **roll back** local projection, toast the `reason`).
3. **Pull loop**: `GET pull?since=meta.last_seq` → apply ops to local
   projection → advance `meta.last_seq`.
4. Triggered on: app focus, reconnect (`online` event), and a periodic
   interval; also immediately after a local write while online.

Online/offline boundary (Architecture §7.4): create/edit/delete of
sync-tracked entities works offline (queued); import, receipt lookup, LLM,
and recomputations are online-only and emit ops server-side.

---

## 8. Tests

- `hlc` — monotonic under same wall clock; ordering total.
- `Push` (httptest, real tenant DB via a **test applier** registered for a
  fake `entity_kind`): accept assigns increasing `seq`; duplicate `op_id`
  returns same `seq` without double-apply; rejected op leaves no `op_log`
  row and rolls back its projection write while siblings commit.
- `Pull`: returns ops `> since` in order; paging via `next_since`; cursor
  advanced.
- Tombstone: delete then late update → entity stays deleted.

---

## 9. Definition of done

1. `go build`/`vet`/`test` green; a registered **test applier** exercises
   the full push/pull/idempotency/rejection paths.
2. Tenant migrations `000002_sync` apply cleanly on a fresh tenant DB.
3. Client reconciliation algorithm documented precisely enough that
   [04](./04-frontend-shell.md) implements it without further decisions.
4. Append the `features.md` row (Implemented ✅).
