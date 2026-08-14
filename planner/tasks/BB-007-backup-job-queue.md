# BB-007 Backup Job Queue

Status: `Review`
Type: `Feature`
Priority: `High`
Owner: `Unassigned`
Milestone: `Milestone 3: Backup Intake`

## Goal

Track backup jobs and per-file progress so interrupted backups can resume.

## Checklist

- [x] Define job statuses (queued/running/completed/failed).
- [x] Define backup item statuses (pending/processing/completed/failed).
- [x] Add enqueue endpoint (`POST /api/backups`).
- [x] Add status endpoints (`GET /api/backups`, `GET /api/backups/{id}`).
- [x] Add worker loop placeholder.

## Acceptance Criteria

- [x] Users can start a backup job.
- [x] Users can see job progress (per-item counts and statuses).
- [x] Failed items retain useful error messages.

## Bugs / Risks

- Worker concurrency must stay low for Raspberry Pi Zero 2 W.
  - Resolved: the worker claims one job at a time and walks items
    sequentially; the real backup logic plugs in via a `ProcessItem` hook.

## Comments

- 2026-08-13: Backlog task created.
- 2026-08-14: Implemented. New `internal/backup` package (SQLite metadata in
  `data/backups.db`). Job/item statuses, `POST /api/backups` enqueue,
  `GET /api/backups` list with progress counts, `GET /api/backups/{id}`
  detail with per-item status/error. A placeholder worker claims queued jobs
  one at a time (low concurrency) and marks items completed; a
  `resetInterrupted` step on startup returns in-flight jobs/items to
  queued/pending so interrupted backups resume, and already-completed items
  are skipped on resume. Verified with `go test ./...`, `go vet`, and a live
  server smoke test of the enqueue → progress → completed flow.
