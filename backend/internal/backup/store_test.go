package backup

import (
	"errors"
	"path/filepath"
	"testing"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := NewStore(filepath.Join(t.TempDir(), "backups.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func TestPauseResume(t *testing.T) {
	store := newTestStore(t)

	// New stores start unpaused.
	if store.Paused() {
		t.Fatal("expected store to start unpaused")
	}
	if err := store.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	if !store.Paused() {
		t.Fatal("expected store paused")
	}
	if err := store.SetPaused(false); err != nil {
		t.Fatal(err)
	}
	if store.Paused() {
		t.Fatal("expected store resumed")
	}
}

func TestCreateJobEnqueuesItems(t *testing.T) {
	store := newTestStore(t)

	job, err := store.CreateJob(7, "Vacation photos", []ItemSpec{
		{Name: "img_001.jpg", Size: 1024},
		{Name: "img_002.jpg", Size: 2048},
	})
	if err != nil {
		t.Fatal(err)
	}
	if job.Job.UserID != 7 || job.Job.Status != JobQueued {
		t.Fatalf("unexpected job: %+v", job.Job)
	}
	if job.Job.Counts.Total != 2 || job.Job.Counts.Pending != 2 {
		t.Fatalf("unexpected counts: %+v", job.Job.Counts)
	}
	if len(job.Items) != 2 || job.Items[0].Name != "img_001.jpg" || job.Items[0].Status != ItemPending {
		t.Fatalf("unexpected items: %+v", job.Items)
	}
}

func TestCreateJobSkipsNamelessItemsAndDefaultsName(t *testing.T) {
	store := newTestStore(t)

	job, err := store.CreateJob(1, "", []ItemSpec{{Name: "ok.txt", Size: 5}, {Name: "  "}})
	if err != nil {
		t.Fatal(err)
	}
	if job.Job.Name != "Backup" || job.Job.Counts.Total != 1 {
		t.Fatalf("unexpected job: %+v", job.Job)
	}
}

func TestListJobsAndGetJob(t *testing.T) {
	store := newTestStore(t)

	if _, err := store.CreateJob(1, "first", []ItemSpec{{Name: "a.txt", Size: 1}}); err != nil {
		t.Fatal(err)
	}
	second, err := store.CreateJob(1, "second", []ItemSpec{
		{Name: "b.txt", Size: 2},
		{Name: "c.txt", Size: 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Different user's job must not leak into the list.
	if _, err := store.CreateJob(2, "other", []ItemSpec{{Name: "z.txt", Size: 9}}); err != nil {
		t.Fatal(err)
	}

	jobs, err := store.ListJobs(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 {
		t.Fatalf("expected 2 jobs, got %d", len(jobs))
	}
	// Newest first.
	if jobs[0].ID != second.Job.ID || jobs[0].Name != "second" || jobs[0].Counts.Total != 2 {
		t.Fatalf("unexpected newest job: %+v", jobs[0])
	}

	detail, err := store.GetJob(1, second.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Items) != 2 || detail.Job.Status != JobQueued {
		t.Fatalf("unexpected detail: %+v", detail)
	}

	// Cross-user access denied.
	if _, err := store.GetJob(2, second.Job.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-user get, got %v", err)
	}
	if _, err := store.GetJob(1, 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing job, got %v", err)
	}
}

func TestClaimAndTransitions(t *testing.T) {
	store := newTestStore(t)

	job, err := store.CreateJob(1, "photos", []ItemSpec{{Name: "a.jpg", Size: 10}})
	if err != nil {
		t.Fatal(err)
	}

	jobID, userID, err := store.claimNextJob()
	if err != nil {
		t.Fatal(err)
	}
	if jobID != job.Job.ID || userID != 1 {
		t.Fatalf("expected claim of job %d for user 1, got job=%d user=%d", job.Job.ID, jobID, userID)
	}
	// A second claim must find nothing queued.
	if again, _, err := store.claimNextJob(); err != nil || again != 0 {
		t.Fatalf("expected no second claim, got %d err=%v", again, err)
	}

	item := job.Items[0]
	if err := store.markItemProcessing(jobID, item.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.markItemCompleted(jobID, item.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.finalizeJob(jobID); err != nil {
		t.Fatal(err)
	}

	detail, err := store.GetJob(1, job.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Job.Status != JobCompleted || detail.Job.Counts.Completed != 1 || detail.Job.StartedAt == nil || detail.Job.FinishedAt == nil {
		t.Fatalf("unexpected completed job: %+v", detail.Job)
	}
	if detail.Items[0].Status != ItemCompleted {
		t.Fatalf("unexpected item status: %+v", detail.Items[0])
	}
}

func TestFailedItemsRetainErrorMessages(t *testing.T) {
	store := newTestStore(t)

	job, err := store.CreateJob(1, "mixed", []ItemSpec{
		{Name: "good.txt", Size: 1},
		{Name: "bad.txt", Size: 2},
	})
	if err != nil {
		t.Fatal(err)
	}

	jobID, _, err := store.claimNextJob()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.markItemProcessing(jobID, job.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := store.markItemCompleted(jobID, job.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := store.failItem(jobID, job.Items[1].ID, "disk full: no space left on device"); err != nil {
		t.Fatal(err)
	}
	if err := store.finalizeJob(jobID); err != nil {
		t.Fatal(err)
	}

	detail, err := store.GetJob(1, job.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Job.Status != JobFailed || detail.Job.Counts.Failed != 1 || detail.Job.Counts.Completed != 1 {
		t.Fatalf("unexpected failed job: %+v", detail.Job)
	}
	if detail.Items[1].Status != ItemFailed || detail.Items[1].Error != "disk full: no space left on device" {
		t.Fatalf("item failure message not retained: %+v", detail.Items[1])
	}
}

func TestResetInterruptedResumesJobs(t *testing.T) {
	store := newTestStore(t)

	job, err := store.CreateJob(1, "interrupted", []ItemSpec{{Name: "a.txt", Size: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.claimNextJob(); err != nil {
		t.Fatal(err)
	}
	if err := store.markItemProcessing(job.Job.ID, job.Items[0].ID); err != nil {
		t.Fatal(err)
	}

	// Simulate a server restart: in-progress state is reset back to
	// queued/pending so the job can be claimed again.
	if err := store.resetInterrupted(); err != nil {
		t.Fatal(err)
	}

	jobID, _, err := store.claimNextJob()
	if err != nil {
		t.Fatal(err)
	}
	if jobID != job.Job.ID {
		t.Fatalf("expected job %d to be claimable again after reset, got %d", job.Job.ID, jobID)
	}
	detail, err := store.GetJob(1, job.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Job.Status != JobRunning || detail.Items[0].Status != ItemPending {
		t.Fatalf("unexpected state after reset: job=%s item=%s", detail.Job.Status, detail.Items[0].Status)
	}
}
