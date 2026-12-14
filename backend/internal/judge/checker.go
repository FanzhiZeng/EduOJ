package judge

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"eduoj.local/backend/internal/checker"
)

// The file identifiers are capabilities local to one go-judge instance.
// Never persist them in PostgreSQL or pass them to the browser.
type CheckerCache struct {
	mu      sync.Mutex
	entries map[string]*compiled
}
type compiled struct {
	program program
	refs    int
	expires time.Time
	retired bool
}

func (w Worker) acquireChecker(ctx context.Context, code string) (program, func(bool), error) {
	cache := w.Checkers
	if cache == nil {
		cache = &CheckerCache{}
	}
	key := string(checker.Digest(code))
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.entries == nil {
		cache.entries = make(map[string]*compiled)
	}
	for k, v := range cache.entries {
		if v.refs == 0 && time.Now().After(v.expires) {
			delete(cache.entries, k)
			// go-judge expires these file handles after 24 hours.
		}
	}
	entry := cache.entries[key]
	if entry == nil {
		p, err := w.Sandbox.prepare(ctx, "checker", code)
		if err != nil {
			return program{}, nil, err
		}
		entry = &compiled{program: p, expires: time.Now().Add(23 * time.Hour)}
		if len(cache.entries) >= 32 {
			for k, v := range cache.entries {
				if v.refs == 0 {
					delete(cache.entries, k)
					_ = w.Sandbox.release(v.program.fileID)
					break
				}
			}
		}
		if w.Checkers != nil && len(cache.entries) < 32 {
			cache.entries[key] = entry
		} else {
			entry.retired = true
		}
	}
	entry.refs++
	return entry.program, func(stale bool) {
		cache.mu.Lock()
		if stale {
			entry.retired = true
			if cache.entries[key] == entry {
				delete(cache.entries, key)
			}
		}
		entry.refs--
		cleanup := entry.retired && entry.refs == 0
		cache.mu.Unlock()
		if cleanup {
			_ = w.Sandbox.release(entry.program.fileID)
		}
	}, nil
}

// Compile only between submissions. A dead worker's lease can be reclaimed;
// the attempt number prevents it from overwriting a replacement result.
func (w Worker) BuildOne(ctx context.Context) (bool, error) {
	var id, attempt int64
	var code string
	err := w.DB.QueryRowContext(ctx, `WITH next AS (
 SELECT id FROM checker_builds WHERE (status='Pending' OR (status='Compiling' AND lease_until<now()))
 AND created_at>now()-interval '90 seconds'
 ORDER BY created_at LIMIT 1 FOR UPDATE SKIP LOCKED)
 UPDATE checker_builds b SET status='Compiling',lease_until=now()+interval '35 seconds',attempt=attempt+1
 FROM next WHERE next.id=b.id RETURNING b.id,b.code,b.attempt`).Scan(&id, &code, &attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	status, message := "OK", ""
	_, release, err := w.acquireChecker(ctx, code)
	if err != nil {
		var prep *preparationFailure
		status, message = "SE", "编译服务暂不可用，请重试"
		if errors.As(err, &prep) && prep.status == "CE" {
			status, message = prep.status, prep.message
		}
	} else {
		release(false)
	}
	_, err = w.DB.ExecContext(ctx, `UPDATE checker_builds SET status=$1,message=$2,code=NULL,lease_until=NULL WHERE id=$3 AND attempt=$4`, status, message, id, attempt)
	return true, err
}

func (s Sandbox) runChecker(ctx context.Context, p program, input, actual, expected string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	files := map[string]any{"main": p.files["main"]}
	for name, content := range map[string]string{"input": input, "output": actual, "answer": expected} {
		files[name] = map[string]string{"content": content}
	}
	r, err := s.execute(ctx, map[string]any{
		"args": []string{"./main", "input", "output", "answer"},
		"env":  []string{"LANG=C.UTF-8"}, "copyIn": files,
		"files":    []any{map[string]string{"content": ""}, map[string]any{"name": "stdout", "max": 16384, "pipe": true}, map[string]any{"name": "stderr", "max": 16384, "pipe": true}},
		"cpuLimit": int64(2 * time.Second), "clockLimit": int64(4 * time.Second), "memoryLimit": 256 << 20, "procLimit": 1,
	})
	if err != nil {
		return "SE", err
	}
	// Never return checker stdout/stderr: diagnostics may contain hidden data.
	switch r.Status {
	case "Accepted":
		if r.ExitStatus == 0 {
			return "AC", nil
		}
	case "Non Zero Exit Status", "Nonzero Exit Status":
		if r.ExitStatus == 1 || r.ExitStatus == 2 {
			return "WA", nil
		}
	case "File Error", "Internal Error":
		return "SE", fmt.Errorf("checker file unavailable")
	}
	return "SE", nil
}
