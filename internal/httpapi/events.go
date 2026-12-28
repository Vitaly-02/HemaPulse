package httpapi

import (
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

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

func ringNumber(w http.ResponseWriter, r *http.Request) (int, bool) {
	ring, err := strconv.Atoi(r.PathValue("ring"))
	if err != nil || ring < 1 {
		respond(w, 400, map[string]string{"error": "Проверьте номер ристалища."})
		return 0, false
	}
	return ring, true
}

func registerEvents(mux *http.ServeMux, store *bout.Store) {
	// A permanent, read-only display follows a station without fetching the entire tournament.
	mux.HandleFunc("GET /api/v1/events/{id}/rings/{ring}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ring, ok := ringNumber(w, r)
		if !ok {
			return
		}
		id := r.PathValue("id")
		board, changed, err := store.Display(id, ring)
		if err != nil {
			boutError(w, err)
			return
		}
		version := 0
		if board.State != nil {
			version = board.State.Version
		}
		if r.URL.Query().Get("after") == strconv.Itoa(board.Number)+":"+strconv.Itoa(version) {
			select {
			case <-r.Context().Done():
				return
			case <-changed.Protocol:
			case <-changed.Assignment:
			case <-time.After(8 * time.Second):
			}
			board, _, err = store.Display(id, ring)
			if err != nil {
				boutError(w, err)
				return
			}
		}
		respond(w, 200, board)
	})
	mux.HandleFunc("POST /api/v1/events/{id}/rings/{ring}/desk", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ring, ok := ringNumber(w, r)
		if !ok {
			return
		}
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			boutError(w, bout.ErrDenied)
			return
		}
		var input struct {
			Enabled *bool `json:"enabled"`
		}
		if !decode(w, r, &input) {
			return
		}
		if input.Enabled == nil {
			respond(w, 400, map[string]string{"error": "Укажите действие для пульта."})
			return
		}
		token, err := store.SetDesk(r.PathValue("id"), key, ring, *input.Enabled)
		if err != nil {
			boutError(w, err)
			return
		}
		respond(w, 200, map[string]string{"token": token})
	})
	mux.HandleFunc("POST /api/v1/events/{id}/rings/{ring}/commands", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ring, ok := ringNumber(w, r)
		if !ok {
			return
		}
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			boutError(w, bout.ErrDenied)
			return
		}
		var command struct {
			Number int `json:"number"`
			bout.Command
		}
		if !decode(w, r, &command) {
			return
		}
		state, err := store.DeskCommand(r.PathValue("id"), key, ring, command.Number, command.Command)
		if err != nil {
			boutError(w, err)
			return
		}
		respond(w, 200, state)
	})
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
		var requested int
		if r.ContentLength != 0 {
			var input struct {
				competition.Pair
				Ring int `json:"ring"`
			}
			if !decode(w, r, &input) {
				return
			}
			expected = &input.Pair
			requested = input.Ring
		}
		id, ring, err := store.Dispatch(r.PathValue("id"), key, number, expected, requested)
		if err != nil {
			boutError(w, err)
			return
		}
		respond(w, 200, map[string]any{"id": id, "ring": ring})
	})
}
