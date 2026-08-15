package files

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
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
	return uploadFileWithType(t, mux, token, name, "application/octet-stream", content)
}

// uploadFileWithType is uploadFile with an explicit part Content-Type, needed
// by tests that exercise content-type dependent behavior (audio metadata).
func uploadFileWithType(t *testing.T, mux *http.ServeMux, token, name, contentType, content string) File {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, name))
	h.Set("Content-Type", contentType)
	fw, err := w.CreatePart(h)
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

func TestThumbnailEndpoint(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	// Build a 1000x600 PNG so the thumbnail must actually downscale.
	img := image.NewRGBA(image.Rect(0, 0, 1000, 600))
	for x := 0; x < 1000; x++ {
		for y := 0; y < 600; y++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, img); err != nil {
		t.Fatal(err)
	}

	created := uploadFile(t, mux, token, "photo.png", pngData.String())

	rr := doRequest(mux, "GET", fmt.Sprintf("/api/files/%d/thumbnail", created.ID), token, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("expected image/jpeg, got %q", ct)
	}
	decoded, _, err := image.Decode(bytes.NewReader(rr.Body.Bytes()))
	if err != nil {
		t.Fatalf("thumbnail is not a decodable image: %v", err)
	}
	if got := decoded.Bounds().Dx(); got != 400 {
		t.Fatalf("expected thumbnail width 400, got %d", got)
	}
	if got := decoded.Bounds().Dy(); got != 240 {
		t.Fatalf("expected thumbnail height 240, got %d", got)
	}
}

func TestThumbnailFallsBackForNonImages(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	created := uploadFile(t, mux, token, "note.txt", "just text")

	rr := doRequest(mux, "GET", fmt.Sprintf("/api/files/%d/thumbnail", created.ID), token, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 fallback, got %d", rr.Code)
	}
	if rr.Body.String() != "just text" {
		t.Fatalf("expected original bytes fallback, got %q", rr.Body.String())
	}
}

