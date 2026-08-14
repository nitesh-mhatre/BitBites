# BB-015 Backup Status Screen

Status: `Review`
Type: `Feature`
Priority: `Medium`
Owner: `Unassigned`
Milestone: `Milestone 3: Backup Intake`

## Goal

Give users a screen that lists backup jobs with their progress, shows
per-item detail, and can start a new backup that verifies all stored files.

## Checklist

- [x] Add frontend API helpers (`listBackups`, `getBackup`, `createBackup`) and types.
- [x] Add a Backups tab to the bottom navigator.
- [x] List jobs with status badges and progress counts.
- [x] Show per-item detail in a modal (statuses + error messages).
- [x] "Back up now" action that enqueues every stored file as an item with its `fileId`.
- [x] Pull-to-refresh.

## Acceptance Criteria

- [x] Users can see all their backup jobs and their status at a glance.
- [x] A completed job means every stored file was SHA-256 verified.
- [x] Verified with `tsc --noEmit`.

## Bugs / Risks

- Job detail is fetched on tap; no live polling yet (pull-to-refresh).

## Comments

- 2026-08-14: Created after BB-013. New Backups tab with job list, progress
  counts, status badges, detail modal, and "Back up now" (which builds a job
  whose items reference every stored file so the worker verifies them).
