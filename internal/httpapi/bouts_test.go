package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Vitaly-02/HemaPulse/internal/bout"
)

func TestBoutEndpoints(t *testing.T) {
	store, err := bout.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	router := Router(store)
	call := func(method, path, key, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	for _, path := range []string{"/web/bout.html", "/web/bout.js", "/web/bout.css"} {
		call("GET", path, "", "", 200)
	}
	const endpoint = "/api/v1/bouts"
	call("POST", endpoint, "", "{}", 422)
	raw := call("POST", endpoint, "", `{"red":"Алла","blue":"Анна","seconds":90}`, 201)
	var created struct{ ID, Key string }
	if err := json.Unmarshal([]byte(raw), &created); err != nil || created.Key == "" || created.ID == "" {
		t.Fatal(raw)
	}
	path := endpoint + "/" + created.ID
	check := func(body string) {
		t.Helper()
		if strings.Contains(body, created.Key) || strings.Contains(body, "KeyHash") || !strings.Contains(body, `"redScore":1`) {
			t.Fatal(body)
		}
	}
	const point = `{"action":"red+","version":1}`
	call("POST", path+"/commands", "", point, 403)
	call("POST", path+"/commands", "wrong", point, 403)
	call("GET", endpoint+"/unknown", "", "", 404)
	viewers := make(chan string, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for range 2 {
		go func() {
			req := httptest.NewRequest("GET", path+"?after=1", nil).WithContext(ctx)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			viewers <- w.Body.String()
		}()
	}
	check(call("POST", path+"/commands", created.Key, point, 200))
	for range 2 {
		select {
		case body := <-viewers:
			check(body)
		case <-ctx.Done():
			t.Fatal("viewer did not refresh")
		}
	}
	check(call("POST", path+"/commands", created.Key, point, 200))
	call("POST", path+"/commands", created.Key, `{"action":"blue+","version":1}`, 409)
	check(call("GET", path, "", "", 200))
	call("POST", path+"/commands", created.Key, `{"action":"finish","version":2}`, 200)
	call("POST", path+"/commands", created.Key, `{"action":"red+","version":3}`, 409)
}
