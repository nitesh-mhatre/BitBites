# BB-020 Music Player, Playlists & File Manager

Status: `Review`
Type: `Feature`
Priority: `Medium`
Owner: `Unassigned`
Milestone: `Milestone 5: Documents and Music`

## Goal

Turn the Music tab into a real screen with three side-swappable cards: a
player with full controls, a playlist manager, and an audio file manager. Songs
uploaded to the server stream back to the phone (with HTTP range support for
seeking), and playlists live on the server so they survive across devices.

## Checklist

- [x] Backend migration v6: `playlists` + `playlist_files` tables in `files.db`.
- [x] Store methods: `CreatePlaylist`, `ListPlaylists`, `GetPlaylist`,
      `RenamePlaylist`, `DeletePlaylist`, `AddPlaylistFile` (deduped, insertion
      order), `RemovePlaylistFile`; all user-scoped with `ErrNotFound`.
- [x] Deleting a file also drops it from every playlist; `DeleteUserData`
      clears playlists too.
- [x] Routes: `GET/POST /api/playlists`, `GET/PATCH/DELETE /api/playlists/{id}`,
      `POST /api/playlists/{id}/files`, `DELETE /api/playlists/{id}/files/{fileId}`;
      add/remove return the playlist detail so clients update in place.
- [x] Store + HTTP tests for playlist CRUD, dedupe, ordering, cross-user
      isolation, and file-delete cascade.
- [x] Frontend: `expo-audio` installed (SDK 54 compatible); `Playlist` /
      `PlaylistTrack` / `PlaylistDetail` types + playlist helpers in `api.ts`.
- [x] New `src/music.tsx` screen with three horizontally paged cards
      (Player / Playlists / Files), header tabs + swipe navigation.
- [x] Player card: streaming playback, seek bar (tap/drag), play/pause,
      previous/next, shuffle, repeat off/all/one, volume, up-next queue list.
- [x] Playlist card: create/rename/delete playlists, open detail, play all,
      add/remove tracks, empty states.
- [x] Files card: audio files from the server, upload via
      `expo-document-picker` (audio/*), play, delete, add-to-playlist.
- [x] Verified with `go test ./...`, `go vet`, `tsc --noEmit`, an iOS Metro
      bundle export, and a live smoke test (upload → playlist → add track →
      detail → 206 range request on content).
- [x] Follow-up: built-in virtual "All songs" playlist that always contains
      every audio file on the server (auto-updates, no storage).
- [x] Follow-up: playlist reordering via `PUT /api/playlists/{id}/order`
      (validated track set, renumbers on remove) with up/down chevrons in the
      playlist detail that persist optimistically and roll back on failure.

## Acceptance Criteria

- [x] Songs upload to the server and appear in the Files card.
- [x] Tapping a song (or "Play all") streams it from the server with working
      seek, play/pause, next/previous, shuffle, repeat, and volume.
- [x] Playlists can be created, renamed, deleted, and populated from the
      backed-up files; a file can appear in many playlists but only once each.
- [x] Playlists are scoped per user (cross-user access returns 404/400).
- [x] Deleting a song removes it from every playlist and the current queue.

## Bugs / Risks

- Background playback is configured for dev/production builds (iOS
  `UIBackgroundModes: ["audio"]`); Expo Go itself only plays while
  foregrounded. Android plays in the background while the app process lives.
- Songs stream from the server, so very large files buffer briefly before
  playback; seeking is supported via HTTP range requests.
- Reordering uses up/down chevrons rather than drag-and-drop for reliability
  across platforms; the server accepts the full track list so a drag UI can
  be added later without backend changes.
- Embedded audio metadata (artist/album/artwork/genre/duration) is handled by
  BB-021; untagged files fall back to file names and the placeholder icon.

## Comments

- 2026-08-14: Created per user request. Playlists are server-backed (matching
  the backup-device architecture) and the existing `/api/files` upload +
  `http.ServeContent` range support was reused, so no new byte layout was
  needed. Music is distinguished from photos/documents by content type in the
  UI.
