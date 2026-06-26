# Features Tracking

This file tracks features implemented after 2026-06-01.

Do not backfill historical or already-existing features.
Only add features introduced in new work from this date onward.

## How to update this file (for future LLM agent runs)

When implementing a new feature:

1. Add one new row to the table below.
2. Keep `Feature Name` short and descriptive.
3. In `Spec File`, link to the relevant spec document in `spec/`.
4. In `Implemented`, use `✅` only when the feature is fully implemented.
5. If work is not fully done yet, leave `Implemented` empty.
6. Do not remove old rows; append new rows at the end.

## Features

| Feature Name | Spec File | Implemented |
| --- | --- | --- |
| Architecture foundation | [Architecture.md](./Architecture.md) | |
| Application skeleton | [01-app-skeleton.md](./01-app-skeleton.md) | ✅ |
| Authentication & multi-tenancy | [02-auth-and-tenancy.md](./02-auth-and-tenancy.md) | ✅ |
| Sync substrate (op-log) | [03-sync-substrate.md](./03-sync-substrate.md) | ✅ |
| Frontend shell (PWA) | [04-frontend-shell.md](./04-frontend-shell.md) | ✅ |
| Products & transaction ledger | [05-products-and-ledger.md](./05-products-and-ledger.md) | ✅ |
| Loans & mortgages | [06-loans-and-mortgages.md](./06-loans-and-mortgages.md) | ✅ |
| Transaction file imports | [07-transaction-file-imports.md](./07-transaction-file-imports.md) | ✅ |
| Import repair & debt overview | [08-import-repair-and-debt-overview.md](./08-import-repair-and-debt-overview.md) | ✅ |
| Mortgage refix history overview | [06-loans-and-mortgages.md](./06-loans-and-mortgages.md) | ✅ |
| Savings | [09-savings.md](./09-savings.md) | |
