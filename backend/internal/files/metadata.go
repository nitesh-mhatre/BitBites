package files

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dhowden/tag"
)

// audioMetadata is the subset of embedded audio tags the store persists.
type audioMetadata struct {
	title, artist, album, genre string
	picture                     []byte
	hasArtwork                  bool
}

// extractMetadata reads a seekable audio file's embedded tags (ID3v1/v2,
// MP4, FLAC, OGG, …) and returns the fields the player shows. ok=false when
// there are no parseable tags, which covers non-audio files and untagged
// audio alike.
func extractMetadata(r io.ReadSeeker) (audioMetadata, bool) {
	m, err := tag.ReadFrom(r)
	if err != nil {
		return audioMetadata{}, false
	}
	meta := audioMetadata{
		title:  strings.TrimSpace(m.Title()),
		artist: strings.TrimSpace(m.Artist()),
		album:  strings.TrimSpace(m.Album()),
		genre:  strings.TrimSpace(m.Genre()),
	}
	if pic := m.Picture(); pic != nil && len(pic.Data) > 0 {
		meta.picture = pic.Data
		meta.hasArtwork = true
	}
	return meta, true
}

// artworkPath returns the on-disk path of the cached embedded cover art for a
// file. Like thumbnails, the path is derived from the file id only.
func (s *Store) artworkPath(userID, id int) string {
	return filepath.Join(s.userDir(0, userID), strconv.Itoa(id)+".art")
}

// ArtworkPath returns the on-disk path of the cached cover art for a file.
func (s *Store) ArtworkPath(userID, id int) string {
	return s.artworkPath(userID, id)
}

// saveArtwork writes extracted cover art to the cache and records that the
// file now has artwork.
func (s *Store) saveArtwork(userID, id int, data []byte) error {
	if err := os.WriteFile(s.artworkPath(userID, id), data, 0o644); err != nil {
		return err
	}
	_, err := s.db.Exec("UPDATE files SET has_artwork = 1 WHERE id = ? AND user_id = ?", id, userID)
	return err
}

// storeMetadata extracts embedded audio tags and the track duration from a
// stored file and persists them. Non-audio files are left untouched, and
// extraction problems are never fatal (the file stays, just untagged).
// Duration is measured even for untagged files, so MP3/FLAC/WAV uploads get
// a length without needing any tags.
func (s *Store) storeMetadata(userID, id int) error {
	f, err := s.Get(userID, id)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(f.ContentType, "audio/") {
		return nil
	}
	handle, err := s.openBytes(userID, id, f.DriveID)
	if err != nil {
		return nil // bytes missing: nothing to extract
	}
	defer handle.Close()

	meta, hasTags := extractMetadata(handle)
	duration, hasDuration := estimateDuration(handle, f.ContentType)
	if !hasTags && !hasDuration {
		return nil
	}

	if _, err := s.db.Exec(
		"UPDATE files SET title = ?, artist = ?, album = ?, genre = ?, duration_seconds = ? WHERE id = ? AND user_id = ?",
		nullableString(meta.title), nullableString(meta.artist), nullableString(meta.album),
		nullableString(meta.genre), nullableInt(duration, hasDuration),
		id, userID,
	); err != nil {
		return err
	}
	if meta.hasArtwork {
		return s.saveArtwork(userID, id, meta.picture)
	}
	return nil
}

// backfillAudioMetadata extracts embedded tags and durations for audio files
// uploaded before migration v8 (identified by a NULL duration), so legacy
// music gets the same treatment as new uploads on the next boot.
func (s *Store) backfillAudioMetadata() error {
	rows, err := s.db.Query(
		"SELECT id, user_id FROM files WHERE content_type LIKE 'audio/%' AND duration_seconds IS NULL",
	)
	if err != nil {
		return err
	}
	defer rows.Close()

	var ids, userIDs []int
	for rows.Next() {
		var id, userID int
		if err := rows.Scan(&id, &userID); err != nil {
			return err
		}
		ids = append(ids, id)
		userIDs = append(userIDs, userID)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for i, id := range ids {
		// Best effort: a corrupt or unreadable file simply stays untagged.
		_ = s.storeMetadata(userIDs[i], id)
	}
	return nil
}

// nullableString converts an empty string to nil so untagged fields serialize
// as JSON null instead of empty strings.
func nullableString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

// nullableInt converts a measured value to a pointer, or nil when it was not
// determined.
func nullableInt(value int, ok bool) *int {
	if !ok {
		return nil
	}
	return &value
}
