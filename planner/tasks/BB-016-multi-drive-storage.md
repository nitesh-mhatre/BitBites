# BB-016 Multi-Drive Storage (Two SD Cards)

Status: `Review`
Type: `Feature`
Priority: `High`
Owner: `Unassigned`
Milestone: `Milestone 3: Backup Intake`

## Goal

Support a second storage drive (e.g. a second SD card) so uploads are either
mirrored to both drives for redundancy or spread across them for capacity,
configurable per device at runtime.

## Checklist

- [x] Add drives/settings tables and `drive_id` column (migration v4).
- [x] Register extra drive roots from `BITBITES_DRIVE_DIRS` at startup; primary data root is always drive 0.
- [x] Mirror mode: write every upload to every online drive; read falls back across drives.
- [x] Independent mode: round-robin uploads across online drives.
- [x] `GET /api/drives` (mode + per-drive online status) and admin `PUT /api/drives/mode`.
- [x] Delete removes bytes from every drive; `DeleteUserData` covers all drives.
- [x] Store + HTTP tests for mirror, independent, online status, and invalid mode.
- [x] Update README with env var and API docs.

## Acceptance Criteria

- [x] With two drives in mirror mode, both hold every file and reads survive one drive being removed.
- [x] In independent mode uploads spread across drives.
- [x] Admin can switch modes at runtime; non-admin/invalid requests are rejected.
- [x] Verified with `go test ./...`, `go vet`, and a live smoke test (bytes present on both drive roots; independent uploads alternated drive ids).

## Bugs / Risks

- A failed mirror copy is tolerated (canonical copy kept); the drives API
  reports online status so admins can spot a missing card. No automatic
  re-sync of files that missed a mirror copy yet.
- Independent mode is round-robin, not free-space-aware.

## Comments

- 2026-08-14: Created after BB-013 per user request. Migration v4 adds
  `drives`, `settings`, and `files.drive_id`. `NewStore` accepts extra roots;
  `Create` mirrors or round-robins; `Open` falls back across drives. Live
  smoke test: mirror upload present in both roots; after switching to
  independent, six uploads alternated drive 0/drive 1.
