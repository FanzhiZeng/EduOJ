package teaching

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// Both keys are updated in one Lua command. Only one outstanding message is
// needed for each run; PostgreSQL holds the delivery obligation until grading ends.
const streamKey = "eduoj:{judge}:runs"
const indexKey = "eduoj:{judge}:queued"

// QueueDepth is the number of outstanding delivery messages, not the number of runs.
func QueueDepth(ctx context.Context, cache *redis.Client) (int64, error) {
	return cache.XLen(ctx, streamKey).Result()
}

func RunChannel(id int64) string { return "eduoj:run:" + strconv.FormatInt(id, 10) }

var enqueue = redis.NewScript(`
if redis.call('HEXISTS', KEYS[2], ARGV[1]) == 0 then
    redis.call('XADD', KEYS[1], '*', 'run', ARGV[1])
    redis.call('HSET', KEYS[2], ARGV[1], 1)
end
return 1`)

var dequeue = redis.NewScript(`
local rows = redis.call('XRANGE', KEYS[1], '-', '+', 'COUNT', 1)
if #rows == 0 then return false end
local row = rows[1]
local run = row[2][2]
redis.call('XDEL', KEYS[1], row[1])
redis.call('HDEL', KEYS[2], run)
return run`)

func NextRun(ctx context.Context, cache redis.Scripter) (int64, bool, error) {
	s, err := dequeue.Run(ctx, cache, []string{streamKey, indexKey}).Text()
	if errors.Is(err, redis.Nil) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil, err
}

// DispatchOne also recovers a message consumed before a worker could claim
// it and a claim abandoned after expiry. A failed Redis write is retried.
func DispatchOne(ctx context.Context, db *sql.DB, cache redis.Scripter) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var run int64
	err = tx.QueryRowContext(ctx, `SELECT j.run_id FROM judge_jobs j
      JOIN submission_judge_runs r ON r.id=j.run_id
      WHERE j.dispatch_status<>'done' AND j.next_retry_at<=statement_timestamp()
        AND (r.status='Pending' OR (r.status='Judging' AND r.lease_expires_at<=statement_timestamp()))
      ORDER BY j.next_retry_at,j.run_id LIMIT 1 FOR UPDATE OF j SKIP LOCKED`).Scan(&run)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	publishCtx, cancel := context.WithTimeout(ctx, time.Second)
	publishErr := enqueue.Run(publishCtx, cache, []string{streamKey, indexKey}, run).Err()
	cancel()
	state, delay := "dispatched", 10
	if publishErr != nil {
		state, delay = "pending", 2
	}
	if _, err = tx.ExecContext(ctx, `UPDATE judge_jobs SET dispatch_status=$2,dispatch_attempts=dispatch_attempts+1,
      next_retry_at=statement_timestamp()+$3 * interval '1 second' WHERE run_id=$1`, run, state, delay); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, publishErr
}
