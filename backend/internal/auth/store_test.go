package auth

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := NewStore(filepath.Join(t.TempDir(), "auth.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func TestFirstRegisteredUserIsAdmin(t *testing.T) {
	store := newTestStore(t)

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
	store := newTestStore(t)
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

func TestRegistrationRequiresAdmin(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}

	// No actor: setup is complete, so registration is refused.
	if _, err := store.Register("bob", "password123", nil); err != ErrSetupComplete {
		t.Fatalf("expected ErrSetupComplete, got %v", err)
	}

	// Non-admin actor is refused.
	nonAdmin := &User{ID: 99, Username: "bob", IsAdmin: false}
	if _, err := store.Register("bob", "password123", nonAdmin); err != ErrAdminRequired {
		t.Fatalf("expected ErrAdminRequired, got %v", err)
	}

	// Admin actor can create another user.
	admin := &User{ID: 1, Username: "admin", IsAdmin: true}
	user, err := store.Register("bob", "password123", admin)
	if err != nil {
		t.Fatal(err)
	}
	if user.IsAdmin {
		t.Fatal("created user should not be admin")
	}
}

func TestUsernameTakenIsCaseInsensitive(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	admin := &User{ID: 1, Username: "admin", IsAdmin: true}
	if _, err := store.Register("ADMIN", "password123", admin); err != ErrUsernameTaken {
		t.Fatalf("expected ErrUsernameTaken, got %v", err)
	}
}

func TestLoginInvalidCredentials(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}

	if _, _, err := store.Login("admin", "wrongpassword"); err != ErrInvalidCredentials {
		t.Fatalf("expected ErrInvalidCredentials for wrong password, got %v", err)
	}
	if _, _, err := store.Login("nobody", "password123"); err != ErrInvalidCredentials {
		t.Fatalf("expected ErrInvalidCredentials for unknown user, got %v", err)
	}
}

func TestLoginLockout(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}

	// MaxLoginAttempts failures lock the account; even the right password is
	// then rejected until the lock expires.
	for i := 0; i < MaxLoginAttempts-1; i++ {
		if _, _, err := store.Login("admin", "wrong"); err != ErrInvalidCredentials {
			t.Fatalf("attempt %d: expected ErrInvalidCredentials, got %v", i, err)
		}
	}
	if _, _, err := store.Login("admin", "wrong"); err != ErrAccountLocked {
		t.Fatalf("expected ErrAccountLocked after %d failures, got %v", MaxLoginAttempts, err)
	}
	if _, _, err := store.Login("admin", "password123"); err != ErrAccountLocked {
		t.Fatalf("expected ErrAccountLocked even with the right password, got %v", err)
	}

	// Expiring the lock (simulated) clears the failure state.
	if _, err := store.db.Exec("UPDATE users SET locked_until = NULL WHERE username = ?", "admin"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Login("admin", "password123"); err != nil {
		t.Fatalf("expected successful login after unlock, got %v", err)
	}

	// A single wrong password after a success still works normally (no
	// leftover lock state).
	if _, _, err := store.Login("admin", "wrong"); err != ErrInvalidCredentials {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}
}

func TestPersistenceAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "auth.db")

	store, err := NewStore(dbPath, "")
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
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := NewStore(dbPath, "")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()

	if reopened.NeedsAdmin() {
		t.Fatal("users should persist after reopen")
	}
	if _, err := reopened.UserByToken(token); err != nil {
		t.Fatalf("session should persist after reopen: %v", err)
	}
	if _, _, err := reopened.Login("admin", "password123"); err != nil {
		t.Fatalf("login should work after reopen: %v", err)
	}
}

