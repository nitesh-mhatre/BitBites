# Progress Log

## 2026-08-14

Status: `Done`

- Implemented BB-023: gallery albums.
- The Gallery now has the same side-swappable card layout as Music: a
  Photos card (all backed-up photos, search, favorites, storage panel) and a
  Collections card with album tiles (cover thumbnail + photo count) that can
  be created, renamed, and deleted. Opening an album shows its photos with
  add/remove, favorites, and the full-screen viewer over the album's photos.
  Backend: migration v10 adds `albums` + `album_files` (user-scoped, photo
  once per album, insertion order), with `coverFileId` on album records so
  tiles show covers without loading every album; deleting a photo cascades
  out of every album and data reset clears albums. Routes mirror playlists:
  `GET/POST /api/albums`, `GET/PATCH/DELETE /api/albums/{id}`, `POST
  /api/albums/{id}/photos`, `DELETE /api/albums/{id}/photos/{fileId}`.
  Verified with `go test ./...`, `go vet`, `tsc --noEmit`, an iOS Metro
  bundle export, and a live smoke test (create → add 3 photos → cover in
  list → remove/rename → file-delete cascade → delete album).
- Implemented BB-022: media filtering fixes + six usability features.
- Bug fix: the Gallery rendered every server file (including audio and
  documents) as a photo tile — the grid, viewer, and counts now use only
  `image/*` files (the full list still feeds the storage-used bar). Bug fix:
  the Documents `isDocument` filter included `audio/*`, so music appeared in
  the document lists — now excluded.
- Migration v9 adds `files.favorite`. New routes: `PUT /api/files/{id}/favorite`,
  extended `PATCH /api/files/{id}` for renaming (explicit-null detection via
  `json.RawMessage`), and `PATCH /api/folders/{id}` for folder renames;
  store methods `SetFavorite`/`RenameFile`/`RenameFolder` with user scoping
  and collision handling. All covered by store + HTTP tests.
- Frontend: type-to-filter search on the Gallery, Documents, and Music Files
  cards (name + tag title/artist/album); favorites filter chips in each tab;
  star toggles in the Gallery viewer, Documents detail, and Music; inline
  rename modals (file in Documents + Music, folder in Documents); a Dashboard
  storage breakdown (photos/documents/music sizes with counts); and
  download/share from the Gallery viewer, Documents detail, and Music
  player/Files via `expo-sharing` + `expo-file-system`.
- Verified with `go test ./...`, `go vet`, `tsc --noEmit`, an iOS Metro
  bundle export, and a live smoke test (register → upload WAV with a measured
  duration → favorite → rename → list shows the new name, favorite flag, and
  duration).
- Implemented BB-021: embedded music metadata.
- Audio uploads now have their embedded tags (ID3v1/v2, MP4, FLAC, OGG, …)
  extracted via `github.com/dhowden/tag`: migration v7 adds `title`/`artist`/
  `album`/`has_artwork` to `files`, boot backfills legacy audio, and
  `GET /api/files/{id}/artwork` serves cached cover art (on-demand fallback,
  token-query auth, cleaned up on delete/reset). The player shows real cover
  art and "Artist — Album" with the tag title, and track lists/pickers use tag
  titles with artist/album subtitles (file name fallback). Verified with `go
  test ./...`, `go vet`, `tsc --noEmit`, a Metro export, and a live smoke test
  (hand-built ID3v2.3 MP3: upload response carried title/artist/album, artwork
  endpoint served the embedded PNG).
- Planner cleanup: board Review column emptied (all tasks Done); Milestone 1's
  "run frontend locally" item verified by booting the Expo dev server and
  serving a dev iOS bundle; Milestones 3/4/5 marked Done.
- Follow-up: duration & genre. Migration v8 adds `files.genre` and
  `files.duration_seconds`; durations are measured from the container (MP3
  frame headers with Xing frame counts or bitrate estimates, FLAC STREAMINFO,
  WAV chunks) so even untagged files get a length, and genre comes from tags.
  Track lists show "Artist — Album · 3:42 · Genre" and the up-next queue shows
  each track's duration.
