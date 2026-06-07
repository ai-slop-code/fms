# 07 — Transaction File Imports

> Status: **Implemented** · Track: **Feature** · Implements initial
> prompt task **#2**. Depends on:
> [01-app-skeleton.md](./01-app-skeleton.md),
> [02-auth-and-tenancy.md](./02-auth-and-tenancy.md),
> [03-sync-substrate.md](./03-sync-substrate.md),
> [04-frontend-shell.md](./04-frontend-shell.md),
> [05-products-and-ledger.md](./05-products-and-ledger.md). Feeds later
> categorization and Sankey work by preserving raw bank fields. References:
> Architecture §4, §7, §8, §9, §11, §12, §14, §16;
> [AI_Agent_Coding_Style.md](./AI_Agent_Coding_Style.md).

---

## 1. Purpose & scope

Let a user upload a bank-export file for an existing product, preview how FMS
understands it, and then import the resulting transactions into the shared
ledger model from [05-products-and-ledger.md](./05-products-and-ledger.md)
without creating duplicates. The feature is **online-only** by design
(Architecture §7.4): file parsing and import run on the server, and accepted
rows are then propagated back to devices through the existing op-log.

This feature closes the gap explicitly left open in
[05-products-and-ledger.md](./05-products-and-ledger.md): the transaction
schema already reserves `value_date`, `bank_category`, `bank_tx_type`,
`external_ref`, `dedup_hash`, and `source = 'import'`, but the current code
base does not yet expose any upload, parser, preview, or commit flow.

### 1.1 In scope

- Uploading transaction export files for existing `current` and
  `credit_card` products.
- Sample-backed parser support for the file variants already present in the
  repository:
  - Revolut current account export: UTF-8 CSV.
  - SLSP current account export: UTF-16-LE, `;`-delimited CSV.
  - SLSP credit-card export: UTF-16-LE, `;`-delimited CSV.
  - VUB current account export: legacy binary `.xls` (BIFF / OLE compound
    document).
- Automatic format detection by file signature + header/content heuristics.
- Import preview before commit: detected bank/format, row counts, duplicates,
  rejections, warnings, and a normalized row preview.
- Deterministic per-row deduplication and idempotent re-import.
- Server-side import commit that writes accepted rows into `transactions` and
  appends matching `transaction` ops into `op_log` so every client converges.
- Storage of import-run metadata and row-level decisions in the tenant DB.
- Short-lived encrypted-at-rest storage of the uploaded raw file under the
  tenant's data area (Architecture §11).
- Product-facing UI for upload, preview, confirm, and import history.

### 1.2 Out of scope

- Direct bank APIs, PSD2/Open Banking, email ingestion, or statement polling.
- PDF statements, OCR, screenshots, `.xlsx`, `.ods`, or ZIP bundles. v1 is
  limited to the concrete CSV/XLS families listed in §1.1.
- Imports into `loan` or `mortgage` products. Loan payment modeling already
  exists in [06-loans-and-mortgages.md](./06-loans-and-mortgages.md), but the
  current sample set and file formats are ordinary bank/card statement exports.
- Auto-categorization rules. This feature preserves the raw bank fields needed
  by the later categorization spec but does not assign categories yet.
- Editing parser mappings in the UI. v1 ships a fixed parser catalog.
- Background imports while offline. The upload and preview step require a live
  server session.

### 1.3 Decisions locked

| Topic | Decision |
| --- | --- |
| Import boundary | **Online-only** server-side parse + commit; imported rows flow back through sync. |
| User flow | **Preview first, commit second**. No blind one-click import. |
| Target model | Imported rows land in the existing `transactions` projection from [05](./05-products-and-ledger.md). |
| Supported file types v1 | v1 is complete when the four sample-backed format/product combinations in §1.1 are fully implemented end to end. |
| Verification | FMS must always determine whether the file confidently matches the selected product; uncertainty becomes a user-facing warning, not silent acceptance. |
| Dedup | Two-tier dedup: file-level idempotence by `file_sha256`, and row-level dedup only when a row has a stable bank identity strong enough to avoid false positives. |
| Conflict policy | Import is append-only: existing imported/manual rows are never mutated by re-import; duplicates are skipped. |
| Distribution | The server emits normal `transaction` ops into `op_log`; no special client-only import channel. |
| Raw file retention | Keep raw files for a bounded troubleshooting retention window after upload/commit, then delete them automatically. Default retention: **7 days**. |
| Low-confidence policy | Commit is blocked entirely unless detector confidence is `high`. Preview may still show warnings and reasons. |

