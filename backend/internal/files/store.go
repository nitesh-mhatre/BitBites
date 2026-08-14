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
	"sync/atomic"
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

// Thumbnail generation statuses. New images are queued as pending, the
// background worker generates and caches a JPEG, then marks the file ready
// (or failed for undecodable formats like HEIC).
const (
	ThumbNone       = "none"
	ThumbPending    = "pending"
	ThumbProcessing = "processing"
	ThumbReady      = "ready"
	ThumbFailed     = "failed"
)

// Drive storage modes. Mirror (default) writes every upload to every online
// drive so either SD card can serve it; independent spreads files across
// drives for more total capacity with no redundancy.
const (
	DriveModeMirror      = "mirror"
	DriveModeIndependent = "independent"
	settingDriveMode     = "drive_mode"
)

// Drive is one storage location (e.g. an SD card) holding file bytes.
// Drive 0 is always the primary data root; extra drives are registered at
// startup from the environment.
type Drive struct {
	ID     int    `json:"id"`
	Path   string `json:"path"`
	Online bool   `json:"online"`
}

// File is the public metadata record for a stored upload. SHA256 is the
// lowercase hex digest of the stored bytes, computed at upload time and
// re-verified on demand so clients can confirm the file arrived intact.
// DriveID is the drive holding the canonical copy (in mirror mode every
// online drive holds a copy). FolderID is the user folder holding the file
// (nil = the user's root).
type File struct {
	ID          int       `json:"id"`
	UserID      int       `json:"userId"`
	Name        string    `json:"name"`
	ContentType string    `json:"contentType"`
	Size        int64     `json:"size"`
	SHA256      string    `json:"sha256"`
	DriveID     int       `json:"driveId"`
	FolderID    *int      `json:"folderId"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Folder is a user-created container for organizing uploaded documents.
// ParentID is nil for root-level folders; folders nest arbitrarily deep, so
// subfolders are just folders whose parent is another folder.
type Folder struct {
	ID       int    `json:"id"`
	UserID   int    `json:"userId"`
	ParentID *int   `json:"parentId"`
	Name     string `json:"name"`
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
	// v3: background thumbnail generation status. Images are queued as
	// 'pending', the worker generates and caches a JPEG, then marks the file
	// 'ready' (or 'failed' for undecodable formats like HEIC). Existing
	// images are backfilled to pending so the worker picks them up too.
	`ALTER TABLE files ADD COLUMN thumbnail_status TEXT NOT NULL DEFAULT 'none';
	UPDATE files SET thumbnail_status = 'pending' WHERE content_type LIKE 'image/%' AND thumbnail_status = 'none';`,
	// v4: multiple storage drives (e.g. two SD cards). The drives table
	// registers every storage root, settings holds the storage mode
	// (mirror/independent), and files record which drive holds the canonical
	// copy.
	`CREATE TABLE IF NOT EXISTS drives (
		id        INTEGER PRIMARY KEY,
		path      TEXT    NOT NULL UNIQUE,
		added_at  TEXT    NOT NULL
	);
	CREATE TABLE IF NOT EXISTS settings (
		key   TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);
	ALTER TABLE files ADD COLUMN drive_id INTEGER NOT NULL DEFAULT 0;`,
	// v5: user folders for organizing documents. Files gain an optional
	// folder_id (NULL = user root) and folders nest via parent_id, so
	// subfolders are just folders whose parent is another folder.
	`CREATE TABLE IF NOT EXISTS folders (
		id        INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id   INTEGER NOT NULL,
		parent_id INTEGER,
		name      TEXT    NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_folders_user_id ON folders(user_id);
	ALTER TABLE files ADD COLUMN folder_id INTEGER;`,
}

// Store persists uploaded file metadata in SQLite and their bytes under the
// registered drive roots, one subdirectory per user. File bytes live at
// {drive}/{userID}/{id}; the path never contains user-supplied names, so an
// upload cannot escape a drive root.
type Store struct {
	db       *sql.DB
	dataRoot string
	drives   []Drive
	// roundRobin is an atomic counter used to spread uploads across drives
	// in independent mode.
	roundRobin uint64
}

// NewStore opens (creating if needed) the SQLite database at dbPath and the
// data directory at dataRoot. extraRoots are additional storage drives (e.g.
// a second SD card); the primary dataRoot is always drive 0. Drive roots are
// registered in the drives table so they persist across restarts.
func NewStore(dbPath, dataRoot string, extraRoots ...string) (*Store, error) {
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
	if err := store.registerDrives(append([]string{dataRoot}, extraRoots...)); err != nil {
		db.Close()
		return nil, err
	}
	drives, err := store.Drives()
	if err != nil {
		db.Close()
		return nil, err
	}
	store.drives = drives
	if err := store.backfillHashes(); err != nil {
		db.Close()
		return nil, err
	}
	if err := store.resetInterruptedThumbnails(); err != nil {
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

// userDir returns the per-user byte directory on a specific drive. Drive 0 is
// the primary data root, so callers that only care about the primary can pass
// driveID 0 (the historical single-drive layout).
func (s *Store) userDir(driveID, userID int) string {
	if driveID >= 0 && driveID < len(s.drives) {
		return filepath.Join(s.drives[driveID].Path, strconv.Itoa(userID))
	}
	return filepath.Join(s.dataRoot, strconv.Itoa(userID))
}

func (s *Store) diskPath(driveID, userID, id int) string {
	return filepath.Join(s.userDir(driveID, userID), strconv.Itoa(id))
}

func (s *Store) thumbPath(userID, id int) string {
	return filepath.Join(s.userDir(0, userID), strconv.Itoa(id)+".thumb.jpg")
}

// registerDrives inserts the given roots into the drives table (drive 0 is
// always the primary data root), then loads the full drive list. Roots are
// matched by path so re-adding an existing root is a no-op.
func (s *Store) registerDrives(roots []string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for i, root := range roots {
		// Primary is always drive 0; extras get sequential ids. INSERT OR
		// IGNORE keeps the original id for a path that already exists.
		res, err := tx.Exec(
			"INSERT OR IGNORE INTO drives (id, path, added_at) VALUES (?, ?, ?)",
			i, root, formatTime(time.Now().UTC()),
		)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err == nil && n == 0 {
			// Path already present but with a different id: update the id so
			// drive 0 always stays the primary root.
			if _, err := tx.Exec("UPDATE drives SET id = ? WHERE path = ?", i, root); err != nil {
				return err
			}
		}
	}

	// Repoint any rows that were shifted by an id change.
	if _, err := tx.Exec("UPDATE files SET drive_id = 0 WHERE drive_id > 0 AND drive_id NOT IN (SELECT id FROM drives)"); err != nil {
		return err
	}
	return tx.Commit()
}

// onlineDrives returns the drives whose root directory currently exists.
func (s *Store) onlineDrives() []Drive {
	var online []Drive
	for _, d := range s.drives {
		info, err := os.Stat(d.Path)
		if err == nil && info.IsDir() {
			d.Online = true
			online = append(online, d)
		}
	}
	return online
}

// targetDrives decides where an upload's bytes go based on the configured
// mode. In mirror mode every online drive receives a copy (canonical is the
// primary); in independent mode one online drive is picked round-robin.
func (s *Store) targetDrives() (targets []Drive, canonical Drive, err error) {
	online := s.onlineDrives()
	if len(online) == 0 {
		return nil, Drive{}, errors.New("no storage drives available")
	}

	mode, err := s.DriveMode()
	if err != nil {
		return nil, Drive{}, err
	}

	switch mode {
	case DriveModeIndependent:
		// Round-robin across online drives so consecutive uploads spread
		// instead of clustering on one card.
		n := atomic.AddUint64(&s.roundRobin, 1)
		pick := online[(int(n)-1)%len(online)]
		return []Drive{pick}, pick, nil
	default: // mirror
		canonical = online[0]
		return online, canonical, nil
	}
}

// placeFile moves src into dst, creating the destination directory first.
func placeFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.Rename(src, dst)
}

// copyFile copies src to dst, creating the destination directory first.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Drives returns the registered drives with their online status.
func (s *Store) Drives() ([]Drive, error) {
	rows, err := s.db.Query("SELECT id, path FROM drives ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	drives := []Drive{}
	for rows.Next() {
		var d Drive
		if err := rows.Scan(&d.ID, &d.Path); err != nil {
			return nil, err
		}
		drives = append(drives, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	online := map[int]bool{}
	for _, d := range s.onlineDrives() {
		online[d.ID] = true
	}
	for i := range drives {
		drives[i].Online = online[drives[i].ID]
	}
	return drives, nil
}

// DriveMode returns the configured storage mode (mirror by default).
func (s *Store) DriveMode() (string, error) {
	var mode string
	err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", settingDriveMode).Scan(&mode)
	if errors.Is(err, sql.ErrNoRows) {
		return DriveModeMirror, nil
	}
	if err != nil {
		return "", err
	}
	return mode, nil
}

// SetDriveMode persists the storage mode (mirror or independent).
func (s *Store) SetDriveMode(mode string) error {
	if mode != DriveModeMirror && mode != DriveModeIndependent {
		return errors.New("drive mode must be 'mirror' or 'independent'")
	}
	_, err := s.db.Exec(
		"INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		settingDriveMode, mode,
	)
	return err
}

// Create streams src to disk and records metadata. A quotaMB greater than 0
// enforces the per-user storage quota in megabytes (0 = unlimited). In mirror
// mode the bytes are copied to every online drive; in independent mode they
// are written to one drive (round-robin across online drives). The drive that
// holds the canonical copy is recorded on the file row.
func (s *Store) Create(userID int, name, contentType string, quotaMB int, src io.Reader) (File, error) {
	targets, canonical, err := s.targetDrives()
	if err != nil {
		return File{}, err
	}

	if err := os.MkdirAll(s.userDir(0, userID), 0o755); err != nil {
		return File{}, err
	}

	// Write the upload to a temp file on the primary drive first; after the
	// metadata row is created it is moved/copied to the target drive(s).
	tmp, err := os.CreateTemp(s.userDir(0, userID), ".upload-*")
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

	// Only raster image content types get queued for thumbnail generation;
	// everything else (documents, audio, video) never needs one.
	thumbStatus := "none"
	if strings.HasPrefix(contentType, "image/") {
		thumbStatus = ThumbPending
	}

	now := time.Now().UTC()
	res, err := s.db.Exec(
		"INSERT INTO files (user_id, name, content_type, size, sha256, thumbnail_status, drive_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		userID, name, contentType, written, sum, thumbStatus, canonical.ID, formatTime(now),
	)
	if err != nil {
		return File{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return File{}, err
	}

	// Place the canonical copy, then mirror to the remaining targets.
	if err := placeFile(tmp.Name(), s.diskPath(canonical.ID, userID, int(id))); err != nil {
		_, _ = s.db.Exec("DELETE FROM files WHERE id = ?", id)
		return File{}, err
	}
	canonicalPath := s.diskPath(canonical.ID, userID, int(id))
	for _, drive := range targets {
		if drive.ID == canonical.ID {
			continue
		}
		if err := copyFile(canonicalPath, s.diskPath(drive.ID, userID, int(id))); err != nil {
			// A mirror copy failed but the canonical copy exists; keep the
			// file rather than failing the upload.
			continue
		}
	}

	return File{
		ID:          int(id),
		UserID:      userID,
		Name:        name,
		ContentType: contentType,
		Size:        written,
		SHA256:      sum,
		DriveID:     canonical.ID,
		CreatedAt:   now,
	}, nil
}

// ListByUser returns the user's files, newest first.
func (s *Store) ListByUser(userID int) ([]File, error) {
	rows, err := s.db.Query(
		"SELECT id, user_id, name, content_type, size, sha256, drive_id, folder_id, created_at FROM files WHERE user_id = ? ORDER BY id DESC",
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	files := []File{}
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, rows.Err()
}

// Get returns metadata for one of the user's files.
func (s *Store) Get(userID, id int) (File, error) {
	return s.fileFromQuery(
		"SELECT id, user_id, name, content_type, size, sha256, drive_id, folder_id, created_at FROM files WHERE id = ? AND user_id = ?",
		id, userID,
	)
}

// Open returns a readable handle plus metadata for one of the user's files.
// The canonical drive is tried first; in mirror mode the remaining drives are
// tried as fallbacks so a single missing SD card does not break reads.
func (s *Store) Open(userID, id int) (*os.File, File, error) {
	f, err := s.Get(userID, id)
	if err != nil {
		return nil, File{}, err
	}
	handle, err := s.openBytes(userID, id, f.DriveID)
	if err != nil {
		return nil, File{}, err
	}
	return handle, f, nil
}

// openBytes opens the file's bytes, trying the recorded drive first and then
// falling back to the other drives.
func (s *Store) openBytes(userID, id, driveID int) (*os.File, error) {
	order := []int{driveID}
	for _, d := range s.drives {
		if d.ID != driveID {
			order = append(order, d.ID)
		}
	}
	for _, did := range order {
		handle, err := os.Open(s.diskPath(did, userID, id))
		if err == nil {
			return handle, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return nil, ErrNotFound
}

// Delete removes the file's metadata and bytes from every drive. It returns
// false when the file does not belong to the user or does not exist.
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
	for _, d := range s.drives {
		if err := os.Remove(s.diskPath(d.ID, userID, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return true, err
		}
	}
	if err := os.Remove(s.thumbPath(userID, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return true, err
	}
	return true, nil
}

// DeleteUserData removes every file (bytes on all drives, thumbnails, and
// metadata rows) owned by the user. It returns the number of files removed.
func (s *Store) DeleteUserData(userID int) (int, error) {
	rows, err := s.db.Query("SELECT id FROM files WHERE user_id = ?", userID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}

	for _, id := range ids {
		for _, d := range s.drives {
			if err := os.Remove(s.diskPath(d.ID, userID, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return len(ids), err
			}
		}
		if err := os.Remove(s.thumbPath(userID, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return len(ids), err
		}
	}

	if _, err := s.db.Exec("DELETE FROM files WHERE user_id = ?", userID); err != nil {
		return len(ids), err
	}
	if _, err := s.db.Exec("DELETE FROM folders WHERE user_id = ?", userID); err != nil {
		return len(ids), err
	}
	return len(ids), nil
}

// CreateFolder creates a new folder under the given parent (nil = user root).
// The parent must belong to the same user, so folders can never cross users.
func (s *Store) CreateFolder(userID int, name string, parentID *int) (Folder, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Folder{}, errors.New("folder name is required")
	}
	if parentID != nil {
		if _, err := s.folderFromQuery(
			"SELECT id, user_id, parent_id, name FROM folders WHERE id = ? AND user_id = ?",
			*parentID, userID,
		); err != nil {
			if errors.Is(err, ErrNotFound) {
				return Folder{}, errors.New("parent folder not found")
			}
			return Folder{}, err
		}
	}
	res, err := s.db.Exec(
		"INSERT INTO folders (user_id, parent_id, name) VALUES (?, ?, ?)",
		userID, parentID, name,
	)
	if err != nil {
		return Folder{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Folder{}, err
	}
	return Folder{ID: int(id), UserID: userID, ParentID: parentID, Name: name}, nil
}

// ListFolders returns the user's folders, parents before children, so a
// client can build the tree by walking the flat list in order.
func (s *Store) ListFolders(userID int) ([]Folder, error) {
	rows, err := s.db.Query("SELECT id, user_id, parent_id, name FROM folders WHERE user_id = ? ORDER BY id", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	folders := []Folder{}
	for rows.Next() {
		var f Folder
		var parentID sql.NullInt64
		if err := rows.Scan(&f.ID, &f.UserID, &parentID, &f.Name); err != nil {
			return nil, err
		}
		if parentID.Valid {
			value := int(parentID.Int64)
			f.ParentID = &value
		}
		folders = append(folders, f)
	}
	return folders, rows.Err()
}

// DeleteFolder removes the folder and all of its subfolders. Files inside the
// deleted folders move back to the user's root instead of being deleted.
// It returns ErrNotFound when the folder does not belong to the user.
func (s *Store) DeleteFolder(userID, id int) error {
	// The folder must exist and belong to the user before any subtree work;
	// otherwise deleting an unknown or foreign id would silently succeed.
	if _, err := s.folderFromQuery(
		"SELECT id, user_id, parent_id, name FROM folders WHERE id = ? AND user_id = ?",
		id, userID,
	); err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		return err
	}

	ids, err := s.collectFolderIDs(userID, id)
	if err != nil {
		return err
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, fid := range ids {
		args[i] = fid
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec("UPDATE files SET folder_id = NULL WHERE folder_id IN ("+placeholders+")", args...); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM folders WHERE id IN ("+placeholders+")", args...); err != nil {
		return err
	}
	return tx.Commit()
}

// collectFolderIDs gathers the folder's own id plus every descendant id,
// walking parent_id links so nested subfolders are all covered.
func (s *Store) collectFolderIDs(userID, rootID int) ([]int, error) {
	var ids []int
	queue := []int{rootID}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		ids = append(ids, current)

		rows, err := s.db.Query(
			"SELECT id FROM folders WHERE user_id = ? AND parent_id = ?",
			userID, current,
		)
		if err != nil {
			return nil, err
		}
		var children []int
		for rows.Next() {
			var child int
			if err := rows.Scan(&child); err != nil {
				rows.Close()
				return nil, err
			}
			children = append(children, child)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		queue = append(queue, children...)
	}
	return ids, nil
}

// MoveFile moves a file into a folder (nil folderID = the user's root). The
// target folder must belong to the user. Returns ErrNotFound when the file
// does not belong to the user or does not exist.
func (s *Store) MoveFile(userID, fileID int, folderID *int) (File, error) {
	if folderID != nil {
		if _, err := s.folderFromQuery(
			"SELECT id, user_id, parent_id, name FROM folders WHERE id = ? AND user_id = ?",
			*folderID, userID,
		); err != nil {
			if errors.Is(err, ErrNotFound) {
				return File{}, errors.New("folder not found")
			}
			return File{}, err
		}
	}
	res, err := s.db.Exec(
		"UPDATE files SET folder_id = ? WHERE id = ? AND user_id = ?",
		folderID, fileID, userID,
	)
	if err != nil {
		return File{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return File{}, err
	}
	if n == 0 {
		return File{}, ErrNotFound
	}
	return s.Get(userID, fileID)
}

func (s *Store) folderFromQuery(query string, args ...any) (Folder, error) {
	var f Folder
	var parentID sql.NullInt64
	err := s.db.QueryRow(query, args...).Scan(&f.ID, &f.UserID, &parentID, &f.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return Folder{}, ErrNotFound
	}
	if err != nil {
		return Folder{}, err
	}
	if parentID.Valid {
		value := int(parentID.Int64)
		f.ParentID = &value
	}
	return f, nil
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

// hashOnDisk computes the SHA-256 digest of the file's bytes on disk, reading
// from whichever drive holds a copy.
func (s *Store) hashOnDisk(userID, id int) (string, error) {
	f, err := s.Get(userID, id)
	if err != nil {
		return "", err
	}
	handle, err := s.openBytes(userID, id, f.DriveID)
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
	if errors.Is(err, ErrNotFound) {
		return File{}, false, ErrNotFound
	}
	if err != nil {
		return File{}, false, err
	}
	return f, f.SHA256 != "" && hash == f.SHA256, nil
}

// resetInterruptedThumbnails returns thumbnails that were mid-generation when
// the server stopped back to pending so the worker regenerates them on boot.
func (s *Store) resetInterruptedThumbnails() error {
	_, err := s.db.Exec("UPDATE files SET thumbnail_status = ? WHERE thumbnail_status = ?", ThumbPending, ThumbProcessing)
	return err
}

// claimNextThumbnail atomically claims the oldest file still waiting for a
// thumbnail and returns its user and file ids, or (0, 0, nil) when nothing is
// queued.
func (s *Store) claimNextThumbnail() (userID, fileID int, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	var id int
	err = tx.QueryRow("SELECT id FROM files WHERE thumbnail_status = ? ORDER BY id LIMIT 1", ThumbPending).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, tx.Commit()
	}
	if err != nil {
		return 0, 0, err
	}

	res, err := tx.Exec(
		"UPDATE files SET thumbnail_status = ? WHERE id = ? AND thumbnail_status = ?",
		ThumbProcessing, id, ThumbPending,
	)
	if err != nil {
		return 0, 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, 0, err
	}
	if n == 0 {
		return 0, 0, tx.Commit()
	}

	var userID2 int
	if err := tx.QueryRow("SELECT user_id FROM files WHERE id = ?", id).Scan(&userID2); err != nil {
		return 0, 0, err
	}
	return userID2, id, tx.Commit()
}

// markThumbnailReady records a successful cached thumbnail.
func (s *Store) markThumbnailReady(userID, id int) error {
	_, err := s.db.Exec("UPDATE files SET thumbnail_status = ? WHERE id = ? AND user_id = ?", ThumbReady, id, userID)
	return err
}

// markThumbnailFailed records that a thumbnail could not be generated (e.g.
// an undecodable image format) so the worker does not retry it forever.
func (s *Store) markThumbnailFailed(userID, id int) error {
	_, err := s.db.Exec("UPDATE files SET thumbnail_status = ? WHERE id = ? AND user_id = ?", ThumbFailed, id, userID)
	return err
}

// ThumbnailPath returns the on-disk path of the cached thumbnail for a file.
// The path is derived from the file id, never user-supplied input.
func (s *Store) ThumbnailPath(userID, id int) string {
	return s.thumbPath(userID, id)
}

// ThumbnailStatus returns the current thumbnail generation status of a file.
func (s *Store) ThumbnailStatus(userID, id int) (string, error) {
	var status string
	err := s.db.QueryRow("SELECT thumbnail_status FROM files WHERE id = ? AND user_id = ?", id, userID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return status, nil
}

func (s *Store) usedBytes(userID int) (int64, error) {
	var total int64
	if err := s.db.QueryRow("SELECT COALESCE(SUM(size), 0) FROM files WHERE user_id = ?", userID).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

func (s *Store) fileFromQuery(query string, args ...any) (File, error) {
	f, err := scanFile(s.db.QueryRow(query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return File{}, ErrNotFound
	}
	return f, err
}

// scanFile reads one file row (including the nullable folder_id) from a
// scanner. The SELECT must list folder_id before created_at.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanFile(row rowScanner) (File, error) {
	var f File
	var folderID sql.NullInt64
	var createdAt string
	err := row.Scan(&f.ID, &f.UserID, &f.Name, &f.ContentType, &f.Size, &f.SHA256, &f.DriveID, &folderID, &createdAt)
	if err != nil {
		return File{}, err
	}
	if folderID.Valid {
		value := int(folderID.Int64)
		f.FolderID = &value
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
