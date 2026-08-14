# BB-008 Gallery Shell

Status: `Done`
Type: `Feature`
Priority: `Medium`
Owner: `Unassigned`
Milestone: `Milestone 4: Gallery MVP`

## Goal

Create the first authenticated gallery screen for backed-up photos and videos.

## Checklist

- [x] Add authenticated app navigation.
- [x] Add media list endpoint.
- [x] Add empty gallery screen.
- [x] Display uploaded media metadata.
- [x] Show backup status badges.

## Acceptance Criteria

- [x] Logged-in users can open gallery.
- [x] Empty state is clear.
- [x] Media list renders without layout overlap on mobile.

## Bugs / Risks

- Needs upload API before real media can appear. (Resolved: BB-006 shipped the
  upload API together with the gallery screen.)

## Comments

- 2026-08-13: Backlog task created.
- 2026-08-13: Implemented with BB-006. Bottom-tab navigation (Home, Gallery,
  Documents, Music, Settings, Admin-for-admins), Gallery screen picks photos
  via `expo-image-picker`, uploads them, and shows a server photo grid with
  per-photo delete and pull-to-refresh.