---

## 2. User journeys

### 2.1 Happy path

1. The user opens an existing product ledger and chooses **Import file**.
2. The user uploads a bank export.
3. FMS detects the format, validates that it matches the selected product,
   parses the rows, computes dedup decisions, and returns a preview.
4. The user reviews totals, warnings, and a sample of parsed rows.
5. The user confirms the import.
6. FMS commits only rows marked `import`, writes them to `transactions`,
   appends matching `transaction` ops to `op_log`, marks the import run as
   committed, and the current/other devices converge via pull.

### 2.2 Wrong file uploaded

1. The user uploads a file for the wrong bank/product.
2. Detector confidence is low or conflicting.
3. FMS does not auto-commit anything. The preview shows a blocking or
   warning state with reasons such as:
   - incompatible bank vs product bank,
   - incompatible statement type vs product kind,
   - unsupported header family,
   - mixed currencies not matching the product.
4. The user can discard the run, correct the selected product/file, and retry.
  There is no override path when confidence is below `high`.

### 2.3 Re-importing the same file

1. The user uploads a file that was already imported for the same product.
2. FMS matches the committed run by `product_uuid + file_sha256` before any new
  ledger write.
3. Preview marks the run as already imported and rows as `duplicate`.
4. Commit is a no-op: it creates no new transactions and no new op-log rows.

### 2.4 Partial import

1. Some rows parse and validate cleanly; some are malformed or cannot map to
   the selected product/currency.
2. The preview shows accepted / duplicate / rejected counts and reasons.
3. Commit imports only accepted rows; duplicates remain skipped; rejected rows
   remain only in the import-run history for user review.

---

## 3. Supported formats in v1

The code base already contains concrete sample fixtures under
`specs/trx_samples/`; v1 support is intentionally constrained to those known
families rather than claiming generic support for every bank export in the
market.

| Format key | Bank | Product kind | File type | Known characteristics |
| --- | --- | --- | --- | --- |
| `revolut.current.csv.v1` | `revolut` | `current` | `.csv` | UTF-8, comma-separated, signed decimal `Amount`, separate `Fee`, running `Balance`, `Type`, `Started Date`, `Completed Date`, `State`. |
| `slsp.current.csv.v1` | `slsp` | `current` | `.csv` | UTF-16-LE, `;`-delimited, Slovak headers, comma decimals, occasional non-breaking-space thousands, partner/account fields, bank category, payment text variants. |
| `slsp.credit_card.csv.v1` | `slsp` | `credit_card` | `.csv` | UTF-16-LE, `;`-delimited, Slovak headers, card-specific merchant and card reference fields, signed amount, no running balance. |
| `vub.current.xls.v1` | `vub` | `current` | `.xls` | Legacy OLE/BIFF `.xls`, CP1250-era text, metadata preamble before transaction header, signed amount text, no running balance. |

### 3.1 “Support all transaction file types” interpreted for v1

For implementation, “all transaction file types” means **all FMS-supported
bank export file families**, not “every file type every bank on earth can
produce”. The supported set must be explicit, versioned, sample-backed, and
extensible by adding new parsers later without rewriting the feature.

That means v1 is complete only when all four format keys above import
correctly end to end. Additional bank/export families are expected later, but
they are outside the v1 completeness bar.

---

## 4. Verification, detection, and warning model

The original prompt requires that FMS "always verify" the uploaded export and
"warn the user" when it is not sure. That becomes a first-class contract of the
feature rather than a best-effort implementation detail.

### 4.1 Detector outcomes

Every upload produces exactly one detector result:

- `matched` — one parser is confidently identified.
- `ambiguous` — more than one parser remains plausible.
- `unsupported` — the file family is not known.
- `invalid` — the file is corrupt, unreadable, or missing required structure.

Detector result payload:

```json
{
  "status": "matched",
  "format_key": "slsp.current.csv.v1",
  "bank_code": "slsp",
  "product_kind": "current",
  "confidence": "high",
  "reasons": [
    "utf16le-semicolon-csv",
    "recognized-slsp-header-set",
    "currency-and-column-layout-match"
  ]
}
```

### 4.2 Confidence policy

| Confidence | Meaning | UX effect |
| --- | --- | --- |
| `high` | file signature + header family + row shape all agree | import can proceed normally |
| `medium` | parser is probably correct but one or more checks are missing | preview shows warning; commit is blocked |
| `low` | parser guess relies on weak evidence only | preview shows warning; commit is blocked |
| `none` | no trustworthy parser match | preview only; commit blocked |

### 4.3 Hard validation checks

