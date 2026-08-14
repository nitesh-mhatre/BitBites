# BB-013 Gallery Hash Display & Verification

Status: `Review`
Type: `Feature`
Priority: `Low`
Owner: `Unassigned`
Milestone: `Milestone 4: Gallery MVP`

## Goal

Surface each backed-up photo's SHA-256 digest in the gallery viewer and let
users re-verify the stored bytes against the server on demand.

## Checklist

- [x] Add `sha256` to the frontend `BackedUpFile` type and `getFileHash` helper (with BB-010).
- [x] Show the abbreviated hash in the photo viewer footer for server photos.
- [x] Add a Verify action that calls `GET /api/files/{id}/hash` and reports intact/mismatch.
- [x] Reset the verify state when navigating between photos.

## Acceptance Criteria

- [x] Server photos show their SHA-256 digest in the viewer.
- [x] Tapping Verify reports "✓ Intact" when the bytes match and "✗ Mismatch" otherwise.
- [x] Local (not-yet-uploaded) photos are unaffected.
- [x] Verified with `tsc --noEmit`.

## Bugs / Risks

- None yet.

## Comments

- 2026-08-14: Created after BB-010. The gallery photo viewer now shows
  `sha256 <first-12-chars>…` for server photos with a Verify button that
  calls the hash endpoint and renders Intact/Mismatch.
