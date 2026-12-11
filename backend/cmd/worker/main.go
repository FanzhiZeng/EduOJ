package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"

	"eduoj.local/backend/internal/judge"
	"eduoj.local/backend/internal/storage"
)

func main() {
	version := flag.Bool("version", false, "print the worker milestone")
	serve := flag.Bool("serve", false, "claim and grade Python submissions")
	flag.Parse()
	if *version {
		fmt.Println("eduoj-worker M2a")
		return
	}
	if !*serve {
		fmt.Fprintln(os.Stderr, "eduoj-worker: use -serve to grade or -version to verify the build")
		os.Exit(2)
	}
	services, err := storage.OpenHealth()
	if err != nil || services == nil {
		log.Fatal("worker requires PostgreSQL and Redis configuration")
	}
	defer services.Close()
	token := os.Getenv("EDUOJ_JUDGE_TOKEN")
	if token == "" {
		log.Fatal("EDUOJ_JUDGE_TOKEN is required")
	}
	dir := os.Getenv("EDUOJ_STORAGE_DIR")
	if dir == "" {
		log.Fatal("EDUOJ_STORAGE_DIR is required")
	}
	cases := filepath.Join(dir, "testcases")
	judgeURL, err := url.Parse(os.Getenv("EDUOJ_JUDGE_URL"))
	if err != nil || judgeURL.Host == "" || (judgeURL.Scheme != "http" && judgeURL.Scheme != "https") {
		log.Fatal("EDUOJ_JUDGE_URL must be an HTTP(S) URL")
	}
	concurrency, err := strconv.Atoi(os.Getenv("EDUOJ_WORKER_CONCURRENCY"))
	if err != nil || concurrency < 1 || concurrency > 32 {
		log.Fatal("EDUOJ_WORKER_CONCURRENCY must be 1 to 32")
	}
	root, err := os.OpenRoot(cases)
	if err != nil {
		log.Fatal(err)
	}
	defer root.Close()
	node, err := os.Hostname()
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	worker := judge.Worker{DB: services.Database(), Cache: services.Cache(), Cases: storage.FileStore{Source: root.FS(), CacheDir: os.Getenv("EDUOJ_CASE_CACHE")}, Node: node,
		Sandbox: judge.Sandbox{URL: judgeURL.JoinPath("run").String(), Token: token, Client: &http.Client{Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}}
	var group sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		group.Add(1)
		go func() { defer group.Done(); worker.Serve(ctx) }()
	}
	group.Wait()
}
