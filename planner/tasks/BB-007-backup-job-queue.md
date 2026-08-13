# BB-007 Backup Job Queue

Status: `Backlog`
Type: `Feature`
Priority: `High`
Owner: `Unassigned`
Milestone: `Milestone 3: Backup Intake`

## Goal

Track backup jobs and per-file progress so interrupted backups can resume.

## Checklist

- [ ] Define job statuses.
- [ ] Define backup item statuses.
- [ ] Add enqueue endpoint.
- [ ] Add status endpoint.
- [ ] Add worker loop placeholder.

## Acceptance Criteria

- [ ] Users can start a backup job.
- [ ] Users can see job progress.
- [ ] Failed items retain useful error messages.

## Bugs / Risks

- Worker concurrency must stay low for Raspberry Pi Zero 2 W.

## Comments

- 2026-08-13: Backlog task created.
