package files

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"bitbites/backend/internal/auth"

	// Register decoders so image.Decode can sniff PNG and GIF uploads.
	_ "image/gif"
	_ "image/png"
)

// maxMultipartMemory is how much of a multipart upload is buffered in memory
// before the parser spills the rest to temporary files.
const maxMultipartMemory = 32 << 20 // 32 MiB

// RegisterRoutes mounts the authenticated file endpoints. All routes require a
// bearer token and are scoped to the requesting user.
func RegisterRoutes(mux *http.ServeMux, store *Store, authStore *auth.Store) {
	mux.HandleFunc("POST /api/files", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		if err := r.ParseMultipartForm(maxMultipartMemory); err != nil {
			auth.WriteError(w, http.StatusBadRequest, "invalid multipart upload")
			return
		}
		defer r.MultipartForm.RemoveAll()

		src, header, err := r.FormFile("file")
		if err != nil {
			auth.WriteError(w, http.StatusBadRequest, "missing 'file' field")
			return
		}
		defer src.Close()

		name := header.Filename
		if name == "" {
			name = "upload"
		}
		contentType := header.Header.Get("Content-Type")
		if contentType == "" {
			contentType = "application/octet-stream"
		}

		f, err := store.Create(user.ID, name, contentType, user.StorageQuotaMB, src)
		if err != nil {
			switch {
			case errors.Is(err, ErrTooLarge):
				auth.WriteError(w, http.StatusRequestEntityTooLarge, "file exceeds the maximum upload size")
			case errors.Is(err, ErrQuotaExceeded):
				auth.WriteError(w, http.StatusInsufficientStorage, "storage quota exceeded")
			case errors.Is(err, ErrDiskFull):
				auth.WriteError(w, http.StatusInsufficientStorage, "storage is critically full; uploads are paused")

			default:
				auth.WriteError(w, http.StatusInternalServerError, "could not store file")
			}
			return
		}
		auth.WriteJSON(w, http.StatusCreated, map[string]any{"file": f})
	})

	mux.HandleFunc("GET /api/files", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		files, err := store.ListByUser(user.ID)
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not list files")
			return
		}
		// Attach every file's tags in one query so the UI can show and filter
		// them without a request per file.
		ids := make([]int, 0, len(files))
		for _, f := range files {
			ids = append(ids, f.ID)
		}
		tags, err := store.TagsForFiles(user.ID, ids)
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not list file tags")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"files": files, "tags": tags})
	})

	mux.HandleFunc("GET /api/files/{id}/content", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			// Fall back to a token query parameter so the web preview can load
			// authenticated images (react-native-web cannot send headers).
			if queryToken := r.URL.Query().Get("token"); queryToken != "" {
				user, err = authStore.UserByToken(queryToken)
			}
			if err != nil {
				writeAuthError(w)
				return
			}
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		handle, f, err := store.Open(user.ID, id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "file not found")
				return
			}
			auth.WriteError(w, http.StatusInternalServerError, "could not open file")
			return
		}
		defer handle.Close()

		w.Header().Set("Content-Type", f.ContentType)
		w.Header().Set("Cache-Control", "private, max-age=3600")
		http.ServeContent(w, r, f.Name, f.CreatedAt, handle)
	})

	mux.HandleFunc("GET /api/files/{id}/thumbnail", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			// Same token-query fallback as the content endpoint so the web
			// preview can load thumbnails too.
			if queryToken := r.URL.Query().Get("token"); queryToken != "" {
				user, err = authStore.UserByToken(queryToken)
			}
			if err != nil {
				writeAuthError(w)
				return
			}
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		status, err := store.ThumbnailStatus(user.ID, id)
		if errors.Is(err, ErrNotFound) {
			auth.WriteError(w, http.StatusNotFound, "file not found")
			return
		}
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not load file")
			return
		}

		// Serve the worker-cached thumbnail when it exists, falling back to
		// on-demand generation so the gallery works even before the worker
		// has caught up (or for files the worker could not decode).
		if status == ThumbReady {
			cached, err := os.Open(store.ThumbnailPath(user.ID, id))
			if err == nil {
				defer cached.Close()
				w.Header().Set("Content-Type", "image/jpeg")
				w.Header().Set("Cache-Control", "private, max-age=86400")
				http.ServeContent(w, r, "", time.Time{}, cached)
				return
			}
		}

		handle, f, err := store.Open(user.ID, id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "file not found")
				return
			}
			auth.WriteError(w, http.StatusInternalServerError, "could not open file")
			return
		}
		defer handle.Close()

		thumb, ok := makeThumbnail(handle)
		if !ok {
			// Unsupported or corrupt image: serve the original so the tile
			// still works instead of showing a broken thumbnail.
			if _, err := handle.Seek(0, io.SeekStart); err != nil {
				auth.WriteError(w, http.StatusInternalServerError, "could not read file")
				return
			}
			w.Header().Set("Content-Type", f.ContentType)
			w.Header().Set("Cache-Control", "private, max-age=3600")
			http.ServeContent(w, r, f.Name, f.CreatedAt, handle)
			return
		}

		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "private, max-age=86400")
		w.Write(thumb)
	})

	mux.HandleFunc("GET /api/files/{id}/artwork", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			// Same token-query fallback as the content endpoint so the music
			// player's <Image> can load cover art without header support.
			if queryToken := r.URL.Query().Get("token"); queryToken != "" {
				user, err = authStore.UserByToken(queryToken)
			}
			if err != nil {
				writeAuthError(w)
				return
			}
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		f, err := store.Get(user.ID, id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "file not found")
				return
			}
			auth.WriteError(w, http.StatusInternalServerError, "could not load file")
			return
		}

		// Serve the cached cover art when it exists, falling back to on-demand
		// extraction so the player works before a backfill has run.
		if cached, err := os.ReadFile(store.ArtworkPath(user.ID, id)); err == nil {
			w.Header().Set("Content-Type", http.DetectContentType(cached))
			w.Header().Set("Cache-Control", "private, max-age=86400")
			w.Write(cached)
			return
		}

		// Only audio files can have embedded artwork.
		if !strings.HasPrefix(f.ContentType, "audio/") {
			auth.WriteError(w, http.StatusNotFound, "no artwork for this file")
			return
		}

		handle, _, err := store.Open(user.ID, id)
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not open file")
			return
		}
		defer handle.Close()

		meta, ok := extractMetadata(handle)
		if !ok || !meta.hasArtwork {
			auth.WriteError(w, http.StatusNotFound, "no artwork for this file")
			return
		}
		if err := store.saveArtwork(user.ID, id, meta.picture); err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not cache artwork")
			return
		}
		w.Header().Set("Content-Type", http.DetectContentType(meta.picture))
		w.Header().Set("Cache-Control", "private, max-age=86400")
		w.Write(meta.picture)
	})

	mux.HandleFunc("GET /api/files/{id}/hash", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		f, copies, verified, err := store.VerifyCopies(user.ID, id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "file not found")
				return
			}
			auth.WriteError(w, http.StatusInternalServerError, "could not verify file")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"file": f, "verified": verified, "copies": copies})
	})

	mux.HandleFunc("GET /api/drives", func(w http.ResponseWriter, r *http.Request) {
		if _, err := auth.UserFromRequest(r, authStore); err != nil {
			writeAuthError(w)
			return
		}

		mode, err := store.DriveMode()
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not read drive mode")
			return
		}
		drives, err := store.Drives()
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not list drives")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"mode": mode, "drives": drives})
	})

	mux.HandleFunc("PUT /api/drives/mode", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}
		if !user.IsAdmin {
			auth.WriteError(w, http.StatusForbidden, "admin privileges required")
			return
		}

		var req struct {
			Mode string `json:"mode"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			auth.WriteError(w, http.StatusBadRequest, "invalid JSON request body")
			return
		}
		if err := store.SetDriveMode(req.Mode); err != nil {
			auth.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		mode, err := store.DriveMode()
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not read drive mode")
			return
		}
		drives, err := store.Drives()
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not list drives")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"mode": mode, "drives": drives})
	})

	mux.HandleFunc("GET /api/device", func(w http.ResponseWriter, r *http.Request) {
		if _, err := auth.UserFromRequest(r, authStore); err != nil {
			writeAuthError(w)
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"device": store.DeviceStatus()})
	})

	// Protection is the redundancy snapshot for the signed-in user: how many
	// of their files meet the configured copy policy and how many verified
	// copies each has. It powers the Home protection status card.
	mux.HandleFunc("GET /api/device/protection", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}
		protection, err := store.Protection(user.ID)
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not compute protection status")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"protection": protection})
	})

	// POST /api/device/verify queues a full integrity check of every tracked
	// file copy. The background worker performs the hashing; existing copy
	// statuses are preserved until each file is re-checked, so protection
	// never drops to zero while a run is in progress.
	mux.HandleFunc("POST /api/device/verify", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}
		if !user.IsAdmin {
			auth.WriteError(w, http.StatusForbidden, "admin privileges required")
			return
		}
		if err := store.RequeueVerification(); err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not queue verification")
			return
		}
		protection, err := store.Protection(user.ID)
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not compute protection status")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"protection": protection})
	})

	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, r *http.Request) {
		if _, err := auth.UserFromRequest(r, authStore); err != nil {
			writeAuthError(w)
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{
			"warnPercent":     store.StorageWarnPercent(),
			"criticalPercent": store.StorageCriticalPercent(),
		})
	})

	mux.HandleFunc("PUT /api/settings", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}
		if !user.IsAdmin {
			auth.WriteError(w, http.StatusForbidden, "admin privileges required")
			return
		}

		var req struct {
			WarnPercent     *int `json:"warnPercent"`
			CriticalPercent *int `json:"criticalPercent"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			auth.WriteError(w, http.StatusBadRequest, "invalid JSON request body")
			return
		}
		warn := store.StorageWarnPercent()
		critical := store.StorageCriticalPercent()
		if req.WarnPercent != nil {
			warn = *req.WarnPercent
		}
		if req.CriticalPercent != nil {
			critical = *req.CriticalPercent
		}
		if err := store.SetStorageThresholds(warn, critical); err != nil {
			auth.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{
			"warnPercent":     store.StorageWarnPercent(),
			"criticalPercent": store.StorageCriticalPercent(),
		})
	})

	mux.HandleFunc("GET /api/folders", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		folders, err := store.ListFolders(user.ID)
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not list folders")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"folders": folders})
	})

	mux.HandleFunc("POST /api/folders", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		var req struct {
			Name     string `json:"name"`
			ParentID *int   `json:"parentId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			auth.WriteError(w, http.StatusBadRequest, "invalid JSON request body")
			return
		}

		folder, err := store.CreateFolder(user.ID, req.Name, req.ParentID)
		if err != nil {
			auth.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		auth.WriteJSON(w, http.StatusCreated, map[string]any{"folder": folder})
	})

	mux.HandleFunc("PATCH /api/folders/{id}", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		var req struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			auth.WriteError(w, http.StatusBadRequest, "invalid JSON request body")
			return
		}

		folder, err := store.RenameFolder(user.ID, id, req.Name)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "folder not found")
				return
			}
			auth.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"folder": folder})
	})

	mux.HandleFunc("DELETE /api/folders/{id}", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		if err := store.DeleteFolder(user.ID, id); err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "folder not found")
				return
			}
			auth.WriteError(w, http.StatusInternalServerError, "could not delete folder")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("GET /api/tags", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		tags, err := store.ListTags(user.ID)
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not list tags")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"tags": tags})
	})

	mux.HandleFunc("GET /api/files/{id}/tags", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		tags, err := store.FileTags(user.ID, id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "file not found")
				return
			}
			auth.WriteError(w, http.StatusInternalServerError, "could not load file tags")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"tags": tags})
	})

	mux.HandleFunc("POST /api/files/{id}/tags", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		var req struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			auth.WriteError(w, http.StatusBadRequest, "invalid JSON request body")
			return
		}

		if err := store.AddFileTag(user.ID, id, req.Name); err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "file not found")
				return
			}
			auth.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		tags, err := store.FileTags(user.ID, id)
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not load file tags")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"tags": tags})
	})

	mux.HandleFunc("DELETE /api/files/{id}/tags/{name}", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		if err := store.RemoveFileTag(user.ID, id, r.PathValue("name")); err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "file not found")
				return
			}
			auth.WriteError(w, http.StatusInternalServerError, "could not remove tag")
			return
		}
		tags, err := store.FileTags(user.ID, id)
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not load file tags")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"tags": tags})
	})

	mux.HandleFunc("PATCH /api/files/{id}", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		// FolderID is a raw field so an explicit null (move to root) is
		// distinguishable from an absent key.
		var req struct {
			Name     *string         `json:"name"`
			FolderID json.RawMessage `json:"folderId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			auth.WriteError(w, http.StatusBadRequest, "invalid JSON request body")
			return
		}

		var f File
		switch {
		case req.Name != nil:
			f, err = store.RenameFile(user.ID, id, *req.Name)
		case len(req.FolderID) > 0:
			var folderID *int
			if err := json.Unmarshal(req.FolderID, &folderID); err != nil {
				auth.WriteError(w, http.StatusBadRequest, "invalid folderId")
				return
			}
			f, err = store.MoveFile(user.ID, id, folderID)
		default:
			auth.WriteError(w, http.StatusBadRequest, "nothing to update")
			return
		}
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "file not found")
				return
			}
			auth.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"file": f})
	})

	mux.HandleFunc("PUT /api/files/{id}/favorite", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		var req struct {
			Favorite bool `json:"favorite"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			auth.WriteError(w, http.StatusBadRequest, "invalid JSON request body")
			return
		}

		f, err := store.SetFavorite(user.ID, id, req.Favorite)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "file not found")
				return
			}
			auth.WriteError(w, http.StatusInternalServerError, "could not update favorite")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"file": f})
	})

	mux.HandleFunc("DELETE /api/files/{id}", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		deleted, err := store.Delete(user.ID, id)
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not delete file")
			return
		}
		if !deleted {
			auth.WriteError(w, http.StatusNotFound, "file not found")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("GET /api/albums", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		albums, err := store.ListAlbums(user.ID)
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not list albums")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"albums": albums})
	})

	mux.HandleFunc("POST /api/albums", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		var req struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			auth.WriteError(w, http.StatusBadRequest, "invalid JSON request body")
			return
		}

		album, err := store.CreateAlbum(user.ID, req.Name)
		if err != nil {
			auth.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		auth.WriteJSON(w, http.StatusCreated, map[string]any{"album": album})
	})

	mux.HandleFunc("GET /api/albums/{id}", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		album, err := store.GetAlbum(user.ID, id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "album not found")
				return
			}
			auth.WriteError(w, http.StatusInternalServerError, "could not load album")
			return
		}
		photos, err := store.AlbumPhotos(user.ID, id)
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not load album photos")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"album": album, "photos": photos})
	})

	mux.HandleFunc("PATCH /api/albums/{id}", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		var req struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			auth.WriteError(w, http.StatusBadRequest, "invalid JSON request body")
			return
		}

		album, err := store.RenameAlbum(user.ID, id, req.Name)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "album not found")
				return
			}
			auth.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"album": album})
	})

	mux.HandleFunc("DELETE /api/albums/{id}", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		if err := store.DeleteAlbum(user.ID, id); err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "album not found")
				return
			}
			auth.WriteError(w, http.StatusInternalServerError, "could not delete album")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("POST /api/albums/{id}/photos", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		var req struct {
			FileID int `json:"fileId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			auth.WriteError(w, http.StatusBadRequest, "invalid JSON request body")
			return
		}

		if err := store.AddAlbumFile(user.ID, id, req.FileID); err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "album not found")
				return
			}
			auth.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAlbumDetail(w, store, user.ID, id)
	})

	mux.HandleFunc("DELETE /api/albums/{id}/photos/{fileId}", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		fileID, err := strconv.Atoi(r.PathValue("fileId"))
		if err != nil || fileID <= 0 {
			auth.WriteError(w, http.StatusBadRequest, "invalid file id")
			return
		}

		if err := store.RemoveAlbumFile(user.ID, id, fileID); err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "album not found")
				return
			}
			auth.WriteError(w, http.StatusInternalServerError, "could not update album")
			return
		}
		writeAlbumDetail(w, store, user.ID, id)
	})

	mux.HandleFunc("GET /api/playlists", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		playlists, err := store.ListPlaylists(user.ID)
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not list playlists")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"playlists": playlists})
	})

	mux.HandleFunc("POST /api/playlists", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		var req struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			auth.WriteError(w, http.StatusBadRequest, "invalid JSON request body")
			return
		}

		playlist, err := store.CreatePlaylist(user.ID, req.Name)
		if err != nil {
			auth.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		auth.WriteJSON(w, http.StatusCreated, map[string]any{"playlist": playlist})
	})

	mux.HandleFunc("GET /api/playlists/{id}", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		playlist, err := store.GetPlaylist(user.ID, id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "playlist not found")
				return
			}
			auth.WriteError(w, http.StatusInternalServerError, "could not load playlist")
			return
		}
		tracks, err := store.PlaylistTracks(user.ID, id)
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not load playlist tracks")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"playlist": playlist, "tracks": tracks})
	})

	mux.HandleFunc("PATCH /api/playlists/{id}", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		var req struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			auth.WriteError(w, http.StatusBadRequest, "invalid JSON request body")
			return
		}

		playlist, err := store.RenamePlaylist(user.ID, id, req.Name)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "playlist not found")
				return
			}
			auth.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"playlist": playlist})
	})

	mux.HandleFunc("DELETE /api/playlists/{id}", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		if err := store.DeletePlaylist(user.ID, id); err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "playlist not found")
				return
			}
			auth.WriteError(w, http.StatusInternalServerError, "could not delete playlist")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("POST /api/playlists/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		var req struct {
			FileID int `json:"fileId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			auth.WriteError(w, http.StatusBadRequest, "invalid JSON request body")
			return
		}

		if err := store.AddPlaylistFile(user.ID, id, req.FileID); err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "playlist not found")
				return
			}
			auth.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		writePlaylistDetail(w, store, user.ID, id)
	})

	mux.HandleFunc("PUT /api/playlists/{id}/order", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		var req struct {
			FileIDs []int `json:"fileIds"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			auth.WriteError(w, http.StatusBadRequest, "invalid JSON request body")
			return
		}

		if err := store.ReorderPlaylist(user.ID, id, req.FileIDs); err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "playlist not found")
				return
			}
			auth.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		writePlaylistDetail(w, store, user.ID, id)
	})

	mux.HandleFunc("DELETE /api/playlists/{id}/files/{fileId}", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, ok := parseFileID(w, r)
		if !ok {
			return
		}

		fileID, err := strconv.Atoi(r.PathValue("fileId"))
		if err != nil || fileID <= 0 {
			auth.WriteError(w, http.StatusBadRequest, "invalid file id")
			return
		}

		if err := store.RemovePlaylistFile(user.ID, id, fileID); err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "playlist not found")
				return
			}
			auth.WriteError(w, http.StatusInternalServerError, "could not update playlist")
			return
		}
		writePlaylistDetail(w, store, user.ID, id)
	})
}

