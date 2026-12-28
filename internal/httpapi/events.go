package httpapi

import (
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/Vitaly-02/HemaPulse/internal/bout"
	"github.com/Vitaly-02/HemaPulse/internal/competition"
)

func matchNumber(w http.ResponseWriter, r *http.Request) (int, bool) {
	n, err := strconv.Atoi(r.PathValue("number"))
	if err != nil || n < 1 {
		respond(w, 400, map[string]string{"error": "Проверьте номер встречи."})
		return 0, false
	}
	return n, true
}

func registerEvents(mux *http.ServeMux, store *bout.Store) {
	mux.HandleFunc("POST /api/v1/events", func(w http.ResponseWriter, r *http.Request) {
		var input competition.Entry
		if !decode(w, r, &input) {
			return
		}
		id, key, err := store.CreateEvent(input)
		if err != nil {
			boutError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		respond(w, 201, map[string]string{"id": id, "key": key})
	})
	mux.HandleFunc("GET /api/v1/events/{id}", func(w http.ResponseWriter, r *http.Request) {
		view, err := store.Event(r.PathValue("id"))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				respond(w, 404, map[string]string{"error": "Турнир не найден."})
				return
			}
			boutError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		respond(w, 200, view)
	})
	mux.HandleFunc("POST /api/v1/events/{id}/playoff", func(w http.ResponseWriter, r *http.Request) {
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			boutError(w, bout.ErrDenied)
			return
		}
		var input competition.Approval
		if !decode(w, r, &input) {
			return
		}
		if err := store.ApprovePlayoff(r.PathValue("id"), key, input); err != nil {
			boutError(w, err)
			return
		}
		respond(w, 200, map[string]bool{"approved": true})
	})
	mux.HandleFunc("POST /api/v1/events/{id}/playoff/withdraw", func(w http.ResponseWriter, r *http.Request) {
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			boutError(w, bout.ErrDenied)
			return
		}
		var input competition.Approval
		if !decode(w, r, &input) {
			return
		}
		if err := store.WithdrawPlayoff(r.PathValue("id"), key, input); err != nil {
			boutError(w, err)
			return
		}
		respond(w, 200, map[string]bool{"withdrawn": true})
	})
	mux.HandleFunc("GET /api/v1/events/{id}/matches/{number}/corrections", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			boutError(w, bout.ErrDenied)
			return
		}
		number, ok := matchNumber(w, r)
		if !ok {
			return
		}
		history, err := store.CorrectionLog(r.PathValue("id"), key, number)
		if err != nil {
			boutError(w, err)
			return
		}
		respond(w, 200, map[string]any{"history": history})
	})
	mux.HandleFunc("POST /api/v1/events/{id}/matches/{number}/corrections", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			boutError(w, bout.ErrDenied)
			return
		}
		number, ok := matchNumber(w, r)
		if !ok {
			return
		}
		var edit bout.ScoreEdit
		if !decode(w, r, &edit) {
			return
		}
		review, err := store.ReviewScore(r.PathValue("id"), key, number, edit)
		if err != nil {
			boutError(w, err)
			return
		}
		respond(w, 200, review)
	})
	mux.HandleFunc("POST /api/v1/events/{id}/matches/{number}", func(w http.ResponseWriter, r *http.Request) {
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			boutError(w, bout.ErrDenied)
			return
		}
		number, ok := matchNumber(w, r)
		if !ok {
			return
		}
		var expected *competition.Pair
		if r.ContentLength != 0 {
			var pair competition.Pair
			if !decode(w, r, &pair) {
				return
			}
			expected = &pair
		}
		id, err := store.OpenPair(r.PathValue("id"), key, number, expected)
		if err != nil {
			boutError(w, err)
			return
		}
		respond(w, 200, map[string]string{"id": id})
	})
}