func TestHashEndpointVerifiesUpload(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	created := uploadFile(t, mux, token, "note.txt", "abc")

	rr := doRequest(mux, "GET", fmt.Sprintf("/api/files/%d/hash", created.ID), token, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var result struct {
		File     File `json:"file"`
		Verified bool `json:"verified"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Verified {
		t.Fatal("expected upload to verify as intact")
	}
	sum := sha256.Sum256([]byte("abc"))
	expected := hex.EncodeToString(sum[:])
	if result.File.SHA256 != expected {
		t.Fatalf("expected sha256 %q, got %q", expected, result.File.SHA256)
	}

	// The hash endpoint requires auth and is user-scoped.
	if rr := doRequest(mux, "GET", fmt.Sprintf("/api/files/%d/hash", created.ID), "", ""); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rr.Code)
	}
	if rr := doRequest(mux, "GET", "/api/files/999/hash", token, ""); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing file, got %d", rr.Code)
	}
}

func TestDrivesEndpoints(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	rr := doRequest(mux, "GET", "/api/drives", token, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var listed struct {
		Mode   string `json:"mode"`
		Drives []struct {
			ID     int    `json:"id"`
			Path   string `json:"path"`
			Online bool   `json:"online"`
		} `json:"drives"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if listed.Mode != DriveModeMirror {
		t.Fatalf("expected mirror mode by default, got %q", listed.Mode)
	}
	if len(listed.Drives) != 1 || !listed.Drives[0].Online {
		t.Fatalf("expected one online primary drive, got %+v", listed.Drives)
	}

	// Admin can switch modes; the change is reflected in the response.
	rr = doRequest(mux, "PUT", "/api/drives/mode", token, `{"mode":"independent"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var updated struct {
		Mode string `json:"mode"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Mode != DriveModeIndependent {
		t.Fatalf("expected independent mode, got %q", updated.Mode)
	}

	// Invalid modes and non-admin callers are rejected.
	if rr := doRequest(mux, "PUT", "/api/drives/mode", token, `{"mode":"bogus"}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid mode, got %d", rr.Code)
	}
	if rr := doRequest(mux, "PUT", "/api/drives/mode", "", `{"mode":"mirror"}`); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rr.Code)
	}
}

func TestFolderLifecycle(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	// Create a root folder, then a subfolder inside it.
	rr := doRequest(mux, "POST", "/api/folders", token, `{"name":"Taxes"}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rr.Code, rr.Body.String())
	}
	var root struct {
		Folder Folder `json:"folder"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &root); err != nil {
		t.Fatal(err)
	}
	if root.Folder.Name != "Taxes" || root.Folder.ParentID != nil {
		t.Fatalf("unexpected root folder: %+v", root.Folder)
	}

	rr = doRequest(mux, "POST", "/api/folders", token, fmt.Sprintf(`{"name":"2026","parentId":%d}`, root.Folder.ID))
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rr.Code, rr.Body.String())
	}
	var sub struct {
		Folder Folder `json:"folder"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &sub); err != nil {
		t.Fatal(err)
	}
	if sub.Folder.ParentID == nil || *sub.Folder.ParentID != root.Folder.ID {
		t.Fatalf("expected subfolder parent %d, got %+v", root.Folder.ID, sub.Folder)
	}

	// List returns both, and empty names / unknown parents are rejected.
	rr = doRequest(mux, "GET", "/api/folders", token, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	var listed struct {
		Folders []Folder `json:"folders"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Folders) != 2 {
		t.Fatalf("expected 2 folders, got %+v", listed.Folders)
	}
	if rr := doRequest(mux, "POST", "/api/folders", token, `{"name":"  "}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for blank name, got %d", rr.Code)
	}
	if rr := doRequest(mux, "POST", "/api/folders", token, `{"name":"x","parentId":9999}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown parent, got %d", rr.Code)
	}

	// Upload a document, move it into the subfolder, then back to root.
	created := uploadFile(t, mux, token, "w2.pdf", "pdf-bytes")
	if created.FolderID != nil {
		t.Fatalf("expected upload to start in root, got folder %v", created.FolderID)
	}

	rr = doRequest(mux, "PATCH", fmt.Sprintf("/api/files/%d", created.ID), token, fmt.Sprintf(`{"folderId":%d}`, sub.Folder.ID))
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var moved struct {
		File File `json:"file"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &moved); err != nil {
		t.Fatal(err)
	}
	if moved.File.FolderID == nil || *moved.File.FolderID != sub.Folder.ID {
		t.Fatalf("expected file in folder %d, got %+v", sub.Folder.ID, moved.File)
	}

	rr = doRequest(mux, "PATCH", fmt.Sprintf("/api/files/%d", created.ID), token, `{"folderId":null}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 moving to root, got %d: %s", rr.Code, rr.Body.String())
	}

	// Deleting the root folder removes both folders; the file survives in root.
	if rr := doRequest(mux, "DELETE", fmt.Sprintf("/api/folders/%d", root.Folder.ID), token, ""); rr.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", rr.Code, rr.Body.String())
	}
	rr = doRequest(mux, "GET", "/api/folders", token, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Folders) != 0 {
		t.Fatalf("expected folders deleted, got %+v", listed.Folders)
	}
	if rr := doRequest(mux, "GET", fmt.Sprintf("/api/files/%d/content", created.ID), token, ""); rr.Code != http.StatusOK || rr.Body.String() != "pdf-bytes" {
		t.Fatalf("file bytes should survive folder delete: %d %q", rr.Code, rr.Body.String())
	}

	// Deleting a folder that does not exist (or belongs to someone else) is 404.
	if rr := doRequest(mux, "DELETE", "/api/folders/9999", token, ""); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rr.Code)
	}
}

func TestFoldersAreUserScoped(t *testing.T) {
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

	rr := doRequest(mux, "POST", "/api/folders", adminToken, `{"name":"Private"}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", rr.Code)
	}
	var root struct {
		Folder Folder `json:"folder"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &root); err != nil {
		t.Fatal(err)
	}

	// Bob does not see admin's folder and cannot use it as a parent or target.
	rr = doRequest(mux, "GET", "/api/folders", bobToken, "")
	if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "Private") {
		t.Fatalf("bob's folder list leaked admin's folder: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doRequest(mux, "POST", "/api/folders", bobToken, fmt.Sprintf(`{"name":"x","parentId":%d}`, root.Folder.ID)); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 creating under admin's folder, got %d", rr.Code)
	}

	bobFile := uploadFile(t, mux, bobToken, "bob.txt", "bob-data")
	if rr := doRequest(mux, "PATCH", fmt.Sprintf("/api/files/%d", bobFile.ID), bobToken, fmt.Sprintf(`{"folderId":%d}`, root.Folder.ID)); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 moving into admin's folder, got %d", rr.Code)
	}
	if rr := doRequest(mux, "DELETE", fmt.Sprintf("/api/folders/%d", root.Folder.ID), bobToken, ""); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 deleting admin's folder, got %d", rr.Code)
	}

	// Every folder route requires auth.
	if rr := doRequest(mux, "GET", "/api/folders", "", ""); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rr.Code)
	}
}

func TestPlaylistRoutes(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	song := uploadFile(t, mux, token, "song.mp3", "audio-bytes")

	// Create, list, rename.
	if rr := doRequest(mux, "POST", "/api/playlists", token, `{"name":""}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for blank name, got %d", rr.Code)
	}
	rr := doRequest(mux, "POST", "/api/playlists", token, `{"name":"Road Trip"}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rr.Code, rr.Body.String())
	}
	var created struct {
		Playlist Playlist `json:"playlist"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	rr = doRequest(mux, "GET", "/api/playlists", token, "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Road Trip") {
		t.Fatalf("expected playlist in list, got %d %s", rr.Code, rr.Body.String())
	}

	rr = doRequest(mux, "PATCH", fmt.Sprintf("/api/playlists/%d", created.Playlist.ID), token, `{"name":"Highway"}`)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Highway") {
		t.Fatalf("expected renamed playlist, got %d %s", rr.Code, rr.Body.String())
	}

	// Add a track, confirm it shows up in the detail, then remove it.
	if rr := doRequest(mux, "POST", fmt.Sprintf("/api/playlists/%d/files", created.Playlist.ID), token, fmt.Sprintf(`{"fileId":%d}`, song.ID)); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 adding track, got %d: %s", rr.Code, rr.Body.String())
	}
	rr = doRequest(mux, "GET", fmt.Sprintf("/api/playlists/%d", created.Playlist.ID), token, "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "song.mp3") {
		t.Fatalf("expected track in detail, got %d %s", rr.Code, rr.Body.String())
	}
	var detail struct {
		Playlist Playlist        `json:"playlist"`
		Tracks   []PlaylistTrack `json:"tracks"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Playlist.TrackCount != 1 || len(detail.Tracks) != 1 || detail.Tracks[0].Position != 1 {
		t.Fatalf("unexpected detail: %+v", detail)
	}

	if rr := doRequest(mux, "DELETE", fmt.Sprintf("/api/playlists/%d/files/%d", created.Playlist.ID, song.ID), token, ""); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 removing track, got %d", rr.Code)
	}
	rr = doRequest(mux, "GET", fmt.Sprintf("/api/playlists/%d", created.Playlist.ID), token, "")
	if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "song.mp3") {
		t.Fatalf("expected track removed, got %d %s", rr.Code, rr.Body.String())
	}

	// Adding a missing file is rejected, and unknown playlists are 404s.
	if rr := doRequest(mux, "POST", fmt.Sprintf("/api/playlists/%d/files", created.Playlist.ID), token, `{"fileId":9999}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 adding missing file, got %d", rr.Code)
	}
	if rr := doRequest(mux, "GET", "/api/playlists/9999", token, ""); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rr.Code)
	}
	if rr := doRequest(mux, "DELETE", "/api/playlists/9999", token, ""); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 deleting unknown playlist, got %d", rr.Code)
	}

	// Delete the playlist.
	if rr := doRequest(mux, "DELETE", fmt.Sprintf("/api/playlists/%d", created.Playlist.ID), token, ""); rr.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", rr.Code)
	}
	if rr := doRequest(mux, "GET", "/api/playlists", token, ""); rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "Highway") {
		t.Fatalf("expected playlist gone, got %d %s", rr.Code, rr.Body.String())
	}
}

