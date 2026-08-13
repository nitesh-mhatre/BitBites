# BB-004 SQLite Auth Storage

Status: `Ready`
Type: `Feature`
Priority: `High`
Owner: `Unassigned`
Milestone: `Milestone 1: Authentication`

## Goal

Move auth persistence from JSON files to SQLite so the backend aligns with the BitBites architecture.

## Checklist

- [ ] Choose SQLite driver.
- [ ] Create users and sessions schema.
- [ ] Add migration runner.
- [ ] Replace file-backed store implementation.
- [ ] Add integration tests.

## Acceptance Criteria

- [ ] Existing auth API behavior stays the same.
- [ ] Password hashes and sessions persist in SQLite.
- [ ] Tests cover first admin, login, logout, and admin-only registration.

## Bugs / Risks

- SQLite driver choice may require CGO or a pure-Go dependency.

## Comments

- 2026-08-13: Created as next backend persistence task.
