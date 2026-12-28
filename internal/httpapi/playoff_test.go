package httpapi

import (
	"encoding/json"

	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Vitaly-02/HemaPulse/internal/bout"
	"github.com/Vitaly-02/HemaPulse/internal/competition"
)

func TestClubTournamentThroughMedals(t *testing.T) {
	dir := t.TempDir()
	reopen := func() *bout.Store {
		s, err := bout.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := reopen()
	input := competition.Entry{Title: "Клубная сабля", Names: strings.Fields("А Б В Г Д Е Ж З И К Л М"), Seconds: 120, Settings: competition.Settings{Participants: 12, Format: "auto", Seeding: "snake", Quota: "auto"}}
	id, key, err := s.CreateEvent(input)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := func() bout.EventView {
		t.Helper()
		view, err := s.Event(id)
		if err != nil {
			t.Fatal(err)
		}
		return view
	}
	post := func(token string, approval competition.Approval, want int) {
		t.Helper()
		body, err := json.Marshal(approval)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/v1/events/"+id+"/playoff", strings.NewReader(string(body)))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		Router(s).ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("expected %d, got %d: %s", want, w.Code, w.Body.String())
		}
	}
	win := func(number int, action string) {
		t.Helper()
		match, err := s.OpenMatch(id, key, number)
		if err != nil {
			t.Fatal(number, err)
		}
		state, _, err := s.Read(match)
		if err != nil {
			t.Fatal(err)
		}
		if state.Knockout != (number > 30) {
			t.Fatal(state)
		}
		if state.Knockout {
			if _, err = s.Update(match, key, bout.Command{Version: 1, Action: "finish"}); err == nil {
				t.Fatal("tied playoff score accepted")
			}
		}
		for _, cmd := range []string{action, "finish"} {
			state, err = s.Update(match, key, bout.Command{Version: state.Version, Action: cmd})
			if err != nil {
				t.Fatal(number, err)
			}
		}
	}
	approval := competition.Approval{Seeds: []int{1, 2, 3, 4, 5, 6, 7, 8}, Decision: "Решение судьи"}
	post("wrong", approval, 403)
	post(key, approval, 422)
	if _, err = s.OpenMatch(id, key, 31); err == nil {
		t.Fatal("unapproved fight")
	}
	for _, pool := range snapshot().Pools {
		for _, m := range pool.Matches {
			action := "red+"
			if m.Blue < m.Red {
				action = "blue+"
			}
			win(m.Number, action)
		}
	}
	post(key, competition.Approval{Seeds: approval.Seeds}, 422)
	post(key, approval, 200)
	post(key, approval, 200)
	post(key, competition.Approval{Seeds: []int{2, 1, 3, 4, 5, 6, 7, 8}, Decision: "Изменение"}, 422)
	stage := snapshot().Playoff
	if stage == nil || len(stage.Matches) != 8 || stage.Matches[0].Red != 1 || stage.Matches[0].Blue != 8 {
		t.Fatal(stage)
	}
	if _, err = s.OpenMatch(id, key, 35); err == nil {
		t.Fatal("semifinal should wait")
	}
	win(31, "blue+")
	win(32, "red+")
	win(33, "red+")
	win(34, "red+")
	s = reopen()
	stage = snapshot().Playoff
	if stage.Matches[4].Red != 8 || stage.Matches[4].Blue != 4 {
		t.Fatal(stage)
	}
	win(35, "blue+")
	if _, err = s.OpenMatch(id, key, 38); err == nil {
		t.Fatal("incomplete final")
	}
	win(36, "red+")
	stage = snapshot().Playoff
	bronze, final := stage.Matches[6], stage.Matches[7]
	if !bronze.Bronze || bronze.Red != 8 || bronze.Blue != 3 || final.Red != 4 || final.Blue != 2 {
		t.Fatal(stage)
	}
	win(38, "red+")
	if snapshot().Results != nil {
		t.Fatal("premature results")
	}
	win(37, "blue+")
	s = reopen()
	end := snapshot()
	if end.Playoff.Finished != 8 || end.Finished != 30 || len(end.Results) != 12 {
		t.Fatal(end)
	}
	places := []int{}
	for _, row := range end.Results {
		places = append(places, row.Seed)
	}
	if !slices.Equal(places, []int{4, 2, 3, 8, 1, 5, 6, 7, 9, 10, 11, 12}) {
		t.Fatal(places)
	}
	if end.Results[9].Place != 9 || end.Results[11].Place != 11 {
		t.Fatal(end.Results)
	}
	raw, _ := json.Marshal(end)
	if strings.Contains(string(raw), key) || strings.Contains(string(raw), "KeyHash") {
		t.Fatal("key leaked")
	}
}

