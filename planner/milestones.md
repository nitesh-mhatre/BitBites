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
- [ ] Run backend tests on a machine with Go installed.
- [ ] Run frontend locally on a machine with Node/npm installed.
- [ ] Replace file-backed auth store with SQLite.

## Milestone 2: Admin/User Management

Status: `Ready`

- [ ] Add admin-only user creation screen.
- [ ] Add user list API.
- [ ] Add user deletion/deactivation API.
- [ ] Add role checks for admin-only endpoints.
- [ ] Add tests for admin permissions.

## Milestone 3: Backup Intake

Status: `Backlog`

- [ ] Define file metadata model.
- [ ] Add upload endpoint.
- [ ] Store uploaded files under safe generated paths.
- [ ] Add SHA-256 verification.
- [ ] Add resumable/in-progress states.

## Milestone 4: Gallery MVP

Status: `Backlog`

- [ ] List uploaded photos/videos.
- [ ] Show backup status.
- [ ] Add media detail view.
- [ ] Prepare thumbnail worker task.

## Milestone 5: Documents and Music

Status: `Backlog`

- [ ] Add document upload and folder metadata.
- [ ] Add music upload and metadata placeholders.
- [ ] Add streaming endpoint with range support.
