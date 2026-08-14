package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"

	"bitbites/backend/internal/auth"
	"bitbites/backend/internal/backup"
	"bitbites/backend/internal/files"
)

func main() {
	addr := env("BITBITES_ADDR", ":8080")
	dataDir := env("BITBITES_DATA_DIR", filepath.Join("data"))

	store, err := auth.NewStore(filepath.Join(dataDir, "auth.db"), filepath.Join(dataDir, "auth.json"))
	if err != nil {
		log.Fatalf("auth store: %v", err)
	}
	defer store.Close()

	fileStore, err := files.NewStore(filepath.Join(dataDir, "files.db"), filepath.Join(dataDir, "files"))
	if err != nil {
		log.Fatalf("files store: %v", err)
	}
	defer fileStore.Close()

	backupStore, err := backup.NewStore(filepath.Join(dataDir, "backups.db"))
	if err != nil {
		log.Fatalf("backup store: %v", err)
	}
	defer backupStore.Close()

	// The backup worker is a placeholder: it walks queued jobs and marks
	// their items completed. Concurrency stays at one job at a time so the
	// Raspberry Pi is not overloaded.
	worker := backup.NewWorker(backupStore, nil)
	worker.Start()
	defer worker.Stop()

	mux := http.NewServeMux()
	auth.RegisterRoutes(mux, store)
	files.RegisterRoutes(mux, fileStore, store)
	backup.RegisterRoutes(mux, backupStore, store)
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
