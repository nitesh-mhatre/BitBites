package files

import (
	"log"
	"time"
)

// DefaultVerificationPollInterval is how often the worker checks for files
// waiting to be verified. Like the thumbnail worker, concurrency stays at one
// file at a time so hash reads stay light on low-powered hardware.
const DefaultVerificationPollInterval = time.Second

// VerificationWorker re-checks file copies in the background. It claims one
// file at a time — either explicitly queued (manual or periodic integrity
// runs) or one with a never-verified 'pending' copy — hashes the bytes on
// every tracked drive, and updates each copy's status so protection data is
// always current. Long verification runs never block the API.
type VerificationWorker struct {
	store *Store
	poll  time.Duration
	stop  chan struct{}
	done  chan struct{}
}

// NewVerificationWorker returns a worker that polls the store every poll (0
// means DefaultVerificationPollInterval).
func NewVerificationWorker(store *Store) *VerificationWorker {
	return &VerificationWorker{
		store: store,
		poll:  DefaultVerificationPollInterval,
		stop:  make(chan struct{}),
		done:  make(chan struct{}),
	}
}

// Start launches the worker loop in the background.
func (w *VerificationWorker) Start() {
	go w.loop()
}

// Stop signals the worker to finish the current file and exit.
func (w *VerificationWorker) Stop() {
	close(w.stop)
	<-w.done
}

func (w *VerificationWorker) loop() {
	defer close(w.done)
	ticker := time.NewTicker(w.poll)
	defer ticker.Stop()

	for {
		select {
		case <-w.stop:
			return
		case <-ticker.C:
			w.processOne()
		}
	}
}

func (w *VerificationWorker) processOne() {
	userID, fileID, err := w.store.claimNextVerification()
	if err != nil {
		log.Printf("verification worker: claim: %v", err)
		return
	}
	if fileID == 0 {
		return // nothing queued
	}

	f, err := w.store.Get(userID, fileID)
	if err != nil {
		// The file disappeared between claim and check (deleted while the
		// queue was processed); drop the stale entry.
		if dropErr := w.store.dropVerification(fileID); dropErr != nil {
			log.Printf("verification worker: drop %d: %v", fileID, dropErr)
		}
		return
	}
	if _, err := w.store.verifyFileCopies(userID, f); err != nil {
		log.Printf("verification worker: file %d: %v", fileID, err)
		return
	}
	if err := w.store.dropVerification(fileID); err != nil {
		log.Printf("verification worker: drop %d: %v", fileID, err)
		return
	}
	if err := w.store.markVerificationDone(); err != nil {
		log.Printf("verification worker: mark done: %v", err)
	}
}
