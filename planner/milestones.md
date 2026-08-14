# BitBites Milestones

## Milestone 1: Authentication

Status: `Done`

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
- [x] Run frontend locally on a machine with Node/npm installed (verified:
      `expo start` boots and serves a dev iOS bundle over HTTP).
- [x] Replace file-backed auth store with SQLite.

## Milestone 2: Admin/User Management

Status: `Done`

- [x] Add admin-only user creation screen.
- [x] Add user list API.
- [x] Add user deletion/deactivation API.
- [x] Add role checks for admin-only endpoints.
- [x] Add tests for admin permissions.

## Milestone 3: Backup Intake

Status: `Done`

- [x] Define file metadata model.
- [x] Add upload endpoint.
- [x] Store uploaded files under safe generated paths.
- [x] Add SHA-256 verification.
- [x] Add resumable/in-progress states (backup job/item statuses).

## Milestone 4: Gallery MVP

Status: `Done`

- [x] List uploaded photos/videos.
- [x] Show backup status (Backups tab + sync scheduler).
- [x] Add media detail view (full-screen photo viewer with pinch-zoom,
      navigate, delete, and SHA-256 verify).
- [x] Prepare thumbnail worker task.
- [x] Gallery albums: Photos/Collections side-swappable cards with
      create/rename/delete albums and add/remove photos.

## Milestone 5: Documents and Music

Status: `Done`

- [x] Add document upload and folder metadata.
- [x] Add music upload and streaming playback (player, playlists, file manager).
- [x] Add streaming endpoint with range support.
- [x] Read embedded music metadata (artist/album/artwork).
- [x] Usefulness pass: search everywhere, favorites/starred, rename files &
      folders, dashboard storage breakdown, download to device, and share
      from any tab; gallery/documents no longer show the wrong file types.
