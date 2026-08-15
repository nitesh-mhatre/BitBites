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
	ErrDiskFull      = errors.New("storage is critically full")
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

// Copy statuses tracked per file+drive in file_copies. A copy is only
// 'verified' after its bytes hash-match the digest recorded at upload time;
// 'pending' copies exist but have not been checked yet, and 'verifying' is
// the transient in-progress state claimed by the background worker.
const (
	CopyPending   = "pending"
	CopyVerifying = "verifying"
	CopyVerified  = "verified"
	CopyCorrupt   = "corrupt"
	CopyMissing   = "missing"

	settingLastVerification = "last_verification"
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
// (nil = the user's root). Title/Artist/Album/Genre are the embedded audio
// tags (nil = none found); DurationSeconds is the parsed track length (nil
// when it could not be determined); HasArtwork reports whether embedded cover
// art was extracted and is served by the artwork endpoint. Favorite marks a
// file the user starred for quick access.
type File struct {
	ID              int       `json:"id"`
	UserID          int       `json:"userId"`
	Name            string    `json:"name"`
	ContentType     string    `json:"contentType"`
	Size            int64     `json:"size"`
	SHA256          string    `json:"sha256"`
	DriveID         int       `json:"driveId"`
	FolderID        *int      `json:"folderId"`
	CreatedAt       time.Time `json:"createdAt"`
	Title           *string   `json:"title"`
	Artist          *string   `json:"artist"`
	Album           *string   `json:"album"`
	Genre           *string   `json:"genre"`
	DurationSeconds *int      `json:"durationSeconds"`
	HasArtwork      bool      `json:"hasArtwork"`
	Favorite        bool      `json:"favorite"`
	// Lat/Lon are the GPS coordinates extracted from EXIF, when present.
	Lat *float64 `json:"lat"`
	Lon *float64 `json:"lon"`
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

// Playlist is a user-created ordered collection of uploaded music files.
// TrackCount is the number of files currently in the playlist.
type Playlist struct {
	ID         int       `json:"id"`
	UserID     int       `json:"userId"`
	Name       string    `json:"name"`
	TrackCount int       `json:"trackCount"`
	CreatedAt  time.Time `json:"createdAt"`
}

// PlaylistTrack is a file inside a playlist together with its 1-based
// position. Tracks are stored in insertion order.
type PlaylistTrack struct {
	File
	Position int `json:"position"`
}

// Album is a user-curated collection of photos, listed with their photo
// counts (like playlists for the gallery). CoverFileID is the first photo
// in the album (0 when empty) so lists can show a thumbnail without loading
// every album's photos.
type Album struct {
	ID          int       `json:"id"`
	UserID      int       `json:"userId"`
	Name        string    `json:"name"`
	PhotoCount  int       `json:"photoCount"`
	CoverFileID int       `json:"coverFileId"`
	CreatedAt   time.Time `json:"createdAt"`
}

// AlbumPhoto is a file inside an album together with its 1-based position.
// Photos are stored in insertion order.
type AlbumPhoto struct {
	File
	Position int `json:"position"`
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
	// v6: user playlists for music. playlist_files links files (in insertion
	// order via position) to a playlist; a file may appear in many playlists
	// but only once per playlist (PK on playlist_id + file_id).
	`CREATE TABLE IF NOT EXISTS playlists (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id    INTEGER NOT NULL,
		name       TEXT    NOT NULL,
		created_at TEXT    NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_playlists_user_id ON playlists(user_id);
	CREATE TABLE IF NOT EXISTS playlist_files (
		playlist_id INTEGER NOT NULL,
		file_id     INTEGER NOT NULL,
		position    INTEGER NOT NULL,
		added_at    TEXT    NOT NULL,
		PRIMARY KEY (playlist_id, file_id)
	);
	CREATE INDEX IF NOT EXISTS idx_playlist_files_playlist ON playlist_files(playlist_id);`,
	// v7: embedded audio metadata (title/artist/album + has_artwork flag)
	// extracted from music tags so the player can show real track info and
	// cover art instead of file names. NULL tags mean none were found.
	`ALTER TABLE files ADD COLUMN title TEXT;
	ALTER TABLE files ADD COLUMN artist TEXT;
	ALTER TABLE files ADD COLUMN album TEXT;
	ALTER TABLE files ADD COLUMN has_artwork INTEGER NOT NULL DEFAULT 0;`,
	// v8: genre from the audio tags and the parsed track duration in whole
	// seconds (NULL when the container could not be measured, e.g. M4A).
	`ALTER TABLE files ADD COLUMN genre TEXT;
	ALTER TABLE files ADD COLUMN duration_seconds INTEGER;`,
	// v9: favorites — a user can star any file for quick access.
	`ALTER TABLE files ADD COLUMN favorite INTEGER NOT NULL DEFAULT 0;`,
	// v10: photo albums. album_files links files (in insertion order via
	// position) to an album; a file may appear in many albums but only once
	// per album (PK on album_id + file_id).
	`CREATE TABLE IF NOT EXISTS albums (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id    INTEGER NOT NULL,
		name       TEXT    NOT NULL,
		created_at TEXT    NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_albums_user_id ON albums(user_id);
	CREATE TABLE IF NOT EXISTS album_files (
		album_id  INTEGER NOT NULL,
		file_id   INTEGER NOT NULL,
		position  INTEGER NOT NULL,
		added_at  TEXT    NOT NULL,
		PRIMARY KEY (album_id, file_id)
	);
	CREATE INDEX IF NOT EXISTS idx_album_files_album ON album_files(album_id);`,
	// v11: GPS coordinates from EXIF (for map navigation) and user tags for
	// organizing documents. Lat/Lon are nil for files without coordinates;
	// tags are per-user names linked to files through file_tags.
	`ALTER TABLE files ADD COLUMN lat REAL;
	ALTER TABLE files ADD COLUMN lon REAL;
	CREATE TABLE IF NOT EXISTS tags (
		id      INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id INTEGER NOT NULL,
		name    TEXT    NOT NULL COLLATE NOCASE,
		UNIQUE (user_id, name)
	);
	CREATE TABLE IF NOT EXISTS file_tags (
		file_id INTEGER NOT NULL,
		tag_id  INTEGER NOT NULL,
		PRIMARY KEY (file_id, tag_id)
	);
	CREATE INDEX IF NOT EXISTS idx_file_tags_file ON file_tags(file_id);
	CREATE INDEX IF NOT EXISTS idx_file_tags_tag ON file_tags(tag_id);`,
	// v12: redundancy copy tracking. file_copies records which drive holds a
	// copy of each file and whether that copy has been hash-verified, so the
	// device can report protection status (e.g. 2/2 copies verified) instead
	// of assuming a mirror write succeeded. verification_queue holds file ids
	// waiting for a manual or periodic integrity check; the background worker
	// processes both it and files whose copies are still 'pending'.
	`CREATE TABLE IF NOT EXISTS file_copies (
		file_id     INTEGER NOT NULL,
		drive_id    INTEGER NOT NULL,
		status      TEXT    NOT NULL,
		verified_at TEXT,
		PRIMARY KEY (file_id, drive_id)
	);
	CREATE INDEX IF NOT EXISTS idx_file_copies_file ON file_copies(file_id);
	CREATE TABLE IF NOT EXISTS verification_queue (
		file_id INTEGER PRIMARY KEY
	);`,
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
	if err := store.backfillCopies(); err != nil {
		db.Close()
		return nil, err
	}
	if err := store.resetInterruptedThumbnails(); err != nil {
		db.Close()
		return nil, err
	}
	if err := store.backfillAudioMetadata(); err != nil {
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

// Storage threshold settings. WarnPercent is where the UI starts warning;
// CriticalPercent is where uploads are blocked to protect the drives.
const (
	DefaultStorageWarnPercent     = 80
	DefaultStorageCriticalPercent = 95
	settingStorageWarn            = "storage_warn_percent"
	settingStorageCritical        = "storage_critical_percent"
)

// StorageWarnPercent returns the configured warning threshold (percent used).
func (s *Store) StorageWarnPercent() int {
	value, err := s.getSettingInt(settingStorageWarn, DefaultStorageWarnPercent)
	if err != nil {
		return DefaultStorageWarnPercent
	}
	return value
}

// StorageCriticalPercent returns the configured critical threshold (percent
// used) at which uploads are blocked.
func (s *Store) StorageCriticalPercent() int {
	value, err := s.getSettingInt(settingStorageCritical, DefaultStorageCriticalPercent)
	if err != nil {
		return DefaultStorageCriticalPercent
	}
	return value
}

func (s *Store) getSettingInt(key string, fallback int) (int, error) {
	var value int
	err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return fallback, nil
	}
	if err != nil {
		return 0, err
	}
	return value, nil
}

// SetStorageThresholds persists the warn/critical percentages. Both must be
// between 1 and 99 and warn must be below critical.
func (s *Store) SetStorageThresholds(warn, critical int) error {
	if warn < 1 || warn > 99 || critical < 1 || critical > 99 || warn >= critical {
		return errors.New("thresholds must satisfy 1 <= warn < critical <= 99")
	}
	if _, err := s.db.Exec(
		"INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		settingStorageWarn, warn,
	); err != nil {
		return err
	}
	_, err := s.db.Exec(
		"INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		settingStorageCritical, critical,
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

	// Block uploads when the destination drives are critically full so the
	// device never fills an SD card to the point of corruption.
	critical := s.StorageCriticalPercent()
	for _, drive := range targets {
		total, free := diskUsage(drive.Path)
		if total <= 0 {
			continue
		}
		usedRatio := float64(total-free) / float64(total)
		if usedRatio*100 >= float64(critical) {
			return File{}, ErrDiskFull
		}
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

	// Deduplication: if the user already has a file with these exact bytes,
	// reuse its storage instead of writing a second copy. The new row links
	// to the same bytes via a hard link, so deleting one file never harms
	// the other. The lookup must match the *same user* so users cannot
	// infer or overwrite each other's data through hashes.
	var existingID int
	var existingDrive int
	err = s.db.QueryRow(
		"SELECT id, drive_id FROM files WHERE user_id = ? AND sha256 = ? AND size = ? LIMIT 1",
		userID, sum, written,
	).Scan(&existingID, &existingDrive)
	dedupeTarget := err == nil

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

	// Place the canonical copy, then mirror to the remaining targets. When
	// deduplicating, hard-link each copy to the existing file's bytes on the
	// same drive so no extra storage is used; fall back to a full copy if the
	// existing bytes are unreachable (e.g. a drive went offline).
	canonicalPath := s.diskPath(canonical.ID, userID, int(id))
	if dedupeTarget && existingDrive == canonical.ID {
		if err := os.Link(s.diskPath(canonical.ID, userID, existingID), canonicalPath); err == nil {
			for _, drive := range targets {
				if drive.ID == canonical.ID {
					continue
				}
				if err := os.Link(s.diskPath(drive.ID, userID, existingID), s.diskPath(drive.ID, userID, int(id))); err != nil {
					// The canonical hard link exists; mirror failures keep the
					// file rather than failing the upload.
					continue
				}
			}
		} else {
			// Existing bytes unreachable: store a normal copy.
			if err := placeFile(tmp.Name(), canonicalPath); err != nil {
				_, _ = s.db.Exec("DELETE FROM files WHERE id = ?", id)
				return File{}, err
			}
			for _, drive := range targets {
				if drive.ID == canonical.ID {
					continue
				}
				if err := copyFile(canonicalPath, s.diskPath(drive.ID, userID, int(id))); err != nil {
					continue
				}
			}
		}
	} else {
		if err := placeFile(tmp.Name(), canonicalPath); err != nil {
			_, _ = s.db.Exec("DELETE FROM files WHERE id = ?", id)
			return File{}, err
		}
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
	}

	// Record which drives actually received the bytes as verified copies so
	// protection status reflects reality instead of assuming mirroring
	// succeeded. Copies written here were produced from the hashed source in
	// this same operation; later corruption is caught by verification runs.
	if err := s.recordCopies(userID, int(id), targets); err != nil {
		_, _ = s.db.Exec("DELETE FROM files WHERE id = ?", id)
		return File{}, err
	}

	// Audio files get their embedded tags extracted so the music player can
	// show real titles/artists and cover art. Images get GPS coordinates from
	// EXIF for map navigation. Metadata problems never fail an upload: the
	// file stays, just untagged.
	_ = s.storeMetadata(userID, int(id))
	_ = s.storeGps(userID, int(id))

	created, err := s.Get(userID, int(id))
	if err != nil {
		return File{}, err
	}
	return created, nil
}

// ListByUser returns the user's files, newest first.
func (s *Store) ListByUser(userID int) ([]File, error) {
	rows, err := s.db.Query(
		"SELECT id, user_id, name, content_type, size, sha256, drive_id, folder_id, created_at, title, artist, album, has_artwork, genre, duration_seconds, favorite, lat, lon FROM files WHERE user_id = ? ORDER BY id DESC",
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
		"SELECT id, user_id, name, content_type, size, sha256, drive_id, folder_id, created_at, title, artist, album, has_artwork, genre, duration_seconds, favorite, lat, lon FROM files WHERE id = ? AND user_id = ?",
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
	// Removing the file also drops it from every playlist and album that
	// referenced it.
	if _, err := s.db.Exec("DELETE FROM playlist_files WHERE file_id = ?", id); err != nil {
		return true, err
	}
	if _, err := s.db.Exec("DELETE FROM album_files WHERE file_id = ?", id); err != nil {
		return true, err
	}
	if _, err := s.db.Exec("DELETE FROM file_tags WHERE file_id = ?", id); err != nil {
		return true, err
	}
	if _, err := s.db.Exec("DELETE FROM file_copies WHERE file_id = ?", id); err != nil {
		return true, err
	}
	if _, err := s.db.Exec("DELETE FROM verification_queue WHERE file_id = ?", id); err != nil {
		return true, err
	}
	for _, d := range s.drives {
		if err := os.Remove(s.diskPath(d.ID, userID, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return true, err
		}
	}
	if err := os.Remove(s.thumbPath(userID, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return true, err
	}
	if err := os.Remove(s.artworkPath(userID, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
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
		if err := os.Remove(s.artworkPath(userID, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return len(ids), err
		}
	}

	// Copy tracking is per file, so it goes away with the files; queued
	// verification work for those files is dropped too.
	if _, err := s.db.Exec("DELETE FROM file_copies WHERE file_id IN (SELECT id FROM files WHERE user_id = ?)", userID); err != nil {
		return len(ids), err
	}
	if _, err := s.db.Exec("DELETE FROM verification_queue WHERE file_id IN (SELECT id FROM files WHERE user_id = ?)", userID); err != nil {
		return len(ids), err
	}
	if _, err := s.db.Exec("DELETE FROM files WHERE user_id = ?", userID); err != nil {
		return len(ids), err
	}
	if _, err := s.db.Exec("DELETE FROM folders WHERE user_id = ?", userID); err != nil {
		return len(ids), err
	}
	// Playlists and albums are user data too, so a data reset clears them
	// entirely.
	if _, err := s.db.Exec("DELETE FROM playlists WHERE user_id = ?", userID); err != nil {
		return len(ids), err
	}
	if _, err := s.db.Exec("DELETE FROM albums WHERE user_id = ?", userID); err != nil {
		return len(ids), err
	}
	if _, err := s.db.Exec("DELETE FROM tags WHERE user_id = ?", userID); err != nil {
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

// CreatePlaylist creates a new empty playlist for the user.
func (s *Store) CreatePlaylist(userID int, name string) (Playlist, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Playlist{}, errors.New("playlist name is required")
	}
	res, err := s.db.Exec(
		"INSERT INTO playlists (user_id, name, created_at) VALUES (?, ?, ?)",
		userID, name, formatTime(time.Now().UTC()),
	)
	if err != nil {
		return Playlist{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Playlist{}, err
	}
	return Playlist{ID: int(id), UserID: userID, Name: name, CreatedAt: time.Now().UTC()}, nil
}

// ListPlaylists returns the user's playlists (newest first) with their track
// counts.
func (s *Store) ListPlaylists(userID int) ([]Playlist, error) {
	rows, err := s.db.Query(
		`SELECT p.id, p.user_id, p.name, p.created_at, COUNT(pf.file_id)
		 FROM playlists p LEFT JOIN playlist_files pf ON pf.playlist_id = p.id
		 WHERE p.user_id = ?
		 GROUP BY p.id ORDER BY p.id DESC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	playlists := []Playlist{}
	for rows.Next() {
		var p Playlist
		var createdAt string
		if err := rows.Scan(&p.ID, &p.UserID, &p.Name, &createdAt, &p.TrackCount); err != nil {
			return nil, err
		}
		parsed, err := time.Parse(time.RFC3339Nano, createdAt)
		if err != nil {
			return nil, fmt.Errorf("parse playlist created_at: %w", err)
		}
		p.CreatedAt = parsed
		playlists = append(playlists, p)
	}
	return playlists, rows.Err()
}

// GetPlaylist returns one of the user's playlists. Returns ErrNotFound when
// the playlist does not belong to the user or does not exist.
func (s *Store) GetPlaylist(userID, id int) (Playlist, error) {
	var p Playlist
	var createdAt string
	err := s.db.QueryRow(
		`SELECT p.id, p.user_id, p.name, p.created_at, COUNT(pf.file_id)
		 FROM playlists p LEFT JOIN playlist_files pf ON pf.playlist_id = p.id
		 WHERE p.id = ? AND p.user_id = ?
		 GROUP BY p.id`,
		id, userID,
	).Scan(&p.ID, &p.UserID, &p.Name, &createdAt, &p.TrackCount)
	if errors.Is(err, sql.ErrNoRows) {
		return Playlist{}, ErrNotFound
	}
	if err != nil {
		return Playlist{}, err
	}
	parsed, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return Playlist{}, fmt.Errorf("parse playlist created_at: %w", err)
	}
	p.CreatedAt = parsed
	return p, nil
}

// PlaylistTracks returns the files in a playlist in insertion order. The
// playlist must belong to the user.
func (s *Store) PlaylistTracks(userID, playlistID int) ([]PlaylistTrack, error) {
	if _, err := s.GetPlaylist(userID, playlistID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(
		`SELECT f.id, f.user_id, f.name, f.content_type, f.size, f.sha256, f.drive_id, f.folder_id, f.created_at, f.title, f.artist, f.album, f.has_artwork, f.genre, f.duration_seconds, f.favorite, f.lat, f.lon, pf.position
		 FROM playlist_files pf JOIN files f ON f.id = pf.file_id
		 WHERE pf.playlist_id = ? AND f.user_id = ?
		 ORDER BY pf.position`,
		playlistID, userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tracks := []PlaylistTrack{}
	for rows.Next() {
		track, err := scanPlaylistTrack(rows)
		if err != nil {
			return nil, err
		}
		tracks = append(tracks, track)
	}
	return tracks, rows.Err()
}

// RenamePlaylist updates a playlist's name. Returns ErrNotFound when the
// playlist does not belong to the user or does not exist.
func (s *Store) RenamePlaylist(userID, id int, name string) (Playlist, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Playlist{}, errors.New("playlist name is required")
	}
	res, err := s.db.Exec(
		"UPDATE playlists SET name = ? WHERE id = ? AND user_id = ?",
		name, id, userID,
	)
	if err != nil {
		return Playlist{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Playlist{}, err
	}
	if n == 0 {
		return Playlist{}, ErrNotFound
	}
	return s.GetPlaylist(userID, id)
}

// DeletePlaylist removes the playlist and its file links. Returns ErrNotFound
// when the playlist does not belong to the user or does not exist.
func (s *Store) DeletePlaylist(userID, id int) error {
	if _, err := s.GetPlaylist(userID, id); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM playlist_files WHERE playlist_id = ?", id); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM playlists WHERE id = ? AND user_id = ?", id, userID); err != nil {
		return err
	}
	return tx.Commit()
}

// AddPlaylistFile appends a file to the end of a playlist. The playlist and
// the file must both belong to the user. Adding the same file twice is a
// no-op (a file appears once per playlist).
func (s *Store) AddPlaylistFile(userID, playlistID, fileID int) error {
	if _, err := s.GetPlaylist(userID, playlistID); err != nil {
		return err
	}
	if _, err := s.Get(userID, fileID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return errors.New("file not found")
		}
		return err
	}
	now := formatTime(time.Now().UTC())
	_, err := s.db.Exec(
		`INSERT OR IGNORE INTO playlist_files (playlist_id, file_id, position, added_at)
		 SELECT ?, ?, COALESCE(MAX(position), 0) + 1, ?
		 FROM playlist_files WHERE playlist_id = ?`,
		playlistID, fileID, now, playlistID,
	)
	return err
}

// RemovePlaylistFile removes a file from a playlist and renumbers the rest so
// positions stay contiguous. Returns ErrNotFound when the playlist does not
// belong to the user; removing a track that is not in the playlist is a no-op.
func (s *Store) RemovePlaylistFile(userID, playlistID, fileID int) error {
	if _, err := s.GetPlaylist(userID, playlistID); err != nil {
		return err
	}
	if _, err := s.db.Exec(
		"DELETE FROM playlist_files WHERE playlist_id = ? AND file_id = ?",
		playlistID, fileID,
	); err != nil {
		return err
	}
	return s.renumberPlaylist(userID, playlistID)
}

// ReorderPlaylist sets the exact track order of a playlist. The provided file
// ids must be the same set as the playlist's current tracks (same count, no
// duplicates), which makes the endpoint idempotent and safe for a drag-and-
// drop UI to call after every move.
func (s *Store) ReorderPlaylist(userID, playlistID int, fileIDs []int) error {
	if _, err := s.GetPlaylist(userID, playlistID); err != nil {
		return err
	}
	current, err := s.PlaylistTracks(userID, playlistID)
	if err != nil {
		return err
	}
	if len(current) != len(fileIDs) {
		return errors.New("track list does not match the current playlist")
	}
	seen := make(map[int]bool, len(fileIDs))
	for _, id := range fileIDs {
		if seen[id] {
			return errors.New("track list contains duplicates")
		}
		seen[id] = true
	}
	for _, track := range current {
		if !seen[track.ID] {
			return errors.New("track list does not match the current playlist")
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, id := range fileIDs {
		if _, err := tx.Exec(
			"UPDATE playlist_files SET position = ? WHERE playlist_id = ? AND file_id = ?",
			i+1, playlistID, id,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// renumberPlaylist rewrites positions 1..n in playlist order so removals do
// not leave gaps.
func (s *Store) renumberPlaylist(userID, playlistID int) error {
	tracks, err := s.PlaylistTracks(userID, playlistID)
	if err != nil {
		return err
	}
	for i, track := range tracks {
		if _, err := s.db.Exec(
			"UPDATE playlist_files SET position = ? WHERE playlist_id = ? AND file_id = ?",
			i+1, playlistID, track.ID,
		); err != nil {
			return err
		}
	}
	return nil
}

// CreateAlbum creates a new empty album for the user.
func (s *Store) CreateAlbum(userID int, name string) (Album, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Album{}, errors.New("album name is required")
	}
	res, err := s.db.Exec(
		"INSERT INTO albums (user_id, name, created_at) VALUES (?, ?, ?)",
		userID, name, formatTime(time.Now().UTC()),
	)
	if err != nil {
		return Album{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Album{}, err
	}
	return Album{ID: int(id), UserID: userID, Name: name, CreatedAt: time.Now().UTC()}, nil
}

// ListAlbums returns the user's albums (newest first) with their photo
// counts.
func (s *Store) ListAlbums(userID int) ([]Album, error) {
	rows, err := s.db.Query(
		`SELECT a.id, a.user_id, a.name, a.created_at, COUNT(af.file_id),
		        COALESCE((SELECT af2.file_id FROM album_files af2 WHERE af2.album_id = a.id ORDER BY af2.position LIMIT 1), 0)
		 FROM albums a LEFT JOIN album_files af ON af.album_id = a.id
		 WHERE a.user_id = ?
		 GROUP BY a.id ORDER BY a.id DESC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	albums := []Album{}
	for rows.Next() {
		var a Album
		var createdAt string
		if err := rows.Scan(&a.ID, &a.UserID, &a.Name, &createdAt, &a.PhotoCount, &a.CoverFileID); err != nil {
			return nil, err
		}
		parsed, err := time.Parse(time.RFC3339Nano, createdAt)
		if err != nil {
			return nil, fmt.Errorf("parse album created_at: %w", err)
		}
		a.CreatedAt = parsed
		albums = append(albums, a)
	}
	return albums, rows.Err()
}

// GetAlbum returns one of the user's albums. Returns ErrNotFound when the
// album does not belong to the user or does not exist.
func (s *Store) GetAlbum(userID, id int) (Album, error) {
	var a Album
	var createdAt string
	err := s.db.QueryRow(
		`SELECT a.id, a.user_id, a.name, a.created_at, COUNT(af.file_id),
		        COALESCE((SELECT af2.file_id FROM album_files af2 WHERE af2.album_id = a.id ORDER BY af2.position LIMIT 1), 0)
		 FROM albums a LEFT JOIN album_files af ON af.album_id = a.id
		 WHERE a.id = ? AND a.user_id = ?
		 GROUP BY a.id`,
		id, userID,
	).Scan(&a.ID, &a.UserID, &a.Name, &createdAt, &a.PhotoCount, &a.CoverFileID)
	if errors.Is(err, sql.ErrNoRows) {
		return Album{}, ErrNotFound
	}
	if err != nil {
		return Album{}, err
	}
	parsed, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return Album{}, fmt.Errorf("parse album created_at: %w", err)
	}
	a.CreatedAt = parsed
	return a, nil
}

// AlbumPhotos returns the files in an album in insertion order. The album
// must belong to the user.
func (s *Store) AlbumPhotos(userID, albumID int) ([]AlbumPhoto, error) {
	if _, err := s.GetAlbum(userID, albumID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(
		`SELECT f.id, f.user_id, f.name, f.content_type, f.size, f.sha256, f.drive_id, f.folder_id, f.created_at, f.title, f.artist, f.album, f.has_artwork, f.genre, f.duration_seconds, f.favorite, f.lat, f.lon, af.position
		 FROM album_files af JOIN files f ON f.id = af.file_id
		 WHERE af.album_id = ? AND f.user_id = ?
		 ORDER BY af.position`,
		albumID, userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	photos := []AlbumPhoto{}
	for rows.Next() {
		photo, err := scanAlbumPhoto(rows)
		if err != nil {
			return nil, err
		}
		photos = append(photos, photo)
	}
	return photos, rows.Err()
}

// RenameAlbum updates an album's name. Returns ErrNotFound when the album
// does not belong to the user or does not exist.
func (s *Store) RenameAlbum(userID, id int, name string) (Album, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Album{}, errors.New("album name is required")
	}
	res, err := s.db.Exec(
		"UPDATE albums SET name = ? WHERE id = ? AND user_id = ?",
		name, id, userID,
	)
	if err != nil {
		return Album{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Album{}, err
	}
	if n == 0 {
		return Album{}, ErrNotFound
	}
	return s.GetAlbum(userID, id)
}

// DeleteAlbum removes the album and its file links. Returns ErrNotFound when
// the album does not belong to the user or does not exist.
func (s *Store) DeleteAlbum(userID, id int) error {
	if _, err := s.GetAlbum(userID, id); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM album_files WHERE album_id = ?", id); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM albums WHERE id = ? AND user_id = ?", id, userID); err != nil {
		return err
	}
	return tx.Commit()
}

// AddAlbumFile appends a file to the end of an album. The album and the file
// must both belong to the user. Adding the same file twice is a no-op (a
// file appears once per album).
func (s *Store) AddAlbumFile(userID, albumID, fileID int) error {
	if _, err := s.GetAlbum(userID, albumID); err != nil {
		return err
	}
	if _, err := s.Get(userID, fileID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return errors.New("file not found")
		}
		return err
	}
	now := formatTime(time.Now().UTC())
	_, err := s.db.Exec(
		`INSERT OR IGNORE INTO album_files (album_id, file_id, position, added_at)
		 SELECT ?, ?, COALESCE(MAX(position), 0) + 1, ?
		 FROM album_files WHERE album_id = ?`,
		albumID, fileID, now, albumID,
	)
	return err
}

// RemoveAlbumFile removes a file from an album and renumbers the rest so
// positions stay contiguous. Returns ErrNotFound when the album does not
// belong to the user; removing a photo that is not in the album is a no-op.
func (s *Store) RemoveAlbumFile(userID, albumID, fileID int) error {
	if _, err := s.GetAlbum(userID, albumID); err != nil {
		return err
	}
	if _, err := s.db.Exec(
		"DELETE FROM album_files WHERE album_id = ? AND file_id = ?",
		albumID, fileID,
	); err != nil {
		return err
	}
	return s.renumberAlbum(userID, albumID)
}

// renumberAlbum rewrites positions 1..n in album order so removals do not
// leave gaps.
func (s *Store) renumberAlbum(userID, albumID int) error {
	photos, err := s.AlbumPhotos(userID, albumID)
	if err != nil {
		return err
	}
	for i, photo := range photos {
		if _, err := s.db.Exec(
			"UPDATE album_files SET position = ? WHERE album_id = ? AND file_id = ?",
			i+1, albumID, photo.ID,
		); err != nil {
			return err
		}
	}
	return nil
}

// SetFavorite marks a file as a favorite (or not). Returns ErrNotFound when
// the file does not belong to the user or does not exist.
func (s *Store) SetFavorite(userID, id int, favorite bool) (File, error) {
	res, err := s.db.Exec(
		"UPDATE files SET favorite = ? WHERE id = ? AND user_id = ?",
		boolInt(favorite), id, userID,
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
	return s.Get(userID, id)
}

// RenameFile updates a file's display name. Returns ErrNotFound when the file
// does not belong to the user or does not exist.
func (s *Store) RenameFile(userID, id int, name string) (File, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return File{}, errors.New("file name is required")
	}
	res, err := s.db.Exec(
		"UPDATE files SET name = ? WHERE id = ? AND user_id = ?",
		name, id, userID,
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
	return s.Get(userID, id)
}

// RenameFolder updates a folder's name. Returns ErrNotFound when the folder
// does not belong to the user or does not exist.
func (s *Store) RenameFolder(userID, id int, name string) (Folder, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Folder{}, errors.New("folder name is required")
	}
	res, err := s.db.Exec(
		"UPDATE folders SET name = ? WHERE id = ? AND user_id = ?",
		name, id, userID,
	)
	if err != nil {
		return Folder{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Folder{}, err
	}
	if n == 0 {
		return Folder{}, ErrNotFound
	}
	return s.folderFromQuery(
		"SELECT id, user_id, parent_id, name FROM folders WHERE id = ? AND user_id = ?",
		id, userID,
	)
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

// ListTags returns the user's tags, sorted by usage (most files first).
func (s *Store) ListTags(userID int) ([]string, error) {
	rows, err := s.db.Query(
		`SELECT t.name FROM tags t
		 LEFT JOIN file_tags ft ON ft.tag_id = t.id
		 WHERE t.user_id = ?
		 GROUP BY t.id ORDER BY COUNT(ft.file_id) DESC, t.name COLLATE NOCASE`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tags := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tags = append(tags, name)
	}
	return tags, rows.Err()
}

// FileTags returns the tags attached to one of the user's files. Returns
// ErrNotFound when the file does not belong to the user or does not exist.
func (s *Store) FileTags(userID, fileID int) ([]string, error) {
	if _, err := s.Get(userID, fileID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(
		`SELECT t.name FROM tags t
		 JOIN file_tags ft ON ft.tag_id = t.id
		 WHERE ft.file_id = ? AND t.user_id = ?
		 ORDER BY t.name COLLATE NOCASE`,
		fileID, userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tags := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tags = append(tags, name)
	}
	return tags, rows.Err()
}

// AddFileTag attaches a tag (creating it if needed) to one of the user's
// files. Tag names are trimmed and case-insensitively unique per user.
// Returns ErrNotFound when the file does not belong to the user.
func (s *Store) AddFileTag(userID, fileID int, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("tag name is required")
	}
	if _, err := s.Get(userID, fileID); err != nil {
		return err
	}

	// Upsert the tag (name is case-insensitively unique per user), then link
	// it to the file; linking an already-linked tag is a no-op.
	res, err := s.db.Exec(
		"INSERT OR IGNORE INTO tags (user_id, name) VALUES (?, ?)",
		userID, name,
	)
	if err != nil {
		return err
	}
	var tagID int64
	if affected, _ := res.RowsAffected(); affected == 0 {
		if err := s.db.QueryRow("SELECT id FROM tags WHERE user_id = ? AND name = ?", userID, name).Scan(&tagID); err != nil {
			return err
		}
	} else {
		tagID, err = res.LastInsertId()
		if err != nil {
			return err
		}
	}
	_, err = s.db.Exec(
		"INSERT OR IGNORE INTO file_tags (file_id, tag_id) VALUES (?, ?)",
		fileID, tagID,
	)
	return err
}

// RemoveFileTag detaches a tag from one of the user's files. Unknown tags
// and files are no-ops.
func (s *Store) RemoveFileTag(userID, fileID int, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	_, err := s.db.Exec(
		`DELETE FROM file_tags WHERE file_id = ? AND tag_id IN
		 (SELECT id FROM tags WHERE user_id = ? AND name = ?)`,
		fileID, userID, name,
	)
	return err
}

// TagsForFiles returns, for every file id given, the tags attached to it.
// Files without tags map to an empty list. Unknown ids are omitted.
func (s *Store) TagsForFiles(userID int, fileIDs []int) (map[int][]string, error) {
	result := make(map[int][]string, len(fileIDs))
	if len(fileIDs) == 0 {
		return result, nil
	}

	// Build the placeholders: ?,?,?… (one question mark per file id inside
	// a single IN list; parenthesizing each id individually is invalid SQL).
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(fileIDs)), ",")
	args := make([]any, 0, len(fileIDs))
	for _, id := range fileIDs {
		args = append(args, id)
	}
	rows, err := s.db.Query(
		`SELECT ft.file_id, t.name FROM file_tags ft
		 JOIN tags t ON t.id = ft.tag_id
		 WHERE t.user_id = ? AND ft.file_id IN (`+placeholders+`)`+
			` ORDER BY t.name COLLATE NOCASE`,
		append([]any{userID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var fileID int
		var name string
		if err := rows.Scan(&fileID, &name); err != nil {
			return nil, err
		}
		result[fileID] = append(result[fileID], name)
	}
	return result, rows.Err()
}

// backfillHashes computes and stores the SHA-256 digest for any file record
// that predates the sha256 column (migration v2). Files whose bytes are
// missing are left with an empty hash so they surface as unverifiable rather
// than silently "verified".
// backfillCopies seeds file_copies rows for files that predate copy
// tracking. Each file's canonical drive is recorded as 'pending' — a copy is
// present but its bytes have not been hash-verified against the recorded
// digest — so protection status stays honest until the verification worker
// checks it.
func (s *Store) backfillCopies() error {
	rows, err := s.db.Query(`
		SELECT f.id, f.drive_id FROM files f
		WHERE NOT EXISTS (SELECT 1 FROM file_copies c WHERE c.file_id = f.id)`)
	if err != nil {
		return err
	}
	defer rows.Close()

	var pairs [][2]int
	for rows.Next() {
		var id, driveID int
		if err := rows.Scan(&id, &driveID); err != nil {
			return err
		}
		pairs = append(pairs, [2]int{id, driveID})
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for _, pair := range pairs {
		if _, err := s.db.Exec(
			"INSERT OR IGNORE INTO file_copies (file_id, drive_id, status, verified_at) VALUES (?, ?, ?, NULL)",
			pair[0], pair[1], CopyPending,
		); err != nil {
			return err
		}
	}
	return nil
}

// recordCopies marks every target drive that actually received the file's
// bytes as a verified copy. Mirrors that failed during upload are simply
// absent and show as degraded until a later copy is restored.
func (s *Store) recordCopies(userID, id int, targets []Drive) error {
	now := formatTime(time.Now().UTC())
	for _, drive := range targets {
		if _, err := os.Stat(s.diskPath(drive.ID, userID, id)); err != nil {
			continue
		}
		if _, err := s.db.Exec(
			"INSERT OR REPLACE INTO file_copies (file_id, drive_id, status, verified_at) VALUES (?, ?, ?, ?)",
			id, drive.ID, CopyVerified, now,
		); err != nil {
			return err
		}
	}
	return nil
}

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
// reports whether the canonical copy matches the digest recorded at upload
// time. It also refreshes every tracked copy's status (verified/corrupt/
// missing) as a side effect so protection data stays current whenever a file
// is checked. A file with no recorded digest (legacy record whose backfill
// could not read the bytes) is reported as verified=false so callers never
// mistake a missing hash for a good one.
func (s *Store) Verify(userID, id int) (File, bool, error) {
	f, err := s.Get(userID, id)
	if err != nil {
		return File{}, false, err
	}
	canonical, err := s.verifyFileCopies(userID, f)
	if errors.Is(err, ErrNotFound) {
		return File{}, false, ErrNotFound
	}
	if err != nil {
		return File{}, false, err
	}
	canonicalVerified := false
	for _, copy := range canonical {
		if copy.DriveID == f.DriveID {
			canonicalVerified = copy.Status == CopyVerified
			break
		}
	}
	return f, canonicalVerified, nil
}

// VerifyCopies verifies the file and returns the per-copy status after the
// check, together with whether the canonical copy is intact. Used by the
// hash endpoint so the UI can show each drive's copy health.
func (s *Store) VerifyCopies(userID, id int) (File, []CopyStatus, bool, error) {
	f, err := s.Get(userID, id)
	if err != nil {
		return File{}, nil, false, err
	}
	copies, err := s.verifyFileCopies(userID, f)
	if err != nil {
		return File{}, nil, false, err
	}
	canonicalVerified := false
	for _, copy := range copies {
		if copy.DriveID == f.DriveID {
			canonicalVerified = copy.Status == CopyVerified
			break
		}
	}
	return f, copies, canonicalVerified, nil
}

// verifyFileCopies hashes the bytes on every tracked drive for the file and
// updates each copy's status in file_copies. It returns the resulting copy
// statuses ordered by drive id. A copy whose bytes cannot be read is marked
// missing; readable bytes that do not match the recorded digest are marked
// corrupt.
func (s *Store) verifyFileCopies(userID int, f File) ([]CopyStatus, error) {
	rows, err := s.db.Query("SELECT drive_id FROM file_copies WHERE file_id = ? ORDER BY drive_id", f.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var driveIDs []int
	for rows.Next() {
		var driveID int
		if err := rows.Scan(&driveID); err != nil {
			return nil, err
		}
		driveIDs = append(driveIDs, driveID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	nowStr := formatTime(now)
	copies := make([]CopyStatus, 0, len(driveIDs))
	for _, driveID := range driveIDs {
		status := CopyMissing
		// Open the bytes on this specific drive only: openBytes would fall
		// back to another drive's copy, which would wrongly verify a missing
		// or corrupt copy on this drive.
		handle, err := os.Open(s.diskPath(driveID, userID, f.ID))
		if err == nil {
			hasher := sha256.New()
			if _, copyErr := io.Copy(hasher, handle); copyErr == nil {
				hash := hex.EncodeToString(hasher.Sum(nil))
				switch {
				case f.SHA256 == "":
					// No recorded digest to compare against: integrity cannot be
					// established, so the copy is not verified.
					status = CopyCorrupt
				case hash == f.SHA256:
					status = CopyVerified
				default:
					status = CopyCorrupt
				}
			}
			handle.Close()
		}

		var verifiedAt any
		var verifiedAtPtr *time.Time
		if status == CopyVerified {
			verifiedAt = nowStr
			verifiedAtPtr = &now
		}
		if _, err := s.db.Exec(
			"UPDATE file_copies SET status = ?, verified_at = ? WHERE file_id = ? AND drive_id = ?",
			status, verifiedAt, f.ID, driveID,
		); err != nil {
			return nil, err
		}
		copies = append(copies, CopyStatus{DriveID: driveID, Status: status, VerifiedAt: verifiedAtPtr})
	}
	return copies, nil
}

// RequeueVerification enqueues every tracked file for a fresh integrity check
// by the background worker. Existing statuses are left untouched until the
// worker re-verifies each file, so protection never drops to zero while a
// manual or periodic verification run is in progress.
func (s *Store) RequeueVerification() error {
	_, err := s.db.Exec(
		"INSERT OR IGNORE INTO verification_queue (file_id) SELECT DISTINCT file_id FROM file_copies",
	)
	return err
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
	var hasArtwork, favorite int
	var lat, lon sql.NullFloat64
	err := row.Scan(
		&f.ID, &f.UserID, &f.Name, &f.ContentType, &f.Size, &f.SHA256, &f.DriveID,
		&folderID, &createdAt, &f.Title, &f.Artist, &f.Album, &hasArtwork,
		&f.Genre, &f.DurationSeconds, &favorite, &lat, &lon,
	)
	if err != nil {
		return File{}, err
	}
	if folderID.Valid {
		value := int(folderID.Int64)
		f.FolderID = &value
	}
	if lat.Valid {
		f.Lat = &lat.Float64
	}
	if lon.Valid {
		f.Lon = &lon.Float64
	}
	f.HasArtwork = hasArtwork != 0
	f.Favorite = favorite != 0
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

// boolInt converts a boolean to the 0/1 integer SQLite stores.
func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

// scanPlaylistTrack reads one playlist track row: the file columns (with the
// nullable folder_id) followed by the track's position.
type playlistRowScanner interface {
	Scan(dest ...any) error
}

func scanPlaylistTrack(row playlistRowScanner) (PlaylistTrack, error) {
	var track PlaylistTrack
	var folderID sql.NullInt64
	var createdAt string
	var hasArtwork, favorite int
	var lat, lon sql.NullFloat64
	err := row.Scan(
		&track.ID, &track.UserID, &track.Name, &track.ContentType, &track.Size, &track.SHA256,
		&track.DriveID, &folderID, &createdAt, &track.Title, &track.Artist, &track.Album,
		&hasArtwork, &track.Genre, &track.DurationSeconds, &favorite, &lat, &lon, &track.Position,
	)
	if err != nil {
		return PlaylistTrack{}, err
	}
	if folderID.Valid {
		value := int(folderID.Int64)
		track.FolderID = &value
	}
	if lat.Valid {
		track.Lat = &lat.Float64
	}
	if lon.Valid {
		track.Lon = &lon.Float64
	}
	track.HasArtwork = hasArtwork != 0
	track.Favorite = favorite != 0
	parsed, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return PlaylistTrack{}, fmt.Errorf("parse created_at: %w", err)
	}
	track.CreatedAt = parsed
	return track, nil
}

// scanAlbumPhoto reads one album photo row: the file columns (with the
// nullable folder_id) followed by the photo's position.
type albumRowScanner interface {
	Scan(dest ...any) error
}

func scanAlbumPhoto(row albumRowScanner) (AlbumPhoto, error) {
	var photo AlbumPhoto
	var folderID sql.NullInt64
	var createdAt string
	var hasArtwork, favorite int
	var lat, lon sql.NullFloat64
	err := row.Scan(
		&photo.ID, &photo.UserID, &photo.Name, &photo.ContentType, &photo.Size, &photo.SHA256,
		&photo.DriveID, &folderID, &createdAt, &photo.Title, &photo.Artist, &photo.Album,
		&hasArtwork, &photo.Genre, &photo.DurationSeconds, &favorite, &lat, &lon, &photo.Position,
	)
	if err != nil {
		return AlbumPhoto{}, err
	}
	if folderID.Valid {
		value := int(folderID.Int64)
		photo.FolderID = &value
	}
	if lat.Valid {
		photo.Lat = &lat.Float64
	}
	if lon.Valid {
		photo.Lon = &lon.Float64
	}
	photo.HasArtwork = hasArtwork != 0
	photo.Favorite = favorite != 0
	parsed, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return AlbumPhoto{}, fmt.Errorf("parse created_at: %w", err)
	}
	photo.CreatedAt = parsed
	return photo, nil
}
