package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

type credentialsRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type updateUserRequest struct {
	Username       *string `json:"username"`
	Password       *string `json:"password"`
	IsAdmin        *bool   `json:"isAdmin"`
	StorageQuotaMB *int    `json:"storageQuotaMB"`
}

func RegisterRoutes(mux *http.ServeMux, store *Store) {
	mux.HandleFunc("GET /api/auth/bootstrap", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, http.StatusOK, map[string]bool{"needsAdmin": store.NeedsAdmin()})
	})

	mux.HandleFunc("POST /api/auth/register", func(w http.ResponseWriter, r *http.Request) {
		var req credentialsRequest
		if !readJSON(w, r, &req) {
			return
		}

		actor, _ := userFromRequest(r, store)
		user, err := store.Register(req.Username, req.Password, actor)
		if err != nil {
			writeAuthError(w, err)
			return
		}

		WriteJSON(w, http.StatusCreated, map[string]any{"user": user})
	})

	mux.HandleFunc("POST /api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var req credentialsRequest
		if !readJSON(w, r, &req) {
			return
		}

		token, user, err := store.Login(req.Username, req.Password)
		if err != nil {
			writeAuthError(w, err)
			return
		}

		WriteJSON(w, http.StatusOK, map[string]any{"token": token, "user": user})
	})

	mux.HandleFunc("POST /api/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r)
		if token == "" {
			writeAuthError(w, ErrUnauthenticated)
			return
		}
		if err := store.Logout(token); err != nil {
			WriteError(w, http.StatusInternalServerError, "could not log out")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("GET /api/auth/me", func(w http.ResponseWriter, r *http.Request) {
		user, err := userFromRequest(r, store)
		if err != nil {
			writeAuthError(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"user": publicUser(*user)})
	})

	mux.HandleFunc("GET /api/admin/users", func(w http.ResponseWriter, r *http.Request) {
		if _, err := requireAdmin(r, store); err != nil {
			writeAuthError(w, err)
			return
		}

		users, err := store.ListUsers()
		if err != nil {
			WriteError(w, http.StatusInternalServerError, "could not list users")
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"users": users})
	})

	mux.HandleFunc("DELETE /api/admin/users/{id}", func(w http.ResponseWriter, r *http.Request) {
		actor, err := requireAdmin(r, store)
		if err != nil {
			writeAuthError(w, err)
			return
		}

		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || id <= 0 {
			WriteError(w, http.StatusBadRequest, "invalid user id")
			return
		}
		if id == actor.ID {
			WriteError(w, http.StatusBadRequest, "cannot delete your own account")
			return
		}
		if err := store.DeleteUser(id); err != nil {
			if errors.Is(err, ErrLastAdmin) {
				WriteError(w, http.StatusBadRequest, "cannot delete the last admin user")
				return
			}
			WriteError(w, http.StatusInternalServerError, "could not delete user")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("PATCH /api/admin/users/{id}", func(w http.ResponseWriter, r *http.Request) {
		actor, err := requireAdmin(r, store)
		if err != nil {
			writeAuthError(w, err)
			return
		}

		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || id <= 0 {
			WriteError(w, http.StatusBadRequest, "invalid user id")
			return
		}

		var req updateUserRequest
		if !readJSON(w, r, &req) {
			return
		}

		update := UserUpdate{
			Username:       req.Username,
			Password:       req.Password,
			IsAdmin:        req.IsAdmin,
			StorageQuotaMB: req.StorageQuotaMB,
		}
		if id == actor.ID && update.IsAdmin != nil && !*update.IsAdmin {
			WriteError(w, http.StatusBadRequest, "cannot change your own admin role")
			return
		}

		user, err := store.UpdateUser(id, update)
		if err != nil {
			writeAuthError(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"user": user})
	})

	mux.HandleFunc("POST /api/admin/users/{id}/reset-data", func(w http.ResponseWriter, r *http.Request) {
		if _, err := requireAdmin(r, store); err != nil {
			writeAuthError(w, err)
			return
		}

		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || id <= 0 {
			WriteError(w, http.StatusBadRequest, "invalid user id")
			return
		}

		filesRemoved, err := store.ResetUserData(id)
		if err != nil {
			writeAuthError(w, err)
			return
		}
		message := "No backed-up data to reset yet."
		if filesRemoved > 0 {
			message = fmt.Sprintf("Removed %d backed-up file(s).", filesRemoved)
		}
		WriteJSON(w, http.StatusOK, map[string]any{
			"reset":        true,
			"filesRemoved": filesRemoved,
			"message":      message,
		})
	})
}

func CORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func userFromRequest(r *http.Request, store *Store) (*User, error) {
	return store.UserByToken(bearerToken(r))
}

// UserFromRequest resolves the authenticated user from the request's bearer
// token, or returns ErrUnauthenticated. It is the exported entry point other
// packages use to guard their own routes.
func UserFromRequest(r *http.Request, store *Store) (*User, error) {
	return userFromRequest(r, store)
}

// requireAdmin resolves the acting user and rejects non-admin callers.
func requireAdmin(r *http.Request, store *Store) (*User, error) {
	user, err := userFromRequest(r, store)
	if err != nil {
		return nil, err
	}
	if !user.IsAdmin {
		return nil, ErrAdminRequired
	}
	return user, nil
}

func bearerToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	if header == "" {
		return ""
	}
	token, ok := strings.CutPrefix(header, "Bearer ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(token)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		WriteError(w, http.StatusBadRequest, "invalid JSON request body")
		return false
	}
	return true
}

func WriteJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func WriteError(w http.ResponseWriter, status int, message string) {
	WriteJSON(w, status, map[string]string{"error": message})
}

func writeAuthError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrAccountLocked):
		WriteError(w, http.StatusTooManyRequests, "account temporarily locked after too many failed attempts")
	case errors.Is(err, ErrInvalidCredentials):
		WriteError(w, http.StatusUnauthorized, "invalid username or password")
	case errors.Is(err, ErrUnauthenticated):
		WriteError(w, http.StatusUnauthorized, "authentication required")
	case errors.Is(err, ErrUsernameTaken):
		WriteError(w, http.StatusConflict, "username already exists")
	case errors.Is(err, ErrAdminRequired):
		WriteError(w, http.StatusForbidden, "admin privileges required")
	case errors.Is(err, ErrSetupComplete):
		WriteError(w, http.StatusForbidden, "first admin already exists; log in as admin to add users")
	case errors.Is(err, ErrLastAdmin):
		WriteError(w, http.StatusBadRequest, "cannot delete the last admin user")
	case errors.Is(err, ErrUserNotFound):
		WriteError(w, http.StatusNotFound, "user not found")
	default:
		WriteError(w, http.StatusBadRequest, err.Error())
	}
}