A run cannot be committed when any of these fail:

- uploaded file exceeds the configured max size;
- file extension and content signature fundamentally disagree;
- no parser can read the file;
- selected product kind is incompatible with the detected statement kind;
- selected product bank definitively conflicts with the detected bank;
- accepted row currency differs from `products.currency`;
- normalized row lacks mandatory fields (`booked_at`, direction, amount,
  currency);
- preview state is still `invalid` or `unsupported`.
- detector confidence is below `high`.

### 4.4 Soft warnings

Warnings are visible in preview and stored with the run:

- ambiguous format detection;
- low-confidence bank match;
- rows skipped as duplicates;
- rows skipped because only optional fields failed to parse;
- rows lacking a balance column (expected for SLSP/VUB current and SLSP card);
- status/value-date fields inferred from bank-specific defaults.

Warnings remain visible even when commit is blocked. They explain what must be
fixed or why the uploaded file cannot proceed.

---

## 5. Normalized import model

Import parsing produces a bank-agnostic normalized row shape before any write to
`transactions`.

```go
type NormalizedRow struct {
    RowIndex          int
    BookedAt          string
    ValueDate         *string
    Direction         string
    AmountCents       int64
    Currency          string
    Status            string
    Counterparty      *string
    CounterpartyIBAN  *string
    Description       *string
    FeeCents          int64
    BalanceCents      *int64
    BankCategory      *string
    BankTxType        *string
    ExternalRef       *string
    SourceFingerprint string
    DedupHash         string
    DedupStrength     string
    ParseWarnings     []string
}
```

### 5.1 Field semantics

- `booked_at` is the transaction timestamp or booking date normalized to
  RFC3339 UTC.
- `value_date` is populated when the source exposes a separate settlement or
  completion timestamp; otherwise `null`.
- `direction` remains the ledger model from [05](./05-products-and-ledger.md):
  `in` / `out`; `amount_cents` stays unsigned.
- `status` maps onto existing ledger states only: `posted`, `pending`,
  `reverted`.
- `source_fingerprint` is an exact hash of the fully normalized parsed row and
  is used for preview/history diagnostics, not for automatic cross-file dedup.
- `dedup_hash` is only populated when the parser can derive a stable bank-row
  identity strong enough for safe automatic dedup.
- `dedup_strength` is `strong` when `dedup_hash` is safe for automatic
  duplicate suppression, otherwise `none`.

### 5.2 Status mapping

| Source family | Raw status | Normalized status |
| --- | --- | --- |
| Revolut | `COMPLETED` | `posted` |
| Revolut | `PENDING` | `pending` |
| Revolut | `REVERTED` | `reverted` |
| SLSP current/card | settled statement row | `posted` |
| VUB current | statement row | `posted` |

If a future sample introduces richer status vocabulary, the parser maps it into
the same three-value ledger enum or rejects the row.

### 5.3 Dedup strategy

Dedup must protect against accidental double-import **without** silently
dropping legitimate repeated payments. v1 therefore separates file-level
idempotence from row-level duplicate suppression.

#### 5.3.1 File-level idempotence

Every upload computes `file_sha256` over the raw uploaded file bytes.

Rules:

- `product_uuid + file_sha256` identifies an exact re-upload of the same file;
- if a committed run already exists for that tuple, the new preview is marked
  as an already-imported file and commit is a no-op;
- this guarantees safe idempotence for repeated uploads of the same export even
  when the underlying bank rows do not carry stable unique identifiers.

#### 5.3.2 Exact parsed-row fingerprint

`source_fingerprint` is computed from the full normalized parsed row:

```text
sha256(
  format_key + "|" +
  booked_at + "|" +
  value_date + "|" +
  direction + "|" +
  amount_cents + "|" +
  currency + "|" +
  status + "|" +
  normalized_counterparty + "|" +
  normalized_counterparty_iban + "|" +
  normalized_description + "|" +
  fee_cents + "|" +
  balance_cents + "|" +
  normalized_bank_category + "|" +
  normalized_bank_tx_type + "|" +
  normalized_external_ref
)
```

Rules:

- it is stored for history/debugging and testability;
- it must not be the sole basis for automatic cross-file duplicate suppression,
  because some banks expose only date-level + amount-level identity and real
  repeated payments can otherwise collapse into one row.

#### 5.3.3 Strong row-level dedup

`dedup_hash` must be stable across repeated exports of the same statement row,
but it may only be set when the source provides enough identity to avoid silent
data loss. Typical strong inputs are bank-issued reference identifiers,
counterparty account + exact timestamp + reference tuple, or another parser-
specific combination that uniquely identifies the financial event across files.

