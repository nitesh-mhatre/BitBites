package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type credentialsRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func RegisterRoutes(mux *http.ServeMux, store *FileStore) {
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
}

func CORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func userFromRequest(r *http.Request, store *FileStore) (*User, error) {
	return store.UserByToken(bearerToken(r))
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
	default:
		WriteError(w, http.StatusBadRequest, err.Error())
	}
}
