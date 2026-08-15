package backup

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Job and item statuses. Jobs track a whole backup run; items track each
// file inside it. A job that is interrupted (server restart) is reset to
// queued on startup so its pending items can resume.
const (
	JobQueued    = "queued"
	JobRunning   = "running"
	JobCompleted = "completed"
	JobFailed    = "failed"

	ItemPending    = "pending"
	ItemProcessing = "processing"
	ItemCompleted  = "completed"
	ItemFailed     = "failed"
)

var (
	ErrNotFound = errors.New("backup job not found")
)

// ItemSpec is the client-side description of one file to back up. FileID is
// optional: when set, the worker verifies the stored upload with that id
// (SHA-256) instead of only marking the item done.
type ItemSpec struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	FileID int    `json:"fileId,omitempty"`
}

// Item is one file inside a backup job, with its own progress state.
type Item struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	FileID    int       `json:"fileId,omitempty"`
	Status    string    `json:"status"`
	Error     string    `json:"error,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Counts summarizes item progress for a job.
type Counts struct {
	Total      int `json:"total"`
	Pending    int `json:"pending"`
	Processing int `json:"processing"`
	Completed  int `json:"completed"`
	Failed     int `json:"failed"`
}

// Job is the public metadata record for a backup run. StartedAt and
// FinishedAt are nil until the job is claimed and finalized.
type Job struct {
	ID         int        `json:"id"`
	UserID     int        `json:"userId"`
	Name       string     `json:"name"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"createdAt"`
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Counts     Counts     `json:"counts"`
}

// JobWithItems pairs a job with its items, newest job first by construction.
type JobWithItems struct {
	Job   Job    `json:"job"`
	Items []Item `json:"items"`
}

// migrations are applied in order; PRAGMA user_version tracks the current
// schema version so each migration runs exactly once.
var migrations = []string{
	`CREATE TABLE IF NOT EXISTS backup_jobs (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id     INTEGER NOT NULL,
		name        TEXT    NOT NULL,
		status      TEXT    NOT NULL,
		created_at  TEXT    NOT NULL,
		started_at  TEXT,
		finished_at TEXT
	);
	CREATE TABLE IF NOT EXISTS backup_items (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		job_id     INTEGER NOT NULL REFERENCES backup_jobs(id) ON DELETE CASCADE,
		name       TEXT    NOT NULL,
		size       INTEGER NOT NULL DEFAULT 0,
		status     TEXT    NOT NULL,
		error      TEXT,
		created_at TEXT    NOT NULL,
		updated_at TEXT    NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_backup_jobs_user_id ON backup_jobs(user_id);
	CREATE INDEX IF NOT EXISTS idx_backup_jobs_status ON backup_jobs(status);
	CREATE INDEX IF NOT EXISTS idx_backup_items_job_id ON backup_items(job_id);`,
	// v2: optional link to the uploaded file id so the worker can verify the
	// backed-up item against the stored file's SHA-256 digest.
	`ALTER TABLE backup_items ADD COLUMN file_id INTEGER NOT NULL DEFAULT 0;`,
	// v3: a small settings table so the pause flag survives restarts.
	`CREATE TABLE IF NOT EXISTS settings (
		key   TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);`,
}

// Store persists backup jobs and per-item progress in SQLite.
type Store struct {
	db *sql.DB
}

// NewStore opens (creating if needed) the SQLite database at dbPath, applies
// pending migrations, and resets any jobs left in an in-progress state by a
// previous run so interrupted backups can resume.
func NewStore(dbPath string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	// A single connection serializes access, matching the auth and files
	// stores.
	db.SetMaxOpenConns(1)

	store := &Store{db: db}
	if err := store.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	if err := store.resetInterrupted(); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

// Paused reports whether automatic backup processing is paused.
func (s *Store) Paused() bool {
	var value string
	err := s.db.QueryRow("SELECT value FROM settings WHERE key = 'paused'").Scan(&value)
	return err == nil && value == "1"
}

// SetPaused pauses (or resumes) the automatic backup worker.
func (s *Store) SetPaused(paused bool) error {
	value := "0"
	if paused {
		value = "1"
	}
	_, err := s.db.Exec(
		"INSERT INTO settings (key, value) VALUES ('paused', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		value,
	)
	return err
}

// migrate applies any schema migrations newer than the current
// PRAGMA user_version.
func (s *Store) migrate() error {
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	for i := version; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		for _, stmt := range strings.Split(migrations[i], ";") {
			stmt = strings.TrimSpace(stmt)
			if stmt == "" {
				continue
			}
			if _, err := tx.Exec(stmt); err != nil {
				tx.Rollback()
				return fmt.Errorf("migration %d: %w", i+1, err)
			}
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d (version bump): %w", i+1, err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// resetInterrupted returns jobs and items that were mid-flight when the
// server stopped back to a queued/pending state so they can resume.
func (s *Store) resetInterrupted() error {
	if _, err := s.db.Exec(
		"UPDATE backup_jobs SET status = ?, started_at = NULL WHERE status = ?",
		JobQueued, JobRunning,
	); err != nil {
		return err
	}
	_, err := s.db.Exec(
		"UPDATE backup_items SET status = ?, updated_at = ? WHERE status = ?",
		ItemPending, formatTime(time.Now().UTC()), ItemProcessing,
	)
	return err
}

// CreateJob enqueues a new backup job for the user with the given items.
// An empty name falls back to a friendly default.
func (s *Store) CreateJob(userID int, name string, items []ItemSpec) (JobWithItems, error) {
	if name == "" {
		name = "Backup"
	}

	now := time.Now().UTC()
	tx, err := s.db.Begin()
	if err != nil {
		return JobWithItems{}, err
	}
	defer tx.Rollback()

	res, err := tx.Exec(
		"INSERT INTO backup_jobs (user_id, name, status, created_at) VALUES (?, ?, ?, ?)",
		userID, name, JobQueued, formatTime(now),
	)
	if err != nil {
		return JobWithItems{}, err
	}
	jobID, err := res.LastInsertId()
	if err != nil {
		return JobWithItems{}, err
	}

	created := make([]Item, 0, len(items))
	for _, spec := range items {
		if strings.TrimSpace(spec.Name) == "" {
			continue
		}
		it, err := tx.Exec(
			"INSERT INTO backup_items (job_id, name, size, file_id, status, error, created_at, updated_at) VALUES (?, ?, ?, ?, ?, NULL, ?, ?)",
			jobID, spec.Name, spec.Size, spec.FileID, ItemPending, formatTime(now), formatTime(now),
		)
		if err != nil {
			return JobWithItems{}, err
		}
		itemID, err := it.LastInsertId()
		if err != nil {
			return JobWithItems{}, err
		}
		created = append(created, Item{
			ID:        int(itemID),
			Name:      spec.Name,
			Size:      spec.Size,
			FileID:    spec.FileID,
			Status:    ItemPending,
			CreatedAt: now,
			UpdatedAt: now,
		})
	}

	if err := tx.Commit(); err != nil {
		return JobWithItems{}, err
	}

	return JobWithItems{
		Job: Job{
			ID:        int(jobID),
			UserID:    userID,
			Name:      name,
			Status:    JobQueued,
			CreatedAt: now,
			Counts:    countItems(created),
		},
		Items: created,
	}, nil
}

// ListJobs returns the user's jobs, newest first, with item progress counts.
func (s *Store) ListJobs(userID int) ([]Job, error) {
	rows, err := s.db.Query(
		`SELECT j.id, j.user_id, j.name, j.status, j.created_at, j.started_at, j.finished_at,
		        COUNT(i.id),
		        COUNT(CASE WHEN i.status = ? THEN 1 END),
		        COUNT(CASE WHEN i.status = ? THEN 1 END),
		        COUNT(CASE WHEN i.status = ? THEN 1 END),
		        COUNT(CASE WHEN i.status = ? THEN 1 END)
		 FROM backup_jobs j LEFT JOIN backup_items i ON i.job_id = j.id
		 WHERE j.user_id = ?
		 GROUP BY j.id ORDER BY j.id DESC`,
		ItemPending, ItemProcessing, ItemCompleted, ItemFailed, userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	jobs := []Job{}
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

// GetJob returns one of the user's jobs with its items, in insertion order.
func (s *Store) GetJob(userID, id int) (JobWithItems, error) {
	job, err := scanJob(s.db.QueryRow(
		`SELECT j.id, j.user_id, j.name, j.status, j.created_at, j.started_at, j.finished_at,
		        COUNT(i.id),
		        COUNT(CASE WHEN i.status = ? THEN 1 END),
		        COUNT(CASE WHEN i.status = ? THEN 1 END),
		        COUNT(CASE WHEN i.status = ? THEN 1 END),
		        COUNT(CASE WHEN i.status = ? THEN 1 END)
		 FROM backup_jobs j LEFT JOIN backup_items i ON i.job_id = j.id
		 WHERE j.id = ? AND j.user_id = ?
		 GROUP BY j.id`,
		ItemPending, ItemProcessing, ItemCompleted, ItemFailed, id, userID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return JobWithItems{}, ErrNotFound
	}
	if err != nil {
		return JobWithItems{}, err
	}

	rows, err := s.db.Query(
		`SELECT id, name, size, file_id, status, error, created_at, updated_at
		 FROM backup_items WHERE job_id = ? ORDER BY id`,
		id,
	)
	if err != nil {
		return JobWithItems{}, err
	}
	defer rows.Close()

	items := []Item{}
	for rows.Next() {
		var item Item
		var errText sql.NullString
		var createdAt, updatedAt string
		if err := rows.Scan(&item.ID, &item.Name, &item.Size, &item.FileID, &item.Status, &errText, &createdAt, &updatedAt); err != nil {
			return JobWithItems{}, err
		}
		item.Error = errText.String
		if item.CreatedAt, err = parseTime(createdAt); err != nil {
			return JobWithItems{}, err
		}
		if item.UpdatedAt, err = parseTime(updatedAt); err != nil {
			return JobWithItems{}, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return JobWithItems{}, err
	}

	return JobWithItems{Job: job, Items: items}, nil
}

// claimNextJob atomically moves the oldest queued job to running and returns
// its id and the owning user id, or (0, 0, nil) when there is nothing to do.
// The user id lets the worker verify items against that user's stored files.
func (s *Store) claimNextJob() (jobID, userID int, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	err = tx.QueryRow("SELECT id, user_id FROM backup_jobs WHERE status = ? ORDER BY id LIMIT 1", JobQueued).Scan(&jobID, &userID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, tx.Commit()
	}
	if err != nil {
		return 0, 0, err
	}

	res, err := tx.Exec(
		"UPDATE backup_jobs SET status = ?, started_at = ? WHERE id = ? AND status = ?",
		JobRunning, formatTime(time.Now().UTC()), jobID, JobQueued,
	)
	if err != nil {
		return 0, 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, 0, err
	}
	if n == 0 {
		// Another worker claimed it first.
		return 0, 0, tx.Commit()
	}
	return jobID, userID, tx.Commit()
}

// listItems returns a job's items in insertion order. Only the worker calls
// this on a job it has claimed.
func (s *Store) listItems(jobID int) ([]Item, error) {
	rows, err := s.db.Query(
		"SELECT id, name, size, file_id, status, error, created_at, updated_at FROM backup_items WHERE job_id = ? ORDER BY id",
		jobID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []Item{}
	for rows.Next() {
		var item Item
		var errText sql.NullString
		var createdAt, updatedAt string
		if err := rows.Scan(&item.ID, &item.Name, &item.Size, &item.FileID, &item.Status, &errText, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		item.Error = errText.String
		if item.CreatedAt, err = parseTime(createdAt); err != nil {
			return nil, err
		}
		if item.UpdatedAt, err = parseTime(updatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// markItemProcessing flags one item as being worked on.
func (s *Store) markItemProcessing(jobID, itemID int) error {
	_, err := s.db.Exec(
		"UPDATE backup_items SET status = ?, updated_at = ? WHERE id = ? AND job_id = ?",
		ItemProcessing, formatTime(time.Now().UTC()), itemID, jobID,
	)
	return err
}

// markItemCompleted flags one item as done.
func (s *Store) markItemCompleted(jobID, itemID int) error {
	_, err := s.db.Exec(
		"UPDATE backup_items SET status = ?, error = NULL, updated_at = ? WHERE id = ? AND job_id = ?",
		ItemCompleted, formatTime(time.Now().UTC()), itemID, jobID,
	)
	return err
}

// failItem records a per-item failure with a human-readable message so the
// UI can show exactly why an item did not back up.
func (s *Store) failItem(jobID, itemID int, message string) error {
	_, err := s.db.Exec(
		"UPDATE backup_items SET status = ?, error = ?, updated_at = ? WHERE id = ? AND job_id = ?",
		ItemFailed, message, formatTime(time.Now().UTC()), itemID, jobID,
	)
	return err
}

// finalizeJob closes out a claimed job. If any item failed, the job fails so
// the user can retry; otherwise it completes.
func (s *Store) finalizeJob(jobID int) error {
	var failed, pending int
	err := s.db.QueryRow(
		`SELECT COUNT(CASE WHEN status = ? THEN 1 END),
		        COUNT(CASE WHEN status IN (?, ?) THEN 1 END)
		 FROM backup_items WHERE job_id = ?`,
		ItemFailed, ItemPending, ItemProcessing, jobID,
	).Scan(&failed, &pending)
	if err != nil {
		return err
	}

	status := JobCompleted
	if failed > 0 {
		status = JobFailed
	} else if pending > 0 {
		// Not all items were visited; leave the job queued so the worker
		// picks it up again and resumes where it left off.
		_, err := s.db.Exec(
			"UPDATE backup_jobs SET status = ?, started_at = NULL WHERE id = ?",
			JobQueued, jobID,
		)
		return err
	}

	_, err = s.db.Exec(
		"UPDATE backup_jobs SET status = ?, finished_at = ? WHERE id = ?",
		status, formatTime(time.Now().UTC()), jobID,
	)
	return err
}

// countItems tallies item statuses for a freshly created job.
func countItems(items []Item) Counts {
	var counts Counts
	counts.Total = len(items)
	for _, item := range items {
		switch item.Status {
		case ItemPending:
			counts.Pending++
		case ItemProcessing:
			counts.Processing++
		case ItemCompleted:
			counts.Completed++
		case ItemFailed:
			counts.Failed++
		}
	}
	return counts
}

type scanner interface {
	Scan(dest ...any) error
}

func scanJob(row scanner) (Job, error) {
	var job Job
	var startedAt, finishedAt time.Time
	err := row.Scan(
		&job.ID, &job.UserID, &job.Name, &job.Status, &nullTime{&job.CreatedAt},
		&nullTime{&startedAt}, &nullTime{&finishedAt},
		&job.Counts.Total, &job.Counts.Pending, &job.Counts.Processing,
		&job.Counts.Completed, &job.Counts.Failed,
	)
	if !startedAt.IsZero() {
		job.StartedAt = &startedAt
	}
	if !finishedAt.IsZero() {
		job.FinishedAt = &finishedAt
	}
	return job, err
}

// nullTime scans a TEXT column that may be NULL into a time.Time.
type nullTime struct {
	t *time.Time
}

func (n *nullTime) Scan(value any) error {
	if value == nil {
		*n.t = time.Time{}
		return nil
	}
	parsed, err := parseTime(fmt.Sprint(value))
	if err != nil {
		return err
	}
	*n.t = parsed
	return nil
}

func parseTime(value string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse time %q: %w", value, err)
	}
	return parsed, nil
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}
