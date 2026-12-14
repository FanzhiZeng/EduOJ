package judge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckerConcurrentBuilds(t *testing.T) {
	var builds atomic.Int32
	started, unblock := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := builds.Add(1)
		if n == 1 {
			close(started)
			<-unblock
		}
		fmt.Fprintf(w, `[{"status":"Accepted","fileIds":{"main":"program%d"}}]`, n)
	}))
	defer srv.Close()
	defer func() {
		select {
		case <-unblock:
		default:
			close(unblock)
		}
	}()
	worker := Worker{Checkers: &CheckerCache{}, Sandbox: Sandbox{URL: srv.URL, Client: srv.Client()}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	run := func(ctx context.Context, code string) <-chan error {
		result := make(chan error, 1)
		go func() {
			_, release, err := worker.acquireChecker(ctx, code)
			if err == nil {
				release(false)
			}
			result <- err
		}()
		return result
	}
	first := run(ctx, "slow")
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	second := run(ctx, "slow")
	waiter, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	select {
	case err := <-run(waiter, "slow"):
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("stuck waiting on global lock")
	}
	select {
	case err := <-run(ctx, "fast"):
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("unrelated build blocked")
	}
	close(unblock)
	for _, result := range []<-chan error{first, second} {
		if err := <-result; err != nil {
			t.Fatal(err)
		}
	}
	if builds.Load() != 2 {
		t.Fatalf("expected one compile per digest, got %d", builds.Load())
	}
}
