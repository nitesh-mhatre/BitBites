package backup

import (
	"log"
	"time"
)

// DefaultPollInterval is how often the worker checks for queued jobs. The
// placeholder worker is intentionally modest: one job at a time, items
// processed sequentially, so it stays light on low-powered hardware such as
// a Raspberry Pi Zero 2 W.
const DefaultPollInterval = 2 * time.Second

// Worker claims queued backup jobs and works through their items one by one.
// Processing is a placeholder: with a nil ProcessItem it simply marks each
// item completed. The real backup logic (copying a file from its source, or
// verifying an already-uploaded file against its stored SHA-256 digest) can be
// plugged in via ProcessItem without changing the queue plumbing.
type Worker struct {
	store       *Store
	poll        time.Duration
	processItem func(userID int, item Item) error
	onEvent     func(JobEvent)
	stop        chan struct{}
	done        chan struct{}
}

// JobEvent is broadcast to connected clients whenever a job's state changes
// (created, item completed/failed, job finished). Clients use it to refresh
// their backup lists without polling.
type JobEvent struct {
	Type string `json:"type"`
	Job  Job    `json:"job"`
}

// NewWorker returns a worker that polls the store every poll (0 means
// DefaultPollInterval). A nil processItem marks items completed without doing
// real work; the hook exists so the real backup logic can be injected later.
// A nil onEvent disables live progress broadcasts.
func NewWorker(store *Store, processItem func(userID int, item Item) error) *Worker {
	if processItem == nil {
		processItem = func(userID int, item Item) error { return nil }
	}
	return &Worker{
		store:       store,
		poll:        DefaultPollInterval,
		processItem: processItem,
		stop:        make(chan struct{}),
		done:        make(chan struct{}),
	}
}

// SetEventHook installs a callback invoked after every job/state transition;
// it is the wire point for the WebSocket broadcast hub.
func (w *Worker) SetEventHook(hook func(JobEvent)) {
	w.onEvent = hook
}

func (w *Worker) emit(event JobEvent) {
	if w.onEvent != nil {
		w.onEvent(event)
	}
}

// Start launches the worker loop in the background.
func (w *Worker) Start() {
	go w.loop()
}

// Stop signals the worker to finish the current item and exit.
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
			w.processQueued()
		}
	}
}

// processQueued works through queued jobs one at a time. When backups are
// paused, queued jobs are left untouched (they resume in order on resume).
func (w *Worker) processQueued() {
	if w.store.Paused() {
		return
	}
	for {
		jobID, userID, err := w.store.claimNextJob()
		if err != nil {
			log.Printf("backup worker: claim job: %v", err)
			return
		}
		if jobID == 0 {
			return // nothing queued
		}
		w.runJob(jobID, userID)
	}
}

// runJob processes every pending item of a claimed job, recording per-item
// failures, then finalizes the job.
func (w *Worker) runJob(jobID, userID int) {
	items, err := w.store.listItems(jobID)
	if err != nil {
		log.Printf("backup worker: list items for job %d: %v", jobID, err)
		return
	}

	for _, item := range items {
		select {
		case <-w.stop:
			// Leave the remaining items pending; the job is reset to queued
			// on the next start so it resumes.
			return
		default:
		}

		if item.Status != ItemPending {
			continue
		}
		if err := w.store.markItemProcessing(jobID, item.ID); err != nil {
			log.Printf("backup worker: mark item %d processing: %v", item.ID, err)
			continue
		}

		item.Status = ItemProcessing
		if err := w.processItem(userID, item); err != nil {
			if err := w.store.failItem(jobID, item.ID, err.Error()); err != nil {
				log.Printf("backup worker: record failure for item %d: %v", item.ID, err)
			}
			w.emitJobEvent(jobID, userID, "item_failed")
			continue
		}
		if err := w.store.markItemCompleted(jobID, item.ID); err != nil {
			log.Printf("backup worker: mark item %d completed: %v", item.ID, err)
		}
		w.emitJobEvent(jobID, userID, "item_completed")
	}

	if err := w.store.finalizeJob(jobID); err != nil {
		log.Printf("backup worker: finalize job %d: %v", jobID, err)
		return
	}
	w.emitJobEvent(jobID, userID, "job_finished")
}

// emitJobEvent loads the current job state and broadcasts it. Failures to
// load the job (e.g. deleted mid-run) just skip the broadcast.
func (w *Worker) emitJobEvent(jobID, userID int, eventType string) {
	jobWithItems, err := w.store.GetJob(userID, jobID)
	if err != nil {
		return
	}
	w.emit(JobEvent{Type: eventType, Job: jobWithItems.Job})
}
