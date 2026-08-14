package files

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// MaxUploadBytes caps the size of a single uploaded file. It is a variable so
// tests can lower it.
var MaxUploadBytes int64 = 1 << 30 // 1 GiB

var (
	ErrNotFound      = errors.New("file not found")
	ErrTooLarge      = errors.New("file exceeds maximum upload size")
	ErrQuotaExceeded = errors.New("storage quota exceeded")
)

// File is the public metadata record for a stored upload. SHA256 is the
// lowercase hex digest of the stored bytes, computed at upload time and
// re-verified on demand so clients can confirm the file arrived intact.
type File struct {
	ID          int       `json:"id"`
	UserID      int       `json:"userId"`
	Name        string    `json:"name"`
	ContentType string    `json:"contentType"`
	Size        int64     `json:"size"`
	SHA256      string    `json:"sha256"`
	CreatedAt   time.Time `json:"createdAt"`
}

// migrations are applied in order; PRAGMA user_version tracks the current
// schema version so each migration runs exactly once.
var migrations = []string{
	`CREATE TABLE IF NOT EXISTS files (
		id           INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id      INTEGER NOT NULL,
		name         TEXT    NOT NULL,
		content_type TEXT    NOT NULL,
		size         INTEGER NOT NULL,
		created_at   TEXT    NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_files_user_id ON files(user_id);`,
	// v2: SHA-256 digest of the stored bytes for upload verification.
	`ALTER TABLE files ADD COLUMN sha256 TEXT NOT NULL DEFAULT '';`,
}

// Store persists uploaded file metadata in SQLite and their bytes under
// dataRoot, one subdirectory per user. File bytes live at
// dataRoot/{userID}/{id}; the path never contains user-supplied names, so an
// upload cannot escape the data root.
type Store struct {
	db       *sql.DB
	dataRoot string
}

// NewStore opens (creating if needed) the SQLite database at dbPath and the
// data directory at dataRoot.
func NewStore(dbPath, dataRoot string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataRoot, 0o755); err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	// A single connection serializes access, matching the auth store.
	db.SetMaxOpenConns(1)

	store := &Store{db: db, dataRoot: dataRoot}
	if err := store.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	if err := store.backfillHashes(); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error {
	return s.db.Close()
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

func (s *Store) userDir(userID int) string {
	return filepath.Join(s.dataRoot, strconv.Itoa(userID))
}

func (s *Store) diskPath(userID, id int) string {
	return filepath.Join(s.userDir(userID), strconv.Itoa(id))
}

// Create streams src to disk and records metadata. A quotaMB greater than 0
// enforces the per-user storage quota in megabytes (0 = unlimited).
func (s *Store) Create(userID int, name, contentType string, quotaMB int, src io.Reader) (File, error) {
	if err := os.MkdirAll(s.userDir(userID), 0o755); err != nil {
		return File{}, err
	}

	tmp, err := os.CreateTemp(s.userDir(userID), ".upload-*")
	if err != nil {
		return File{}, err
	}
	defer os.Remove(tmp.Name())

	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(src, MaxUploadBytes+1))
	if err != nil {
		tmp.Close()
		return File{}, err
	}
	if written > MaxUploadBytes {
		tmp.Close()
		return File{}, ErrTooLarge
	}

	if quotaMB > 0 {
		used, err := s.usedBytes(userID)
		if err != nil {
			tmp.Close()
			return File{}, err
		}
		if used+written > int64(quotaMB)*1024*1024 {
			tmp.Close()
			return File{}, ErrQuotaExceeded
		}
	}

	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return File{}, err
	}
	if err := tmp.Close(); err != nil {
		return File{}, err
	}

	sum := hex.EncodeToString(hasher.Sum(nil))

	now := time.Now().UTC()
	res, err := s.db.Exec(
		"INSERT INTO files (user_id, name, content_type, size, sha256, created_at) VALUES (?, ?, ?, ?, ?, ?)",
		userID, name, contentType, written, sum, formatTime(now),
	)
	if err != nil {
		return File{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return File{}, err
	}

	if err := os.Rename(tmp.Name(), s.diskPath(userID, int(id))); err != nil {
		_, _ = s.db.Exec("DELETE FROM files WHERE id = ?", id)
		return File{}, err
	}

	return File{
		ID:          int(id),
		UserID:      userID,
		Name:        name,
		ContentType: contentType,
		Size:        written,
		SHA256:      sum,
		CreatedAt:   now,
	}, nil
}

