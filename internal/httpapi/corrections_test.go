package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Vitaly-02/HemaPulse/internal/bout"
	"github.com/Vitaly-02/HemaPulse/internal/competition"
)

func TestJudgeReviewEndpoints(t *testing.T) {
	store, err := bout.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	input := competition.Entry{Title: "Сабля", Names: strings.Fields("А Б В Г"), Seconds: 70, Settings: competition.Settings{Participants: 4, Format: "round", Seeding: "snake", Quota: "auto"}}
	id, key, err := store.CreateEvent(input)
	if err != nil {
		t.Fatal(err)
	}
	protocol, err := store.OpenMatch(id, key, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Update(protocol, key, bout.Command{Version: 1, Action: "finish"}); err != nil {
		t.Fatal(err)
	}
	handler := Router(store)
	path := "/api/v1/events/" + id
	edits := path + "/matches/1/corrections"
	call := func(method, path, token, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	for _, token := range []string{"", "wrong"} {
		call("GET", edits, token, "", 403)
		call("POST", edits, token, "{}", 403)
	}
	call("POST", path+"/matches/0/corrections", key, "{}", 400)
	call("POST", edits, key, `{"version":2,"red":2,"reason":"Ошибка","official":"А"}`, 422)
	body := `{"version":2,"red":0,"blue":3,"official":"Иван Петров","reason":"Проверка видеоповтора","confirm":%q}`
	raw := call("POST", edits, key, fmt.Sprintf(body, ""), 200)
	var review bout.Review
	if err = json.Unmarshal([]byte(raw), &review); err != nil || review.Confirm == "" || review.Saved {
		t.Fatal(raw)
	}
	submit := fmt.Sprintf(body, review.Confirm)
	if !strings.Contains(call("POST", edits, key, submit, 200), `"saved":true`) {
		t.Fatal("not saved")
	}
	call("POST", edits, key, submit, 409)
	private := call("GET", edits, key, "", 200)
	if !strings.Contains(private, "Проверка видеоповтора") || !strings.Contains(private, "Иван Петров") {
		t.Fatal(private)
	}
	for _, target := range []string{path, "/api/v1/bouts/" + protocol} {
		snapshot := call("GET", target, "", "", 200)
		for _, secret := range []string{key, "Иван Петров", "Проверка видеоповтора", review.Confirm} {
			if strings.Contains(snapshot, secret) {
				t.Fatal("private audit data in public snapshot")
			}
		}
		if !strings.Contains(snapshot, `"revisions":1`) || !strings.Contains(snapshot, `"blueScore":3`) {
			t.Fatal(snapshot)
		}
	}
}
