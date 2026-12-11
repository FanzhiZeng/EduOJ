package judge

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"eduoj.local/backend/internal/teaching"
)

func TestNormalizeOutput(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want bool
	}{
		{name: "exact match", a: "5\n", b: "5\n", want: true},
		{name: "crlf vs lf", a: "1\r\n2\r\n", b: "1\n2", want: true},
		{name: "trailing spaces and tabs per line", a: "1 2  \t\n3 \t \n", b: "1 2\n3\n", want: true},
		{name: "multiple trailing blank lines", a: "42\n\n\n", b: "42\n", want: true},
		{name: "leading whitespace preserved", a: " 42\n", b: "42\n", want: false},
		{name: "internal blank line preserved", a: "1\n\n2\n", b: "1\n2\n", want: false},
		{name: "different numbers", a: "5\n", b: "6\n", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalize(tc.a) == normalize(tc.b); got != tc.want {
				t.Errorf("normalize(%q) == normalize(%q) is %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestSandboxRun_WallClockBudgetAndVerdicts(t *testing.T) {
	t.Run("sets bearer token and wall clock budget max(2*cpu, cpu+2s)", func(t *testing.T) {
		for _, tc := range []struct {
			cpuMS      int
			wantWallNS int64
		}{
			{cpuMS: 1000, wantWallNS: (3 * time.Second).Nanoseconds()},
			{cpuMS: 3000, wantWallNS: (6 * time.Second).Nanoseconds()},
		} {
			var gotAuth string
			var gotCPU, gotWall int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotAuth = r.Header.Get("Authorization")
				var req struct {
					Cmd []struct {
						CPULimit   int64 `json:"cpuLimit"`
						ClockLimit int64 `json:"clockLimit"`
					} `json:"cmd"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Errorf("decode sandbox request: %v", err)
				}
				if len(req.Cmd) == 1 {
					gotCPU = req.Cmd[0].CPULimit
					gotWall = req.Cmd[0].ClockLimit
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`[{"status":"Accepted","files":{"stdout":"5  \t\r\n\r\n"},"time":1200000,"memory":2048}]`))
			}))
			defer srv.Close()

			sb := Sandbox{URL: srv.URL, Client: srv.Client(), Token: "node-secret"}
			res, err := sb.Run(context.Background(), teaching.Claim{TimeLimitMS: tc.cpuMS, MemoryLimitMB: 64}, 1, "print(5)", "", "5\n")
			if err != nil {
				t.Fatalf("Run unexpected error: %v", err)
			}
			if gotAuth != "Bearer node-secret" {
				t.Errorf("Authorization = %q, want Bearer node-secret", gotAuth)
			}
			wantCPU := (time.Duration(tc.cpuMS) * time.Millisecond).Nanoseconds()
			if gotCPU != wantCPU || gotWall != tc.wantWallNS {
				t.Errorf("cpu=%d wall=%d, want cpu=%d wall=%d", gotCPU, gotWall, wantCPU, tc.wantWallNS)
			}
			if res.Status != "AC" || res.TimeMS != 2 || res.MemoryKB != 2 {
				t.Errorf("unexpected result: %+v", res)
			}
		}
	})

	verdictCases := []struct {
		goJudgeStatus string
		stdout        string
		want          string
	}{
		{goJudgeStatus: "Accepted", stdout: "wrong\n", want: "WA"},
		{goJudgeStatus: "Time Limit Exceeded", want: "TLE"},
		{goJudgeStatus: "Memory Limit Exceeded", want: "MLE"},
		{goJudgeStatus: "Output Limit Exceeded", want: "OLE"},
		{goJudgeStatus: "Nonzero Exit Status", want: "RE"},
		{goJudgeStatus: "Signalled", want: "RE"},
		{goJudgeStatus: "Dangerous Syscall", want: "RE"},
	}
	for _, tc := range verdictCases {
		t.Run("maps "+tc.goJudgeStatus+" to "+tc.want, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				payload, _ := json.Marshal([]map[string]any{{
					"status": tc.goJudgeStatus,
					"files":  map[string]string{"stdout": tc.stdout},
					"time":   5000000,
					"memory": 4096,
				}})
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(payload)
			}))
			defer srv.Close()

			sb := Sandbox{URL: srv.URL, Client: srv.Client(), Token: "tok"}
			res, err := sb.Run(context.Background(), teaching.Claim{TimeLimitMS: 1000, MemoryLimitMB: 64}, 2, "print(1)", "", "expected\n")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if res.Status != tc.want || res.Number != 2 {
				t.Errorf("result = %+v, want status %s", res, tc.want)
			}
		})
	}
}

func TestSandboxRun_TransientVsHardErrors(t *testing.T) {
	for _, code := range []int{http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable} {
		t.Run("HTTP transient status marks errSandboxUnavailable", func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
			}))
			defer srv.Close()

			sb := Sandbox{URL: srv.URL, Client: srv.Client(), Token: "tok"}
			_, err := sb.Run(context.Background(), teaching.Claim{TimeLimitMS: 1000, MemoryLimitMB: 64}, 1, "print(1)", "", "1")
			if !errors.Is(err, errSandboxUnavailable) {
				t.Fatalf("HTTP %d error = %v, want errSandboxUnavailable", code, err)
			}
		})
	}

	t.Run("transport failure marks errSandboxUnavailable", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		url := srv.URL
		srv.Close()

		sb := Sandbox{URL: url, Client: srv.Client(), Token: "tok"}
		_, err := sb.Run(context.Background(), teaching.Claim{TimeLimitMS: 1000, MemoryLimitMB: 64}, 1, "print(1)", "", "1")
		if !errors.Is(err, errSandboxUnavailable) {
			t.Fatalf("closed server error = %v, want errSandboxUnavailable", err)
		}
	})

	t.Run("HTTP 401 unauthorized is not transient unavailable", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer srv.Close()

		sb := Sandbox{URL: srv.URL, Client: srv.Client(), Token: "bad"}
		_, err := sb.Run(context.Background(), teaching.Claim{TimeLimitMS: 1000, MemoryLimitMB: 64}, 1, "print(1)", "", "1")
		if err == nil {
			t.Fatal("expected error for HTTP 401")
		}
		if errors.Is(err, errSandboxUnavailable) {
			t.Fatalf("HTTP 401 should not be classified as errSandboxUnavailable: %v", err)
		}
	})
}
