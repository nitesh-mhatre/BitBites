# BB-017 Foreground Sync Scheduler

Status: `Review`
Type: `Feature`
Priority: `Medium`
Owner: `Unassigned`
Milestone: `Milestone 4: Gallery MVP`

## Goal

Let users schedule automatic backup: a sync window runs for a configurable
duration on a configurable interval (e.g. 10 minutes every hour), uploading
local photos that are not yet backed up, while the app is open.

## Checklist

- [x] Persist the set of uploaded photo URIs in AsyncStorage (survives restarts).
- [x] Persist sync settings (enabled, interval minutes, duration minutes).
- [x] `useSyncScheduler` foreground loop checks the schedule every 30 s and runs a window when due.
- [x] Sync window uploads pending local photos for the configured duration.
- [x] Backups screen: enable switch, interval/duration inputs, save button, last-sync time.
- [x] Gallery uses the same persistent tracking so manual uploads count as backed up.

## Acceptance Criteria

- [x] Photos uploaded once are never re-uploaded by the scheduler.
- [x] The schedule is configurable and persisted on the device.
- [x] Sync runs while the app is open (Expo Go compatible).
- [x] Verified with `tsc --noEmit`.

## Bugs / Risks

- Foreground only: with Expo Go there is no background execution. A later
  enhancement can swap the scheduler loop for `expo-background-task` behind
  the same `src/sync.ts` API without touching the UI.

## Comments

- 2026-08-14: Created after BB-013 per user request. `src/sync.ts` owns
  uploaded-photo tracking and schedule persistence; `useSyncScheduler` in
  App.tsx drives foreground windows; the Backups screen edits the schedule.
