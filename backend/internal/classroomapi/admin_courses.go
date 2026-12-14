package classroomapi

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Course operations still use the course workspace and its revision checks.
func (s *Server) adminCourses(w http.ResponseWriter, r *http.Request, u user) {
	if u.GlobalRole != "admin" {
		fail(w, 403, "需要全局管理员权限")
		return
	}
	filters := r.URL.Query()
	q := strings.TrimSpace(filters.Get("q"))
	status, visibility := filters.Get("status"), filters.Get("visibility")
	page, validPage := pageNumber(filters, "page", 1, 2147483647)
	size, validSize := pageNumber(filters, "page_size", 20, 50)
	var sole int64
	var err error
	if filters.Has("sole_teacher_id") {
		sole, err = strconv.ParseInt(filters.Get("sole_teacher_id"), 10, 64)
		if err != nil || sole <= 0 {
			fail(w, 400, "无效的教师编号")
			return
		}
	}
	if !validPage || !validSize || !singleValues(filters, "q", "status", "visibility", "sole_teacher_id") ||
		!utf8.ValidString(q) || strings.ContainsRune(q, 0) || utf8.RuneCountInString(q) > 160 ||
		(status != "" && status != "open" && status != "closed" && status != "archived") ||
		(visibility != "" && visibility != "public" && visibility != "private") {
		fail(w, 400, "请检查课程查询条件和分页参数")
		return
	}
	s.queryJSON(w, r, adminCoursesSQL, q, status, visibility, sole, page, size)
}

// A course's creator need not teach it. Aggregate the whole teaching team
// before filtering so a match on one name never hides their co-teachers.
const adminCoursesSQL = `WITH teachers AS (
 SELECT m.course_id,count(*) AS n,min(u.id) AS first_id,
        bool_or(strpos(lower(u.username),lower($1))>0 OR strpos(lower(u.display_name),lower($1))>0) AS found,
        jsonb_agg(jsonb_build_object('username',u.username,'display_name',u.display_name) ORDER BY u.id) AS team
 FROM course_members m JOIN users u ON u.id=m.user_id
 WHERE m.role='teacher' AND u.is_active GROUP BY m.course_id
), directory AS (
 SELECT c.id,c.title,c.slug,c.visibility,coalesce(t.team,'[]'::jsonb) AS teachers,
   CASE WHEN c.archived_at IS NOT NULL OR c.status='archived' THEN 'archived'
        WHEN c.learning_open THEN 'open' ELSE 'closed' END AS status
 FROM courses c LEFT JOIN teachers t ON t.course_id=c.id
 WHERE c.deleted_at IS NULL AND ($3='' OR c.visibility=$3)
   AND ($1='' OR strpos(lower(c.title),lower($1))>0 OR strpos(lower(c.slug),lower($1))>0 OR t.found)
   AND ($4::bigint=0 OR (t.n=1 AND t.first_id=$4 AND c.archived_at IS NULL AND c.status<>'archived'))
), matches AS (
 SELECT * FROM directory WHERE $2='' OR status=$2
), bounds AS (
 SELECT count(*) AS total,least($5::bigint,greatest(1,(count(*)+$6::bigint-1)/$6)) AS page FROM matches
), slice AS (
 SELECT * FROM matches ORDER BY id DESC LIMIT $6 OFFSET (SELECT (page-1)*$6 FROM bounds)
), rows AS (
 SELECT slice.*,(SELECT count(*) FROM course_members m JOIN users u ON m.user_id=u.id
   WHERE m.course_id=slice.id AND m.role='student' AND u.global_role<>'admin') AS student_count
 FROM slice
)
SELECT jsonb_build_object('items',coalesce((SELECT jsonb_agg(to_jsonb(x) ORDER BY id DESC) FROM rows x),'[]'::jsonb),
 'page',page,'total',total,'page_size',$6) FROM bounds`