Example shape:

```text
sha256(
  product_uuid + "|" +
  stable_bank_identity_fields
)
```

Rules:

- normalize whitespace and case before hashing;
- prefer bank-provided reference fields when present;
- do not include transient file metadata such as row number or filename;
- compute the same hash during preview and commit;
- duplicates are evaluated **within the selected product only**;
- when strong identity is unavailable, leave `dedup_hash = NULL` and
  `dedup_strength = 'none'` rather than guessing.

#### 5.3.4 Safe-behavior rule

If the parser cannot derive a strong row identity, FMS must prefer a possible
duplicate over a false duplicate. In practice that means:

- exact same file re-upload is still suppressed by `file_sha256`;
- weak-identity rows from different files are **not** auto-suppressed by row
  hash alone;
- v1 may therefore import overlapping weak-identity rows from different files
  if the bank format does not expose a stable identifier;
- this is intentional, because duplicate rows are reversible while silently
  dropped real transactions are not.

### 5.4 Import decisions per row

Each staged row gets one decision:

- `import` — valid and not already present.
- `duplicate` — either the same file was already committed for the product, or
  a strong `dedup_hash` match already exists for the product.
- `reject` — parsing or validation failed.

Only `import` rows are committed.

---

## 6. Tenant data model (`internal/migrate/tenant/000005_tx_imports.up.sql`)

The `transactions` table from [05](./05-products-and-ledger.md) already has the
domain columns needed for imported rows. This feature adds **import-run
metadata**, **staged preview rows**, and a stronger active dedup guarantee.

```sql
CREATE TABLE import_runs (
  id                   INTEGER PRIMARY KEY AUTOINCREMENT,
  uuid                 TEXT NOT NULL UNIQUE,
  product_uuid         TEXT NOT NULL REFERENCES products(uuid),
  file_name            TEXT NOT NULL,
  file_ext             TEXT,
  mime_type            TEXT,
  file_sha256          TEXT NOT NULL,
  detected_format_key  TEXT,
  detected_bank_code   TEXT,
  detected_product_kind TEXT,
  detector_status      TEXT NOT NULL,    -- 'matched'|'ambiguous'|'unsupported'|'invalid'
  confidence           TEXT NOT NULL,    -- 'high'|'medium'|'low'|'none'
  status               TEXT NOT NULL,    -- 'preview'|'committed'|'failed'|'discarded'
  total_rows           INTEGER NOT NULL DEFAULT 0,
  import_rows          INTEGER NOT NULL DEFAULT 0,
  duplicate_rows       INTEGER NOT NULL DEFAULT 0,
  rejected_rows        INTEGER NOT NULL DEFAULT 0,
  warning_count        INTEGER NOT NULL DEFAULT 0,
  stored_file_path     TEXT,
  file_purge_at        TEXT NOT NULL,
  file_purged_at       TEXT,
  history_purge_at     TEXT NOT NULL,
  uploaded_at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
  committed_at         TEXT,
  updated_at           TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
CREATE INDEX idx_import_runs_product ON import_runs(product_uuid, uploaded_at DESC);
CREATE INDEX idx_import_runs_history_purge ON import_runs(history_purge_at);
CREATE INDEX idx_import_runs_file_sha ON import_runs(product_uuid, file_sha256);
CREATE UNIQUE INDEX idx_import_runs_committed_file
  ON import_runs(product_uuid, file_sha256)
  WHERE status = 'committed';

CREATE TABLE import_run_rows (
  id                   INTEGER PRIMARY KEY AUTOINCREMENT,
  run_uuid             TEXT NOT NULL REFERENCES import_runs(uuid) ON DELETE CASCADE,
  row_index            INTEGER NOT NULL,
  booked_at            TEXT,
  value_date           TEXT,
  direction            TEXT,
  amount_cents         INTEGER,
  currency             TEXT,
  status               TEXT,
  counterparty         TEXT,
  counterparty_iban    TEXT,
  description          TEXT,
  fee_cents            INTEGER,
  balance_cents        INTEGER,
  bank_category        TEXT,
  bank_tx_type         TEXT,
  external_ref         TEXT,
  source_fingerprint   TEXT,
  dedup_hash           TEXT,
  dedup_strength       TEXT NOT NULL DEFAULT 'none',
  decision             TEXT NOT NULL,    -- 'import'|'duplicate'|'reject'
  decision_reason      TEXT,
  parse_warnings_json  TEXT NOT NULL DEFAULT '[]',
  transaction_uuid     TEXT
);
CREATE INDEX idx_import_rows_run ON import_run_rows(run_uuid, row_index);
CREATE INDEX idx_import_rows_decision ON import_run_rows(run_uuid, decision);

CREATE UNIQUE INDEX idx_tx_dedup_active
  ON transactions(product_uuid, dedup_hash)
  WHERE dedup_hash IS NOT NULL AND deleted = 0;
```

