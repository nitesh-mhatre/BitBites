package files

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"
)

func pngBytes(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for x := 0; x < width; x++ {
		for y := 0; y < height; y++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUploadQueuesImageForThumbnail(t *testing.T) {
	store := newTestStore(t)

	f, err := store.Create(1, "photo.png", "image/png", 0, bytes.NewReader(pngBytes(t, 100, 50)))
	if err != nil {
		t.Fatal(err)
	}
	if status, err := store.ThumbnailStatus(1, f.ID); err != nil || status != ThumbPending {
		t.Fatalf("expected pending thumbnail, got %q err=%v", status, err)
	}

	// Non-images are never queued.
	doc, err := store.Create(1, "note.txt", "text/plain", 0, strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if status, err := store.ThumbnailStatus(1, doc.ID); err != nil || status != ThumbNone {
		t.Fatalf("expected no thumbnail for text, got %q err=%v", status, err)
	}
}

func TestWorkerGeneratesAndCachesThumbnail(t *testing.T) {
	store := newTestStore(t)
	worker := NewThumbnailWorker(store)
	worker.poll = 1 // tick immediately

	f, err := store.Create(1, "photo.png", "image/png", 0, bytes.NewReader(pngBytes(t, 1000, 500)))
	if err != nil {
		t.Fatal(err)
	}

	worker.processPending()

	status, err := store.ThumbnailStatus(1, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if status != ThumbReady {
		t.Fatalf("expected ready thumbnail, got %q", status)
	}

	cached, err := os.Open(store.ThumbnailPath(1, f.ID))
	if err != nil {
		t.Fatalf("expected cached thumbnail on disk: %v", err)
	}
	defer cached.Close()
	decoded, _, err := image.Decode(cached)
	if err != nil {
		t.Fatalf("cached thumbnail is not a decodable image: %v", err)
	}
	if got := decoded.Bounds().Dx(); got != 400 {
		t.Fatalf("expected thumbnail width 400, got %d", got)
	}
	if got := decoded.Bounds().Dy(); got != 200 {
		t.Fatalf("expected thumbnail height 200, got %d", got)
	}

	// Nothing should remain queued.
	userID, fileID, err := store.claimNextThumbnail()
	if err != nil || fileID != 0 {
		t.Fatalf("expected nothing left to claim, got user=%d file=%d err=%v", userID, fileID, err)
	}
}

func TestWorkerMarksUndecodableImagesFailed(t *testing.T) {
	store := newTestStore(t)
	worker := NewThumbnailWorker(store)

	// A fake HEIC with no decodable raster data.
	f, err := store.Create(1, "photo.heic", "image/heic", 0, strings.NewReader("not-a-real-image"))
	if err != nil {
		t.Fatal(err)
	}

	worker.processPending()

	status, err := store.ThumbnailStatus(1, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if status != ThumbFailed {
		t.Fatalf("expected failed thumbnail, got %q", status)
	}
	if _, err := os.Stat(store.ThumbnailPath(1, f.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no cached thumbnail for failed file, got %v", err)
	}
}

func TestDeleteRemovesCachedThumbnail(t *testing.T) {
	store := newTestStore(t)
	worker := NewThumbnailWorker(store)

	f, err := store.Create(1, "photo.png", "image/png", 0, bytes.NewReader(pngBytes(t, 200, 100)))
	if err != nil {
		t.Fatal(err)
	}
	worker.processPending()

	if _, err := os.Stat(store.ThumbnailPath(1, f.ID)); err != nil {
		t.Fatalf("expected cached thumbnail before delete: %v", err)
	}
	deleted, err := store.Delete(1, f.ID)
	if err != nil || !deleted {
		t.Fatalf("expected delete to succeed, got deleted=%v err=%v", deleted, err)
	}
	if _, err := os.Stat(store.ThumbnailPath(1, f.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected thumbnail removed on delete, got %v", err)
	}
}

func TestResetInterruptedThumbnails(t *testing.T) {
	store := newTestStore(t)

	f, err := store.Create(1, "photo.png", "image/png", 0, bytes.NewReader(pngBytes(t, 200, 100)))
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a crash while the worker was mid-generation.
	if _, _, err := store.claimNextThumbnail(); err != nil {
		t.Fatal(err)
	}
	if status, _ := store.ThumbnailStatus(1, f.ID); status != ThumbProcessing {
		t.Fatalf("expected processing status after claim, got %q", status)
	}

	if err := store.resetInterruptedThumbnails(); err != nil {
		t.Fatal(err)
	}
	status, err := store.ThumbnailStatus(1, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if status != ThumbPending {
		t.Fatalf("expected pending after reset, got %q", status)
	}
}
