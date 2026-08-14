# BB-018 Home Dashboard & Settings Reorganization

Status: `Review`
Type: `Feature`
Priority: `Medium`
Owner: `Unassigned`
Milestone: `Milestone 4: Gallery MVP`

## Goal

Reorganize the app's screens so system settings live in the Settings tab,
RAID/storage-mode selection lives in the Admin tab, the Home tab (renamed
Dashboard) shows the RAID mechanism and memory details plus backup jobs, the
Gallery tab is the landing page, and the Backups tab is removed.

## Checklist

- [x] Move the sync schedule (system settings) from the Backups tab to the Settings tab ("System" panel).
- [x] Rename Home to Dashboard; Dashboard shows RAID mechanism (mode + per-drive status) and memory details (storage used/quota bar + drive/file counts).
- [x] Move "Back up now" and the backup jobs list (with detail modal) from the Backups tab onto the Dashboard.
- [x] Gallery tab is the landing page (`initialRouteName="Gallery"`).
- [x] Remove the Backups tab entirely.
- [x] Admin tab gains a "Storage / RAID" panel: mirror/independent mode selection via `PUT /api/drives/mode`.
- [x] Admin tab lists each drive with its path and online/offline status (`GET /api/drives`).
- [x] Verified with `tsc --noEmit`.

## Acceptance Criteria

- [x] Settings tab contains the automatic-sync schedule; saving persists via `src/sync.ts` and the foreground scheduler still runs.
- [x] Only admins can change the storage mode (Admin tab is admin-only and the endpoint enforces it).
- [x] The app opens on the Gallery tab; Dashboard shows live storage mode, drive health, used/quota storage, and backup jobs.

## Bugs / Risks

- Dashboard fetches drive/file/job totals on mount and pull-to-refresh; no live
  polling (revisit if users want automatic updates).
- Unused legacy styles (`home`, `homeActions`, `role`, `placeholderWrap`) were
  left in the stylesheet; harmless but candidates for cleanup.

## Comments

- 2026-08-14: Created after BB-017 per user request. `getDrives`/`setDriveMode`
  were already in `api.ts` but had no UI; the sync-schedule panel moved from
  BackupsScreen to SettingsScreen unchanged.
- 2026-08-14: Follow-up per user request — Home renamed Dashboard and absorbed
  "Back up now" + the jobs list from the removed Backups tab; Gallery is now
  the landing tab.