Notes:

- `import_runs` lives in the tenant DB because imports are tenant-owned
  financial data operations.
- `stored_file_path` points to an encrypted tenant-local file on disk; it is
  not a public URL.
- `file_purge_at` and `history_purge_at` make cleanup deterministic and
  queryable.
- `transaction_uuid` is a deterministic UUIDv5 derived from
  `run_uuid + ':' + row_index`; commit persists that value so history can link
  the staged row to the final ledger row, and retries must reuse the same UUID.
- The unique active dedup index prevents accidental double-commit even if two
  requests race the same import.
- Runs and staged rows should remain queryable even after the raw file itself
  is deleted, until `history_purge_at` expires.

---

## 7. Backend design

### 7.1 Package layout

Add a pure feature package:

```text
backend/internal/tximport/
  detect.go         # format detection from signature/header
  parse.go          # parser interface + shared helpers
  revolut.go        # Revolut current parser
  slsp_current.go   # SLSP current parser
  slsp_card.go      # SLSP credit-card parser
  vub_xls.go        # VUB current XLS parser
  service.go        # preview + commit orchestration
  store.go          # import run reads/writes (one aggregate file)
```

`internal/api` imports `internal/tximport`; `internal/tximport` must not import
 `internal/api` (house import-direction rule).

### 7.1.1 Configuration

This feature adds runtime knobs in `backend/internal/config/config.go`:

| Env var | Default | Purpose |
| --- | --- | --- |
| `FMS_IMPORT_MAX_UPLOAD_BYTES` | `10485760` | Maximum accepted upload size in bytes (10 MiB) for a single import file. |
| `FMS_IMPORT_FILE_RETENTION` | `168h` | How long encrypted uploaded import files are retained for troubleshooting before automatic deletion. |
| `FMS_IMPORT_HISTORY_RETENTION` | `4320h` | How long import-run metadata and parsed row history are retained before purge (180 days). |

Implementation requirements from the house style:

- parse and validate the value in `config.Load()` with a sensible default;
- surface it in `deploy/docker-compose.yml` and any systemd unit used by the
  project;
- document it in the relevant deployment/runbook docs;
- `FMS_IMPORT_MAX_UPLOAD_BYTES` must be a positive integer;
- `FMS_IMPORT_HISTORY_RETENTION` must be a positive duration greater than or
  equal to `FMS_IMPORT_FILE_RETENTION`;
- a zero or negative duration is invalid and must fail config loading.

### 7.2 Parser interface

```go
type DetectorResult struct {
    Status      string
    FormatKey   string
    BankCode    string
    ProductKind string
    Confidence  string
    Reasons     []string
}

type ParsedFile struct {
    Detector DetectorResult
    Rows     []NormalizedRow
    Warnings []string
}

type Parser interface {
    FormatKey() string
    Detect(name string, head []byte, textSample []byte) (DetectorResult, bool)
    Parse(ctx context.Context, file io.Reader) (ParsedFile, error)
}
```

Rules:

- detection must not trust extension alone;
- parsers normalize encoding before field parsing;
- parser output is format-specific only up to `NormalizedRow`; after that the
  service logic is shared;
- adding a new bank format later means adding one parser and registering it,
  not rewriting the service.

### 7.3 Preview service

```go
type PreviewInput struct {
    ProductUUID string
    FileName    string
    ContentType string
    File        io.Reader
}

type PreviewResult struct {
    Run         ImportRun
    Detector    DetectorResult
    Summary     PreviewSummary
    SampleRows  []PreviewRow
}
```

Algorithm:

1. Resolve product from tenant DB.
2. Stream the upload through a hard size limit using
  `FMS_IMPORT_MAX_UPLOAD_BYTES`, reject oversized files, then persist the
  accepted file to encrypted tenant storage and compute SHA-256.
3. If a committed run already exists for `product_uuid + file_sha256`, classify
  the upload as an already-imported file and build a duplicate preview without
  reparsing rows beyond what is needed for UX.
