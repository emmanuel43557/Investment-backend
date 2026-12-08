package stream

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"
)

// BalanceEvent is the payload sent on every minute tick and after instant actions.
type BalanceEvent struct {
	Available string `json:"available"`
	Invested  string `json:"invested"`
	Earned    string `json:"earned"`
	Total     string `json:"total"`
	AsOf      string `json:"as_of"`
}

type client struct {
	ch     chan string
	userID string
}

// Hub manages SSE connections and fans out events per user.
type Hub struct {
	mu      sync.RWMutex
	clients map[string]map[*client]struct{} // userID → set of clients
}

func NewHub() *Hub {
	return &Hub{clients: make(map[string]map[*client]struct{})}
}

func (h *Hub) register(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients[c.userID] == nil {
		h.clients[c.userID] = make(map[*client]struct{})
	}
	h.clients[c.userID][c] = struct{}{}
}

func (h *Hub) unregister(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.clients[c.userID], c)
	if len(h.clients[c.userID]) == 0 {
		delete(h.clients, c.userID)
	}
}

// Push sends a balance event to all connections for a user.
func (h *Hub) Push(userID string, evt BalanceEvent) {
	data, _ := json.Marshal(evt)
	msg := fmt.Sprintf("event: balance\nid: %s\ndata: %s\n\n", evt.AsOf, data)

	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients[userID] {
		select {
		case c.ch <- msg:
		default:
			// Slow client — drop rather than block the worker.
		}
	}
}

// BroadcastTick is called by the worker after every minute tick.
// It pushes to every connected user whose position changed.
func (h *Hub) BroadcastTick(events map[string]BalanceEvent) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for userID, evt := range events {
		data, _ := json.Marshal(evt)
		msg := fmt.Sprintf("event: balance\nid: %s\ndata: %s\n\n", evt.AsOf, data)
		for c := range h.clients[userID] {
			select {
			case c.ch <- msg:
			default:
			}
		}
	}
}

// ServeSSE handles a single SSE connection for the authenticated user.
// snapshot is the current balance to send immediately on connect.
func (h *Hub) ServeSSE(w http.ResponseWriter, r *http.Request, userID string, snapshot BalanceEvent) {
	if err := http.NewResponseController(w).SetWriteDeadline(time.Time{}); err != nil {
		http.Error(w, "could not prepare streaming response", http.StatusInternalServerError)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no") // disable Nginx buffering

	c := &client{ch: make(chan string, 16), userID: userID}
	h.register(c)
	defer h.unregister(c)

	// Send snapshot immediately on connect.
	data, _ := json.Marshal(snapshot)
	fmt.Fprintf(w, "event: balance\nid: %s\ndata: %s\n\n", snapshot.AsOf, data)
	flusher.Flush()

	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-c.ch:
			if _, err := fmt.Fprint(w, msg); err != nil {
				log.Printf("[SSE] write error for user %s: %v", userID, err)
				return
			}
			flusher.Flush()
		case <-ping.C:
			fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}
