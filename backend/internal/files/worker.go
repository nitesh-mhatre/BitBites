package files

import (
	"log"
	"os"
	"time"
)

// DefaultThumbnailPollInterval is how often the worker checks for images that
// need thumbnails. Like the backup worker, concurrency stays at one file at a
// time so generation stays light on low-powered hardware such as a Raspberry
// Pi Zero 2 W.
const DefaultThumbnailPollInterval = 2 * time.Second

// Worker generates and caches JPEG thumbnails for uploaded images in the
// background. It claims one pending file at a time, reuses the same
// makeThumbnail routine the on-demand endpoint uses, and writes the result to
// a `<fileID>.thumb.jpg` next to the original bytes so the thumbnail endpoint
// can serve it without re-decoding the full image.
type Worker struct {
	store *Store
	poll  time.Duration
	stop  chan struct{}
	done  chan struct{}
}

// NewThumbnailWorker returns a worker that polls the store every poll (0 means
// DefaultThumbnailPollInterval).
func NewThumbnailWorker(store *Store) *Worker {
	return &Worker{
		store: store,
		poll:  DefaultThumbnailPollInterval,
		stop:  make(chan struct{}),
		done:  make(chan struct{}),
	}
}

// Start launches the worker loop in the background.
func (w *Worker) Start() {
	go w.loop()
}

// Stop signals the worker to finish the current thumbnail and exit.
func (w *Worker) Stop() {
	close(w.stop)
	<-w.done
}

func (w *Worker) loop() {
	defer close(w.done)
	ticker := time.NewTicker(w.poll)
	defer ticker.Stop()

	for {
		select {
		case <-w.stop:
			return
		case <-ticker.C:
			w.processPending()
		}
	}
}

// processPending works through files waiting for a thumbnail one at a time.
func (w *Worker) processPending() {
	for {
		select {
		case <-w.stop:
			return
		default:
		}

		userID, fileID, err := w.store.claimNextThumbnail()
		if err != nil {
			log.Printf("thumbnail worker: claim file: %v", err)
			return
		}
		if fileID == 0 {
			return // nothing queued
		}
		w.generate(userID, fileID)
	}
}

// generate decodes the file's bytes, re-encodes a small JPEG, and caches it
// next to the original. Undecodable formats are marked failed so the worker
// does not retry them forever; the on-demand endpoint still falls back to
// serving the original bytes for those files.
func (w *Worker) generate(userID, fileID int) {
	handle, _, err := w.store.Open(userID, fileID)
	if err != nil {
		log.Printf("thumbnail worker: open file %d: %v", fileID, err)
		_ = w.store.markThumbnailFailed(userID, fileID)
		return
	}
	defer handle.Close()

	thumb, ok := makeThumbnail(handle)
	if !ok {
		_ = w.store.markThumbnailFailed(userID, fileID)
		return
	}

	path := w.store.ThumbnailPath(userID, fileID)
	if err := os.WriteFile(path, thumb, 0o644); err != nil {
		log.Printf("thumbnail worker: write thumbnail for file %d: %v", fileID, err)
		_ = w.store.markThumbnailFailed(userID, fileID)
		return
	}
	if err := w.store.markThumbnailReady(userID, fileID); err != nil {
		log.Printf("thumbnail worker: mark file %d ready: %v", fileID, err)
	}
}
