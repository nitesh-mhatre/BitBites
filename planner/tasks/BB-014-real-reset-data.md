# BB-014 Real Reset-Data

Status: `Review`
Type: `Feature`
Priority: `Medium`
Owner: `Unassigned`
Milestone: `Milestone 2: Admin/User Management`

## Goal

Make the admin "reset data" action actually delete a user's backed-up files
(bytes on every drive, cached thumbnails, and metadata rows) instead of being
a no-op stub.

## Checklist

- [x] Add `files.Store.DeleteUserData(userID)` returning the number of files removed.
- [x] Wire it into the auth reset-data endpoint via a `SetDataResetter` hook (avoids an auth→files import cycle).
- [x] Update the auth store test for the injected resetter.
- [x] Add files store tests for DeleteUserData (bytes on all drives, thumbnails, other users untouched).
- [x] Update README.

## Acceptance Criteria

- [x] Admin reset-data deletes the user's files and reports the count removed.
- [x] Other users' data survives.
- [x] Without the injected resetter the endpoint keeps its old no-op behavior.
- [x] Verified with `go test ./...`, `go vet`, and a live smoke test ("Removed 7 backed-up file(s)").

## Bugs / Risks

- The auth package cannot import files (files imports auth), hence the
  callback injection wired in `main.go`.

## Comments

- 2026-08-14: Created after BB-013. `DeleteUserData` removes rows and bytes on
  all registered drives plus thumbnails. `main.go` wires it via
  `store.SetDataResetter`. Live smoke test: reset reported 7 files removed and
  the file list came back empty.
