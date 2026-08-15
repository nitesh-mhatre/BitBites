package backup

import (
	"encoding/json"
	"fmt"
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

	backupStore := newTestStore(t)

	mux := http.NewServeMux()
	auth.RegisterRoutes(mux, authStore)
	RegisterRoutes(mux, backupStore, authStore, nil)
	return authStore, backupStore, mux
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

func enqueueJob(t *testing.T, mux *http.ServeMux, token, body string) JobWithItems {
	t.Helper()
	rr := doRequest(mux, "POST", "/api/backups", token, body)
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rr.Code, rr.Body.String())
	}
	var created JobWithItems
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	return created
}

func TestEnqueueListDetail(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	created := enqueueJob(t, mux, token, `{"name":"photos","items":[{"name":"a.jpg","size":10},{"name":"b.jpg","size":20}]}`)
	if created.Job.Status != "queued" || len(created.Items) != 2 {
		t.Fatalf("unexpected created job: %+v", created)
	}

	rr := doRequest(mux, "GET", "/api/backups", token, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	var listed struct {
		Jobs []Job `json:"jobs"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Jobs) != 1 || listed.Jobs[0].Name != "photos" || listed.Jobs[0].Counts.Total != 2 {
		t.Fatalf("unexpected list: %+v", listed.Jobs)
	}

	rr = doRequest(mux, "GET", fmt.Sprintf("/api/backups/%d", created.Job.ID), token, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	var detail JobWithItems
	if err := json.Unmarshal(rr.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Job.ID != created.Job.ID || len(detail.Items) != 2 || detail.Items[0].Name != "a.jpg" {
		t.Fatalf("unexpected detail: %+v", detail)
	}
}

func TestEnqueueRequiresItems(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	if rr := doRequest(mux, "POST", "/api/backups", token, `{"name":"empty"}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty items, got %d", rr.Code)
	}
}

func TestBackupRoutesRequireAuth(t *testing.T) {
	_, _, mux := newTestServer(t)
	if rr := doRequest(mux, "GET", "/api/backups", "", ""); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for list, got %d", rr.Code)
	}
	if rr := doRequest(mux, "POST", "/api/backups", "", `{"items":[{"name":"a"}]}`); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for enqueue, got %d", rr.Code)
	}
	if rr := doRequest(mux, "GET", "/api/backups/1", "", ""); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for detail, got %d", rr.Code)
	}
}

func TestUsersCannotSeeEachOthersJobs(t *testing.T) {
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

	created := enqueueJob(t, mux, adminToken, `{"name":"private","items":[{"name":"secret.txt","size":1}]}`)

	rr := doRequest(mux, "GET", "/api/backups", bobToken, "")
	if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "private") {
		t.Fatalf("bob's job list leaked admin's job: %d %s", rr.Code, rr.Body.String())
	}
	rr = doRequest(mux, "GET", fmt.Sprintf("/api/backups/%d", created.Job.ID), bobToken, "")
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-user detail, got %d", rr.Code)
	}
}

func TestEmptyJobListIsArray(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	rr := doRequest(mux, "GET", "/api/backups", token, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), `"jobs":[]`) {
		t.Fatalf("expected empty jobs array, got %s", rr.Body.String())
	}
}
