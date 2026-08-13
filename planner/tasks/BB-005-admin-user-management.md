# BB-005 Admin User Management

Status: `Review`
Type: `Feature`
Priority: `Medium`
Owner: `Unassigned`
Milestone: `Milestone 2: Admin/User Management`

## Goal

Let admin users create and manage non-admin accounts from the frontend.

## Checklist

- [x] Add user list endpoint.
- [x] Add admin-only create-user endpoint behavior to frontend.
- [x] Add deactivate/delete user endpoint.
- [x] Add frontend settings/admin screen.
- [x] Add permission tests.

## Acceptance Criteria

- [x] Admin can create another user.
- [x] Non-admin users cannot create users.
- [x] Admin can see user list.

## Bugs / Risks

- Needs navigation structure once more screens are added.

## Comments

- 2026-08-13: Created as follow-up to auth foundation.
- 2026-08-13: Implemented. Backend: `GET /api/admin/users` and `DELETE /api/admin/users/{id}` with admin middleware, last-admin/self-delete guards. Frontend: admin screen with user list, create-user form (reuses token-scoped `/api/auth/register`), and delete actions. Verified with Go HTTP permission tests, `go test ./...`, `go vet`, `tsc --noEmit`, and a live server smoke test.
