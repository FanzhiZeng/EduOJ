package judge

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"sync"
	"time"
	"unicode/utf8"

	"eduoj.local/backend/internal/storage"
	"eduoj.local/backend/internal/teaching"
	"github.com/redis/go-redis/v9"
)

type Worker struct {
	DB       *sql.DB
	Cache    *redis.Client
	Cases    storage.FileStore
	Sandbox  Sandbox
	Node     string
	Checkers *CheckerCache
}

// Each worker grades one submission at a time. Its independent dispatcher
// can recover outstanding jobs while grading is busy.
func (w Worker) Serve(ctx context.Context, concurrency int) {
	w.Checkers = &CheckerCache{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			sent, err := teaching.DispatchOne(ctx, w.DB, w.Cache)
			if err != nil && ctx.Err() == nil {
				log.Printf("dispatch: %v", err)
			}
			if !sent || err != nil {
				pause(ctx, 500*time.Millisecond)
			}
		}
	}()
	var slots sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		slots.Add(1)
		go func() { defer slots.Done(); w.consume(ctx) }()
	}
	slots.Wait()
	<-done
}
func (w Worker) consume(ctx context.Context) {
	for ctx.Err() == nil {
		run, ok, err := teaching.NextRun(ctx, w.Cache)
		if err == nil && ok {
			err = w.Grade(ctx, run)
		} else if err == nil {
			ok, err = w.BuildOne(ctx)
		}
		if err != nil && ctx.Err() == nil {
			log.Printf("grade run %d: %v", run, err)
		}
		if errors.Is(err, errSandboxUnavailable) {
			// Leave the claim open for takeover. Resume dequeuing only once this node can run a bounded job again.
			for ctx.Err() == nil {
				pause(ctx, 2*time.Second)
				result, probeErr := w.Sandbox.Run(ctx, teaching.Claim{TimeLimitMS: 1000, MemoryLimitMB: 64}, 1, "print(1)", "", "1")
				if probeErr == nil && result.Status == "AC" {
					break
				}
			}
		}
		if !ok || err != nil {
			pause(ctx, 500*time.Millisecond)
		}
	}
}
func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

type testFile struct {
	number        int
	input, output string
}

func (w Worker) Grade(ctx context.Context, run int64) error {
	claim, ok, err := teaching.ClaimRun(ctx, w.DB, run, w.Node)
	if err != nil || !ok {
		return err
	}
	w.notify(ctx, run)
	defer w.notify(ctx, run)
	results, err := w.evaluate(ctx, claim)
	var prep *preparationFailure
	if errors.As(err, &prep) {
		_, err = teaching.FinishPreparation(ctx, w.DB, claim, prep.status, prep.message)
		return err
	}
	if err != nil {
		return err
	}
	_, err = teaching.FinishRun(ctx, w.DB, claim, results)
	return err
}

// Notifications are hints only. Readers always load the authorized PG snapshot.
func (w Worker) notify(ctx context.Context, run int64) {
	if w.Cache == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	_ = w.Cache.Publish(ctx, teaching.RunChannel(run), "changed").Err()
}