4. Run detector over signature + header sample.
5. Parse into normalized rows.
6. Validate bank/product compatibility and per-row ledger invariants.
7. Compute `source_fingerprint`, compute strong `dedup_hash` only where safe,
  and classify each row as `import`, `duplicate`, or `reject` by comparing
  against the file-level and strong row-level dedup rules for that product.
8. Persist `import_runs` + `import_run_rows` in a single transaction,
  including `file_purge_at` and `history_purge_at`.
9. Return summary + preview rows.

### 7.4 Commit service

Imported transactions are not written directly as ad hoc SQL only; they must be
visible to every client through the sync substrate.

Commit algorithm (single tenant DB transaction):

1. Lock `import_runs` row by `uuid`; require `status = 'preview'`.
2. Re-check active dedup state for every `import` row.
3. For each still-importable row:
   - compute `transaction_uuid = UUIDv5(import_row_namespace, run_uuid + ':' + row_index)`
     and reuse that exact value on every retry;
   - build a `transaction` create op payload including import-only fields;
   - call the registered `transaction` applier logic inside the transaction;
   - insert a matching `op_log` row with deterministic `op_id`
     `import:<run_uuid>:<row_index>`, reserved `device_uuid = 'server-import'`,
     generated `hlc`, `entity_kind = 'transaction'`, the same
     `entity_uuid = transaction_uuid`, `op_type = 'create'`, the exact JSON
     payload applied to the projection, and `created_at` set to the server
     commit timestamp.
4. Mark staged rows with final decision and `transaction_uuid`.
5. Mark the run `committed` and stamp counts/timestamp.
6. Commit.

This follows Architecture §7.4: online-only imports may emit ops server-side.

### 7.5 Transaction payload extension

The current `TransactionApplier` in
`backend/internal/store/transactions.go` only writes the manual-ledger subset.
This feature extends it to accept and project these additional fields on
create/update when `source = 'import'`:

- `value_date`
- `bank_category`
- `bank_tx_type`
- `external_ref`
- `dedup_hash`
- `source`

`source` may now be either `manual` or `import`; server-side import commits set
`source = 'import'` explicitly.

### 7.6 Uploaded file storage

- Store files under the tenant data directory, for example:
  `tenants/<user_id>/imports/<run_uuid>.bin.enc`.
- Encrypt at rest using the same application-layer file-encryption approach the
  architecture already mandates for uploaded financial files (Architecture §11).
- Delete raw files when the run is `discarded` or when `file_purge_at` is
  reached.
- No raw file contents go into logs, audit payloads, or the DB.

Retention must be bounded and configurable. v1 default is **7 days** via
`FMS_IMPORT_FILE_RETENTION=168h`. This gives enough time to troubleshoot parser
issues or user disputes without retaining uploaded financial files
indefinitely.

### 7.7 Import-history lifecycle

- Import history in `import_runs` / `import_run_rows` is retained longer than
  raw files so users can still inspect what happened after file deletion.
- v1 default history retention is **180 days** via
  `FMS_IMPORT_HISTORY_RETENTION=4320h`.
- When `history_purge_at` is reached, the cleanup job deletes the run and its
  staged rows; imported `transactions` remain untouched.
- The history API returns only non-purged runs.
- Cleanup must be idempotent and safe to rerun.

---

## 8. API surface

All routes require `requireSession` and derive tenant scope from the session.

| Route | Method | Purpose |
| --- | --- | --- |
| `/api/imports/transactions` | `POST` | Upload file and create preview run. Multipart request with `product_uuid` + file. |
| `/api/imports/transactions/{run_uuid}` | `GET` | Fetch run summary and paginated preview rows. |
| `/api/imports/transactions/{run_uuid}/commit` | `POST` | Commit preview run into ledger + op-log. |
| `/api/imports/transactions/{run_uuid}/discard` | `POST` | Discard preview run and schedule raw file deletion. |
| `/api/imports/transactions/history` | `GET` | List prior runs, optionally filtered by `product_uuid`. |

### 8.1 Request/response notes

- Upload uses `multipart/form-data`; all other routes use JSON.
- Preview response includes summary counts and the first page of parsed rows.
- Row pagination is explicit so large statements do not produce oversized JSON.
- Errors use the shared `WriteError` envelope.
- History/list endpoints only return runs that have not reached
  `history_purge_at`.

### 8.2 Audit

Audit before the long-running write per house rule §2.2:

- `transaction_import_preview`
- `transaction_import_commit`
- `transaction_import_discard`

Audit payloads store file name, run UUID, product UUID, counts, and outcome,
but never raw row contents or file bytes.

---

## 9. Frontend (`frontend/src`)

### 9.1 Dexie projection update

