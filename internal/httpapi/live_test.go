package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Vitaly-02/HemaPulse/internal/bout"
	"github.com/Vitaly-02/HemaPulse/internal/competition"
)

// Implements streaming response semantics without opening a listening socket.
type liveWriter struct {
	headers http.Header
	buf     strings.Builder
	frames  chan string
	done    <-chan struct{}
}

func (w *liveWriter) Header() http.Header         { return w.headers }
func (w *liveWriter) WriteHeader(int)             {}
func (w *liveWriter) Write(b []byte) (int, error) { return w.buf.Write(b) }
func (w *liveWriter) Flush() {
	select {
	case w.frames <- w.buf.String():
	case <-w.done:
	}
	w.buf.Reset()
}

func subscribe(t *testing.T, router http.Handler, path string) func(any) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	w := &liveWriter{headers: make(http.Header), frames: make(chan string, 16), done: ctx.Done()}
	req := httptest.NewRequest("GET", path, nil).WithContext(ctx)
	go func() { defer close(done); router.ServeHTTP(w, req) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("stream did not exit on disconnect")
		}
	})
	return func(out any) {
		t.Helper()
		select {
		case <-time.After(2 * time.Second):
			t.Fatal("no immediate frame", path)
		case <-done:
			t.Fatal("stream ended early", path, w.buf.String())
		case data := <-w.frames:
			if !strings.HasPrefix(w.headers.Get("Content-Type"), "text/event-stream") || w.headers.Get("X-Accel-Buffering") != "no" || !strings.Contains(w.headers.Get("Cache-Control"), "no-store") {
				t.Fatal(w.headers)
			}
			if !strings.HasPrefix(data, "data: ") || !strings.HasSuffix(data, "\n\n") {
				t.Fatal(data)
			}
			var frame struct {
				Sent     int64           `json:"sentMs"`
				Snapshot json.RawMessage `json:"snapshot"`
			}
			if err := json.Unmarshal([]byte(strings.TrimPrefix(data, "data: ")), &frame); err != nil || frame.Sent <= 0 {
				t.Fatal(err, data)
			}
			if err := json.Unmarshal(frame.Snapshot, out); err != nil {
				t.Fatal(err, data)
			}
		}
	}
}

func TestLiveScoreTimerAndReconnect(t *testing.T) {
	store, err := bout.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, key, _, err := store.Create(bout.Setup{Red: "Сабля", Blue: "Шпага", Seconds: 90})
	if err != nil {
		t.Fatal(err)
	}
	router := Router(store)
	path := "/api/v1/bouts/" + id + "/stream"
	first := subscribe(t, router, path)
	second := subscribe(t, router, path)
	var a, b bout.State
	first(&a)
	second(&b)
	if a != b || a.Version != 1 {
		t.Fatal(a, b)
	}
	for i, action := range []string{"start", "red+", "blue.yellow+", "pause", "finish"} {
		inputMs := time.Now().UnixMilli() - 20
		saved, err := store.Update(id, key, bout.Command{Version: i + 1, Action: action, InputAt: inputMs})
		if err != nil {
			t.Fatal(err)
		}
		first(&a)
		second(&b)
		if a.InputAt != inputMs || b.InputAt != inputMs || a.Version != saved.Version || b.Version != saved.Version || a.Deadline != saved.Deadline || b.Deadline != a.Deadline || a.RedScore != saved.RedScore || b.BlueCounters != saved.BlueCounters {
			t.Fatal(saved, a, b)
		}
	}
	fresh := subscribe(t, router, path)
	var c bout.State
	fresh(&c)
	if c != a || !c.Finished || c.RedScore != 1 || c.BlueCounters.Yellow != 1 {
		t.Fatal(c)
	}
}