// writeAlbumDetail writes an album and its ordered photos; used after
// add/remove photo so the client can update in place.
func writeAlbumDetail(w http.ResponseWriter, store *Store, userID, albumID int) {
	album, err := store.GetAlbum(userID, albumID)
	if err != nil {
		auth.WriteError(w, http.StatusInternalServerError, "could not load album")
		return
	}
	photos, err := store.AlbumPhotos(userID, albumID)
	if err != nil {
		auth.WriteError(w, http.StatusInternalServerError, "could not load album photos")
		return
	}
	auth.WriteJSON(w, http.StatusOK, map[string]any{"album": album, "photos": photos})
}

// writePlaylistDetail writes a playlist and its ordered tracks; used after
// add/remove track so the client can update in place.
func writePlaylistDetail(w http.ResponseWriter, store *Store, userID, playlistID int) {
	playlist, err := store.GetPlaylist(userID, playlistID)
	if err != nil {
		auth.WriteError(w, http.StatusInternalServerError, "could not load playlist")
		return
	}
	tracks, err := store.PlaylistTracks(userID, playlistID)
	if err != nil {
		auth.WriteError(w, http.StatusInternalServerError, "could not load playlist tracks")
		return
	}
	auth.WriteJSON(w, http.StatusOK, map[string]any{"playlist": playlist, "tracks": tracks})
}

