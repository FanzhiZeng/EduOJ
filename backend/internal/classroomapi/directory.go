package classroomapi

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

func singleValues(query url.Values, names ...string) bool {
	for _, name := range names {
		if len(query[name]) > 1 {
			return false
		}
	}
	return true
}

func pageNumber(query url.Values, name string, fallback, maximum int) (int, bool) {
	if !query.Has(name) {
		return fallback, true
	}
	n, err := strconv.Atoi(query.Get(name))
	return n, err == nil && n >= 1 && n <= maximum && len(query[name]) == 1
}

func (s *Server) users(w http.ResponseWriter, r *http.Request, u user) {
	if u.GlobalRole != "admin" {
		fail(w, 403, "需要全局管理员权限")
		return
	}
	query := r.URL.Query()
	search := strings.TrimSpace(query.Get("q"))
	if !utf8.ValidString(search) || utf8.RuneCountInString(search) > 160 || strings.ContainsRune(search, 0) {
		fail(w, 400, "请输入不超过 160 个字符的查询词")
		return
	}
	page, ok := pageNumber(query, "page", 1, 2147483647)
	size, valid := pageNumber(query, "page_size", 20, 50)
	status, reset := query.Get("status"), query.Get("reset")
	if !ok || !valid || !singleValues(query, "q", "status", "reset") || (status != "" && status != "active" && status != "disabled") ||
		(reset != "" && reset != "pending" && reset != "expired" && reset != "none") {
		fail(w, 400, "无效的页码、每页数量或筛选条件")
		return
	}
	// Older, already-open admin pages expect an array for requests with q alone.
	legacy := !query.Has("page") && !query.Has("page_size") && !query.Has("status") && !query.Has("reset")
	if legacy {
		size = 100
	}
	// Count and clamp the requested page in the same snapshot as the items. The
	// last active account on the last page can disappear after deactivation.
	s.queryJSON(w, r, `WITH directory AS (
    SELECT u.id,u.username,u.display_name,u.is_active,u.global_role,u.password_version,
      CASE WHEN p.id IS NULL THEN 'none' WHEN p.expires_at<=now() THEN 'expired' ELSE 'pending' END AS reset_status
    FROM users u LEFT JOIN account_password_resets p ON p.user_id=u.id AND p.ended_at IS NULL
    WHERE ($1='' OR strpos(lower(u.username),lower($1))>0 OR strpos(lower(u.email),lower($1))>0
        OR strpos(lower(u.display_name),lower($1))>0)
      AND ($2='' OR u.is_active=($2='active'))
 ), matches AS (
    SELECT * FROM directory WHERE $3='' OR reset_status=$3
 ), bounds AS (
    SELECT count(*) AS total,least($4::bigint, greatest(1,(count(*)+$5::bigint-1)/$5)) AS page FROM matches
 ), result AS (
    SELECT coalesce(jsonb_agg(to_jsonb(v) ORDER BY v.id),'[]'::jsonb) AS items
      FROM (SELECT * FROM matches ORDER BY id LIMIT $5 OFFSET (SELECT (page-1)*$5 FROM bounds)) v
 )
 SELECT CASE WHEN $6::boolean THEN items ELSE
   jsonb_build_object('items',items,'total',total,'page',page,'page_size',$5) END
 FROM result CROSS JOIN bounds`, search, status, reset, page, size, legacy)
}

func (s *Server) passwordResets(w http.ResponseWriter, r *http.Request, u user) {
	if u.GlobalRole != "admin" {
		fail(w, 403, "需要全局管理员权限")
		return
	}
	page, ok := pageNumber(r.URL.Query(), "page", 1, 2147483647)
	if !ok || id(r) < 1 {
		fail(w, 400, "无效的账号或页码")
		return
	}
	// A previous reset can have ended either by password change or replacement.
	// Don't infer a successful change from ended_at alone.
	s.queryJSON(w, r, `WITH bounds AS (
 SELECT count(*) AS total,least($2::bigint,greatest(1,(count(*)+9)/10)) AS page
 FROM account_password_resets WHERE user_id=$1
 )
 SELECT jsonb_build_object('total',bounds.total,'page',bounds.page,
    'items',coalesce((SELECT jsonb_agg(to_jsonb(h) ORDER BY h.id DESC) FROM (
      SELECT p.id,p.created_at,p.expires_at,p.ended_at,a.username AS actor,
        CASE WHEN p.ended_at IS NOT NULL THEN 'ended' WHEN p.expires_at<=now() THEN 'expired' ELSE 'pending' END AS status
      FROM account_password_resets p LEFT JOIN users a ON a.id=p.actor_id
      WHERE p.user_id=u.id ORDER BY p.id DESC LIMIT 10 OFFSET (SELECT (page-1)*10 FROM bounds)
    ) h),'[]'::jsonb)) FROM users u CROSS JOIN bounds WHERE u.id=$1`, id(r), page)
}
