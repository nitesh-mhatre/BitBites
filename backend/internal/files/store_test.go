package files

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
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
	if _, err := os.Stat(store.diskPath(7, f.ID)); !errors.Is(err, os.ErrNotExist) {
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
	if err := os.WriteFile(store.diskPath(1, f.ID), []byte("tampered bytes"), 0o644); err != nil {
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
