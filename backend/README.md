# BitBites Backend

Go HTTP API for the BitBites auth milestone.

## Run

```bash
go run ./cmd/bitbites-server
```

The server listens on `:8080` by default. Override with:

```bash
BITBITES_ADDR=:8081 go run ./cmd/bitbites-server
```

Auth data is stored in a SQLite database at `backend/data/auth.db` by default. On first start, any existing `backend/data/auth.json` from the old file-backed store is imported automatically so existing accounts keep working.

Uploaded file metadata lives in `backend/data/files.db`, and file bytes are stored under `backend/data/files/{userID}/{fileID}` (one directory per user, so an upload can never escape a drive root).

## Storage drives (two SD cards)

Set `BITBITES_DRIVE_DIRS` to a comma-separated list of extra storage roots (e.g. a second SD card mount point) in addition to the primary data dir:

```bash
BITBITES_DRIVE_DIRS=/mnt/sd2 ./backend
```

Drive 0 is always the primary data root. In **mirror** mode (default) every upload is written to every online drive so either card can serve the bytes; in **independent** mode uploads are spread round-robin across drives for more total capacity without redundancy. The mode is configurable at runtime by an admin via `PUT /api/drives/mode`, and `GET /api/drives` reports the mode and each drive's online status.

## Auth API

- `GET /api/auth/bootstrap` returns `{ "needsAdmin": true }` when no users exist.
- `POST /api/auth/register` creates the first admin user. After setup, this endpoint requires an admin bearer token to create additional users.
- `POST /api/auth/login` returns `{ token, user }`.
- `GET /api/auth/me` returns the current user for a bearer token.
- `POST /api/auth/logout` revokes the current bearer token.

## Admin API (admin bearer token required)

- `GET /api/admin/users` lists all users (no password hashes).
- `PATCH /api/admin/users/{id}` edits a user: `username`, `password`, `isAdmin`, `storageQuotaMB` (MB, 0 = unlimited). Demoting the last admin or changing your own role is rejected.
- `DELETE /api/admin/users/{id}` deletes a user and their sessions.
- `POST /api/admin/users/{id}/reset-data` wipes a user's backed-up data: every stored file (bytes on all drives, cached thumbnails, and metadata rows) is deleted, and the endpoint reports how many files were removed.

## Files API (bearer token required, scoped to the current user)

- `POST /api/files` uploads a file as a `multipart/form-data` field named `file`. Returns the stored file record, including the SHA-256 digest of the stored bytes. A per-user `storageQuotaMB` (0 = unlimited) is enforced, and a single upload is capped at 1 GiB.
- `GET /api/files` lists the current user's files (newest first).
- `GET /api/files/{id}/content` streams the file bytes (`Content-Type` from the upload). On web, a `?token=` query parameter is accepted as an alternative to the Authorization header so `<img>` tags can load authenticated content.
- `GET /api/files/{id}/thumbnail` serves a cached JPEG thumbnail when the background worker has generated one, otherwise falls back to on-demand generation (and serves the original bytes for undecodable formats).
- `GET /api/files/{id}/hash` recomputes the file's SHA-256 digest from disk and returns `{ file, verified }`, where `verified` is true only when the stored bytes still match the digest recorded at upload time.
- `DELETE /api/files/{id}` deletes the file, its cached thumbnail, and its bytes.

## Drives API (bearer token required)

- `GET /api/drives` returns `{ mode, drives: [{ id, path, online }] }`. `mode` is `mirror` or `independent`.
- `PUT /api/drives/mode` (admin only) switches the storage mode: `{ "mode": "mirror" }` or `{ "mode": "independent" }`.

Thumbnails are generated in the background by a worker (one image at a time,
keeping the Raspberry Pi happy) and cached as `<fileID>.thumb.jpg` next to the
original bytes. New raster images are queued automatically; pre-existing
uploads are backfilled on boot.

## Backup API (bearer token required, scoped to the current user)

- `POST /api/backups` enqueues a backup job: `{ "name": "photos", "items": [{ "name": "a.jpg", "size": 10, "fileId": 3 }] }`. Each item may carry an optional `fileId` linking it to an uploaded file; the worker then verifies that item against the file's stored SHA-256 digest instead of just marking it done.
- `GET /api/backups` lists the current user's jobs with per-status item counts.
- `GET /api/backups/{id}` returns one job with its items and their statuses/errors.

A background worker claims queued jobs one at a time and processes their items
sequentially. In-flight jobs and items are reset to queued/pending on boot so
interrupted backups resume where they left off.

## File record

```json
{
  "id": 1,
  "userId": 1,
  "name": "photo.jpg",
  "contentType": "image/jpeg",
  "size": 12345,
  "sha256": "b1f5...",
  "driveId": 0,
  "createdAt": "2026-08-13T18:51:17.544744162Z"
}
```
