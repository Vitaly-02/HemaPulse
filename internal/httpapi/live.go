package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/Vitaly-02/HemaPulse/internal/bout"
)

type liveFrame struct {
	value      any
	protocol   <-chan struct{}
	assignment <-chan struct{}
}

func registerLive(mux *http.ServeMux, store *bout.Store) {
	mux.HandleFunc("GET /api/v1/time", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		respond(w, http.StatusOK, map[string]int64{"nowMs": time.Now().UnixMilli()})
	})
	mux.HandleFunc("GET /api/v1/bouts/{id}/stream", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		stream(w, r, func() (liveFrame, error) {
			state, changed, err := store.Read(id)
			return liveFrame{value: state, protocol: changed}, err
		})
	})
	mux.HandleFunc("GET /api/v1/events/{id}/rings/{ring}/stream", func(w http.ResponseWriter, r *http.Request) {
		ring, ok := ringNumber(w, r)
		if !ok {
			return
		}
		id := r.PathValue("id")
		stream(w, r, func() (liveFrame, error) {
			display, changes, err := store.Display(id, ring)
			return liveFrame{value: display, protocol: changes.Protocol, assignment: changes.Assignment}, err
		})
	})
}

// A channel is obtained with its snapshot, so changes during encoding are observed.
// There is no per-viewer backlog: slow readers catch up in a single frame.
func stream(w http.ResponseWriter, r *http.Request, read func() (liveFrame, error)) {
	frame, err := read()
	if err != nil {
		boutError(w, err)
		return
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	for {
		// Bound slow writes independently of the lifetime of the stream.
		_ = rc.SetWriteDeadline(time.Now().Add(4 * time.Second))
		encoded, err := json.Marshal(frame.value)
		if err != nil {
			return
		}
		if _, err = fmt.Fprintf(w, "data: {\"sentMs\":%d,\"snapshot\":%s}\n\n", time.Now().UnixMilli(), encoded); err != nil {
			return
		}
		if err = rc.Flush(); err != nil {
			return
		}
		_ = rc.SetWriteDeadline(time.Time{})
		select {
		case <-r.Context().Done():
			return
		case <-frame.protocol:
		case <-frame.assignment:
		case <-time.After(6 * time.Second): // Heartbeat also refreshes server timer state.
		}
		frame, err = read()
		if err != nil {
			return
		}
	}
}
