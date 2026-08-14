# BB-011 Backup Worker Verification

Status: `Review`
Type: `Feature`
Priority: `Medium`
Owner: `Unassigned`
Milestone: `Milestone 3: Backup Intake`

## Goal

Wire the backup worker's `ProcessItem` hook to the files store's SHA-256
verification so backed-up items referencing an uploaded file are checked
against the stored digest instead of just being marked completed.

## Checklist

- [x] Add optional `fileId` to `ItemSpec` and `Item` (migration v2 column `file_id`).
- [x] Pass the job's user id through `claimNextJob` and `runJob` to the hook.
- [x] Change the `ProcessItem` hook signature to `func(userID int, item Item) error`.
- [x] Wire the hook in `main.go` to `fileStore.Verify` (items without a file id pass through).
- [x] Add worker tests for verify-with-file-id and item failure propagation.
- [x] Update README with the `fileId` contract and backup worker behavior.

## Acceptance Criteria

- [x] A backup item with a valid `fileId` verifies against the stored file's SHA-256.
- [x] A backup item with a missing/corrupt file fails with a useful error message.
- [x] Items without a `fileId` behave as before (marked completed).
- [x] Verified with `go test ./...`, `go vet`, and a live smoke test (completed and failed jobs).

## Bugs / Risks

- The hook only verifies; real copy-from-source backup logic is still a later
  step (the hook can be extended without touching the queue plumbing).

## Comments

- 2026-08-14: Created after BB-010. Added `file_id` to backup items (migration
  v2), `claimNextJob` now returns the job's user id, and `main.go` wires the
  hook to `fileStore.Verify`. Live smoke test: item with `fileId` 1 → job
  completed; item with `fileId` 9999 → item failed with "file not found".
