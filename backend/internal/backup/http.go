package backup

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"bitbites/backend/internal/auth"
)

// enqueueRequest describes a new backup job: a name plus the list of files
// the client wants backed up. Items without a name are skipped.
type enqueueRequest struct {
	Name  string     `json:"name"`
	Items []ItemSpec `json:"items"`
}

// RegisterRoutes mounts the authenticated backup endpoints, scoped to the
// requesting user.
func RegisterRoutes(mux *http.ServeMux, store *Store, authStore *auth.Store) {
	mux.HandleFunc("POST /api/backups", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		var req enqueueRequest
		if !readJSON(w, r, &req) {
			return
		}
		if len(req.Items) == 0 {
			auth.WriteError(w, http.StatusBadRequest, "backup job needs at least one item")
			return
		}

		job, err := store.CreateJob(user.ID, req.Name, req.Items)
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not create backup job")
			return
		}
		auth.WriteJSON(w, http.StatusCreated, job)
	})

	mux.HandleFunc("GET /api/backups", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		jobs, err := store.ListJobs(user.ID)
		if err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not list backup jobs")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
	})

	mux.HandleFunc("GET /api/backups/{id}", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}

		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || id <= 0 {
			auth.WriteError(w, http.StatusBadRequest, "invalid backup job id")
			return
		}

		job, err := store.GetJob(user.ID, id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				auth.WriteError(w, http.StatusNotFound, "backup job not found")
				return
			}
			auth.WriteError(w, http.StatusInternalServerError, "could not load backup job")
			return
		}
		auth.WriteJSON(w, http.StatusOK, job)
	})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		auth.WriteError(w, http.StatusBadRequest, "invalid JSON request body")
		return false
	}
	return true
}

func writeAuthError(w http.ResponseWriter) {
	auth.WriteError(w, http.StatusUnauthorized, "authentication required")
}