// thumbnailMaxDimension is the longest side (in pixels) of generated
// thumbnails; the other side scales proportionally.
const thumbnailMaxDimension = 400

// makeThumbnail decodes an image and re-encodes it as a small JPEG. It returns
// ok=false when the file is not a decodable raster image (e.g. HEIC or WebP),
// so callers can fall back to serving the original bytes.
func makeThumbnail(r io.Reader) (data []byte, ok bool) {
	src, _, err := image.Decode(r)
	if err != nil {
		return nil, false
	}

	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return nil, false
	}

	scale := float64(thumbnailMaxDimension) / float64(max(width, height))
	if scale >= 1 {
		scale = 1
	}
	dstW := max(1, int(float64(width)*scale))
	dstH := max(1, int(float64(height)*scale))

	// Nearest-neighbor downscale: dependency-free and fast enough for small
	// grid tiles.
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		srcY := bounds.Min.Y + y*height/dstH
		for x := 0; x < dstW; x++ {
			srcX := bounds.Min.X + x*width/dstW
			dst.Set(x, y, src.At(srcX, srcY))
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 80}); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}

func parseFileID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		auth.WriteError(w, http.StatusBadRequest, "invalid file id")
		return 0, false
	}
	return id, true
}

func writeAuthError(w http.ResponseWriter) {
	auth.WriteError(w, http.StatusUnauthorized, "authentication required")
}