- Follow-up: playlist reordering. New `PUT /api/playlists/{id}/order` sets the
  exact track order (validated set, no duplicates) and removals renumber so
  positions never gap. The playlist detail gained up/down chevrons that
  reorder optimistically and roll back on failure.
- Implemented BB-020: music player, playlists & file manager.
- Follow-up: background playback is now configured for dev/production builds
  (iOS `UIBackgroundModes: ["audio"]` in `app.json`; `shouldPlayInBackground`
  already requested at runtime). Expo Go itself still only plays foregrounded.
  The Playlists card also gained a built-in, virtual "All songs" playlist that
  always mirrors every audio file on the server (no storage, never stale; no
  add/remove since it updates automatically).
- The Music tab became a real screen with three side-swappable cards (paged
  horizontally with header tabs): Player, Playlists, and Files. Songs uploaded
  through the existing `/api/files` endpoint stream back via the content
  endpoint, whose `http.ServeContent` already speaks HTTP range requests, so
  seeking works with no byte-layout changes. Playback uses `expo-audio`
  (`useAudioPlayer` + `useAudioPlayerStatus`): tap/drag seek bar, play/pause,
  previous/next (restart-if-3s rule), shuffle, repeat off/all/one, volume, and
  an up-next queue. Playlists are server-backed (migration v6 adds `playlists`
  and `playlist_files`): create/rename/delete, play all, add/remove tracks
  (deduped, insertion order), per-user scoping, and deleting a file cascades
  out of every playlist and the current queue. Verified with `go test ./...`,
  `go vet`, `tsc --noEmit`, an iOS Metro bundle export, and a live smoke test
  (upload → playlist → add track → detail → 206 range request).
- Implemented BB-019: document backup & safe-area fix.
- All tab screens are now wrapped in a top safe-area inset (ScreenShell) so
  content no longer overlaps the clock/network indicators. The Documents tab
  became a real screen: manual uploads via `expo-document-picker` (dropped
  into the folder you are viewing), folder/subfolder navigation with a
  breadcrumb, New Folder modal, folder + document delete, a recent-documents
  list, and open-in-other-app via `expo-sharing` after downloading to cache
  (web opens the URL). Backend gained folders: migration v5 adds a `folders`
  table and `files.folder_id`, with user-scoped `GET/POST /api/folders`,
  `DELETE /api/folders/{id}` (recursive; files move to root), and
  `PATCH /api/files/{id}` to move a file into a folder. Verified with
  `go test ./...`, `go vet`, `tsc --noEmit`, and an iOS Metro bundle.
- Implemented BB-018: home dashboard & settings reorganization.
- System settings (the automatic-sync schedule) moved from the Backups tab
  into the Settings tab's new "System" panel. The Admin tab gained a
  "Storage / RAID" panel that reads `GET /api/drives` and switches
  mirror/independent mode via `PUT /api/drives/mode`, listing each drive with
  online/offline status. Home was renamed Dashboard, now shows the RAID
  mechanism (mode + drives), memory details (storage used/quota bar plus
  drive and file counts), and absorbed "Back up now" + the backup jobs list
  from the removed Backups tab. Gallery is now the landing tab
  (`initialRouteName="Gallery"`). Verified with `tsc --noEmit`.
- Implemented BB-014: real reset-data.
- The admin reset-data endpoint now deletes a user's stored files for real
  (bytes on every drive, cached thumbnails, and metadata rows). The files
  store gained `DeleteUserData`, injected into the auth store via
  `SetDataResetter` to avoid an auth→files import cycle. Live smoke test:
  reset reported "Removed 7 backed-up file(s)" and the file list came back
  empty.