func TestPlaylistReorderRoute(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	songs := []int{
		uploadFile(t, mux, token, "a.mp3", "a").ID,
		uploadFile(t, mux, token, "b.mp3", "b").ID,
		uploadFile(t, mux, token, "c.mp3", "c").ID,
	}
	rr := doRequest(mux, "POST", "/api/playlists", token, `{"name":"Mix"}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", rr.Code)
	}
	var created struct {
		Playlist Playlist `json:"playlist"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	for _, id := range songs {
		if rr := doRequest(mux, "POST", fmt.Sprintf("/api/playlists/%d/files", created.Playlist.ID), token, fmt.Sprintf(`{"fileId":%d}`, id)); rr.Code != http.StatusOK {
			t.Fatalf("expected 200 adding track, got %d", rr.Code)
		}
	}

	// Reorder to c, b, a and confirm the detail reflects it.
	reordered := fmt.Sprintf(`{"fileIds":[%d,%d,%d]}`, songs[2], songs[1], songs[0])
	rr = doRequest(mux, "PUT", fmt.Sprintf("/api/playlists/%d/order", created.Playlist.ID), token, reordered)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 reordering, got %d: %s", rr.Code, rr.Body.String())
	}
	var detail struct {
		Tracks []PlaylistTrack `json:"tracks"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Tracks) != 3 || detail.Tracks[0].Name != "c.mp3" || detail.Tracks[2].Name != "a.mp3" {
		t.Fatalf("expected c,b,a order, got %+v", detail.Tracks)
	}

	// Bad payloads are rejected without touching the order.
	if rr := doRequest(mux, "PUT", fmt.Sprintf("/api/playlists/%d/order", created.Playlist.ID), token, `{"fileIds":[1]}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for wrong count, got %d", rr.Code)
	}
	if rr := doRequest(mux, "PUT", fmt.Sprintf("/api/playlists/%d/order", created.Playlist.ID), token, `{"fileIds":[1,1,2]}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for duplicates, got %d", rr.Code)
	}
	rr = doRequest(mux, "GET", fmt.Sprintf("/api/playlists/%d", created.Playlist.ID), token, "")
	if err := json.Unmarshal(rr.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Tracks[0].Name != "c.mp3" {
		t.Fatalf("expected order unchanged after bad reorder, got %+v", detail.Tracks)
	}

	// Reordering a foreign playlist is 404.
	if rr := doRequest(mux, "PUT", "/api/playlists/9999/order", token, reordered); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rr.Code)
	}
}

func TestAlbumRoutes(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	photo := uploadFile(t, mux, token, "a.jpg", "photo-bytes")

	// Create, list, rename.
	if rr := doRequest(mux, "POST", "/api/albums", token, `{"name":""}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for blank name, got %d", rr.Code)
	}
	rr := doRequest(mux, "POST", "/api/albums", token, `{"name":"Holiday"}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rr.Code, rr.Body.String())
	}
	var created struct {
		Album Album `json:"album"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	rr = doRequest(mux, "GET", "/api/albums", token, "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Holiday") {
		t.Fatalf("expected album in list, got %d %s", rr.Code, rr.Body.String())
	}

	rr = doRequest(mux, "PATCH", fmt.Sprintf("/api/albums/%d", created.Album.ID), token, `{"name":"Beach"}`)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Beach") {
		t.Fatalf("expected renamed album, got %d %s", rr.Code, rr.Body.String())
	}

	// Add a photo, confirm it shows up in the detail, then remove it.
	if rr := doRequest(mux, "POST", fmt.Sprintf("/api/albums/%d/photos", created.Album.ID), token, fmt.Sprintf(`{"fileId":%d}`, photo.ID)); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 adding photo, got %d: %s", rr.Code, rr.Body.String())
	}
	rr = doRequest(mux, "GET", fmt.Sprintf("/api/albums/%d", created.Album.ID), token, "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "a.jpg") {
		t.Fatalf("expected photo in detail, got %d %s", rr.Code, rr.Body.String())
	}
	var detail struct {
		Album  Album        `json:"album"`
		Photos []AlbumPhoto `json:"photos"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Album.PhotoCount != 1 || len(detail.Photos) != 1 || detail.Photos[0].Position != 1 {
		t.Fatalf("unexpected detail: %+v", detail)
	}

	if rr := doRequest(mux, "DELETE", fmt.Sprintf("/api/albums/%d/photos/%d", created.Album.ID, photo.ID), token, ""); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 removing photo, got %d", rr.Code)
	}
	rr = doRequest(mux, "GET", fmt.Sprintf("/api/albums/%d", created.Album.ID), token, "")
	if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "a.jpg") {
		t.Fatalf("expected photo removed, got %d %s", rr.Code, rr.Body.String())
	}

	// Adding a missing file is rejected, and unknown albums are 404s.
	if rr := doRequest(mux, "POST", fmt.Sprintf("/api/albums/%d/photos", created.Album.ID), token, `{"fileId":9999}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 adding missing file, got %d", rr.Code)
	}
	if rr := doRequest(mux, "GET", "/api/albums/9999", token, ""); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rr.Code)
	}
	if rr := doRequest(mux, "DELETE", "/api/albums/9999", token, ""); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 deleting unknown album, got %d", rr.Code)
	}

	// Delete the album.
	if rr := doRequest(mux, "DELETE", fmt.Sprintf("/api/albums/%d", created.Album.ID), token, ""); rr.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", rr.Code)
	}
	if rr := doRequest(mux, "GET", "/api/albums", token, ""); rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "Beach") {
		t.Fatalf("expected album gone, got %d %s", rr.Code, rr.Body.String())
	}
}

