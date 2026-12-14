package judge

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"eduoj.local/backend/internal/checker"
	"eduoj.local/backend/internal/teaching"
)

func TestCheckerCacheAndVerdicts(t *testing.T) {
	var builds atomic.Int32
	var deletes atomic.Int32
	type outcome struct {
		status string
		exit   int
		want   string
	}
	cases := []outcome{
		{"Accepted", 0, "AC"}, {"Nonzero Exit Status", 1, "WA"}, {"Non Zero Exit Status", 2, "WA"},
		{"Nonzero Exit Status", 3, "SE"}, {"Nonzero Exit Status", 42, "SE"}, {"Signalled", 1, "SE"},
		{"Time Limit Exceeded", 1, "SE"}, {"Memory Limit Exceeded", 2, "SE"}, {"Output Limit Exceeded", 1, "SE"},
	}
	var pos atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			deletes.Add(1)
			return
		}
		var req struct {
			Cmd []struct {
				Args                   []string
				CopyIn                 map[string]map[string]string
				MemoryLimit, ProcLimit int
				ClockLimit             int64
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Cmd) != 1 {
			t.Error("bad command")
			w.WriteHeader(400)
			return
		}
		cmd := req.Cmd[0]
		if cmd.Args[0] == "/usr/bin/g++" {
			if cmd.CopyIn["testlib.h"]["content"] != checker.Header || cmd.CopyIn["checker.cpp"]["content"] == "" {
				t.Error("missing compiler input")
			}
			fmt.Fprintf(w, `[{"status":"Accepted","fileIds":{"main":"cached%d"}}]`, builds.Add(1))
			return
		}
		if fmt.Sprint(cmd.Args) != "[./main input output answer]" || cmd.CopyIn["input"]["content"] != "10" || cmd.CopyIn["output"]["content"] != "4 6" || cmd.CopyIn["answer"]["content"] != "3 7" || len(cmd.CopyIn) != 4 || cmd.CopyIn["main"]["fileId"] != "cached1" || cmd.MemoryLimit != 256<<20 || cmd.ProcLimit != 1 || cmd.ClockLimit != 4000000000 {
			t.Error("bad checker envelope")
		}
		v := cases[int(pos.Add(1))-1]
		fmt.Fprintf(w, `[{"status":%q,"exitStatus":%d,"files":{"stderr":"secret answer","stdout":"secret"}}]`, v.status, v.exit)
	}))
	defer server.Close()
	w := Worker{Sandbox: Sandbox{URL: server.URL + "/run", Client: server.Client()}, Checkers: &CheckerCache{}}
	ctx := context.Background()
	p, release, err := w.acquireChecker(ctx, checker.Default)
	if err != nil {
		t.Fatal(err)
	}
	_, second, err := w.acquireChecker(ctx, checker.Default)
	if err != nil || builds.Load() != 1 {
		t.Fatal("cache miss", err)
	}
	for _, tc := range cases {
		got, err := w.Sandbox.runChecker(ctx, p, "10", "4 6", "3 7")
		if err != nil || got != tc.want {
			t.Fatalf("%+v => %s %v", tc, got, err)
		}
	}
	release(true)
	if deletes.Load() != 0 {
		t.Fatal("removed a referenced checker")
	}
	second(false)
	if deletes.Load() != 1 {
		t.Fatal("stale checker not released")
	}
	for _, src := range []string{checker.Default, "int main(){}"} {
		_, end, err := w.acquireChecker(ctx, src)
		if err != nil {
			t.Fatal(err)
		}
		end(false)
	}
	if builds.Load() != 3 {
		t.Fatal("stale or changed cache entry reused")
	}
}

func TestCheckerDoesNotMaskStudentErrors(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"status":"Time Limit Exceeded","time":500000000,"memory":2048}]`)
	}))
	defer s.Close()
	sb := Sandbox{URL: s.URL, Client: s.Client()}
	got, err := sb.runChecked(context.Background(), teaching.Claim{TimeLimitMS: 500}, 1, pythonProgram(""), "", "", func(string, string, string) (string, error) { t.Fatal("checker ran on TLE"); return "AC", nil })
	if err != nil || got.Status != "TLE" || got.TimeMS != 500 || got.MemoryKB != 2 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestCheckerLive(t *testing.T) {
	file := os.Getenv("EDUOJ_TEST_JUDGE_TOKEN_FILE")
	if file == "" {
		t.Skip("requires an isolated test-m2a.sh judge socket")
	}
	token, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", os.Getenv("EDUOJ_TEST_SOCKET_DIR")+"/judge.sock")
	}}
	defer tr.CloseIdleConnections()
	ctx := context.Background()
	worker := Worker{Sandbox: Sandbox{URL: "http://localhost/run", Token: strings.TrimSpace(string(token)), Client: &http.Client{Transport: tr}}, Checkers: &CheckerCache{}}
	type pair struct{ actual, expected, want string }
	check := func(code string, cases []pair) {
		t.Helper()
		compiled, end, err := worker.acquireChecker(ctx, code)
		if err != nil {
			t.Fatal(err)
		}
		defer end(true)
		for _, test := range cases {
			got, err := worker.Sandbox.runChecker(ctx, compiled, "10\n", test.actual, test.expected)
			if err != nil || got != test.want {
				t.Fatalf("checker %q expected %s got %s %v", test.actual, test.want, got, err)
			}
		}
	}
	check(checker.Default, []pair{{"1 2  \t\r\n3\n\n", "1 2\n3", "AC"}, {" 42", "42", "WA"}, {"1  2", "1 2", "WA"}, {"1\n\n2", "1\n2", "WA"}, {"", "\n", "AC"}, {"42\r", "42", "WA"}})
	for _, tpl := range checker.Templates()[1:] {
		t.Run(tpl.File, func(t *testing.T) {
			if tpl.File == "wcmp.cpp" {
				check(tpl.Code, []pair{{" 1\n2\t3", "1  2 3", "AC"}, {"a B", "a b", "WA"}, {"01", "1", "WA"}, {"1", "1 2", "WA"}, {"1 2 3", "1 2", "WA"}})
				return
			}
			eps := map[string]string{"rcmp4.cpp": "4", "rcmp6.cpp": "6", "rcmp9.cpp": "9"}[tpl.File]
			check(tpl.Code, []pair{{"1e-" + eps, "0", "AC"}, {"-2e-" + eps, "0", "WA"}, {"10 -2.5e0\n+3", "1e1 -2.500 3", "AC"},
				{"1000000000", "1000000000.5", "AC"}, {"1 2", "1", "WA"}, {"1", "1 2", "WA"}, {"nan", "1", "WA"}, {"inf", "1", "WA"}, {"1e99999", "1", "WA"}, {"12x", "12", "WA"}, {"1", "oops", "SE"}})
		})
	}
	check(`#include "testlib.h"
 int main(int argc,char** argv){
 registerTestlibCmd(argc,argv);
 int n=inf.readInt(),x=ouf.readInt(0,n),y=ouf.readInt(0,n);
 if(x!=n-y) quitf(_wa,"sum");
 quitf(_ok,"yes");
 }`, []pair{{"4 6", "3 7", "AC"}, {"3 6", "3 7", "WA"}, {"4 6 1", "3 7", "WA"}, {"bad", "3 7", "WA"}})
}
