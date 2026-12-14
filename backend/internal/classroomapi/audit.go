package classroomapi

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

type eventWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// Mutating routes call this with the same transaction as the change.
func recordEvent(ctx context.Context, writer eventWriter, actor int64, action string, course int64, kind string, target int64) error {
	_, err := writer.ExecContext(ctx, `INSERT INTO platform_events(actor_id,action,course_id,target_type,target_id)
 VALUES(NULLIF($1::bigint,0),$2,NULLIF($3::bigint,0),$4,NULLIF($5::bigint,0))`, actor, action, course, kind, target)
	return err
}

func (s *Server) auditEvents(w http.ResponseWriter, r *http.Request, u user) {
	if u.GlobalRole != "admin" {
		fail(w, 403, "需要全局管理员权限")
		return
	}
	f, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		fail(w, 400, "无效的审计查询")
		return
	}
	page, pok := pageNumber(f, "page", 1, 2147483647)
	size, sok := pageNumber(f, "page_size", 20, 50)
	q := strings.TrimSpace(f.Get("q"))
	group, result := f.Get("group"), f.Get("result")
	if !pok || !sok || !singleValues(f, "page", "page_size", "q", "group", "result", "from", "to", "as_of") ||
		!utf8.ValidString(q) || strings.ContainsRune(q, 0) || utf8.RuneCountInString(q) > 160 ||
		(result != "" && result != "success" && result != "failure") {
		fail(w, 400, "请检查筛选条件与分页参数")
		return
	}
	switch group {
	case "", "auth", "account", "course", "teaching", "assessment":
	default:
		fail(w, 400, "无效的操作类别")
		return
	}
	zone := time.FixedZone("UTC+8", 8*60*60)
	var start, end, anchor *time.Time
	for name, ptr := range map[string]**time.Time{"from": &start, "to": &end, "as_of": &anchor} {
		if f.Get(name) == "" {
			continue
		}
		layout := "2006-01-02"
		if name == "as_of" {
			layout = time.RFC3339Nano
		}
		value, e := time.ParseInLocation(layout, f.Get(name), zone)
		if e != nil || value.Year() < 1 {
			fail(w, 400, "无效的日期或快照时间")
			return
		}
		if name == "to" {
			value = value.AddDate(0, 0, 1)
		}
		*ptr = &value
	}
	if start != nil && end != nil && !start.Before(*end) {
		fail(w, 400, "开始日期不能晚于结束日期")
		return
	}
	s.queryJSON(w, r, auditSQL, q, group, result, start, end, anchor, page, size)
}

// Anchor subsequent pages to the initial request. Source and immutable ID
// break ties between events with identical timestamps (e.g. batch rejudges).
const auditSQL = `WITH cutoff AS (
 SELECT least(coalesce($6::timestamptz,statement_timestamp()),statement_timestamp()) AS at
), events AS (
 SELECT v.source,v.event_id,v.occurred_at,v.actor_id,v.action,v.course_id,v.target_type,v.target_id,v.revision,v.previous_role,v.new_role,a.username AS actor,t.username AS target,c.title AS course,c.slug AS course_slug,
  CASE WHEN v.action LIKE 'auth.%' THEN 'auth'
       WHEN v.action LIKE 'account.%' THEN 'account'
       WHEN v.action LIKE 'course.%' OR v.action='member.change' THEN 'course'
       WHEN v.action IN ('judge.rejudge','grades.export','exercise.grading','submission.review') THEN 'assessment'
       ELSE 'teaching' END AS category,
  CASE WHEN v.action='auth.rejected' THEN 'failure' ELSE 'success' END AS outcome
 FROM global_audit_v18 v LEFT JOIN users a ON a.id=v.actor_id
 LEFT JOIN users t ON v.target_type='user' AND t.id=v.target_id
 LEFT JOIN courses c ON c.id=v.course_id
 WHERE v.occurred_at<=(SELECT at FROM cutoff)
 AND ($4::timestamptz IS NULL OR v.occurred_at>=$4)
 AND ($5::timestamptz IS NULL OR v.occurred_at<$5)
 AND ($1='' OR strpos(lower(a.username),lower($1))>0 OR strpos(lower(t.username),lower($1))>0
  OR strpos(lower(c.title),lower($1))>0 OR strpos(lower(c.slug),lower($1))>0
  OR v.target_id::text=$1 OR v.course_id::text=$1 OR v.actor_id::text=$1)
), filtered AS (
 SELECT * FROM events WHERE ($2='' OR category=$2) AND ($3='' OR outcome=$3)
), bounds AS (
 SELECT count(*) AS total,least($7::bigint,greatest(1,(count(*)+$8::bigint-1)/$8)) AS page FROM filtered
), slice AS (
 SELECT * FROM filtered ORDER BY occurred_at DESC,source,event_id DESC
 LIMIT $8 OFFSET (SELECT (page-1)*$8 FROM bounds)
)
SELECT jsonb_build_object('total',total,'page',page,'page_size',$8,'as_of',(SELECT at FROM cutoff),
 'started_at',(SELECT min(occurred_at) FROM platform_events WHERE action='audit.started'),
 'items',coalesce((SELECT jsonb_agg(to_jsonb(x) ORDER BY occurred_at DESC,source,event_id DESC) FROM slice x),'[]'::jsonb))
 FROM bounds`
