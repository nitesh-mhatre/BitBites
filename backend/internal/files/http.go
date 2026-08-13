package files

import (
	"errors"
	"net/http"
	"strconv"

	"bitbites/backend/internal/auth"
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
		auth.WriteJSON(w, http.StatusOK, map[string]any{"files": files})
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
