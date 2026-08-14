# BB-021 Embedded Music Metadata (artist/album/artwork)

Status: `Done`
Type: `Feature`
Priority: `Medium`
Owner: `Unassigned`
Milestone: `Milestone 5: Documents and Music`

## Goal

Close the last open Milestone 5 item: read the embedded tags from uploaded
music (ID3v1/v2, MP4, FLAC, OGG, …) and show real titles, artist/album lines,
and cover art in the player instead of file names and a placeholder icon.

## Checklist

- [x] Added `github.com/dhowden/tag` (pure Go, no CGO) for tag parsing.
- [x] Migration v7: `files.title`, `files.artist`, `files.album` (NULL = none)
      and `files.has_artwork` (0/1).
- [x] `storeMetadata` extracts tags on upload and caches cover art to
      `<id>.art` next to the original bytes; metadata failures never fail an
      upload.
- [x] `backfillAudioMetadata` runs at boot for pre-v7 audio files (identified
      by NULL title), same pattern as the SHA-256 backfill.
- [x] `GET /api/files/{id}/artwork` serves cached cover art, falling back to
      on-demand extraction; token-query auth like thumbnails; 404 for files
      without artwork. Artwork cache removed on file delete and data reset.
- [x] `File` record exposes `title`/`artist`/`album`/`hasArtwork` in every
      response (upload, list, hash, playlist tracks).
- [x] Frontend: `BackedUpFile` fields + `fileArtworkUrl`; player card shows
      real cover art (fallback icon), tag title, and "Artist — Album"; track
      lists and pickers use tag titles with artist/album subtitles.
- [x] Follow-up: genre + duration. Migration v8 adds `files.genre` and
      `files.duration_seconds`; durations are measured from the container
      (MP3 frame headers/Xing, FLAC STREAMINFO, WAV chunks) so untagged files
      get a length too. Track lists show "Artist — Album · 3:42 · Genre" and
      the up-next queue shows each track's duration.
- [x] Verified with `go test ./...`, `go vet`, `tsc --noEmit`, an iOS Metro
      bundle export, and a live smoke test (hand-built ID3v2.3 MP3 → upload
      response carries title/artist/album/hasArtwork → artwork endpoint serves
      the embedded PNG as `image/png`).

## Acceptance Criteria

- [x] Uploading a tagged song stores and returns its title, artist, and album.
- [x] The player shows embedded cover art and the tag title/artist instead of
      the file name and placeholder.
- [x] Files and playlists list tag titles, falling back to file names.
- [x] Untagged audio and non-audio files are untouched (fields null/0).
- [x] Legacy audio gets tagged on the next server boot.

## Bugs / Risks

- Text tags, cover art, genre, and container duration are surfaced; lyrics
  and per-format extras are not (the tag library supports them). M4A/OGG have
  no duration yet since their containers are not measured.
- Boot-time backfill reads every untagged audio file once; acceptable for the
  Pi, matching the existing hash backfill pattern.

## Comments

- 2026-08-14: Created per user request to close the remaining Milestone 5
  item. Also used this pass to tidy the planner: board Review→Done cleanup,
  Milestone 1 frontend-run item verified via a live Expo dev server (served a
  dev iOS bundle), Milestone 3/4/5 marked complete.
