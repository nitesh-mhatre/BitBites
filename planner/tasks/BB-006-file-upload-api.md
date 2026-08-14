# BB-006 File Upload API

Status: `Done`
Type: `Feature`
Priority: `High`
Owner: `Unassigned`
Milestone: `Milestone 3: Backup Intake`

## Goal

Allow authenticated users to upload backup files to the Pi backend.

## Checklist

- [x] Define upload request contract.
- [x] Add safe storage path generation.
- [x] Stream request body to disk.
- [x] Record metadata.
- [x] Add size limits and error handling.

## Acceptance Criteria

- [x] Authenticated upload stores a file safely.
- [x] Unauthenticated upload is rejected.
- [x] Stored file cannot escape the data root.

## Bugs / Risks

- Large uploads need streaming and timeout decisions.

## Comments

- 2026-08-13: Backlog task created.
- 2026-08-13: Implemented with the gallery integration. New `internal/files` package: SQLite metadata in `data/files.db` and bytes under `data/files/{userID}/{id}` (never user-supplied names). Endpoints `POST/GET /api/files`, `GET /api/files/{id}/content`, `DELETE /api/files/{id}`, all bearer-token scoped to the requesting user. Streams to a temp file with a 1 GiB per-file cap and per-user `storageQuotaMB` enforcement. Content endpoint accepts `?token=` on web for `<img>` loading.
