package auth

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrUsernameTaken      = errors.New("username already exists")
	ErrAdminRequired      = errors.New("admin privileges required")
	ErrSetupComplete      = errors.New("admin user already exists")
	ErrUnauthenticated    = errors.New("authentication required")
	ErrLastAdmin          = errors.New("cannot delete the last admin user")
	ErrUserNotFound       = errors.New("user not found")
	ErrSelfDemote         = errors.New("cannot change your own admin role")
	ErrAccountLocked      = errors.New("account temporarily locked")
)

// Login rate limiting: after this many consecutive failed attempts the
// account is locked for this long.
const (
	MaxLoginAttempts = 5
	LockDuration     = 15 * time.Minute
)

type User struct {
	ID             int        `json:"id"`
	Username       string     `json:"username"`
	PasswordHash   string     `json:"password_hash"`
	IsAdmin        bool       `json:"is_admin"`
	StorageQuotaMB int        `json:"storage_quota_mb"`
	FailedAttempts int        `json:"failed_attempts"`
	LockedUntil    *time.Time `json:"locked_until"`
	CreatedAt      time.Time  `json:"created_at"`
}

type PublicUser struct {
	ID             int       `json:"id"`
	Username       string    `json:"username"`
	IsAdmin        bool      `json:"isAdmin"`
	StorageQuotaMB int       `json:"storageQuotaMB"`
	CreatedAt      time.Time `json:"createdAt"`
}

// UserUpdate carries optional fields for editing a user; nil means
// "leave unchanged".
type UserUpdate struct {
	Username       *string
	Password       *string
	IsAdmin        *bool
	StorageQuotaMB *int
}

// migrations are applied in order; PRAGMA user_version tracks the current
// schema version so each migration runs exactly once.
var migrations = []string{
	// v1: initial users and sessions tables.
	`CREATE TABLE IF NOT EXISTS users (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		username      TEXT    NOT NULL UNIQUE COLLATE NOCASE,
		password_hash TEXT    NOT NULL,
		is_admin      INTEGER NOT NULL DEFAULT 0,
		created_at    TEXT    NOT NULL
	);
	CREATE TABLE IF NOT EXISTS sessions (
		token      TEXT    PRIMARY KEY,
		user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		created_at TEXT    NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions(user_id);`,
	// v2: per-user storage quota in megabytes (0 = unlimited).
	`ALTER TABLE users ADD COLUMN storage_quota_mb INTEGER NOT NULL DEFAULT 0;`,
	// v3: login rate limiting. failed_attempts counts consecutive bad logins
	// and locked_until (RFC3339, NULL = not locked) is when the account
	// unlocks again after too many failures.
	`ALTER TABLE users ADD COLUMN failed_attempts INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE users ADD COLUMN locked_until TEXT;`,
}

// legacyFileData mirrors the old JSON-backed store format so existing
// auth.json data can be imported into SQLite once.
type legacyFileData struct {
	NextUserID int       `json:"next_user_id"`
	Users      []User    `json:"users"`
	Sessions   []session `json:"sessions"`
}

type session struct {
	Token     string    `json:"token"`
	UserID    int       `json:"user_id"`
	CreatedAt time.Time `json:"created_at"`
}

// Store persists users and sessions in a SQLite database. dataResetter, when
// set, wipes a user's backed-up file data; it is injected by the server so the
// auth package does not depend on the files package.
type Store struct {
	db           *sql.DB
	dataResetter func(id int) (int, error)
}

// SetDataResetter registers a callback that deletes a user's backed-up file
// data (bytes, thumbnails, metadata) and returns how many files were removed.
// The auth package cannot import the files package directly (files imports
// auth), so the server wires this hook at startup.
func (s *Store) SetDataResetter(fn func(id int) (int, error)) {
	s.dataResetter = fn
}

