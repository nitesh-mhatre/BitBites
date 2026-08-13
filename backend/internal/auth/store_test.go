package auth

import (
	"path/filepath"
	"testing"
)

func TestFirstRegisteredUserIsAdmin(t *testing.T) {
	store, err := NewFileStore(filepath.Join(t.TempDir(), "auth.json"))
	if err != nil {
		t.Fatal(err)
	}

	user, err := store.Register("admin", "password123", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !user.IsAdmin {
		t.Fatal("first registered user should be admin")
	}
	if store.NeedsAdmin() {
		t.Fatal("store should not need admin after first registration")
	}
}

func TestLoginLogoutTokenLifecycle(t *testing.T) {
	store, err := NewFileStore(filepath.Join(t.TempDir(), "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}

	token, _, err := store.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.UserByToken(token); err != nil {
		t.Fatal(err)
	}
	if err := store.Logout(token); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UserByToken(token); err != ErrUnauthenticated {
		t.Fatalf("expected unauthenticated after logout, got %v", err)
	}
}