- Implemented BB-016: multi-drive storage (two SD cards).
- Migration v4 adds `drives`, `settings`, and `files.drive_id`. Extra drive
  roots come from `BITBITES_DRIVE_DIRS`; drive 0 is always the primary root.
  In mirror mode every upload is written to every online drive and reads fall
  back across drives; in independent mode uploads spread round-robin. New
  `GET /api/drives` and admin `PUT /api/drives/mode`. Verified live: a mirror
  upload landed in both drive roots, and after switching to independent six
  uploads alternated drive 0/drive 1.
- Implemented BB-015: backup status screen.
- New Backups tab: job list with status badges and progress counts, per-item
  detail modal (statuses + errors), pull-to-refresh, and "Back up now" which
  enqueues every stored file as an item with its `fileId` so the worker
  SHA-256-verifies them.
- Implemented BB-017: foreground sync scheduler.
- `src/sync.ts` persists the set of uploaded photo URIs and the sync schedule
  (enabled, interval minutes, duration minutes) in AsyncStorage. A
  `useSyncScheduler` loop in the app checks the schedule every 30 s while the
  app is open and, when a window is due, uploads not-yet-backed-up local
  photos for the configured duration. The Backups screen edits the schedule
  (e.g. run 10 min every hour) and shows the last sync start. Gallery uploads
  use the same persistent tracking so nothing is ever re-uploaded.
- Verified with `go test ./...`, `go vet`, `tsc --noEmit`, and a live smoke
  test of drives/reset-data.
- Implemented BB-011: backup worker verification.
- Backup items gain an optional `fileId` (migration v2 in `backups.db`); `claimNextJob` now returns the job's user id, and `ProcessItem` is `func(userID, item) error`. `main.go` wires the hook to the files store's `Verify`, so backed-up items referencing an uploaded file are checked against its SHA-256 digest — items with a missing/corrupt file fail with a useful message, items without a file id pass through as before.
- Implemented BB-012: thumbnail generation worker.
- Files store gains `thumbnail_status` (migration v3, existing images backfilled); new raster uploads are queued `pending`, and a new background worker (one file at a time, like the backup worker) generates and caches `<fileID>.thumb.jpg`. The thumbnail endpoint serves the cache when ready and falls back to on-demand generation (original bytes for undecodable formats). Deletes remove the cached thumb; interrupted `processing` jobs reset to `pending` on boot.
- Implemented BB-013: gallery hash display.
- Gallery photo viewer shows `sha256 <first-12-chars>…` for server photos with a Verify button that calls `GET /api/files/{id}/hash` and reports ✓ Intact / ✗ Mismatch.
- Verified with `go test ./...`, `go vet`, `tsc --noEmit`, and a live smoke test (PNG upload → cached JPEG thumbnail served; backup item with valid `fileId` completes; item with `fileId` 9999 fails with "file not found").
- Implemented BB-010: SHA-256 upload verification.
- Backend: files store computes a SHA-256 digest while streaming each upload (no extra disk pass) and stores it in a new `sha256` column (migration v2); legacy records get backfilled on store open. New `GET /api/files/{id}/hash` endpoint recomputes the digest from disk and returns `{ file, verified }`, user-scoped like every other file route. `sha256` is now part of every file record (upload/list/hash).
- Frontend: `BackedUpFile` gains `sha256`; added a `getFileHash` helper.
- Verified with `go test ./...`, `go vet`, `tsc --noEmit`, and a live server smoke test (upload digest matches `sha256sum`, verify returns true, and the pre-existing v1 `files.db` migrates and boots cleanly).
- Implemented BB-007: backup job queue.
- Backend: new `internal/backup` package (SQLite metadata in `data/backups.db`). Job statuses (queued/running/completed/failed) and item statuses (pending/processing/completed/failed) with per-item error messages. Endpoints `POST /api/backups` (enqueue with item list) and `GET /api/backups` / `GET /api/backups/{id}` (job list with progress counts + detail with items), all bearer-token scoped to the requesting user.
- Worker: placeholder loop claims one queued job at a time and walks items sequentially (low concurrency for the Pi), marking each item completed; a `ProcessItem` hook is where real backup logic plugs in later. On startup, in-flight jobs/items are reset to queued/pending so interrupted backups resume, and completed items are skipped.
- Verified with `go test ./...`, `go vet`, and a live server smoke test of the enqueue → progress → completed flow.