// NewStore opens (creating if needed) the SQLite database at dbPath, applies
// pending migrations, and imports any legacy auth.json data into a fresh
// database so existing accounts keep working.
func NewStore(dbPath, legacyJSONPath string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	// A single connection serializes access, which avoids SQLITE_BUSY
	// lock errors and is plenty for this app's scale.
	db.SetMaxOpenConns(1)

	store := &Store{db: db}
	if err := store.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	if err := store.importLegacyJSON(legacyJSONPath); err != nil {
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

// importLegacyJSON copies users and sessions from the old JSON store file
// into a fresh SQLite database. It is a no-op when the file is missing or
// the database already contains users.
func (s *Store) importLegacyJSON(path string) error {
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}

	var legacy legacyFileData
	if err := json.Unmarshal(content, &legacy); err != nil {
		return fmt.Errorf("legacy auth data: %w", err)
	}

	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, u := range legacy.Users {
		_, err := tx.Exec(
			"INSERT INTO users (id, username, password_hash, is_admin, created_at) VALUES (?, ?, ?, ?, ?)",
			u.ID, u.Username, u.PasswordHash, boolToInt(u.IsAdmin), formatTime(u.CreatedAt),
		)
		if err != nil {
			return err
		}
	}
	for _, sess := range legacy.Sessions {
		_, err := tx.Exec(
			"INSERT OR IGNORE INTO sessions (token, user_id, created_at) VALUES (?, ?, ?)",
			sess.Token, sess.UserID, formatTime(sess.CreatedAt),
		)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) NeedsAdmin() bool {
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return true
	}
	return count == 0
}

func (s *Store) Register(username, password string, actor *User) (PublicUser, error) {
	username = normalizeUsername(username)
	if err := validateCredentials(username, password); err != nil {
		return PublicUser{}, err
	}

	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return PublicUser{}, err
	}
	isFirstUser := count == 0
	if !isFirstUser {
		if actor == nil {
			return PublicUser{}, ErrSetupComplete
		}
		if !actor.IsAdmin {
			return PublicUser{}, ErrAdminRequired
		}
	}

	// Case-insensitive uniqueness check, matching the old EqualFold behavior.
	var existing string
	err := s.db.QueryRow("SELECT username FROM users WHERE username = ?", username).Scan(&existing)
	if err == nil {
		return PublicUser{}, ErrUsernameTaken
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return PublicUser{}, err
	}

	passwordHash, err := hashPassword(password)
	if err != nil {
		return PublicUser{}, err
	}

	user := User{
		Username:     username,
		PasswordHash: passwordHash,
		IsAdmin:      isFirstUser,
		CreatedAt:    time.Now().UTC(),
	}
	res, err := s.db.Exec(
		"INSERT INTO users (username, password_hash, is_admin, created_at) VALUES (?, ?, ?, ?)",
		user.Username, user.PasswordHash, boolToInt(user.IsAdmin), formatTime(user.CreatedAt),
	)
	if err != nil {
		return PublicUser{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return PublicUser{}, err
	}
	user.ID = int(id)

	return publicUser(user), nil
}

func (s *Store) Login(username, password string) (string, PublicUser, error) {
	username = normalizeUsername(username)

	user, err := s.userByUsername(username)
	if errors.Is(err, sql.ErrNoRows) {
		return "", PublicUser{}, ErrInvalidCredentials
	}
	if err != nil {
		return "", PublicUser{}, err
	}

	now := time.Now().UTC()
	// A locked account is rejected regardless of password until the lock
	// window passes.
	if user.LockedUntil != nil && user.LockedUntil.After(now) {
		return "", PublicUser{}, ErrAccountLocked
	}

	if !verifyPassword(user.PasswordHash, password) {
		// Count the failure; too many lock the account. The attempt that
		// crosses the threshold reports the lock so the client knows why.
		attempts := user.FailedAttempts + 1
		var lockedUntil any
		locked := false
		if attempts >= MaxLoginAttempts {
			until := now.Add(LockDuration)
			lockedUntil = formatTime(until)
			attempts = 0
			locked = true
		}
		if _, err := s.db.Exec(
			"UPDATE users SET failed_attempts = ?, locked_until = ? WHERE id = ?",
			attempts, lockedUntil, user.ID,
		); err != nil {
			return "", PublicUser{}, err
		}
		if locked {
			return "", PublicUser{}, ErrAccountLocked
		}
		return "", PublicUser{}, ErrInvalidCredentials
	}

	// Successful login clears the failure counters.
	if user.FailedAttempts != 0 || user.LockedUntil != nil {
		if _, err := s.db.Exec(
			"UPDATE users SET failed_attempts = 0, locked_until = NULL WHERE id = ?",
			user.ID,
		); err != nil {
			return "", PublicUser{}, err
		}
	}

	token, err := newToken()
	if err != nil {
		return "", PublicUser{}, err
	}
	if _, err := s.db.Exec(
		"INSERT INTO sessions (token, user_id, created_at) VALUES (?, ?, ?)",
		token, user.ID, formatTime(now),
	); err != nil {
		return "", PublicUser{}, err
	}
	return token, publicUser(user), nil
}

func (s *Store) Logout(token string) error {
	_, err := s.db.Exec("DELETE FROM sessions WHERE token = ?", token)
	return err
}

func (s *Store) UserByToken(token string) (*User, error) {
	if token == "" {
		return nil, ErrUnauthenticated
	}

	user, err := s.userFromQuery(
		`SELECT u.id, u.username, u.password_hash, u.is_admin, u.storage_quota_mb, u.created_at, u.failed_attempts, u.locked_until
		 FROM users u JOIN sessions se ON se.user_id = u.id
		 WHERE se.token = ?`,
		token,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// ListUsers returns every user ordered by id, without password hashes.
func (s *Store) ListUsers() ([]PublicUser, error) {
	rows, err := s.db.Query("SELECT id, username, is_admin, storage_quota_mb, created_at FROM users ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []PublicUser
	for rows.Next() {
		var user PublicUser
		var isAdmin int
		var createdAt string
		if err := rows.Scan(&user.ID, &user.Username, &isAdmin, &user.StorageQuotaMB, &createdAt); err != nil {
			return nil, err
		}
		parsed, err := time.Parse(time.RFC3339Nano, createdAt)
		if err != nil {
			return nil, err
		}
		user.IsAdmin = isAdmin != 0
		user.CreatedAt = parsed
		users = append(users, user)
	}
	return users, rows.Err()
}

// DeleteUser removes a user and their sessions. Deleting a user that does
// not exist is a no-op, and deleting the last remaining admin is rejected.
func (s *Store) DeleteUser(id int) error {
	var isAdmin int
	err := s.db.QueryRow("SELECT is_admin FROM users WHERE id = ?", id).Scan(&isAdmin)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if isAdmin == 1 {
		var adminCount int
		if err := s.db.QueryRow("SELECT COUNT(*) FROM users WHERE is_admin = 1").Scan(&adminCount); err != nil {
			return err
		}
		if adminCount <= 1 {
			return ErrLastAdmin
		}
	}
	_, err = s.db.Exec("DELETE FROM users WHERE id = ?", id)
	return err
}

// UpdateUser applies the provided field changes to the user with the given
// id. Changing a username enforces case-insensitive uniqueness, setting a
// password re-hashes it, and demoting the last remaining admin is rejected.
func (s *Store) UpdateUser(id int, update UserUpdate) (PublicUser, error) {
	current, err := s.userFromQuery("SELECT id, username, password_hash, is_admin, storage_quota_mb, created_at, failed_attempts, locked_until FROM users WHERE id = ?", id)
	if errors.Is(err, sql.ErrNoRows) {
		return PublicUser{}, ErrUserNotFound
	}
	if err != nil {
		return PublicUser{}, err
	}

	if update.Username != nil {
		newUsername := normalizeUsername(*update.Username)
		if newUsername == "" {
			return PublicUser{}, errors.New("username cannot be empty")
		}
		if len(newUsername) < 3 {
			return PublicUser{}, errors.New("username must be at least 3 characters")
		}
		if !strings.EqualFold(newUsername, current.Username) {
			var existing string
			err := s.db.QueryRow("SELECT username FROM users WHERE username = ? AND id != ?", newUsername, id).Scan(&existing)
			if err == nil {
				return PublicUser{}, ErrUsernameTaken
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return PublicUser{}, err
			}
			current.Username = newUsername
		}
	}

	if update.Password != nil {
		if len(*update.Password) < 8 {
			return PublicUser{}, errors.New("password must be at least 8 characters")
		}
		hash, err := hashPassword(*update.Password)
		if err != nil {
			return PublicUser{}, err
		}
		current.PasswordHash = hash
	}

	if update.IsAdmin != nil {
		if *update.IsAdmin != current.IsAdmin {
			if !*update.IsAdmin && current.IsAdmin {
				// Demoting: never leave the system without an admin.
				var adminCount int
				if err := s.db.QueryRow("SELECT COUNT(*) FROM users WHERE is_admin = 1").Scan(&adminCount); err != nil {
					return PublicUser{}, err
				}
				if adminCount <= 1 {
					return PublicUser{}, ErrLastAdmin
				}
			}
			current.IsAdmin = *update.IsAdmin
		}
	}

	if update.StorageQuotaMB != nil {
		if *update.StorageQuotaMB < 0 {
			return PublicUser{}, errors.New("storage quota cannot be negative")
		}
		current.StorageQuotaMB = *update.StorageQuotaMB
	}

	_, err = s.db.Exec(
		"UPDATE users SET username = ?, password_hash = ?, is_admin = ?, storage_quota_mb = ? WHERE id = ?",
		current.Username, current.PasswordHash, boolToInt(current.IsAdmin), current.StorageQuotaMB, id,
	)
	if err != nil {
		return PublicUser{}, err
	}
	return publicUser(current), nil
}

// ResetUserData wipes a user's backed-up data. When the server has wired a
// data resetter (the files store), it deletes the user's stored files and
// returns how many were removed; otherwise it is a no-op stub.
func (s *Store) ResetUserData(id int) (int, error) {
	var exists int
	err := s.db.QueryRow("SELECT COUNT(*) FROM users WHERE id = ?", id).Scan(&exists)
	if err != nil {
		return 0, err
	}
	if exists == 0 {
		return 0, ErrUserNotFound
	}
	if s.dataResetter != nil {
		return s.dataResetter(id)
	}
	return 0, nil
}

func (s *Store) userByUsername(username string) (User, error) {
	return s.userFromQuery(
		"SELECT id, username, password_hash, is_admin, storage_quota_mb, created_at, failed_attempts, locked_until FROM users WHERE username = ?",
		username,
	)
}

func (s *Store) userFromQuery(query string, args ...any) (User, error) {
	var user User
	var isAdmin int
	var createdAt string
	var lockedUntil sql.NullString
	err := s.db.QueryRow(query, args...).Scan(
		&user.ID, &user.Username, &user.PasswordHash, &isAdmin, &user.StorageQuotaMB, &createdAt,
		&user.FailedAttempts, &lockedUntil,
	)
	if err != nil {
		return User{}, err
	}
	user.IsAdmin = isAdmin != 0
	parsed, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return User{}, fmt.Errorf("parse created_at: %w", err)
	}
	user.CreatedAt = parsed
	if lockedUntil.Valid {
		until, err := time.Parse(time.RFC3339Nano, lockedUntil.String)
		if err != nil {
			return User{}, fmt.Errorf("parse locked_until: %w", err)
		}
		user.LockedUntil = &until
	}
	return user, nil
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func publicUser(user User) PublicUser {
	return PublicUser{
		ID:             user.ID,
		Username:       user.Username,
		IsAdmin:        user.IsAdmin,
		StorageQuotaMB: user.StorageQuotaMB,
		CreatedAt:      user.CreatedAt,
	}
}

func normalizeUsername(username string) string {
	return strings.TrimSpace(username)
}

func validateCredentials(username, password string) error {
	if len(username) < 3 {
		return errors.New("username must be at least 3 characters")
	}
	if len(password) < 8 {
		return errors.New("password must be at least 8 characters")
	}
	return nil
}