func TestLegacyJSONImport(t *testing.T) {
	dir := t.TempDir()

	// Build a legacy auth.json using the current hashing so the test
	// exercises real password verification against imported data.
	hash, err := hashPassword("password123")
	if err != nil {
		t.Fatal(err)
	}
	legacy := legacyFileData{
		NextUserID: 3,
		Users: []User{
			{ID: 1, Username: "nitesh", PasswordHash: hash, IsAdmin: true},
			{ID: 2, Username: "bob", PasswordHash: hash, IsAdmin: false},
		},
		Sessions: []session{
			{Token: "legacy-token-1", UserID: 1},
		},
	}
	content, err := json.MarshalIndent(legacy, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(legacyPath, content, 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := NewStore(filepath.Join(dir, "auth.db"), legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if store.NeedsAdmin() {
		t.Fatal("imported users should satisfy admin setup")
	}
	if _, err := store.UserByToken("legacy-token-1"); err != nil {
		t.Fatalf("imported session should be valid: %v", err)
	}
	if _, _, err := store.Login("nitesh", "password123"); err != nil {
		t.Fatalf("imported user should be able to log in: %v", err)
	}

	// Reopening must not duplicate imported rows.
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewStore(filepath.Join(dir, "auth.db"), legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	var count int
	if err := reopened.db.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("expected 2 users after re-import, got %d", count)
	}
}

func TestEmptyLegacyJSONPathIsNoop(t *testing.T) {
	store := newTestStore(t)
	if !store.NeedsAdmin() {
		t.Fatal("fresh store with no legacy file should still need admin")
	}
}

func TestUpdateUserChangesFields(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Register("bob", "password123", &User{ID: 1, Username: "admin", IsAdmin: true}); err != nil {
		t.Fatal(err)
	}

	quota := 512
	user, err := store.UpdateUser(2, UserUpdate{
		Username:       strPtr("robert"),
		Password:       strPtr("newpassword123"),
		StorageQuotaMB: &quota,
	})
	if err != nil {
		t.Fatal(err)
	}
	if user.Username != "robert" {
		t.Fatalf("expected username robert, got %s", user.Username)
	}
	if user.StorageQuotaMB != 512 {
		t.Fatalf("expected quota 512, got %d", user.StorageQuotaMB)
	}

	// Old password no longer works, new one does.
	if _, _, err := store.Login("robert", "password123"); err != ErrInvalidCredentials {
		t.Fatalf("old password should be rejected, got %v", err)
	}
	if _, _, err := store.Login("robert", "newpassword123"); err != nil {
		t.Fatalf("new password should work: %v", err)
	}
}

func TestUpdateUserUsernameTaken(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Register("bob", "password123", &User{ID: 1, Username: "admin", IsAdmin: true}); err != nil {
		t.Fatal(err)
	}

	// Renaming bob to ADMIN must be rejected case-insensitively.
	if _, err := store.UpdateUser(2, UserUpdate{Username: strPtr("ADMIN")}); err != ErrUsernameTaken {
		t.Fatalf("expected ErrUsernameTaken, got %v", err)
	}
}

func TestUpdateUserNotFound(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.UpdateUser(42, UserUpdate{}); err != ErrUserNotFound {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}
}

func TestDemoteLastAdminFails(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}

	demote := false
	if _, err := store.UpdateUser(1, UserUpdate{IsAdmin: &demote}); err != ErrLastAdmin {
		t.Fatalf("expected ErrLastAdmin, got %v", err)
	}

	// With a second admin, demotion works.
	if _, err := store.Register("carol", "password123", &User{ID: 1, Username: "admin", IsAdmin: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpdateUser(2, UserUpdate{IsAdmin: &demote}); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateUserPromoteAndQuotaValidation(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Register("bob", "password123", &User{ID: 1, Username: "admin", IsAdmin: true}); err != nil {
		t.Fatal(err)
	}

	promote := true
	user, err := store.UpdateUser(2, UserUpdate{IsAdmin: &promote})
	if err != nil {
		t.Fatal(err)
	}
	if !user.IsAdmin {
		t.Fatal("bob should now be admin")
	}

	negative := -1
	if _, err := store.UpdateUser(2, UserUpdate{StorageQuotaMB: &negative}); err == nil {
		t.Fatal("expected error for negative quota")
	}
}

func TestResetUserDataWithoutResetterIsStub(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}

	files, err := store.ResetUserData(1)
	if err != nil {
		t.Fatal(err)
	}
	if files != 0 {
		t.Fatalf("expected 0 files removed, got %d", files)
	}
	if _, err := store.ResetUserData(99); err != ErrUserNotFound {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}
}

func TestResetUserDataCallsInjectedResetter(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}

	var calledID int
	var called bool
	store.SetDataResetter(func(id int) (int, error) {
		called = true
		calledID = id
		return 7, nil
	})

	files, err := store.ResetUserData(1)
	if err != nil {
		t.Fatal(err)
	}
	if !called || calledID != 1 {
		t.Fatalf("expected resetter called with id 1, called=%v id=%d", called, calledID)
	}
	if files != 7 {
		t.Fatalf("expected 7 files removed from resetter, got %d", files)
	}

	// Missing user still fails before reaching the resetter.
	called = false
	if _, err := store.ResetUserData(99); err != ErrUserNotFound {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}
	if called {
		t.Fatal("resetter should not be called for a missing user")
	}
}

func strPtr(s string) *string {
	return &s
}
