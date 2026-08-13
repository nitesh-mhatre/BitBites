# BB-004 SQLite Auth Storage

Status: `Review`
Type: `Feature`
Priority: `High`
Owner: `Unassigned`
Milestone: `Milestone 1: Authentication`

## Goal

Move auth persistence from JSON files to SQLite so the backend aligns with the BitBites architecture.

## Checklist

- [x] Choose SQLite driver.
- [x] Create users and sessions schema.
- [x] Add migration runner.
- [x] Replace file-backed store implementation.
- [x] Add integration tests.

## Acceptance Criteria

- [x] Existing auth API behavior stays the same.
- [x] Password hashes and sessions persist in SQLite.
- [x] Tests cover first admin, login, logout, and admin-only registration.

## Bugs / Risks

- SQLite driver choice may require CGO or a pure-Go dependency. (Resolved: pure-Go `modernc.org/sqlite`, no CGO needed.)

## Comments

- 2026-08-13: Created as next backend persistence task.
- 2026-08-13: Implemented. Replaced `FileStore` with SQLite-backed `Store` (`modernc.org/sqlite`), added `PRAGMA user_version` migration runner, and one-time import of existing `data/auth.json`. Verified with `go test ./...`, `go vet`, and a live server smoke test (bootstrap/401/403 flows).
