package files

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := NewStore(filepath.Join(t.TempDir(), "files.db"), filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func TestCreateListOpenDelete(t *testing.T) {
	store := newTestStore(t)

	f, err := store.Create(7, "photo.jpg", "image/jpeg", 0, strings.NewReader("jpeg-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if f.ID == 0 || f.Name != "photo.jpg" || f.Size != 10 {
		t.Fatalf("unexpected file: %+v", f)
	}

	files, err := store.ListByUser(7)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name != "photo.jpg" {
		t.Fatalf("unexpected list: %+v", files)
	}

	// Other users cannot see the file.
	others, err := store.ListByUser(8)
	if err != nil {
		t.Fatal(err)
	}
	if len(others) != 0 {
		t.Fatalf("expected no files for user 8, got %+v", others)
	}

	handle, meta, err := store.Open(7, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer handle.Close()
	buf := new(bytes.Buffer)
	if _, err := buf.ReadFrom(handle); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "jpeg-bytes" || meta.ContentType != "image/jpeg" {
		t.Fatalf("unexpected content %q or meta %+v", buf.String(), meta)
	}

	// Cross-user access is denied.
	if _, _, err := store.Open(8, f.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-user open, got %v", err)
	}

	deleted, err := store.Delete(7, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !deleted {
		t.Fatal("expected delete to succeed")
	}
	if _, err := os.Stat(store.diskPath(0, 7, f.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected file removed from disk, got %v", err)
	}
	if deleted, err := store.Delete(7, f.ID); err != nil || deleted {
		t.Fatalf("expected repeat delete to be a no-op, got deleted=%v err=%v", deleted, err)
	}
}

func TestCreateEnforcesQuota(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Create(1, "a.bin", "application/octet-stream", 1, strings.NewReader(strings.Repeat("x", 900*1024))); err != nil {
		t.Fatal(err)
	}
	// The 1 MiB quota is now exceeded by a second ~900 KiB file.
	if _, err := store.Create(1, "b.bin", "application/octet-stream", 1, strings.NewReader(strings.Repeat("x", 900*1024))); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("expected ErrQuotaExceeded, got %v", err)
	}
}

func TestCreateStoresSHA256(t *testing.T) {
	store := newTestStore(t)

	// "abc" has a well-known SHA-256 digest, so a mismatch is obvious.
	const content = "abc"
	f, err := store.Create(1, "note.txt", "text/plain", 0, strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(content))
	expected := hex.EncodeToString(sum[:])
	if f.SHA256 != expected {
		t.Fatalf("expected sha256 %q, got %q", expected, f.SHA256)
	}

	// The stored record must expose the same digest.
	stored, err := store.Get(1, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.SHA256 != expected {
		t.Fatalf("expected stored sha256 %q, got %q", expected, stored.SHA256)
	}
}

func TestVerifyDetectsCorruption(t *testing.T) {
	store := newTestStore(t)

	f, err := store.Create(1, "note.txt", "text/plain", 0, strings.NewReader("original bytes"))
	if err != nil {
		t.Fatal(err)
	}

	// Intact file verifies.
	if _, verified, err := store.Verify(1, f.ID); err != nil || !verified {
		t.Fatalf("expected intact file to verify, got verified=%v err=%v", verified, err)
	}

	// Corrupt the bytes on disk; verification must now fail.
	if err := os.WriteFile(store.diskPath(0, 1, f.ID), []byte("tampered bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, verified, err := store.Verify(1, f.ID); err != nil || verified {
		t.Fatalf("expected corrupted file to fail verification, got verified=%v err=%v", verified, err)
	}

	// Cross-user verification is denied like every other access.
	if _, _, err := store.Verify(2, f.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-user verify, got %v", err)
	}
}

func TestBackfillHashesLegacyRecords(t *testing.T) {
	store := newTestStore(t)

	f, err := store.Create(1, "note.txt", "text/plain", 0, strings.NewReader("legacy bytes"))
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a record created before migration v2: erase its stored hash.
	if _, err := store.db.Exec("UPDATE files SET sha256 = '' WHERE id = ?", f.ID); err != nil {
		t.Fatal(err)
	}

	if err := store.backfillHashes(); err != nil {
		t.Fatal(err)
	}

	sum := sha256.Sum256([]byte("legacy bytes"))
	expected := hex.EncodeToString(sum[:])
	stored, err := store.Get(1, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.SHA256 != expected {
		t.Fatalf("expected backfilled sha256 %q, got %q", expected, stored.SHA256)
	}
}

func TestMirrorWritesToAllDrives(t *testing.T) {
	root := t.TempDir()
	extra := t.TempDir()
	store, err := NewStore(filepath.Join(t.TempDir(), "files.db"), root, extra)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	f, err := store.Create(1, "photo.jpg", "image/jpeg", 0, strings.NewReader("mirrored-bytes"))
	if err != nil {
		t.Fatal(err)
	}

	// Both drives hold the bytes.
	for _, drive := range store.drives {
		content, err := os.ReadFile(store.diskPath(drive.ID, 1, f.ID))
		if err != nil {
			t.Fatalf("drive %d missing copy: %v", drive.ID, err)
		}
		if string(content) != "mirrored-bytes" {
			t.Fatalf("drive %d has wrong content %q", drive.ID, content)
		}
	}

	// Reading works from the canonical drive even if the extra drive is gone.
	if err := os.RemoveAll(extra); err != nil {
		t.Fatal(err)
	}
	handle, _, err := store.Open(1, f.ID)
	if err != nil {
		t.Fatalf("expected open to fall back to primary drive: %v", err)
	}
	handle.Close()

	// Deleting removes copies from every drive.
	if _, err := store.Delete(1, f.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.diskPath(0, 1, f.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected primary copy removed, got %v", err)
	}
}

func TestIndependentModeSpreadsAcrossDrives(t *testing.T) {
	root := t.TempDir()
	extra := t.TempDir()
	store, err := NewStore(filepath.Join(t.TempDir(), "files.db"), root, extra)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.SetDriveMode(DriveModeIndependent); err != nil {
		t.Fatal(err)
	}

	// A handful of uploads should land on both drives across calls.
	seen := map[int]bool{}
	for i := 0; i < 8; i++ {
		f, err := store.Create(1, "a.bin", "application/octet-stream", 0, strings.NewReader(strings.Repeat("x", 100)))
		if err != nil {
			t.Fatal(err)
		}
		seen[f.DriveID] = true
	}
	if len(seen) < 2 {
		t.Fatalf("expected files to spread across both drives, saw only %v", seen)
	}

	// The mode persists in settings.
	mode, err := store.DriveMode()
	if err != nil {
		t.Fatal(err)
	}
	if mode != DriveModeIndependent {
		t.Fatalf("expected independent mode, got %q", mode)
	}
	if err := store.SetDriveMode("bogus"); err == nil {
		t.Fatal("expected error for invalid drive mode")
	}
}

func TestDeleteUserDataRemovesEverything(t *testing.T) {
	root := t.TempDir()
	extra := t.TempDir()
	store, err := NewStore(filepath.Join(t.TempDir(), "files.db"), root, extra)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	f, err := store.Create(1, "a.txt", "text/plain", 0, strings.NewReader("data a"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create(1, "b.txt", "text/plain", 0, strings.NewReader("data b")); err != nil {
		t.Fatal(err)
	}
	// Another user's files must survive.
	if _, err := store.Create(2, "c.txt", "text/plain", 0, strings.NewReader("data c")); err != nil {
		t.Fatal(err)
	}

	removed, err := store.DeleteUserData(1)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 2 {
		t.Fatalf("expected 2 files removed, got %d", removed)
	}

	files, err := store.ListByUser(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Fatalf("expected user 1 to have no files, got %+v", files)
	}
	// Bytes gone from both drives.
	if _, err := os.Stat(store.diskPath(0, 1, f.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected user 1 file bytes removed, got %v", err)
	}
	if _, err := os.Stat(store.diskPath(1, 1, f.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected user 1 file removed from extra drive, got %v", err)
	}
	// User 2 is untouched.
	others, err := store.ListByUser(2)
	if err != nil {
		t.Fatal(err)
	}
	if len(others) != 1 {
		t.Fatalf("expected user 2 file to survive, got %+v", others)
	}
}

func TestDrivesReportsOnlineStatus(t *testing.T) {
	root := t.TempDir()
	store, err := NewStore(filepath.Join(t.TempDir(), "files.db"), root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	drives, err := store.Drives()
	if err != nil {
		t.Fatal(err)
	}
	if len(drives) != 1 {
		t.Fatalf("expected 1 drive, got %+v", drives)
	}
	if !drives[0].Online {
		t.Fatal("expected primary drive to be online")
	}
}

func TestPlaylistCRUD(t *testing.T) {
	store := newTestStore(t)

	// A playlist needs a non-empty name.
	if _, err := store.CreatePlaylist(1, "  "); err == nil {
		t.Fatal("expected error for blank playlist name")
	}

	p, err := store.CreatePlaylist(1, "Road Trip")
	if err != nil {
		t.Fatal(err)
	}
	if p.ID == 0 || p.Name != "Road Trip" || p.TrackCount != 0 {
		t.Fatalf("unexpected playlist: %+v", p)
	}

	playlists, err := store.ListPlaylists(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(playlists) != 1 || playlists[0].Name != "Road Trip" {
		t.Fatalf("unexpected list: %+v", playlists)
	}

	renamed, err := store.RenamePlaylist(1, p.ID, "Highway")
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Name != "Highway" {
		t.Fatalf("expected renamed playlist, got %+v", renamed)
	}

	// Other users cannot see, rename, or delete it.
	if _, err := store.ListPlaylists(2); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetPlaylist(2, p.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-user get, got %v", err)
	}
	if _, err := store.RenamePlaylist(2, p.ID, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-user rename, got %v", err)
	}
	if err := store.DeletePlaylist(2, p.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-user delete, got %v", err)
	}

	if err := store.DeletePlaylist(1, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetPlaylist(1, p.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected playlist gone after delete, got %v", err)
	}
}

func TestPlaylistTracks(t *testing.T) {
	store := newTestStore(t)

	songA, err := store.Create(1, "song-a.mp3", "audio/mpeg", 0, strings.NewReader("bytes a"))
	if err != nil {
		t.Fatal(err)
	}
	songB, err := store.Create(1, "song-b.mp3", "audio/mpeg", 0, strings.NewReader("bytes b"))
	if err != nil {
		t.Fatal(err)
	}
	// A file from another user must never be addable to this playlist.
	songForeign, err := store.Create(2, "foreign.mp3", "audio/mpeg", 0, strings.NewReader("bytes f"))
	if err != nil {
		t.Fatal(err)
	}

	p, err := store.CreatePlaylist(1, "Mix")
	if err != nil {
		t.Fatal(err)
	}

	// Adding the same file twice keeps a single copy in the playlist.
	if err := store.AddPlaylistFile(1, p.ID, songA.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.AddPlaylistFile(1, p.ID, songA.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.AddPlaylistFile(1, p.ID, songB.ID); err != nil {
		t.Fatal(err)
	}

	// Cross-user or missing files are rejected.
	if err := store.AddPlaylistFile(1, p.ID, songForeign.ID); err == nil {
		t.Fatal("expected error adding a foreign file")
	}
	if err := store.AddPlaylistFile(1, p.ID, 9999); err == nil {
		t.Fatal("expected error adding a missing file")
	}
	if err := store.AddPlaylistFile(2, p.ID, songA.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound adding to foreign playlist, got %v", err)
	}

	tracks, err := store.PlaylistTracks(1, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 2 {
		t.Fatalf("expected 2 tracks, got %+v", tracks)
	}
	if tracks[0].Name != "song-a.mp3" || tracks[0].Position != 1 {
		t.Fatalf("unexpected first track: %+v", tracks[0])
	}
	if tracks[1].Name != "song-b.mp3" || tracks[1].Position != 2 {
		t.Fatalf("unexpected second track: %+v", tracks[1])
	}

	// Track counts are reflected on the playlist record.
	detail, err := store.GetPlaylist(1, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.TrackCount != 2 {
		t.Fatalf("expected track count 2, got %d", detail.TrackCount)
	}

	// Removing a track leaves the other in place.
	if err := store.RemovePlaylistFile(1, p.ID, songA.ID); err != nil {
		t.Fatal(err)
	}
	tracks, err = store.PlaylistTracks(1, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 1 || tracks[0].Name != "song-b.mp3" {
		t.Fatalf("unexpected tracks after remove: %+v", tracks)
	}

	// Deleting a file cleans it out of every playlist that referenced it.
	if err := store.AddPlaylistFile(1, p.ID, songA.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Delete(1, songA.ID); err != nil {
		t.Fatal(err)
	}
	tracks, err = store.PlaylistTracks(1, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 1 || tracks[0].Name != "song-b.mp3" {
		t.Fatalf("expected deleted file gone from playlist, got %+v", tracks)
	}
}

func TestReorderPlaylist(t *testing.T) {
	store := newTestStore(t)

	ids := make([]int, 3)
	for i := range ids {
		f, err := store.Create(1, fmt.Sprintf("song-%d.mp3", i), "audio/mpeg", 0, strings.NewReader("bytes"))
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = f.ID
	}
	p, err := store.CreatePlaylist(1, "Mix")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if err := store.AddPlaylistFile(1, p.ID, id); err != nil {
			t.Fatal(err)
		}
	}

	// Reverse the order and confirm tracks follow.
	reversed := []int{ids[2], ids[1], ids[0]}
	if err := store.ReorderPlaylist(1, p.ID, reversed); err != nil {
		t.Fatal(err)
	}
	tracks, err := store.PlaylistTracks(1, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range reversed {
		if tracks[i].ID != want || tracks[i].Position != i+1 {
			t.Fatalf("track %d: got id %d position %d, want id %d position %d", i, tracks[i].ID, tracks[i].Position, want, i+1)
		}
	}

	// A mismatched set, duplicates, or a wrong count are rejected.
	if err := store.ReorderPlaylist(1, p.ID, []int{ids[2], ids[0]}); err == nil {
		t.Fatal("expected error for wrong count")
	}
	if err := store.ReorderPlaylist(1, p.ID, []int{ids[2], ids[1], ids[1]}); err == nil {
		t.Fatal("expected error for duplicates")
	}
	if err := store.ReorderPlaylist(1, p.ID, []int{ids[2], ids[1], 9999}); err == nil {
		t.Fatal("expected error for unknown track")
	}
	if err := store.ReorderPlaylist(2, p.ID, reversed); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for foreign playlist, got %v", err)
	}

	// Removing a track renumbers the rest (no gaps).
	if err := store.RemovePlaylistFile(1, p.ID, ids[1]); err != nil {
		t.Fatal(err)
	}
	tracks, err = store.PlaylistTracks(1, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 2 || tracks[0].Position != 1 || tracks[1].Position != 2 {
		t.Fatalf("expected renumbered tracks, got %+v", tracks)
	}
}

func TestDeleteUserDataClearsPlaylists(t *testing.T) {
	store := newTestStore(t)
	song, err := store.Create(1, "song.mp3", "audio/mpeg", 0, strings.NewReader("bytes"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := store.CreatePlaylist(1, "Mine")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddPlaylistFile(1, p.ID, song.ID); err != nil {
		t.Fatal(err)
	}
	// Another user's playlist survives.
	other, err := store.CreatePlaylist(2, "Theirs")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.DeleteUserData(1); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetPlaylist(1, p.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected user 1 playlists cleared, got %v", err)
	}
	if _, err := store.GetPlaylist(2, other.ID); err != nil {
		t.Fatalf("expected user 2 playlist to survive, got %v", err)
	}
}

func TestAlbumCRUD(t *testing.T) {
	store := newTestStore(t)

	// An album needs a non-empty name.
	if _, err := store.CreateAlbum(1, "  "); err == nil {
		t.Fatal("expected error for blank album name")
	}

	a, err := store.CreateAlbum(1, "Holiday")
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == 0 || a.Name != "Holiday" || a.PhotoCount != 0 {
		t.Fatalf("unexpected album: %+v", a)
	}

	albums, err := store.ListAlbums(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(albums) != 1 || albums[0].Name != "Holiday" {
		t.Fatalf("unexpected list: %+v", albums)
	}

	renamed, err := store.RenameAlbum(1, a.ID, "Beach")
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Name != "Beach" {
		t.Fatalf("expected renamed album, got %+v", renamed)
	}

	// Other users cannot see, rename, or delete it.
	if _, err := store.ListAlbums(2); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetAlbum(2, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-user get, got %v", err)
	}
	if _, err := store.RenameAlbum(2, a.ID, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-user rename, got %v", err)
	}
	if err := store.DeleteAlbum(2, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-user delete, got %v", err)
	}

	if err := store.DeleteAlbum(1, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetAlbum(1, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected album gone after delete, got %v", err)
	}
}

func TestAlbumPhotos(t *testing.T) {
	store := newTestStore(t)

	photoA, err := store.Create(1, "a.jpg", "image/jpeg", 0, strings.NewReader("bytes a"))
	if err != nil {
		t.Fatal(err)
	}
	photoB, err := store.Create(1, "b.jpg", "image/jpeg", 0, strings.NewReader("bytes b"))
	if err != nil {
		t.Fatal(err)
	}
	// A file from another user must never be addable to this album.
	photoForeign, err := store.Create(2, "foreign.jpg", "image/jpeg", 0, strings.NewReader("bytes f"))
	if err != nil {
		t.Fatal(err)
	}

	a, err := store.CreateAlbum(1, "Holiday")
	if err != nil {
		t.Fatal(err)
	}

	// Adding the same photo twice keeps a single copy in the album.
	if err := store.AddAlbumFile(1, a.ID, photoA.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.AddAlbumFile(1, a.ID, photoA.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.AddAlbumFile(1, a.ID, photoB.ID); err != nil {
		t.Fatal(err)
	}

	// Cross-user or missing files are rejected.
	if err := store.AddAlbumFile(1, a.ID, photoForeign.ID); err == nil {
		t.Fatal("expected error adding a foreign file")
	}
	if err := store.AddAlbumFile(1, a.ID, 9999); err == nil {
		t.Fatal("expected error adding a missing file")
	}
	if err := store.AddAlbumFile(2, a.ID, photoA.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound adding to foreign album, got %v", err)
	}

	photos, err := store.AlbumPhotos(1, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(photos) != 2 {
		t.Fatalf("expected 2 photos, got %+v", photos)
	}
	if photos[0].Name != "a.jpg" || photos[0].Position != 1 {
		t.Fatalf("unexpected first photo: %+v", photos[0])
	}
	if photos[1].Name != "b.jpg" || photos[1].Position != 2 {
		t.Fatalf("unexpected second photo: %+v", photos[1])
	}

	// Photo counts are reflected on the album record.
	detail, err := store.GetAlbum(1, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.PhotoCount != 2 {
		t.Fatalf("expected photo count 2, got %d", detail.PhotoCount)
	}

	// Removing a photo leaves the other in place.
	if err := store.RemoveAlbumFile(1, a.ID, photoA.ID); err != nil {
		t.Fatal(err)
	}
	photos, err = store.AlbumPhotos(1, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(photos) != 1 || photos[0].Name != "b.jpg" {
		t.Fatalf("unexpected photos after remove: %+v", photos)
	}

	// Deleting a file cleans it out of every album that referenced it.
	if err := store.AddAlbumFile(1, a.ID, photoA.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Delete(1, photoA.ID); err != nil {
		t.Fatal(err)
	}
	photos, err = store.AlbumPhotos(1, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(photos) != 1 || photos[0].Name != "b.jpg" {
		t.Fatalf("expected deleted file gone from album, got %+v", photos)
	}
}

func TestDeleteUserDataClearsAlbums(t *testing.T) {
	store := newTestStore(t)
	photo, err := store.Create(1, "a.jpg", "image/jpeg", 0, strings.NewReader("bytes"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.CreateAlbum(1, "Mine")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddAlbumFile(1, a.ID, photo.ID); err != nil {
		t.Fatal(err)
	}
	// Another user's album survives.
	other, err := store.CreateAlbum(2, "Theirs")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.DeleteUserData(1); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetAlbum(1, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected user 1 albums cleared, got %v", err)
	}
	if _, err := store.GetAlbum(2, other.ID); err != nil {
		t.Fatalf("expected user 2 album to survive, got %v", err)
	}
}

func TestRenameAndFavorite(t *testing.T) {
	store := newTestStore(t)

	f, err := store.Create(1, "old.txt", "text/plain", 0, strings.NewReader("data"))
	if err != nil {
		t.Fatal(err)
	}
	folder, err := store.CreateFolder(1, "Old Folder", nil)
	if err != nil {
		t.Fatal(err)
	}

	renamed, err := store.RenameFile(1, f.ID, "new.txt")
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Name != "new.txt" {
		t.Fatalf("expected renamed file, got %+v", renamed)
	}
	if _, err := store.RenameFile(1, f.ID, "  "); err == nil {
		t.Fatal("expected error for blank file name")
	}

	reFolder, err := store.RenameFolder(1, folder.ID, "New Folder")
	if err != nil {
		t.Fatal(err)
	}
	if reFolder.Name != "New Folder" {
		t.Fatalf("expected renamed folder, got %+v", reFolder)
	}
	if _, err := store.RenameFolder(1, folder.ID, "  "); err == nil {
		t.Fatal("expected error for blank folder name")
	}

	fav, err := store.SetFavorite(1, f.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if !fav.Favorite {
		t.Fatal("expected file favorited")
	}
	unfav, err := store.SetFavorite(1, f.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if unfav.Favorite {
		t.Fatal("expected file unfavorited")
	}

	// Cross-user and unknown ids are rejected everywhere.
	if _, err := store.RenameFile(2, f.ID, "x.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound renaming foreign file, got %v", err)
	}
	if _, err := store.RenameFolder(2, folder.ID, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound renaming foreign folder, got %v", err)
	}
	if _, err := store.SetFavorite(2, f.ID, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound favoriting foreign file, got %v", err)
	}
	if _, err := store.SetFavorite(1, 9999, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unknown file, got %v", err)
	}
}

func TestDeduplicationReusesBytes(t *testing.T) {
	store := newTestStore(t)

	// Two uploads of identical bytes dedupe: the second record links to the
	// first file's storage via a hard link, so both rows exist but the bytes
	// are shared.
	content := "identical-bytes"
	first, err := store.Create(1, "a.bin", "application/octet-stream", 0, strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Create(1, "b.bin", "application/octet-stream", 0, strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}

	// Both files exist with the same digest.
	if first.SHA256 == "" || first.SHA256 != second.SHA256 {
		t.Fatalf("expected identical hashes, got %q vs %q", first.SHA256, second.SHA256)
	}
	firstBytes, err := os.ReadFile(store.diskPath(first.DriveID, 1, first.ID))
	if err != nil {
		t.Fatal(err)
	}
	secondBytes, err := os.ReadFile(store.diskPath(second.DriveID, 1, second.ID))
	if err != nil {
		t.Fatal(err)
	}
	if string(firstBytes) != content || string(secondBytes) != content {
		t.Fatalf("unexpected stored bytes: %q %q", firstBytes, secondBytes)
	}

	// Deleting one file must not destroy the other's bytes (hard link).
	if _, err := store.Delete(1, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.diskPath(second.DriveID, 1, second.ID)); err != nil {
		t.Fatalf("expected second file bytes to survive, got %v", err)
	}
}

func TestFileTags(t *testing.T) {
	store := newTestStore(t)

	f, err := store.Create(1, "doc.pdf", "application/pdf", 0, strings.NewReader("pdf"))
	if err != nil {
		t.Fatal(err)
	}

	// Tag names are trimmed and case-insensitively deduplicated.
	if err := store.AddFileTag(1, f.ID, "  invoice "); err != nil {
		t.Fatal(err)
	}
	if err := store.AddFileTag(1, f.ID, "INVOICE"); err != nil {
		t.Fatal(err)
	}
	if err := store.AddFileTag(1, f.ID, "receipt"); err != nil {
		t.Fatal(err)
	}

	tags, err := store.FileTags(1, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 2 {
		t.Fatalf("expected 2 unique tags, got %+v", tags)
	}

	all, err := store.ListTags(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("expected 2 tags listed, got %+v", all)
	}

	// Blank tags and cross-user files are rejected; removing is a no-op.
	if err := store.AddFileTag(1, f.ID, "  "); err == nil {
		t.Fatal("expected error for blank tag")
	}
	if err := store.AddFileTag(2, f.ID, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for foreign file, got %v", err)
	}
	if err := store.RemoveFileTag(1, f.ID, "receipt"); err != nil {
		t.Fatal(err)
	}
	tags, err = store.FileTags(1, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 1 || tags[0] != "invoice" {
		t.Fatalf("expected only invoice left, got %+v", tags)
	}
}

func TestTagsForFilesMultipleFiles(t *testing.T) {
	store := newTestStore(t)

	// Several files so the IN list has more than one placeholder — the query
	// must build a single IN (?,?,?) list, not one parenthesized item per id.
	first, err := store.Create(1, "a.pdf", "application/pdf", 0, strings.NewReader("a"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Create(1, "b.pdf", "application/pdf", 0, strings.NewReader("b"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddFileTag(1, first.ID, "invoice"); err != nil {
		t.Fatal(err)
	}
	if err := store.AddFileTag(1, second.ID, "receipt"); err != nil {
		t.Fatal(err)
	}

	// Asking for both files at once must not error and must return each
	// file's own tags.
	tags, err := store.TagsForFiles(1, []int{first.ID, second.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 2 {
		t.Fatalf("expected tags for 2 files, got %+v", tags)
	}
	if len(tags[first.ID]) != 1 || tags[first.ID][0] != "invoice" {
		t.Fatalf("expected invoice on first file, got %+v", tags[first.ID])
	}
	if len(tags[second.ID]) != 1 || tags[second.ID][0] != "receipt" {
		t.Fatalf("expected receipt on second file, got %+v", tags[second.ID])
	}

	// Untagged files map to an empty list, and unknown ids are omitted.
	third, err := store.Create(1, "c.txt", "text/plain", 0, strings.NewReader("c"))
	if err != nil {
		t.Fatal(err)
	}
	tags, err = store.TagsForFiles(1, []int{third.ID, 9999})
	if err != nil {
		t.Fatal(err)
	}
	if len(tags[third.ID]) != 0 {
		t.Fatalf("expected no tags on third file, got %+v", tags[third.ID])
	}
}

func TestCreateRejectsOversizedFile(t *testing.T) {
	store := newTestStore(t)
	old := MaxUploadBytes
	MaxUploadBytes = 64
	defer func() { MaxUploadBytes = old }()

	if _, err := store.Create(1, "big.bin", "application/octet-stream", 0, strings.NewReader(strings.Repeat("x", 65))); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge, got %v", err)
	}
	files, err := store.ListByUser(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Fatalf("oversized upload should leave no records, got %+v", files)
	}
}

func TestCreateRecordsVerifiedCopies(t *testing.T) {
	root := t.TempDir()
	extra := t.TempDir()
	store, err := NewStore(filepath.Join(t.TempDir(), "files.db"), root, extra)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	if _, err := store.Create(1, "a.bin", "application/octet-stream", 0, strings.NewReader("bytes")); err != nil {
		t.Fatal(err)
	}

	rows, err := store.db.Query("SELECT status FROM file_copies ORDER BY drive_id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var statuses []string
	for rows.Next() {
		var status string
		if err := rows.Scan(&status); err != nil {
			t.Fatal(err)
		}
		statuses = append(statuses, status)
	}
	if len(statuses) != 2 {
		t.Fatalf("expected a copy on each drive, got %v", statuses)
	}
	for _, status := range statuses {
		if status != CopyVerified {
			t.Fatalf("expected all copies verified, got %v", statuses)
		}
	}

	protection, err := store.Protection(1)
	if err != nil {
		t.Fatal(err)
	}
	if protection.CopiesRequired != 2 || protection.TotalFiles != 1 || protection.ProtectedFiles != 1 {
		t.Fatalf("unexpected protection: %+v", protection)
	}
	if protection.Status != ProtectionProtected {
		t.Fatalf("expected protected, got %q", protection.Status)
	}
	if protection.CopiesVerified[2] != 1 {
		t.Fatalf("expected 1 file with 2/2 copies, got %+v", protection.CopiesVerified)
	}
}

func TestProtectionDegradedWhenCopyRemoved(t *testing.T) {
	root := t.TempDir()
	extra := t.TempDir()
	store, err := NewStore(filepath.Join(t.TempDir(), "files.db"), root, extra)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	if _, err := store.Create(1, "a.bin", "application/octet-stream", 0, strings.NewReader("bytes")); err != nil {
		t.Fatal(err)
	}
	// The secondary SD card is removed: a verified copy on a drive that is no
	// longer reachable cannot protect the data, so protection must drop to
	// attention immediately rather than waiting for a verification pass.
	if err := os.RemoveAll(extra); err != nil {
		t.Fatal(err)
	}

	protection, err := store.Protection(1)
	if err != nil {
		t.Fatal(err)
	}
	if protection.DegradedFiles != 1 || protection.ProtectedFiles != 0 {
		t.Fatalf("expected 1 degraded file, got %+v", protection)
	}
	if protection.Status != ProtectionAttention {
		t.Fatalf("expected attention, got %q", protection.Status)
	}
}

func TestVerifyDetectsCorruptCopy(t *testing.T) {
	root := t.TempDir()
	extra := t.TempDir()
	store, err := NewStore(filepath.Join(t.TempDir(), "files.db"), root, extra)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	f, err := store.Create(1, "a.bin", "application/octet-stream", 0, strings.NewReader("bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.diskPath(1, 1, f.ID), []byte("corrupt-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, copies, canonicalVerified, err := store.VerifyCopies(1, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !canonicalVerified {
		t.Fatal("canonical copy should still verify")
	}
	verified, corrupt := 0, 0
	for _, copy := range copies {
		switch copy.Status {
		case CopyVerified:
			verified++
		case CopyCorrupt:
			corrupt++
		}
	}
	if verified != 1 || corrupt != 1 {
		t.Fatalf("expected 1 verified + 1 corrupt, got %+v", copies)
	}

	protection, err := store.Protection(1)
	if err != nil {
		t.Fatal(err)
	}
	if protection.Status != ProtectionAttention {
		t.Fatalf("expected attention after corrupt copy, got %q", protection.Status)
	}
}

func TestRequeueVerificationProcessesQueue(t *testing.T) {
	root := t.TempDir()
	extra := t.TempDir()
	store, err := NewStore(filepath.Join(t.TempDir(), "files.db"), root, extra)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	f, err := store.Create(1, "a.bin", "application/octet-stream", 0, strings.NewReader("bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RequeueVerification(); err != nil {
		t.Fatal(err)
	}

	userID, fileID, err := store.claimNextVerification()
	if err != nil {
		t.Fatal(err)
	}
	if fileID != f.ID || userID != 1 {
		t.Fatalf("expected to claim file %d for user 1, got %d/%d", f.ID, userID, fileID)
	}

	// The secondary drive disappears while the queue is processed.
	if err := os.RemoveAll(extra); err != nil {
		t.Fatal(err)
	}
	file, err := store.Get(userID, fileID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.verifyFileCopies(userID, file); err != nil {
		t.Fatal(err)
	}
	if err := store.dropVerification(fileID); err != nil {
		t.Fatal(err)
	}

	// Nothing left to verify.
	if _, again, err := store.claimNextVerification(); err != nil || again != 0 {
		t.Fatalf("expected empty queue, got %d err=%v", again, err)
	}

	protection, err := store.Protection(1)
	if err != nil {
		t.Fatal(err)
	}
	if protection.Status != ProtectionAttention {
		t.Fatalf("expected attention after re-verification found a missing copy, got %q", protection.Status)
	}
}

func TestIndependentModeRequiresSingleCopy(t *testing.T) {
	root := t.TempDir()
	extra := t.TempDir()
	store, err := NewStore(filepath.Join(t.TempDir(), "files.db"), root, extra)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.SetDriveMode(DriveModeIndependent); err != nil {
		t.Fatal(err)
	}

	if _, err := store.Create(1, "a.bin", "application/octet-stream", 0, strings.NewReader("bytes")); err != nil {
		t.Fatal(err)
	}

	protection, err := store.Protection(1)
	if err != nil {
		t.Fatal(err)
	}
	if protection.CopiesRequired != 1 || protection.ProtectedFiles != 1 {
		t.Fatalf("expected single-copy policy to be satisfied, got %+v", protection)
	}
	if protection.Status != ProtectionProtected {
		t.Fatalf("expected protected, got %q", protection.Status)
	}
}

func TestBackfillCopiesMarksUnverifiedPending(t *testing.T) {
	store := newTestStore(t)
	f, err := store.Create(1, "a.bin", "application/octet-stream", 0, strings.NewReader("bytes"))
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a legacy database: drop copy tracking, then backfill.
	if _, err := store.db.Exec("DELETE FROM file_copies"); err != nil {
		t.Fatal(err)
	}
	if err := store.backfillCopies(); err != nil {
		t.Fatal(err)
	}

	var status string
	if err := store.db.QueryRow("SELECT status FROM file_copies WHERE file_id = ?", f.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != CopyPending {
		t.Fatalf("expected pending copy for legacy file, got %q", status)
	}

	// A pending copy is not a verified copy: protection must not claim the
	// file is protected until the verification worker checks it.
	protection, err := store.Protection(1)
	if err != nil {
		t.Fatal(err)
	}
	if protection.UnprotectedFiles != 1 || protection.Status != ProtectionActionNeeded {
		t.Fatalf("expected action required for unverified legacy file, got %+v", protection)
	}
}