func TestRoundRobinResultsWithoutPlayoff(t *testing.T) {
	store, err := bout.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	input := competition.Entry{Title: "Круг", Names: strings.Fields("А Б В Г"), Seconds: 30, Settings: competition.Settings{Participants: 4, Format: "round", Seeding: "snake", Quota: "auto"}}
	id, key, err := store.CreateEvent(input)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.ApprovePlayoff(id, key, competition.Approval{}); err == nil {
		t.Fatal("playoff for round robin")
	}
	for n := 1; n <= 6; n++ {
		fight, err := store.OpenMatch(id, key, n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = store.Update(fight, key, bout.Command{Version: 1, Action: "finish"}); err != nil {
			t.Fatal(err)
		}
	}
	v, err := store.Event(id)
	if err != nil || v.Playoff != nil || len(v.Results) != 4 {
		t.Fatal(v, err)
	}
	for _, p := range v.Results {
		if p.Place != 1 {
			t.Fatal(v.Results)
		}
	}
}

func TestCutoffDecisionAndPublicDraw(t *testing.T) {
	store, err := bout.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	input := competition.Entry{Title: "Сабля", Names: strings.Fields("А Б В Г Д"), Seconds: 30, Settings: competition.Settings{Participants: 5, Format: "pools", Seeding: "snake", Quota: "count", Value: 4}}
	id, key, err := store.CreateEvent(input)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 10; i++ {
		match, err := store.OpenMatch(id, key, i)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = store.Update(match, key, bout.Command{Version: 1, Action: "finish"}); err != nil {
			t.Fatal(err)
		}
	}
	api := Router(store)
	path := "/api/v1/events/" + id
	request := func(method, path, payload string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(payload))
		if method == "POST" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatal(path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	request("POST", path+"/playoff", `{"seeds":[1,2,3,5],"decision":"   "}`, 422)
	request("POST", path+"/playoff", `{"seeds":[1,2,3,5],"decision":"Жребий"}`, 200)
	var view struct {
		Playoff struct {
			Seeds    []int  `json:"seeds"`
			Decision string `json:"decision"`
			Matches  []struct {
				Number   int  `json:"number"`
				Red      int  `json:"red"`
				Blue     int  `json:"blue"`
				RedFrom  int  `json:"redFrom"`
				BlueFrom int  `json:"blueFrom"`
				Bronze   bool `json:"bronze"`
			} `json:"matches"`
		} `json:"playoff"`
	}
	raw := request("GET", path, "", 200)
	if err = json.Unmarshal([]byte(raw), &view); err != nil {
		t.Fatal(err)
	}
	stage := view.Playoff
	if len(stage.Matches) != 4 || stage.Decision != "Жребий" || !slices.Equal(stage.Seeds, []int{1, 2, 3, 5}) || stage.Matches[0].Blue != 5 || stage.Matches[2].RedFrom != 11 || stage.Matches[2].BlueFrom != 12 || !stage.Matches[2].Bronze || stage.Matches[3].Number != 14 {
		t.Fatal(raw)
	}
	if strings.Contains(raw, key) || strings.Contains(raw, "KeyHash") {
		t.Fatal("organizer credentials exposed")
	}
	for i := 11; i <= 14; i++ {
		match, err := store.OpenMatch(id, key, i)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = store.Update(match, key, bout.Command{Version: 1, Action: "red+"}); err != nil {
			t.Fatal(err)
		}
		if _, err = store.Update(match, key, bout.Command{Version: 2, Action: "finish"}); err != nil {
			t.Fatal(err)
		}
	}
	done, err := store.Event(id)
	if err != nil || len(done.Results) != 5 || done.Results[4].Seed != 4 || done.Results[4].Place != 5 {
		t.Fatal(done.Results, err)
	}
}
