# 04 — Frontend Shell (PWA)

> Status: **Draft (for review)** · Track: **Foundation** · Depends on:
> [01](./01-app-skeleton.md), [02](./02-auth-and-tenancy.md),
> [03](./03-sync-substrate.md). Builds the Vue 3 PWA shell, auth UI, the
> single `api()` helper, the UI primitive library, Dexie + sync client,
> and the build that embeds into the Go binary. References: Architecture
> §2.2, §7, §9, §10; [AI_Agent_Coding_Style.md](./AI_Agent_Coding_Style.md) §3.

---

## 1. Purpose & scope

Deliver an installable, offline-first PWA shell that authenticates against
[02](./02-auth-and-tenancy.md), runs the sync loops from
[03](./03-sync-substrate.md), and exposes reusable UI primitives + the
`api()` helper that all domain features ([05](./05-products-and-ledger.md),
[06](./06-loans-and-mortgages.md)) build on. **No financial domain UI.**

### 1.1 In scope

- Vite + Vue 3 (`<script setup lang="ts">`, strict TS) project under
  `frontend/`.
- PWA: `vite-plugin-pwa` (Workbox), manifest, service worker registration,
  offline app shell, background-sync hook.
- `src/api/http.ts` — the single `api()` helper (auth cookie, base URL,
  error shape).
- `src/db/` — Dexie database with the `outbox` + `meta` tables from
  [03 §7](./03-sync-substrate.md) (entity tables added by features).
- `src/sync/` — push/pull/reconciliation loops per [03 §7](./03-sync-substrate.md).
- `src/stores/useAuthStore.ts` — session state.
- `src/components/ui/` — `UiButton`, `UiInput`, `UiSelect`, `UiCard`,
  `UiTable`, `UiBadge`, `UiModal`, `UiToast`/notifications composable,
  `UiMoney`, `UiSpinner`, `UiEmptyState`.
- `src/router/` — routes + auth guard; `views/Auth/` (Login, Register),
  `views/AppShell` with nav, `views/Dashboard` placeholder.
- `src/assets/tokens.css` — colour/space/radius custom properties.
- Build wiring into `backend/web/dist` (Architecture §10).

### 1.2 Out of scope

- Products, ledger, loans UI/stores → feature specs.
- Charts library choice (deferred to the first feature that needs it,
  Architecture §2.2).

---

## 2. Project setup

- `npm create vite@latest` → Vue + TS. Add `vue-router`, `pinia`, `dexie`,
  `vite-plugin-pwa`.
- `@/` alias → `src/`. Strict TS (`"strict": true`, no implicit `any`).
- Lint/format: ESLint + Prettier; `npm run lint`, `npm run test`
  (`vitest`), `npm run build`.
- Folder layout per house style §1 (`api/`, `sync/`, `db/`,
  `components/ui/`, `composables/`, `router/`, `stores/`, `views/<Domain>/`,
  `sw/`, `assets/`).

---

## 3. `api()` helper (`src/api/http.ts`)

```ts
export interface ApiError { message: string; requestId?: string; status: number }
export async function api<T>(path: string, opts?: RequestInit): Promise<T>
```

- Prepends `/api`, sends `credentials: 'include'` (session cookie from
  [02](./02-auth-and-tenancy.md)), sets JSON headers.
- Parses the `{error:{message,request_id}}` envelope from [01 §6.2](./01-app-skeleton.md)
  into a thrown `ApiError`.
- `401` → clears auth store + routes to login.
- All network access goes through this helper; per-domain modules
  (`src/api/*.ts`) export typed wrappers (house rule §3.3). Sync uses the
  dedicated `/api/sync/*` endpoints.

---

## 4. Local store & sync client

### 4.1 Dexie (`src/db/`)

- `db.ts` defines the database and versioned schema; this spec adds
  `outbox` and `meta` (shape from [03 §7](./03-sync-substrate.md)). Feature
  specs bump the Dexie version to add their projection tables.
- A typed repository module pattern (`src/db/<entity>.ts`) is established
  with the `meta` repo (device_uuid, last_seq, HLC state) as the example.

