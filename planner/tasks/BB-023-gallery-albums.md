# BB-023 Gallery Albums (Collections card)

Status: `Done`
Type: `Feature`
Priority: `Medium`
Owner: `Unassigned`
Milestone: `Milestone 4: Gallery MVP`

## Goal

Give the Gallery the same side-swappable card layout as Music: a **Photos**
card (all backed-up photos, search, favorites, storage panel) and a
**Collections** card where photos can be grouped into albums that the user
creates, renames, and deletes.

## Checklist

- [x] Migration v10: `albums` + `album_files` tables (user-scoped, photo
      appears once per album, insertion order via `position`).
- [x] Store methods: `CreateAlbum`/`ListAlbums`/`GetAlbum`/`RenameAlbum`/
      `DeleteAlbum`/`AddAlbumFile`/`RemoveAlbumFile` with the same guards as
      playlists (blank-name rejection, cross-user 404s, foreign files
      rejected). Deleting a file cascades out of every album, and
      `DeleteUserData` clears a user's albums too.
- [x] Albums list and detail include `coverFileId` (the first photo) so the
      UI can show a cover thumbnail without loading every album's photos.
- [x] Routes: `GET/POST /api/albums`, `GET/PATCH/DELETE /api/albums/{id}`,
      `POST /api/albums/{id}/photos`, `DELETE /api/albums/{id}/photos/{fileId}`
      (remove renumbers so positions never gap).
- [x] Frontend: Gallery header gained Photos/Collections tabs over a paged
      horizontal ScrollView (same gesture as the Music cards).
- [x] Collections card: album tiles with cover thumbnail + photo count,
      create/rename/delete, and an album detail view (back button, add
      photos, per-photo remove, favorites, full-screen viewer over the
      album's photos).
- [x] "Add photos" picker: grid of every backed-up photo with checkmarks,
      already-in-album photos marked; the FAB is context-aware (add photos /
      new album / add to open album).
- [x] Verified with `go test ./...`, `go vet`, `tsc --noEmit`, an iOS Metro
      bundle export, and a live smoke test (create → add 3 photos → detail
      with positions → list shows cover → remove photo → rename → file delete
      cascades out of the album → delete album).

## Acceptance Criteria

- [x] Photos and Collections are side-swappable cards in the Gallery.
- [x] Albums can be created, renamed, and deleted from the app.
- [x] Photos can be added to and removed from an album.
- [x] Album tiles show a cover thumbnail and photo count.
- [x] Deleting a photo removes it from every album that contained it.

## Bugs / Risks

- Album ordering is fixed (newest first, insertion order within an album);
  no drag-to-reorder yet (same limitation as the initial playlist pass).
- Album covers always use the first photo; there is no manual cover picker.

## Comments

- 2026-08-14: Created per user request ("swappable card in photos — photos:
  all photos, collection: all albums, create/delete albums"). Mirrors the
  Music tab's three-card pager and the playlist store/route patterns.
