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

Uploaded file metadata lives in `backend/data/files.db`, and file bytes are stored under `backend/data/files/{userID}/{fileID}` (one directory per user, so an upload can never escape the data root).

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
- `POST /api/admin/users/{id}/reset-data` wipes a user's backed-up data (stub until file storage lands in BB-006).

## Files API (bearer token required, scoped to the current user)

- `POST /api/files` uploads a file as a `multipart/form-data` field named `file`. Returns the stored file record, including the SHA-256 digest of the stored bytes. A per-user `storageQuotaMB` (0 = unlimited) is enforced, and a single upload is capped at 1 GiB.
- `GET /api/files` lists the current user's files (newest first).
- `GET /api/files/{id}/content` streams the file bytes (`Content-Type` from the upload). On web, a `?token=` query parameter is accepted as an alternative to the Authorization header so `<img>` tags can load authenticated content.
- `GET /api/files/{id}/hash` recomputes the file's SHA-256 digest from disk and returns `{ file, verified }`, where `verified` is true only when the stored bytes still match the digest recorded at upload time.
- `DELETE /api/files/{id}` deletes the file and its bytes.

## File record

```json
{
  "id": 1,
  "userId": 1,
  "name": "photo.jpg",
  "contentType": "image/jpeg",
  "size": 12345,
  "sha256": "b1f5...",
  "createdAt": "2026-08-13T18:51:17.544744162Z"
}
```
