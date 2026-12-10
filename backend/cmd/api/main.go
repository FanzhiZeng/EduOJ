package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"eduoj.local/backend/internal/storage"
)

func newHandler(node string, check func(context.Context) error) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), 800*time.Millisecond)
		defer cancel()
		status, message, code := http.StatusOK, "ok", 0
		if err := check(ctx); err != nil {
			status, message, code = http.StatusServiceUnavailable, err.Error(), 1
		}
		w.WriteHeader(status)
		err := json.NewEncoder(w).Encode(map[string]any{
			"code": code, "message": message,
			"data": map[string]string{"service": "eduoj-api", "node": node},
		})
		if err != nil {
			log.Printf("write health response: %v", err)
		}
	})
	return mux
}

func main() {
	listen := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	flag.Parse()
	node, err := os.Hostname()
	if err != nil {
		log.Fatal(err)
	}
	health, err := storage.OpenHealth()
	if err != nil {
		log.Fatal(err)
	}
	defer health.Close()
	server := &http.Server{
		Addr: *listen, Handler: newHandler(node, health.Check),
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second,
	}
	log.Printf("EduOJ API listening on %s", *listen)
	log.Fatal(server.ListenAndServe())
}
