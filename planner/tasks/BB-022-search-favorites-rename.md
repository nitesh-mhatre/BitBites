# BB-022 Media Filtering Fixes + Search, Favorites, Rename, Storage, Download, Share

Status: `Done`
Type: `Feature`
Priority: `High`
Owner: `Unassigned`
Milestone: `Milestone 5: Documents and Music`

## Goal

Fix two content-type filtering bugs and add six usability features: search
everywhere, favorites/starred, rename files & folders, a storage breakdown,
download to device, and share from any tab.

## Bugs Fixed

- [x] Gallery showed audio files and documents as broken image tiles — the
      grid/viewer/counts now use only `image/*` files (the full list still
      feeds the storage-used bar).
- [x] Documents showed audio files — `isDocument` now excludes `audio/*` too.

## Checklist

- [x] Migration v9: `files.favorite` (0/1).
- [x] `SetFavorite` + `RenameFile` + `RenameFolder` store methods (user-scoped,
      rename rejects empty/whitespace and resolves name collisions).
- [x] Routes: `PUT /api/files/{id}/favorite`, extended `PATCH /api/files/{id}`
      (name — explicit-null detection via `json.RawMessage`), and
      `PATCH /api/folders/{id}` for renaming. Tests for all three.
- [x] api.ts: `favorite` field + `setFavorite`/`renameFile`/`renameFolder`
      helpers.
- [x] Search everywhere: type-to-filter search input on the Gallery, Documents,
      and Music Files cards (name + tag title/artist/album match).
- [x] Favorites: star toggle on files in Gallery (viewer), Documents (detail),
      and Music; favorites filter chips in each tab.
- [x] Rename: file rename in Documents detail and Music Files card; folder
      rename in Documents; inline modal with validation.
- [x] Storage breakdown: Dashboard shows photos/documents/music sizes with
      counts from the file list.
- [x] Download to device: share/download buttons in Gallery viewer, Documents
      detail, and Music player/Files via `expo-sharing` + `expo-file-system`
      (downloads to the local cache, then shares/saves).
- [x] Verified with `go test ./...`, `go vet`, `tsc --noEmit`, an iOS Metro
      bundle export, and a live smoke test (register → upload WAV with a
      measured duration → favorite → rename file → list shows the new name,
      favorite flag, and duration).

## Acceptance Criteria

- [x] Gallery shows only images; Documents shows only documents.
- [x] Any list can be searched and filtered to favorites.
- [x] Files and folders can be renamed from the app.
- [x] The dashboard breaks down storage by type.
- [x] Media can be downloaded/shared from every tab.

## Bugs / Risks

- Sharing uses the system share sheet (Expo Go compatible); "save to photos"
  works on device builds via the share sheet. Downloads land in the app cache,
  not a user-visible folder, on Expo Go.
- Folder rename keeps children intact (parent pointer untouched).

## Comments

- 2026-08-14: Created after the user reported the gallery/document filtering
  bugs and picked all six suggested features.
