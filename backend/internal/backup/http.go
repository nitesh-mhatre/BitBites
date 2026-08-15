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
// requesting user. hub may be nil to disable the live-progress WebSocket.
func RegisterRoutes(mux *http.ServeMux, store *Store, authStore *auth.Store, hub *Hub) {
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

	mux.HandleFunc("GET /api/backups/paused", func(w http.ResponseWriter, r *http.Request) {
		if _, err := auth.UserFromRequest(r, authStore); err != nil {
			writeAuthError(w)
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"paused": store.Paused()})
	})

	mux.HandleFunc("POST /api/backups/pause", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}
		if !user.IsAdmin {
			auth.WriteError(w, http.StatusForbidden, "admin privileges required")
			return
		}
		if err := store.SetPaused(true); err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not pause backups")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"paused": true})
	})

	mux.HandleFunc("POST /api/backups/resume", func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFromRequest(r, authStore)
		if err != nil {
			writeAuthError(w)
			return
		}
		if !user.IsAdmin {
			auth.WriteError(w, http.StatusForbidden, "admin privileges required")
			return
		}
		if err := store.SetPaused(false); err != nil {
			auth.WriteError(w, http.StatusInternalServerError, "could not resume backups")
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]any{"paused": false})
	})

	// Live progress: clients connect here and receive JobEvents as jobs
	// advance, instead of polling GET /api/backups.
	mux.HandleFunc("GET /api/backups/ws", func(w http.ResponseWriter, r *http.Request) {
		if _, err := auth.UserFromRequest(r, authStore); err != nil {
			// Like the content endpoint, accept a token query parameter for
			// clients that cannot send headers (e.g. react-native-web).
			var user *auth.User
			if queryToken := r.URL.Query().Get("token"); queryToken != "" {
				user, err = authStore.UserByToken(queryToken)
			}
			if err != nil || user == nil {
				writeAuthError(w)
				return
			}
		}
		if hub != nil {
			hub.Serve(w, r)
		}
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
