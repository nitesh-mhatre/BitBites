package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestServer(t *testing.T) (*Store, *http.ServeMux) {
	t.Helper()
	store := newTestStore(t)
	mux := http.NewServeMux()
	RegisterRoutes(mux, store)
	return store, mux
}

// seedAdminAndUser registers an admin (id 1) and a standard user (id 2).
func seedAdminAndUser(t *testing.T, store *Store) {
	t.Helper()
	if _, err := store.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Register("bob", "password123", &User{ID: 1, Username: "admin", IsAdmin: true}); err != nil {
		t.Fatal(err)
	}
}

func loginToken(t *testing.T, store *Store, username, password string) string {
	t.Helper()
	token, _, err := store.Login(username, password)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func doRequest(mux *http.ServeMux, method, path, token string, body string) *httptest.ResponseRecorder {
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	return rr
}

func TestAdminCanListUsers(t *testing.T) {
	store, mux := newTestServer(t)
	seedAdminAndUser(t, store)
	token := loginToken(t, store, "admin", "password123")

	rr := doRequest(mux, "GET", "/api/admin/users", token, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var payload struct {
		Users []PublicUser `json:"users"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Users) != 2 {
		t.Fatalf("expected 2 users, got %d", len(payload.Users))
	}
	// Response must not leak password hashes.
	if strings.Contains(rr.Body.String(), "password_hash") || strings.Contains(rr.Body.String(), "pbkdf2") {
		t.Fatal("user list leaked password hashes")
	}
}

func TestNonAdminCannotListUsers(t *testing.T) {
	store, mux := newTestServer(t)
	seedAdminAndUser(t, store)
	token := loginToken(t, store, "bob", "password123")

	rr := doRequest(mux, "GET", "/api/admin/users", token, "")
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestAdminCanCreateUserViaAPI(t *testing.T) {
	store, mux := newTestServer(t)
	seedAdminAndUser(t, store)
	token := loginToken(t, store, "admin", "password123")

	rr := doRequest(mux, "POST", "/api/auth/register", token, `{"username":"carol","password":"password123"}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rr.Code, rr.Body.String())
	}

	// The new user can log in.
	if _, _, err := store.Login("carol", "password123"); err != nil {
		t.Fatalf("created user should be able to log in: %v", err)
	}
}

func TestNonAdminCannotCreateUserViaAPI(t *testing.T) {
	store, mux := newTestServer(t)
	seedAdminAndUser(t, store)
	token := loginToken(t, store, "bob", "password123")

	rr := doRequest(mux, "POST", "/api/auth/register", token, `{"username":"carol","password":"password123"}`)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestAdminCanDeleteUser(t *testing.T) {
	store, mux := newTestServer(t)
	seedAdminAndUser(t, store)
	token := loginToken(t, store, "admin", "password123")

	rr := doRequest(mux, "DELETE", "/api/admin/users/2", token, "")
	if rr.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", rr.Code, rr.Body.String())
	}

	if _, _, err := store.Login("bob", "password123"); err != ErrInvalidCredentials {
		t.Fatalf("deleted user should not be able to log in, got %v", err)
	}
	// Deleting again is an idempotent no-op.
	rr = doRequest(mux, "DELETE", "/api/admin/users/2", token, "")
	if rr.Code != http.StatusNoContent {
		t.Fatalf("expected 204 on repeat delete, got %d", rr.Code)
	}
}

func TestNonAdminCannotDeleteUser(t *testing.T) {
	store, mux := newTestServer(t)
	seedAdminAndUser(t, store)
	token := loginToken(t, store, "bob", "password123")

	rr := doRequest(mux, "DELETE", "/api/admin/users/2", token, "")
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestCannotDeleteLastAdminOrSelf(t *testing.T) {
	store, mux := newTestServer(t)
	if _, err := store.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token := loginToken(t, store, "admin", "password123")

	// Admin 1 is the only admin, so deleting them is rejected.
	rr := doRequest(mux, "DELETE", "/api/admin/users/1", token, "")
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for last-admin/self delete, got %d: %s", rr.Code, rr.Body.String())
	}

	// With a second admin, deleting yourself is still rejected.
	if _, err := store.Register("carol", "password123", &User{ID: 1, Username: "admin", IsAdmin: true}); err != nil {
		t.Fatal(err)
	}
	rr = doRequest(mux, "DELETE", "/api/admin/users/1", token, "")
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for self delete, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestDeleteInvalidUserID(t *testing.T) {
	store, mux := newTestServer(t)
	seedAdminAndUser(t, store)
	token := loginToken(t, store, "admin", "password123")

	rr := doRequest(mux, "DELETE", "/api/admin/users/not-a-number", token, "")
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestAdminRoutesRequireAuth(t *testing.T) {
	store, mux := newTestServer(t)
	seedAdminAndUser(t, store)

	rr := doRequest(mux, "GET", "/api/admin/users", "", "")
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rr.Code)
	}
}

func TestAdminCanEditUser(t *testing.T) {
	store, mux := newTestServer(t)
	seedAdminAndUser(t, store)
	token := loginToken(t, store, "admin", "password123")

	rr := doRequest(mux, "PATCH", "/api/admin/users/2", token,
		`{"username":"robert","password":"newpassword123","storageQuotaMB":1024}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var payload struct {
		User PublicUser `json:"user"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.User.Username != "robert" || payload.User.StorageQuotaMB != 1024 {
		t.Fatalf("unexpected update result: %+v", payload.User)
	}

	// Old credentials rejected, new ones accepted.
	if _, _, err := store.Login("robert", "password123"); err != ErrInvalidCredentials {
		t.Fatalf("old password should be rejected, got %v", err)
	}
	if _, _, err := store.Login("robert", "newpassword123"); err != nil {
		t.Fatalf("new password should work: %v", err)
	}
}

func TestNonAdminCannotEditUser(t *testing.T) {
	store, mux := newTestServer(t)
	seedAdminAndUser(t, store)
	token := loginToken(t, store, "bob", "password123")

	rr := doRequest(mux, "PATCH", "/api/admin/users/1", token, `{"username":"hacked"}`)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestCannotDemoteLastAdminOrSelf(t *testing.T) {
	store, mux := newTestServer(t)
	if _, err := store.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token := loginToken(t, store, "admin", "password123")

	// Demoting the only admin fails.
	rr := doRequest(mux, "PATCH", "/api/admin/users/1", token, `{"isAdmin":false}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for last-admin demote, got %d: %s", rr.Code, rr.Body.String())
	}

	// With a second admin, self-demote still fails.
	if _, err := store.Register("carol", "password123", &User{ID: 1, Username: "admin", IsAdmin: true}); err != nil {
		t.Fatal(err)
	}
	rr = doRequest(mux, "PATCH", "/api/admin/users/1", token, `{"isAdmin":false}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for self-demote, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestAdminCanPromoteUser(t *testing.T) {
	store, mux := newTestServer(t)
	seedAdminAndUser(t, store)
	token := loginToken(t, store, "admin", "password123")

	rr := doRequest(mux, "PATCH", "/api/admin/users/2", token, `{"isAdmin":true}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	// Bob can now hit admin endpoints.
	bobToken := loginToken(t, store, "bob", "password123")
	if rr := doRequest(mux, "GET", "/api/admin/users", bobToken, ""); rr.Code != http.StatusOK {
		t.Fatalf("promoted user should access admin endpoints, got %d", rr.Code)
	}
}

func TestResetDataEndpoint(t *testing.T) {
	store, mux := newTestServer(t)
	seedAdminAndUser(t, store)
	token := loginToken(t, store, "admin", "password123")

	rr := doRequest(mux, "POST", "/api/admin/users/2/reset-data", token, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var payload struct {
		Reset        bool   `json:"reset"`
		FilesRemoved int    `json:"filesRemoved"`
		Message      string `json:"message"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if !payload.Reset || payload.FilesRemoved != 0 {
		t.Fatalf("unexpected reset payload: %+v", payload)
	}

	// Non-admin cannot reset data.
	bobToken := loginToken(t, store, "bob", "password123")
	if rr := doRequest(mux, "POST", "/api/admin/users/1/reset-data", bobToken, ""); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin reset, got %d", rr.Code)
	}

	// Unknown user returns 404.
	if rr := doRequest(mux, "POST", "/api/admin/users/99/reset-data", token, ""); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown user, got %d", rr.Code)
	}
}

func TestEditUserNotFound(t *testing.T) {
	store, mux := newTestServer(t)
	seedAdminAndUser(t, store)
	token := loginToken(t, store, "admin", "password123")

	rr := doRequest(mux, "PATCH", "/api/admin/users/99", token, `{"username":"ghost"}`)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rr.Code, rr.Body.String())
	}
}
