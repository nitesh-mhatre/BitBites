# BitBites Milestones

## Milestone 1: Authentication

Status: `In Progress`

- [x] Create backend folder.
- [x] Create frontend folder.
- [x] Add root `.gitignore`.
- [x] Implement first-admin register API.
- [x] Implement login API.
- [x] Implement logout API.
- [x] Implement current-user API.
- [x] Create frontend register screen.
- [x] Create frontend login screen.
- [x] Create frontend logout flow.
- [x] Run backend tests on a machine with Go installed.
- [ ] Run frontend locally on a machine with Node/npm installed.
- [x] Replace file-backed auth store with SQLite.

## Milestone 2: Admin/User Management

Status: `Done`

- [x] Add admin-only user creation screen.
- [x] Add user list API.
- [x] Add user deletion/deactivation API.
- [x] Add role checks for admin-only endpoints.
- [x] Add tests for admin permissions.

## Milestone 3: Backup Intake

Status: `In Progress`

- [x] Define file metadata model.
- [x] Add upload endpoint.
- [x] Store uploaded files under safe generated paths.
- [x] Add SHA-256 verification.
- [x] Add resumable/in-progress states.

## Milestone 4: Gallery MVP

Status: `In Progress`

- [x] List uploaded photos/videos.
- [x] Show backup status (Backups tab + sync scheduler).
- [ ] Add media detail view.
- [x] Prepare thumbnail worker task.

## Milestone 5: Documents and Music

Status: `Backlog`

- [ ] Add document upload and folder metadata.
- [ ] Add music upload and metadata placeholders.
- [ ] Add streaming endpoint with range support.
