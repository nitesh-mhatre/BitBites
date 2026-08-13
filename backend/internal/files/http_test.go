package files

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"bitbites/backend/internal/auth"
)

func newTestServer(t *testing.T) (*auth.Store, *Store, *http.ServeMux) {
	t.Helper()
	authStore, err := auth.NewStore(filepath.Join(t.TempDir(), "auth.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { authStore.Close() })

	fileStore := newTestStore(t)

	mux := http.NewServeMux()
	auth.RegisterRoutes(mux, authStore)
	RegisterRoutes(mux, fileStore, authStore)
	return authStore, fileStore, mux
}

func doRequest(mux *http.ServeMux, method, path, token string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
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

func uploadFile(t *testing.T, mux *http.ServeMux, token, name, content string) File {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	fw, err := w.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	w.Close()

	req := httptest.NewRequest("POST", "/api/files", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rr.Code, rr.Body.String())
	}
	var created struct {
		File File `json:"file"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	return created.File
}

func TestUploadListContentDelete(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	created := uploadFile(t, mux, token, "pic.jpg", "fake-jpeg")

	rr := doRequest(mux, "GET", "/api/files", token, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	var listed struct {
		Files []File `json:"files"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Files) != 1 || listed.Files[0].Name != "pic.jpg" {
		t.Fatalf("unexpected list: %+v", listed.Files)
	}

	rr = doRequest(mux, "GET", fmt.Sprintf("/api/files/%d/content", created.ID), token, "")
	if rr.Code != http.StatusOK || rr.Body.String() != "fake-jpeg" {
		t.Fatalf("unexpected content response: %d %q", rr.Code, rr.Body.String())
	}

	rr = doRequest(mux, "DELETE", fmt.Sprintf("/api/files/%d", created.ID), token, "")
	if rr.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", rr.Code)
	}
	rr = doRequest(mux, "GET", fmt.Sprintf("/api/files/%d/content", created.ID), token, "")
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", rr.Code)
	}
}

func TestEmptyFileListReturnsEmptyArray(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	rr := doRequest(mux, "GET", "/api/files", token, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	// An empty list must serialize as [], never null, so clients can call .reduce.
	if !strings.Contains(rr.Body.String(), "\"files\":[]") {
		t.Fatalf("expected empty files array in body, got %s", rr.Body.String())
	}
}

func TestFileRoutesRequireAuth(t *testing.T) {
	_, _, mux := newTestServer(t)
	if rr := doRequest(mux, "GET", "/api/files", "", ""); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for list, got %d", rr.Code)
	}
	if rr := doRequest(mux, "POST", "/api/files", "", ""); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for upload, got %d", rr.Code)
	}
}

func TestUsersCannotAccessEachOthersFiles(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := authStore.Register("bob", "password123", &auth.User{ID: 1, Username: "admin", IsAdmin: true}); err != nil {
		t.Fatal(err)
	}
	adminToken, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	bobToken, _, err := authStore.Login("bob", "password123")
	if err != nil {
		t.Fatal(err)
	}

	created := uploadFile(t, mux, adminToken, "private.txt", "secret")

	// Bob cannot see, fetch, or delete admin's file.
	if rr := doRequest(mux, "GET", "/api/files", bobToken, ""); rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "private.txt") {
		t.Fatalf("bob's file list leaked admin's file: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doRequest(mux, "GET", fmt.Sprintf("/api/files/%d/content", created.ID), bobToken, ""); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-user content, got %d", rr.Code)
	}
	if rr := doRequest(mux, "DELETE", fmt.Sprintf("/api/files/%d", created.ID), bobToken, ""); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-user delete, got %d", rr.Code)
	}
}

func TestUploadRejectsMissingFileField(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if err := w.WriteField("note", "no file here"); err != nil {
		t.Fatal(err)
	}
	w.Close()

	req := httptest.NewRequest("POST", "/api/files", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rr.Code, rr.Body.String())
	}
}
