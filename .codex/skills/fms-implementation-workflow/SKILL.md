---
name: fms-implementation-workflow
description: Follow the FMS repository implementation workflow for feature work, bug fixes, refactors, and tests. Use when the user asks Codex to implement a new feature, fix something, change behavior, add tests, update backend or frontend code, or otherwise modify the FMS codebase so Codex uses an action-prefixed git branch for feature/fix work, first reads specs/AI_Agent_Coding_Style.md and specs/Architecture.md, follows the project structure, and updates specs/features.md when new feature work is introduced.
---

# FMS Implementation Workflow

## Overview

Use this workflow for implementation work in the FMS repository. Treat the user's request as the feature or fix input; do not ask them to repeat project structure instructions unless the feature itself is ambiguous.

## Required Context

Before editing code, read:

- `specs/AI_Agent_Coding_Style.md` for coding conventions and operating principles.
- `specs/Architecture.md` for stack, layout, architectural boundaries, sync, telemetry, and deployment constraints.
- The most relevant feature spec under `specs/` when the request maps to an existing spec or introduces a new feature area.
- The surrounding file and one sibling file in the same package or directory before modifying implementation code.

## Git Branching

Before implementation edits for feature work, bug fixes, refactors, or tests:

- Check the current branch and `git status`.
- Work on a git branch, not directly on the main/default branch.
- Prefix branch names by action, with a short descriptive slug: `feat/<slug>` for features, `fix/<slug>` for bug fixes, `test/<slug>` for test-only work, `refactor/<slug>` for refactors, `docs/<slug>` for documentation-only changes, and `chore/<slug>` for maintenance.
- If already on a suitable task branch, continue on it.
- If the working tree has unrelated user changes, preserve them and avoid branch operations that could overwrite or strand them; ask the user only when branch switching is unsafe or ambiguous.
- Do not create a new branch for pure documentation questions, read-only investigation, or user requests that explicitly say not to branch.

## Implementation Workflow

1. Interpret the user's request as the source of truth for the feature or fix.
2. Establish or confirm the working git branch for implementation work.
3. Inspect the current implementation with `rg`, `rg --files`, and focused file reads.
4. Keep changes scoped to the requested behavior and the project boundaries described in the specs.
5. Follow existing patterns before adding new abstractions, dependencies, packages, routes, stores, or components.
6. Add or update tests when changing business logic, API behavior, sync behavior, data access, or user-visible flows.
7. Run the narrowest useful validation first, then broader checks when the change crosses backend/frontend boundaries.

## Feature Tracking

Update `specs/features.md` when the work introduces a new feature after 2026-06-01:

- Append one row to the existing table.
- Keep `Feature Name` short and descriptive.
- Link `Spec File` to the relevant spec under `specs/`.
- Mark `Implemented` with `✅` only when the feature is fully implemented.
- Leave existing rows unchanged.

For bug fixes, test-only changes, refactors, and partial implementation work that does not introduce a new feature, do not add a feature row unless the user explicitly asks.

## Completion

Before final response:

- Check the diff for accidental refactors or unrelated edits.
- Report the files changed, validations run, and any validation that could not be run.
- Mention whether `specs/features.md` was updated or intentionally left unchanged.