// ListByUser returns the user's files, newest first.
func (s *Store) ListByUser(userID int) ([]File, error) {
	rows, err := s.db.Query(
		"SELECT id, user_id, name, content_type, size, sha256, created_at FROM files WHERE user_id = ? ORDER BY id DESC",
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	files := []File{}
	for rows.Next() {
		var f File
		var createdAt string
		if err := rows.Scan(&f.ID, &f.UserID, &f.Name, &f.ContentType, &f.Size, &f.SHA256, &createdAt); err != nil {
			return nil, err
		}
		parsed, err := time.Parse(time.RFC3339Nano, createdAt)
		if err != nil {
			return nil, fmt.Errorf("parse created_at: %w", err)
		}
		f.CreatedAt = parsed
		files = append(files, f)
	}
	return files, rows.Err()
}

// Get returns metadata for one of the user's files.
func (s *Store) Get(userID, id int) (File, error) {
	return s.fileFromQuery(
		"SELECT id, user_id, name, content_type, size, sha256, created_at FROM files WHERE id = ? AND user_id = ?",
		id, userID,
	)
}

// Open returns a readable handle plus metadata for one of the user's files.
func (s *Store) Open(userID, id int) (*os.File, File, error) {
	f, err := s.Get(userID, id)
	if err != nil {
		return nil, File{}, err
	}
	handle, err := os.Open(s.diskPath(userID, id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, File{}, ErrNotFound
		}
		return nil, File{}, err
	}
	return handle, f, nil
}

// Delete removes the file's metadata and bytes. It returns false when the
// file does not belong to the user or does not exist.
func (s *Store) Delete(userID, id int) (bool, error) {
	res, err := s.db.Exec("DELETE FROM files WHERE id = ? AND user_id = ?", id, userID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n == 0 {
		return false, nil
	}
	if err := os.Remove(s.diskPath(userID, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return true, err
	}
	return true, nil
}

// backfillHashes computes and stores the SHA-256 digest for any file record
// that predates the sha256 column (migration v2). Files whose bytes are
// missing are left with an empty hash so they surface as unverifiable rather
// than silently "verified".
func (s *Store) backfillHashes() error {
	rows, err := s.db.Query("SELECT id, user_id FROM files WHERE sha256 = ''")
	if err != nil {
		return err
	}
	defer rows.Close()

	var ids []int
	var userIDs []int
	for rows.Next() {
		var id, userID int
		if err := rows.Scan(&id, &userID); err != nil {
			return err
		}
		ids = append(ids, id)
		userIDs = append(userIDs, userID)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for i, id := range ids {
		hash, err := s.hashOnDisk(userIDs[i], id)
		if err != nil {
			continue // missing or unreadable bytes: leave empty for now
		}
		if _, err := s.db.Exec("UPDATE files SET sha256 = ? WHERE id = ?", hash, id); err != nil {
			return err
		}
	}
	return nil
}

// hashOnDisk computes the SHA-256 digest of the file's bytes on disk.
func (s *Store) hashOnDisk(userID, id int) (string, error) {
	handle, err := os.Open(s.diskPath(userID, id))
	if err != nil {
		return "", err
	}
	defer handle.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, handle); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

// Verify recomputes the SHA-256 digest of the file's bytes on disk and
// reports whether it matches the digest recorded at upload time. A file with
// no recorded digest (legacy record whose backfill could not read the bytes)
// is reported as verified=false so callers never mistake a missing hash for a
// good one.
func (s *Store) Verify(userID, id int) (File, bool, error) {
	f, err := s.Get(userID, id)
	if err != nil {
		return File{}, false, err
	}
	hash, err := s.hashOnDisk(userID, id)
	if errors.Is(err, os.ErrNotExist) {
		return File{}, false, ErrNotFound
	}
	if err != nil {
		return File{}, false, err
	}
	return f, f.SHA256 != "" && hash == f.SHA256, nil
}

func (s *Store) usedBytes(userID int) (int64, error) {
	var total int64
	if err := s.db.QueryRow("SELECT COALESCE(SUM(size), 0) FROM files WHERE user_id = ?", userID).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

func (s *Store) fileFromQuery(query string, args ...any) (File, error) {
	var f File
	var createdAt string
	err := s.db.QueryRow(query, args...).Scan(&f.ID, &f.UserID, &f.Name, &f.ContentType, &f.Size, &f.SHA256, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return File{}, ErrNotFound
	}
	if err != nil {
		return File{}, err
	}
	parsed, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return File{}, fmt.Errorf("parse created_at: %w", err)
	}
	f.CreatedAt = parsed
	return f, nil
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}
