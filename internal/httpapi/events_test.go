package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Vitaly-02/HemaPulse/internal/bout"
	"github.com/Vitaly-02/HemaPulse/internal/competition"
)

func TestEventToSecretaryAndBack(t *testing.T) {
	dir := t.TempDir()
	reopen := func() http.Handler {
		store, err := bout.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		return Router(store)
	}
	router := reopen()
	call := func(method, path, key, body string, status int, out any) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != status {
			t.Errorf("%s %d: %s", path, w.Code, w.Body.String())
			return
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Error(err)
			}
		}
		if method == "GET" && (strings.Contains(strings.ToLower(w.Body.String()), "keyhash") || strings.Contains(w.Body.String(), `"key":`)) {
			t.Error("private data in public view")
		}
	}
	var event struct{ ID, Key string }
	call("POST", "/api/v1/events", "", `{"title":"Сабля","seconds":75,"names":["А","Б","В","Г","Д","Е","Ж","З","И","К","Л","М"],"settings":{"participants":12,"format":"auto","seeding":"snake","quota":"auto"}}`, 201, &event)
	if event.ID == "" || event.Key == "" {
		t.Fatal(event.ID)
	}
	path := "/api/v1/events/" + event.ID
	var view bout.EventView
	call("GET", path, "", "", 200, &view)
	if view.Total != 30 || len(view.Pools) != 2 || view.Qualified != 8 || view.Finished != 0 {
		t.Fatal(view)
	}
	pair := view.Pools[1].Matches[0]
	if pair.Number != 16 {
		t.Fatal(pair)
	}
	match := path + "/matches/16"
	call("POST", match, "", "", 403, nil)
	call("POST", match, "bad", "", 403, nil)
	call("POST", path+"/matches/31", event.Key, "", 422, nil)
	var wg sync.WaitGroup
	ids := make([]struct{ ID string }, 10)
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			call("POST", match, event.Key, "", 200, &ids[i])
		}()
	}
	wg.Wait()
	for _, v := range ids {
		if v.ID == "" || v.ID != ids[0].ID {
			t.Fatal(ids)
		}
	}
	fight := "/api/v1/bouts/" + ids[0].ID
	var state bout.State
	call("GET", fight, "", "", 200, &state)
	if state.Red != view.Names[pair.Red-1] || state.Blue != view.Names[pair.Blue-1] || state.Seconds != 75 {
		t.Fatal(state)
	}
	act := func(action string) {
		call("POST", fight+"/commands", event.Key, fmt.Sprintf(`{"version":%d,"action":%q}`, state.Version, action), 200, &state)
	}
	act("red+")
	act("red+")
	act("blue+")
	call("GET", path, "", "", 200, &view)
	if view.Finished != 0 || view.Standings[0].Played != 0 || view.Pools[1].Matches[0].RedScore != 2 {
		t.Fatal(view)
	}
	act("finish")
	router = reopen()
	call("GET", path, "", "", 200, &view)
	if view.Finished != 1 || view.Standings[0].Seed != pair.Red || view.Standings[0].Wins != 1 || view.Standings[1].Seed != pair.Blue || !view.Pools[1].Matches[0].Finished {
		t.Fatal(view)
	}
	var restored struct{ ID string }
	call("POST", match, event.Key, "", 200, &restored)
	if restored != ids[0] {
		t.Fatal(restored)
	}
}

func TestFullPoolStage(t *testing.T) {
	store, err := bout.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	input := competition.Entry{Title: "Клубная сабля", Names: strings.Fields("А Б В Г Д Е Ж З И К Л М"), Seconds: 120, Settings: competition.Settings{Participants: 12, Format: "auto", Seeding: "snake", Quota: "auto"}}
	id, key, err := store.CreateEvent(input)
	if err != nil {
		t.Fatal(err)
	}
	before, err := store.Event(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, pool := range before.Pools {
		for _, m := range pool.Matches {
			fight, err := store.OpenMatch(id, key, m.Number)
			if err != nil {
				t.Fatal(err)
			}
			action := "red+"
			if m.Blue < m.Red {
				action = "blue+"
			}
			if _, err = store.Update(fight, key, bout.Command{Version: 1, Action: action}); err != nil {
				t.Fatal(err)
			}
			if _, err = store.Update(fight, key, bout.Command{Version: 2, Action: "finish"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	after, err := store.Event(id)
	if err != nil || after.Finished != 30 || after.Total != after.Finished {
		t.Fatal(after, err)
	}
	for i, row := range after.Standings {
		if row.Seed != i+1 || row.Played != 5 || row.Wins != 5-i/2 || row.For != row.Wins || row.Against != 5-row.Wins {
			t.Fatal(row)
		}
	}
}
