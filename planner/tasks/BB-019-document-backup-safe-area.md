# BB-019 Document Backup & Safe-Area Fix

Status: `Review`
Type: `Feature`
Priority: `Medium`
Owner: `Unassigned`
Milestone: `Milestone 5: Documents and Music`

## Goal

Make the Documents tab a real screen: users manually back up documents, organize
them into folders and subfolders, see a recent-documents list, and open any
document in an app of their choosing. Also fix the status-bar overlap so no
screen draws under the clock/network indicators.

## Checklist

- [x] Wrap every tab screen in a top safe-area inset (new `ScreenShell`) so content never overlaps the status bar.
- [x] Backend migration v5: `folders` table + `files.folder_id`.
- [x] Store methods: `CreateFolder`, `ListFolders`, `DeleteFolder` (recursive, files move to root), `MoveFile`; user-scoped.
- [x] Routes: `GET/POST /api/folders`, `DELETE /api/folders/{id}`, `PATCH /api/files/{id}` (move), all authenticated and per-user.
- [x] `BackedUpFile.folderId` + `Folder` type and `listFolders`/`createFolder`/`deleteFolder`/`moveFile` helpers in `api.ts`.
- [x] Documents screen: manual upload via `expo-document-picker` (drops into the current folder).
- [x] Folder/subfolder navigation with breadcrumb (Root / A / B), New Folder modal, folder + document delete.
- [x] Recent documents list (newest non-image files).
- [x] Tap a document: download to cache and open the OS app picker via `expo-sharing` (web opens the URL).
- [x] Verified with `go test ./...`, `go vet`, `tsc --noEmit`, and an iOS Metro bundle.

## Acceptance Criteria

- [x] No screen content overlaps the status bar (clock/battery/network).
- [x] A user can create nested folders, upload documents into them, and see them listed.
- [x] Deleting a folder removes its subtree but keeps the files (moved to root).
- [x] Recent documents opens in another installed app (e.g. a PDF viewer, Files).
- [x] Folders and files are scoped per user (cross-user access returns 404/400).

## Bugs / Risks

- Opening a document downloads the whole file to the app cache first, so very
  large files take a moment before the app picker appears.
- `expo-sharing` is not available on web; the web path opens the file URL in a
  new tab instead.

## Comments

- 2026-08-14: Created after BB-018 per user request. Folders share the existing
  files store (no new drive or byte layout); documents are distinguished from
  photos by content type in the UI.
