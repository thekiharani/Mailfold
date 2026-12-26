// Package syncer keeps a Postgres mail cache synchronized with Gmail and
// pushes live invalidation events to connected browsers over SSE.
package syncer

import "sync"

// Event is pushed to SSE subscribers when cached mail state changes.
type Event struct {
	Type    string `json:"type"`
	Account string `json:"account"`
	Syncing bool   `json:"syncing,omitempty"`
}

// Hub is a thread-safe per-account pub/sub hub for SSE listeners.
type Hub struct {
	mu   sync.RWMutex
	subs map[string]map[chan Event]struct{}
}

func NewHub() *Hub {
	return &Hub{subs: make(map[string]map[chan Event]struct{})}
}

// Subscribe registers a listener for account events and returns the channel and an unsubscribe func.
func (h *Hub) Subscribe(email string) (<-chan Event, func()) {
	ch := make(chan Event, 16)
	h.mu.Lock()
	set, ok := h.subs[email]
	if !ok {
		set = make(map[chan Event]struct{})
		h.subs[email] = set
	}
	set[ch] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			h.mu.Lock()
			if set, ok := h.subs[email]; ok {
				delete(set, ch)
				if len(set) == 0 {
					delete(h.subs, email)
				}
			}
			close(ch)
			h.mu.Unlock()
		})
	}
	return ch, unsub
}

// Publish sends ev to all subscribers of ev.Account without blocking slow clients.
func (h *Hub) Publish(ev Event) {
	h.mu.RLock()
	set := h.subs[ev.Account]
	for ch := range set {
		select {
		case ch <- ev:
		default:
		}
	}
	h.mu.RUnlock()
}

// HasSubscribers reports whether any SSE client is listening for email.
func (h *Hub) HasSubscribers(email string) bool {
	h.mu.RLock()
	n := len(h.subs[email])
	h.mu.RUnlock()
	return n > 0
}
