package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Vitaly-02/HemaPulse/internal/bout"
	"github.com/Vitaly-02/HemaPulse/internal/competition"
)

func TestSecretaryDispatchAndPermanentDisplay(t *testing.T) {
	store, err := bout.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	api := Router(store)
	entry := competition.Entry{Title: "Кубок клуба", Names: strings.Fields("А Б В Г"), Seconds: 45, Rings: 2, Settings: competition.Settings{Participants: 4, Format: "round", Seeding: "snake", Quota: "auto"}}
	raw, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, key, body string, status int, out any) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatal(path, w.Code, w.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var event struct{ ID, Key string }
	request("POST", "/api/v1/events", "", string(raw), 201, &event)
	base := "/api/v1/events/" + event.ID
	board := base + "/rings/2"
	request("GET", base+"/rings/0", "", "", 400, nil)
	request("GET", base+"/rings/3", "", "", 422, nil)
	request("GET", board, "", "", 200, nil)
	var table bout.EventView
	request("GET", base, "", "", 200, &table)
	if len(table.Rings) != 2 || len(table.Rings[1].Queue) == 0 {
		t.Fatal(table.Rings)
	}
	first := table.Pools[0].Matches[0]
	body := fmt.Sprintf(`{"red":%d,"blue":%d,"ring":2}`, first.Red, first.Blue)
	var desk struct {
		ID   string
		Ring int
	}
	request("POST", base+"/matches/1", event.Key, body, 200, &desk)
	if desk.Ring != 2 || desk.ID == "" {
		t.Fatal(desk)
	}
	request("GET", base, "", "", 200, &table)
	if table.Rings[0].Active != 0 || table.Rings[1].Active != 1 {
		t.Fatal(table.Rings)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	req := httptest.NewRequest("GET", board+"?after=1:1", nil).WithContext(ctx)
	response := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { defer close(done); api.ServeHTTP(response, req) }()
	request("POST", "/api/v1/bouts/"+desk.ID+"/commands", event.Key, `{"action":"blue+","version":1}`, 200, nil)
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("display missed update")
	}
	var display bout.Display
	if err = json.Unmarshal(response.Body.Bytes(), &display); err != nil || display.State == nil || display.State.BlueScore != 1 || display.State.Version != 2 || display.Ring != 2 || display.Number != 1 {
		t.Fatal(display, err)
	}
	if strings.Contains(response.Body.String(), event.Key) || strings.Contains(response.Body.String(), "KeyHash") {
		t.Fatal("board exposes private data")
	}
	request("POST", "/api/v1/bouts/"+desk.ID+"/commands", event.Key, `{"action":"finish","version":2}`, 200, nil)
	request("POST", base+"/matches/2", event.Key, `{"ring":2,"red":2,"blue":3}`, 200, nil)
	request("GET", board+"?after=1:1", "", "", 200, &display)
	if display.Number != 2 || display.State.Version != 1 || display.State.BlueScore != 0 {
		t.Fatal(display)
	}
}

func TestRingDeskKeyIsScopedAndStaleCommandCannotCrossBouts(t *testing.T) {
	dir := t.TempDir()
	store, err := bout.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	input := competition.Entry{Title: "Клуб", Names: strings.Fields("А Б В Г"), Seconds: 45, Rings: 2, Settings: competition.Settings{Participants: 4, Format: "round", Seeding: "snake", Quota: "auto"}}
	event, owner, err := store.CreateEvent(input)
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/events/" + event
	one, two := base+"/rings/1", base+"/rings/2"
	mux := Router(store)
	call := func(method, path, token, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatal(w.Code, path, w.Body.String())
		}
		return w.Body.String()
	}
	issue := func() string {
		t.Helper()
		raw := call("POST", one+"/desk", owner, `{"enabled":true}`, 200)
		var result struct{ Token string }
		if err := json.Unmarshal([]byte(raw), &result); err != nil || result.Token == "" {
			t.Fatal("missing desk token", err)
		}
		return result.Token
	}
	call("POST", one+"/desk", "", `{"enabled":true}`, 403)
	call("POST", one+"/desk", owner, "{}", 400)
	token := issue()
	if token == owner {
		t.Fatal("expected scoped key")
	}
	call("POST", one+"/desk", token, `{"enabled":true}`, 403)
	call("POST", base+"/matches/1", token, "", 403)
	call("POST", one+"/commands", token, `{"number":0,"version":1,"action":"red+"}`, 409)
	id, ring, err := store.Dispatch(event, owner, 1, nil, 1)
	if err != nil || ring != 1 {
		t.Fatal(err)
	}
	body := `{"number":1,"version":1,"action":"red+"}`
	call("POST", two+"/commands", token, body, 403)
	call("POST", "/api/v1/bouts/"+id+"/commands", token, body, 403)
	call("POST", one+"/commands", "", body, 403)
	for i := 0; i < 2; i++ {
		call("POST", one+"/commands", token, body, 200)
	}
	call("POST", one+"/commands", token, `{"number":1,"version":2,"action":"finish"}`, 200)
	call("POST", base+"/matches/2", owner, `{"ring":1,"red":2,"blue":3}`, 200)
	call("POST", one+"/commands", token, body, 409)
	store, err = bout.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	mux = Router(store)
	call("POST", one+"/commands", token, `{"number":2,"version":1,"action":"blue+"}`, 200)
	newToken := issue()
	if newToken == token {
		t.Fatal("station key should rotate")
	}
	cmd := `{"number":2,"version":2,"action":"red+"}`
	call("POST", one+"/commands", token, cmd, 403)
	call("POST", one+"/commands", newToken, cmd, 200)
	for _, path := range []string{base, one, two} {
		raw := call("GET", path, "", "", 200)
		for _, secret := range []string{owner, token, newToken, "KeyHash", "Desks"} {
			if strings.Contains(raw, secret) {
				t.Fatal("secret in public data")
			}
		}
	}
	call("POST", one+"/desk", owner, `{"enabled":false}`, 200)
	call("POST", one+"/commands", newToken, `{"number":2,"version":3,"action":"finish"}`, 403)
	summary, _, err := store.Display(event, 1)
	if err != nil || summary.State.RedScore != 1 || summary.State.BlueScore != 1 || summary.State.Finished {
		t.Fatal(summary, err)
	}
}
