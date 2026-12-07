package hub

import (
	"sync"
	"sync/atomic"
)

// Event is one SSE frame.
type Event struct {
	Name string
	Data []byte
}

// One connected browser; C is its private event queue.
type Client struct {
	C       chan Event
	dropped atomic.Uint64
}

// Dropped counts events skipped because this client's buffer was full.
func (c *Client) Dropped() uint64 { return c.dropped.Load() }

// Hub fans events out to SSE clients. Broadcast never blocks: a client whose
// buffer is full misses that event rather than stalling ingest.
type Hub struct {
	// Lock protecting the client list (many goroutines use it).
	mu      sync.RWMutex
	clients map[*Client]struct{}
	buf     int
	closed  bool
}

// Create a hub; each client queue holds clientBuffer events.
func New(clientBuffer int) *Hub {
	if clientBuffer < 1 {
		clientBuffer = 64
	}
	return &Hub{clients: map[*Client]struct{}{}, buf: clientBuffer}
}

// Register returns nil once the hub is closed.
func (h *Hub) Register() *Client {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil
	}
	c := &Client{C: make(chan Event, h.buf)}
	h.clients[c] = struct{}{}
	return c
}

// Remove a client and close its queue.
func (h *Hub) Unregister(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c.C)
	}
}

// Send an event to all clients without ever waiting for a slow one.
func (h *Hub) Broadcast(e Event) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		// Non-blocking send: if the client's queue is full, skip and count it.
		select {
		case c.C <- e:
		default:
			c.dropped.Add(1)
		}
	}
}

// Number of connected clients.
func (h *Hub) Len() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// Close disconnects every client (their channels close) and rejects new ones.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for c := range h.clients {
		delete(h.clients, c)
		close(c.C)
	}
}
