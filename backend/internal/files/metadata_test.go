package files

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
)

// taggedMP3 builds a minimal MP3 file with an ID3v2.3 tag carrying the given
// title/artist/album/genre and (optionally) a PNG cover picture. Enough for
// the tag parser to find real metadata without shipping a fixture file.
func taggedMP3(title, artist, album, genre string, artwork []byte) []byte {
	var frames []byte

	textFrame := func(id, value string) {
		frames = append(frames, id3v23Frame(id, append([]byte{0}, []byte(value)...))...)
	}
	textFrame("TIT2", title)
	textFrame("TPE1", artist)
	textFrame("TALB", album)
	if genre != "" {
		textFrame("TCON", genre)
	}

	if artwork != nil {
		apic := []byte{0} // ISO-8859-1 encoding
		apic = append(apic, "image/png"...)
		apic = append(apic, 0) // MIME terminator
		apic = append(apic, 3) // picture type: cover (front)
		apic = append(apic, 0) // empty description
		apic = append(apic, artwork...)
		frames = append(frames, id3v23Frame("APIC", apic)...)
	}

	header := []byte("ID3")
	header = append(header, 3, 0, 0) // version 2.3, no flags
	header = append(header, id3Syncsafe(len(frames))...)
	return append(header, append(frames, []byte("fake-mp3-audio-bytes")...)...)
}

func id3v23Frame(id string, data []byte) []byte {
	frame := make([]byte, 0, 10+len(data))
	frame = append(frame, id...)
	frame = append(frame,
		byte(len(data)>>24), byte(len(data)>>16), byte(len(data)>>8), byte(len(data)),
	)
	frame = append(frame, 0, 0) // no flags
	return append(frame, data...)
}

func id3Syncsafe(n int) []byte {
	return []byte{
		byte(n >> 21 & 0x7F),
		byte(n >> 14 & 0x7F),
		byte(n >> 7 & 0x7F),
		byte(n & 0x7F),
	}
}

func TestAudioMetadataExtractionOnUpload(t *testing.T) {
	store := newTestStore(t)

	png := []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 1, 2, 3}
	f, err := store.Create(1, "track.mp3", "audio/mpeg", 0, bytes.NewReader(taggedMP3("Midnight Drive", "The Drivers", "Night Roads", "Synthwave", png)))
	if err != nil {
		t.Fatal(err)
	}
	if f.Title == nil || *f.Title != "Midnight Drive" {
		t.Fatalf("expected title extracted, got %v", f.Title)
	}
	if f.Artist == nil || *f.Artist != "The Drivers" {
		t.Fatalf("expected artist extracted, got %v", f.Artist)
	}
	if f.Album == nil || *f.Album != "Night Roads" {
		t.Fatalf("expected album extracted, got %v", f.Album)
	}
	if f.Genre == nil || *f.Genre != "Synthwave" {
		t.Fatalf("expected genre extracted, got %v", f.Genre)
	}
	if !f.HasArtwork {
		t.Fatal("expected artwork flag set")
	}
	if _, err := os.Stat(store.ArtworkPath(1, f.ID)); err != nil {
		t.Fatalf("expected artwork cache written: %v", err)
	}

	// Non-audio files are never tagged.
	g, err := store.Create(1, "note.txt", "text/plain", 0, strings.NewReader("plain text"))
	if err != nil {
		t.Fatal(err)
	}
	if g.Title != nil || g.Artist != nil || g.Album != nil || g.Genre != nil || g.HasArtwork || g.DurationSeconds != nil {
		t.Fatalf("expected no metadata for non-audio file: %+v", g)
	}

	// Untagged audio keeps NULL tags (duration comes from the container).
	h, err := store.Create(1, "raw.wav", "audio/wav", 0, strings.NewReader("no tags here"))
	if err != nil {
		t.Fatal(err)
	}
	if h.Title != nil || h.HasArtwork {
		t.Fatalf("expected no metadata for untagged audio: %+v", h)
	}
}

func TestBackfillAudioMetadata(t *testing.T) {
	store := newTestStore(t)

	png := []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 9, 9}
	f, err := store.Create(1, "old.mp3", "audio/mpeg", 0, bytes.NewReader(taggedMP3("Old Song", "Old Artist", "Old Album", "Rock", png)))
	if err != nil {
		t.Fatal(err)
	}

	// Simulate a pre-v7 record: erase the tags and the artwork cache, then let
	// the boot-time backfill restore them.
	if _, err := store.db.Exec("UPDATE files SET title = NULL, artist = NULL, album = NULL, genre = NULL, duration_seconds = NULL, has_artwork = 0 WHERE id = ?", f.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(store.ArtworkPath(1, f.ID)); err != nil {
		t.Fatal(err)
	}

	if err := store.backfillAudioMetadata(); err != nil {
		t.Fatal(err)
	}

	restored, err := store.Get(1, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Title == nil || *restored.Title != "Old Song" || !restored.HasArtwork {
		t.Fatalf("expected backfill to restore metadata: %+v", restored)
	}
	if _, err := os.Stat(store.ArtworkPath(1, f.ID)); err != nil {
		t.Fatalf("expected artwork restored by backfill: %v", err)
	}
}

func TestArtworkEndpoint(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	png := []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 7, 7, 7}
	created := uploadFileWithType(t, mux, token, "cover.mp3", "audio/mpeg", string(taggedMP3("Cover Song", "Band", "Album", "Jazz", png)))

	// The upload response carries the extracted tags.
	if created.Title == nil || *created.Title != "Cover Song" || !created.HasArtwork {
		t.Fatalf("expected metadata in file record: %+v", created)
	}

	// Artwork is served with the right content type, via token fallback too.
	rr := doRequest(mux, "GET", fmt.Sprintf("/api/files/%d/artwork?token=%s", created.ID, token), "", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("expected image/png, got %q", ct)
	}
	if !bytes.HasPrefix(rr.Body.Bytes(), png) {
		t.Fatalf("expected artwork bytes, got %q", rr.Body.Bytes())
	}

	// Files without artwork (or without audio) return 404.
	plain := uploadFile(t, mux, token, "note.txt", "plain text")
	if rr := doRequest(mux, "GET", fmt.Sprintf("/api/files/%d/artwork", plain.ID), token, ""); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for non-audio artwork, got %d", rr.Code)
	}
	raw := uploadFile(t, mux, token, "raw.wav", "no tags")
	if rr := doRequest(mux, "GET", fmt.Sprintf("/api/files/%d/artwork", raw.ID), token, ""); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for untagged audio, got %d", rr.Code)
	}
}