The current local `TransactionRow` drops most import-reserved fields. This
feature extends the Dexie transaction projection so pulled imported rows remain
lossless on-device.

Add to `TransactionRow` and remote projectors:

```ts
value_date?: string | null
bank_category?: string | null
bank_tx_type?: string | null
external_ref?: string | null
dedup_hash?: string | null
source: 'manual' | 'import'
```

This requires a new Dexie version bump after the current v3 schema.

### 9.2 API wrapper

Add `src/api/imports.ts` with typed wrappers:

- `previewTransactionImport(formData)`
- `getTransactionImport(runUuid, page)`
- `commitTransactionImport(runUuid)`
- `discardTransactionImport(runUuid)`
- `listTransactionImports(productUuid?)`

All calls go through the shared `api()` helper.

### 9.3 UI flow

Add an import entry point to `ProductLedgerView.vue`:

- `Import file` button in the ledger header.
- `TransactionImportModal.vue` (or a view-local wizard component) handling:
  - file selection,
  - upload progress,
  - preview summary cards,
  - warnings/errors,
  - paginated preview table,
  - confirm/discard actions,
  - recent import history for the current product.

Preview table columns:

- row status (`import`, `duplicate`, `reject`)
- date
- counterparty / description
- amount
- currency
- bank type/category
- reason / warning badge

### 9.4 UX rules

- disable confirm while upload/commit is in flight;
- show clear distinction between duplicates and parse failures;
- display the detected format/bank/product kind in the preview header;
- never allow commit when confidence is not `high`; the UI explains the block
  and allows only discard / back-out actions;
- surface commit outcome through the shared toast mechanism;
- after commit, rely on the normal sync pull/apply path rather than manually
  patching all imported rows into Dexie via a bespoke shortcut.

---

## 10. Parser mapping contracts

### 10.1 Revolut current CSV

Expected source characteristics from the shipped sample:

- `Type`, `Product`, `Started Date`, `Completed Date`, `Description`, `Amount`,
  `Fee`, `Currency`, `State`, `Balance`.

Mapping:

- `Started Date` → `booked_at`
- `Completed Date` → `value_date` when present
- signed `Amount` → `direction` + unsigned `amount_cents`
- `Fee` → `fee_cents`
- `Balance` → `balance_cents`
- `State` → normalized `status`
- `Type` → `bank_tx_type`
- `Description` → `description`; counterparty inferred heuristically only when
  clearly separable, otherwise kept in `description`

### 10.2 SLSP current CSV

Expected source characteristics from the shipped sample:

- UTF-16-LE text, semicolon delimiter, Slovak headers, signed amount text with
  comma decimals and occasional non-breaking-space thousands.
- Contains partner naming/account fields, bank category text, and bank
  transaction type text.

Mapping:

- statement date/booking date column → `booked_at`
- signed amount → `direction` + `amount_cents`
- currency column → `currency`
- partner name → `counterparty`
- partner IBAN/account field → `counterparty_iban`
- category column → `bank_category`
- transaction-type column → `bank_tx_type`
- note/reference text fields → `description` and/or `external_ref`
- no running balance expected → `balance_cents = null`

### 10.3 SLSP credit-card CSV

Expected source characteristics from the shipped sample:

- same encoding/delimiter family as SLSP current but card-oriented merchant and
  masked-card fields.

Mapping differences from SLSP current:

- merchant/payee text is primary `counterparty`/`description` source;
- masked card data stays in `description` or `external_ref`, not a new ledger
  field;
- no running balance expected;
- target product must be `credit_card`.

### 10.4 VUB current XLS

Expected source characteristics from the shipped sample:

- OLE compound document / BIFF `.xls`.
- Textual transaction rows begin after a metadata preamble.
- No running balance column expected.

Mapping:

- transaction date column → `booked_at`
- transaction type column → `bank_tx_type`
- description/reference text → `description` / `external_ref`
- signed amount column → `direction` + `amount_cents`
- currency column → `currency`
- no running balance expected → `balance_cents = null`

---

## 11. Testing

### 11.1 Backend

- detector tests for each supported family using the real sample fixtures;
- parser tests asserting row counts, first/last row normalization, amount/date
  parsing, and status mapping;
- UTF-16 decoding tests for SLSP and binary `.xls` reader tests for VUB;
- preview service tests: bank/product mismatch, ambiguous detection, duplicate
  detection, mixed accepted/rejected rows, and exact-file reupload no-op;
- commit tests: accepted rows create `transactions` plus `op_log` rows,
  duplicate rows do not, rerun is idempotent;
