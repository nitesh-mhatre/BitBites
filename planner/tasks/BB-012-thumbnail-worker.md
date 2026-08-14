# BB-012 Thumbnail Generation Worker

Status: `Review`
Type: `Feature`
Priority: `Medium`
Owner: `Unassigned`
Milestone: `Milestone 4: Gallery MVP`

## Goal

Generate and cache JPEG thumbnails for uploaded images in the background so
the gallery loads small cached tiles instead of decoding full-size photos on
every request.

## Checklist

- [x] Add `thumbnail_status` column (migration v3, with backfill for existing images).
- [x] Queue new raster images as `pending` at upload time.
- [x] Add a worker that claims one pending file at a time and caches `<id>.thumb.jpg`.
- [x] Mark undecodable formats (e.g. HEIC) `failed` so they are not retried forever.
- [x] Reset interrupted `processing` thumbnails to `pending` on boot.
- [x] Serve the cached thumbnail from the endpoint, falling back to on-demand generation.
- [x] Remove the cached thumbnail when the file is deleted.
- [x] Add store + worker tests and update README.

## Acceptance Criteria

- [x] Uploaded images get a cached JPEG thumbnail without blocking the upload.
- [x] The thumbnail endpoint serves the cached image once ready.
- [x] Undecodable images fall back to on-demand generation/original bytes.
- [x] Verified with `go test ./...`, `go vet`, and a live smoke test (PNG upload → cached JPEG served).

## Bugs / Risks

- Thumbnails are JPEGs; formats Go cannot decode (HEIC/WebP) are marked failed
  and the endpoint falls back to serving the original bytes, so gallery tiles
  still work.

## Comments

- 2026-08-14: Created after BB-010 to close the "Prepare thumbnail worker
  task" milestone item. New `files.Worker` mirrors the backup worker pattern
  (one file at a time, low concurrency for the Raspberry Pi). Verified live:
  PNG upload → worker cached a JPEG → `GET /api/files/{id}/thumbnail` served
  it with `Content-Type: image/jpeg`.
