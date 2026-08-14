# BB-010 SHA-256 Upload Verification

Status: `Review`
Type: `Feature`
Priority: `Medium`
Owner: `Unassigned`
Milestone: `Milestone 3: Backup Intake`

## Goal

Verify that uploaded files arrive intact by computing a SHA-256 digest at
upload time, storing it, and letting clients re-verify the stored bytes on
demand.

## Checklist

- [x] Add `sha256` column (migration v2) and compute the digest while streaming uploads.
- [x] Backfill digests for pre-migration file records on store open.
- [x] Expose `sha256` in file records (upload, list, hash responses).
- [x] Add `GET /api/files/{id}/hash` endpoint returning `{ file, verified }`.
- [x] Add store tests (hash storage, corruption detection, legacy backfill).
- [x] Add HTTP test for the hash endpoint (auth, 404, verified result).
- [x] Add `sha256` to the frontend `BackedUpFile` type and a `getFileHash` helper.
- [x] Update backend README (hash field + endpoint).

## Acceptance Criteria

- [x] Uploaded files carry a SHA-256 digest matching their bytes.
- [x] `GET /api/files/{id}/hash` reports `verified: true` for intact files.
- [x] Corrupted or missing files do not report as verified.
- [x] Existing databases upgrade cleanly and legacy records get backfilled.
- [x] Verified with `go test ./...`, `go vet`, `tsc --noEmit`, and a live smoke test.

## Bugs / Risks

- Legacy files whose bytes are missing keep an empty hash, so they surface as
  unverifiable rather than silently "verified".
- Verification is on-demand; the backup worker can call `Verify` later when
  real backup processing lands.

## Comments

- 2026-08-14: Created after BB-007. Computes SHA-256 while streaming the
  upload into the temp file (no extra disk pass), stores it in a new `sha256`
  column (migration v2), and backfills digests for records that predate the
  column. New `GET /api/files/{id}/hash` endpoint recomputes the digest from
  disk and returns `{ file, verified }`; verification is user-scoped like
  every other file route. Verified with `go test ./...`, `go vet`,
  `tsc --noEmit`, and a live server smoke test (upload → hash matches
  `sha256sum` → verify true → v1 database migration boots cleanly).
