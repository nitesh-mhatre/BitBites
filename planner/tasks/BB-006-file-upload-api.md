# BB-006 File Upload API

Status: `Backlog`
Type: `Feature`
Priority: `High`
Owner: `Unassigned`
Milestone: `Milestone 3: Backup Intake`

## Goal

Allow authenticated users to upload backup files to the Pi backend.

## Checklist

- [ ] Define upload request contract.
- [ ] Add safe storage path generation.
- [ ] Stream request body to disk.
- [ ] Record metadata.
- [ ] Add size limits and error handling.

## Acceptance Criteria

- [ ] Authenticated upload stores a file safely.
- [ ] Unauthenticated upload is rejected.
- [ ] Stored file cannot escape the data root.

## Bugs / Risks

- Large uploads need streaming and timeout decisions.

## Comments

- 2026-08-13: Backlog task created.
