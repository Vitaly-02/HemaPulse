package httpapi

import (
	"embed"
	"encoding/json"
	"net/http"

	"github.com/Vitaly-02/HemaPulse/internal/bout"
	"github.com/Vitaly-02/HemaPulse/internal/competition"
)

//go:embed web/*
var assets embed.FS

func Router(store *bout.Store) http.Handler {
	mux := http.NewServeMux()
	registerBouts(mux, store)
	registerEvents(mux, store)
	registerLive(mux, store)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /api/v1/preview", func(w http.ResponseWriter, r *http.Request) {
		var input competition.Settings
		if !decode(w, r, &input) {
			return
		}
		plan, err := competition.Preview(input)
		if err != nil {
			respond(w, 422, map[string]string{"error": err.Error()})
			return
		}
		respond(w, 200, plan)
	})
	mux.Handle("GET /", http.FileServerFS(assets))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		body, _ := assets.ReadFile("web/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(body)
	})
	return mux
}

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