### 4.2 Sync (`src/sync/`)

- `outbox.ts` — append op (mint `op_id`, `entity_uuid` when create, `hlc`),
  read pending, mark acked/rejected.
- `client.ts` — `push()` and `pull()` calling `/api/sync/*`, implementing
  the reconciliation algorithm from [03 §7](./03-sync-substrate.md).
- `engine.ts` — schedules loops on: app focus, `online` event, interval,
  and post-write; exposes sync status (`idle|syncing|offline|error`) for
  the UI.
- Rejected ops: remove from outbox, invoke the owning store's rollback
  callback, surface the `reason` via the toast composable.

---

## 5. Auth UI & store

- `useAuthStore.ts`: `user`, `status`, `login()`, `register()`,
  `logout()`, `fetchMe()`. Persists `device_uuid` in `meta`.
- `views/Auth/LoginView.vue`, `RegisterView.vue` using `UiInput`,
  `UiButton`, form pattern from house rule §3.4 (validate on submit,
  disable button in-flight, `resetForm()`).
- Router guard: unauthenticated → `/login`; authenticated hitting
  `/login` → `/`. `fetchMe()` on app boot to restore session.

---

## 6. UI primitives (`src/components/ui/`)

- Only these styled components are imported by views (house rule §3.2). No
  inline styles, no magic colours/spacing — `var(--color-…)`,
  `var(--space-…)`, `var(--radius-…)` from `src/assets/tokens.css`.
- `UiMoney` renders integer-cents + currency → localized string
  (formatting only at the render boundary, house rule §2.1). Accepts
  `amountCents:number`, `currency:string`, optional `signed`/`colored`.
- Notifications: `useToast()` composable + `UiToast` host in the shell;
  error convention `e instanceof Error ? e.message : 'Failed to …'`.

---

## 7. PWA (`src/sw/` + plugin)

- `vite-plugin-pwa` in `injectManifest` (or `generateSW`) mode; precache
  the app shell; runtime-cache `GET /api/*` is **disabled** (reads come
  from Dexie, not network — Architecture §9). Only static assets cached.
- Web manifest: name "FMS", icons, `display: standalone`, theme colour
  token.
- Service worker registration with an "update available" toast.
- Background sync: on `online`/SW sync event, trigger `engine` push/pull.
- Offline shell: app boots and renders from Dexie with no network
  (Architecture §1.3, §7.4).

---

## 8. Build & embed (Architecture §10)

- `vite build` → `frontend/dist`.
- `make build` builds the frontend first, copies/points `frontend/dist`
  into `backend/web/dist` for `//go:embed` (replaces the [01](./01-app-skeleton.md)
  placeholder), then `CGO_ENABLED=0 go build ./cmd/fms`.
- SPA history fallback already served by `web.Handler()` from [01 §8](./01-app-skeleton.md).

---

## 9. Tests

- `vitest` + `@vue/test-utils`; mock `@/api/http` with a small router
  helper — no real network (house rule §3.6).
- `api()` — success parse; error envelope → `ApiError`; `401` clears auth
  + redirects.
- `useAuthStore` — login success sets user; failure surfaces message.
- `sync/client` — push marks ops acked; rejected op triggers rollback
  callback + toast; pull advances `meta.last_seq` and applies ops in order
  (against a fake Dexie + mocked endpoints).
- Login/Register views — submit disabled in-flight; validation message on
  empty fields; emits/calls store actions.
- One Playwright e2e (offline-first scaffold in `e2e/`): register → login →
  go offline → app shell still renders from Dexie → reconnect → sync
  status returns to idle. (Domain convergence scenarios added by feature
  specs.)

---

## 10. Definition of done

1. `npm run build`, `npm run lint`, `npm run test` (vitest) green.
2. `make build` produces a single binary serving the real PWA at `/`.
3. App installs as a PWA and the shell loads offline.
4. Login/register/logout work against [02](./02-auth-and-tenancy.md); sync
   loops run against [03](./03-sync-substrate.md) (verified with the test
   applier).
5. Append the `features.md` row (Implemented ✅).
