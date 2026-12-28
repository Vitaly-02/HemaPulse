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
	mux.HandleFunc("POST /api/v1/events/{id}/matches/{number}", func(w http.ResponseWriter, r *http.Request) {
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			boutError(w, bout.ErrDenied)
			return
		}
		number, err := strconv.Atoi(r.PathValue("number"))
		if err != nil {
			respond(w, 400, map[string]string{"error": "Проверьте номер встречи."})
			return
		}
		id, err := store.OpenMatch(r.PathValue("id"), key, number)
		if err != nil {
			boutError(w, err)
			return
		}
		respond(w, 200, map[string]string{"id": id})
	})
}