func TestLiveRingFromEmptyToNextPair(t *testing.T) {
	store, err := bout.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	input := competition.Entry{Title: "Клуб", Names: strings.Fields("А Б В Г"), Seconds: 70, Rings: 2, Settings: competition.Settings{Participants: 4, Format: "round", Seeding: "snake", Quota: "auto"}}
	id, key, err := store.CreateEvent(input)
	if err != nil {
		t.Fatal(err)
	}
	router := Router(store)
	path := "/api/v1/events/" + id + "/rings/1/stream"
	receive := subscribe(t, router, path)
	read := func() bout.Display { t.Helper(); var d bout.Display; receive(&d); return d }
	if board := read(); board.Number != 0 || board.State != nil {
		t.Fatal(board)
	}
	protocol, _, err := store.Dispatch(id, key, 1, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	first := read()
	if first.State == nil || first.Number != 1 || first.State.Version != 1 {
		t.Fatal(first)
	}
	for v, action := range []string{"red+", "finish"} {
		if _, err = store.Update(protocol, key, bout.Command{Version: v + 1, Action: action}); err != nil {
			t.Fatal(err)
		}
		board := read()
		if board.State.RedScore != 1 || board.State.Finished != (v == 1) {
			t.Fatal(board)
		}
	}
	red, blue := 0, 3
	edit := bout.ScoreEdit{Version: 3, Red: &red, Blue: &blue, Reason: "Проверка", Official: "Судья"}
	impact, err := store.ReviewScore(id, key, 1, edit)
	if err != nil {
		t.Fatal(err)
	}
	edit.Confirm = impact.Confirm
	if _, err = store.ReviewScore(id, key, 1, edit); err != nil {
		t.Fatal(err)
	}
	if corrected := read(); corrected.State.BlueScore != 3 || corrected.State.RedScore != 0 || corrected.State.InputAt != 0 {
		t.Fatal(corrected)
	}
	if _, _, err = store.Dispatch(id, key, 2, nil, 1); err != nil {
		t.Fatal(err)
	}
	next := read()
	if next.Number != 2 || next.State.Version != 1 || next.State.BlueScore != 0 || next.State.Finished || next.State.Red == first.State.Red {
		t.Fatal(next)
	}
}

func TestLiveRoutesAndClock(t *testing.T) {
	store, err := bout.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	router := Router(store)
	for _, tc := range []struct {
		path     string
		want     int
		contains string
	}{
		{"/", 200, "/web/screens.html"}, {"/web/screens.html", 200, "/web/screens.js"}, {"/web/bout.html", 200, "/web/live.js"},
		{"/api/v1/events/missing/rings/2/stream", 404, "error"},
		{"/api/v1/bouts/invalid/stream", 404, "error"}, {"/api/v1/time", 200, "nowMs"},
	} {
		r := httptest.NewRequest("GET", tc.path, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != tc.want || !strings.Contains(w.Body.String(), tc.contains) {
			t.Fatal(tc.path, w.Code)
		}
	}
}

func TestInProcessLiveLatency(t *testing.T) {
	store, err := bout.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, key, _, err := store.Create(bout.Setup{Red: "А", Blue: "Б", Seconds: 90})
	if err != nil {
		t.Fatal(err)
	}
	router := Router(store)
	const clients = 32
	subs := make([]func(any), clients)
	for i := range subs {
		subs[i] = subscribe(t, router, "/api/v1/bouts/"+id+"/stream")
		subs[i](new(bout.State))
	}
	var samples []time.Duration
	for i := 1; i <= 30; i++ {
		start := time.Now()
		if _, err := store.Update(id, key, bout.Command{Version: i, Action: "blue+"}); err != nil {
			t.Fatal(err)
		}
		for _, read := range subs {
			var state bout.State
			read(&state)
			if state.BlueScore != i {
				t.Fatal(state)
			}
		}
		samples = append(samples, time.Since(start))
	}
	slices.Sort(samples)
	t.Logf("%d server subscribers, %d commands including file sync, flush and decoding, all viewers: median %v, p95 %v, max %v", clients, len(samples), samples[14], samples[28], samples[29])
}
