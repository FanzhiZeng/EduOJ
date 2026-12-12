package judge

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestSandboxPrepare_CompileCommandsAndCacheCleanup(t *testing.T) {
	var mu sync.Mutex
	var lastArgs []string
	var lastCopyOutCached []string
	var deletedPaths []string
	var authHeaders []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		authHeaders = append(authHeaders, r.Header.Get("Authorization"))
		mu.Unlock()
		if r.Method == http.MethodDelete {
			mu.Lock()
			deletedPaths = append(deletedPaths, r.URL.Path)
			mu.Unlock()
			if strings.HasSuffix(r.URL.Path, "/missing") {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/boom") {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		var req struct {
			Cmd []struct {
				CPU           int64    `json:"cpuLimit"`
				Clock         int64    `json:"clockLimit"`
				Args          []string `json:"args"`
				CopyOutCached []string `json:"copyOutCached"`
			} `json:"cmd"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode compile req: %v", err)
			return
		}
		if len(req.Cmd) != 1 || req.Cmd[0].CPU != int64(10*time.Second) || req.Cmd[0].Clock != int64(15*time.Second) {
			t.Error("expected 10s CPU and 15s wall time")
			return
		}
		mu.Lock()
		lastArgs = req.Cmd[0].Args
		lastCopyOutCached = req.Cmd[0].CopyOutCached
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"status": "Accepted", "fileIds": map[string]string{"main": "fid-123"}},
		})
	}))
	defer srv.Close()

	sb := Sandbox{URL: srv.URL + "/run", Client: srv.Client(), Token: "secret-tok"}

	p, err := sb.prepare(context.Background(), "c", "int main(){return 0;}")
	if err != nil {
		t.Fatalf("prepare c: %v", err)
	}
	if p.fileID != "fid-123" || len(p.args) != 1 || p.args[0] != "./main" {
		t.Fatalf("unexpected c program: %+v", p)
	}
	if !strings.Contains(strings.Join(lastArgs, " "), "/usr/bin/gcc -O2 -std=c17 -Wall main.c -o main -lm") {
		t.Fatalf("unexpected gcc args: %v", lastArgs)
	}
	if len(lastCopyOutCached) != 1 || lastCopyOutCached[0] != "main?" {
		t.Fatalf("expected copyOutCached=[main?], got %v", lastCopyOutCached)
	}

	p, err = sb.prepare(context.Background(), "cpp", "int main(){return 0;}")
	if err != nil {
		t.Fatalf("prepare cpp: %v", err)
	}
	if !strings.Contains(strings.Join(lastArgs, " "), "/usr/bin/g++ -O2 -std=c++17 -Wall main.cpp -o main") {
		t.Fatalf("unexpected g++ args: %v", lastArgs)
	}

	p, err = sb.prepare(context.Background(), "python3", "print(1)")
	if err != nil {
		t.Fatalf("prepare python3: %v", err)
	}
	if p.fileID != "" || len(lastCopyOutCached) != 0 || !strings.Contains(strings.Join(lastArgs, " "), "py_compile") {
		t.Fatalf("unexpected python3 prepare: prog=%+v args=%v cached=%v", p, lastArgs, lastCopyOutCached)
	}

	if err := sb.release("fid-123"); err != nil {
		t.Fatalf("release ok: %v", err)
	}
	if err := sb.release("missing"); err != nil {
		t.Fatalf("release 404 should succeed: %v", err)
	}
	if err := sb.release("boom"); err == nil {
		t.Fatal("release 500 should fail")
	}
	if len(deletedPaths) != 3 || deletedPaths[0] != "/file/fid-123" {
		t.Fatalf("unexpected deleted paths: %v", deletedPaths)
	}
	for _, h := range authHeaders {
		if h != "Bearer secret-tok" {
			t.Fatalf("unexpected Authorization header: %q", h)
		}
	}
}

func TestSandboxPrepare_CEAndSEAndFailedCompileCacheCleanup(t *testing.T) {
	t.Run("CE_strips_nul_truncates_utf8_and_releases_stale_file_id", func(t *testing.T) {
		var released string
		longErr := "err\x00:" + strings.Repeat("错", 30000)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodDelete {
				released = r.URL.Path
				w.WriteHeader(http.StatusOK)
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"status":  "Nonzero Exit Status",
					"files":   map[string]string{"stderr": longErr},
					"fileIds": map[string]string{"main": "stale-bin"},
				},
			})
		}))
		defer srv.Close()

		sb := Sandbox{URL: srv.URL + "/run", Client: srv.Client(), Token: "tok"}
		_, err := sb.prepare(context.Background(), "cpp", "broken")
		var prep *preparationFailure
		if !errors.As(err, &prep) || prep.status != "CE" {
			t.Fatalf("expected CE preparationFailure, got %v", err)
		}
		if strings.ContainsRune(prep.message, 0) || len(prep.message) > 65536 || !utf8.ValidString(prep.message) {
			t.Fatalf("invalid diagnostic: len=%d validUTF8=%v", len(prep.message), utf8.ValidString(prep.message))
		}
		if released != "/file/stale-bin" {
			t.Fatalf("expected stale binary released at /file/stale-bin, got %q", released)
		}
	})

	t.Run("CE_fallback_when_stderr_empty", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"status": "Time Limit Exceeded", "files": map[string]string{"stderr": ""}},
			})
		}))
		defer srv.Close()
		sb := Sandbox{URL: srv.URL + "/run", Client: srv.Client(), Token: "tok"}
		_, err := sb.prepare(context.Background(), "c", "code")
		var prep *preparationFailure
		if !errors.As(err, &prep) || prep.status != "CE" || !strings.Contains(prep.message, "Time Limit Exceeded") {
			t.Fatalf("expected fallback CE diagnostic, got %v", err)
		}
	})

	t.Run("transient_503_remains_errSandboxUnavailable_not_CE_or_SE", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer srv.Close()
		sb := Sandbox{URL: srv.URL + "/run", Client: srv.Client(), Token: "tok"}
		_, err := sb.prepare(context.Background(), "c", "int main(){}")
		var prep *preparationFailure
		if !errors.Is(err, errSandboxUnavailable) || errors.As(err, &prep) {
			t.Fatalf("expected errSandboxUnavailable without preparationFailure, got %v", err)
		}
	})

	t.Run("401_missing_binary_and_unknown_lang_map_to_SE", func(t *testing.T) {
		srv401 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer srv401.Close()
		sb := Sandbox{URL: srv401.URL + "/run", Client: srv401.Client(), Token: "bad"}
		_, err := sb.prepare(context.Background(), "c", "int main(){}")
		var prep *preparationFailure
		if !errors.As(err, &prep) || prep.status != "SE" {
			t.Fatalf("401 should produce SE preparationFailure, got %v", err)
		}

		srvNoBin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode([]map[string]any{{"status": "Accepted"}})
		}))
		defer srvNoBin.Close()
		sb2 := Sandbox{URL: srvNoBin.URL + "/run", Client: srvNoBin.Client(), Token: "tok"}
		_, err = sb2.prepare(context.Background(), "cpp", "int main(){}")
		if !errors.As(err, &prep) || prep.status != "SE" {
			t.Fatalf("missing binary should produce SE, got %v", err)
		}

		_, err = sb2.prepare(context.Background(), "rust", "fn main(){}")
		if !errors.As(err, &prep) || prep.status != "SE" {
			t.Fatalf("unknown lang should produce SE, got %v", err)
		}
	})
}