func TestPlaylistsAreUserScoped(t *testing.T) {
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

	rr := doRequest(mux, "POST", "/api/playlists", adminToken, `{"name":"Private Mix"}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", rr.Code)
	}
	var created struct {
		Playlist Playlist `json:"playlist"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	// Bob sees no playlists and cannot touch admin's.
	rr = doRequest(mux, "GET", "/api/playlists", bobToken, "")
	if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "Private Mix") {
		t.Fatalf("bob's playlist list leaked admin's playlist: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doRequest(mux, "GET", fmt.Sprintf("/api/playlists/%d", created.Playlist.ID), bobToken, ""); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for bob, got %d", rr.Code)
	}

	// Bob cannot add his own file to admin's playlist.
	bobSong := uploadFile(t, mux, bobToken, "bob.mp3", "bob-audio")
	if rr := doRequest(mux, "POST", fmt.Sprintf("/api/playlists/%d/files", created.Playlist.ID), bobToken, fmt.Sprintf(`{"fileId":%d}`, bobSong.ID)); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 adding to admin's playlist, got %d", rr.Code)
	}

	// Playlist routes require auth.
	if rr := doRequest(mux, "GET", "/api/playlists", "", ""); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rr.Code)
	}
}

func TestFileRenameAndFavoriteRoutes(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	f := uploadFile(t, mux, token, "old.txt", "data")

	// Rename via PATCH name field; folder move still works via folderId.
	rr := doRequest(mux, "PATCH", fmt.Sprintf("/api/files/%d", f.ID), token, `{"name":"new.txt"}`)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "new.txt") {
		t.Fatalf("expected renamed file, got %d %s", rr.Code, rr.Body.String())
	}
	if rr := doRequest(mux, "PATCH", fmt.Sprintf("/api/files/%d", f.ID), token, `{"name":" "}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for blank name, got %d", rr.Code)
	}
	if rr := doRequest(mux, "PATCH", fmt.Sprintf("/api/files/%d", f.ID), token, `{}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty patch, got %d", rr.Code)
	}

	// Favorite on, then off.
	rr = doRequest(mux, "PUT", fmt.Sprintf("/api/files/%d/favorite", f.ID), token, `{"favorite":true}`)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"favorite":true`) {
		t.Fatalf("expected favorited file, got %d %s", rr.Code, rr.Body.String())
	}
	if rr := doRequest(mux, "PUT", fmt.Sprintf("/api/files/%d/favorite", f.ID), token, `{"favorite":false}`); rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), `"favorite":true`) {
		t.Fatalf("expected unfavorited file, got %d %s", rr.Code, rr.Body.String())
	}

	// Folder rename.
	rr = doRequest(mux, "POST", "/api/folders", token, `{"name":"Old Folder"}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", rr.Code)
	}
	var folderResp struct {
		Folder Folder `json:"folder"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &folderResp); err != nil {
		t.Fatal(err)
	}
	rr = doRequest(mux, "PATCH", fmt.Sprintf("/api/folders/%d", folderResp.Folder.ID), token, `{"name":"New Folder"}`)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "New Folder") {
		t.Fatalf("expected renamed folder, got %d %s", rr.Code, rr.Body.String())
	}

	// Unknown and foreign ids are 404.
	if rr := doRequest(mux, "PATCH", "/api/files/9999", token, `{"name":"x"}`); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rr.Code)
	}
	if rr := doRequest(mux, "PUT", "/api/files/9999/favorite", token, `{"favorite":true}`); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rr.Code)
	}
	if rr := doRequest(mux, "PATCH", "/api/folders/9999", token, `{"name":"x"}`); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rr.Code)
	}
}

func TestTagRoutes(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}

	doc := uploadFile(t, mux, token, "invoice.pdf", "pdf-bytes")

	// Add, list, and check the file list carries tags.
	if rr := doRequest(mux, "POST", fmt.Sprintf("/api/files/%d/tags", doc.ID), token, `{"name":"invoice"}`); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 adding tag, got %d: %s", rr.Code, rr.Body.String())
	}
	if rr := doRequest(mux, "GET", fmt.Sprintf("/api/files/%d/tags", doc.ID), token, ""); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "invoice") {
		t.Fatalf("expected tag on file, got %d %s", rr.Code, rr.Body.String())
	}
	rr := doRequest(mux, "GET", "/api/files", token, "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), fmt.Sprintf(`"tags":{"%d":["invoice"]}`, doc.ID)) {
		t.Fatalf("expected tags in file list, got %d %s", rr.Code, rr.Body.String())
	}
	if rr := doRequest(mux, "GET", "/api/tags", token, ""); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "invoice") {
		t.Fatalf("expected tag in tag list, got %d %s", rr.Code, rr.Body.String())
	}

	// Blank and foreign-file adds are rejected.
	if rr := doRequest(mux, "POST", fmt.Sprintf("/api/files/%d/tags", doc.ID), token, `{"name":"  "}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for blank tag, got %d", rr.Code)
	}
	if rr := doRequest(mux, "POST", "/api/files/9999/tags", token, `{"name":"x"}`); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rr.Code)
	}

	// Remove the tag.
	if rr := doRequest(mux, "DELETE", fmt.Sprintf("/api/files/%d/tags/invoice", doc.ID), token, ""); rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "invoice") {
		t.Fatalf("expected tag removed, got %d %s", rr.Code, rr.Body.String())
	}

	// Tag routes require auth.
	if rr := doRequest(mux, "GET", "/api/tags", "", ""); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rr.Code)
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

