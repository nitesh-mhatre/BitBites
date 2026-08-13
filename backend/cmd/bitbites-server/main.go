package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"

	"bitbites/backend/internal/auth"
)

func main() {
	addr := env("BITBITES_ADDR", ":8080")
	dataDir := env("BITBITES_DATA_DIR", filepath.Join("data"))

	store, err := auth.NewFileStore(filepath.Join(dataDir, "auth.json"))
	if err != nil {
		log.Fatalf("auth store: %v", err)
	}

	mux := http.NewServeMux()
	auth.RegisterRoutes(mux, store)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		auth.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	handler := auth.CORS(mux)
	log.Printf("BitBites API listening on %s", addr)
	if err := http.ListenAndServe(addr, handler); err != nil {
		log.Fatal(err)
	}
}

func env(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}
