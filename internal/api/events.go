package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// defaultKeepalive is the SSE ping interval.
const defaultKeepalive = 15 * time.Second

// Hub fans out Events to SSE subscribers. Publish never blocks: a full
// subscriber buffer marks the subscriber lagged and drops the event.
type Hub struct {
	mu        sync.Mutex
	bufSize   int
	seq       uint64
	subs      map[*subscriber]struct{}
	keepalive time.Duration
}

type subscriber struct {
	ch     chan Event
	lagged bool
}

// NewHub returns a hub whose subscriber channels hold bufSize events.
func NewHub(bufSize int) *Hub {
	if bufSize < 0 {
		bufSize = 0
	}
	return &Hub{bufSize: bufSize, subs: map[*subscriber]struct{}{}, keepalive: defaultKeepalive}
}

// Publish assigns the next sequence number and broadcasts the event.
func (h *Hub) Publish(typ string, data any) {
	var raw json.RawMessage
	if data != nil {
		buf, err := json.Marshal(data)
		if err != nil {
			return
		}
		raw = buf
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	ev := Event{ID: h.seq, Type: typ, Time: time.Now(), Data: raw}
	for sub := range h.subs {
		if sub.lagged {
			continue
		}
		select {
		case sub.ch <- ev:
		default:
			sub.lagged = true
		}
	}
}

// Subscribe registers a subscriber. The returned channel is closed by
// unsubscribe; unsubscribe is idempotent and also runs when ctx is done.
func (h *Hub) Subscribe(ctx context.Context) (<-chan Event, func()) {
	sub := &subscriber{ch: make(chan Event, h.bufSize)}
	h.mu.Lock()
	h.subs[sub] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			h.mu.Lock()
			if _, ok := h.subs[sub]; ok {
				delete(h.subs, sub)
				close(sub.ch)
			}
			h.mu.Unlock()
		})
	}
	if ctx != nil {
		go func() {
			<-ctx.Done()
			unsubscribe()
		}()
	}
	return sub.ch, unsubscribe
}

// Handler returns the SSE endpoint serving hub events.
func (h *Hub) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			WriteError(w, http.StatusInternalServerError, CodeInternal, "streaming unsupported")
			return
		}
		hdr := w.Header()
		hdr.Set("Content-Type", "text/event-stream; charset=utf-8")
		hdr.Set("Cache-Control", "no-cache")
		hdr.Set("Connection", "keep-alive")
		hdr.Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(": connected\n\n"))
		flusher.Flush()

		events, unsubscribe := h.Subscribe(r.Context())
		defer unsubscribe()

		ticker := time.NewTicker(h.keepalive)
		defer ticker.Stop()

		for {
			select {
			case <-r.Context().Done():
				return
			case ev, ok := <-events:
				if !ok {
					return
				}
				if err := writeEvent(w, ev); err != nil {
					return
				}
				flusher.Flush()
			case <-ticker.C:
				if _, err := w.Write([]byte(": ping\n\n")); err != nil {
					return
				}
				flusher.Flush()
			}
		}
	})
}

// writeEvent writes one SSE frame: id, event, time, data, blank line.
func writeEvent(w http.ResponseWriter, ev Event) error {
	if _, err := fmt.Fprintf(w, "id: %d\n", ev.ID); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\n", ev.Type); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "time: %s\n", ev.Time.UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	data := ev.Data
	if len(data) == 0 {
		data = json.RawMessage("null")
	}
	if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
		return err
	}
	return nil
}
