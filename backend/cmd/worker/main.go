package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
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
	cases := os.Getenv("EDUOJ_TESTCASE_DIR")
	if cases == "" {
		cases = "/mnt/eduoj/testcases"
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
	worker := judge.Worker{DB: services.Database(), Cache: services.Cache(), Cases: root.FS(), Node: node,
		Sandbox: judge.Sandbox{Token: token, Client: &http.Client{Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}}
	worker.Serve(ctx)
}
