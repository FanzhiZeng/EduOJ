package main

import (
	"context"
	"eduoj.local/backend/internal/classroomapi"
	"encoding/hex"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"eduoj.local/backend/internal/monitor"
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
	mux := http.NewServeMux()
	mux.Handle("/api/v1/healthz", newHandler(node, health.Check))
	if key := os.Getenv("EDUOJ_JWT_KEY"); key != "" {
		secret, err := hex.DecodeString(key)
		if err != nil || len(secret) != 32 || health == nil {
			log.Fatal("invalid classroom service configuration")
		}
		classroom := classroomapi.Server{DB: health.Database(), Cache: health.Cache(), SigningKey: secret}
		root := os.Getenv("EDUOJ_STORAGE_DIR")
		if root != "" {
			classroom.CaseDirectory = filepath.Join(root, "testcases")
			classroom.Files = storage.Courseware{Directory: filepath.Join(root, "uploads", "courseware")}
		}
		classroom.FileServeMode = os.Getenv("EDUOJ_FILE_SERVE_MODE")
		if classroom.FileServeMode != "" && classroom.FileServeMode != "direct" && classroom.FileServeMode != "x-accel" {
			log.Fatal("invalid EDUOJ_FILE_SERVE_MODE")
		}
		if nodes := os.Getenv("EDUOJ_STATUS_NODES"); nodes != "" {
			classroom.Monitor = monitor.New(classroom.DB, classroom.Cache, node, nodes)
			// Allow the listener to come up before the first loopback probe.
			time.AfterFunc(3*time.Second, func() { classroom.Monitor.Run(context.Background()) })
		}
		mux.Handle("/api/v1/", classroom.Handler())
	}
	server := &http.Server{
		Addr: *listen, Handler: mux,
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second,
	}
	log.Printf("EduOJ API listening on %s", *listen)
	log.Fatal(server.ListenAndServe())
}
