package classroomapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"eduoj.local/backend/internal/teaching"
)

// Postgres owns run state. The Redis stream counts messages, not attempts,
// and a redispatch of the same run does not necessarily enqueue another message.
func (s *Server) judgeQueue(w http.ResponseWriter, r *http.Request, u user) {
	if u.GlobalRole != "admin" {
		fail(w, 403, "需要全局管理员权限")
		return
	}
	query := r.URL.Query()
	page, pok := pageNumber(query, "page", 1, 2147483647)
	size, sok := pageNumber(query, "page_size", 20, 50)
	filter := query.Get("filter")
	switch filter {
	case "":
		filter = "issues"
	case "issues", "pending", "judging", "delayed", "expired", "se":
	default:
		fail(w, 400, "无效的判题状态")
		return
	}
	node := query.Get("node")
	q := strings.TrimSpace(query.Get("q"))
	if !pok || !sok || !singleValues(query, "q", "node", "filter") || len(node) > 255 ||
		!utf8.ValidString(q) || !utf8.ValidString(node) || strings.ContainsRune(q+node, 0) || utf8.RuneCountInString(q) > 160 {
		fail(w, 400, "请检查搜索条件和分页参数")
		return
	}
	ctx := r.Context()
	var snapshot json.RawMessage
	if err := s.DB.QueryRowContext(ctx, judgeQueueSQL, q, node, filter, page, size).Scan(&snapshot); err != nil {
		fail(w, 503, "暂时无法读取判题任务")
		return
	}
	redisCtx, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	var depth *int64
	if n, err := teaching.QueueDepth(redisCtx, s.Cache); err == nil {
		depth = &n
	}
	nodes := []string{}
	if s.Monitor != nil {
		nodes = s.Monitor.Nodes
	}
	reply(w, 200, map[string]any{"configured_nodes": nodes, "snapshot": snapshot, "queue_available": depth != nil, "queue_length": depth})
}

// Keep active rejudges even when the submission still points to its last
// graded run. A historical SE counts once per run, including after recovery.
const judgeOrder = `CASE issue WHEN 'expired' THEN 0 WHEN 'delayed' THEN 1 WHEN 'se' THEN 2 ELSE 3 END,
   CASE WHEN issue='se' THEN finished_at END DESC,requested_at,run_id DESC`

const judgeQueueSQL = `WITH candidates AS (
 SELECT r.id AS run_id,s.id AS submission_id,c.title AS course,e.title AS exercise,
        r.status,r.trigger_type,r.claimed_by AS node,r.claim_attempt,
        coalesce(r.requested_at,s.created_at) AS requested_at,r.lease_expires_at,r.finished_at,
        j.dispatch_attempts,
        CASE
         WHEN r.status='Pending' AND (coalesce(r.requested_at,s.created_at)<=now()-interval '60 seconds'
                 OR j.dispatch_attempts>=3) THEN 'delayed'
         WHEN r.status='Judging' AND r.lease_expires_at<=now() THEN 'expired'
         WHEN r.status='SE' THEN 'se'
        END AS issue
 FROM submission_judge_runs r
 JOIN exercise_submissions s ON s.id=r.submission_id
 JOIN exercises e ON e.id=s.exercise_id AND e.course_id=s.course_id
 JOIN courses c ON c.id=s.course_id AND c.deleted_at IS NULL
 LEFT JOIN judge_jobs j ON j.run_id=r.id
 WHERE r.status IN ('Pending','Judging')
    OR (r.status='SE' AND r.finished_at BETWEEN now()-interval '24 hours' AND now())
), scoped AS (
 SELECT * FROM candidates
 WHERE ($1='' OR strpos(lower(course),lower($1))>0 OR strpos(lower(exercise),lower($1))>0
     OR submission_id::text=$1)
   AND ($2='' OR ($2='@waiting' AND node IS NULL) OR node=$2)
), totals AS (
 SELECT count(*) FILTER (WHERE status='Pending') AS pending,
        count(*) FILTER (WHERE status='Judging') AS judging,
        count(*) FILTER (WHERE issue='delayed') AS delayed,
        count(*) FILTER (WHERE issue='expired') AS expired,
        count(*) FILTER (WHERE issue='se') AS se FROM scoped
), matches AS (
 SELECT * FROM scoped WHERE CASE $3
  WHEN 'issues' THEN issue IS NOT NULL
  WHEN 'pending' THEN status='Pending'
  WHEN 'judging' THEN status='Judging'
  ELSE issue=$3 END
), bounds AS (
 SELECT count(*) AS total,least($4::bigint,greatest(1,(count(*)+$5::bigint-1)/$5)) AS page FROM matches
), slice AS (
 SELECT * FROM matches ORDER BY
` + judgeOrder + `
 LIMIT $5 OFFSET (SELECT (page-1)*$5 FROM bounds)
)
SELECT jsonb_build_object('at',now(),'total',total,'page',page,'page_size',$5,
 'counts',(SELECT to_jsonb(t) FROM totals t),
 'nodes',coalesce((SELECT jsonb_agg(DISTINCT node ORDER BY node) FROM candidates WHERE node IS NOT NULL),'[]'::jsonb),
 'items',coalesce((SELECT jsonb_agg(to_jsonb(v) ORDER BY ` + judgeOrder + `) FROM slice v),'[]'::jsonb)) FROM bounds`
