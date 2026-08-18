package subscr

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"portops/internal/domain"
)

// StreamHandler provides Server-Sent Events streaming for subscribers.
type StreamHandler struct {
	broker *Broker
}

func NewStreamHandler(broker *Broker) *StreamHandler {
	return &StreamHandler{broker: broker}
}

// ServeHTTP implements http.Handler for SSE streaming.
// Query parameters:
//
//	client_id: subscriber identifier (required)
//	offset: last consumed seq (default 0, meaning from latest)
//	topics: comma-separated event types to filter (optional)
func (h *StreamHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}

	clientID := r.URL.Query().Get("client_id")
	if clientID == "" {
		clientID = "anonymous"
	}

	var offset int64
	if off := r.URL.Query().Get("offset"); off != "" {
		fmt.Sscanf(off, "%d", &offset)
	}

	var topics []domain.EventType
	if t := r.URL.Query().Get("topics"); t != "" {
		for _, s := range splitComma(t) {
			topics = append(topics, domain.EventType(s))
		}
	}

	sub, err := h.broker.Subscribe(clientID, offset, topics)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer h.broker.Unsubscribe(sub.ID())

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		event, err := WaitForEvent(ctx, sub, 30*time.Second)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			// Send heartbeat on timeout
			fmt.Fprintf(w, ": heartbeat\n\n")
			flusher.Flush()
			continue
		}

		data, err := json.Marshal(event)
		if err != nil {
			continue
		}
		fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", event.Seq, event.Type, data)
		flusher.Flush()
	}
}

func splitComma(s string) []string {
	var result []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			if i > start {
				result = append(result, s[start:i])
			}
			start = i + 1
		}
	}
	if start < len(s) {
		result = append(result, s[start:])
	}
	return result
}

// OffsetStore manages subscriber offsets for resumption.
type OffsetStore struct {
	offsets map[string]int64
}

func NewOffsetStore() *OffsetStore {
	return &OffsetStore{offsets: make(map[string]int64)}
}

func (o *OffsetStore) Get(clientID string) int64 {
	return o.offsets[clientID]
}

func (o *OffsetStore) Set(clientID string, offset int64) {
	o.offsets[clientID] = offset
}

func (o *OffsetStore) Delete(clientID string) {
	delete(o.offsets, clientID)
}