func (w Worker) evaluate(ctx context.Context, claim teaching.Claim) ([]teaching.CaseResult, error) {
	run := claim.RunID
	var source, language, checkerCode string
	var exercise, version int64
	err := w.DB.QueryRowContext(ctx, `SELECT s.source_code,s.language,s.exercise_id,r.testcase_version,coalesce(cs.code,'')
      FROM submission_judge_runs r JOIN exercise_submissions s ON s.id=r.submission_id
      LEFT JOIN checker_sources cs ON cs.id=r.checker_id WHERE r.id=$1`, run).
		Scan(&source, &language, &exercise, &version, &checkerCode)
	if err != nil {
		return nil, err
	}
	program, err := w.Sandbox.prepare(ctx, language, source)
	if err != nil {
		return nil, err
	}
	if program.fileID != "" {
		defer func() {
			if err := w.Sandbox.release(program.fileID); err != nil {
				log.Printf("cleanup executable for run %d: %v", run, err)
			}
		}()
	}
	// Key the local cache by the original immutable dataset, including for
	// earlier submissions whose course placement now points at another revision.
	rows, err := w.DB.QueryContext(ctx, `SELECT t.case_no,t.input_rel_path,t.output_rel_path,
      coalesce(src.exercise_id,t.exercise_id),coalesce(src.testcase_version,t.testcase_version)
      FROM oj_testcases t LEFT JOIN oj_testcases src ON src.id=t.source_testcase_id
      WHERE t.exercise_id=$1 AND t.testcase_version=$2 ORDER BY t.case_no`, exercise, version)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var files []testFile
	var dataset, datasetVersion int64
	for rows.Next() {
		var f testFile
		var key, v int64
		if err := rows.Scan(&f.number, &f.input, &f.output, &key, &v); err != nil {
			return nil, err
		}
		if len(files) > 0 && (key != dataset || v != datasetVersion) {
			return nil, errors.New("mixed testcase sources")
		}
		dataset, datasetVersion = key, v
		files = append(files, f)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(files) != claim.CaseCount {
		return nil, errors.New("pinned testcase count mismatch")
	}
	paths := make([]string, 0, len(files)*2)
	for _, f := range files {
		paths = append(paths, f.input, f.output)
	}
	snapshot, err := w.Cases.Version(ctx, dataset, datasetVersion, paths)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		log.Printf("snapshot run %d: %v", run, err)
		invalid := make([]teaching.CaseResult, len(files))
		for i, f := range files {
			invalid[i] = teaching.CaseResult{Number: f.number, Status: "SE"}
		}
		return invalid, nil
	}
	var check checkOutput
	if checkerCode != "" {
		compiled, release, err := w.acquireChecker(ctx, checkerCode)
		if err != nil {
			if errors.Is(err, errSandboxUnavailable) || ctx.Err() != nil {
				return nil, err
			}
			return nil, &preparationFailure{"SE", "Checker 编译失败，请联系出题人"}
		}
		defer func() {
			if release != nil {
				release(false)
			}
		}()
		retried := false
		check = func(in, actual, out string) (string, error) {
			if release == nil {
				return "SE", nil
			}
			status, err := w.Sandbox.runChecker(ctx, compiled, in, actual, out)
			if err == nil || errors.Is(err, errSandboxUnavailable) || ctx.Err() != nil || retried {
				return status, err
			}
			// go-judge may have restarted since this node cached the handle.
			retried = true
			release(true)
			compiled, release, err = w.acquireChecker(ctx, checkerCode)
			if err != nil {
				return "SE", err
			}
			return w.Sandbox.runChecker(ctx, compiled, in, actual, out)
		}
	}
	results := make([]teaching.CaseResult, 0, len(files))
	for _, f := range files {
		in, inputErr := readCase(snapshot, f.input)
		out, outputErr := readCase(snapshot, f.output)
		if err := errors.Join(inputErr, outputErr); err != nil {
			log.Printf("load run %d case %d: %v", run, f.number, err)
			results = append(results, teaching.CaseResult{Number: f.number, Status: "SE"})
			continue
		}
		result, err := w.Sandbox.runChecked(ctx, claim, f.number, program, in, out, check)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if errors.Is(err, errSandboxUnavailable) {
				return nil, err
			}
			log.Printf("sandbox run %d case %d: %v", run, f.number, err)
			result.Status = "SE"
		}
		results = append(results, result)
	}
	return results, nil
}

func readCase(root fs.FS, name string) (string, error) {
	if !fs.ValidPath(name) {
		return "", errors.New("invalid testcase path")
	}
	f, err := root.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	const max = 32 << 20
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return "", err
	}
	if len(b) > max || !utf8.Valid(b) {
		return "", fmt.Errorf("invalid UTF-8 testcase or file exceeds %d bytes", max)
	}
	return string(b), nil
}