func TestProtectionEndpoint(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	uploadFile(t, mux, token, "a.bin", "bytes")

	rr := doRequest(mux, "GET", "/api/device/protection", token, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp struct {
		Protection ProtectionSummary `json:"protection"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Protection.TotalFiles != 1 || resp.Protection.ProtectedFiles != 1 {
		t.Fatalf("unexpected protection: %+v", resp.Protection)
	}
	if resp.Protection.Status != ProtectionProtected {
		t.Fatalf("expected protected, got %q", resp.Protection.Status)
	}
}

func TestVerifyEndpointRequiresAdmin(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	adminToken, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := authStore.Register("bob", "password123", &auth.User{ID: 1, Username: "admin", IsAdmin: true}); err != nil {
		t.Fatal(err)
	}
	bobToken, _, err := authStore.Login("bob", "password123")
	if err != nil {
		t.Fatal(err)
	}

	// A standard user cannot trigger a device-wide integrity check.
	if rr := doRequest(mux, "POST", "/api/device/verify", bobToken, ""); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for standard user, got %d: %s", rr.Code, rr.Body.String())
	}
	// The admin can, and the summary comes back immediately.
	rr := doRequest(mux, "POST", "/api/device/verify", adminToken, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp struct {
		Protection ProtectionSummary `json:"protection"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Protection.Status == "" {
		t.Fatal("expected protection summary in response")
	}
}

func TestHashEndpointReturnsCopyStatuses(t *testing.T) {
	authStore, _, mux := newTestServer(t)
	if _, err := authStore.Register("admin", "password123", nil); err != nil {
		t.Fatal(err)
	}
	token, _, err := authStore.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	created := uploadFile(t, mux, token, "a.bin", "bytes")

	rr := doRequest(mux, "GET", fmt.Sprintf("/api/files/%d/hash", created.ID), token, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp struct {
		File     File         `json:"file"`
		Verified bool         `json:"verified"`
		Copies   []CopyStatus `json:"copies"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Verified {
		t.Fatal("expected the stored file to verify")
	}
	if len(resp.Copies) != 1 || resp.Copies[0].Status != CopyVerified {
		t.Fatalf("expected one verified copy, got %+v", resp.Copies)
	}
}
