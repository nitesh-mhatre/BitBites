package backup

import (
	"errors"
	"strings"
	"testing"
)

func TestWorkerProcessesQueuedJobs(t *testing.T) {
	store := newTestStore(t)
	worker := NewWorker(store, nil)
	worker.poll = 1 // tick immediately

	job, err := store.CreateJob(1, "photos", []ItemSpec{
		{Name: "a.jpg", Size: 10},
		{Name: "b.jpg", Size: 20},
	})
	if err != nil {
		t.Fatal(err)
	}

	worker.processQueued()

	detail, err := store.GetJob(1, job.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Job.Status != JobCompleted {
		t.Fatalf("expected job completed, got %s", detail.Job.Status)
	}
	if detail.Job.Counts.Completed != 2 {
		t.Fatalf("expected 2 completed items, got %+v", detail.Job.Counts)
	}
	for _, item := range detail.Items {
		if item.Status != ItemCompleted {
			t.Fatalf("expected item completed, got %s", item.Status)
		}
	}
}

func TestWorkerProcessesJobsSequentially(t *testing.T) {
	store := newTestStore(t)
	worker := NewWorker(store, nil)

	first, err := store.CreateJob(1, "one", []ItemSpec{{Name: "a.txt", Size: 1}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.CreateJob(1, "two", []ItemSpec{{Name: "b.txt", Size: 1}})
	if err != nil {
		t.Fatal(err)
	}

	worker.processQueued()

	if got, _ := store.GetJob(1, first.Job.ID); got.Job.Status != JobCompleted {
		t.Fatalf("expected first job completed, got %s", got.Job.Status)
	}
	if got, _ := store.GetJob(1, second.Job.ID); got.Job.Status != JobCompleted {
		t.Fatalf("expected second job completed, got %s", got.Job.Status)
	}
}

func TestWorkerRecordsItemFailures(t *testing.T) {
	store := newTestStore(t)
	worker := NewWorker(store, func(userID int, item Item) error {
		if userID != 1 {
			return errors.New("wrong user")
		}
		if strings.HasPrefix(item.Name, "bad") {
			return errors.New("source file unreadable")
		}
		return nil
	})

	job, err := store.CreateJob(1, "mixed", []ItemSpec{
		{Name: "good.txt", Size: 1},
		{Name: "bad.txt", Size: 2},
	})
	if err != nil {
		t.Fatal(err)
	}

	worker.processQueued()

	detail, err := store.GetJob(1, job.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Job.Status != JobFailed {
		t.Fatalf("expected job failed, got %s", detail.Job.Status)
	}
	if detail.Job.Counts.Completed != 1 || detail.Job.Counts.Failed != 1 {
		t.Fatalf("unexpected counts: %+v", detail.Job.Counts)
	}
	if detail.Items[1].Status != ItemFailed || detail.Items[1].Error != "source file unreadable" {
		t.Fatalf("expected failure with message, got %+v", detail.Items[1])
	}
}

func TestWorkerVerifiesItemsWithFileID(t *testing.T) {
	store := newTestStore(t)

	// A hook that mimics the server wiring: verify the item only when it
	// carries a file id, using the job owner's id.
	verified := map[int]bool{}
	worker := NewWorker(store, func(userID int, item Item) error {
		if item.FileID == 0 {
			return nil
		}
		if userID != 7 {
			return errors.New("item owned by another user")
		}
		verified[item.FileID] = true
		return nil
	})

	job, err := store.CreateJob(7, "verified", []ItemSpec{
		{Name: "a.jpg", Size: 1, FileID: 10},
		{Name: "b.txt", Size: 1},
	})
	if err != nil {
		t.Fatal(err)
	}

	worker.processQueued()

	detail, err := store.GetJob(7, job.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Job.Status != JobCompleted || detail.Job.Counts.Completed != 2 {
		t.Fatalf("expected job completed with 2 items, got %+v", detail.Job)
	}
	if !verified[10] {
		t.Fatal("expected item with file id 10 to reach the verify hook")
	}
	if detail.Items[0].FileID != 10 {
		t.Fatalf("expected persisted file id 10, got %+v", detail.Items[0])
	}
}

func TestWorkerResumesInterruptedJob(t *testing.T) {
	store := newTestStore(t)
	worker := NewWorker(store, nil)

	job, err := store.CreateJob(1, "interrupted", []ItemSpec{
		{Name: "a.txt", Size: 1},
		{Name: "b.txt", Size: 1},
		{Name: "c.txt", Size: 1},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Simulate a crash mid-run: the job was claimed and the first item made
	// it through before the server stopped.
	jobID, _, err := store.claimNextJob()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.markItemCompleted(jobID, job.Items[0].ID); err != nil {
		t.Fatal(err)
	}

	// After a restart the job is queued again, and the worker resumes without
	// redoing the already-completed item.
	if err := store.resetInterrupted(); err != nil {
		t.Fatal(err)
	}
	again, userID, err := store.claimNextJob()
	if err != nil {
		t.Fatal(err)
	}
	if again != job.Job.ID {
		t.Fatalf("expected job %d to resume, got %d", job.Job.ID, again)
	}
	if userID != 1 {
		t.Fatalf("expected claimed job user id 1, got %d", userID)
	}
	worker.runJob(again, userID)

	detail, err := store.GetJob(1, job.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Job.Status != JobCompleted || detail.Job.Counts.Completed != 3 {
		t.Fatalf("expected all 3 items completed after resume, got %+v", detail.Job)
	}
}