- tests for weak-identity rows proving they are not auto-suppressed across
  different files solely by a collision-prone hash;
- transaction applier tests covering imported-field projection and
  `source = 'import'`.

### 11.2 Frontend

- `api/imports.ts` wrapper tests around success and error envelopes;
- import modal component tests for preview rendering, warning gating, and
  confirm/discard flows;
- Dexie projector tests proving imported fields survive pull/apply;
- store/view tests that the ledger can display imported rows without breaking
  existing manual-ledger behavior.

### 11.3 E2E

- upload a supported sample file into a matching product and confirm import;
- upload the same file twice and verify duplicates are skipped;
- upload a mismatched file and verify warning/block behavior;
- import on one browser context, then open a second authenticated context and
  verify the imported rows arrive through normal pull convergence.

---

## 12. Definition of done

1. All four sample-backed file families in §3 import successfully end to end.
2. Upload always produces a preview with explicit detection confidence and row
   decisions before any ledger write.
3. Re-import of the same file for the same product is idempotent.
4. Imported rows preserve bank metadata fields and sync to other devices through
   `op_log`.
5. Raw uploaded files are encrypted at rest and removed according to the
  retention rule, with a default `7d` retention and configurable override.
6. Import history has an explicit bounded lifecycle, with default `180d`
  retention and automatic purge.
7. `go build`/`vet`/`test` and `npm run build`/`lint`/`test` stay green.
8. `features.md` contains the new row for this spec, with `Implemented` left
   blank until code lands.

---

## 13. Implementation note

The retention defaults are now fixed at `7d` (`168h`) for raw uploaded files
and `180d` (`4320h`) for import history. If operations later show that either
window is too short or too long, deployment can change
`FMS_IMPORT_FILE_RETENTION` or `FMS_IMPORT_HISTORY_RETENTION` without changing
the product flow or core data model.

---

## 14. Implementation checklist

### 14.1 Backend

- Add tenant migration(s) for `import_runs`, `import_run_rows`, and the active
  `transactions(product_uuid, dedup_hash)` unique index described in §6.
- Extend config loading with `FMS_IMPORT_MAX_UPLOAD_BYTES`,
  `FMS_IMPORT_FILE_RETENTION`, and `FMS_IMPORT_HISTORY_RETENTION`, then wire
  those values into deploy docs and local runtime defaults.
- Add `internal/tximport` package surfaces from §7.2: detector, parsers,
  normalizer, service, storage, and cleanup job.
- Implement parsers for `revolut.current.csv.v1`, `slsp.current.csv.v1`,
  `slsp.credit.csv.v1`, and `vub.current.xls.v1` against the sample files in
  `specs/trx_samples/`.
- Implement preview flow: upload validation, detection, normalized staged rows,
  confidence/warning generation, encrypted raw-file storage, and persistence of
  `import_runs` + `import_run_rows`.
- Implement commit flow: re-check dedup state, derive deterministic
  `transaction_uuid`, invoke the transaction applier, append deterministic
  server import ops to `op_log`, and finalize run status.
- Implement discard and cleanup flows so raw files purge on schedule and import
  history purges at `history_purge_at`.
- Extend transaction projection/store code so imported-field payloads are
  accepted and persisted without losing `value_date`, `bank_category`,
  `bank_tx_type`, `external_ref`, `dedup_hash`, and `source = 'import'`.
- Add backend tests from §11.1, including parser fixtures, preview decisions,
  commit idempotence, duplicate suppression, and cleanup behavior.

### 14.2 Frontend

- Add `src/api/imports.ts` for preview, commit, discard, and history endpoints.
- Add import UI in the ledger flow for selecting a file against a concrete
  product, showing detected format, confidence, warnings, preview rows, and
  commit/discard actions.
- Block commit in the UI whenever server confidence is below `high`, while
  still allowing the preview and warning details to render.
- Extend Dexie types/projectors and ledger-facing store types so imported
  transaction fields survive pull/apply and remain visible in transaction
  detail views.
- Ensure the ledger UI distinguishes imported rows only where useful, without
  regressing manual entry flows.
- Add frontend tests from §11.2 for API wrappers, modal/view behavior, and
  local projection handling.

### 14.3 E2E and operations

- Add end-to-end coverage for each supported file family, duplicate re-upload,
  mismatched file/product cases, and cross-device convergence after commit.
- Document import runtime knobs in deployment docs, including upload-size and
  retention overrides.
- Add operational logging/telemetry for detection failures, preview rejects,
  commit results, cleanup deletes, and parser errors so support can diagnose
  import issues in production.