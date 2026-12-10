package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// LiveEvent represents a real-time workspace update streamed via Server-Sent Events (SSE).
type LiveEvent struct {
	Type       string `json:"type"`
	Pipeline   string `json:"pipeline,omitempty"`
	DocumentID string `json:"document_id,omitempty"`
	Timestamp  string `json:"timestamp"`
}

type eventHub struct {
	mu      sync.RWMutex
	clients map[chan LiveEvent]struct{}
}

func newEventHub() *eventHub {
	return &eventHub{
		clients: make(map[chan LiveEvent]struct{}),
	}
}

func (h *eventHub) publish(ev LiveEvent) {
	if ev.Timestamp == "" {
		ev.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.clients {
		select {
		case ch <- ev:
		default:
			// Drop if slow consumer; client will catch up on next refresh.
		}
	}
}

const maxSSEClients = 64

func (h *eventHub) subscribe() (chan LiveEvent, func(), bool) {
	h.mu.Lock()
	if len(h.clients) >= maxSSEClients {
		h.mu.Unlock()
		return nil, nil, false
	}
	ch := make(chan LiveEvent, 16)
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.clients, ch)
		h.mu.Unlock()
	}, true
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	ch, unsub, admitted := s.events.subscribe()
	if !admitted {
		writeError(w, http.StatusTooManyRequests, "too many concurrent event streams")
		return
	}
	defer unsub()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	// Send immediate connected heartbeat so browser EventSource transitions to OPEN.
	if _, err := fmt.Fprintf(w, "event: connected\ndata: {\"status\":\"ok\"}\n\n"); err != nil {
		return
	}
	flusher.Flush()

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case ev := <-ch:
			payload, _ := json.Marshal(ev)
			if _, err := fmt.Fprintf(w, "event: update\ndata: %s\n\n", string(payload)); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
