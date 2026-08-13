# BB-001 Auth Foundation

Status: `Review`
Type: `Feature`
Priority: `High`
Owner: `Codex`
Milestone: `Milestone 1: Authentication`

## Goal

Create first-admin registration, login, logout, and session restore for BitBites.

## Checklist

- [x] Add backend auth routes.
- [x] Hash passwords before storage.
- [x] Issue bearer tokens on login.
- [x] Revoke bearer tokens on logout.
- [x] Add current-user endpoint.
- [x] Add frontend register screen.
- [x] Add frontend login screen.
- [x] Add frontend logout action.
- [ ] Verify with `go test ./...`.
- [ ] Verify with Expo local run.

## Acceptance Criteria

- [x] First registered user becomes admin.
- [x] Login returns token and user profile.
- [x] Logout invalidates current token.
- [x] Frontend can restore saved session.
- [ ] Tests pass on development machine.

## Bugs / Risks

- Go and Node toolchains were not available on this machine for execution checks.
- File-backed JSON auth storage should be replaced with SQLite before data-heavy milestones.

## Comments

- 2026-08-13: Initial auth code created.
