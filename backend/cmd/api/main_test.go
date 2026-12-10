package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var apiBinPath string

func TestMain(m *testing.M) {
	tmpDir, err := os.MkdirTemp("", "eduoj-api-test-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create temp dir: %v\n", err)
		os.Exit(1)
	}
	defer os.RemoveAll(tmpDir)

	binName := "eduoj-api"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	apiBinPath = filepath.Join(tmpDir, binName)

	build := exec.Command("go", "build", "-o", apiBinPath, ".")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build eduoj-api: %v\n%s\n", err, out)
		os.Exit(1)
	}

	os.Exit(m.Run())
}

func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("allocate free port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func startAPIServer(t *testing.T) (baseURL string, stop func()) {
	t.Helper()
	addr := freeLoopbackAddr(t)
	cmd := exec.Command(apiBinPath, "-listen", addr)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start eduoj-api: %v", err)
	}

	stop = func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}
	t.Cleanup(stop)

	baseURL = "http://" + addr
	client := &http.Client{Timeout: 500 * time.Millisecond}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(baseURL + "/api/v1/healthz")
		if err == nil {
			_ = resp.Body.Close()
			return baseURL, stop
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("eduoj-api did not become ready on %s within 5s", addr)
	return "", stop
}

func TestDefaultListenFlagIsLoopback(t *testing.T) {
	cmd := exec.Command(apiBinPath, "-h")
	out, _ := cmd.CombinedOutput()
	if !strings.Contains(string(out), "127.0.0.1:8080") {
		t.Fatalf("expected default -listen flag to bind loopback 127.0.0.1:8080, got help:\n%s", out)
	}
}

func TestHealthzContractAndHTTPMethods(t *testing.T) {
	baseURL, _ := startAPIServer(t)
	expectedHost, err := os.Hostname()
	if err != nil {
		t.Fatalf("os.Hostname: %v", err)
	}

	client := &http.Client{Timeout: 2 * time.Second}

	t.Run("GET /api/v1/healthz returns 200 JSON with no-store", func(t *testing.T) {
		resp, err := client.Get(baseURL + "/api/v1/healthz")
		if err != nil {
			t.Fatalf("GET healthz: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("Cache-Control = %q, want %q", got, "no-store")
		}
		if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
			t.Errorf("Content-Type = %q, want prefix application/json", got)
		}

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		var payload struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Data    struct {
				Service string `json:"service"`
				Node    string `json:"node"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("unmarshal body %q: %v", body, err)
		}
		if payload.Code != 0 {
			t.Errorf("code = %d, want 0", payload.Code)
		}
		if payload.Message != "ok" {
			t.Errorf("message = %q, want %q", payload.Message, "ok")
		}
		if payload.Data.Service != "eduoj-api" {
			t.Errorf("data.service = %q, want %q", payload.Data.Service, "eduoj-api")
		}
		if payload.Data.Node != expectedHost {
			t.Errorf("data.node = %q, want %q", payload.Data.Node, expectedHost)
		}
	})

	t.Run("POST /api/v1/healthz returns 405 Method Not Allowed", func(t *testing.T) {
		resp, err := client.Post(baseURL+"/api/v1/healthz", "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatalf("POST healthz: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusMethodNotAllowed)
		}
		if allow := resp.Header.Get("Allow"); !strings.Contains(allow, "GET") {
			t.Errorf("Allow = %q, want to include GET", allow)
		}
	})

	t.Run("GET unknown path returns 404 Not Found", func(t *testing.T) {
		resp, err := client.Get(baseURL + "/api/v1/does-not-exist")
		if err != nil {
			t.Fatalf("GET unknown path: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusNotFound)
		}
	})
}