## 2026-08-13

Status: `In Progress`

- Implemented BB-006: file upload API and wired the Gallery tab to it.
- Backend: new `internal/files` package (SQLite metadata in `data/files.db`, bytes under `data/files/{userID}/{id}`), authenticated upload/list/content/delete endpoints scoped per user, 1 GiB per-file cap, per-user storage-quota enforcement, and `?token=` fallback on the content endpoint for web `<img>` loading.
- Frontend: upgraded tabs to `@react-navigation/bottom-tabs` (Home, Gallery, Documents, Music, Settings, Admin-for-admins) with Ionicons; Gallery screen picks photos from the device via `expo-image-picker`, uploads them to the server, and shows a server photo grid with per-photo delete and pull-to-refresh.
- Verified with `go test ./...`, `go vet`, `tsc --noEmit`, an Expo bundle export, and a live server smoke test of the full upload/list/content/delete flow.
- Implemented BB-009: admin user editing & storage quota.
- Backend: `PATCH /api/admin/users/{id}` (username/password/isAdmin/storageQuotaMB) and `POST /api/admin/users/{id}/reset-data` (stub for BB-006), schema migration v2 adds `storage_quota_mb`.
- Guards: cannot demote the last admin, cannot change your own role, cannot delete yourself.
- Frontend: edit modal (username, password, admin switch, quota) + reset-data action in the admin screen; each row shows quota.
- Improved login/register UI: logo badge, card form with shadows, show/hide password toggle.
- Verified with `go test ./...`, `go vet`, `tsc --noEmit`, and live server smoke test.
- Implemented BB-005: admin user management.
- Backend: added `GET /api/admin/users` and `DELETE /api/admin/users/{id}` (admin-only, with last-admin and self-delete guards); create-user reuses token-scoped `/api/auth/register`.
- Frontend: added admin screen (user list, create-user form, delete actions) reachable from Home for admins; no new navigation dependency.
- Added HTTP permission tests; `go test ./...`, `go vet`, and `tsc --noEmit` all pass.
- Implemented BB-004: replaced file-backed auth store with SQLite.
- Added `modernc.org/sqlite` (pure-Go, no CGO) and rewrote `internal/auth/store.go` as a SQLite `Store`.
- Added users/sessions schema with a `PRAGMA user_version` migration runner.
- Added one-time import of existing `data/auth.json` (preserves the current `nitesh` admin account on first boot).
- Rewrote store tests as SQLite integration tests; `go test ./...` and `go vet` pass.
- Smoke-tested the live server: bootstrap, 401 on bad login, 403 on unauthenticated register all correct.
- Created initial BitBites auth milestone scaffold.
- Added Go backend structure with register, login, logout, and current-user endpoints.
- Added Expo frontend structure with register, login, session restore, and logout screens.
- Added project `.gitignore`.
- Added planner folder, task board, milestone checklist, bug log, and local run scripts.
- Added root install scripts for backend Go modules and frontend npm packages.
- Improved local scripts for WSL diagnostics and LF shell-script line endings.
- Pinned frontend dependencies to Expo SDK 54 and made scripts print the project-local Expo version.
- Updated frontend runner to default WSL Expo Go sessions to tunnel mode and warn about phone-to-localhost API URLs.
- Added network helper script and connection hints for phone-to-backend testing across LAN/WSL.
- Improved network helper to warn that WSL private IPs are usually not phone-reachable and to show Windows LAN candidates.
- Simplified network helper output with a recommended phone health URL and exact frontend command.
- Added Windows admin scripts to create and clear a WSL backend port-forward for phone testing.

### Notes

- Local machine currently does not have Go, Node, npm, or gofmt on PATH, so test execution is pending until the toolchains are installed.
