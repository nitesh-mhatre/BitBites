# BB-009 Admin User Editing & Storage Quota

Status: `Review`
Type: `Feature`
Priority: `Medium`
Owner: `Unassigned`
Milestone: `Milestone 2: Admin/User Management`

## Goal

Let admins fully manage accounts: edit username, reset password, toggle admin role, assign a storage quota, and reset a user's backed-up data. Also refresh the login/register page UI.

## Checklist

- [x] Add `PATCH /api/admin/users/{id}` (username, password, isAdmin, storageQuotaMB).
- [x] Add `POST /api/admin/users/{id}/reset-data` (stub until BB-006 file storage).
- [x] Add storage quota column (migration v2) and expose `storageQuotaMB` in user payloads.
- [x] Guard against demoting the last admin / changing your own role / self-delete.
- [x] Add store + HTTP tests for edit, reset, quota, and permissions.
- [x] Add frontend edit modal (username, password, role switch, quota) and reset-data action.
- [x] Improve login/register page UI (logo badge, card form, password visibility toggle).

## Acceptance Criteria

- [x] Admin can edit another user's username, password, role, and quota.
- [x] Non-admin users cannot edit, delete, or reset anyone.
- [x] The last admin cannot be demoted or deleted.
- [x] Users show their storage quota in the admin list.

## Bugs / Risks

- Reset-data is a stub; real file deletion lands with BB-006.

## Comments

- 2026-08-13: Created after BB-005 to cover edit/reset/quota and login UI polish.
- 2026-08-13: Implemented. Verified with `go test ./...`, `go vet`, `tsc --noEmit`, and a live server smoke test.
