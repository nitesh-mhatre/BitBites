package main

import (
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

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

	// Additional storage drives (e.g. a second SD card) are passed as
	// comma-separated roots; the primary data dir is always drive 0.
	driveRoots := splitEnvList(os.Getenv("BITBITES_DRIVE_DIRS"))
	fileStore, err := files.NewStore(filepath.Join(dataDir, "files.db"), filepath.Join(dataDir, "files"), driveRoots...)
	if err != nil {
		log.Fatalf("files store: %v", err)
	}
	defer fileStore.Close()

	// Real reset-data: the admin reset-data endpoint deletes the user's
	// stored files (bytes on all drives, thumbnails, and metadata).
	store.SetDataResetter(func(id int) (int, error) {
		return fileStore.DeleteUserData(id)
	})

	backupStore, err := backup.NewStore(filepath.Join(dataDir, "backups.db"))
	if err != nil {
		log.Fatalf("backup store: %v", err)
	}
	defer backupStore.Close()

	// The backup worker walks queued jobs one at a time (low concurrency for
	// the Raspberry Pi). When an item names an uploaded file id, the item is
	// verified against the stored file's SHA-256 digest instead of just being
	// marked completed; items without a file id are accepted as-is.
	worker := backup.NewWorker(backupStore, func(userID int, item backup.Item) error {
		if item.FileID == 0 {
			return nil
		}
		_, verified, err := fileStore.Verify(userID, item.FileID)
		if err != nil {
			return err
		}
		if !verified {
			return errors.New("stored file failed SHA-256 verification")
		}
		return nil
	})
	worker.Start()
	defer worker.Stop()

	// The thumbnail worker generates and caches JPEG thumbnails for uploaded
	// images in the background, one at a time.
	thumbWorker := files.NewThumbnailWorker(fileStore)
	thumbWorker.Start()
	defer thumbWorker.Stop()

	// The verification worker re-hashes every tracked file copy in the
	// background so protection status reflects verified redundancy (e.g. 2/2
	// copies) instead of assumed redundancy. It never blocks the API.
	verifyWorker := files.NewVerificationWorker(fileStore)
	verifyWorker.Start()
	defer verifyWorker.Stop()

	// Live backup progress: the worker broadcasts job events over a
	// WebSocket so the dashboard updates in real time instead of polling.
	hub := backup.NewHub()
	worker.SetEventHook(hub.Broadcast)

	mux := http.NewServeMux()
	auth.RegisterRoutes(mux, store)
	files.RegisterRoutes(mux, fileStore, store)
	backup.RegisterRoutes(mux, backupStore, store, hub)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		auth.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	handler := auth.CORS(mux)

	// HTTPS is optional: when BITBITES_TLS_CERT and BITBITES_TLS_KEY are set,
	// the server serves over TLS (self-signed certs work fine on a LAN).
	tlsCert := os.Getenv("BITBITES_TLS_CERT")
	tlsKey := os.Getenv("BITBITES_TLS_KEY")
	if tlsCert != "" && tlsKey != "" {
		log.Printf("BitBites API listening on %s (TLS)", addr)
		if err := http.ListenAndServeTLS(addr, tlsCert, tlsKey, handler); err != nil {
			log.Fatal(err)
		}
		return
	}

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

// splitEnvList splits a comma-separated environment value into trimmed,
// non-empty parts (used for extra storage drive roots).
func splitEnvList(value string) []string {
	var parts []string
	for _, p := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return parts
}
