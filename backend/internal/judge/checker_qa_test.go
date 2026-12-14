package judge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"eduoj.local/backend/internal/teaching"
)

func TestCheckerHandleInvalidationAndRestartRetryQA(t *testing.T) {
	var builds atomic.Int32
	var deletes atomic.Int32
	var runs atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deletes.Add(1)
			w.WriteHeader(200)
			return
		}
		var req struct {
			Cmd []struct {
				Args   []string
				CopyIn map[string]map[string]string
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Cmd) != 1 {
			w.WriteHeader(400)
			return
		}
		cmd := req.Cmd[0]
		if cmd.Args[0] == "/usr/bin/g++" {
			id := fmt.Sprintf("bin%d", builds.Add(1))
			fmt.Fprintf(w, `[{"status":"Accepted","fileIds":{"main":%q}}]`, id)
			return
		}
		n := runs.Add(1)
		// First checker execution simulates a stale handle after go-judge restart.
		if n == 1 && cmd.CopyIn["main"]["fileId"] == "bin1" {
			fmt.Fprint(w, `[{"status":"File Error","exitStatus":0}]`)
			return
		}
		if cmd.CopyIn["main"]["fileId"] != "bin2" {
			t.Errorf("expected recompiled handle bin2, got %s", cmd.CopyIn["main"]["fileId"])
		}
		fmt.Fprint(w, `[{"status":"Accepted","exitStatus":0,"files":{"stdout":"secret","stderr":"secret"}}]`)
	}))
	defer server.Close()

	w := Worker{
		Sandbox:  Sandbox{URL: server.URL + "/run", Client: server.Client()},
		Checkers: &CheckerCache{},
	}
	ctx := context.Background()
	const code = "int main(){return 0;}"
	compiled, release, err := w.acquireChecker(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	retried := false
	check := func(in, actual, out string) (string, error) {
		status, err := w.Sandbox.runChecker(ctx, compiled, in, actual, out)
		if err == nil || retried {
			return status, err
		}
		retried = true
		release(true)
		compiled, release, err = w.acquireChecker(ctx, code)
		if err != nil {
			return "SE", err
		}
		return w.Sandbox.runChecker(ctx, compiled, in, actual, out)
	}

	got, err := check("10", "4 6", "3 7")
	if err != nil || got != "AC" {
		t.Fatalf("expected AC after handle invalidation retry, got %s (%v)", got, err)
	}
	if builds.Load() != 2 || deletes.Load() != 1 {
		t.Fatalf("expected 2 builds and 1 stale delete, got builds=%d deletes=%d", builds.Load(), deletes.Load())
	}
	release(false)
}

func TestCheckerCacheCapacityAndReferencedEvictionQA(t *testing.T) {
	var builds atomic.Int32
	var deletes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deletes.Add(1)
			w.WriteHeader(200)
			return
		}
		fmt.Fprintf(w, `[{"status":"Accepted","fileIds":{"main":"c%d"}}]`, builds.Add(1))
	}))
	defer server.Close()

	w := Worker{
		Sandbox:  Sandbox{URL: server.URL + "/run", Client: server.Client()},
		Checkers: &CheckerCache{},
	}
	ctx := context.Background()

	// Fill 32 cached unreferenced entries; adding #33 must evict 1 and keep len <= 32.
	for i := 0; i < 33; i++ {
		_, rel, err := w.acquireChecker(ctx, fmt.Sprintf("int main(){return %d;}", i))
		if err != nil {
			t.Fatal(err)
		}
		rel(false)
	}
	if deletes.Load() != 1 || len(w.Checkers.entries) != 32 {
		t.Fatalf("expected 1 eviction and 32 cached entries, got deletes=%d len=%d", deletes.Load(), len(w.Checkers.entries))
	}

	// Hold 32 active references; entry #33 must be retired and deleted on release without evicting active handles.
	activeCache := &CheckerCache{}
	w.Checkers = activeCache
	deletes.Store(0)
	releases := make([]func(bool), 0, 32)
	for i := 0; i < 32; i++ {
		_, rel, err := w.acquireChecker(ctx, fmt.Sprintf("int main(){return %d;}", 100+i))
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, rel)
	}
	_, overflowRel, err := w.acquireChecker(ctx, "int main(){return 999;}")
	if err != nil {
		t.Fatal(err)
	}
	if deletes.Load() != 0 {
		t.Fatalf("must not evict active handles, got deletes=%d", deletes.Load())
	}
	overflowRel(false)
	if deletes.Load() != 1 {
		t.Fatalf("retired overflow checker must delete on release, got deletes=%d", deletes.Load())
	}
	for _, rel := range releases {
		rel(false)
	}
}

func TestCheckerNeverMasksStudentNonAcceptedStatusesAndHidesOutputsQA(t *testing.T) {
	nonAccepted := []struct {
		sandboxStatus string
		wantVerdict   string
	}{
		{"Nonzero Exit Status", "RE"},
		{"Signalled", "RE"},
		{"Memory Limit Exceeded", "MLE"},
		{"Output Limit Exceeded", "OLE"},
		{"Time Limit Exceeded", "TLE"},
	}
	for _, tc := range nonAccepted {
		t.Run(tc.sandboxStatus, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `[{"status":%q,"time":1000000,"memory":4096}]`, tc.sandboxStatus)
			}))
			defer s.Close()
			sb := Sandbox{URL: s.URL, Client: s.Client()}
			got, err := sb.runChecked(context.Background(), teaching.Claim{TimeLimitMS: 500, MemoryLimitMB: 64}, 1, pythonProgram("x"), "1", "1", func(string, string, string) (string, error) {
				t.Fatal("checker must not run when student program did not exit Accepted")
				return "AC", nil
			})
			if err != nil || got.Status != tc.wantVerdict {
				t.Fatalf("got %+v (%v) want %s", got, err, tc.wantVerdict)
			}
		})
	}

	// Ensure checker stdout/stderr with sensitive answers never leaks in returned verdict or error.
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"status":"Nonzero Exit Status","exitStatus":3,"files":{"stdout":"TOP_SECRET_ANS","stderr":"TOP_SECRET_ERR"}}]`)
	}))
	defer s.Close()
	sb := Sandbox{URL: s.URL, Client: s.Client()}
	verdict, err := sb.runChecker(context.Background(), program{files: map[string]any{"main": map[string]string{"fileId": "x"}}}, "in", "out", "ans")
	if err != nil || verdict != "SE" {
		t.Fatalf("expected exit 3 -> SE nil, got %s (%v)", verdict, err)
	}
	if err != nil && (strings.Contains(err.Error(), "TOP_SECRET") || strings.Contains(verdict, "TOP_SECRET")) {
		t.Fatal("checker output leaked")
	}
}
