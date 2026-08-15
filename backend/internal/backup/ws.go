package backup

import (
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// upgrader promotes authenticated HTTP requests to WebSocket connections.
var upgrader = websocket.Upgrader{
	// The app connects from a phone on the LAN; check the auth token instead
	// of the Origin header so LAN clients without a browser origin work.
	CheckOrigin: func(r *http.Request) bool { return true },
}

// Hub fans out backup JobEvents to every connected WebSocket client. It is
// intentionally small: one mutex, one broadcast channel, and a read loop per
// client (clients only receive; they never send).
type Hub struct {
	mu      sync.Mutex
	clients map[*websocket.Conn]struct{}
}

// NewHub returns a ready-to-use broadcast hub.
func NewHub() *Hub {
	return &Hub{clients: map[*websocket.Conn]struct{}{}}
}

// Broadcast sends an event to every connected client. Slow or dead clients
// are dropped so one stalled phone cannot block the worker.
func (h *Hub) Broadcast(event JobEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for client := range h.clients {
		client.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := client.WriteJSON(event); err != nil {
			client.Close()
			delete(h.clients, client)
		}
	}
}

// Serve handles the /api/backups/ws endpoint: it registers the connection,
// sends a ping every 30 s, and removes the client when it disconnects.
func (h *Hub) Serve(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	h.mu.Lock()
	h.clients[conn] = struct{}{}
	h.mu.Unlock()

	// Drain client messages so the connection stays healthy even though
	// clients never send anything meaningful.
	go func() {
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				break
			}
		}
		h.mu.Lock()
		delete(h.clients, conn)
		h.mu.Unlock()
		conn.Close()
	}()

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		h.mu.Lock()
		conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		err := conn.WriteMessage(websocket.PingMessage, nil)
		h.mu.Unlock()
		if err != nil {
			log.Printf("backup ws: ping failed: %v", err)
			return
		}
	}
}
