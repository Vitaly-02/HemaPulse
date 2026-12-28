package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Vitaly-02/HemaPulse/internal/bout"
)

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
	if err != nil || json.Unmarshal(data, target) != nil {
		respond(w, 400, map[string]string{"error": "Проверьте формат запроса."})
		return false
	}
	return true
}

func boutError(w http.ResponseWriter, err error) {
	status := 422
	switch {
	case errors.Is(err, os.ErrNotExist):
		status = 404
		err = errors.New("Бой не найден.")
	case errors.Is(err, bout.ErrDenied):
		status = 403
	case errors.Is(err, bout.ErrConflict), errors.Is(err, bout.ErrFinished):
		status = 409
	case errors.Is(err, bout.ErrStorage):
		log.Printf("bout storage: %v", err)
		status = 500
		err = errors.New("Не удалось прочитать или сохранить протокол.")
	}
	respond(w, status, map[string]string{"error": err.Error()})
}

func registerBouts(mux *http.ServeMux, store *bout.Store) {
	mux.HandleFunc("POST /api/v1/bouts", func(w http.ResponseWriter, r *http.Request) {
		var input bout.Setup
		if !decode(w, r, &input) {
			return
		}
		id, key, state, err := store.Create(input)
		if err != nil {
			boutError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		respond(w, 201, map[string]any{"id": id, "key": key, "state": state})
	})
	mux.HandleFunc("POST /api/v1/bouts/{id}/commands", func(w http.ResponseWriter, r *http.Request) {
		var command bout.Command
		if !decode(w, r, &command) {
			return
		}
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			boutError(w, bout.ErrDenied)
			return
		}
		state, err := store.Update(r.PathValue("id"), key, command)
		if err != nil {
			boutError(w, err)
			return
		}
		respond(w, 200, state)
	})
	// Wait within the server's write timeout. Every response is a full snapshot.
	mux.HandleFunc("GET /api/v1/bouts/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		id := r.PathValue("id")
		state, changed, err := store.Read(id)
		if err != nil {
			boutError(w, err)
			return
		}
		if r.URL.Query().Get("after") == strconv.Itoa(state.Version) {
			select {
			case <-r.Context().Done():
				return
			case <-changed:
			case <-time.After(8 * time.Second):
			}
			state, _, err = store.Read(id)
			if err != nil {
				boutError(w, err)
				return
			}
		}
		respond(w, 200, state)
	})
}
