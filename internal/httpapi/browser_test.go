package httpapi

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Vitaly-02/HemaPulse/internal/bout"
)

//go:embed testdata/display.html
var displayTestPage []byte

// Run with HEMAPULSE_BROWSER=google-chrome. No browser test routes are
// registered on the application server, and all test data is temporary.
func TestBrowserScoreboard(t *testing.T) {
	browser := os.Getenv("HEMAPULSE_BROWSER")
	if browser == "" {
		t.Skip("set HEMAPULSE_BROWSER to a local Chromium executable")
	}
	store, err := bout.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	api := Router(store)
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)

	defer cancel()

	var commands atomic.Int32
	var once sync.Once
	release := make(chan struct{})
	result := make(chan string, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_test", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(displayTestPage)
	})
	mux.HandleFunc("POST /_release", func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(release) })
		w.WriteHeader(204)
	})
	mux.HandleFunc("POST /_result", func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
		select {
		case result <- string(data):
		default:
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || !strings.HasSuffix(r.URL.Path, "/commands") {
			api.ServeHTTP(w, r)
			return
		}
		// Hold a successful HTTP response after committing the first point. Only
		// a stream acknowledgement can free the desk for the second click.
		switch commands.Add(1) {
		case 1:
			recorder := httptest.NewRecorder()
			api.ServeHTTP(recorder, r)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			case <-ctx.Done():
				return
			}
			w.WriteHeader(recorder.Code)
			w.Write(recorder.Body.Bytes())
		case 3:
			// Drop one command before it reaches the authoritative store.
			respond(w, 503, map[string]string{"error": "simulated interruption"})
		default:
			api.ServeHTTP(w, r)
		}
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	defer server.CloseClientConnections()
	defer func() { once.Do(func() { close(release) }) }()
	command := exec.CommandContext(ctx, browser, "--headless", "--disable-gpu", "--disable-background-networking", "--no-first-run",
		"--user-data-dir="+t.TempDir(), "--window-size=1280,920", server.URL+"/_test")
	var output strings.Builder
	command.Stderr = &output
	command.WaitDelay = 2 * time.Second
	if err = command.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	var verdict string
	select {
	case verdict = <-result:
		cancel()
		<-done
	case err := <-done:
		verdict = fmt.Sprintf("browser exited: %v", err)
	case <-ctx.Done():
		verdict = "browser timeout"
		<-done
	}
	if !strings.HasPrefix(verdict, "OK ") || commands.Load() != 4 {
		t.Fatalf("%s, POSTs: %d\n%s", verdict, commands.Load(), output.String())
	}
	t.Log(verdict)
}
