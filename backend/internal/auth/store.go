package auth

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrUsernameTaken      = errors.New("username already exists")
	ErrAdminRequired      = errors.New("admin privileges required")
	ErrSetupComplete      = errors.New("admin user already exists")
	ErrUnauthenticated    = errors.New("authentication required")
)

type User struct {
	ID           int       `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"password_hash"`
	IsAdmin      bool      `json:"is_admin"`
	CreatedAt    time.Time `json:"created_at"`
}

type PublicUser struct {
	ID        int       `json:"id"`
	Username  string    `json:"username"`
	IsAdmin   bool      `json:"isAdmin"`
	CreatedAt time.Time `json:"createdAt"`
}

type session struct {
	Token     string    `json:"token"`
	UserID    int       `json:"user_id"`
	CreatedAt time.Time `json:"created_at"`
}

type fileData struct {
	NextUserID int       `json:"next_user_id"`
	Users      []User    `json:"users"`
	Sessions   []session `json:"sessions"`
}

type FileStore struct {
	mu   sync.RWMutex
	path string
	data fileData
}

func NewFileStore(path string) (*FileStore, error) {
	store := &FileStore{path: path, data: fileData{NextUserID: 1}}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}

	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, store.saveLocked()
	}
	if err != nil {
		return nil, err
	}
	if len(content) > 0 {
		if err := json.Unmarshal(content, &store.data); err != nil {
			return nil, err
		}
	}
	if store.data.NextUserID == 0 {
		store.data.NextUserID = len(store.data.Users) + 1
	}
	return store, nil
}

func (s *FileStore) NeedsAdmin() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.data.Users) == 0
}

func (s *FileStore) Register(username, password string, actor *User) (PublicUser, error) {
	username = normalizeUsername(username)
	if err := validateCredentials(username, password); err != nil {
		return PublicUser{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	isFirstUser := len(s.data.Users) == 0
	if !isFirstUser {
		if actor == nil {
			return PublicUser{}, ErrSetupComplete
		}
		if !actor.IsAdmin {
			return PublicUser{}, ErrAdminRequired
		}
	}

	for _, user := range s.data.Users {
		if strings.EqualFold(user.Username, username) {
			return PublicUser{}, ErrUsernameTaken
		}
	}

	passwordHash, err := hashPassword(password)
	if err != nil {
		return PublicUser{}, err
	}

	user := User{
		ID:           s.data.NextUserID,
		Username:     username,
		PasswordHash: passwordHash,
		IsAdmin:      isFirstUser,
		CreatedAt:    time.Now().UTC(),
	}
	s.data.NextUserID++
	s.data.Users = append(s.data.Users, user)

	if err := s.saveLocked(); err != nil {
		return PublicUser{}, err
	}
	return publicUser(user), nil
}

func (s *FileStore) Login(username, password string) (string, PublicUser, error) {
	username = normalizeUsername(username)

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, user := range s.data.Users {
		if strings.EqualFold(user.Username, username) && verifyPassword(user.PasswordHash, password) {
			token, err := newToken()
			if err != nil {
				return "", PublicUser{}, err
			}
			s.data.Sessions = append(s.data.Sessions, session{
				Token:     token,
				UserID:    user.ID,
				CreatedAt: time.Now().UTC(),
			})
			if err := s.saveLocked(); err != nil {
				return "", PublicUser{}, err
			}
			return token, publicUser(user), nil
		}
	}

	return "", PublicUser{}, ErrInvalidCredentials
}

func (s *FileStore) Logout(token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	filtered := s.data.Sessions[:0]
	for _, item := range s.data.Sessions {
		if item.Token != token {
			filtered = append(filtered, item)
		}
	}
	s.data.Sessions = filtered
	return s.saveLocked()
}

func (s *FileStore) UserByToken(token string) (*User, error) {
	if token == "" {
		return nil, ErrUnauthenticated
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	var userID int
	for _, item := range s.data.Sessions {
		if item.Token == token {
			userID = item.UserID
			break
		}
	}
	if userID == 0 {
		return nil, ErrUnauthenticated
	}
	for _, user := range s.data.Users {
		if user.ID == userID {
			copy := user
			return &copy, nil
		}
	}
	return nil, ErrUnauthenticated
}

func (s *FileStore) saveLocked() error {
	tempPath := s.path + ".tmp"
	content, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(tempPath, content, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tempPath, s.path); err != nil {
		if removeErr := os.Remove(s.path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return err
		}
		return os.Rename(tempPath, s.path)
	}
	return nil
}

func publicUser(user User) PublicUser {
	return PublicUser{
		ID:        user.ID,
		Username:  user.Username,
		IsAdmin:   user.IsAdmin,
		CreatedAt: user.CreatedAt,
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
